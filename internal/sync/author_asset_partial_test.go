package sync

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/card"
)

// partialProvider stores one card's author settings the way the provider does: a save replaces
// rules, mountTrigger, mountLayer, pageMode and cardFormat even when they are left out, and keeps
// cardCss and openingPage when they are left out.
type partialProvider struct {
	version  int64
	asset    map[string]any
	bodies   []map[string]any // every accepted author settings body
	refused  int              // version conflicts answered
	readFail bool             // reading the stored settings fails
	bump     bool             // another editor saves right after the next read
	wiped    bool             // another editor deletes all of it right after the next read
	pageFail bool             // the raw upload of a large page fails
}

func (p *partialProvider) save(in map[string]any) {
	next := map[string]any{"rules": []any{}, "mountTrigger": "", "mountLayer": "", "pageMode": "classic", "cardFormat": ""}
	for k := range next {
		if v, ok := in[k]; ok && v != nil && !(k == "pageMode" && v == "") {
			next[k] = v
		}
	}
	for _, k := range []string{"cardCss", "openingPage", "openingMode"} {
		if v, ok := in[k]; ok {
			next[k] = v
		} else if v, ok := p.asset[k]; ok {
			next[k] = v
		}
	}
	if in["openingPageClear"] == true {
		next["openingPage"] = ""
	}
	if _, ok := next["openingMode"]; !ok && p.version == 0 && next["cardFormat"] == "fengyue" {
		next["openingMode"] = "page"
	}
	p.asset = next
	p.version++
	p.bodies = append(p.bodies, in)
}

func (p *partialProvider) serve(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var in map[string]any
		_ = json.Unmarshal(raw, &in)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/open/v1/role/author-asset":
			if p.readFail {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			out := map[string]any{"status": "none", "version": p.version, "rules": []any{}, "pageMode": "classic"}
			for k, v := range p.asset {
				out[k] = v
			}
			_ = json.NewEncoder(w).Encode(out)
			if p.wiped {
				p.wiped, p.asset, p.version = false, nil, 0
			}
			if p.bump {
				p.bump = false
				p.asset["pageMode"] = "immersive"
				p.version++
			}
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/author-asset"):
			if v, _ := in["version"].(float64); int64(v) != p.version {
				p.refused++
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"version_conflict"}`))
				return
			}
			p.save(in)
			_ = json.NewEncoder(w).Encode(map[string]any{"version": p.version})
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/opening-page") && p.pageFail:
			w.WriteHeader(http.StatusBadRequest)
		case r.URL.Path == "/open/v1/me":
			_, _ = w.Write([]byte(`{"accountNumId":7}`))
		case r.URL.Path == "/open/v1/role/provision" || strings.HasSuffix(r.URL.Path, "/ensure"):
			_, _ = w.Write([]byte(`{"roleId":"new"}`))
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/open/v1/trial-cards/"):
			if aa, ok := in["authorAsset"].(map[string]any); ok {
				p.save(aa)
			} else { // a trial document without the section deletes what is stored
				p.asset, p.version = nil, 0
			}
			_, _ = w.Write([]byte(`{"roleId":"r1","clientKey":"k","changed":["authorAsset"]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/open/v1/role":
			_, _ = w.Write([]byte(`{"roleId":"r1","roleVisibility":"unlisted"}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// storedAuthorAsset is a sandbox card whose rule carries a field this CLI does not know.
func storedAuthorAsset() *partialProvider {
	return &partialProvider{version: 5, asset: map[string]any{
		"rules":        []any{map[string]any{"id": "bar", "find": "x", "replace": "y", "enabled": true, "futureField": "kept"}},
		"mountTrigger": "[bar]", "mountLayer": "under", "pageMode": "sandbox", "cardFormat": "tavern",
		"cardCss": "p{color:red}", "openingPage": "<p>stored</p>",
	}}
}

// onlyFiles is a card folder whose author settings are just the named files.
func onlyFiles(t *testing.T, files map[string]string) *card.Folder {
	t.Helper()
	f, err := card.Init(t.TempDir(), "Partial", "en")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{card.RulesFile, card.CardCSSFile, card.OpeningFile} {
		if err := os.Remove(filepath.Join(f.Dir, name)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(f.Dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return reload(t, f)
}

func reload(t *testing.T, f *card.Folder) *card.Folder {
	t.Helper()
	f, err := card.Load(f.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

var singleFiles = []struct{ file, text, field string }{
	{card.OpeningFile, "<p>new page</p>", "openingPage"},
	{card.CardCSSFile, "p{color:blue}", "cardCss"},
	{card.RulesFile, `{"rules":[{"id":"n","find":"a","replace":"b","enabled":true}],"pageMode":"immersive"}`, "rules"},
}

// Each of the three files is sent when it is the only one, to a new trial or owned card.
func TestSingleAuthorFileIsSent(t *testing.T) {
	for _, tc := range singleFiles {
		for name, opts := range map[string]PushOptions{"trial": {SkipMedia: true}, "owned": {Create: true, SkipMedia: true}} {
			t.Run(tc.file+"/"+name, func(t *testing.T) {
				p := &partialProvider{}
				f := onlyFiles(t, map[string]string{tc.file: tc.text})
				if _, err := Push(context.Background(), pushClient(p.serve(t)), f, opts); err != nil {
					t.Fatal(err)
				}
				if len(p.bodies) != 1 {
					t.Fatalf("author settings saved %d times, want 1", len(p.bodies))
				}
				for _, other := range singleFiles {
					_, sent := p.bodies[0][other.field]
					// rules always travels with the section; a missing rules.json must not name a file's content.
					if want := other.file == tc.file || other.field == "rules"; sent != want {
						t.Errorf("%s sent=%v, want %v", other.field, sent, want)
					}
				}
				if tc.field != "rules" && p.asset[tc.field] != tc.text {
					t.Errorf("stored %s = %v", tc.field, p.asset[tc.field])
				}
			})
		}
	}
}

// Pushing one file to an owned card leaves what the missing files hold as it was, whether the
// folder knows the stored version, has none, or loses a race with another editor.
func TestMissingAuthorFilesKeepStoredSettings(t *testing.T) {
	for _, tc := range singleFiles {
		for name, known := range map[string]int64{"known version": 5, "unknown version": 0, "stale version": 3} {
			t.Run(tc.file+"/"+name, func(t *testing.T) {
				p := storedAuthorAsset()
				want := storedAuthorAsset().asset
				f := onlyFiles(t, map[string]string{tc.file: tc.text})
				f.State = card.State{Target: "owned", RoleID: "r1", AuthorAssetVersion: known}
				res, err := Push(context.Background(), pushClient(p.serve(t)), f, PushOptions{SkipMedia: true})
				if err != nil {
					t.Fatal(err)
				}
				if tc.file == card.RulesFile {
					for _, k := range []string{"cardCss", "openingPage"} {
						if p.asset[k] != want[k] {
							t.Errorf("%s = %v, want %v", k, p.asset[k], want[k])
						}
					}
					if p.asset["pageMode"] != "immersive" {
						t.Errorf("rules.json was not saved: %v", p.asset)
					}
					return
				}
				want[tc.field] = tc.text
				if !reflect.DeepEqual(p.asset, want) {
					t.Errorf("stored settings\n got %v\nwant %v", p.asset, want)
				}
				kept := []string{card.RulesFile, card.CardCSSFile}
				if tc.file == card.CardCSSFile {
					kept[1] = card.OpeningFile
				}
				if !reflect.DeepEqual(res.Kept, kept) || len(res.Cleared) != 0 {
					t.Errorf("kept %v cleared %v, want kept %v", res.Kept, res.Cleared, kept)
				}
				if f.State.AuthorAssetVersion != 6 {
					t.Errorf("recorded version %d, want 6", f.State.AuthorAssetVersion)
				}
			})
		}
	}
}

func TestMissingRulesKeepAnotherEditorsSave(t *testing.T) {
	p := storedAuthorAsset()
	p.bump = true
	f := onlyFiles(t, map[string]string{card.OpeningFile: "<p>new page</p>"})
	f.State = card.State{Target: "owned", RoleID: "r1", AuthorAssetVersion: 5}
	if _, err := Push(context.Background(), pushClient(p.serve(t)), f, PushOptions{SkipMedia: true}); err != nil {
		t.Fatal(err)
	}
	if p.refused != 1 || p.asset["pageMode"] != "immersive" || p.asset["openingPage"] != "<p>new page</p>" {
		t.Fatalf("conflicts %d, stored %v", p.refused, p.asset)
	}
}

// Without the stored rules the save would erase them, so the push stops first.
func TestMissingRulesStopWhenStoredSettingsUnreadable(t *testing.T) {
	p := storedAuthorAsset()
	p.readFail = true
	f := onlyFiles(t, map[string]string{card.OpeningFile: "<p>new page</p>"})
	f.State = card.State{Target: "owned", RoleID: "r1", AuthorAssetVersion: 5}
	if _, err := Push(context.Background(), pushClient(p.serve(t)), f, PushOptions{SkipMedia: true}); err == nil || len(p.bodies) != 0 {
		t.Fatalf("err=%v saves=%d", err, len(p.bodies))
	}
}

// Removing the only author file after pushing it clears that page and nothing else.
func TestRemovingTheOnlyOpeningPageClearsIt(t *testing.T) {
	p := storedAuthorAsset()
	srv := p.serve(t)
	f := onlyFiles(t, map[string]string{card.OpeningFile: "<p>new page</p>"})
	f.State = card.State{Target: "owned", RoleID: "r1", AuthorAssetVersion: 5}
	if _, err := Push(context.Background(), pushClient(srv), f, PushOptions{SkipMedia: true}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(f.Dir, card.OpeningFile)); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ { // the second push has nothing left to say
		if _, err := Push(context.Background(), pushClient(srv), reload(t, f), PushOptions{SkipMedia: true}); err != nil {
			t.Fatal(err)
		}
	}
	want := storedAuthorAsset().asset
	want["openingPage"] = ""
	if len(p.bodies) != 2 || !reflect.DeepEqual(p.asset, want) {
		t.Fatalf("saves %d, stored %v", len(p.bodies), p.asset)
	}
}

// Trial cards follow the same rule, also when all three files are missing.
func TestTrialMissingAuthorFilesKeepStoredSettings(t *testing.T) {
	for _, tc := range append(singleFiles[:2:2], struct{ file, text, field string }{}) {
		t.Run("only "+tc.file, func(t *testing.T) {
			p := storedAuthorAsset()
			want := storedAuthorAsset().asset
			files := map[string]string{}
			if tc.file != "" {
				files[tc.file], want[tc.field] = tc.text, tc.text
			}
			f := onlyFiles(t, files)
			f.State = card.State{Target: "trial", RoleID: "r1", TrialKey: "k"}
			if _, err := Push(context.Background(), pushClient(p.serve(t)), f, PushOptions{SkipMedia: true}); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(p.asset, want) {
				t.Errorf("stored settings\n got %v\nwant %v", p.asset, want)
			}
		})
	}
}

// A file this folder pushed and then removed or emptied is cleared on the site once; the other
// two stay, and what the site holds afterwards is left alone.
func TestRemovedAuthorFileClearsWhatThisFolderSent(t *testing.T) {
	files := map[string]string{
		card.RulesFile:   `{"rules":[{"id":"n","find":"a","replace":"b","enabled":true}],"mountTrigger":"[n]","pageMode":"sandbox","cardFormat":"tavern"}`,
		card.CardCSSFile: "p{color:blue}",
		card.OpeningFile: "<p>page</p>",
	}
	for target, state := range map[string]card.State{
		"owned": {Target: "owned", RoleID: "r1"},
		"trial": {Target: "trial", RoleID: "r1", TrialKey: "k"},
	} {
		for _, file := range []string{card.RulesFile, card.CardCSSFile, card.OpeningFile} {
			for _, how := range []string{"removed", "emptied", "no rules"} {
				if how == "no rules" && file != card.RulesFile {
					continue
				}
				t.Run(target+"/"+file+"/"+how, func(t *testing.T) {
					p := &partialProvider{}
					srv := p.serve(t)
					f := onlyFiles(t, files)
					f.State = state
					push := func(want ...card.ClearedFile) {
						t.Helper()
						for _, dry := range []bool{true, false} {
							saves := len(p.bodies)
							res, err := Push(context.Background(), pushClient(srv), f, PushOptions{SkipMedia: true, DryRun: dry})
							if err != nil {
								t.Fatal(err)
							}
							if !reflect.DeepEqual(res.Cleared, want) || dry && len(p.bodies) != saves {
								t.Fatalf("dry run %v: cleared %v, want %v; saves %d", dry, res.Cleared, want, len(p.bodies)-saves)
							}
						}
						f = reload(t, f)
					}
					push()
					want := map[string]any{}
					for k, v := range p.asset {
						want[k] = v
					}
					path := filepath.Join(f.Dir, file)
					if how == "removed" {
						if err := os.Remove(path); err != nil {
							t.Fatal(err)
						}
					} else {
						text := ""
						if how == "no rules" {
							text = `{"rules":[]}`
						}
						if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
							t.Fatal(err)
						}
					}
					f = reload(t, f)
					push(card.ClearedFile{File: file, Removed: how == "removed"})
					switch file {
					case card.RulesFile:
						want["rules"], want["mountTrigger"], want["pageMode"], want["cardFormat"] = []any{}, "", "classic", ""
					case card.CardCSSFile:
						want["cardCss"] = ""
					case card.OpeningFile:
						want["openingPage"] = ""
					}
					if !reflect.DeepEqual(p.asset, want) {
						t.Fatalf("after clearing\n got %v\nwant %v", p.asset, want)
					}
					if how != "removed" {
						return
					}
					// Written on the site after the clear: the folder has no such file, so it stays.
					p.asset["rules"] = []any{map[string]any{"id": "site", "find": "s", "replace": "t", "enabled": true}}
					p.asset["cardCss"], p.asset["openingPage"] = "site{}", "<p>site</p>"
					p.version++
					saved := map[string]any{"rules": p.asset["rules"], "cardCss": "site{}", "openingPage": "<p>site</p>"}
					other := card.CardCSSFile
					if file == other {
						other = card.OpeningFile
					}
					if err := os.WriteFile(filepath.Join(f.Dir, other), []byte("changed"), 0o644); err != nil {
						t.Fatal(err)
					}
					f = reload(t, f)
					push()
					field := map[string]string{card.RulesFile: "rules", card.CardCSSFile: "cardCss", card.OpeningFile: "openingPage"}[file]
					if !reflect.DeepEqual(p.asset[field], saved[field]) {
						t.Fatalf("%s written on the site was replaced: %v", field, p.asset[field])
					}
				})
			}
		}
	}
}

// Rules pulled from the site and then deleted from the folder are cleared too.
func TestPulledRulesRemovedFromTheFolderAreCleared(t *testing.T) {
	asset := storedAuthorAsset().asset
	asset["status"], asset["version"] = "none", 5
	pull, _ := pullServer(t, asset, nil)
	defer pull.Close()
	dir := t.TempDir()
	if _, err := Pull(context.Background(), pushClient(pull), "r1", dir, PullOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, card.RulesFile)); err != nil {
		t.Fatal(err)
	}
	f, err := card.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := storedAuthorAsset()
	srv := p.serve(t)
	f.State.API = srv.URL
	if _, err := Push(context.Background(), pushClient(srv), f, PushOptions{SkipMedia: true}); err != nil {
		t.Fatal(err)
	}
	if rules, _ := p.asset["rules"].([]any); len(rules) != 0 || p.asset["cardCss"] != "p{color:red}" || strings.TrimSpace(p.asset["openingPage"].(string)) != "<p>stored</p>" {
		t.Fatalf("stored %v", p.asset)
	}
}

// A card created for local pictures starts without the previous card's record of author files.
func TestCardCreatedForPicturesForgetsAuthorFiles(t *testing.T) {
	for _, target := range []string{"owned", "trial"} {
		t.Run(target, func(t *testing.T) {
			f := onlyFiles(t, nil)
			if err := os.MkdirAll(filepath.Join(f.Dir, card.AssetsDir), 0o755); err != nil {
				t.Fatal(err)
			}
			f.Manifest.Media.Portrait = "assets/a.png"
			f.State = card.State{Target: "owned", RoleID: "old", AuthorAssetVersion: 4, RulesSent: true, CardCSSSent: true, OpeningPageSent: true}
			owned := target == "owned"
			id, err := ensureCardImageTarget(context.Background(), pushClient((&partialProvider{}).serve(t)), f, "", owned, PushOptions{Create: owned}, &PushResult{})
			if err != nil || id != "new" {
				t.Fatal(id, err)
			}
			if got := f.ClearedAuthorFiles(); len(got) != 0 || f.State.AuthorAssetVersion != 0 {
				t.Errorf("new card: would clear %v, version %d", got, f.State.AuthorAssetVersion)
			}
		})
	}
}

// Everything was deleted on the site after the first read: the retry must not bring it back.
func TestDeletedSettingsAreNotRestored(t *testing.T) {
	p := storedAuthorAsset()
	p.wiped = true
	f := onlyFiles(t, map[string]string{card.CardCSSFile: "p{}"})
	f.State = card.State{Target: "owned", RoleID: "r1", AuthorAssetVersion: 5}
	res, err := Push(context.Background(), pushClient(p.serve(t)), f, PushOptions{SkipMedia: true})
	if err != nil {
		t.Fatal(err)
	}
	if rules, _ := p.asset["rules"].([]any); p.refused != 1 || len(rules) != 0 || p.asset["mountTrigger"] != "" || p.asset["cardCss"] != "p{}" || len(res.Kept) != 0 {
		t.Fatalf("conflicts %d, kept %v, stored %v", p.refused, res.Kept, p.asset)
	}
}

// The document was saved and only the large page failed: the record says so.
func TestLargePageFailureKeepsTheRecordOfSavedFiles(t *testing.T) {
	for target, state := range map[string]card.State{
		"owned": {Target: "owned", RoleID: "r1", CardCSSSent: true},
		"trial": {Target: "trial", RoleID: "r1", TrialKey: "k", CardCSSSent: true},
	} {
		t.Run(target, func(t *testing.T) {
			p := &partialProvider{pageFail: true}
			f := onlyFiles(t, map[string]string{card.RulesFile: singleFiles[2].text, card.OpeningFile: "<p>" + strings.Repeat("x", openingPageInlineMax) + "</p>"})
			f.State = state
			if _, err := Push(context.Background(), pushClient(p.serve(t)), f, PushOptions{SkipMedia: true}); err == nil || !strings.Contains(err.Error(), "upload opening.html") {
				t.Fatalf("the page upload did not fail: %v", err)
			}
			if f = reload(t, f); !f.State.RulesSent || f.State.CardCSSSent || f.State.OpeningPageSent {
				t.Fatalf("state %+v", f.State)
			}
		})
	}
}

// An empty file clears content this folder never pushed or pulled. Only the site knows there is
// any, so the push and its dry run look and say so; with nothing there, nothing is reported.
func TestEmptyFileWithoutARecordIsReported(t *testing.T) {
	files := map[string]string{card.RulesFile: `{"rules":[]}`, card.CardCSSFile: "", card.OpeningFile: ""}
	all := []card.ClearedFile{{File: card.RulesFile}, {File: card.CardCSSFile}, {File: card.OpeningFile}}
	for target, state := range map[string]card.State{
		"owned": {Target: "owned", RoleID: "r1", AuthorAssetVersion: 5},
		"trial": {Target: "trial", RoleID: "r1", TrialKey: "k"},
	} {
		t.Run(target, func(t *testing.T) {
			p := storedAuthorAsset()
			c := pushClient(p.serve(t))
			f := onlyFiles(t, files)
			f.State = state
			for _, step := range []struct {
				opts PushOptions
				want []card.ClearedFile
			}{
				{PushOptions{SkipMedia: true, DryRun: true}, all},
				{PushOptions{SkipMedia: true}, all},
				{PushOptions{SkipMedia: true, Force: true}, nil},
			} {
				res, err := Push(context.Background(), c, f, step.opts)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(res.Cleared, step.want) || len(res.Kept) != 0 {
					t.Fatalf("%+v: cleared %v, kept %v", step.opts, res.Cleared, res.Kept)
				}
			}
			if rules, _ := p.asset["rules"].([]any); len(rules) != 0 || p.asset["cardCss"] != "" || p.asset["openingPage"] != "" {
				t.Fatalf("stored %v", p.asset)
			}
		})
	}
}

// Relinking to another card reads that card; the record of the first one says nothing about it.
func TestDryRunOnAnotherCardUsesThatCard(t *testing.T) {
	p := storedAuthorAsset()
	f := onlyFiles(t, map[string]string{card.OpeningFile: "<p>new page</p>"})
	f.State = card.State{Target: "owned", RoleID: "other", RulesSent: true, CardCSSSent: true}
	res, err := Push(context.Background(), pushClient(p.serve(t)), f, PushOptions{SkipMedia: true, To: "r1", Force: true, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Cleared) != 0 || !reflect.DeepEqual(res.Kept, []string{card.RulesFile, card.CardCSSFile}) || !f.State.RulesSent {
		t.Fatalf("cleared %v, kept %v", res.Cleared, res.Kept)
	}
}

// rules.json that keeps its page settings but lists no rules clears the rules; the push says so.
func TestEmptyRuleListWithPageSettingsIsReported(t *testing.T) {
	const rule = `{"id":"n","find":"a","replace":"b","enabled":true}`
	want := []card.ClearedFile{{File: card.RulesFile, RulesOnly: true}}
	for target, state := range map[string]card.State{
		"owned": {Target: "owned", RoleID: "r1"},
		"trial": {Target: "trial", RoleID: "r1", TrialKey: "k"},
	} {
		for _, recorded := range []bool{true, false} {
			t.Run(target+map[bool]string{true: "/pushed here", false: "/no record"}[recorded], func(t *testing.T) {
				p := &partialProvider{}
				c := pushClient(p.serve(t))
				f := onlyFiles(t, map[string]string{card.RulesFile: `{"rules":[` + rule + `],"pageMode":"immersive"}`})
				f.State = state
				push := func(opts PushOptions, want []card.ClearedFile) {
					t.Helper()
					opts.SkipMedia = true
					res, err := Push(context.Background(), c, f, opts)
					if err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(res.Cleared, want) || len(res.Kept) != 0 {
						t.Fatalf("%+v: cleared %v, want %v; kept %v", opts, res.Cleared, want, res.Kept)
					}
				}
				push(PushOptions{}, nil)
				if !recorded { // the record an older CLI leaves
					f.State.RulesSent, f.State.RuleListSent = false, false
					if err := f.SaveState(); err != nil {
						t.Fatal(err)
					}
				}
				if err := os.WriteFile(filepath.Join(f.Dir, card.RulesFile), []byte(`{"rules":[],"pageMode":"immersive"}`), 0o644); err != nil {
					t.Fatal(err)
				}
				f = reload(t, f)
				push(PushOptions{DryRun: true}, want)
				if rules, _ := p.asset["rules"].([]any); len(rules) != 1 {
					t.Fatalf("the preview changed the card: %v", p.asset)
				}
				push(PushOptions{}, want)
				if rules, _ := p.asset["rules"].([]any); len(rules) != 0 || p.asset["pageMode"] != "immersive" {
					t.Fatalf("stored %v", p.asset)
				}
				f = reload(t, f)
				push(PushOptions{Force: true}, nil)
			})
		}
	}
}

// A card that opened on its page and has neither the page nor choices left opens on the message.
func TestClearingTheOpeningPageResetsTheOpeningMode(t *testing.T) {
	const withRule = `{"rules":[{"id":"n","find":"a","replace":"b","enabled":true}]`
	for target, state := range map[string]card.State{
		"owned": {Target: "owned", RoleID: "r1"},
		"trial": {Target: "trial", RoleID: "r1", TrialKey: "k"},
	} {
		for _, tc := range []struct {
			name, rules string
			remove      []string
			after       string // rules.json after the first push, when it changes
			choices     bool
			opening     string // welcome.md after the first push, when it changes
			want        string
		}{
			{"rules and page removed", withRule + `,"openingMode":"page"}`, []string{card.RulesFile, card.OpeningFile}, "", false, "", "greeting"},
			{"page removed, mode chosen on the site", withRule + `}`, []string{card.OpeningFile}, "", false, "", "greeting"},
			{"page stays", withRule + `,"openingMode":"page"}`, []string{card.RulesFile}, "", false, "", "page"},
			{"mode still written", withRule + `,"openingMode":"page"}`, []string{card.OpeningFile}, "", false, "", "page"},
			{"choices left", withRule + `}`, []string{card.OpeningFile}, "", true, "", "page"},
			{"opens on the page by format", withRule + `,"cardFormat":"fengyue"}`, []string{card.OpeningFile}, "", false, "", "page"},
			{"only the rule list emptied", withRule + `,"pageMode":"immersive","openingMode":"page"}`, nil, `{"rules":[],"pageMode":"immersive"}`, false, "", "page"},
			{"no opening message", withRule + `}`, []string{card.OpeningFile}, "", false, " \n", "page"},
		} {
			t.Run(target+"/"+tc.name, func(t *testing.T) {
				p := &partialProvider{}
				c := pushClient(p.serve(t))
				files := map[string]string{card.RulesFile: tc.rules, card.OpeningFile: "<p>page</p>", card.WelcomeFile: "Hello."}
				f := onlyFiles(t, files)
				f.State = state
				if tc.choices {
					f.Manifest.Prologue = []string{"Go in"}
				}
				if _, err := Push(context.Background(), c, f, PushOptions{SkipMedia: true}); err != nil {
					t.Fatal(err)
				}
				p.asset["openingMode"] = "page"
				for _, file := range tc.remove {
					if err := os.Remove(filepath.Join(f.Dir, file)); err != nil {
						t.Fatal(err)
					}
				}
				if tc.after != "" {
					if err := os.WriteFile(filepath.Join(f.Dir, card.RulesFile), []byte(tc.after), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				if tc.opening != "" {
					if err := os.WriteFile(filepath.Join(f.Dir, card.WelcomeFile), []byte(tc.opening), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				prologue := f.Manifest.Prologue
				f = reload(t, f)
				f.Manifest.Prologue = prologue
				for _, dry := range []bool{true, false} {
					res, err := Push(context.Background(), c, f, PushOptions{SkipMedia: true, DryRun: dry})
					if err != nil {
						t.Fatal(err)
					}
					if res.OpeningModeReset != (tc.want == "greeting") {
						t.Fatalf("dry run %v: reset %v", dry, res.OpeningModeReset)
					}
				}
				if p.asset["openingMode"] != tc.want {
					t.Fatalf("opening mode %v, want %s", p.asset["openingMode"], tc.want)
				}
			})
		}
	}
}

// The preview lists what a push would send, not every section the folder has.
func TestDryRunListsOnlyChangedSections(t *testing.T) {
	t.Run("with an opening message", func(t *testing.T) { dryRunListsOnlyChangedSections(t, "Hello.") })
	t.Run("empty welcome.md is skipped", func(t *testing.T) { dryRunListsOnlyChangedSections(t, "") })
}

func dryRunListsOnlyChangedSections(t *testing.T, opening string) {
	p := &partialProvider{}
	c := pushClient(p.serve(t))
	f := onlyFiles(t, map[string]string{card.CardCSSFile: "p{}", card.WelcomeFile: opening})
	f.State = card.State{Target: "owned", RoleID: "r1"}
	push := func(opts PushOptions) *PushResult {
		t.Helper()
		opts.SkipMedia = true
		res, err := Push(context.Background(), c, f, opts)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	first := push(PushOptions{DryRun: true})
	all := first.Changed
	if slices.Contains(all, card.SectionWelcome) != (opening != "") || !slices.Contains(all, card.SectionCard) {
		t.Fatalf("first push: %v", all)
	}
	sent := push(PushOptions{})
	slices.Sort(sent.Changed)
	if got := slices.Sorted(slices.Values(all)); !reflect.DeepEqual(got, sent.Changed) || !reflect.DeepEqual(first.Skipped, sent.Skipped) {
		t.Fatalf("preview %v skipped %v, sent %v skipped %v", got, first.Skipped, sent.Changed, sent.Skipped)
	}
	f = reload(t, f)
	if res := push(PushOptions{DryRun: true}); len(res.Changed) != 0 || len(res.Unchanged) != len(all) {
		t.Fatalf("nothing changed: %v / %v", res.Changed, res.Unchanged)
	}
	if err := os.WriteFile(filepath.Join(f.Dir, card.CardCSSFile), []byte("p{color:red}"), 0o644); err != nil {
		t.Fatal(err)
	}
	f = reload(t, f)
	preview := push(PushOptions{DryRun: true}).Changed
	if sent := push(PushOptions{}).Changed; !reflect.DeepEqual(preview, []string{card.SectionAuthorAsset}) || !reflect.DeepEqual(preview, sent) {
		t.Fatalf("preview %v, sent %v", preview, sent)
	}
	if forced := push(PushOptions{DryRun: true, Force: true}).Changed; !reflect.DeepEqual(forced, all) {
		t.Fatalf("--force sends everything: %v", forced)
	}
}

// A blank opening is accepted or skipped by the mode the card has after the push, so the preview
// follows rules.json before the card's own setting.
func TestDryRunJudgesABlankOpeningByTheModeAfterThePush(t *testing.T) {
	for _, tc := range []struct {
		name, rules string
		stored      *partialProvider
		state       card.State
		skipped     bool
	}{
		{"rules.json turns the page mode off", `{"rules":[],"pageMode":"immersive","openingMode":"greeting"}`,
			&partialProvider{version: 2, asset: map[string]any{"openingMode": "page"}}, card.State{Target: "owned", RoleID: "r1", AuthorAssetVersion: 2}, true},
		{"the site chose the page mode", `{"rules":[],"pageMode":"immersive"}`,
			&partialProvider{version: 2, asset: map[string]any{"openingMode": "page"}}, card.State{Target: "owned", RoleID: "r1", AuthorAssetVersion: 2}, false},
		{"new card that opens on its page by format", `{"rules":[],"cardFormat":"fengyue"}`, &partialProvider{}, card.State{}, false},
		{"new card that opens on the message", `{"rules":[],"pageMode":"immersive"}`, &partialProvider{}, card.State{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := pushClient(tc.stored.serve(t))
			f := onlyFiles(t, map[string]string{card.RulesFile: tc.rules, card.WelcomeFile: ""})
			f.State = tc.state
			for _, dry := range []bool{true, false} {
				res, err := Push(context.Background(), c, f, PushOptions{SkipMedia: true, DryRun: dry, Create: tc.state.RoleID == ""})
				if err != nil {
					t.Fatal(err)
				}
				if (len(res.Skipped) == 1) != tc.skipped || slices.Contains(res.Changed, card.SectionWelcome) == tc.skipped {
					t.Errorf("dry run %v: skipped %v, changed %v", dry, res.Skipped, res.Changed)
				}
			}
		})
	}
}

// The address of a new card picture is known only after the upload, so the preview cannot see
// the card fields change; the picture itself says they do.
func TestDryRunListsTheCardForANewPicture(t *testing.T) {
	for target, state := range map[string]card.State{
		"owned": {Target: "owned", RoleID: "r1"},
		"trial": {Target: "trial", RoleID: "r1", TrialKey: "k"},
	} {
		t.Run(target, func(t *testing.T) {
			c := pushClient((&partialProvider{}).serve(t))
			f := onlyFiles(t, nil)
			f.State = state
			if _, err := Push(context.Background(), c, f, PushOptions{SkipMedia: true}); err != nil {
				t.Fatal(err)
			}
			f = reload(t, f)
			if err := os.MkdirAll(filepath.Join(f.Dir, card.AssetsDir), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(f.Dir, card.AssetsDir, "a.png"), []byte("png"), 0o644); err != nil {
				t.Fatal(err)
			}
			f.Manifest.Media.Portrait = card.AssetsDir + "/a.png"
			res, err := Push(context.Background(), c, f, PushOptions{DryRun: true})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(res.Changed, card.SectionCard) || slices.Contains(res.Unchanged, card.SectionCard) {
				t.Errorf("changed %v, unchanged %v", res.Changed, res.Unchanged)
			}
		})
	}
}
