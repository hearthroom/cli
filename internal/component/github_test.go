package component

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGitHubLimitSaysWhenToTryAgain(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		header http.Header
		token  string
		want   string
	}{
		"anonymous": {403, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {fmt.Sprint(time.Now().Add(29*time.Minute + 30*time.Second).Unix())}}, "",
			"GitHub's limit for requests without a token was reached; try again in 30 minutes, or set GITHUB_TOKEN to your own GitHub token for a higher limit"},
		"own token": {403, http.Header{"X-Ratelimit-Remaining": {"0"}, "X-Ratelimit-Reset": {fmt.Sprint(time.Now().Add(30 * time.Second).Unix())}}, "mine",
			"GitHub's request limit was reached; try again in 1 minute"},
		"secondary": {403, http.Header{"Retry-After": {"120"}}, "mine", "GitHub's request limit was reached; try again in 2 minutes"},
		"no time":   {429, http.Header{}, "mine", "GitHub's request limit was reached; try again later"},
		"bad token": {401, http.Header{}, "mine", "GitHub refused GITHUB_TOKEN; replace it, or unset it to read without a token"},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := GitHub{Token: tc.token, HTTP: &http.Client{Transport: fixtureTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.status, Header: tc.header, Body: io.NopCloser(strings.NewReader("{}"))}, nil
			})}}.ComponentTag(t.Context(), "demo/game-tools", "doors", "", nil)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("want %q\n got %v", tc.want, err)
			}
		})
	}
}

func TestNewGitHubUsesTheUsersToken(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "mine")
	if NewGitHub(nil).Token != "mine" {
		t.Fatal("GITHUB_TOKEN was not used")
	}
}

// The user's token raises the API limit. File downloads do not need it, and a
// redirect must not carry it anywhere else.
func TestGitHubTokenGoesToTheAPIOnly(t *testing.T) {
	var sent []string
	hub := GitHub{Token: "mine", HTTP: &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		sent = append(sent, req.URL.Host+" "+req.Header.Get("Authorization"))
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://elsewhere.test/"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}}
	_, _, _ = hub.ComponentTag(t.Context(), "demo/game-tools", "doors", "", nil)
	_, _ = hub.File(t.Context(), "demo/game-tools", sourceCommit, "README.md", 100)
	if got := strings.Join(sent, "|"); got != "api.github.com Bearer mine|raw.githubusercontent.com " {
		t.Fatal(got)
	}
}
