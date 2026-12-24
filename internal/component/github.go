package component

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Masterminds/semver/v3"

	"github.com/hearthroom/cli/internal/gamecontract"
)

var (
	errGitHubNotFound = errors.New("GitHub returned HTTP 404")
	errGitHubMoved    = errors.New("the repository was renamed or moved on GitHub")
	errUnusableFile   = errors.New("the file cannot be used")
)

var commitPattern = regexp.MustCompile(`^[a-f0-9]{40}$`)

// GitHub reads public files without sending Hearthroom credentials.
type GitHub struct {
	HTTP *http.Client
	// Token is the user's own GitHub token, if any. It raises the hourly limit
	// and goes to api.github.com only.
	Token string
	// refuseMoves reads a source only at its current address.
	refuseMoves bool
}

// NewGitHub reads GitHub with the user's own GITHUB_TOKEN when it is set.
func NewGitHub(client *http.Client) GitHub {
	return GitHub{HTTP: client, Token: os.Getenv("GITHUB_TOKEN")}
}

// limitError says when a GitHub limit ends and how to get a higher one.
func (g GitHub) limitError(res *http.Response, api bool) error {
	wait := "later"
	seconds, err := strconv.ParseInt(res.Header.Get("Retry-After"), 10, 64)
	if err != nil {
		if reset, err := strconv.ParseInt(res.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil {
			seconds = reset - time.Now().Unix()
		}
	}
	if minutes := (seconds + 59) / 60; minutes == 1 {
		wait = "in 1 minute"
	} else if minutes > 1 {
		wait = fmt.Sprintf("in %d minutes", minutes)
	}
	if api && g.Token == "" {
		return fmt.Errorf("GitHub's limit for requests without a token was reached; try again %s, or set GITHUB_TOKEN to your own GitHub token for a higher limit", wait)
	}
	return fmt.Errorf("GitHub's request limit was reached; try again %s", wait)
}

func (g GitHub) get(ctx context.Context, host, endpoint string, max int64) ([]byte, error) {
	client := http.Client{Timeout: 45 * time.Second}
	if g.HTTP != nil {
		client = *g.HTTP
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if g.refuseMoves || req.URL.Scheme != "https" || req.URL.Host != host || len(via) >= 4 {
			return http.ErrUseLastResponse
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+endpoint, nil)
	if err != nil {
		return nil, err
	}
	if host == "api.github.com" {
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		if g.Token != "" {
			req.Header.Set("Authorization", "Bearer "+g.Token)
		}
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		if res.StatusCode == http.StatusTooManyRequests || res.StatusCode == http.StatusForbidden &&
			(res.Header.Get("X-RateLimit-Remaining") == "0" || res.Header.Get("Retry-After") != "") {
			return nil, g.limitError(res, host == "api.github.com")
		}
		if res.StatusCode == http.StatusUnauthorized && host == "api.github.com" && g.Token != "" {
			return nil, errors.New("GitHub refused GITHUB_TOKEN; replace it, or unset it to read without a token")
		}
		if g.refuseMoves && res.StatusCode >= 300 && res.StatusCode < 400 {
			return nil, errGitHubMoved
		}
		if res.StatusCode == http.StatusNotFound {
			return nil, fmt.Errorf("%w for %s", errGitHubNotFound, endpoint)
		}
		return nil, fmt.Errorf("GitHub returned HTTP %d for %s", res.StatusCode, endpoint)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("%w: GitHub file %s exceeds %d bytes", errUnusableFile, endpoint, max)
	}
	return data, nil
}

func (g GitHub) File(ctx context.Context, source, commit, file string, max int64) ([]byte, error) {
	repo, err := Repository(source, "")
	if err != nil {
		return nil, err
	}
	if !commitPattern.MatchString(commit) || !gamecontract.RelativePath(file) {
		return nil, fmt.Errorf("GitHub file requires a pinned commit and a relative path: %s", file)
	}
	segments := strings.Split(file, "/")
	for i := range segments {
		segments[i] = url.PathEscape(segments[i])
	}
	data, err := g.get(ctx, "raw.githubusercontent.com", "/"+repo+"/"+commit+"/"+strings.Join(segments, "/"), max)
	if err == nil && strings.HasPrefix(string(data[:min(len(data), 64)]), "version https://git-lfs.github.com/spec/v1") {
		return nil, fmt.Errorf("%w: %s is a Git LFS pointer", errUnusableFile, file)
	}
	return data, err
}

// PublicIndex reads and validates a curated repository's main hearthroom-index.json
// directly from raw.githubusercontent.com without sending platform credentials.
func (g GitHub) PublicIndex(ctx context.Context, repo string) (Index, error) {
	normalized, err := Repository(repo, "")
	if err != nil {
		return Index{}, err
	}
	data, err := g.get(ctx, "raw.githubusercontent.com", "/"+normalized+"/main/"+IndexFile, IndexLimit)
	if err != nil {
		return Index{}, fmt.Errorf("read %s %s: %w", normalized, IndexFile, err)
	}
	if err := gamecontract.Validate("hearthroom-index", data); err != nil {
		return Index{}, fmt.Errorf("invalid %s %s: %w", normalized, IndexFile, err)
	}
	var index Index
	if err := json.Unmarshal(data, &index); err != nil {
		return Index{}, fmt.Errorf("decode %s %s: %w", normalized, IndexFile, err)
	}
	seen := make(map[string]struct{}, len(index.Components))
	for _, entry := range index.Components {
		if _, dup := seen[entry.ID]; dup {
			return Index{}, fmt.Errorf("invalid %s %s: duplicate component %s", normalized, IndexFile, entry.ID)
		}
		seen[entry.ID] = struct{}{}
		if _, err := semver.StrictNewVersion(entry.Version); err != nil {
			return Index{}, fmt.Errorf("invalid %s %s version for %s (%q): %w", normalized, IndexFile, entry.ID, entry.Version, err)
		}
	}
	return index, nil
}

func (g GitHub) ResolveRef(ctx context.Context, source, ref string) (string, error) {
	repo, err := Repository(source, "")
	if err != nil {
		return "", err
	}
	var out struct {
		SHA string `json:"sha"`
	}
	data, err := g.get(ctx, "api.github.com", "/repos/"+repo+"/commits/"+url.PathEscape(ref), 2<<20)
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", err
	}
	if !commitPattern.MatchString(out.SHA) {
		return "", fmt.Errorf("GitHub did not resolve %s to a full commit", ref)
	}
	return out.SHA, nil
}

type gitRef struct {
	Ref    string `json:"ref"`
	Object struct {
		Type string `json:"type"`
		SHA  string `json:"sha"`
	} `json:"object"`
}

func (g GitHub) ComponentTag(ctx context.Context, repo, name, exact string, rule Range) (string, string, error) {
	g.refuseMoves = true
	prefix := "refs/tags/" + name + "@"
	data, err := g.get(ctx, "api.github.com", "/repos/"+repo+"/git/matching-refs/tags/"+url.PathEscape(name+"@"), 512<<10)
	if err != nil {
		return "", "", err
	}
	var refs []gitRef
	if err := json.Unmarshal(data, &refs); err != nil {
		return "", "", err
	}
	versions := map[string]gitRef{}
	var choices []*semver.Version
	for _, item := range refs {
		if !strings.HasPrefix(item.Ref, prefix) {
			continue
		}
		version := strings.TrimPrefix(item.Ref, prefix)
		parsed, err := semver.StrictNewVersion(version)
		if err != nil {
			continue
		}
		versions[version] = item
		if exact == "" && (rule == nil || rule.Check(parsed)) || version == exact {
			choices = append(choices, parsed)
		}
	}
	slices.SortFunc(choices, func(a, b *semver.Version) int {
		if order := b.Compare(a); order != 0 {
			return order
		}
		return strings.Compare(b.Original(), a.Original())
	})
	if len(choices) == 0 {
		published := make([]string, 0, len(versions))
		for version := range versions {
			published = append(published, version)
		}
		slices.Sort(published)
		if exact == "" && rule != nil {
			return "", "", fmt.Errorf("%s: %w %s; tagged versions: %s", name, errNoMatchingVersion, rule, strings.Join(published, ", "))
		}
		return "", "", fmt.Errorf("%s: requested version is not published; tagged versions: %s", name, strings.Join(published, ", "))
	}
	version := choices[0].Original()
	ref := versions[version]
	for i := 0; i < 5 && ref.Object.Type == "tag"; i++ {
		if !commitPattern.MatchString(ref.Object.SHA) {
			return "", "", fmt.Errorf("invalid annotated tag SHA for %s@%s", name, version)
		}
		data, err := g.get(ctx, "api.github.com", "/repos/"+repo+"/git/tags/"+ref.Object.SHA, 512<<10)
		if err != nil {
			return "", "", err
		}
		if err := json.Unmarshal(data, &ref); err != nil {
			return "", "", err
		}
	}
	if ref.Object.Type != "commit" || !commitPattern.MatchString(ref.Object.SHA) {
		return "", "", fmt.Errorf("tag %s@%s does not point to a commit", name, version)
	}
	return version, ref.Object.SHA, nil
}
