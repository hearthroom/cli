package component

import (
	"strings"
	"testing"
)

func TestFetchedComponentKinds(t *testing.T) {
	manifest := func(kind, entry string) []byte {
		return []byte(`{"id":"community/collection","version":"1.0.0","kind":"` + kind + `","engine":"none","rating":"G",` +
			`"title":{"en":"Collection","zh-Hant":"收藏"},"summary":{"en":"Unlocked items","zh-Hant":"已解鎖清單"},` +
			`"license":"MIT","authors":["demo"],"cover":"media/cover.webp",` + entry +
			`"requires":{"protocol":2,"capabilities":[],"components":{}},` +
			`"files":[{"path":"dist/index.mjs","bytes":3,"sha256":"` + strings.Repeat("a", 64) + `"}],` +
			`"provides":{"commands":[],"events":[],"contexts":[],"tools":[],"variables":null},"saveVersion":1,"agentGuide":"AGENTS.md"}`)
	}
	const entry = `"entry":"dist/index.mjs",`
	if err := validateFetchedComponent(manifest("library", entry), "community/collection"); err != nil {
		t.Fatalf("library manifest refused: %v", err)
	}
	err := validateFetchedComponent(manifest("library", ""), "community/collection")
	if err == nil || strings.Contains(err.Error(), "upgrade") {
		t.Fatalf("library without entry: %v", err)
	}
	err = validateFetchedComponent(manifest("widget", entry), "community/collection")
	if err == nil || !strings.Contains(err.Error(), `"widget"`) || !strings.Contains(err.Error(), "hearthroom upgrade") {
		t.Fatalf("unknown kind: %v", err)
	}
}
