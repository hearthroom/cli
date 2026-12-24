package component

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/hearthroom/cli/internal/api"
)

// SourcePagePath is where the site shows a source, followed by owner/repo.
const SourcePagePath = "/components/sources/gh/"

// oldSourcePagePath was used until the library moved out of the games area.
// Links shared before that still work.
const oldSourcePagePath = "/games" + SourcePagePath

// siteGet and siteDo are the only way this package reaches the site, so every
// command explains a rate limit the same way. Reading the library needs no
// sign-in, and the site limits those reads by address.
func (c Catalog) siteGet(ctx context.Context, path string, q url.Values, out any) error {
	return explainRateLimit(c.Site.SiteGet(ctx, path, q, out, true))
}

func (c Catalog) siteDo(ctx context.Context, method, path string, body, out any) error {
	return explainRateLimit(c.Site.SiteDo(ctx, method, path, body, out))
}

// rateLimitError replaces the bare 429 with what to do, keeping the response
// for --json and status checks.
type rateLimitError struct{ err *api.Error }

func (e rateLimitError) Unwrap() error { return e.err }
func (e rateLimitError) Error() string {
	switch after := e.err.RetryAfter; {
	case after == 1:
		return "too many requests; try again in 1 second"
	case after > 1:
		return fmt.Sprintf("too many requests; try again in %d seconds", after)
	}
	return "too many requests; try again later"
}

func explainRateLimit(err error) error {
	var e *api.Error
	if errors.As(err, &e) && e.Status == http.StatusTooManyRequests {
		return rateLimitError{e}
	}
	return err
}
