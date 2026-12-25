package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hearthroom/cli/internal/output"
)

func runDocs(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	app := &App{Info: BuildInfo{Version: "test"}, Out: output.Printer{Out: &out, Err: &errOut}}
	root := app.rootCommand()
	root.SetArgs(append([]string{"--config-dir", t.TempDir(), "docs", "stage"}, args...))
	err := root.Execute()
	return out.String(), err
}

func TestDocsStageListsTopicsAndPrintsOne(t *testing.T) {
	list, err := runDocs(t)
	if err != nil || !strings.Contains(list, "saves") || !strings.Contains(list, "Saves and cache") {
		t.Fatalf("list: %v\n%s", err, list)
	}
	page, err := runDocs(t, "saves")
	if err != nil || !strings.HasPrefix(page, "# Saves and cache\n") {
		t.Fatalf("page: %v\n%.200s", err, page)
	}
}

func TestDocsStagePrintsOneFunctionHoweverItIsWritten(t *testing.T) {
	want, err := runDocs(t, "sdk.save.set")
	if err != nil || !strings.HasPrefix(want, "### `sdk.save.set`") {
		t.Fatalf("%v\n%.200s", err, want)
	}
	for _, name := range []string{"save.set", "sdk.save.set()"} {
		if got, err := runDocs(t, name); err != nil || got != want {
			t.Errorf("%s: %v\n%.200s", name, err, got)
		}
	}
	if event, err := runDocs(t, "message:done"); err != nil || !strings.HasPrefix(event, "### `message:done`") {
		t.Errorf("event: %v\n%.200s", err, event)
	}
}

func TestDocsStageAllAndJSON(t *testing.T) {
	all, err := runDocs(t, "--all")
	if err != nil || !strings.Contains(all, "# Saves and cache\n") || !strings.Contains(all, "# Limits\n") {
		t.Fatalf("all: %v", err)
	}
	raw, err := runDocs(t, "--json")
	var list struct {
		Topics []struct{ Name, Title, Summary, URL string } `json:"topics"`
	}
	if err != nil || json.Unmarshal([]byte(raw), &list) != nil || len(list.Topics) < 20 || list.Topics[0].URL != "https://sukisuki.ai/en/developers/stage/start" {
		t.Fatalf("json list: %v\n%.300s", err, raw)
	}
	raw, err = runDocs(t, "save.set", "--json")
	var one struct{ Name, Topic, URL, Content string }
	if err != nil || json.Unmarshal([]byte(raw), &one) != nil || one.Name != "sdk.save.set" || one.Topic != "saves" || !strings.HasPrefix(one.Content, "### ") {
		t.Fatalf("json entry: %v\n%.300s", err, raw)
	}
}

func TestDocsStageUnknownNameSaysWhatIsClose(t *testing.T) {
	_, err := runDocs(t, "sdk.save.put")
	if err == nil || !strings.Contains(err.Error(), "sdk.save.set") || !strings.Contains(err.Error(), "hearthroom docs stage") {
		t.Fatalf("err = %v", err)
	}
}
