package card

import (
	"encoding/json"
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
