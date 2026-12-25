package component

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

const (
	sourceCommit  = "1111111111111111111111111111111111111111"
	blockedCommit = "2222222222222222222222222222222222222222"
)

// personalSource is a source at one commit, answered the way the site and GitHub
// answer. The site part is copied from the site's own response.
type personalSource struct {
	sources   string // GET /v1/me/component-sources
	status    int
	rating    string
	index     func(string) string
	requires  string
	edit      func(manifest string) string
	moved     bool
	downloads []string
	site      []string
}

func (f *personalSource) manifest(name string) string {
	requires := "{}"
	if name == "doors" && f.requires != "" {
		requires = f.requires
	}
	text := fmt.Sprintf(`{"id":"demo-tools/%s","version":"1.2.3","kind":"template","engine":"none","rating":%q,"title":{"en":"Doors","zh-Hant":"門"},"summary":{"en":"Open a door","zh-Hant":"開門"},"license":"MIT","authors":["demo"],"cover":"media/cover.webp","requires":{"protocol":2,"capabilities":[],"components":%s},"files":[{"path":"assets/test.txt","bytes":3,"sha256":%q}],"provides":{"commands":[],"events":[],"contexts":[],"tools":[],"variables":null},"saveVersion":1,"agentGuide":"AGENTS.md"}`, name, f.rating, requires, digest([]byte("abc")))
	if f.edit != nil {
		text = f.edit(text)
	}
	return text
}

func (f *personalSource) catalog(t *testing.T) Catalog {
	if f.rating == "" {
		f.rating = "G"
	}
	client := api.New("https://provider.test", "https://site.test", "fixture", func(context.Context) (string, error) { return "account", nil })
	client.HTTP = &http.Client{Transport: fixtureTransport(func(req *http.Request) (*http.Response, error) {
		status, body, location := http.StatusOK, "", ""
		switch req.URL.Host {
		case "site.test":
			f.site = append(f.site, req.URL.Path)
			if req.Header.Get("Authorization") != "Bearer account" {
				t.Error("the site was not asked as the account")
			}
			if body = f.sources; f.status != 0 {
				status = f.status
			}
		case "api.github.com":
			name, ok := strings.CutPrefix(req.URL.Path, "/repos/demo/game-tools/git/matching-refs/tags/")
			if req.Header.Get("Authorization") != "" || !ok {
				t.Errorf("unexpected GitHub request %s", req.URL)
			}
			if f.moved {
				status, location = http.StatusMovedPermanently, "https://api.github.com/repositories/1/git/matching-refs/tags/"+name
			}
			commit := sourceCommit
			if name == "locks@" {
				commit = blockedCommit
			}
			body = fmt.Sprintf(`[{"ref":"refs/tags/%s1.2.3","object":{"type":"commit","sha":%q}}]`, name, commit)
		case "raw.githubusercontent.com":
			if req.Header.Get("Authorization") != "" {
				t.Error("an account token was sent to GitHub")
			}
			f.downloads = append(f.downloads, req.URL.Path)
			file := strings.TrimPrefix(strings.TrimPrefix(req.URL.Path, "/demo/game-tools/"+sourceCommit), "/demo/game-tools/"+blockedCommit)
			switch file {
			case "/hearthroom-source.json":
				body = `{"protocol":1,"name":"demo-tools","owner":"demo","contact":"https://example.test","license":"MIT","title":{"en":"Demo","zh-Hant":"範例"},"components":["components/doors","components/locks"]}`
			case "/hearthroom-index.json":
				entry := `{"id":"demo-tools/%s","version":"1.2.3","kind":"template","engine":"none","title":{"en":"Doors","zh-Hant":"門"},"summary":{"en":"Open a door","zh-Hant":"開門"},"rating":"` + f.rating + `","license":"MIT","dir":"components/%[1]s"}`
				body = `{"protocol":1,"components":[` + fmt.Sprintf(entry, "doors") + `,` + fmt.Sprintf(entry, "locks") + `]}`
				if f.index != nil {
					body = f.index(body)
				}
			case "/components/doors/component.json":
				body = f.manifest("doors")
			case "/components/locks/component.json":
				body = f.manifest("locks")
			case "/components/doors/assets/test.txt", "/components/locks/assets/test.txt":
				body = "abc"
			case "/components/doors/README.md":
				body = "# Doors"
			default:
				status = http.StatusNotFound
			}
		default:
			t.Errorf("unexpected host %s", req.URL.Host)
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}, "Location": {location}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	return Catalog{Site: client, GitHub: GitHub{HTTP: client.HTTP}}
}

// accountSources is the site's answer for one added source.
func accountSources(status, commits, adult string) string {
	return fmt.Sprintf(`{"items":[{"owner":"demo","repo":"game-tools","name":"demo-tools","title":"範例","contact":"https://example.test","addedAt":1766500000000,"status":%q,"blockedCommits":%s}],"max":20,"allowAdult":%s}`, status, commits, adult)
}

func TestPersonalInstallReadsTheTaggedCommitFromGitHub(t *testing.T) {
	const id = "demo-tools/doors"
	source := &personalSource{sources: accountSources("ok", `["`+blockedCommit+`"]`, "false")}
	catalog := source.catalog(t)
	lock, packages, err := catalog.Plan(t.Context(), EmptyLock(), []string{id + "@1.2.3"}, false)
	if err != nil || len(packages) != 1 || packages[0].Lock.Source != "github:demo/game-tools" || packages[0].Lock.Commit != sourceCommit {
		t.Fatalf("unexpected install plan: %+v, %v", packages, err)
	}
	// The site is asked what it knows and never to read GitHub.
	for _, path := range source.site {
		if path != "/v1/me/component-sources" {
			t.Errorf("installing asked the site for %s", path)
		}
	}
	dir := t.TempDir()
	if err := Install(dir, lock, packages); err != nil {
		t.Fatal(err)
	}
	readback, err := LoadLock(dir)
	if err != nil || len(readback.Components) != 1 || readback.Components[0].ManifestSHA256 != digest([]byte(source.manifest("doors"))) {
		t.Fatalf("read lock: %+v %v", readback, err)
	}
	catalog.Lang = "zh-Hans"
	detail, err := catalog.ShowPersonalVersion(t.Context(), id, "1.2.3")
	if err != nil || detail.Title != "Doors" || detail.Readme == nil || *detail.Readme != "# Doors" || *detail.ReadmeLang != "default" {
		t.Fatalf("wrong tagged README: %+v, %v", detail, err)
	}
}

func TestPersonalInstallIsRefused(t *testing.T) {
	ok := accountSources("ok", "[]", "false")
	for name, tc := range map[string]struct {
		source personalSource
		want   string
	}{
		"source blocked":       {personalSource{sources: accountSources("blocked", "[]", "true")}, "component source demo-tools is blocked"},
		"commit blocked":       {personalSource{sources: accountSources("ok", `["`+sourceCommit+`"]`, "true")}, "is not available on Hearthroom"},
		"dependency blocked":   {personalSource{sources: accountSources("ok", `["`+blockedCommit+`"]`, "true"), requires: `{"demo-tools/locks":"^1.0.0"}`}, "demo-tools/locks@1.2.3 is not available on Hearthroom"},
		"not added":            {personalSource{sources: `{"items":[],"max":20,"allowAdult":true}`}, "was not added to this account"},
		"no blocked commits":   {personalSource{sources: strings.Replace(ok, `,"blockedCommits":[]`, "", 1)}, "did not confirm"},
		"no status":            {personalSource{sources: strings.Replace(ok, `,"status":"ok"`, "", 1)}, "did not confirm"},
		"site down":            {personalSource{sources: `{"error":"unavailable"}`, status: 503}, "503"},
		"rated R":              {personalSource{sources: ok, rating: "R"}, "rated R"},
		"rated R, not said":    {personalSource{sources: strings.Replace(ok, `,"allowAdult":false`, "", 1), rating: "R"}, "rated R"},
		"not an SPDX license":  {personalSource{sources: ok, edit: func(s string) string { return strings.Replace(s, `"MIT"`, `"Proprietary"`, 1) }}, "not an SPDX license ID"},
		"index hides license":  {personalSource{sources: ok, edit: func(s string) string { return strings.Replace(s, `"MIT"`, `"ISC"`, 1) }}, "differs from the source index"},
		"index hides kind":     {personalSource{sources: ok, edit: func(s string) string { return strings.Replace(s, `"kind":"template"`, `"kind":"ui"`, 1) }}, "demo-tools/doors"},
		"index hides engine":   {personalSource{sources: ok, edit: func(s string) string { return strings.Replace(s, `"engine":"none"`, `"engine":"dom"`, 1) }}, "differs from the source index"},
		"index hides version":  {personalSource{sources: ok, edit: func(s string) string { return strings.Replace(s, `"1.2.3"`, `"1.2.4"`, 1) }}, "differs from the source index"},
		"listed twice":         {personalSource{sources: ok, index: func(s string) string { return strings.ReplaceAll(s, "demo-tools/locks", "demo-tools/doors") }}, "listed more than once"},
		"repository renamed":   {personalSource{sources: ok, moved: true}, "renamed or moved on GitHub"},
		"index hides rating":   {personalSource{sources: ok, rating: "R", index: func(s string) string { return strings.ReplaceAll(s, `"rating":"R"`, `"rating":"G"`) }}, "differs from the source index"},
		"not in the index":     {personalSource{sources: ok, index: func(string) string { return `{"protocol":1,"components":[]}` }}, "is not declared by the tagged source"},
		"undeclared directory": {personalSource{sources: ok, index: func(s string) string { return strings.ReplaceAll(s, `"components/doors"`, `"other/doors"`) }}, "is not declared by the tagged source"},
	} {
		t.Run(name, func(t *testing.T) {
			_, packages, err := tc.source.catalog(t).Plan(t.Context(), EmptyLock(), []string{"demo-tools/doors"}, false)
			if err == nil || !strings.Contains(err.Error(), tc.want) || len(packages) != 0 {
				t.Fatalf("want %q, got %v (%d packages)", tc.want, err, len(packages))
			}
			for _, path := range tc.source.downloads {
				if strings.HasSuffix(path, "/assets/test.txt") && !strings.Contains(name, "dependency") {
					t.Errorf("component content was downloaded: %s", path)
				}
			}
		})
	}
}

// Every component asks again: a block can arrive between two of them, and an
// update is an installation too.
func TestPersonalUpdateAsksAgain(t *testing.T) {
	source := &personalSource{sources: accountSources("ok", "[]", "false"), requires: `{"demo-tools/locks":"^1.0.0"}`}
	catalog := source.catalog(t)
	refs := []string{"demo-tools/doors"}
	lock, packages, err := catalog.Plan(t.Context(), EmptyLock(), refs, false)
	if err != nil || len(packages) != 2 || len(source.site) != 2 {
		t.Fatalf("%d packages, site asked %d times, %v", len(packages), len(source.site), err)
	}
	if _, _, err := catalog.Plan(t.Context(), lock, refs, true); err != nil || len(source.site) != 4 {
		t.Fatalf("update: site asked %d times, %v", len(source.site), err)
	}
	source.sources = accountSources("ok", `["`+sourceCommit+`"]`, "false")
	if _, _, err := catalog.Plan(t.Context(), lock, refs, true); err == nil || !strings.Contains(err.Error(), "is not available on Hearthroom") {
		t.Fatalf("a blocked commit was updated to: %v", err)
	}
	source.sources = strings.Replace(accountSources("ok", "[]", "false"), "game-tools", "other-tools", 1)
	if _, _, err := catalog.Plan(t.Context(), lock, refs, true); err == nil || !strings.Contains(err.Error(), "now points to github:demo/other-tools") {
		t.Fatalf("another repository took over the name: %v", err)
	}
}

func TestPersonalInstallAllowsAdultAccountsAndNewerNeighbours(t *testing.T) {
	source := personalSource{sources: accountSources("ok", "[]", "true"), rating: "R", index: func(s string) string {
		return strings.Replace(s, `"components":[`, `"components":[{"id":"demo-tools/later","version":"1.0.0","kind":"hologram","engine":"none","title":{"en":"Later"},"summary":{"en":"Later"},"rating":"G","license":"MIT","dir":"components/later"},`, 1)
	}}
	if _, packages, err := source.catalog(t).Plan(t.Context(), EmptyLock(), []string{"demo-tools/doors"}, false); err != nil || len(packages) != 1 {
		t.Fatalf("%d packages, %v", len(packages), err)
	}
}

// The list covers every withdrawn commit on the site, so it can be long and name
// commits this source never had.
func TestPersonalInstallReadsALongBlockedCommitList(t *testing.T) {
	commits := make([]string, 20_000)
	for i := range commits {
		commits[i] = fmt.Sprintf("%040x", i+1)
	}
	list := func() string { return `["` + strings.Join(commits, `","`) + `"]` }
	source := &personalSource{sources: accountSources("ok", list(), "false")}
	if _, packages, err := source.catalog(t).Plan(t.Context(), EmptyLock(), []string{"demo-tools/doors"}, false); err != nil || len(packages) != 1 {
		t.Fatalf("%d packages, %v", len(packages), err)
	}
	commits[len(commits)-1] = sourceCommit
	source.sources = accountSources("ok", list(), "false")
	if _, packages, err := source.catalog(t).Plan(t.Context(), EmptyLock(), []string{"demo-tools/doors"}, false); err == nil || len(packages) != 0 {
		t.Fatalf("installed a withdrawn commit: %d packages, %v", len(packages), err)
	}
}
