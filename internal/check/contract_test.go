package check

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Compare the embedded SDK with the author's published contract. An internal
// Stage checkout can also validate a candidate before the contract is published.
func TestSandboxSDKContract(t *testing.T) {
	path := os.Getenv("HEARTHROOM_SANDBOX_CONTRACT")
	if path == "" {
		root := os.Getenv("HEARTHROOM_STAGE_SOURCE")
		if root == "" {
			t.Skip("set HEARTHROOM_SANDBOX_CONTRACT to the public contract file")
		}
		path = filepath.Join(root, "contract", "sandbox-contract.json")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stage Contract
	if err := json.Unmarshal(raw, &stage); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(contract.SDK, stage.SDK) || !reflect.DeepEqual(contract.Events, stage.Events) {
		t.Fatal("embedded SDK keys, capabilities, properties or events differ from the author contract; sync internal/check/sandbox-contract.json as docs/testing.md describes")
	}
}

// A name the contract marks as not open yet is a warning, not an error: a card
// may prepare for it as long as it works without it.
func TestNamesThatAreNotOpenYetAreAWarning(t *testing.T) {
	if len(contract.Unreleased) == 0 {
		t.Skip("everything in the contract is open")
	}
	for _, item := range contract.Unreleased {
		name, ok := strings.CutPrefix(item, "method:")
		if !ok {
			continue
		}
		r := &report{}
		scanScript("sdk."+name+"(); sdk."+name+"()", "script", true, r)
		want := "sdk." + name + " is not open yet"
		if strings.HasPrefix(name, "room.") {
			want = "(sdk.room), which are not open yet"
		}
		if len(r.findings) != 1 || r.findings[0].Level != "warning" || !strings.Contains(r.findings[0].Msg, want) {
			t.Errorf("sdk.%s: %+v", name, r.findings)
		}
	}
	r := &report{}
	scanScript("sdk.save.set('a', 1)", "script", true, r)
	if len(r.findings) != 0 {
		t.Errorf("an open function is flagged: %+v", r.findings)
	}
}

// A group in which nothing is open is one warning for the script, whichever of
// its functions and events are used; asking for the feature, or a comment, is none.
func TestAClosedGroupIsReportedOnce(t *testing.T) {
	rooms := []string{"this card uses multiplayer rooms (sdk.room), which are not open yet"}
	for script, want := range map[string][]string{
		`sdk.room.create({}); sdk.room.data.set("a", 1); sdk.on("room:change", draw); sdk.on("room:end", stop)`: rooms,
		`const r = sdk.room; r.create({}); sdk.room`:                                                            rooms,
		`sdk.on("room:change", draw)`:                                                                           rooms,
		`const rooms = sdk.capabilities().rooms`:                                                                nil,
		`// sdk.room.create() later`:                                                                            nil,
		`const m = sdk.message`:                                                                                 nil,
	} {
		r := &report{}
		scanScript(script, "script", true, r)
		if len(r.findings) != len(want) {
			t.Errorf("%s: %+v, want %d", script, r.findings, len(want))
			continue
		}
		for i, text := range want {
			if r.findings[i].Level != "warning" || !strings.Contains(r.findings[i].Msg, text) {
				t.Errorf("%s: %+v, want %q", script, r.findings[i], text)
			}
		}
	}
}

// Every capability the contract declares passes card check, including nested
// ones such as workshop.dlc.list; a misspelled nested name is still an error.
func TestDeclaredCapabilitiesPassTheScriptCheck(t *testing.T) {
	findings := func(script string) []string {
		r := &report{}
		scanScript(script, "script", true, r)
		var out []string
		for _, f := range r.findings {
			if f.Level == "error" {
				out = append(out, f.Msg)
			}
		}
		return out
	}
	if !contains(contract.SDK.Capabilities, "context.showRunning") || !contains(contract.SDK.Capabilities, "workshop.dlc.list") {
		t.Fatal("the embedded contract lacks context.showRunning or workshop.dlc")
	}
	for _, capability := range contract.SDK.Capabilities {
		if got := findings("sdk." + capability + "()"); len(got) != 0 {
			t.Errorf("sdk.%s: %v", capability, got)
		}
	}
	if got := findings("const dlc = sdk.workshop.dlc; sdk.workshop.dlc.set.call(null); sdk.save.get.bind(sdk)"); len(got) != 0 {
		t.Errorf("references are flagged: %v", got)
	}
	for _, name := range []string{"workshop.dlc.lists", "workshop.dlcs.list", "context.showRuning"} {
		if got := findings("sdk." + name + "()"); len(got) != 1 {
			t.Errorf("sdk.%s: %v", name, got)
		}
	}
}
