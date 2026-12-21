// 仕様: docs/spec/gallery.md、docs/spec/session-grouping.md、docs/spec/web-ui-migration.md#保守性と操作の仕上げ
package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"
	"github.com/yuki-untitled/omnishot/internal/library"
)

// 仕様: docs/spec/gallery.md、docs/spec/session-grouping.md
func (a *App) Rename(file, name string) error {
	done, err := a.begin("名前を変更中…")
	if err != nil {
		return err
	}
	defer done()
	return a.store.Rename(file, name)
}
func (a *App) RenameSession(id int, name string) error {
	done, err := a.begin("名前を変更中…")
	if err != nil {
		return err
	}
	defer done()
	a.store.RenameSession(id, name)
	return nil
}
func (a *App) Move(source, target string, newest bool) error {
	done, err := a.begin("並べ替え中…")
	if err != nil {
		return err
	}
	defer done()
	return a.store.Move(source, target, newest)
}
func (a *App) ResetOrder() error {
	done, err := a.begin("表示順を変更中…")
	if err != nil {
		return err
	}
	defer done()
	a.store.ResetOrder()
	return nil
}

// 仕様: docs/spec/bugs/LOCAL-052_Windowsで撮影画像の削除を確定しても削除されない.md
func (a *App) Delete(files []string) error {
	if len(files) == 0 {
		return nil
	}
	done, err := a.begin("削除を確認中…")
	if err != nil {
		return err
	}
	defer done()
	confirm, cancel := "削除", "キャンセル"
	if runtime.GOOS == "windows" {
		confirm, cancel = "Yes", "No"
	}
	choice, err := wr.MessageDialog(a.runtime, wr.MessageDialogOptions{Type: wr.QuestionDialog, Title: "画像を削除", Message: fmt.Sprintf("%d枚の画像を削除します。この操作は取り消せません。", len(files)), Buttons: []string{cancel, confirm}, DefaultButton: cancel, CancelButton: cancel})
	if err != nil || choice != confirm {
		return err
	}
	if err := a.ctx.Err(); err != nil {
		return err
	}
	return a.store.Delete(files)
}

func (a *App) Export(files []string, session int, png bool) error {
	if len(files) == 0 {
		return nil
	}
	done, err := a.begin("保存先を選択中…")
	if err != nil {
		return err
	}
	defer done()
	name, ext := "OmniShot.zip", "*.zip"
	if session >= 0 {
		// Session exports always use the complete session and its stored order.
		files = a.store.SessionFiles(session)
		for _, g := range a.store.Groups("すべて", false) {
			if g.Session.ID == session {
				name = g.Session.Label() + ".zip"
			}
		}
	}
	if png {
		if len(files) != 1 {
			return errors.New("PNG保存は1枚ずつ行ってください")
		}
		ext = "*.png"
		for _, g := range a.store.Groups("すべて", false) {
			for _, item := range g.Items {
				if item.File == files[0] {
					name = library.ExportName(item)
				}
			}
		}
	}
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 32 {
			return '_'
		}
		return r
	}, name)
	path, err := wr.SaveFileDialog(a.runtime, wr.SaveDialogOptions{Title: "画像を保存", DefaultFilename: name, Filters: []wr.FileFilter{{DisplayName: ext, Pattern: ext}}})
	if err != nil || path == "" {
		return err
	}
	if err := a.ctx.Err(); err != nil {
		return err
	}
	// Stage beside the destination so failures never truncate an existing export.
	f, err := os.CreateTemp(filepath.Dir(path), ".omnishot-export-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if png {
		var b []byte
		b, err = a.store.Read(files[0])
		if err == nil {
			_, err = f.Write(b)
		}
	} else {
		err = a.store.Export(f, files, session >= 0)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
