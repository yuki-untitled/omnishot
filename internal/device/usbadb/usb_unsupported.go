//go:build !(darwin && cgo) && !(windows && amd64)

// 仕様: docs/spec/android-direct-connection.md#配布物
package usbadb

import (
	"context"
	"errors"
)

var errUnsupported = errors.New("このビルドではAndroidのUSB直接接続を使用できません")

const Supported = false

func Devices() ([]string, error) { return nil, errUnsupported }

func Open(context.Context, string) (Link, error) { return nil, errUnsupported }
