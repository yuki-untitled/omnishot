// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
package device

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
)

// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
func readADBServer(ctx context.Context, conn net.Conn, serial, service string, limit int64) (data []byte, err error) {
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	defer func() {
		if ctx.Err() != nil {
			data, err = nil, ctx.Err()
		}
	}()

	if serial != "" {
		if err := sendADBServer(conn, "host:transport:"+serial); err != nil {
			return nil, err
		}
	}
	if err := sendADBServer(conn, service); err != nil {
		return nil, err
	}
	if limit == 0 {
		return readADBPacket(conn)
	}
	data, err = io.ReadAll(io.LimitReader(conn, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("ADBの応答が上限を超えました")
	}
	return data, nil
}

func sendADBServer(conn io.ReadWriter, request string) error {
	if len(request) > 0xffff {
		return errors.New("ADBの要求が長すぎます")
	}
	wire := fmt.Sprintf("%04x%s", len(request), request)
	n, err := io.WriteString(conn, wire)
	if err != nil {
		return err
	}
	if n != len(wire) {
		return io.ErrShortWrite
	}
	var status [4]byte
	if _, err := io.ReadFull(conn, status[:]); err != nil {
		return err
	}
	switch string(status[:]) {
	case "OKAY":
		return nil
	case "FAIL":
		message, err := readADBPacket(conn)
		if err != nil {
			return err
		}
		return fmt.Errorf("ADB: %s", message)
	default:
		return fmt.Errorf("ADBから不明な応答を受信しました: %q", status)
	}
}

func readADBPacket(r io.Reader) ([]byte, error) {
	var size [4]byte
	if _, err := io.ReadFull(r, size[:]); err != nil {
		return nil, err
	}
	n, err := strconv.ParseUint(string(size[:]), 16, 16)
	if err != nil {
		return nil, err
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(r, payload); err != nil {
		return nil, err
	}
	return payload, nil
}
