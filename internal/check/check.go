package check

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/media"
	"github.com/hearthroom/cli/internal/tagcatalog"
)

// Finding is one observation: an error blocks, a warning is read, an info is context.
type Finding struct {
	Level string `json:"level"` // error | warning | info
	Where string `json:"where"`
	Msg   string `json:"msg"`
}

// Result is the whole report.
type Result struct {
	Status   string      `json:"status"` // ok | error
	Findings []Finding   `json:"findings"`
	Replay   *Health     `json:"replay,omitempty"`
	Declared Declaration `json:"declared"`
	Markers  []Marker    `json:"markers,omitempty"` // markers the display rules consume
}

// Marker is a model-written marker a display rule consumes: [name] or <name>.
type Marker struct {
	Name  string `json:"name"`
	Angle bool   `json:"angle,omitempty"`
}

// Declaration is what README.md (never sent) says about the card's UI role.
type Declaration struct {
	UIRole    string  `json:"uiRole,omitempty"`    // assist | core | ""
	Threshold float64 `json:"threshold,omitempty"` // status overhead ratio the card accepts; 0 = not declared
}

// Errors counts the blocking findings.
func (r *Result) Errors() int {
	n := 0
	for _, f := range r.Findings {
		if f.Level == "error" {
			n++
		}
	}
	return n
}

type report struct {
	findings []Finding
	markers  []Marker // what the rules consume, for --replay
}

func (r *report) add(level, where, format string, args ...any) {
	r.findings = append(r.findings, Finding{Level: level, Where: where, Msg: fmt.Sprintf(format, args...)})
}
func (r *report) errorf(where, f string, a ...any) { r.add("error", where, f, a...) }
func (r *report) warnf(where, f string, a ...any)  { r.add("warning", where, f, a...) }
func (r *report) infof(where, f string, a ...any)  { r.add("info", where, f, a...) }

var (
	slashForm   = regexp.MustCompile(`(?s)^/(.+)/([a-zA-Z]*)$`)
	sdkCap      = regexp.MustCompile(`\bsdk\.([a-zA-Z]+)(?:\.([a-zA-Z]+))?(?:\.([a-zA-Z]+))?`)
	sdkOn       = regexp.MustCompile("\\bsdk\\.on\\(\\s*['\"`]([^'\"`]+)['\"`]")
	sdkOffOnce  = regexp.MustCompile(`\bsdk\.(off|once)\b`)
	saveSet     = regexp.MustCompile("\\bsave\\.set\\(\\s*['\"`]([^'\"`]*)['\"`]")
	awaitSend   = regexp.MustCompile(`(?s)\bawait\b.{0,200}\bsdk\.message\.send\(`)
	moduleSyn   = regexp.MustCompile(`\bimport\s+[\w{*]|\bexport\s+(default|const|function)`)
	httpScript  = regexp.MustCompile(`<script[^>]+src=["']http://`)
	scriptTag   = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)
	typeModule  = regexp.MustCompile(`(?i)\btype\s*=\s*["']?module\b`)
	styleTag    = regexp.MustCompile(`(?is)<style\b[^>]*>.*?</style\s*>`)
	styleInJS   = regexp.MustCompile("(?i)</?style(?:[\\s>/$]|$)")
	authorAttr  = regexp.MustCompile(`<[a-zA-Z][^>]*\s(data-[\w-]+|aria-[\w-]+|role)=`)
	svgBlock    = regexp.MustCompile(`(?is)<svg\b.*?</svg>`)
	onHandler   = regexp.MustCompile(`(?i)\son[a-z]+=`)
	cjkTag      = regexp.MustCompile(`</?([\x{4e00}-\x{9fff}][^\s>/]*)\s*/?>`)
	hcComponent = regexp.MustCompile(`\bhc-[a-z][a-z0-9-]*`)
	randomPipe  = regexp.MustCompile(`\{\{random:[^}]*\|[^}]*\}\}`)
	assetConcat = regexp.MustCompile("[\"'`]assets/[^\"'`]*[\"'`]\\s*\\+|\\+\\s*[\"'`][^\"'`]*assets/")
	assetLit    = regexp.MustCompile(`(["'])(assets/[^"'\s]+\.[a-zA-Z0-9]+)["']`)
	fieldToken  = regexp.MustCompile(`\$[a-zA-Z_]`)
	markerRegex = regexp.MustCompile(`\\\[([a-zA-Z0-9_\x{4e00}-\x{9fff}-]+)\\\]`)
	markerAngle = regexp.MustCompile(`<([a-zA-Z][a-zA-Z0-9_-]*)>`)
	markerLit   = regexp.MustCompile(`^\[([^\]]+)\]$|^<([^>]+)>$`)
	toldMarker  = regexp.MustCompile(`\[([a-zA-Z][a-zA-Z0-9_-]{1,30})\]`)
	mountDyn    = regexp.MustCompile(`\[data-chat|<script`)
	uiRoleLine  = regexp.MustCompile(`(?mi)^\s*uiRole:\s*(assist|core)\b`)
	threshLine  = regexp.MustCompile(`(?mi)^\s*statusOverheadThreshold:\s*(\d+(?:\.\d+)?)\s*(%?)`)
)

// ReadDeclarations parses the two declarations the checker reads from README.md.
func ReadDeclarations(readme string) Declaration {
	var d Declaration
	if m := uiRoleLine.FindStringSubmatch(readme); m != nil {
		d.UIRole = strings.ToLower(m[1])
	}
	if m := threshLine.FindStringSubmatch(readme); m != nil {
		v, _ := strconv.ParseFloat(m[1], 64)
		if m[2] == "%" || v > 1 {
			v /= 100
		}
		d.Threshold = v
	}
	return d
}

type consumed struct {
	name  string
	angle bool
	where string
}

// Card runs every check on a folder. It never contacts the provider.
func Card(dir string) (*Result, error) {
	r := &report{}
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return ""
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	res := &Result{Declared: ReadDeclarations(read("README.md"))}
	if res.Declared.UIRole == "" {
		r.infof("README.md", "no `uiRole: assist | core` declared; the checker assumes assist (the replies must read well with display rules off)")
	}
	if res.Declared.UIRole == "core" && res.Declared.Threshold == 0 {
		r.warnf("README.md", "a core card declares its own `statusOverheadThreshold:` with a reason; none found")
	}

	var manifest card.Manifest
	if raw := read(card.ManifestFile); raw != "" {
		if err := json.Unmarshal([]byte(raw), &manifest); err != nil {
			r.errorf(card.ManifestFile, "not valid JSON: %v", err)
		} else {
			langErr := card.CheckLanguage(manifest.Language)
			if langErr != nil {
				r.errorf(card.ManifestFile, "%v", langErr)
			}
			if !tagcatalog.HasPresetTag(manifest.Tags) {
				if langErr == nil {
					r.infof(card.ManifestFile, "no preset category or play-style tag in tags: public publication requires at least one platform preset tag (custom tags do not count); run `hearthroom tags --preset --lang %s` and add a display name (not its key) to card.json", manifest.Language)
				} else {
					r.infof(card.ManifestFile, "no preset category or play-style tag in tags: public publication requires at least one platform preset tag (custom tags do not count); run `hearthroom tags --preset` and add a display name (not its key) to card.json")
				}
			}
		}
	}
	var lorebook card.Lorebook
	if raw := read(card.LorebookFile); raw != "" {
		if err := json.Unmarshal([]byte(raw), &lorebook); err != nil {
			r.errorf(card.LorebookFile, "not valid JSON: %v", err)
		}
	}
	checkLorebookRegex(lorebook, r)
	definition := read(card.DefinitionFile)
	welcome := read(card.WelcomeFile)
	var openings []string
	if entries, err := os.ReadDir(filepath.Join(dir, card.OpeningsDir)); err == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".md") {
				openings = append(openings, read(filepath.Join(card.OpeningsDir, e.Name())))
			}
		}
	}
	modelFacing := []string{definition, manifest.OutputContract, manifest.CustomInstructions}
	for _, e := range lorebook.Entries {
		if e.Constant && !e.Disabled {
			modelFacing = append(modelFacing, e.Content)
		}
	}
	modelText := strings.Join(modelFacing, "\n")
	playerText := strings.Join(append([]string{welcome}, openings...), "\n")

	rulesRaw := read(card.RulesFile)
	if rulesRaw != "" {
		var rules card.Rules
		if err := json.Unmarshal([]byte(rulesRaw), &rules); err != nil {
			r.errorf(card.RulesFile, "not valid JSON: %v", err)
		} else {
			checkRules(dir, &rules, modelText, playerText, r)
		}
	}
	checkVariables(dir, r)
	if css := read(card.CardCSSFile); len(css) > contract.Provider.ReplaceMaxBytes {
		r.errorf(card.CardCSSFile, "CSS is %d bytes, over %d (UTF-8 bytes)", len(css), contract.Provider.ReplaceMaxBytes)
	}
	checkOpeningPage(dir, read, r)
	checkClearedFiles(dir, r)
	scanHTML(playerText, card.WelcomeFile, r, false)
	checkRating(read(card.RatingFile), r)
	res.Findings = r.findings
	res.Markers = r.markers
	if res.Findings == nil {
		res.Findings = []Finding{}
	}
	res.Status = "ok"
	if res.Errors() > 0 {
		res.Status = "error"
	}
	return res, nil
}

// checkRating looks at rating.json's presence and shape only. Whether the
// answers match the site's current questionnaire is the site's call on submit.
func checkRating(raw string, r *report) {
	where := card.RatingFile
	if strings.TrimSpace(raw) == "" {
		r.infof(where, "no rating.json: submitting the card for review needs a content rating; run `hearthroom card rate` to answer the questionnaire")
		return
	}
	var rf struct {
		Answers *card.RatingAnswers `json:"answers"`
	}
	if err := json.Unmarshal([]byte(raw), &rf); err != nil {
		r.warnf(where, "not valid JSON: %v; run `hearthroom card rate` again", err)
		return
	}
	switch {
	case rf.Answers == nil:
		r.warnf(where, "rating.json has no answers; run `hearthroom card rate` again")
	case rf.Answers.Version < card.RatingQuestionnaireVersion:
		r.warnf(where, "answers are for questionnaire version %d, this build knows version %d; run `hearthroom card rate` again", rf.Answers.Version, card.RatingQuestionnaireVersion)
	case rf.Answers.Version > card.RatingQuestionnaireVersion:
		r.infof(where, "answers are for questionnaire version %d, newer than this build knows (%d); `hearthroom upgrade` updates the checks", rf.Answers.Version, card.RatingQuestionnaireVersion)
	case rf.Answers.Other == "":
		r.warnf(where, "answers have no `other` option; run `hearthroom card rate` again")
	}
}

func checkRules(dir string, rules *card.Rules, modelText, playerText string, r *report) {
	where := card.RulesFile
	if dialect := rules.CardCSSDialect; dialect != nil && !contains([]string{"", "mmd", "tavern", "fengyue", "fengyue-v2", "rili"}, *dialect) {
		r.errorf(where, "cardCssDialect %q is not supported", *dialect)
	}
	if rules.PageMode != "" && !contains(contract.Provider.PageMode, rules.PageMode) {
		r.errorf(where, "pageMode %q is not one of %s", rules.PageMode, strings.Join(contract.Provider.PageMode, ", "))
	}
	if rules.MountLayer != "" && !contains(contract.Provider.MountLayer, rules.MountLayer) {
		r.errorf(where, "mountLayer %q is not one of %s", rules.MountLayer, strings.Join(contract.Provider.MountLayer, ", "))
	}
	if rules.CardFormat != "" && !contains(contract.Provider.CardFormat, rules.CardFormat) {
		r.errorf(where, "cardFormat %q is not one of %s", rules.CardFormat, strings.Join(contract.Provider.CardFormat[1:], ", "))
	}
	if rules.OpeningMode != "" && rules.OpeningMode != "greeting" && rules.OpeningMode != "page" {
		r.errorf(where, "openingMode %q is not one of greeting, page", rules.OpeningMode)
	}
	// The same declaration rules the push validates (and the provider enforces), so check catches them first.
	for _, p := range card.CheckSharedState(rules.SharedState) {
		r.errorf(where, "%s", strings.TrimPrefix(p, card.RulesFile+": "))
	}
	sandbox := rules.PageMode == "sandbox"
	total, usesSDK := 0, false
	ids := map[string]bool{}
	var markers []consumed
	var assets []struct{ path, where string }
	for i, rule := range rules.Rules {
		id := rule.ID
		if id == "" {
			id = strconv.Itoa(i)
		}
		rw := fmt.Sprintf("%s#%s", card.RulesFile, id)
		if rule.ID != "" {
			if ids[rule.ID] {
				r.errorf(rw, "duplicate rule id")
			}
			ids[rule.ID] = true
		}
		if strings.TrimSpace(rule.Find) == "" {
			r.errorf(rw, "find is blank (the provider rejects the whole rule set)")
		}
		rb := len(rule.Replace)
		total += len(rule.Find) + rb + len(rule.Name)
		if rb > contract.Provider.ReplaceMaxBytes {
			r.errorf(rw, "replace is %d bytes, over %d (UTF-8 bytes; strip comments or split script and style into two rules)", rb, contract.Provider.ReplaceMaxBytes)
		} else if rb > 256*1024 {
			r.warnf(rw, "replacement is %d bytes and may slow down play; consider splitting this rule into smaller rules.", rb)
		}
		if !rule.Enabled {
			continue
		}
		checkFind(rule, rw, r, &markers)
		replace := activeHTML(rule.Replace)
		sdkUsage := htmlSDKUsage(replace)
		if strings.Contains(sdkUsage, "sdk.") || strings.Contains(sdkUsage, "[data-chat") || strings.Contains(sdkUsage, "[data-slot") || strings.Contains(sdkUsage, "--chat-") {
			usesSDK = true
		}
		for _, m := range scriptTag.FindAllStringSubmatch(replace, -1) {
			if strings.Contains(strings.ToLower(m[1]), "src=") {
				continue
			}
			// The sandbox shell keeps type="module" on rule scripts; the classic page does not.
			scanScript(m[2], rw, sandbox && typeModule.MatchString(m[1]), r)
		}
		if sandbox {
			for _, m := range scriptTag.FindAllStringSubmatch(withoutFences(rule.Replace), -1) {
				if styleInJS.MatchString(m[2]) {
					r.warnf(rw, "a style tag inside <script>: the play page takes <style>…</style> out of the whole rule before scripts run, even from a string or a comment, so the script loses that text and can fail to start. Create the element instead: const style = document.createElement(\"style\"); style.textContent = css; root.append(style)")
					break
				}
			}
		}
		scanHTML(rule.Replace, rw, r, true)
		for _, m := range assetLit.FindAllStringSubmatch(rule.Replace, -1) {
			assets = append(assets, struct{ path, where string }{m[2], rw})
		}
	}
	if total > contract.Provider.TotalMaxBytes {
		r.errorf(where, "the rule set is %d bytes, over %d", total, contract.Provider.TotalMaxBytes)
	}
	if usesSDK && !sandbox {
		r.errorf(where, "rules use the sandbox author API (sdk / [data-chat] / --chat-*) but pageMode is not \"sandbox\"")
	}
	if rules.MountTrigger != "" && mountDyn.MatchString(rules.MountTrigger) {
		r.warnf(where+"#mountTrigger", "the function bar is rendered once at load and only its text goes through rules; put scripts in a rule")
	}
	// Render rules are not generation rules: a marker a rule consumes must be something the
	// model is told to write (bracketed forms only; a bare word appears in almost any prose).
	for _, m := range markers {
		seen := false
		for _, k := range r.markers {
			if k.Name == m.name {
				seen = true
			}
		}
		if !seen {
			r.markers = append(r.markers, Marker{Name: m.name, Angle: m.angle})
		}
		told := strings.Contains(modelText, "["+m.name+"]") || strings.Contains(modelText, "<"+m.name+">") || strings.Contains(modelText, "[/"+m.name+"]") || strings.Contains(modelText, "【"+m.name+"】")
		shown := strings.Contains(playerText, "["+m.name+"]") || strings.Contains(playerText, "<"+m.name+">")
		switch {
		case !told && !shown:
			r.warnf(m.where, "the rule consumes the marker %q but neither the definition, the output contract, a constant Lorebook entry nor an opening mentions it: the panel will never appear after the first message", m.name)
		case !told && shown:
			r.warnf(m.where, "%q appears in the opening but the model is never told to emit it: it shows once and never updates", m.name)
		}
		if m.angle && sandbox && hasCJK(m.name) {
			r.warnf(m.where, "<%s> works in a rule but is stripped before any script reads the bubble; prefer [%s]", m.name, m.name)
		}
	}
	if len(rules.Rules) > 0 {
		finds := make([]string, 0, len(rules.Rules))
		for _, rule := range rules.Rules {
			finds = append(finds, rule.Find)
		}
		joined := strings.Join(finds, "\n")
		seen := map[string]bool{}
		for _, m := range toldMarker.FindAllStringSubmatch(modelText, -1) {
			name := m[1]
			if seen[name] || name == "hr-pinned" {
				continue
			}
			seen[name] = true
			consumedByRule := false
			for _, c := range markers {
				if c.name == name {
					consumedByRule = true
				}
			}
			if !consumedByRule && !strings.Contains(joined, "["+name+"]") {
				r.infof(card.DefinitionFile, "the model is told to write [%s] but no rule consumes it; it will stay visible as text (fine if intended)", name)
			}
		}
	}
	for _, a := range assets {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(a.path))); err != nil {
			r.errorf(a.where, "%s is referenced but the file does not exist in the card folder", a.path)
		}
	}
}

func checkFind(rule card.DisplayRule, rw string, r *report, markers *[]consumed) {
	m := slashForm.FindStringSubmatch(strings.Trim(rule.Find, "`"))
	if m == nil {
		lit := strings.TrimSpace(rule.Find)
		if mm := markerLit.FindStringSubmatch(lit); mm != nil {
			name := mm[1]
			if name == "" {
				name = mm[2]
			}
			*markers = append(*markers, consumed{name: name, angle: strings.HasPrefix(lit, "<"), where: rw})
		}
		return
	}
	source, flags := m[1], m[2]
	for _, f := range flags {
		if !strings.ContainsRune(contract.Rules.Flags, f) {
			r.errorf(rw, "flag %q is not allowed (only %s)", string(f), contract.Rules.Flags)
			return
		}
	}
	re, err := compileJS(source, flags)
	if err != nil {
		if errors.Is(err, errUnsupportedSyntax) {
			r.infof(rw, "pattern uses lookaround or backreferences, which this local check cannot compile (the play page can); the provider's render verifies it")
		} else {
			r.errorf(rw, "invalid pattern: %v (rolled back as bad_regex)", err)
			return
		}
	} else if re.MatchString("") {
		r.errorf(rw, "the pattern can match the empty string (rolled back as empty_match)")
	}
	if fieldToken.MatchString(rule.Replace) && !strings.Contains(source, "(") {
		r.warnf(rw, "$name in the replacement needs a first capture group shaped key::value;;key::value")
	}
	if mm := markerRegex.FindStringSubmatch(source); mm != nil {
		*markers = append(*markers, consumed{name: mm[1], where: rw})
	} else if mm := markerAngle.FindStringSubmatch(source); mm != nil {
		*markers = append(*markers, consumed{name: mm[1], angle: true, where: rw})
	}
}

var errUnsupportedSyntax = errors.New("unsupported syntax")

// compileJS compiles a JavaScript pattern with Go's RE2 engine. The play page runs the real
// JavaScript engine, so lookaround and backreferences are reported, not rejected.
func compileJS(source, flags string) (*regexp.Regexp, error) {
	if strings.Contains(source, "(?=") || strings.Contains(source, "(?!") || strings.Contains(source, "(?<=") || strings.Contains(source, "(?<!") || regexp.MustCompile(`\\[1-9]`).MatchString(source) {
		return nil, errUnsupportedSyntax
	}
	prefix := "(?"
	if strings.ContainsRune(flags, 'i') {
		prefix += "i"
	}
	if strings.ContainsRune(flags, 'm') {
		prefix += "m"
	}
	if strings.ContainsRune(flags, 's') {
		prefix += "s"
	}
	if prefix == "(?" {
		prefix = ""
	} else {
		prefix += ")"
	}
	// JavaScript escapes Go's RE2 does not know: \/ and \- inside the pattern.
	src := strings.ReplaceAll(source, `\/`, `/`)
	return regexp.Compile(prefix + src)
}

// closedGroup reports whether sdk.<key> is a group in which no function is open.
func closedGroup(key string) bool {
	closed := false
	for _, c := range contract.SDK.Capabilities {
		if strings.HasPrefix(c, key+".") {
			if !contains(contract.Unreleased, "method:"+c) {
				return false
			}
			closed = true
		}
	}
	return closed
}

// notOpenYet is the warning for a function or event that players cannot use yet,
// or "". Everything in a closed group gives the same text, so it is said once.
func notOpenYet(item, group, code string) string {
	switch {
	case closedGroup(group) && group == "room":
		return "this card uses multiplayer rooms (sdk.room), which are not open yet"
	case closedGroup(group):
		return fmt.Sprintf("sdk.%s is not open yet; the card has to work without it", group)
	case contains(contract.Unreleased, item):
		return code + " is not open yet; the card has to work without it"
	}
	return ""
}

func scanScript(code, where string, module bool, r *report) {
	text, executable := scriptViews(code)
	code = executable
	caps := contract.SDK.Capabilities
	early := map[string]bool{}
	warnEarly := func(text string) {
		if text != "" && !early[text] {
			early[text] = true
			r.warnf(where, "%s", text)
		}
	}
	for _, m := range sdkCap.FindAllStringSubmatch(code, -1) {
		key, method := m[1], m[2]
		name := strings.TrimRight(strings.Join(m[1:], "."), ".")
		warnEarly(notOpenYet("method:"+name, key, "sdk."+name))
		if key == "on" || key == "version" {
			continue
		}
		if !contains(contract.SDK.Keys, key) {
			r.errorf(where, "sdk.%s does not exist on the sandbox page (keys: %s)", key, strings.Join(contract.SDK.Keys, ", "))
			continue
		}
		// Some capabilities are nested one level deeper, such as workshop.dlc.list.
		if group := key + "." + method + "."; method != "" && slices.ContainsFunc(caps, func(c string) bool { return strings.HasPrefix(c, group) }) {
			if m[3] == "" || contains(caps, group+m[3]) {
				continue
			}
			method += "." + m[3]
		}
		if method != "" && !contains(caps, key+"."+method) && !(key == "share" && contains(contract.SDK.Share.Properties, method)) {
			r.errorf(where, "sdk.%s.%s does not exist; a misspelled capability never runs and never errors", key, method)
		}
	}
	for _, m := range literalMatches(sdkOn, text, code) {
		group, _, _ := strings.Cut(m[1], ":")
		warnEarly(notOpenYet("event:"+m[1], group, fmt.Sprintf("sdk.on(%q)", m[1])))
		if !contains(contract.Events.Names, m[1]) {
			r.errorf(where, "sdk.on(%q) is not an event; it never fires (events: %s)", m[1], strings.Join(contract.Events.Names, ", "))
		}
	}
	if sdkOffOnce.MatchString(code) {
		r.errorf(where, "sdk.off / sdk.once do not exist; keep your own registry")
	}
	for _, api := range []string{"sdk.vars", "vars:change", "<abc_vars"} {
		if strings.Contains(code, api) {
			r.errorf(where, "%s is not provided by any Hearthroom chat page", api)
		}
	}
	if !module && moduleSyn.MatchString(code) {
		r.errorf(where, `ES module syntax in a classic script: use <script type="module"> (sandbox page only)`)
	}
	if awaitSend.MatchString(code) {
		r.warnf(where, "an await before sdk.message.send leaves the click gesture: the player will be asked to confirm")
	}
	keyRe, err := regexp.Compile(contract.Save.KeyPattern)
	if err == nil {
		for _, m := range literalMatches(saveSet, text, code) {
			if !keyRe.MatchString(m[1]) {
				r.errorf(where, "save key %q is not valid (%s)", m[1], contract.Save.KeyPattern)
			}
		}
	}
	if strings.Contains(code, "document.currentScript") {
		r.infof(where, "document.currentScript is the running element for inline rule scripts but null in the wrapped fallback; do not depend on it")
	}
	if httpScript.MatchString(code) {
		r.warnf(where, "http:// external scripts are skipped; use https://")
	}
}

func scanHTML(html, where string, r *report, isRule bool) {
	stripped := styleTag.ReplaceAllString(scriptTag.ReplaceAllString(html, ""), "")
	for _, m := range authorAttr.FindAllStringSubmatch(stripped, -1) {
		r.warnf(where, "attribute %s is removed by the sanitizer on the shell render path; use a class instead", m[1])
	}
	for _, m := range svgBlock.FindAllString(stripped, -1) {
		if onHandler.MatchString(m) {
			r.warnf(where, "on* handlers inside <svg> are removed")
		}
	}
	for _, m := range cjkTag.FindAllStringSubmatch(stripped, -1) {
		r.warnf(where, "<%s> is stripped by the sanitizer (text kept); use [%s] square brackets for model markers", m[1], m[1])
	}
	if m := hcComponent.FindString(stripped); m != "" {
		r.warnf(where, "%s is a classic-page component; the sandbox page does not register it", m)
	}
	if randomPipe.MatchString(html) {
		r.warnf(where, "{{random:a|b}} uses the wrong separator; the engine expects {{random:a::b}}")
	}
	if assetConcat.MatchString(html) {
		r.warnf(where, "an assets/ path built by concatenation is not uploaded on push; write every path as one literal")
	}
	_ = isRule
}

func hasCJK(s string) bool {
	for _, c := range s {
		if c >= 0x4e00 && c <= 0x9fff {
			return true
		}
	}
	return false
}

// checkVariables runs the provider's limits on variables.json and its companion files.
func checkVariables(dir string, r *report) {
	v, err := card.LoadVariables(dir)
	if err != nil {
		r.errorf(card.VariablesFile, "%s", strings.TrimPrefix(err.Error(), card.VariablesFile+": "))
		return
	}
	for _, p := range card.CheckVariables(v, nil) {
		where := card.VariablesFile
		for _, name := range []string{card.VariableRulesFile, card.PanelFile} {
			if strings.HasPrefix(p, name+" ") {
				where = name
			}
		}
		r.errorf(where, "%s", strings.TrimPrefix(p, card.VariablesFile+": "))
	}
	for _, p := range card.OrphanVariableFiles(dir, v) {
		r.warnf(strings.Fields(p)[0], "%s", p)
	}
	if v != nil && v.Empty {
		r.infof(card.VariablesFile, "the file is empty: pushing removes the card's variables")
	}
}

// checkClearedFiles says what the next push clears on the linked card.
func checkClearedFiles(dir string, r *report) {
	f, err := card.Load(dir)
	if err != nil {
		return
	}
	for _, x := range f.ClearedAuthorFiles() {
		if x.RulesOnly {
			r.infof(x.File, "the list of display rules is empty: pushing clears the display rules on the site and saves the page settings in this file")
		} else if x.Removed {
			r.infof(x.File, "the file was removed after this folder pushed or pulled it: pushing clears its content on the site. Restore the file to keep it")
		} else {
			r.infof(x.File, "the file is empty: pushing clears its content on the site")
		}
	}
}

// checkOpeningPage measures opening.html as push sends it: assets/… references rewritten with
// the URLs already recorded in the folder's state. Assets not uploaded yet keep their short
// relative path here, so push measures again with the final URLs before writing anything.
func checkOpeningPage(dir string, read func(string) string, r *report) {
	page := read(card.OpeningFile)
	if f, err := card.Load(dir); err == nil {
		if f.OpeningPage == nil {
			return
		}
		page = card.Rewrite(*f.OpeningPage, media.StoredURLs(f))
	}
	if max := contract.Provider.OpeningPageMaxBytes; len(page) > max {
		r.errorf(card.OpeningFile, "%s", card.OpeningPageTooLarge(len(page), max))
	}
}
