package game

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/check"
)

var literalConnection = regexp.MustCompile(`(?i)\b(?:fetch|WebSocket|EventSource)\s*\(\s*["']((?:https?|wss?)://[^"'\s]+)`)
var relativeImport = regexp.MustCompile(`\b(?:from\s*|import\s*(?:\(\s*)?)["'](\.\.?/[^"']+)`)
var mainToolStep = regexp.MustCompile(`\bchannel\s*:\s*["']main["']`)

var literalSave = regexp.MustCompile(`\bsdk\.save\.set\s*\(\s*(?:"[^"]+"|\x27[^\x27]+\x27)\s*,\s*`)

func checkScripts(folder *card.Folder, github bool) []Finding {
	var out []Finding
	facts := check.ContractFacts()
	origins := map[string]bool{}
	for _, origin := range facts.Scripts.AssetsLibrary.Origins {
		origins[origin] = true
	}

	inspect := func(name, text string) {
		for _, match := range literalSave.FindAllStringIndex(text, -1) {
			tail := text[match[1]:]
			decode := json.NewDecoder(strings.NewReader(tail))
			var value json.RawMessage
			if err := decode.Decode(&value); err != nil {
				continue
			}
			after := strings.TrimSpace(tail[decode.InputOffset():])
			if !strings.HasPrefix(after, ")") {
				continue
			}
			var compact bytes.Buffer
			if json.Compact(&compact, value) == nil && compact.Len() > facts.Save.MaxValueBytes {
				where := fmt.Sprintf("%s:%d", name, 1+strings.Count(text[:match[0]], "\n"))
				out = append(out, Finding{where, "GAME_SAVE_BUDGET", fmt.Sprintf("This literal save takes %d bytes. The sandbox limit is %d bytes per value.", compact.Len(), facts.Save.MaxValueBytes)})
			}
		}
		for _, match := range literalConnection.FindAllStringSubmatchIndex(text, -1) {
			address, err := url.Parse(text[match[2]:match[3]])
			if err == nil && !origins[address.Scheme+"://"+address.Host] {
				where := fmt.Sprintf("%s:%d", name, 1+strings.Count(text[:match[0]], "\n"))
				out = append(out, Finding{where, "GAME_SANDBOX_HOST", "Use a same-origin relay path or a sandbox-enabled asset library URL instead of " + address.Host + "."})
			}
		}
		if match := relativeImport.FindStringIndex(text); github && match != nil {
			where := fmt.Sprintf("%s:%d", name, 1+strings.Count(text[:match[0]], "\n"))
			out = append(out, Finding{where, "GAME_GITHUB_IMPORT", "Bundle relative JavaScript imports before signing the entry file."})
		}
		if match := mainToolStep.FindStringIndex(text); folder.Manifest.Type == "world" && match != nil {
			where := fmt.Sprintf("%s:%d", name, 1+strings.Count(text[:match[0]], "\n"))
			out = append(out, Finding{where, "GAME_WORLD_MAIN_TOOL", "Use a context step for game tool calls on a world card."})
		}
	}
	if folder.Rules != nil {
		for i, rule := range folder.Rules.Rules {
			inspect(fmt.Sprintf("rules.json/rules/%d/replace", i), rule.Replace)
		}
	}
	manifest, err := Manifest(folder.Dir)
	if err != nil {
		return out
	}
	root, err := os.OpenRoot(folder.Dir)
	if err != nil {
		return out
	}
	defer root.Close()
	for _, item := range manifest.Assets {
		if item.Kind != "script" {
			continue
		}
		if raw, err := root.ReadFile("assets/" + item.Path); err == nil {
			inspect("assets/"+item.Path, string(raw))
		}
	}
	return out
}
