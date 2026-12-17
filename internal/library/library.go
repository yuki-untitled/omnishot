// 仕様: docs/spec/gallery.md、docs/spec/session-grouping.md、docs/spec/capture-metadata.md
package library

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

type Metadata struct {
	CapturedAt string `json:"capturedAt"`
	DeviceName string `json:"deviceName"`
	OS         string `json:"os"`
	OSVersion  string `json:"osVersion"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
	Manual     bool   `json:"manual"`
}
type Item struct {
	File, Name string
	At         time.Time
	Session    int
	Meta       Metadata
}
type Session struct {
	ID      int
	Name    string
	Started time.Time
	Order   []string
}

func (s Session) Label() string {
	if s.ID == 0 {
		return "未分類"
	}
	if s.Name != "" {
		return s.Name
	}
	return fmt.Sprintf("セッション %d", s.ID)
}

type Group struct {
	Session Session
	Items   []Item
}

// 仕様: docs/spec/capture-metadata.md#保存処理の性能
// Buffers remain GC-reclaimable; compression remains at the default level.
type pngBufferPool struct{ sync.Pool }

func (p *pngBufferPool) Get() *png.EncoderBuffer {
	if b := p.Pool.Get(); b != nil {
		return b.(*png.EncoderBuffer)
	}
	return new(png.EncoderBuffer)
}
func (p *pngBufferPool) Put(b *png.EncoderBuffer) { p.Pool.Put(b) }

// 仕様: docs/spec/capture-performance.md#改善段階2〜4の計測
// Phase endpoints; UI notification and rendering are outside Store.
type SaveTiming struct {
	MetadataFailed              bool
	LockWait, PNG, Metadata     time.Duration
	LockedAt, PNGAt, MetadataAt time.Time
}

type Store struct {
	pngBuffers pngBufferPool
	mu         sync.RWMutex
	Dir        string
	items      map[string]Item
	sessions   map[int]Session
	next       int
	Warning    func(error)
}

func New(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &Store{Dir: dir, items: map[string]Item{}, sessions: map[int]Session{}}, nil
}
func (s *Store) Begin() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	s.sessions[s.next] = Session{ID: s.next, Started: time.Now()}
	return s.next
}
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}
func (s *Store) RenameSession(id int, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == 0 {
		return
	}
	v, ok := s.sessions[id]
	if !ok {
		return
	}
	v.Name = string([]rune(clean(name))[:min(len([]rune(clean(name))), 50)])
	s.sessions[id] = v
}
func (s *Store) Rename(file, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.items[file]
	if !ok {
		return os.ErrNotExist
	}
	v.Name = clean(name)
	s.items[file] = v
	return s.persist()
}
func (s *Store) persist() error {
	data, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.Dir, ".metadata.tmp")
	if err = os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.Dir, "metadata.json"))
}
func (s *Store) Save(img image.Image, prefix string, meta Metadata, session int) (Item, error) {
	return s.save(img, prefix, meta, session, nil)
}

// 仕様: docs/spec/capture-performance.md#改善段階2〜4の計測
func (s *Store) SaveMeasured(img image.Image, prefix string, meta Metadata, session int) (Item, SaveTiming, error) {
	var timing SaveTiming
	item, err := s.save(img, prefix, meta, session, &timing)
	return item, timing, err
}

// 仕様: docs/spec/capture-metadata.md#保存処理の性能
func (s *Store) save(img image.Image, prefix string, meta Metadata, session int, timing *SaveTiming) (Item, error) {
	var started time.Time
	if timing != nil {
		started = time.Now()
	}
	s.mu.Lock()
	if timing != nil {
		timing.LockedAt = time.Now()
		timing.LockWait = timing.LockedAt.Sub(started)
	}
	defer s.mu.Unlock()
	at := time.Now()
	meta.CapturedAt = at.Format("2006-01-02 15:04:05")
	meta.Width = img.Bounds().Dx()
	meta.Height = img.Bounds().Dy()
	marker := ""
	if meta.Manual {
		marker = "Manual_"
	}
	prefix = zipName(prefix)
	prefix = strings.TrimSuffix(prefix, ".png")
	if prefix != "" {
		prefix += "_"
	}
	base := prefix + marker + meta.OS + "_" + at.Format("20060102_150405")
	file := base + ".png"
	var f *os.File
	var err error
	for n := 1; ; n++ {
		f, err = os.OpenFile(filepath.Join(s.Dir, file), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			file = fmt.Sprintf("%s_%03d.png", base, n)
			continue
		}
		break
	}
	if err != nil {
		return Item{}, err
	}
	if timing != nil {
		started = time.Now()
	}
	encoder := png.Encoder{BufferPool: &s.pngBuffers}
	err = encoder.Encode(f, img)
	closeErr := f.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(filepath.Join(s.Dir, file))
		return Item{}, err
	}
	if timing != nil {
		timing.PNGAt = time.Now()
		timing.PNG = timing.PNGAt.Sub(started)
	}
	item := Item{File: file, At: at, Session: session, Meta: meta}
	s.items[file] = item
	// Metadata failure must not invalidate an already written image.
	if timing != nil {
		started = time.Now()
	}
	metadataErr := s.persist()
	if timing != nil {
		timing.MetadataAt = time.Now()
		timing.Metadata = timing.MetadataAt.Sub(started)
		timing.MetadataFailed = metadataErr != nil
	}
	if metadataErr != nil && s.Warning != nil {
		s.Warning(metadataErr)
	}
	if v, ok := s.sessions[session]; ok && len(v.Order) > 0 {
		v.Order = append(v.Order, file)
		s.sessions[session] = v
	}
	return item, nil
}
func safeFile(file string) bool {
	return file != "" && file != "." && file != ".." && !strings.ContainsAny(file, "/\\") && strings.IndexFunc(file, unicode.IsControl) < 0 && strings.HasSuffix(strings.ToLower(file), ".png")
}
func (s *Store) path(file string) (string, error) {
	if !safeFile(file) {
		return "", fmt.Errorf("不正な画像名")
	}
	p := filepath.Join(s.Dir, file)
	info, err := os.Lstat(p)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("画像ファイルではありません")
	}
	return p, nil
}

// 仕様: docs/spec/gallery.md#縮小画像の再利用
// Validate membership and the original file without reading its contents.
func (s *Store) Check(file string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.items[file]; !ok {
		return os.ErrNotExist
	}
	_, err := s.path(file)
	return err
}

func (s *Store) Read(file string) ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.items[file]; !ok {
		return nil, os.ErrNotExist
	}
	p, e := s.path(file)
	if e != nil {
		return nil, e
	}
	return os.ReadFile(p)
}
func (s *Store) Delete(files []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	paths := make([]string, len(files))
	for i, file := range files {
		if _, ok := s.items[file]; !ok {
			return os.ErrNotExist
		}
		p, err := s.path(file)
		if err != nil {
			return err
		}
		paths[i] = p
	}
	for i, p := range paths {
		if err := os.Remove(p); err != nil {
			return err
		}
		delete(s.items, files[i])
	}
	return s.persist()
}
func (s *Store) Groups(filter string, newest bool) []Group {
	s.mu.RLock()
	defer s.mu.RUnlock()
	groups := map[int][]Item{}
	for _, item := range s.items {
		if filter != "すべて" && filter != "" && item.Meta.OS != filter {
			continue
		}
		groups[item.Session] = append(groups[item.Session], item)
	}
	ids := make([]int, 0, len(groups))
	for id := range groups {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if ids[i] == 0 {
			return false
		}
		if ids[j] == 0 {
			return true
		}
		if newest {
			return ids[i] > ids[j]
		}
		return ids[i] < ids[j]
	})
	result := make([]Group, 0, len(ids))
	for _, id := range ids {
		items := groups[id]
		session := s.sessions[id]
		rank := map[string]int{}
		for i, file := range session.Order {
			rank[file] = i + 1
		}
		sort.Slice(items, func(i, j int) bool {
			a, b := items[i], items[j]
			if len(rank) > 0 {
				ra, rb := rank[a.File], rank[b.File]
				if ra == 0 {
					ra = len(rank) + 1
				}
				if rb == 0 {
					rb = len(rank) + 1
				}
				if ra != rb {
					return ra < rb
				}
			}
			if a.At.Equal(b.At) {
				if newest {
					return a.File > b.File
				}
				return a.File < b.File
			}
			if newest {
				return a.At.After(b.At)
			}
			return a.At.Before(b.At)
		})
		result = append(result, Group{session, items})
	}
	return result
}
func (s *Store) ResetOrder() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, v := range s.sessions {
		v.Order = nil
		s.sessions[id] = v
	}
}
func (s *Store) Move(source, target string, newest bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.items[source]
	b, exists := s.items[target]
	if !ok || !exists || a.Session == 0 || a.Session != b.Session || source == target {
		return fmt.Errorf("同じセッション内だけで並べ替えられます")
	}
	session := s.sessions[a.Session]
	var items []Item
	for _, v := range s.items {
		if v.Session == a.Session {
			items = append(items, v)
		}
	}
	ranks := map[string]int{}
	for i, f := range session.Order {
		ranks[f] = i + 1
	}
	sort.Slice(items, func(i, j int) bool {
		if len(ranks) > 0 {
			ri, rj := ranks[items[i].File], ranks[items[j].File]
			if ri != rj {
				return ri < rj
			}
		}
		if newest {
			return items[i].At.After(items[j].At)
		}
		return items[i].At.Before(items[j].At)
	})
	sourceIndex, targetIndex := -1, -1
	for i, v := range items {
		if v.File == source {
			sourceIndex = i
		}
		if v.File == target {
			targetIndex = i
		}
	}
	session.Order = nil
	for _, v := range items {
		if v.File == source {
			continue
		}
		if v.File == target && sourceIndex > targetIndex {
			session.Order = append(session.Order, source)
		}
		session.Order = append(session.Order, v.File)
		if v.File == target && sourceIndex < targetIndex {
			session.Order = append(session.Order, source)
		}
	}
	s.sessions[a.Session] = session
	return nil
}
func zipName(s string) string {
	return clean(strings.Map(func(r rune) rune {
		if strings.ContainsRune("/\\:", r) || unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}
func ExportName(item Item) string {
	name := item.Name
	if name == "" {
		name = item.File
	}
	name = zipName(name)
	if strings.HasSuffix(strings.ToLower(name), ".png") {
		name = name[:len(name)-4]
	}
	name = strings.Trim(name, ". ")
	if name == "" {
		name = "image"
	}
	return name + ".png"
}
func (s *Store) Export(w io.Writer, files []string, numbered bool) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	// Validate the complete input before writing any ZIP entry (LOCAL-009).
	for _, file := range files {
		if _, ok := s.items[file]; !ok {
			return os.ErrNotExist
		}
		if _, err := s.path(file); err != nil {
			return err
		}
	}
	archive := zip.NewWriter(w)
	names := map[string]int{}
	for i, file := range files {
		item := s.items[file]
		name := ExportName(item)
		if numbered {
			name = fmt.Sprintf("%03d_%s", i+1, name)
		}
		base := strings.TrimSuffix(name, ".png")
		for n := 1; names[strings.ToLower(name)] > 0; n++ {
			name = fmt.Sprintf("%s_%d.png", base, n)
		}
		names[strings.ToLower(name)]++
		entry, err := archive.Create(name)
		if err != nil {
			archive.Close()
			return err
		}
		p, _ := s.path(file)
		f, err := os.Open(p)
		if err != nil {
			archive.Close()
			return err
		}
		_, err = io.Copy(entry, f)
		f.Close()
		if err != nil {
			archive.Close()
			return err
		}
	}
	return archive.Close()
}
func (s *Store) SessionFiles(id int) []string {
	// Export follows chronological order unless the user explicitly reordered the session.
	groups := s.Groups("すべて", false)
	for _, group := range groups {
		if group.Session.ID == id {
			var files []string
			for _, item := range group.Items {
				files = append(files, item.File)
			}
			return files
		}
	}
	return nil
}
