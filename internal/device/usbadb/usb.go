// 仕様: docs/spec/android-direct-connection.md#接続方法の選択
package usbadb

import "errors"

var ErrInUse = errors.New("Android端末のUSB接続を別のアプリが使っています")

type Link interface {
	Transport
	Abort()
	Close()
}
