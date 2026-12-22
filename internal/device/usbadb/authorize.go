// 仕様: docs/spec/android-direct-connection.md#端末の許可
package usbadb

import (
	"context"
	"crypto"
	"crypto/rsa"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math/big"
)

// ErrTimeout reports that nothing arrived before the transfer timed out.
var ErrTimeout = errors.New("USBの受信が時間切れです")

// PublicKey encodes a 2048-bit key the way Android stores authorized keys.
func PublicKey(key *rsa.PublicKey, comment string) (string, error) {
	const size = 256
	if key.N.BitLen() != size*8 {
		return "", errors.New("RSA鍵の長さは2048ビットにしてください")
	}
	// Layout: word count, -1/n mod 2^32, modulus, R^2 mod n, exponent; little-endian.
	out := make([]byte, 4+4+size+size+4)
	word := new(big.Int).Lsh(big.NewInt(1), 32)
	inverse := new(big.Int).ModInverse(new(big.Int).Mod(key.N, word), word)
	little := func(dst []byte, v *big.Int) {
		for i, b := range v.FillBytes(make([]byte, size)) {
			dst[size-1-i] = b
		}
	}
	rr := new(big.Int).Lsh(big.NewInt(1), size*8*2)
	binary.LittleEndian.PutUint32(out, size/4)
	binary.LittleEndian.PutUint32(out[4:], uint32(new(big.Int).Sub(word, inverse).Uint64()))
	little(out[8:], key.N)
	little(out[8+size:], rr.Mod(rr, key.N))
	binary.LittleEndian.PutUint32(out[8+2*size:], uint32(key.E))
	return base64.StdEncoding.EncodeToString(out) + " " + comment, nil
}

// Authorize connects and, if the key is unknown, offers its public key, which makes the
// device ask the user. It waits for the answer until ctx is done. asked reports whether
// the public key had to be sent.
func Authorize(ctx context.Context, t Transport, key *rsa.PrivateKey, comment string, onAsk func()) (asked bool, err error) {
	public, err := PublicKey(&key.PublicKey, comment)
	if err != nil {
		return false, err
	}
	if err := send(t, cmdCNXN, version, maxPayload, []byte("host::\x00")); err != nil {
		return false, err
	}
	signed := false
	for skipped := 0; skipped < 16; {
		if err := ctx.Err(); err != nil {
			return asked, err
		}
		m, err := receive(t)
		switch {
		case errors.Is(err, ErrTimeout) && asked:
			continue // the dialog is still open
		case errors.Is(err, ErrLength) || errors.Is(err, errHeader):
			skipped++
			continue
		case err != nil:
			return asked, err
		}
		switch {
		case m.command == cmdCNXN:
			return asked, nil
		case m.command == cmdAUTH && m.arg0 == authToken && len(m.data) == 20:
			if !signed {
				signature, err := rsa.SignPKCS1v15(nil, key, crypto.SHA1, m.data)
				if err != nil {
					return asked, err
				}
				if err := send(t, cmdAUTH, authSignature, 0, signature); err != nil {
					return asked, err
				}
				signed = true
			} else if !asked {
				if err := send(t, cmdAUTH, authPublicKey, 0, []byte(public+"\x00")); err != nil {
					return asked, err
				}
				asked = true
				onAsk()
			}
		default:
			skipped++
		}
	}
	return asked, errors.New("ADBの接続応答がありません")
}
