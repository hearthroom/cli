package media

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/hearthroom/cli/internal/api"
)

// Confirm checks the owner's current listing and the actual served bytes.
// A local state URL or a digest-looking filename alone is not a receipt.
func (c Capabilities) Confirm(ctx context.Context, client *api.Client, relative, raw string, f FileCheck, origins []string) bool {
	if c.LibraryPrefix == "" || raw != c.LibraryPrefix+"/"+escapePath(relative) || checkLibraryPath(relative) != nil {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || path.Clean(u.Path) != u.Path ||
		!slices.Contains(origins, u.Scheme+"://"+u.Host) {
		return false
	}
	for page := 1; ; page++ {
		var res struct {
			Data struct {
				Total     int
				ImageList []struct {
					ImageURL string
					ByteSize int64
				}
			}
		}
		q := url.Values{"kind": {"all"}, "q": {path.Base(relative)}, "pageSize": {"100"}, "pageNum": {fmt.Sprint(page)}}
		if err := client.OpenGet(ctx, "/image/list", q, &res); err != nil {
			return false
		}
		for _, a := range res.Data.ImageList {
			if a.ImageURL != raw || a.ByteSize != f.Bytes {
				continue
			}
			req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
			if err != nil {
				return false
			}
			public := *client.HTTP
			public.Jar = nil
			public.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
			resp, err := public.Do(req)
			if err != nil {
				return false
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return false
			}
			h := sha256.New()
			n, err := io.Copy(h, io.LimitReader(resp.Body, f.Bytes+1))
			return err == nil && n == f.Bytes && strings.EqualFold(fmt.Sprintf("%x", h.Sum(nil)), f.SHA256)
		}
		if len(res.Data.ImageList) == 0 || page*100 >= res.Data.Total {
			return false
		}
	}
}
