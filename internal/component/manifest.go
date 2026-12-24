// Package component reads, packs and verifies Hearthroom source and card
// component manifests. Reading package files does not run component code.
package component

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strings"

	"github.com/hearthroom/cli/internal/gamecontract"
)

const (
	SourceFile    = "hearthroom-source.json"
	IndexFile     = "hearthroom-index.json"
	ComponentFile = "component.json"
	IndexLimit    = 512 << 10
	FileLimit     = 20 << 20
)

type Source struct {
	Protocol   int      `json:"protocol"`
	Name       string   `json:"name"`
	Owner      string   `json:"owner"`
	License    string   `json:"license"`
	Components []string `json:"components"`
}

type IndexEntry struct {
	ID       string            `json:"id"`
	Version  string            `json:"version"`
	Kind     string            `json:"kind"`
	Engine   string            `json:"engine"`
	Title    map[string]string `json:"title"`
	Summary  map[string]string `json:"summary"`
	Keywords []string          `json:"keywords,omitempty"`
	Rating   string            `json:"rating"`
	License  string            `json:"license"`
	Dir      string            `json:"dir"`
}

type Index struct {
	Protocol   int          `json:"protocol"`
	Components []IndexEntry `json:"components"`
}

type File struct {
	Path    string `json:"path"`
	Bytes   int64  `json:"bytes"`
	SHA256  string `json:"sha256"`
	License string `json:"license,omitempty"`
}

type Manifest struct {
	IndexEntry
	Cover       string   `json:"cover"`
	Screenshots []string `json:"screenshots"`
	Entry       string   `json:"entry"`
	Files       []File   `json:"files"`
	AgentGuide  string   `json:"agentGuide"`
	SaveVersion int      `json:"saveVersion"`
	Requires    struct {
		Protocol     int               `json:"protocol"`
		Capabilities []string          `json:"capabilities"`
		Components   map[string]string `json:"components"`
	} `json:"requires"`
	Provides struct {
		Contexts  []string `json:"contexts"`
		Tools     []string `json:"tools"`
		Variables string   `json:"variables"`
	} `json:"provides"`
}

func readLocal(root *os.Root, name string, max int64) ([]byte, error) {
	if !gamecontract.RelativePath(name) {
		return nil, fmt.Errorf("%q is not a portable relative path", name)
	}
	// Check each segment so the same manifest works on systems that cannot
	// restore GitHub symlinks or case-sensitive aliases.
	for i, ch := range name {
		if ch == '/' {
			stat, err := root.Lstat(name[:i])
			if err != nil {
				return nil, err
			}
			if !stat.IsDir() {
				return nil, fmt.Errorf("%s must be a regular directory", name[:i])
			}
		}
	}
	stat, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Size() > max {
		return nil, fmt.Errorf("%s must be a regular file of at most %d bytes", name, max)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, max+1))
	if err == nil && int64(len(data)) > max {
		return nil, fmt.Errorf("%s exceeds %d bytes", name, max)
	}
	return data, err
}

var repoPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]{0,38}/[a-zA-Z0-9_.-]{1,100}$`)

func Repository(input, site string) (string, error) {
	repo := strings.TrimPrefix(strings.TrimSpace(input), "github:")
	if strings.HasPrefix(repo, "https://") {
		u, err := url.Parse(repo)
		if err != nil || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
			return "", fmt.Errorf("invalid GitHub repository or source link %q", input)
		}
		siteURL, _ := url.Parse(site)
		switch {
		case strings.EqualFold(u.Hostname(), "github.com"):
			repo = strings.TrimPrefix(u.Path, "/")
		case siteURL != nil && strings.EqualFold(u.Hostname(), siteURL.Hostname()) && strings.HasPrefix(u.Path, SourcePagePath):
			repo = strings.TrimPrefix(u.Path, SourcePagePath)
		case siteURL != nil && strings.EqualFold(u.Hostname(), siteURL.Hostname()) && strings.HasPrefix(u.Path, oldSourcePagePath):
			repo = strings.TrimPrefix(u.Path, oldSourcePagePath)
		default:
			return "", fmt.Errorf("invalid GitHub repository or source link %q", input)
		}
	}
	if strings.HasPrefix(repo, "git@github.com:") {
		repo = strings.TrimPrefix(repo, "git@github.com:")
	}
	repo = strings.TrimSuffix(repo, "/")
	repo = strings.TrimSuffix(repo, ".git")
	_, name, _ := strings.Cut(repo, "/")
	if !repoPattern.MatchString(repo) || name == "." || name == ".." {
		return "", fmt.Errorf("invalid GitHub repository or source link %q", input)
	}
	return strings.ToLower(repo), nil
}

func equivalentJSON(a, b []byte) bool {
	var left, right bytes.Buffer
	return json.Compact(&left, a) == nil && json.Compact(&right, b) == nil &&
		bytes.Equal(left.Bytes(), right.Bytes())
}

func digest(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func sameObject(left, right []byte) bool {
	var a, b any
	return json.Unmarshal(left, &a) == nil && json.Unmarshal(right, &b) == nil && reflect.DeepEqual(a, b)
}
