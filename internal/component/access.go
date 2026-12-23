package component

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/hearthroom/cli/internal/api"
)

// siteGet and siteDo are the only way this package reaches the site's game
// endpoints, so every command explains a refused account the same way.
func (c Catalog) siteGet(ctx context.Context, path string, q url.Values, out any) error {
	return c.explainNotFound(ctx, c.Site.SiteGet(ctx, path, q, out, true))
}

func (c Catalog) siteDo(ctx context.Context, method, path string, body, out any) error {
	return c.explainNotFound(ctx, c.Site.SiteDo(ctx, method, path, body, out))
}

// accessError replaces the bare 404 with the reason, keeping the response for
// --json and status checks.
type accessError struct {
	msg string
	err error
}

func (e accessError) Error() string { return e.msg }
func (e accessError) Unwrap() error { return e.err }

// explainNotFound tells an account outside the test list from a component that
// does not exist: the site answers both with the same 404 and only lists an
// account's features on request. The features are read after the 404, not
// before, so nothing here has to change when games open to everyone.
func (c Catalog) explainNotFound(ctx context.Context, err error) error {
	if !api.IsStatus(err, http.StatusNotFound) {
		return err
	}
	var features struct {
		Games bool `json:"games"`
	}
	if c.Site.SiteGet(ctx, "/me/features", nil, &features, true) != nil || features.Games {
		return err
	}
	const closed = "game features are open only to accounts on the test list for now"
	if c.Site.Token != nil {
		if _, tokenErr := c.Site.Token(ctx); tokenErr != nil {
			return accessError{fmt.Sprintf("%s: %v", closed, tokenErr), err}
		}
	}
	return accessError{fmt.Sprintf("%s, and this account is not on it. The update notes will announce when they open to everyone: %s/updates", closed, c.Site.Site), err}
}
