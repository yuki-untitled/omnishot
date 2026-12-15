// 仕様: docs/spec/update-notification.md
package update

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

var versionPattern = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func version(s string) ([3]uint64, bool) {
	var result [3]uint64
	m := versionPattern.FindStringSubmatch(s)
	if m == nil {
		return result, false
	}
	for i := range result {
		v, e := strconv.ParseUint(m[i+1], 10, 64)
		if e != nil {
			return result, false
		}
		result[i] = v
	}
	return result, true
}

type Release struct {
	Tag   string `json:"tag_name"`
	URL   string `json:"html_url"`
	Draft bool   `json:"draft"`
	Pre   bool   `json:"prerelease"`
}

func Check(ctx context.Context, current string) *Release {
	old, ok := version(current)
	if !ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://api.github.com/repos/yuki-untitled/omnishot/releases/latest", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "OmniShot/"+current)
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return nil
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return nil
	}
	var release Release
	if json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&release) != nil || release.Draft || release.Pre {
		return nil
	}
	next, ok := version(release.Tag)
	if !ok {
		return nil
	}
	newer := false
	for i := 0; i < 3; i++ {
		if next[i] != old[i] {
			newer = next[i] > old[i]
			break
		}
	}
	if !newer {
		return nil
	}
	u, err := url.Parse(release.URL)
	if err != nil || u.Scheme != "https" || u.Host != "github.com" || u.User != nil || u.Path != "/yuki-untitled/omnishot/releases/tag/"+release.Tag {
		return nil
	}
	return &release
}
