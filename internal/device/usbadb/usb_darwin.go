//go:build darwin && cgo

// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
package usbadb

/*
#cgo LDFLAGS: -framework IOKit -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <IOKit/IOKitLib.h>
#include <IOKit/IOCFPlugIn.h>
#include <IOKit/usb/IOUSBLib.h>
#include <IOKit/usb/USBSpec.h>
#include <pthread.h>
#include <signal.h>

typedef struct {
	IOUSBInterfaceInterface300 **intf;
	UInt8 in, out;
	UInt16 packet;
} adbusb;

static int property(io_service_t s, CFStringRef key) {
	int value = -1;
	CFTypeRef v = IORegistryEntryCreateCFProperty(s, key, kCFAllocatorDefault, 0);
	if (v) {
		if (CFGetTypeID(v) == CFNumberGetTypeID()) CFNumberGetValue((CFNumberRef)v, kCFNumberIntType, &value);
		CFRelease(v);
	}
	return value;
}

static kern_return_t adb_interfaces(io_iterator_t *it) {
	return IOServiceGetMatchingServices(MACH_PORT_NULL, IOServiceMatching("IOUSBHostInterface"), it);
}

static int adb_is_interface(io_service_t s) {
	return property(s, CFSTR("bInterfaceClass")) == 0xff &&
		property(s, CFSTR("bInterfaceSubClass")) == 0x42 &&
		property(s, CFSTR("bInterfaceProtocol")) == 1;
}

// Opens without seizing, so a running ADB server keeps the interface.
static IOReturn adb_open(io_service_t service, adbusb *u) {
	IOCFPlugInInterface **plugin = NULL;
	SInt32 score;
	IOReturn r = IOCreatePlugInInterfaceForService(service, kIOUSBInterfaceUserClientTypeID, kIOCFPlugInInterfaceID, &plugin, &score);
	if (r != kIOReturnSuccess || !plugin) return r ? r : kIOReturnError;
	HRESULT h = (*plugin)->QueryInterface(plugin, CFUUIDGetUUIDBytes(kIOUSBInterfaceInterfaceID300), (LPVOID *)&u->intf);
	(*plugin)->Release(plugin);
	if (h || !u->intf) return kIOReturnError;
	r = (*u->intf)->USBInterfaceOpen(u->intf);
	if (r != kIOReturnSuccess) { (*u->intf)->Release(u->intf); u->intf = NULL; return r; }
	UInt8 n = 0;
	(*u->intf)->GetNumEndpoints(u->intf, &n);
	for (UInt8 i = 1; i <= n; i++) {
		UInt8 direction, number, type, interval;
		UInt16 size;
		if ((*u->intf)->GetPipeProperties(u->intf, i, &direction, &number, &type, &size, &interval) != kIOReturnSuccess || type != kUSBBulk) continue;
		if (direction == kUSBIn) u->in = i;
		if (direction == kUSBOut) { u->out = i; u->packet = size; }
	}
	if (!u->in || !u->out || !u->packet) return kIOReturnNotFound;
	// The previous owner can leave the pipes halted or out of step, as AOSP's macOS backend assumes.
	(*u->intf)->ClearPipeStallBothEnds(u->intf, u->in);
	(*u->intf)->ClearPipeStallBothEnds(u->intf, u->out);
	return kIOReturnSuccess;
}

// The Go runtime preempts threads with SIGURG. It interrupts a waiting IOKit transfer,
// which then fails with kIOReturnAborted, so the signal is held until the transfer ends.
static sigset_t hold_preemption(void) {
	sigset_t block, previous;
	sigemptyset(&block);
	sigaddset(&block, SIGURG);
	pthread_sigmask(SIG_BLOCK, &block, &previous);
	return previous;
}
static int adb_serial(io_service_t s, char *out, int n) {
	CFTypeRef v = IORegistryEntrySearchCFProperty(s, kIOServicePlane, CFSTR("USB Serial Number"), kCFAllocatorDefault,
		kIORegistryIterateRecursively | kIORegistryIterateParents);
	int ok = 0;
	if (v) {
		if (CFGetTypeID(v) == CFStringGetTypeID()) ok = CFStringGetCString((CFStringRef)v, out, n, kCFStringEncodingUTF8);
		CFRelease(v);
	}
	return ok;
}
static IOReturn adb_write(adbusb *u, void *data, UInt32 n) {
	sigset_t previous = hold_preemption();
	IOReturn r = (*u->intf)->WritePipeTO(u->intf, u->out, data, n, 5000, 10000);
	pthread_sigmask(SIG_SETMASK, &previous, NULL);
	return r;
}
static IOReturn adb_read(adbusb *u, void *data, UInt32 *n) {
	sigset_t previous = hold_preemption();
	IOReturn r = (*u->intf)->ReadPipeTO(u->intf, u->in, data, n, 5000, 10000);
	// A timed-out pipe must be cleared before it can be read again.
	if (r == kIOUSBTransactionTimeout) (*u->intf)->ClearPipeStallBothEnds(u->intf, u->in);
	pthread_sigmask(SIG_SETMASK, &previous, NULL);
	return r;
}
static void adb_abort(adbusb *u) {
	(*u->intf)->AbortPipe(u->intf, u->in);
	(*u->intf)->AbortPipe(u->intf, u->out);
}
static void adb_close(adbusb *u) {
	if (u->intf) {
		(*u->intf)->USBInterfaceClose(u->intf);
		(*u->intf)->Release(u->intf);
		u->intf = NULL;
	}
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"unsafe"
)

type USB struct{ handle C.adbusb }

// Open claims the selected USB interface without detaching another owner.
const Supported = true

func Open(ctx context.Context, serial string) (Link, error) {
	var u *USB
	err := visitDevices(func(service C.io_service_t, id string) (bool, error) {
		if id != serial {
			return false, nil
		}
		if err := ctx.Err(); err != nil {
			return true, err
		}
		candidate := &USB{}
		if r := C.adb_open(service, &candidate.handle); r != C.kIOReturnSuccess {
			C.adb_close(&candidate.handle)
			if uint32(r) == 0xe00002c5 { // kIOReturnExclusiveAccess
				return true, ErrInUse
			}
			return true, errors.New("AndroidのUSB接続を開けません。USB接続とUSBデバッグを確認してください")
		}
		u = candidate
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	if u == nil {
		return nil, errors.New("選択したAndroid端末が接続されていません")
	}
	return u, nil
}

func (u *USB) Close() { C.adb_close(&u.handle) }

func (u *USB) write(p []byte) error {
	var data unsafe.Pointer
	if len(p) > 0 {
		data = unsafe.Pointer(&p[0])
	}
	if r := C.adb_write(&u.handle, data, C.UInt32(len(p))); r != C.kIOReturnSuccess {
		return errors.New("AndroidへUSBで送信できません。ケーブルを確認してください")
	}
	return nil
}

func (u *USB) Send(p []byte) error {
	if err := u.write(p); err != nil {
		return err
	}
	// A transfer that fills the last packet needs a zero-length packet to end it.
	if len(p)%int(u.handle.packet) == 0 {
		return u.write(nil)
	}
	return nil
}

func (u *USB) Receive(n int) ([]byte, error) {
	packet := int(u.handle.packet)
	// Ask for whole packets so that the device cannot overrun the buffer.
	buffer := make([]byte, (n+packet-1)/packet*packet)
	got := 0
	for empty := 0; got < n; {
		size := C.UInt32(len(buffer) - got)
		if r := C.adb_read(&u.handle, unsafe.Pointer(&buffer[got]), &size); r != C.kIOReturnSuccess {
			if uint32(r) == 0xe0004051 { // kIOUSBTransactionTimeout
				return nil, ErrTimeout
			}
			return nil, errors.New("AndroidからUSBで受信できません。ケーブルを確認してください")
		}
		if size == 0 {
			if empty++; empty > 2 {
				return nil, errors.New("USBから空の応答が続きました")
			}
			continue
		}
		got += int(size)
	}
	if got != n {
		return nil, fmt.Errorf("%w: %d（期待値 %d）", ErrLength, got, n)
	}
	return buffer[:n], nil
}

// Devices lists the serials of connected Android debugging interfaces.
func Devices() ([]string, error) {
	var serials []string
	err := visitDevices(func(_ C.io_service_t, serial string) (bool, error) {
		serials = append(serials, serial)
		return false, nil
	})
	return serials, err
}

func visitDevices(visit func(C.io_service_t, string) (bool, error)) error {
	var iterator C.io_iterator_t
	if C.adb_interfaces(&iterator) != C.KERN_SUCCESS {
		return errors.New("AndroidのUSB接続を確認できません")
	}
	defer C.IOObjectRelease(C.io_object_t(iterator))
	for service := C.IOIteratorNext(iterator); service != 0; service = C.IOIteratorNext(iterator) {
		var buffer [256]C.char
		if C.adb_is_interface(service) == 0 || C.adb_serial(service, &buffer[0], C.int(len(buffer))) == 0 {
			C.IOObjectRelease(C.io_object_t(service))
			continue
		}
		serial := C.GoString(&buffer[0])
		stop, err := visit(service, serial)
		C.IOObjectRelease(C.io_object_t(service))
		if stop || err != nil {
			return err
		}
	}
	return nil
}

// Abort unblocks a pending transfer. The connection cannot be used afterwards.
func (u *USB) Abort() { C.adb_abort(&u.handle) }
