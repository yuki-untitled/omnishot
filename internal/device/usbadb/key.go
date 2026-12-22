// 仕様: docs/spec/android-direct-connection.md#認証に使う鍵
package usbadb

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Key uses the user's existing ADB key, or stores an OmniShot key using owner-only permissions.
func Key(config string) (*rsa.PrivateKey, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, errors.New("ADB鍵の保存場所を取得できません")
	}
	data, err := os.ReadFile(filepath.Join(home, ".android", "adbkey"))
	if err == nil {
		return ParseKey(data)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("ADBの既存の鍵を読み取れません")
	}
	path := filepath.Join(config, "adbkey")
	if config == "" {
		return nil, errors.New("OmniShotの鍵の保存場所を取得できません")
	}
	data, err = os.ReadFile(path)
	if err == nil {
		return ParseKey(data)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("OmniShotの鍵を読み取れません")
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	file, err := createPrivateKeyTemp(config)
	if err != nil {
		return nil, errors.New("OmniShotの鍵を保存できません")
	}
	defer os.Remove(file.Name())
	writeErr := pem.Encode(file, &pem.Block{Type: "PRIVATE KEY", Bytes: der})
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		return nil, errors.New("OmniShotの鍵を保存できません")
	}
	// Publish the complete key without replacing one written by another instance.
	if err := os.Link(file.Name(), path); errors.Is(err, fs.ErrExist) {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, errors.New("OmniShotの鍵を読み取れません")
		}
		return ParseKey(data)
	} else if err != nil {
		return nil, errors.New("OmniShotの鍵を保存できません")
	}
	return key, nil
}
