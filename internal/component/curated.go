package component

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path"
	"regexp"
	"strings"
)

var externalResource = regexp.MustCompile("(?i)(?:\\b(?:fetch|import|WebSocket|EventSource|importScripts)\\s*\\(\\s*|\\bfrom\\s+|\\b(?:src|href)\\s*=\\s*)[\"'`](?:https?:)?//")
var gitRevision = regexp.MustCompile(`^[a-f0-9]{40}$`)

func checkCuratedFile(name string, data []byte) error {
	switch strings.ToLower(path.Ext(name)) {
	case ".js", ".mjs", ".cjs", ".html", ".css":
		if pos := externalResource.FindIndex(data); pos != nil {
			return fmt.Errorf("%s:%d: external requests and remote code loading require removal before submitting", name, 1+strings.Count(string(data[:pos[0]]), "\n"))
		}
	}
	return nil
}

// CheckPublishedVersions rejects changed content under a version present in
// the base index or in one of the repository's existing release tags.
func CheckPublishedVersions(ctx context.Context, dir, base string) error {
	if !gitRevision.MatchString(base) {
		return fmt.Errorf("--base must be the full Git commit of the base branch")
	}
	git := func(args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		return cmd.Output()
	}
	var previous Index
	baseFiles, err := git("ls-tree", "-z", "--name-only", base, "--", IndexFile)
	if err != nil {
		return fmt.Errorf("read base index tree: %w", err)
	}
	if len(baseFiles) > 0 {
		data, err := git("show", base+":"+IndexFile)
		if err != nil {
			return fmt.Errorf("read base index: %w", err)
		}
		if err := json.Unmarshal(data, &previous); err != nil {
			return fmt.Errorf("read base index: %w", err)
		}
	}
	current, err := loadIndex(dir)
	if err != nil {
		return err
	}
	byID := make(map[string]IndexEntry, len(previous.Components))
	for _, entry := range previous.Components {
		byID[entry.ID] = entry
	}
	for _, entry := range current.Components {
		old := byID[entry.ID]
		file := path.Join(entry.Dir, ComponentFile)
		if old.Version == entry.Version {
			diff, err := git("diff", "--no-ext-diff", "--no-textconv", "--name-only", base, "--", file)
			if err != nil {
				return fmt.Errorf("compare %s: %w", entry.ID, err)
			}
			if old.Dir != entry.Dir || len(diff) != 0 {
				return fmt.Errorf("%s@%s already exists with different content; increase the version", entry.ID, entry.Version)
			}
		}
		_, name, _ := strings.Cut(entry.ID, "/")
		tag := name + "@" + entry.Version
		tags, err := git("tag", "--list", tag)
		if err != nil {
			return fmt.Errorf("read release tags: %w", err)
		}
		if strings.TrimSpace(string(tags)) == tag {
			diff, err := git("diff", "--no-ext-diff", "--no-textconv", "--name-only", "refs/tags/"+tag, "--", file)
			if err != nil {
				return fmt.Errorf("compare release %s: %w", tag, err)
			}
			if len(diff) != 0 {
				return fmt.Errorf("%s already exists with different content; increase the version", tag)
			}
		}
	}
	return nil
}
