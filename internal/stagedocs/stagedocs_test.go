package stagedocs

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// The contract and the documentation travel together: a function the checks
// know but `docs stage` cannot explain means only one of the two was refreshed.
func TestEveryFunctionInTheContractHasAnEntry(t *testing.T) {
	raw, err := os.ReadFile("../check/sandbox-contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Unreleased []string `json:"unreleased"`
		SDK        struct {
			Capabilities []string `json:"capabilities"`
		} `json:"sdk"`
		Events struct {
			Names []string `json:"names"`
		} `json:"events"`
	}
	if err := json.Unmarshal(raw, &contract); err != nil {
		t.Fatal(err)
	}
	for _, name := range contract.SDK.Capabilities {
		if slices.Contains(contract.Unreleased, "method:"+name) {
			continue
		}
		if _, ok := Entry("sdk." + name); !ok {
			t.Errorf("no entry for sdk.%s; run scripts/sync-stage-docs.sh", name)
		}
	}
	for _, name := range contract.Events.Names {
		if slices.Contains(contract.Unreleased, "event:"+name) {
			continue
		}
		if _, ok := Entry(name); !ok {
			t.Errorf("no entry for event %s; run scripts/sync-stage-docs.sh", name)
		}
	}
}

func TestTopicsAreListedInTheOrderOfTheIndex(t *testing.T) {
	topics := Topics()
	if len(topics) < 20 || topics[0].Name != "start" || topics[len(topics)-1].Name != "limits" {
		t.Fatalf("topics = %+v", topics)
	}
	for _, topic := range topics {
		if topic.Title == "" || topic.Summary == "" || !strings.HasPrefix(Page(topic.Name), "# "+topic.Title+"\n") {
			t.Errorf("topic %q does not match its page", topic.Name)
		}
	}
}

func TestEntryIsOnlyThatFunction(t *testing.T) {
	entry, ok := Entry("sdk.save.set")
	if !ok || entry.Topic != "saves" || !strings.HasPrefix(entry.Content, "### `sdk.save.set`\n") || !strings.Contains(entry.Content, "#### Errors") {
		t.Fatalf("entry = %+v", entry)
	}
	if strings.Contains(entry.Content, "### `sdk.save.remove`") {
		t.Fatal("the entry runs into the next one")
	}
	if _, ok := Entry("sdk.save.put"); ok {
		t.Fatal("found an entry for a function that does not exist")
	}
	if last, ok := Entry("sdk.cache.keys"); ok && strings.Contains(last.Content, "\n## ") {
		t.Fatal("the entry runs into the next section")
	}
}

func TestTableMethodAndEventEntries(t *testing.T) {
	create, ok := Entry("sdk.room.create")
	if !ok || create.Topic != "rooms" || !strings.HasPrefix(create.Content, "### `sdk.room.create`\n") || !strings.Contains(create.Content, "capacity") {
		t.Fatalf("sdk.room.create = %+v, ok=%v", create, ok)
	}
	ev, ok := Entry("room:ai")
	if !ok || ev.Topic != "rooms" || !strings.HasPrefix(ev.Content, "### `room:ai`\n") {
		t.Fatalf("room:ai = %+v, ok=%v", ev, ok)
	}
	if _, ok := Entry("sdk.room.nonexistent"); ok {
		t.Fatal("found entry for nonexistent room method")
	}
	if _, ok := Entry("ROOM_UNAVAILABLE"); ok {
		t.Fatal("error code should be matched by Row, not Entry")
	}
	if row, ok := Row("ROOM_UNAVAILABLE"); !ok || row.Topic != "rooms" {
		t.Fatalf("Row(ROOM_UNAVAILABLE) = %+v, ok=%v", row, ok)
	}
}

func TestRowFindsNamesThatStandInTables(t *testing.T) {
	it, ok := Row("BUSY")
	if !ok || it.Topic != "errors" || !strings.Contains(it.Content, "| `BUSY` | ") || !strings.Contains(it.Content, "| errors |") {
		t.Fatalf("row = %+v", it)
	}
	if _, ok := Row("--chat-text"); !ok {
		t.Error("no row for a CSS variable")
	}
	for _, name := range []string{"cardFormat", "NOT_A_CODE", ""} {
		if it, ok := Row(name); ok {
			t.Errorf("Row(%q) = %+v", name, it)
		}
	}
}
