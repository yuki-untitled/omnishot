// 仕様: docs/spec/capture-performance.md#外部ツールを使う試験
package capture

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	bundle "github.com/yuki-untitled/omnishot"
	"github.com/yuki-untitled/omnishot/internal/device"
	"github.com/yuki-untitled/omnishot/internal/library"
	"golang.org/x/image/draw"
)

// 仕様: docs/spec/capture-performance.md#最終画像による追加確認
func scrcpyFinalDifference(low, full image.Image) float64 {
	scaled := image.NewNRGBA(low.Bounds())
	draw.CatmullRom.Scale(scaled, scaled.Bounds(), full, full.Bounds(), draw.Src, nil)
	a, b := comparisonImage(low), comparisonImage(scaled)
	var sum float64
	for i := range a {
		sum += math.Abs(float64(a[i]) - float64(b[i]))
	}
	return sum / float64(len(a))
}

// 仕様: docs/spec/capture-performance.md#外部ツールを使う試験
// Test-only transport: no audio/control, no display configuration, no product default changes.
type scrcpyProbe struct {
	mu        sync.Mutex
	frame     device.Frame
	err       error
	close     func()
	bytes     atomic.Int64
	packets   atomic.Int64
	packetAt  atomic.Int64
	writtenAt atomic.Int64
	ptsUS     atomic.Int64
}

// 仕様: docs/spec/capture-performance.md#外部ツールを使う試験
func (p *scrcpyProbe) diagnostic() map[string]any {
	f, err := p.latest()
	age := func(n int64) float64 {
		if n == 0 {
			return -1
		}
		return float64(time.Since(time.Unix(0, n))) / 1e6
	}
	r := map[string]any{"packets": p.packets.Load(), "video_bytes": p.bytes.Load(), "packet_age_ms": age(p.packetAt.Load()), "write_age_ms": age(p.writtenAt.Load()), "pts_us": p.ptsUS.Load(), "decoded": f.Sequence, "failed": err != nil}
	if f.Image != nil {
		r["width"], r["height"] = f.Image.Bounds().Dx(), f.Image.Bounds().Dy()
		r["decoded_age_ms"] = float64(time.Since(f.ReceivedAt)) / 1e6
	}
	return r
}

func (p *scrcpyProbe) latest() (device.Frame, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.frame, p.err
}

// 仕様: docs/spec/capture-performance.md#外部ツールを使う試験
func openScrcpyProbe(ctx context.Context, m *device.Manager, d device.Device, remote, decoder string, maxSize int) (*scrcpyProbe, error) {
	ctx, cancel := context.WithCancel(ctx)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		cancel()
		return nil, err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	scid := int(time.Now().UnixNano() & 0x7fffffff)
	socket := fmt.Sprintf("localabstract:scrcpy_%08x", scid)
	_, _, err = m.ADB(ctx, 5*time.Second, "-s", d.ID, "reverse", socket, "tcp:"+strconv.Itoa(port))
	if err != nil {
		listener.Close()
		cancel()
		return nil, fmt.Errorf("reverse setup failed")
	}
	remove := func() {
		c, end := context.WithTimeout(context.Background(), 5*time.Second)
		defer end()
		m.ADB(c, 5*time.Second, "-s", d.ID, "reverse", "--remove", socket)
	}
	p := &scrcpyProbe{}
	var conn net.Conn
	var server, ff *exec.Cmd
	var writer io.WriteCloser
	var readers sync.WaitGroup
	var once sync.Once
	p.close = func() {
		once.Do(func() {
			if conn != nil {
				conn.Close()
			}
			listener.Close()
			if writer != nil {
				writer.Close()
			}
			cancel()
			if ff != nil && ff.Process != nil {
				_ = ff.Wait()
			}
			if server != nil && server.Process != nil {
				_ = server.Wait()
			}
			readers.Wait()
			remove()
		})
	}
	options := []string{"-s", d.ID, "shell", "CLASSPATH=" + remote, "app_process", "/", "com.genymobile.scrcpy.Server", "5.1",
		fmt.Sprintf("scid=%08x", scid), "audio=false", "control=false", "power_on=false", "cleanup=false", "clipboard_autosync=false",
		"send_device_meta=false", "send_dummy_byte=false", "send_stream_meta=true", "send_frame_meta=true", "video_codec=h264",
		"max_size=" + strconv.Itoa(maxSize), "max_fps=30", "video_bit_rate=4000000", "log_level=error"}
	server = exec.CommandContext(ctx, filepath.Join(m.Bin, "adb"), options...)
	if err = server.Start(); err != nil {
		p.close()
		return nil, fmt.Errorf("server launch failed")
	}
	listener.(*net.TCPListener).SetDeadline(time.Now().Add(10 * time.Second))
	conn, err = listener.Accept()
	listener.Close()
	if err != nil {
		p.close()
		return nil, fmt.Errorf("server connection failed")
	}
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var codec [4]byte
	var session [12]byte
	if _, err = io.ReadFull(conn, codec[:]); err != nil || string(codec[:]) != "h264" {
		p.close()
		return nil, fmt.Errorf("invalid codec header")
	}
	if _, err = io.ReadFull(conn, session[:]); err != nil || binary.BigEndian.Uint32(session[:])>>31 != 1 {
		p.close()
		return nil, fmt.Errorf("invalid session header")
	}
	w, h := int(binary.BigEndian.Uint32(session[4:])), int(binary.BigEndian.Uint32(session[8:]))
	if w < 1 || h < 1 || w > maxSize || h > maxSize || w*h > 4_000_000 {
		p.close()
		return nil, fmt.Errorf("invalid video dimensions")
	}
	conn.SetReadDeadline(time.Time{})
	ff = exec.CommandContext(ctx, decoder, "-hide_banner", "-loglevel", "error", "-avioflags", "direct", "-probesize", "32", "-analyzeduration", "0", "-flags", "low_delay", "-threads", "1", "-f", "h264", "-raw_packet_size", "1", "-i", "pipe:0", "-fps_mode", "passthrough", "-threads", "1", "-flush_packets", "1", "-f", "rawvideo", "-pix_fmt", "rgba", "pipe:1")
	writer, err = ff.StdinPipe()
	if err != nil {
		p.close()
		return nil, err
	}
	output, err := ff.StdoutPipe()
	if err != nil {
		p.close()
		return nil, err
	}
	if err = ff.Start(); err != nil {
		p.close()
		return nil, fmt.Errorf("decoder launch failed")
	}
	fail := func() { p.mu.Lock(); p.err = fmt.Errorf("video transport or decoding stopped"); p.mu.Unlock() }
	readers.Add(2)
	go func() {
		defer readers.Done()
		defer writer.Close()
		for {
			var header [12]byte
			if _, e := io.ReadFull(conn, header[:]); e != nil {
				fail()
				return
			}
			flags := binary.BigEndian.Uint64(header[:])
			// Session changes/rotations invalidate this fixed-size diagnostic.
			if flags>>63 != 0 {
				fail()
				return
			}
			n := int64(binary.BigEndian.Uint32(header[8:]))
			if n < 1 || n > 8_000_000 {
				fail()
				return
			}
			payload := make([]byte, int(n))
			if _, e := io.ReadFull(conn, payload); e != nil {
				fail()
				return
			}
			p.bytes.Add(n + 12)
			p.packets.Add(1)
			p.packetAt.Store(time.Now().UnixNano())
			if flags&(uint64(1)<<62) == 0 {
				p.ptsUS.Store(int64(flags & ((uint64(1) << 61) - 1)))
			}
			if _, e := writer.Write(payload); e != nil {
				fail()
				return
			}
			p.writtenAt.Store(time.Now().UnixNano())
		}
	}()
	go func() {
		defer readers.Done()
		for {
			img := image.NewNRGBA(image.Rect(0, 0, w, h))
			if _, e := io.ReadFull(output, img.Pix); e != nil {
				fail()
				return
			}
			p.mu.Lock()
			p.frame = device.Frame{Image: img, Sequence: p.frame.Sequence + 1, ReceivedAt: time.Now()}
			p.mu.Unlock()
		}
	}()
	return p, nil
}

// 仕様: docs/spec/capture-performance.md#外部ツールを使う試験
func TestLiveScrcpyHybridCapture(t *testing.T) {
	if os.Getenv("OMNISHOT_PERF_SCRCPY") != "1" {
		t.Skip("explicit USB measurement with temporary scrcpy server")
	}
	serverPath, decoder := os.Getenv("OMNISHOT_SCRCPY_SERVER"), os.Getenv("OMNISHOT_FFMPEG")
	data, err := os.ReadFile(serverPath)
	if err != nil {
		t.Fatal("server missing")
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != "7adb82c9634e015df3b34d7eef44a2a0fde4cd2a5d302a886e438e47f15c1739" {
		t.Fatal("server hash mismatch")
	}
	if _, err = os.Stat(decoder); err != nil {
		t.Fatal("decoder missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	bin := t.TempDir()
	if err = bundle.ExtractTools(bin); err != nil {
		t.Fatal(err)
	}
	var fallbacks atomic.Int32
	m := &device.Manager{Bin: bin, Log: func(string) { fallbacks.Add(1) }}
	ds := m.Android(ctx, true)
	if len(ds) != 1 || ds[0].State != "device" {
		t.Fatal("requires exactly one authorized Android")
	}
	d := ds[0]
	size := func(c context.Context) string {
		out, _, err := m.ADB(c, 5*time.Second, "-s", d.ID, "shell", "wm", "size")
		if err != nil {
			t.Fatal("display check failed")
		}
		return strings.TrimSpace(string(out))
	}
	original := size(ctx)
	if original != "Physical size: 1080x2520" {
		t.Fatal("requires 1080x2520 without an override")
	}
	remote := fmt.Sprintf("/data/local/tmp/omnishot-probe-%d.jar", time.Now().UnixNano())
	defer func() {
		c, end := context.WithTimeout(context.Background(), 15*time.Second)
		defer end()
		_, _, err := m.ADB(c, 5*time.Second, "-s", d.ID, "shell", "rm", "-f", remote)
		if err != nil {
			t.Error("temporary device file cleanup failed")
		}
		out, _, err := m.ADB(c, 5*time.Second, "-s", d.ID, "shell", "test", "!", "-e", remote)
		if err != nil || len(out) != 0 {
			t.Error("temporary file removal not confirmed")
		}
		if size(c) != original {
			t.Error("display configuration changed")
		}
		img, err := m.Single(c, d)
		if err != nil || img.Bounds().Size() != image.Pt(1080, 2520) {
			t.Error("final dimensions failed")
			return
		}
		t.Log("CLEANUP temporary_device_file=removed display=unchanged final_image=1080x2520")
	}()
	if _, _, err = m.ADB(ctx, 10*time.Second, "-s", d.ID, "push", serverPath, remote); err != nil {
		t.Fatal("server push failed")
	}
	t.Log("scrcpy=5.1 decoder=external interval_ms=100 quiet_ms=300 final_difference_max=0.25 audio=false control=false")
	var rows []map[string]any
	mismatches := 0
	order := []int{0, 1890, 1260, 1260, 1890, 0, 1890, 0, 1260, 1260, 0, 1890, 0, 1260, 1890}
	if os.Getenv("OMNISHOT_SCRCPY_SMOKE") == "1" {
		order = []int{1890}
	}
	for index, maxSize := range order {
		func() {
			trial, end := context.WithTimeout(ctx, 20*time.Second)
			defer end()
			startup := time.Now()
			var probe *scrcpyProbe
			var stream *device.Stream
			var latest func() (device.Frame, error)
			var closeStream func()
			if maxSize == 0 {
				stream, err = m.OpenAndroidStreamForMeasurement(trial, d, true)
				if err != nil {
					t.Fatal(err)
				}
				latest = stream.Latest
				closeStream = stream.Close
			} else {
				probe, err = openScrcpyProbe(trial, m, d, remote, decoder, maxSize)
				if err != nil {
					t.Fatal(err)
				}
				latest = probe.latest
				closeStream = probe.close
			}
			var once sync.Once
			stop := func() { once.Do(closeStream) }
			defer stop()
			var frame device.Frame
			for {
				frame, err = latest()
				if err != nil {
					t.Fatal(err)
				}
				if frame.Image != nil {
					break
				}
				if !wait(trial, 10*time.Millisecond) {
					t.Fatal("no initial frame")
				}
			}
			startupMS := float64(time.Since(startup)) / 1e6
			t.Logf("trial=%d max_size=%d startup_ms=%.3f", index+1, maxSize, startupMS)
			if os.Getenv("OMNISHOT_SCRCPY_DIAGNOSTIC") == "1" && probe != nil {
				for sample := 0; sample < 8; sample++ {
					if !wait(trial, time.Second) {
						t.Fatal("diagnostic interrupted")
					}
					r := probe.diagnostic()
					r["elapsed_s"] = sample + 1
					b, _ := json.Marshal(r)
					t.Log("SCRCPY_DIAGNOSTIC " + string(b))
				}
				phase := time.Now()
				stop()
				t.Logf("diagnostic_stop_ms=%.3f", float64(time.Since(phase))/1e6)
				return
			}
			if !wait(trial, 2*time.Second) {
				t.Fatal("warmup interrupted")
			}
			compare := comparison{}
			stable := 0
			var seq uint64
			var baseline, lastChange time.Time
			observations, changes := 0, 0
			for {
				if !wait(trial, 100*time.Millisecond) {
					t.Logf("diagnostic sequence=%d observations=%d changes=%d frame_age_ms=%.3f quiet_ms=%.3f", frame.Sequence, observations, changes, float64(time.Since(frame.ReceivedAt))/1e6, float64(time.Since(lastChange))/1e6)
					if probe != nil {
						t.Logf("diagnostic video_bytes=%d", probe.bytes.Load())
					}
					t.Fatal("stability timeout")
				}
				frame, err = latest()
				if err != nil {
					t.Fatal(err)
				}
				if frame.Image == nil {
					continue
				}
				if frame.Sequence == seq {
					if maxSize != 0 && !lastChange.IsZero() && time.Since(lastChange) >= 300*time.Millisecond {
						break
					}
					continue
				}
				seq = frame.Sequence
				observations++
				at := time.Now()
				changed, comparable := compare.changed(frame.Image, false)
				if !comparable || changed {
					changes++
					baseline = at
					lastChange = at
					stable = 0
				} else {
					stable++
				}
				if maxSize == 0 && stable >= 3 {
					break
				}
				if maxSize != 0 && time.Since(lastChange) >= 300*time.Millisecond {
					break
				}
			}
			decision := time.Now()
			row := map[string]any{"trial": index + 1, "max_size": maxSize, "startup_ms": startupMS, "decision_ms": float64(decision.Sub(baseline)) / 1e6, "detection_width": frame.Image.Bounds().Dx(), "detection_height": frame.Image.Bounds().Dy()}
			if maxSize != 0 {
				low := frame.Image
				phase := time.Now()
				stop()
				row["stop_ms"] = float64(time.Since(phase)) / 1e6
				t.Logf("trial=%d decision_ms=%.3f stop_ms=%.3f", index+1, row["decision_ms"], row["stop_ms"])
				row["video_bytes"] = probe.bytes.Load()
				phase = time.Now()
				if os.Getenv("OMNISHOT_SCRCPY_FINAL_GZIP") == "1" {
					row["final_transport"] = "gzip"
					final, openErr := m.OpenAndroidStreamForMeasurement(trial, d, true)
					if openErr != nil {
						t.Fatal("final lossless stream failed")
					}
					func() {
						defer final.Close()
						for {
							f, readErr := final.Latest()
							if readErr != nil {
								err = readErr
								return
							}
							if f.Image != nil {
								frame.Image = f.Image
								return
							}
							if !wait(trial, 10*time.Millisecond) {
								err = trial.Err()
								return
							}
						}
					}()
				} else {
					row["final_transport"] = "png"
					frame.Image, err = m.Single(trial, d)
				}
				if err != nil {
					t.Fatal("final full-resolution acquisition failed")
				}
				row["final_acquire_ms"] = float64(time.Since(phase)) / 1e6
				phase = time.Now()
				difference := scrcpyFinalDifference(low, frame.Image)
				row["verify_ms"] = float64(time.Since(phase)) / 1e6
				row["final_difference"] = difference
				row["matched"] = difference <= 0.25
				if fallbacks.Load() != 0 {
					t.Fatal("fallback invalidates comparison")
				}
				if difference > 0.25 {
					mismatches++
					row["verified_elapsed_ms"] = float64(time.Since(baseline)) / 1e6
					row["saved"] = false
					rows = append(rows, row)
					b, _ := json.Marshal(row)
					t.Log("SCRCPY_TRIAL " + string(b))
					return
				}
			}
			if frame.Image.Bounds().Size() != image.Pt(1080, 2520) {
				t.Fatal("final image is not full resolution")
			}
			store, err := library.New(filepath.Join(t.TempDir(), "captures"))
			if err != nil {
				t.Fatal(err)
			}
			item, detail, err := store.SaveMeasured(frame.Image, "", library.Metadata{OS: d.OS, DeviceName: d.Name}, store.Begin())
			if err != nil || detail.MetadataFailed {
				t.Fatal("save failed")
			}
			row["total_ms"] = float64(time.Since(baseline)) / 1e6
			row["png_ms"] = float64(detail.PNG) / 1e6
			row["metadata_ms"] = float64(detail.Metadata) / 1e6
			f, err := os.Open(filepath.Join(store.Dir, item.File))
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := png.DecodeConfig(f)
			f.Close()
			if err != nil || cfg.Width != 1080 || cfg.Height != 2520 {
				t.Fatal("saved PNG dimensions failed")
			}
			row["saved_width"], row["saved_height"] = cfg.Width, cfg.Height
			row["saved"] = true
			stop()
			if fallbacks.Load() != 0 {
				t.Fatal("fallback invalidates comparison")
			}
			rows = append(rows, row)
			b, _ := json.Marshal(row)
			t.Log("SCRCPY_TRIAL " + string(b))
		}()
	}
	b, _ := json.Marshal(rows)
	t.Log("SCRCPY_RESULTS " + string(b))
	if mismatches > 0 {
		t.Errorf("final verification mismatches=%d; unsuccessful trials are not saved", mismatches)
	}
}
