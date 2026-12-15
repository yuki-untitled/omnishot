// 仕様: docs/spec/device-selection.md（USB端末のみ検出）
package device

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"runtime"
	"time"
)

// usbConnections reads usbmuxd's XML plist without invoking system Python.
func usbConnections(ctx context.Context) (map[string]string, error) {
	network, address := "unix", "/var/run/usbmuxd"
	if runtime.GOOS == "windows" {
		network, address = "tcp", "127.0.0.1:27015"
	}
	conn, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	body := []byte(`<?xml version="1.0"?><plist version="1.0"><dict><key>MessageType</key><string>ListDevices</string><key>ClientVersionString</key><string>OmniShot</string><key>ProgName</key><string>OmniShot</string><key>kLibUSBMuxVersion</key><integer>3</integer></dict></plist>`)
	packet := make([]byte, 16+len(body))
	binary.LittleEndian.PutUint32(packet, uint32(len(packet)))
	binary.LittleEndian.PutUint32(packet[4:], 1)
	binary.LittleEndian.PutUint32(packet[8:], 8)
	binary.LittleEndian.PutUint32(packet[12:], 1)
	copy(packet[16:], body)
	if _, err = io.Copy(conn, bytes.NewReader(packet)); err != nil {
		return nil, err
	}
	h := make([]byte, 16)
	if _, err = io.ReadFull(conn, h); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(h)
	if n < 16 || n > 4<<20 {
		return nil, fmt.Errorf("usbmuxd: invalid length")
	}
	raw := make([]byte, int(n)-16)
	if _, err = io.ReadFull(conn, raw); err != nil {
		return nil, err
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var root any
	for {
		tok, e := dec.Token()
		if e != nil {
			return nil, e
		}
		if start, ok := tok.(xml.StartElement); ok && start.Name.Local == "dict" {
			root, err = plistValue(dec, start)
			break
		}
	}
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	dict, _ := root.(map[string]any)
	list, _ := dict["DeviceList"].([]any)
	for _, v := range list {
		d, _ := v.(map[string]any)
		p, _ := d["Properties"].(map[string]any)
		id, _ := p["SerialNumber"].(string)
		kind, _ := p["ConnectionType"].(string)
		if result[id] != "USB" {
			result[id] = kind
		}
	}
	return result, nil
}
func plistValue(d *xml.Decoder, start xml.StartElement) (any, error) {
	switch start.Name.Local {
	case "dict":
		values := map[string]any{}
		key := ""
		for {
			tok, err := d.Token()
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.EndElement:
				if t.Name == start.Name {
					return values, nil
				}
			case xml.StartElement:
				if t.Name.Local == "key" {
					if err = d.DecodeElement(&key, &t); err != nil {
						return nil, err
					}
				} else {
					v, e := plistValue(d, t)
					if e != nil {
						return nil, e
					}
					values[key] = v
				}
			}
		}
	case "array":
		values := []any{}
		for {
			tok, err := d.Token()
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.EndElement:
				if t.Name == start.Name {
					return values, nil
				}
			case xml.StartElement:
				v, e := plistValue(d, t)
				if e != nil {
					return nil, e
				}
				values = append(values, v)
			}
		}
	default:
		var s string
		err := d.DecodeElement(&s, &start)
		return s, err
	}
}
