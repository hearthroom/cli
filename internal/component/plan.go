package component

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// Installer works out which versions a card gets. All ranges that components
// put on one dependency count together; when a later one rules out a version
// already picked, the plan starts over knowing that range too. It does not try
// older versions of the components that ask.
type Installer struct {
	Catalog
	lock      Lock
	installed map[string]Manifest // of the components in the lock
	named     map[string]string   // asked for in this command, with the exact version or ""
	needs     map[string][]need
	fetched   map[string]Package
	loaded    map[string]Package
	waiting   map[string]bool
}

type need struct{ by, wanted, versions string }

var errPlanAgain = errors.New("a new range rules out a picked version")

// Plan is PlanCard without a folder, so ranges of installed components that are
// not part of the plan are left to the check before writing.
func (c Catalog) Plan(ctx context.Context, lock Lock, refs []string, update bool) (Lock, []Package, error) {
	return c.PlanCard(ctx, "", lock, refs, update)
}

// PlanCard works out the lock and the packages that add or update refs in dir. A
// card holds one copy of a component that both curated sources publish: a
// dependency on either is met by the copy the card has, and naming the other one
// replaces it.
func (c Catalog) PlanCard(ctx context.Context, dir string, lock Lock, refs []string, update bool) (Lock, []Package, error) {
	p := &Installer{Catalog: c, lock: lock, installed: map[string]Manifest{}, named: map[string]string{}, needs: map[string][]need{}, fetched: map[string]Package{}}
	for _, item := range lock.Components {
		if other := counterpart(item.ID); existingItem(lock, other) != nil {
			return lock, nil, fmt.Errorf("this card has both %s and %s, which are the same component; run \"hearthroom component remove\" for one of them first", item.ID, other)
		}
	}
	p.lock.Components = slices.Clone(lock.Components)
	var ids []string
	for _, ref := range refs {
		id, exact, err := ParseReference(ref)
		if err != nil {
			return lock, nil, err
		}
		other := counterpart(id)
		if _, both := p.named[other]; both {
			return lock, nil, fmt.Errorf("%s and %s are the same component; a card holds one of them, so name only one", other, id)
		}
		if update && existingItem(lock, id) == nil {
			return lock, nil, fmt.Errorf("%s is not installed; use component add", id)
		}
		p.named[id] = exact
		p.lock.Components = slices.DeleteFunc(p.lock.Components, func(item Locked) bool { return item.ID == other })
		ids = append(ids, id)
	}
	if dir != "" {
		for _, item := range p.lock.Components {
			manifest, err := ReadInstalledManifest(dir, item)
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return lock, nil, fmt.Errorf("%s: %w", item.ID, err)
			}
			if err == nil {
				p.installed[item.ID] = manifest
			}
		}
	}
	// Every round learns a range it did not have, so this ends.
	for {
		err := p.pick(ctx, ids)
		if errors.Is(err, errPlanAgain) {
			continue
		}
		if err != nil {
			return lock, nil, err
		}
		break
	}
	packages := slices.SortedFunc(maps.Values(p.loaded), func(a, b Package) int { return strings.Compare(a.Lock.ID, b.Lock.ID) })
	entries := make([]Locked, 0, len(packages))
	for _, pkg := range packages {
		entries = append(entries, pkg.Lock)
	}
	p.lock.Set(entries)
	return p.lock, packages, nil
}

func (p *Installer) pick(ctx context.Context, ids []string) error {
	p.loaded, p.waiting = map[string]Package{}, map[string]bool{}
	for _, id := range ids {
		if err := p.resolve(ctx, id, nil); err != nil {
			return err
		}
	}
	// Components that stay as they are have a say in what they depend on.
	for _, id := range slices.Sorted(maps.Keys(p.installed)) {
		if _, replaced := p.loaded[id]; replaced {
			continue
		}
		requires := p.installed[id].Requires.Components
		for _, wanted := range slices.Sorted(maps.Keys(requires)) {
			if _, changed := p.loaded[p.inCard(wanted)]; changed {
				if err := p.check(p.inCard(wanted), need{id, wanted, requires[wanted]}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// check records what a component needs from the picked version of id.
func (p *Installer) check(id string, n need) error {
	rule, err := semver.NewConstraint(n.versions)
	if err != nil {
		return fmt.Errorf("%s: invalid version range for %s: %w", n.by, n.wanted, err)
	}
	learned := !slices.Contains(p.needs[id], n)
	if learned {
		p.needs[id] = append(p.needs[id], n)
	}
	picked, ok := p.loaded[id]
	if !ok || satisfies(rule, picked.Lock.Version) {
		return nil
	}
	if !learned || p.named[id] != "" {
		return p.doesNotFit(id, picked.Lock.Version)
	}
	return errPlanAgain
}

func satisfies(rule *semver.Constraints, version string) bool {
	parsed, err := semver.StrictNewVersion(version)
	return err == nil && (rule == nil || rule.Check(parsed))
}

// rule joins everything known to be needed from id, or returns nil.
func (p *Installer) rule(id string) (*semver.Constraints, error) {
	if len(p.needs[id]) == 0 {
		return nil, nil
	}
	// "a || b" with "c" is "a, c || b, c".
	joined := []string{""}
	for _, n := range p.needs[id] {
		var next []string
		for _, have := range joined {
			for part := range strings.SplitSeq(n.versions, "||") {
				both := strings.TrimPrefix(have+", "+strings.TrimSpace(part), ", ")
				if !slices.Contains(next, both) {
					next = append(next, both)
				}
			}
		}
		joined = next
	}
	return semver.NewConstraint(strings.Join(joined, " || "))
}

func (p *Installer) doesNotFit(id, version string) error {
	var needs []string
	for _, n := range p.needs[id] {
		needs = append(needs, fmt.Sprintf("%s requires %s (%s)", n.by, n.wanted, n.versions))
	}
	what := "no published version of " + id + " fits this card"
	if version != "" {
		what = id + "@" + version + " does not fit this card"
	}
	return fmt.Errorf("%s: %s", what, strings.Join(needs, "; "))
}

// counterpart returns the ID of the same component in the other curated source,
// or "". The two sources share one version line: the official source only
// publishes files that the community source released under the same version.
func counterpart(id string) string {
	switch source, name, _ := strings.Cut(id, "/"); source {
	case "official":
		return "community/" + name
	case "community":
		return "official/" + name
	}
	return ""
}

// installedAs finds id in the lock, or the copy from the other curated source.
func installedAs(lock Lock, id string) *Locked {
	if item := existingItem(lock, id); item != nil {
		return item
	}
	return existingItem(lock, counterpart(id))
}

// Changes lists the components of old that next has in another version or from
// the other source, as "id@version → id@version".
func Changes(old, next Lock) []string {
	var changes []string
	for _, item := range old.Components {
		if now := installedAs(next, item.ID); now != nil && (now.ID != item.ID || now.Version != item.Version) {
			changes = append(changes, fmt.Sprintf("%s@%s → %s@%s", item.ID, item.Version, now.ID, now.Version))
		}
	}
	return changes
}

// inCard returns the ID under which this card has, or is about to have, the
// component a dependency asks for.
func (p *Installer) inCard(id string) string {
	other := counterpart(id)
	if other == "" {
		return id
	}
	for _, have := range []func(string) bool{
		func(id string) bool { _, ok := p.named[id]; return ok },
		func(id string) bool { return existingItem(p.lock, id) != nil },
		func(id string) bool { _, ok := p.loaded[id]; return ok },
	} {
		if have(id) {
			return id
		}
		if have(other) {
			return other
		}
	}
	return id
}

func (p *Installer) resolve(ctx context.Context, id string, parent *need) error {
	if parent != nil {
		id = p.inCard(id)
	}
	if p.waiting[id] {
		return fmt.Errorf("component dependency cycle at %s", id)
	}
	old := existingItem(p.lock, id)
	if parent != nil && !Curated(id) {
		parentSource, _, _ := strings.Cut(parent.by, "/")
		namespace, _, _ := strings.Cut(id, "/")
		if Curated(parent.by) {
			return fmt.Errorf("%s depends on %s outside the curated catalog", parent.by, id)
		}
		if _, loaded := p.loaded[id]; namespace != parentSource && !loaded {
			rule, err := semver.NewConstraint(parent.versions)
			if err == nil && old != nil && satisfies(rule, old.Version) {
				return nil
			}
			return fmt.Errorf("%s requires %s (%s); use component add explicitly for that source first", parent.by, id, parent.versions)
		}
	}
	if parent != nil {
		if err := p.check(id, *parent); err != nil {
			return err
		}
	}
	if _, ok := p.loaded[id]; ok {
		return nil
	}
	p.waiting[id] = true
	defer delete(p.waiting, id)

	rule, err := p.rule(id)
	if err != nil {
		return err
	}
	version, named := p.named[id]
	if version != "" && !satisfies(rule, version) {
		return p.doesNotFit(id, version)
	}
	if !named && old != nil && satisfies(rule, old.Version) {
		version = old.Version
	}
	if version != "" {
		rule = nil
	}
	var item CatalogDetail
	if Curated(id) {
		item, err = p.Lookup(ctx, id, version, rule)
	} else {
		item, err = p.LookupPersonal(ctx, id, version, rule, old)
	}
	if errors.Is(err, errNoMatchingVersion) {
		err = p.doesNotFit(id, "")
		if other := counterpart(id); other != "" {
			if entry, otherErr := p.Lookup(ctx, other, "", rule); otherErr == nil {
				err = fmt.Errorf("%w. %s@%s fits; to use it instead, run \"hearthroom component add %s@%s\" first", err, other, entry.Version, other, entry.Version)
			}
		}
	}
	if err != nil {
		return err
	}
	if old != nil && !strings.EqualFold(item.Source, old.Source) {
		return fmt.Errorf("%s now points to %s; the lock records %s", id, item.Source, old.Source)
	}
	if old != nil && old.Version == item.Version && (old.Commit != item.Commit || old.ManifestSHA256 != item.ManifestSHA256) {
		return fmt.Errorf("%s@%s changed since it was locked; install a new version", id, item.Version)
	}
	key := id + "@" + item.Version + " " + item.Commit
	pkg, ok := p.fetched[key]
	if !ok {
		if pkg, err = p.fetch(ctx, item.CatalogEntry); err != nil {
			return err
		}
		p.fetched[key] = pkg
	}
	requires := pkg.Manifest.Requires.Components
	for _, name := range slices.Sorted(maps.Keys(requires)) {
		if err := p.resolve(ctx, name, &need{id, name, requires[name]}); err != nil {
			return err
		}
	}
	p.loaded[id] = pkg
	return nil
}
