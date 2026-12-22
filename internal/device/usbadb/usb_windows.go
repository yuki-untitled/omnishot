//go:build amd64

// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
package usbadb

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const Supported = true

// The ADB interface class registered by Android USB drivers.
var adbInterfaceGUID = windows.GUID{
	Data1: 0xf72fe0d4, Data2: 0xcbcb, Data3: 0x407d,
	Data4: [8]byte{0x88, 0x14, 0x9e, 0xd6, 0x73, 0xd0, 0xdd, 0x6b},
}

var (
	cfgmgr            = windows.NewLazySystemDLL("cfgmgr32.dll")
	interfaceListSize = cfgmgr.NewProc("CM_Get_Device_Interface_List_SizeW")
	interfaceList     = cfgmgr.NewProc("CM_Get_Device_Interface_ListW")

	winUSB               = windows.NewLazySystemDLL("winusb.dll")
	winUSBInitialize     = winUSB.NewProc("WinUsb_Initialize")
	winUSBFree           = winUSB.NewProc("WinUsb_Free")
	winUSBGetDescriptor  = winUSB.NewProc("WinUsb_GetDescriptor")
	winUSBQueryInterface = winUSB.NewProc("WinUsb_QueryInterfaceSettings")
	winUSBQueryPipe      = winUSB.NewProc("WinUsb_QueryPipe")
	winUSBResetPipe      = winUSB.NewProc("WinUsb_ResetPipe")
	winUSBSetPipePolicy  = winUSB.NewProc("WinUsb_SetPipePolicy")
	winUSBRead           = winUSB.NewProc("WinUsb_ReadPipe")
	winUSBWrite          = winUSB.NewProc("WinUsb_WritePipe")
)

const (
	interfaceListPresent = 0
	configBufferSmall    = 0x1a
	pipeBulk             = 2
	pipeTransferTimeout  = 3
	shortPacketTerminate = 1
)

type usbWindows struct {
	file     windows.Handle
	handle   uintptr
	path     string
	in, out  uint8
	inPacket int
	mu       sync.Mutex
	aborted  bool
}

// An exclusive handle cannot be opened again to read its serial during capture.
var claimedInterfaces sync.Map // interface path -> USB serial

func adbInterfacePaths() ([]string, error) {
	for range 3 {
		var length uint32
		result, _, _ := interfaceListSize.Call(uintptr(unsafe.Pointer(&length)),
			uintptr(unsafe.Pointer(&adbInterfaceGUID)), 0, interfaceListPresent)
		if result != 0 {
			return nil, fmt.Errorf("WindowsのAndroid USB端末を検索できません。USBドライバーを確認してください (0x%x)", result)
		}
		if length <= 1 {
			return nil, nil
		}
		buffer := make([]uint16, length)
		result, _, _ = interfaceList.Call(uintptr(unsafe.Pointer(&adbInterfaceGUID)), 0,
			uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), interfaceListPresent)
		switch result {
		case configBufferSmall: // The set of connected devices grew between the two calls.
			continue
		case 0:
			var paths []string
			for len(buffer) > 0 && buffer[0] != 0 {
				end := slices.Index(buffer, uint16(0))
				if end < 0 {
					return nil, errors.New("WindowsのAndroid USB端末一覧を読み取れません")
				}
				paths = append(paths, windows.UTF16ToString(buffer[:end]))
				buffer = buffer[end+1:]
			}
			return paths, nil
		default:
			return nil, fmt.Errorf("WindowsのAndroid USB端末を列挙できません。USBドライバーを確認してください (0x%x)", result)
		}
	}
	return nil, errors.New("WindowsのUSB端末一覧が変わり続けています。接続を確認して再試行してください")
}

func openWinUSB(path string) (*usbWindows, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	file, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		if errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return nil, ErrInUse
		}
		return nil, fmt.Errorf("AndroidのUSB接続を開けません。ケーブルとUSBドライバーを確認してください: %w", err)
	}
	u := &usbWindows{file: file}
	if ok, _, err := winUSBInitialize.Call(uintptr(file), uintptr(unsafe.Pointer(&u.handle))); ok == 0 {
		windows.CloseHandle(file)
		return nil, fmt.Errorf("AndroidのUSBドライバーを使用できません。WinUSB対応ドライバーを確認してください: %w", err)
	}
	return u, nil
}

// Preserve the ADB CLI's device identity for devices with a USB serial number.
func (u *usbWindows) serial(path string) string {
	fallback := interfaceInstance(path)
	device := make([]byte, 18) // USB_DEVICE_DESCRIPTOR
	if u.descriptor(1, 0, 0, device) != len(device) || device[16] == 0 {
		return fallback
	}
	languages := make([]byte, 255)
	n := u.descriptor(3, 0, 0, languages)
	if n < 4 || languages[1] != 3 {
		return fallback
	}
	language := binary.LittleEndian.Uint16(languages[2:4])
	buffer := make([]byte, 255)
	n = u.descriptor(3, device[16], language, buffer)
	if n < 4 || int(buffer[0]) != n || buffer[1] != 3 || n%2 != 0 {
		return fallback
	}
	serial := make([]uint16, (n-2)/2)
	for i := range serial {
		serial[i] = binary.LittleEndian.Uint16(buffer[2+2*i:])
	}
	id := string(utf16.Decode(serial))
	if strings.ContainsAny(id, " \t\r\n\x00") {
		return fallback
	}
	return id
}

func (u *usbWindows) descriptor(kind, index uint8, language uint16, buffer []byte) int {
	var size uint32
	ok, _, _ := winUSBGetDescriptor.Call(u.handle, uintptr(kind), uintptr(index), uintptr(language),
		uintptr(unsafe.Pointer(&buffer[0])), uintptr(len(buffer)), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || size > uint32(len(buffer)) {
		return 0
	}
	return int(size)
}

func interfaceInstance(path string) string {
	parts := strings.Split(path, "#")
	if len(parts) < 4 {
		return path
	}
	return parts[1] + "#" + parts[2]
}

// Devices returns the serials of present interfaces, including ones used for capture.
func Devices() ([]string, error) {
	paths, err := adbInterfacePaths()
	if err != nil {
		return nil, err
	}
	var serials []string
	for _, path := range paths {
		if serial, ok := claimedInterfaces.Load(path); ok {
			serials = append(serials, serial.(string))
			continue
		}
		u, err := openWinUSB(path)
		if err != nil {
			// Keep the device visible so opening it can report the driver's error.
			serials = append(serials, interfaceInstance(path))
			continue
		}
		serials = append(serials, u.serial(path))
		u.Close()
	}
	return serials, nil
}

func Open(ctx context.Context, serial string) (Link, error) {
	paths, err := adbInterfacePaths()
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if existing, ok := claimedInterfaces.Load(path); ok {
			if serial == existing.(string) || serial == interfaceInstance(path) {
				return nil, ErrInUse
			}
			continue
		}
		u, err := openWinUSB(path)
		if err != nil {
			if serial == interfaceInstance(path) || len(paths) == 1 {
				return nil, err
			}
			continue
		}
		if serial != u.serial(path) && serial != interfaceInstance(path) {
			u.Close()
			continue
		}
		if err := u.configure(); err != nil {
			u.Close()
			return nil, fmt.Errorf("AndroidのUSB転送を準備できません。ケーブルとUSBドライバーを確認してください: %w", err)
		}
		if err := ctx.Err(); err != nil {
			u.Close()
			return nil, err
		}
		u.path = path
		claimedInterfaces.Store(path, serial)
		return u, nil
	}
	return nil, errors.New("選択したAndroid端末が接続されていません。USBデバッグとUSBドライバーを確認してください")
}

func (u *usbWindows) configure() error {
	var descriptor [9]byte // USB_INTERFACE_DESCRIPTOR for alternate setting zero.
	if ok, _, err := winUSBQueryInterface.Call(u.handle, 0, uintptr(unsafe.Pointer(&descriptor[0]))); ok == 0 {
		return err
	}
	if descriptor[5] != 0xff || descriptor[6] != 0x42 || descriptor[7] != 1 {
		return errors.New("USBインターフェースがADBに対応していません")
	}
	for index := 0; index < int(descriptor[4]); index++ {
		var pipe struct { // WINUSB_PIPE_INFORMATION
			kind      int32
			id        uint8
			maxPacket uint16
			interval  uint8
		}
		if ok, _, err := winUSBQueryPipe.Call(u.handle, 0, uintptr(index), uintptr(unsafe.Pointer(&pipe))); ok == 0 {
			return err
		}
		if pipe.kind != pipeBulk {
			continue
		}
		if pipe.id&0x80 != 0 {
			u.in, u.inPacket = pipe.id, int(pipe.maxPacket)
		} else {
			u.out = pipe.id
		}
	}
	if u.in == 0 || u.out == 0 || u.inPacket == 0 {
		return errors.New("ADBのUSB転送路が見つかりません")
	}
	timeout := uint32(5000)
	for _, pipe := range []uint8{u.in, u.out} {
		// Clear a stalled endpoint left by an interrupted session.
		if ok, _, err := winUSBResetPipe.Call(u.handle, uintptr(pipe)); ok == 0 {
			return err
		}
		if ok, _, err := winUSBSetPipePolicy.Call(u.handle, uintptr(pipe), pipeTransferTimeout,
			unsafe.Sizeof(timeout), uintptr(unsafe.Pointer(&timeout))); ok == 0 {
			return err
		}
	}
	enabled := byte(1)
	ok, _, err := winUSBSetPipePolicy.Call(u.handle, uintptr(u.out), shortPacketTerminate,
		unsafe.Sizeof(enabled), uintptr(unsafe.Pointer(&enabled)))
	if ok == 0 {
		return err
	}
	return nil
}

func (u *usbWindows) Close() {
	if u.path != "" {
		claimedInterfaces.Delete(u.path)
	}
	winUSBFree.Call(u.handle)
	windows.CloseHandle(u.file)
}

func (u *usbWindows) Abort() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.aborted = true
	_ = windows.CancelIoEx(u.file, nil)
}

func (u *usbWindows) transfer(proc *windows.LazyProc, pipe uint8, buffer []byte) (int, error) {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(event)
	overlapped := windows.Overlapped{HEvent: event}
	var pinned runtime.Pinner
	pinned.Pin(&overlapped)
	pinned.Pin(&buffer[0])
	defer pinned.Unpin()

	u.mu.Lock()
	if u.aborted {
		u.mu.Unlock()
		return 0, context.Canceled
	}
	ok, _, err := proc.Call(u.handle, uintptr(pipe), uintptr(unsafe.Pointer(&buffer[0])),
		uintptr(len(buffer)), 0, uintptr(unsafe.Pointer(&overlapped)))
	u.mu.Unlock()
	if ok == 0 && !errors.Is(err, windows.ERROR_IO_PENDING) {
		return 0, err
	}
	var moved uint32
	if err := windows.GetOverlappedResult(u.file, &overlapped, &moved, true); err != nil {
		return 0, err
	}
	return int(moved), nil
}

func (u *usbWindows) Send(data []byte) error {
	moved, err := u.transfer(winUSBWrite, u.out, data)
	if err != nil {
		return fmt.Errorf("AndroidへUSBで送信できません。ケーブルを確認してください: %w", err)
	}
	if moved != len(data) {
		return ErrLength
	}
	return nil
}

func (u *usbWindows) Receive(n int) ([]byte, error) {
	packet := u.inPacket
	buffer := make([]byte, (n+packet-1)/packet*packet)
	got := 0
	for empty := 0; got < n; {
		size, err := u.transfer(winUSBRead, u.in, buffer[got:])
		switch {
		case errors.Is(err, windows.ERROR_SEM_TIMEOUT) && got == 0:
			return nil, ErrTimeout
		case err != nil:
			return nil, fmt.Errorf("AndroidからUSBで受信できません。ケーブルを確認してください: %w", err)
		case size == 0:
			empty++
			if empty > 2 {
				return nil, errors.New("AndroidからUSBで空の応答が続きました")
			}
		}
		got += size
	}
	if got != n {
		return nil, fmt.Errorf("%w: %d（期待値 %d）", ErrLength, got, n)
	}
	return buffer[:n], nil
}
