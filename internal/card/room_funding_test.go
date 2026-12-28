package card

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCheckRoomFunding(t *testing.T) {
	ctx := func(id, extra string) string { return `{"id":"` + id + `","history":"none"` + extra + `}` }
	shared := ctx("npc", `,"room":{"role":"shared","allowTakeover":true}`)
	for _, tc := range []struct {
		name, funding string
		contexts      []string
		want          string // part of the only problem; empty when accepted
	}{
		{"nothing", ``, []string{ctx("a", ``)}, ""},
		{"taken back", `{}`, []string{ctx("a", ``)}, ""},
		{"taken back formatted", "{\r\n }", []string{ctx("a", ``)}, ""},
		{"host pays", `{"modes":["host"],"spendingShown":"each_call","seated":true,"freeFallback":"skip"}`, []string{shared}, ""},
		{"host and split", `{"modes":["host","split"]}`, []string{shared}, ""},
		{"messages only split", `{"modes":["split"]}`, nil, ""},
		{"messages only host", `{"modes":["host"]}`, nil, ""},
		{"split only with shared", `{"modes":["split"]}`, []string{shared, ctx("tip", `,"room":{"role":"personal","optional":true}`)}, ""},
		{"an optional helper", `{"modes":["host"]}`, []string{shared, ctx("tip", `,"room":{"role":"personal","optional":true}`)}, ""},
		{"split only without shared", `{"modes":["split"]}`, []string{ctx("tip", `,"room":{"role":"personal","optional":true}`)}, "at least one context"},
		{"split with needed personal", `{"modes":["split"]}`, []string{shared, ctx("tip", `,"room":{"role":"personal"}`)}, `optional`},
		{"no modes", `{"seated":true}`, []string{shared}, "modes"},
		{"repeated mode", `{"modes":["host","host"]}`, []string{shared}, "modes"},
		{"unknown mode", `{"modes":["free"]}`, []string{shared}, "modes"},
		{"unknown field", `{"modes":["host"],"payer":"x"}`, []string{shared}, "accepts only"},
		{"display", `{"modes":["host"],"spendingShown":"always"}`, []string{shared}, "spendingShown"},
		{"shown", `{"modes":["host"],"spendingShown":"after_segment"}`, []string{shared}, "after_room"},
		{"unknown field", `{"modes":["host"],"estimatedCallsPerRound":4}`, []string{shared}, "accepts only"},
		{"fallback", `{"modes":["host"],"freeFallback":"wait"}`, []string{shared}, "freeFallback"},
		{"no shared context", `{"modes":["host"]}`, []string{ctx("a", ``)}, "at least one context"},
		{"a needed helper", `{"modes":["host"]}`, []string{shared, ctx("tip", `,"room":{"role":"personal"}`)}, "tip"},
		{"role", ``, []string{ctx("a", `,"room":{"role":"mine"}`)}, "contexts/a.json: room.role"},
		{"room field", ``, []string{ctx("a", `,"room":{"role":"shared","pays":1}`)}, "accepts only role"},
		{"optional shared", ``, []string{ctx("a", `,"room":{"role":"shared","optional":true}`)}, "room.optional"},
		{"takeover personal", ``, []string{ctx("a", `,"room":{"role":"personal","allowTakeover":true}`)}, "room.allowTakeover"},
		{"personal with history", ``, []string{`{"id":"a","history":"append","room":{"role":"personal"}}`}, `"history": "none"`},
		{"shared channel history", `{"modes":["host"]}`, []string{`{"id":"wolf","history":{"from":"channel","select":{"audience":["public"]},"render":"{{speaker}}: {{text}}"},"room":{"role":"shared"}}`}, ""},
		{"personal channel history", ``, []string{`{"id":"a","history":{"from":"channel","select":{"audience":["public"]},"render":"{{speaker}}: {{text}}"},"room":{"role":"personal"}}`}, `"history": "none"`},
		{"include left empty", ``, []string{ctx("a", `,"include":[ ],"room":{"role":"personal"}`)}, ""},
		{"include that is not a list", ``, []string{ctx("a", `,"include":{"from":"main"},"room":{"role":"personal"}`)}, "no include"},
		{"personal that reads", ``, []string{ctx("a", `,"include":[{"from":"main","turns":1}],"room":{"role":"personal"}`)}, "no include"},
	} {
		var contexts []json.RawMessage
		for _, c := range tc.contexts {
			contexts = append(contexts, json.RawMessage(c))
		}
		got := CheckRoomFunding(json.RawMessage(tc.funding), contexts)
		if tc.want == "" && len(got) != 0 {
			t.Errorf("%s: %v", tc.name, got)
		}
		if tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)) {
			t.Errorf("%s: %v, want one naming %q", tc.name, got, tc.want)
		}
		for _, p := range got {
			if strings.Contains(p, "not available yet") {
				t.Errorf("%s: stale message %q", tc.name, p)
			}
		}
	}
}

func TestRoomFundingBuildAndPull(t *testing.T) {
	var m Manifest
	if err := json.Unmarshal([]byte(`{"name":"Room","roomFunding":{"modes":["host"]}}`), &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Extra) != 0 {
		t.Fatalf("kept as an unknown field: %v", m.Extra)
	}
	p, err := (&Folder{Manifest: m}).Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := p.Card["roomFunding"].(json.RawMessage); string(raw) != `{"modes":["host"]}` {
		t.Fatalf("sent %v", p.Card["roomFunding"])
	}
	plain, err := (&Folder{Manifest: Manifest{Name: "Plain"}}).Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := plain.Card["roomFunding"]; ok {
		t.Fatal("a card without the setting sends one")
	}
	saved, err := json.Marshal(m)
	if err != nil || !strings.Contains(string(saved), `"roomFunding"`) {
		t.Fatalf("%s %v", saved, err)
	}
}

func TestRoomFundingPullDropsPersonal(t *testing.T) {
	for _, tc := range []struct {
		name, remote, want string
	}{
		{"keeps the author's settings", `{"modes":["host"],"spendingShown":"each_call","seated":true,"freeFallback":"skip","personal":{"free":true}}`, `{"modes":["host"],"spendingShown":"each_call","seated":true,"freeFallback":"skip"}`},
		{"only personal is no setting", `{"personal":{"free":true}}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			f := FromRemote(dir, RemoteDetail{RoleName: "Room", RoomFunding: json.RawMessage(tc.remote)}, "", "", nil, nil)
			if problems := CheckRoomFunding(f.Manifest.RoomFunding, nil); len(problems) != 0 {
				t.Fatalf("pulled card check: %v", problems)
			}
			if tc.want == "" {
				if len(f.Manifest.RoomFunding) != 0 {
					t.Fatalf("kept %s", f.Manifest.RoomFunding)
				}
			} else {
				var got, want any
				if err := json.Unmarshal(f.Manifest.RoomFunding, &got); err != nil {
					t.Fatalf("pulled %s: %v", f.Manifest.RoomFunding, err)
				}
				if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("pulled %s, want %s", f.Manifest.RoomFunding, tc.want)
				}
			}
			if err := f.Save(); err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile(filepath.Join(dir, ManifestFile))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(saved), `"personal"`) {
				t.Fatalf("saved card.json keeps personal: %s", saved)
			}
			if tc.want == "" && strings.Contains(string(saved), `"roomFunding"`) {
				t.Fatalf("saved card.json keeps roomFunding: %s", saved)
			}
		})
	}
}
