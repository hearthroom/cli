package sync

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestModelNoticesBecomePushWarnings(t *testing.T) {
	var notices []modelNotice
	if err := json.Unmarshal([]byte(`[
		{"retired":["old-model"],"notFound":[],"outcome":"model","next":{"modelId":"new-model","name":"New Model"}},
		{"contextId":"judge","contextName":"Judge","retired":[],"notFound":["odd-name"],"outcome":"main_chat"},
		{"contextId":"clerk","contextName":"Clerk","retired":["Old Family"],"notFound":[],"outcome":"unavailable"},
		{"contextId":"scribe","contextName":"Scribe","retired":["old-model"],"notFound":[],"outcome":"a-later-outcome"}
	]`), &notices); err != nil {
		t.Fatal(err)
	}
	res := &PushResult{}
	res.noteModels(notices)
	res.noteModels(notices)
	if len(res.Warnings) != 4 {
		t.Fatalf("want each notice once, got %q", res.Warnings)
	}
	for i, want := range [][]string{
		{"card.json", "old-model", "New Model"},
		{"contexts/judge.json", "misspelled", "odd-name", "main chat's model"},
		{"contexts/clerk.json", "Old Family", "changed or removed"},
		{"contexts/scribe.json", "old-model"},
	} {
		for _, w := range append(want, "Everything was saved", "hearthroom models --author") {
			if !strings.Contains(res.Warnings[i], w) {
				t.Errorf("%q lacks %q", res.Warnings[i], w)
			}
		}
	}
}
