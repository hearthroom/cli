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
// older versions of the components that ask, so it can refuse a card that has a
// solution; the message then says who needs what.
type Installer struct {
	Catalog
	lock      Lock
	installed map[string]Manifest // of the components in the lock
	named     map[string]string   // asked for in this command, with the exact version or ""
	needs     map[string][]need
	asked     map[need]bool // in this round
	dropped   map[need]bool
	fetched   map[string]Package
	loaded    map[string]Package
	waiting   map[string]bool
}

// need is a range that by ("id@version") puts on wanted.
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
	p := &Installer{Catalog: c, lock: lock, installed: map[string]Manifest{}, named: map[string]string{}, needs: map[string][]need{}, dropped: map[need]bool{}, fetched: map[string]Package{}}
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
	// Every further round learns a range or drops one, and none is dropped twice.
	for {
		err := p.pick(ctx, ids)
		var fit noFit
		switch {
		case errors.Is(err, errPlanAgain),
			errors.As(err, &fit) && p.dropUnused(fit.id),
			err == nil && p.dropUnused(slices.Collect(maps.Keys(p.needs))...):
			continue
		case err != nil:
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
	p.loaded, p.waiting, p.asked = map[string]Package{}, map[string]bool{}, map[need]bool{}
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
				if err := p.check(ctx, p.inCard(wanted), need{id + "@" + p.installed[id].Version, wanted, requires[wanted]}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// check records what a component needs from id and compares the picked version.
func (p *Installer) check(ctx context.Context, id string, n need) error {
	one, err := rule([]need{n})
	if err != nil {
		return err
	}
	p.asked[n] = true
	learned := !slices.Contains(p.needs[id], n)
	if learned {
		p.needs[id] = append(p.needs[id], n)
	}
	picked, ok := p.loaded[id]
	if !ok || satisfies(one, picked.Lock.Version) {
		return nil
	}
	if !learned || p.named[id] != "" {
		return p.doesNotFit(ctx, id, picked.Lock.Version)
	}
	by := id + "@" + picked.Lock.Version
	for target := range p.needs {
		p.drop(target, func(n need) bool { return n.by == by })
	}
	return errPlanAgain
}

// Range is what a version has to meet; *semver.Constraints is one.
type Range interface {
	Check(*semver.Version) bool
	String() string
}

// ranges are checked one by one: joined into one expression, a range that allows
// prereleases would allow them for all, and alternatives would multiply.
type ranges []*semver.Constraints

func (r ranges) Check(version *semver.Version) bool {
	return !slices.ContainsFunc(r, func(rule *semver.Constraints) bool { return !rule.Check(version) })
}

func (r ranges) String() string {
	var texts []string
	for _, rule := range r {
		texts = append(texts, rule.String())
	}
	return strings.Join(texts, " and ")
}

func satisfies(rule Range, version string) bool {
	parsed, err := semver.StrictNewVersion(version)
	return err == nil && (rule == nil || rule.Check(parsed))
}

// rule is everything the given needs ask for, or nil.
func rule(needs []need) (Range, error) {
	var all ranges
	for _, n := range needs {
		one, err := semver.NewConstraint(n.versions)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid version range for %s: %w", n.by, n.wanted, err)
		}
		all = append(all, one)
	}
	if len(all) == 0 {
		return nil, nil
	}
	return all, nil
}

// noFit reports that no version of id meets what is needed from it.
type noFit struct {
	error
	id string
}

// dropUnused removes ranges on the given components that nothing asked for in
// this round, such as those of a version the plan went back on.
func (p *Installer) dropUnused(ids ...string) bool {
	found := false
	for _, id := range ids {
		found = p.drop(id, func(n need) bool { return !p.asked[n] }) || found
	}
	return found
}

// drop removes ranges on id. A range goes only once, so that planning ends: if
// it comes back, it counts.
func (p *Installer) drop(id string, stale func(need) bool) bool {
	found := false
	p.needs[id] = slices.DeleteFunc(p.needs[id], func(n need) bool {
		if p.dropped[n] || !stale(n) {
			return false
		}
		p.dropped[n], found = true, true
		return true
	})
	return found
}

// allNeeds adds what installed components need from id, unless this plan already
// picked another version of them.
func (p *Installer) allNeeds(id string) []need {
	all := slices.Clone(p.needs[id])
	for _, by := range slices.Sorted(maps.Keys(p.installed)) {
		if _, picked := p.loaded[by]; picked || p.waiting[by] {
			continue
		}
		for wanted, versions := range p.installed[by].Requires.Components {
			n := need{by + "@" + p.installed[by].Version, wanted, versions}
			if p.inCard(wanted) == id && !slices.Contains(all, n) {
				all = append(all, n)
			}
		}
	}
	return all
}

func (p *Installer) doesNotFit(ctx context.Context, id, version string) error {
	needs := p.allNeeds(id)
	var texts []string
	for _, n := range needs {
		texts = append(texts, fmt.Sprintf("%s requires %s (%s)", n.by, n.wanted, n.versions))
	}
	what := "no published version of " + id + " fits this card"
	if version != "" {
		what = id + "@" + version + " does not fit this card"
	}
	err := fmt.Errorf("%s: %s", what, strings.Join(texts, "; "))
	if other := counterpart(id); other != "" && version == "" {
		if all, ruleErr := rule(needs); ruleErr == nil {
			if entry, otherErr := p.Lookup(ctx, other, "", all); otherErr == nil {
				err = fmt.Errorf("%w. %s@%s fits; to use it instead, run \"hearthroom component add %s@%s\" first", err, other, entry.Version, other, entry.Version)
			}
		}
	}
	return noFit{err, id}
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
			one, err := rule([]need{*parent})
			if err == nil && old != nil && satisfies(one, old.Version) {
				return p.check(ctx, id, *parent)
			}
			return fmt.Errorf("%s requires %s (%s); use component add explicitly for that source first", parent.by, id, parent.versions)
		}
	}
	if parent != nil {
		if err := p.check(ctx, id, *parent); err != nil {
			return err
		}
	}
	if _, ok := p.loaded[id]; ok {
		return nil
	}
	p.waiting[id] = true
	defer delete(p.waiting, id)

	all, err := rule(p.needs[id])
	if err != nil {
		return err
	}
	version, named := p.named[id]
	if version != "" && !satisfies(all, version) {
		return p.doesNotFit(ctx, id, version)
	}
	if !named && old != nil && satisfies(all, old.Version) {
		version = old.Version
	}
	if version != "" {
		all = nil
	}
	var item CatalogDetail
	if Curated(id) {
		item, err = p.Lookup(ctx, id, version, all)
	} else {
		item, err = p.LookupPersonal(ctx, id, version, all, old)
	}
	if errors.Is(err, errNoMatchingVersion) {
		return p.doesNotFit(ctx, id, "")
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
		if err := p.resolve(ctx, name, &need{id + "@" + item.Version, name, requires[name]}); err != nil {
			return err
		}
	}
	p.loaded[id] = pkg
	return nil
}
