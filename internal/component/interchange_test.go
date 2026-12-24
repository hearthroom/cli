package component_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/component"
)

const interchangeCode = "export const ok = 1;\n"

// published is a small catalog: "official/game-core@1.9.8" to its requirements,
// newest version last. save holds the save formats that are not 1.
type published struct {
	t        *testing.T
	releases []release
	save     map[string]int
}

type release struct {
	ref  string
	deps map[string]string
}

func (p *published) manifest(r release) string {
	id, version, _ := strings.Cut(r.ref, "@")
	deps, _ := json.Marshal(r.deps)
	if r.deps == nil {
		deps = []byte("{}")
	}
	return fmt.Sprintf(`{"id":%q,"version":%q,"kind":"core","engine":"none","rating":"G","title":{"en":"T","zh-Hant":"T"},"summary":{"en":"S","zh-Hant":"S"},"license":"MIT","authors":["demo"],"cover":"media/cover.webp","entry":"dist/index.mjs","requires":{"protocol":2,"capabilities":[],"components":%s},"files":[{"path":"dist/index.mjs","bytes":%d,"sha256":%q}],"provides":{"commands":[],"events":[],"contexts":[],"tools":[],"variables":null},"saveVersion":%d,"agentGuide":"AGENTS.md"}`,
		id, version, deps, len(interchangeCode), sha(interchangeCode), max(1, p.save[r.ref]))
}

func sha(text string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(text))) }

func (p *published) catalog() component.Catalog {
	repos := map[string]string{"official": "hearthroom/components", "community": "hearthroom/components-community"}
	commit := func(r release) string { return sha(r.ref)[:40] }
	client := api.New("https://provider.test", "https://site.test", "test", nil)
	client.HTTP = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		answer := func(status int, body string) (*http.Response, error) {
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		wanted, onSite := strings.CutPrefix(req.URL.Path, "/v1/components/")
		var found *component.CatalogDetail
		var versions []component.CatalogEntry
		for _, r := range slices.Backward(p.releases) {
			id, version, _ := strings.Cut(r.ref, "@")
			source, name, _ := strings.Cut(id, "/")
			if onSite && id == wanted {
				entry := component.CatalogEntry{ID: id, Version: version, Source: "github:" + repos[source], Directory: "components/" + name,
					Commit: commit(r), ManifestSHA256: sha(p.manifest(r)), Rating: "G", License: "MIT"}
				versions = append(versions, entry)
				if asked := req.URL.Query().Get("version"); found == nil && (asked == "" || asked == version) {
					found = &component.CatalogDetail{CatalogEntry: entry}
				}
			}
			switch base := "/" + repos[source] + "/" + commit(r) + "/components/" + name + "/"; req.URL.Path {
			case base + "component.json":
				return answer(200, p.manifest(r))
			case base + "dist/index.mjs":
				return answer(200, interchangeCode)
			}
		}
		if found == nil {
			return answer(404, `{"error":"not_found"}`)
		}
		raw, _ := json.Marshal(found)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		body["versions"] = versions
		raw, _ = json.Marshal(body)
		return answer(200, string(raw))
	})}
	return component.Catalog{Site: client, GitHub: component.GitHub{HTTP: client.HTTP}}
}

// run installs or updates in a real card folder and returns "id@version" of all
// locked components.
func (p *published) run(dir string, update bool, refs ...string) ([]string, error) {
	p.t.Helper()
	old, err := component.LoadLock(dir)
	if err != nil {
		p.t.Fatal(err)
	}
	if update && len(refs) == 0 {
		for _, item := range old.Components {
			refs = append(refs, item.ID)
		}
	}
	lock, packages, err := p.catalog().PlanCard(p.t.Context(), dir, old, refs, update)
	if err == nil {
		err = component.Install(dir, lock, packages)
	}
	lock, loadErr := component.LoadLock(dir)
	if loadErr != nil {
		p.t.Fatal(loadErr)
	}
	if verifyErr := component.VerifyLock(dir, lock); verifyErr != nil {
		p.t.Fatalf("the card was left broken: %v", verifyErr)
	}
	var have []string
	for _, item := range lock.Components {
		have = append(have, item.ID+"@"+item.Version)
	}
	return have, err
}

func (p *published) mustRun(dir string, update bool, want []string, refs ...string) {
	p.t.Helper()
	have, err := p.run(dir, update, refs...)
	if err != nil {
		p.t.Fatalf("%v: %v", refs, err)
	}
	if !slices.Equal(have, want) {
		p.t.Fatalf("%v: locked %v, want %v", refs, have, want)
	}
}

func coreCatalog(t *testing.T) *published {
	return &published{t: t, save: map[string]int{}, releases: []release{
		{"official/game-core@1.9.8", nil},
		{"official/game-core@1.9.10", nil},
		{"community/game-core@1.0.8", nil},
		{"community/game-core@1.9.10", nil},
		{"community/game-core@1.9.12", nil},
		{"community/engine-phaser@1.0.4", map[string]string{"community/game-core": "^1.0.0"}},
		{"community/engine-phaser@1.0.5", map[string]string{"official/game-core": "^1.0.0"}},
		{"community/game-turn-ux@1.1.0", map[string]string{"official/game-core": "^1.9.0"}},
		{"community/ai-judge@1.2.0", map[string]string{"official/game-core": "^1.0.0"}},
		{"community/needs-newest@1.0.0", map[string]string{"community/game-core": "^1.9.12"}},
	}}
}

func TestDependencyUsesTheCoreInTheCard(t *testing.T) {
	p := coreCatalog(t)
	dir := t.TempDir()
	p.mustRun(dir, false, []string{"community/game-core@1.9.10"}, "community/game-core@1.9.10")
	p.mustRun(dir, false, []string{"community/game-core@1.9.10", "community/game-turn-ux@1.1.0"}, "community/game-turn-ux")
	p.mustRun(dir, false, []string{"community/ai-judge@1.2.0", "community/game-core@1.9.10", "community/game-turn-ux@1.1.0"}, "community/ai-judge")

	// The other way round, and with both named in one command in either order.
	dir = t.TempDir()
	p.mustRun(dir, false, []string{"official/game-core@1.9.10"}, "official/game-core")
	p.mustRun(dir, false, []string{"community/engine-phaser@1.0.4", "official/game-core@1.9.10"}, "community/engine-phaser@1.0.4")
	for _, refs := range [][]string{{"community/game-turn-ux", "community/game-core"}, {"community/game-core", "community/game-turn-ux"}} {
		p.mustRun(t.TempDir(), false, []string{"community/game-core@1.9.12", "community/game-turn-ux@1.1.0"}, refs...)
	}
	// Nothing in the card yet: the component's own choice.
	p.mustRun(t.TempDir(), false, []string{"community/ai-judge@1.2.0", "official/game-core@1.9.10"}, "community/ai-judge")
}

func TestDependencyRaisesTheCoreInItsOwnSource(t *testing.T) {
	p := coreCatalog(t)
	dir := t.TempDir()
	p.mustRun(dir, false, []string{"community/game-core@1.0.8"}, "community/game-core@1.0.8")
	p.mustRun(dir, false, []string{"community/game-core@1.9.12", "community/game-turn-ux@1.1.0"}, "community/game-turn-ux")

	// The official source is behind: change nothing and say how to go on.
	dir = t.TempDir()
	p.mustRun(dir, false, []string{"official/game-core@1.9.10"}, "official/game-core")
	have, err := p.run(dir, false, "community/needs-newest")
	if err == nil || !strings.Contains(err.Error(), "hearthroom component add community/game-core@1.9.12") || !slices.Equal(have, []string{"official/game-core@1.9.10"}) {
		t.Fatalf("%v, %v", have, err)
	}
	p.mustRun(dir, false, []string{"community/game-core@1.9.12"}, "community/game-core")
	p.mustRun(dir, false, []string{"community/game-core@1.9.12", "community/needs-newest@1.0.0"}, "community/needs-newest")
}

// A card whose engine was published against the community core updates in one go,
// and the core itself is updated too.
func TestUpdateKeepsTheSourceOfTheCore(t *testing.T) {
	p := coreCatalog(t)
	dir := t.TempDir()
	p.mustRun(dir, false, []string{"community/engine-phaser@1.0.4", "community/game-core@1.9.10"}, "community/game-core@1.9.10", "community/engine-phaser@1.0.4")
	p.mustRun(dir, true, []string{"community/engine-phaser@1.0.5", "community/game-core@1.9.10"}, "community/engine-phaser")
	p.mustRun(dir, true, []string{"community/engine-phaser@1.0.5", "community/game-core@1.9.12"})
	p.mustRun(dir, false, []string{"community/engine-phaser@1.0.5", "community/game-core@1.9.12", "community/game-turn-ux@1.1.0"}, "community/game-turn-ux")
}

func TestAddReplacesTheCoreFromTheOtherSource(t *testing.T) {
	p := coreCatalog(t)
	dir := t.TempDir()
	p.mustRun(dir, false, []string{"community/game-turn-ux@1.1.0", "official/game-core@1.9.10"}, "community/game-turn-ux")
	const old, next = "components/official/game-core@1.9.10/dist/index.mjs", "components/community/game-core@1.9.12/dist/index.mjs"
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(name string) string {
		raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	write("assets/manifest.json", fmt.Sprintf(`{"version":1,"assets":{"my-core":{"path":%q,"group":"boot","kind":"script","bytes":%d,"sha256":%q,"aiGenerated":false}}}`, old, len(interchangeCode), sha(interchangeCode)))
	write("rules.json", `["assets/`+old+`"]`)

	// An edited core is never replaced.
	write("assets/"+old, "// mine\n")
	previous, _ := component.LoadLock(dir)
	lock, packages, err := p.catalog().PlanCard(t.Context(), dir, previous, []string{"community/game-core"}, false)
	if err == nil {
		err = component.Install(dir, lock, packages)
	}
	if err == nil || !strings.Contains(err.Error(), "dist/index.mjs") || read("assets/"+old) != "// mine\n" {
		t.Fatalf("an edited core was replaced: %v", err)
	}
	write("assets/"+old, interchangeCode)

	p.mustRun(dir, false, []string{"community/game-core@1.9.12", "community/game-turn-ux@1.1.0"}, "community/game-core")
	if _, err := os.Stat(filepath.Join(dir, "assets/components/official/game-core@1.9.10")); !os.IsNotExist(err) {
		t.Errorf("the old core is still there: %v", err)
	}
	if text := read("assets/manifest.json"); !strings.Contains(text, `"my-core"`) || !strings.Contains(text, next) || strings.Contains(text, old) {
		t.Errorf("asset keys: %s", text)
	}
	if text := read("rules.json"); !strings.Contains(text, next) {
		t.Errorf("rules: %s", text)
	}

	// The other components still decide which versions fit.
	have, err := p.run(dir, false, "community/game-core@1.0.8")
	if err == nil || !strings.Contains(err.Error(), "community/game-turn-ux@1.1.0 requires") || len(have) != 2 {
		t.Errorf("%v, %v", have, err)
	}
}

func TestOneCommandCannotNameBothSources(t *testing.T) {
	p := coreCatalog(t)
	have, err := p.run(t.TempDir(), false, "official/game-core", "community/game-core")
	if err == nil || !strings.Contains(err.Error(), "official/game-core") || !strings.Contains(err.Error(), "community/game-core") || len(have) != 0 {
		t.Fatalf("%v, %v", have, err)
	}
}

func TestRemoveKeepsTheCoreOthersNeed(t *testing.T) {
	p := coreCatalog(t)
	dir := t.TempDir()
	p.mustRun(dir, false, []string{"community/game-core@1.9.12", "community/game-turn-ux@1.1.0"}, "community/game-core", "community/game-turn-ux")
	if _, err := component.Remove(dir, "community/game-core"); err == nil || !strings.Contains(err.Error(), "cannot remove community/game-core because community/game-turn-ux requires it") {
		t.Fatalf("%v", err)
	}
}

// All of the published components fit on one card with either core, in any order.
func TestEveryComponentFitsWithEitherCore(t *testing.T) {
	p := coreCatalog(t)
	ids := map[string]bool{}
	for _, r := range p.releases {
		if id, _, _ := strings.Cut(r.ref, "@"); !strings.HasSuffix(id, "/game-core") && !strings.HasSuffix(id, "/needs-newest") {
			ids[id] = true
		}
	}
	forward := slices.Sorted(maps.Keys(ids))
	backward := slices.Clone(forward)
	slices.Reverse(backward)
	for _, core := range []string{"official/game-core", "community/game-core"} {
		for _, order := range [][]string{forward, backward} {
			dir := t.TempDir()
			var have []string
			for _, ref := range append([]string{core}, order...) {
				var err error
				if have, err = p.run(dir, false, ref); err != nil {
					t.Fatalf("%s, then %s: %v", core, ref, err)
				}
			}
			if cores := strings.Count(strings.Join(have, " "), "/game-core@"); cores != 1 || len(have) != len(ids)+1 {
				t.Errorf("%s: %v", core, have)
			}
		}
	}
}

// Only the author can decide that saves change, whichever way the version came.
func TestSaveFormatChange(t *testing.T) {
	p := coreCatalog(t)
	p.save["community/game-core@1.9.12"] = 2
	for name, tc := range map[string]struct {
		installed, ref string
		update         bool
		want           string
	}{
		"other source":     {"official/game-core@1.9.10", "community/game-core", false, "official/game-core@1.9.10 → community/game-core@1.9.12 (save format 1 → 2)"},
		"raised by others": {"community/game-core@1.0.8", "community/needs-newest", false, "community/game-core@1.0.8 → community/game-core@1.9.12 (save format 1 → 2)"},
		"update":           {"community/game-core@1.9.10", "community/game-core", true, "save format 1 → 2"},
		"back again":       {"community/game-core@1.9.12", "community/game-core@1.9.10", false, "save format 2 → 1"},
		"same format":      {"community/game-core@1.9.10", "official/game-core@1.9.8", false, ""},
		"first install":    {"community/ai-judge", "community/engine-phaser", false, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if _, err := p.run(dir, false, tc.installed); err != nil {
				t.Fatal(err)
			}
			old, _ := component.LoadLock(dir)
			_, packages, err := p.catalog().PlanCard(t.Context(), dir, old, []string{tc.ref}, tc.update)
			if err != nil {
				t.Fatal(err)
			}
			err = component.CheckSaveFormat(dir, old, packages)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "--accept-save-format")) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
		})
	}
}

// All ranges count, whichever component the plan meets first.
func TestEveryRangeCounts(t *testing.T) {
	catalog := func() *published {
		p := coreCatalog(t)
		p.releases = append(p.releases,
			release{"community/game-core@1.10.0", nil},
			release{"community/game-core@2.0.0", nil},
			release{"community/strict@1.0.0", map[string]string{"community/game-core": "~1.9.0"}},
			release{"community/either@1.0.0", map[string]string{"community/game-core": "~1.0.0 || ^1.9.12"}},
			release{"community/nested@1.0.0", map[string]string{"community/game-core": "^1.0.0", "community/game-turn-ux": "^1.0.0"}},
			release{"community/next@1.0.0", map[string]string{"community/game-core": "^2.0.0"}},
		)
		return p
	}
	t.Run("update stays within a strict range", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		for _, ref := range []string{"community/game-core@1.9.10", "community/ai-judge", "community/strict"} {
			if _, err := p.run(dir, false, ref); err != nil {
				t.Fatal(err)
			}
		}
		p.mustRun(dir, true, []string{"community/ai-judge@1.2.0", "community/game-core@1.9.12", "community/strict@1.0.0"})
		p.mustRun(dir, true, []string{"community/ai-judge@1.2.0", "community/game-core@1.9.12", "community/strict@1.0.0"}, "community/game-core")
	})
	t.Run("update does not pass a major version others cannot use", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		p.mustRun(dir, false, []string{"community/game-core@1.9.10"}, "community/game-core@1.9.10")
		p.mustRun(dir, false, []string{"community/game-core@1.9.10", "community/game-turn-ux@1.1.0"}, "community/game-turn-ux")
		p.mustRun(dir, true, []string{"community/game-core@1.10.0", "community/game-turn-ux@1.1.0"})
	})
	t.Run("a deeper dependency needs a newer core", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		p.mustRun(dir, false, []string{"community/game-core@1.0.8"}, "community/game-core@1.0.8")
		p.mustRun(dir, false, []string{"community/game-core@1.10.0", "community/game-turn-ux@1.1.0", "community/nested@1.0.0"}, "community/nested")
	})
	t.Run("alternatives", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		p.mustRun(dir, false, []string{"community/game-core@1.9.12", "community/strict@1.0.0"}, "community/strict")
		p.mustRun(dir, false, []string{"community/either@1.0.0", "community/game-core@1.9.12", "community/strict@1.0.0"}, "community/either")
	})
	t.Run("nothing fits", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		p.mustRun(dir, false, []string{"community/game-core@1.9.12", "community/strict@1.0.0"}, "community/strict")
		have, err := p.run(dir, false, "community/next")
		if err == nil || len(have) != 2 || strings.Contains(err.Error(), "component add") {
			t.Fatalf("%v, %v", have, err)
		}
		for _, want := range []string{"community/next@1.0.0 requires community/game-core (^2.0.0)", "community/strict@1.0.0 requires community/game-core (~1.9.0)"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("want %q in %v", want, err)
			}
		}
	})
	t.Run("many alternatives", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		var refs []string
		for i := range 30 {
			id := fmt.Sprintf("community/part-%d", i)
			p.releases = append(p.releases, release{id + "@1.0.0", map[string]string{"community/game-core": fmt.Sprintf("^1.%d.0 || ^2.0.0", i%9)}})
			refs = append(refs, id)
		}
		if have, err := p.run(dir, false, refs...); err != nil || !slices.Contains(have, "community/game-core@2.0.0") {
			t.Fatalf("%v, %v", have, err)
		}
	})
	t.Run("a prerelease only suits who asks for it", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		p.releases = append(p.releases, release{"community/game-core@2.1.0-beta.1", nil},
			release{"community/early@1.0.0", map[string]string{"community/game-core": ">=1.9.0-beta.1"}})
		p.mustRun(dir, false, []string{"community/early@1.0.0", "community/game-core@1.10.0", "community/game-turn-ux@1.1.0"}, "community/early", "community/game-turn-ux")
	})
	t.Run("a version that was dropped has no say", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		p.releases = append(p.releases,
			release{"community/engine@1.5.0", map[string]string{"community/game-core": "^1.0.0"}},
			release{"community/engine@2.0.0", map[string]string{"community/game-core": "^2.0.0"}},
			release{"community/kit@1.0.0", map[string]string{"community/engine": "^1.0.0"}})
		p.mustRun(dir, false, []string{"community/engine@1.5.0", "community/game-core@1.10.0", "community/kit@1.0.0"}, "community/engine", "community/kit")
		p.mustRun(dir, true, []string{"community/engine@1.5.0", "community/game-core@1.10.0", "community/kit@1.0.0"})
	})
	t.Run("nor do the components it brought in", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		p.releases = append(p.releases,
			release{"community/engine@1.5.0", map[string]string{"community/game-core": "^1.0.0"}},
			release{"community/engine@2.0.0", map[string]string{"community/extra": "^1.0.0"}},
			release{"community/extra@1.0.0", map[string]string{"community/game-core": "^2.0.0"}},
			release{"community/kit@1.0.0", map[string]string{"community/engine": "^1.0.0"}})
		p.mustRun(dir, false, []string{"community/engine@1.5.0", "community/game-core@1.10.0", "community/kit@1.0.0"}, "community/engine", "community/kit")
	})
	t.Run("an installed component goes back too", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		p.releases = append(p.releases,
			release{"community/engine@1.4.0", nil},
			release{"community/guard@1.0.0", map[string]string{"community/engine": "^1.0.0"}},
			release{"community/kit@1.0.0", nil},
			release{"community/user@1.0.0", map[string]string{"community/kit": "^1.0.0 || ^2.0.0"}})
		p.mustRun(dir, false, []string{"community/engine@1.4.0", "community/game-core@1.10.0", "community/guard@1.0.0", "community/kit@1.0.0", "community/user@1.0.0"},
			"community/engine", "community/guard", "community/kit", "community/user", "community/game-core@1.10.0")
		p.releases = append(p.releases,
			release{"community/engine@1.5.0", map[string]string{"community/game-core": "^1.0.0", "community/kit": "^1.0.0 || ^2.0.0"}},
			release{"community/engine@2.0.0", map[string]string{"community/kit": "^2.0.0"}},
			release{"community/kit@2.0.0", map[string]string{"community/game-core": "^2.0.0"}})
		p.mustRun(dir, true, []string{"community/engine@1.5.0", "community/game-core@1.10.0", "community/guard@1.0.0", "community/kit@1.0.0", "community/user@1.0.0"}, "community/engine")
	})
	t.Run("no switch that an installed component refuses", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		p.releases = append(p.releases, release{"community/ten@1.0.0", map[string]string{"official/game-core": "^1.10.0"}})
		p.mustRun(dir, false, []string{"community/strict@1.0.0", "official/game-core@1.9.10"}, "official/game-core", "community/strict")
		_, err := p.run(dir, false, "community/ten")
		if err == nil || strings.Contains(err.Error(), "component add") || !strings.Contains(err.Error(), "community/strict@1.0.0 requires") {
			t.Fatalf("%v", err)
		}
	})
	t.Run("the suggested switch works", func(t *testing.T) {
		p, dir := catalog(), t.TempDir()
		p.mustRun(dir, false, []string{"community/game-turn-ux@1.1.0", "official/game-core@1.9.10"}, "community/game-turn-ux")
		_, err := p.run(dir, false, "community/needs-newest")
		if err == nil {
			t.Fatal("the official core is too old")
		}
		_, command, _ := strings.Cut(err.Error(), "hearthroom component add ")
		ref, _, _ := strings.Cut(command, "\"")
		p.mustRun(dir, false, []string{"community/game-core@1.10.0", "community/game-turn-ux@1.1.0"}, ref)
		p.mustRun(dir, false, []string{"community/game-core@1.10.0", "community/game-turn-ux@1.1.0", "community/needs-newest@1.0.0"}, "community/needs-newest")
	})
}

// Early versions of the CLI could lock both copies.
func TestCardWithBothCopies(t *testing.T) {
	p := coreCatalog(t)
	dir := t.TempDir()
	p.mustRun(dir, false, []string{"community/ai-judge@1.2.0", "official/game-core@1.9.10"}, "community/ai-judge")
	lock, _ := component.LoadLock(dir)
	other, packages, err := p.catalog().Plan(t.Context(), component.EmptyLock(), []string{"community/game-core"}, false)
	if err != nil {
		t.Fatal(err)
	}
	lock.Set(other.Components)
	if err := component.Install(dir, lock, packages); err != nil {
		t.Fatal(err)
	}
	for _, update := range []bool{false, true} {
		if _, err := p.run(dir, update, "community/game-core"); err == nil || !strings.Contains(err.Error(), "component remove") {
			t.Fatalf("update %v: %v", update, err)
		}
	}
	if _, err := component.Remove(dir, "official/game-core"); err != nil {
		t.Fatal(err)
	}
	p.mustRun(dir, true, []string{"community/ai-judge@1.2.0", "community/game-core@1.9.12"})
}
