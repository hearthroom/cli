// Package stagedocs carries the Stage API, the reference for what a card can
// use on the chat page, as it was when this version of the CLI was built.
//
// docs/ is a copy of https://sukisuki.ai/en/developers/stage.md and its topics.
// Never edit it here: scripts/sync-stage-docs.sh replaces it.
package stagedocs

import (
	"embed"
	"regexp"
	"strings"
	"sync"
)

//go:embed docs/*.md
var files embed.FS

// Topic is one page of the documentation.
type Topic struct {
	Name    string `json:"name"`
	Title   string `json:"title"`
	Summary string `json:"summary"`
	URL     string `json:"url"`
}

// Item is the entry of one function or event.
type Item struct {
	Name    string `json:"name"`
	Topic   string `json:"topic"`
	URL     string `json:"url"`
	Content string `json:"content"`
}

var (
	indexLine   = regexp.MustCompile(`(?m)^- \[(.+?)\]\((https://\S+/stage/([a-z-]+))\.md\): (.+)$`)
	heading     = regexp.MustCompile("(?m)^#{2,3} .*$")
	itemName    = regexp.MustCompile("^### `([^`]+)`$")
	tableRow    = regexp.MustCompile("^\\| `([^`]+)` \\| (.+) \\|$")
	tableMethod = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*(?:\.[a-zA-Z0-9]+)+$`)
	tableEvent  = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*:[a-zA-Z0-9:]+$`)
)

func read(name string) string {
	b, err := files.ReadFile("docs/" + name + ".md")
	if err != nil {
		return ""
	}
	// Git on Windows checks the pages out with CRLF, and a build there embeds them so.
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// Topics lists the pages in reading order.
var Topics = sync.OnceValue(func() []Topic {
	var out []Topic
	for _, m := range indexLine.FindAllStringSubmatch(read("index"), -1) {
		out = append(out, Topic{Name: m[3], Title: m[1], Summary: m[4], URL: m[2]})
	}
	return out
})

// Page returns the Markdown of a topic, or "" when there is no such topic.
func Page(topic string) string {
	for _, t := range Topics() {
		if t.Name == topic {
			return read(topic)
		}
	}
	return ""
}

// Items lists every function and event that has an entry.
var Items = sync.OnceValue(func() []Item {
	var out []Item
	seen := map[string]bool{}
	topics := Topics()
	// Pass 1: dedicated `### ` sections across all topics take precedence.
	for _, t := range topics {
		text := read(t.Name)
		at := heading.FindAllStringIndex(text, -1)
		for i, h := range at {
			m := itemName.FindStringSubmatch(text[h[0]:h[1]])
			if m == nil {
				continue
			}
			end := len(text)
			if i+1 < len(at) {
				end = at[i+1][0]
			}
			seen[m[1]] = true
			out = append(out, Item{Name: m[1], Topic: t.Name, URL: t.URL, Content: strings.TrimSpace(text[h[0]:end]) + "\n"})
		}
	}
	// Pass 2: topics that document methods and events concisely in `| Name | Meaning |`
	// tables (for example `room.create` as shorthand for `sdk.room.create`).
	for _, t := range topics {
		lines := strings.Split(read(t.Name), "\n")
		inNameTable := false
		for i, line := range lines {
			if line == "| Name | Meaning |" && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "|--") {
				inNameTable = true
				continue
			}
			if inNameTable && strings.HasPrefix(line, "|--") {
				continue
			}
			if !strings.HasPrefix(line, "|") {
				inNameTable = false
				continue
			}
			if !inNameTable {
				continue
			}
			m := tableRow.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			rawName, meaning := m[1], strings.TrimSpace(m[2])
			var name string
			switch {
			case tableMethod.MatchString(rawName):
				if strings.HasPrefix(rawName, "sdk.") {
					name = rawName
				} else {
					name = "sdk." + rawName
				}
			case tableEvent.MatchString(rawName):
				name = rawName
			default:
				continue
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			out = append(out, Item{
				Name:    name,
				Topic:   t.Name,
				URL:     t.URL,
				Content: "### `" + name + "`\n\n" + meaning + "\n",
			})
		}
	}
	return out
})

// Row finds a name that has no entry of its own and stands in a table: an error
// code, a part of the page, a CSS variable. A name can be in several topics.
func Row(name string) (Item, bool) {
	cell := "| `" + strings.ReplaceAll(name, "|", `\|`) + "` | "
	var found Item
	for _, t := range Topics() {
		lines := strings.Split(read(t.Name), "\n")
		for i, line := range lines {
			head := i+1 < len(lines) && strings.HasPrefix(lines[i+1], "|--")
			if head || !strings.HasPrefix(line, cell) {
				continue
			}
			if found.Name == "" {
				found = Item{Name: name, Topic: t.Name, URL: t.URL}
			}
			found.Content += line + " " + t.Name + " |\n"
		}
	}
	found.Content = "| Name | Meaning | Topic |\n|---|---|---|\n" + found.Content
	return found, found.Name != ""
}

// Entry finds one function or event by its full name.
func Entry(name string) (Item, bool) {
	for _, it := range Items() {
		if it.Name == name {
			return it, true
		}
	}
	return Item{}, false
}
