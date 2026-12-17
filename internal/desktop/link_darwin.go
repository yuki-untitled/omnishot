// 仕様: docs/spec/web-ui-migration.md#受入基準
// WailsのmacOS保存ダイアログが参照するUTTypeをリンクする。
package desktop

/*
#cgo LDFLAGS: -framework UniformTypeIdentifiers
*/
import "C"
