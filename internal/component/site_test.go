package component_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/component"
)

func siteAnswering(t *testing.T, answer func(*http.Request) (int, string, http.Header)) component.Catalog {
	t.Helper()
	client := api.New("https://provider.test", "https://site.test", "test", func(context.Context) (string, error) { return "tok", nil })
	client.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		status, body, header := answer(req)
		if header == nil {
			header = http.Header{}
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	return component.Catalog{Site: client}
}

func siteCalls() map[string]func(component.Catalog) error {
	return map[string]func(component.Catalog) error{
		"add": func(c component.Catalog) error {
			_, _, err := c.Plan(context.Background(), component.EmptyLock(), []string{"official/game-core"}, false)
			return err
		},
		"search": func(c component.Catalog) error {
			_, err := c.Search(context.Background(), url.Values{"q": {"jump"}})
			return err
		},
		"list": func(c component.Catalog) error {
			_, err := c.Search(context.Background(), url.Values{})
			return err
		},
		"sources":       func(c component.Catalog) error { _, err := c.Sources(context.Background()); return err },
		"source add":    func(c component.Catalog) error { _, err := c.AddSource(context.Background(), "a/b"); return err },
		"source remove": func(c component.Catalog) error { return c.RemoveSource(context.Background(), "a/b") },
	}
}

// The component library is open to everyone, so a 404 is only ever a missing
// component or source, even for an account that cannot see games yet.
func TestComponentNotFoundIsPlain(t *testing.T) {
	for name, call := range siteCalls() {
		t.Run(name, func(t *testing.T) {
			err := call(siteAnswering(t, func(req *http.Request) (int, string, http.Header) {
				if req.URL.Path == "/v1/me/features" {
					t.Error("a 404 must not look up the account's features")
					return 200, `{}`, nil
				}
				return 404, `{"error":"not_found"}`, nil
			}))
			if !api.IsStatus(err, http.StatusNotFound) || !strings.Contains(err.Error(), "404 not_found") || strings.Contains(err.Error(), "test list") {
				t.Fatalf("got: %v", err)
			}
		})
	}
}

func TestComponentRateLimitSaysToWait(t *testing.T) {
	for name, call := range siteCalls() {
		for _, tc := range []struct{ after, want string }{
			{"30", "too many requests; try again in 30 seconds"},
			{"1", "too many requests; try again in 1 second"},
			{"", "too many requests; try again later"},
		} {
			t.Run(name+"/"+tc.after, func(t *testing.T) {
				err := call(siteAnswering(t, func(*http.Request) (int, string, http.Header) {
					header := http.Header{}
					if tc.after != "" {
						header.Set("Retry-After", tc.after)
					}
					return 429, `{"error":"rate_limited"}`, header
				}))
				if !api.IsStatus(err, http.StatusTooManyRequests) || err.Error() != tc.want {
					t.Fatalf("want %q, got: %v", tc.want, err)
				}
			})
		}
	}
}

// Once the library outgrows one page, a search makes a second, narrower
// request. Losing that one must not look like a complete answer.
func TestSearchWarnsWhenTheSecondPageIsRefused(t *testing.T) {
	page, err := siteAnswering(t, func(req *http.Request) (int, string, http.Header) {
		switch {
		case req.URL.Path != "/v1/components":
			return 200, `{"items":[]}`, nil
		case req.URL.Query().Get("q") != "":
			return 429, `{"error":"rate_limited"}`, http.Header{"Retry-After": {"30"}}
		}
		return 200, `{"items":[],"hasNext":true}`, nil
	}).Search(context.Background(), url.Values{"q": {"jump"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(page.Warnings, "\n"); !strings.Contains(got, "Some results may be missing") || !strings.Contains(got, "try again in 30 seconds") {
		t.Fatalf("warnings: %q", got)
	}
}

// Reading the library needs no account, so a saved sign-in that expired must not
// stop it.
func TestExpiredSignInStillReadsTheLibrary(t *testing.T) {
	expired := errors.New("the stored sign-in has expired; run `hearthroom auth login`")
	catalog := siteAnswering(t, func(req *http.Request) (int, string, http.Header) {
		if req.Header.Get("Authorization") != "" {
			t.Error("a token was sent")
		}
		if req.URL.Path == "/v1/components" {
			return 200, `{"items":[]}`, nil
		}
		return 404, `{"error":"not_found"}`, nil
	})
	catalog.Site.Token = func(context.Context) (string, error) { return "", expired }

	page, err := catalog.Search(t.Context(), url.Values{"q": {"jump"}})
	if err != nil || !strings.Contains(strings.Join(page.Warnings, "\n"), "Other sources could not be read: "+expired.Error()) {
		t.Fatalf("search: %v, %q", err, page.Warnings)
	}
	// Missing could also mean "only for your account", so the reason is kept.
	_, err = catalog.Lookup(t.Context(), "official/game-core", "", nil)
	if !api.IsStatus(err, http.StatusNotFound) || !strings.Contains(err.Error(), expired.Error()) {
		t.Fatalf("lookup: %v", err)
	}
	if _, err := catalog.Sources(t.Context()); !errors.Is(err, expired) {
		t.Fatalf("sources: %v", err)
	}
}

// Too many sign-in renewals is not too many component requests.
func TestRefusedSignInRenewalKeepsItsAdvice(t *testing.T) {
	catalog := siteAnswering(t, func(*http.Request) (int, string, http.Header) { return 200, `{}`, nil })
	catalog.Site.Token = func(context.Context) (string, error) {
		return "", fmt.Errorf("could not be refreshed; run `hearthroom auth login` (%w)", &api.Error{Status: 429})
	}
	if _, err := catalog.Sources(t.Context()); err == nil || !strings.Contains(err.Error(), "hearthroom auth login") {
		t.Fatalf("got: %v", err)
	}
}

// game-core is also a planned component of the recipes. Failing to read it is
// not the same as it having no release.
func TestGuideReportsARefusedLookup(t *testing.T) {
	for _, query := range []string{"official/game-core", "game-core"} {
		_, err := siteAnswering(t, func(*http.Request) (int, string, http.Header) { return 503, `{"error":"unavailable"}`, nil }).
			BuildGuide(t.Context(), query, component.GuideOptions{})
		if !api.IsStatus(err, http.StatusServiceUnavailable) {
			t.Errorf("%s: %v", query, err)
		}
		_, err = siteAnswering(t, func(*http.Request) (int, string, http.Header) {
			return 429, `{"error":"rate_limited"}`, http.Header{"Retry-After": {"30"}}
		}).BuildGuide(t.Context(), query, component.GuideOptions{})
		if err == nil || !strings.Contains(err.Error(), "try again in 30 seconds") {
			t.Errorf("%s: %v", query, err)
		}
	}
}

func TestRepositoryAcceptsSourcePageLinks(t *testing.T) {
	for _, link := range []string{
		"https://site.test/components/sources/gh/Owner/Repo",
		"https://site.test/components/sources/gh/Owner/Repo/",
		"https://site.test/games/components/sources/gh/Owner/Repo",
	} {
		if got, err := component.Repository(link, "https://site.test"); err != nil || got != "owner/repo" {
			t.Errorf("%s: %q, %v", link, got, err)
		}
	}
	for _, link := range []string{
		"https://other.test/components/sources/gh/owner/repo",
		"https://site.test/components/owner/repo",
	} {
		if got, err := component.Repository(link, "https://site.test"); err == nil {
			t.Errorf("%s was accepted as %q", link, got)
		}
	}
}
