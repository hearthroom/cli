package component_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/component"
)

// The site answers every game endpoint with the same 404 to an account outside
// the test list and to one asking for a component that does not exist.
func TestGameNotFoundSaysWhy(t *testing.T) {
	signedIn := func(context.Context) (string, error) { return "tok", nil }
	signedOut := func(context.Context) (string, error) {
		return "", fmt.Errorf("%w; run `hearthroom auth login`", api.ErrNoToken)
	}
	calls := map[string]func(component.Catalog) error{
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
	}
	member := map[string]func(component.Catalog) error{
		"sources":       func(c component.Catalog) error { _, err := c.Sources(context.Background()); return err },
		"source add":    func(c component.Catalog) error { _, err := c.AddSource(context.Background(), "a/b"); return err },
		"source remove": func(c component.Catalog) error { return c.RemoveSource(context.Background(), "a/b") },
	}
	for _, tc := range []struct {
		name, features string
		status         int
		token          api.TokenSource
		want, not      string
	}{
		{"not on the list", `{}`, 200, signedIn, "open only to accounts on the test list", "404"},
		{"on the list", `{"games":true}`, 200, signedIn, "404 not_found", "test list"},
		{"unknown", `{"error":"unavailable"}`, 503, signedIn, "404 not_found", "test list"},
		{"signed out", `{}`, 200, signedOut, "run `hearthroom auth login`", "404"},
		{"signed out, open to everyone", `{"games":true}`, 200, signedOut, "404 not_found", "auth login"},
	} {
		run := func(name string, call func(component.Catalog) error) {
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				client := api.New("https://provider.test", "https://site.test", "test", tc.token)
				client.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
					status, body := 404, `{"error":"not_found"}`
					if req.URL.Path == "/v1/me/features" {
						status, body = tc.status, tc.features
					}
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}
				err := call(component.Catalog{Site: client})
				if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), tc.not) {
					t.Fatalf("want %q without %q, got: %v", tc.want, tc.not, err)
				}
				if !api.IsStatus(err, http.StatusNotFound) {
					t.Fatalf("the server's answer is gone from --json: %v", err)
				}
				if tc.name == "not on the list" && !strings.Contains(err.Error(), "https://site.test/updates") {
					t.Fatalf("no next step: %v", err)
				}
			})
		}
		for name, call := range calls {
			run(name, call)
		}
		// These need a sign-in before any request, so only a signed-in 404 reaches them.
		if !strings.HasPrefix(tc.name, "signed out") {
			for name, call := range member {
				run(name, call)
			}
		}
	}
}
