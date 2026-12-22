// Package usbadb is a probe for a single screenshot without an ADB server.
// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
package usbadb

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/x509"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
)

const (
	cmdCNXN = 0x4e584e43
	cmdAUTH = 0x48545541
	cmdOPEN = 0x4e45504f
	cmdOKAY = 0x59414b4f
	cmdCLSE = 0x45534c43
	cmdWRTE = 0x45545257
	cmdSTLS = 0x534c5453

	authToken     = 1
	authSignature = 2
	authPublicKey = 3

	version    = 0x01000001
	maxPayload = 256 * 1024
	localID    = 1
)

// Transport moves one ADB packet part (header or payload) at a time.
type Transport interface {
	Send([]byte) error
	// Receive returns exactly n bytes.
	Receive(n int) ([]byte, error)
}

// ErrLength reports a transfer that does not have the expected size.
var ErrLength = errors.New("USBの応答の長さが不正です")

var errHeader = errors.New("ADBの応答ヘッダーが不正です")

type message struct {
	command, arg0, arg1 uint32
	data                []byte
}

func send(t Transport, command, arg0, arg1 uint32, data []byte) error {
	var sum uint32
	for _, b := range data {
		sum += uint32(b)
	}
	header := make([]byte, 24)
	for i, v := range []uint32{command, arg0, arg1, uint32(len(data)), sum, ^command} {
		binary.LittleEndian.PutUint32(header[i*4:], v)
	}
	if err := t.Send(header); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	return t.Send(data)
}

func receive(t Transport) (message, error) {
	header, err := t.Receive(24)
	if err != nil {
		return message{}, err
	}
	word := func(i int) uint32 { return binary.LittleEndian.Uint32(header[i*4:]) }
	m := message{command: word(0), arg0: word(1), arg1: word(2)}
	if word(5) != ^m.command || word(3) > maxPayload {
		return message{}, errHeader
	}
	if n := int(word(3)); n > 0 {
		if m.data, err = t.Receive(n); err != nil {
			return message{}, err
		}
	}
	return m, nil
}

// ParseKey reads the PEM private key that the ADB CLI created.
func ParseKey(data []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("ADB鍵を読み取れません")
	}
	if key, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		if k, ok := key.(*rsa.PrivateKey); ok {
			return k, nil
		}
		return nil, errors.New("ADB鍵がRSAではありません")
	}
	return x509.ParsePKCS1PrivateKey(block.Bytes)
}

// Connect authenticates with an already authorized key. It never offers the public key,
// so the device does not show a permission dialog.
func Connect(ctx context.Context, t Transport, key *rsa.PrivateKey) error {
	_, err := Handshake(ctx, t, key)
	return err
}

// ErrUnauthorized reports that the device did not accept the key.
var ErrUnauthorized = errors.New("端末がADB鍵を受け付けません")

// Handshake is Connect that also returns the banner, which names the model.
func Handshake(ctx context.Context, t Transport, key *rsa.PrivateKey) (string, error) {
	if err := send(t, cmdCNXN, version, maxPayload, []byte("host::\x00")); err != nil {
		return "", err
	}
	signed := false
	// Packets left over from the previous owner of the interface are skipped.
	for skipped := 0; skipped < 16; {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		m, err := receive(t)
		if errors.Is(err, ErrLength) || errors.Is(err, errHeader) {
			skipped++ // for example the payload of a packet whose header was already read
			continue
		}
		if err != nil {
			return "", err
		}
		switch {
		case m.command == cmdCNXN:
			return string(m.data), nil
		case m.command == cmdAUTH && m.arg0 == authToken:
			if signed {
				return "", ErrUnauthorized
			}
			if len(m.data) != 20 {
				return "", errors.New("認証トークンの長さが不正です")
			}
			// The token is signed as if it were a SHA-1 digest.
			signature, err := rsa.SignPKCS1v15(nil, key, crypto.SHA1, m.data)
			if err != nil {
				return "", err
			}
			if err := send(t, cmdAUTH, authSignature, 0, signature); err != nil {
				return "", err
			}
			signed = true
		case m.command == cmdSTLS:
			return "", errors.New("端末がTLS接続を要求しました")
		default:
			skipped++
		}
	}
	return "", errors.New("ADBの接続応答がありません")
}

// Exec runs one exec: service and returns its whole output.
func Exec(ctx context.Context, t Transport, service string, limit int) ([]byte, error) {
	if err := send(t, cmdOPEN, localID, 0, []byte(service+"\x00")); err != nil {
		return nil, err
	}
	var out []byte
	var remote uint32
	for {
		// Cancelling tells the device to close the stream instead of abandoning a transfer,
		// which would leave the next connection unanswered.
		if ctx.Err() != nil && remote != 0 {
			if err := send(t, cmdCLSE, localID, remote, nil); err != nil {
				return nil, err
			}
			return nil, ctx.Err()
		}
		m, err := receive(t)
		if err != nil {
			return nil, err
		}
		if m.arg1 != localID {
			continue // another stream, for example one left open by the previous owner
		}
		switch m.command {
		case cmdOKAY:
			remote = m.arg0
		case cmdWRTE:
			if remote == 0 || m.arg0 != remote {
				return nil, errors.New("ADBの応答順が不正です")
			}
			if len(out)+len(m.data) > limit {
				return nil, errors.New("ADBの応答が上限を超えました")
			}
			out = append(out, m.data...)
			if err := send(t, cmdOKAY, localID, remote, nil); err != nil {
				return nil, err
			}
		case cmdCLSE:
			if remote == 0 {
				return nil, fmt.Errorf("端末が要求を拒否しました: %s", service)
			}
			if err := send(t, cmdCLSE, localID, remote, nil); err != nil {
				return nil, err
			}
			return out, nil
		}
	}
}
