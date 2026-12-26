// Package card defines the on-disk card folder (formatVersion 1) and converts
// it to and from the provider's document shapes. See docs/card-folder.md.
package card

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hearthroom/cli/internal/cardtools"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

// FormatVersion is the folder format this build reads and writes.
const FormatVersion = 1

// File names inside a card folder.
const (
	ManifestFile   = "card.json"
	DefinitionFile = "definition.md"
	WelcomeFile    = "welcome.md"
	// IntroFile is the public card-page introduction (roleReadme). It is shown
	// on the card page and never sent to the model. It is not named readme.md:
	// on case-insensitive file systems that is README.md, the private notes.
	IntroFile = "intro.md"
	// OpeningFile is the opening page: author HTML shown at the top of every new
	// chat, above the opening message (an AI Fengyue card's detailed introduction).
	// Players see it; the model never does. It belongs to the author asset, with
	// rules.json and card.css; any one of the three is pushed on its own.
	OpeningFile  = "opening.html"
	CardCSSFile  = "card.css"
	OpeningsDir  = "openings"
	LorebookFile = "lorebook.json"
	RulesFile    = "rules.json"
	AssetsDir    = "assets"
	StateDir     = ".hearthroom"
	StateFile    = "state.json"
)

// Manifest is card.json. Short structured fields live here; long text lives
// in Markdown files. Unknown keys are kept in Extra and written back.
type Manifest struct {
	Tools              json.RawMessage  `json:"tools,omitempty"`
	FormatVersion      int              `json:"formatVersion"`
	Name               string           `json:"name"`
	Summary            string           `json:"summary,omitempty"`
	Tags               []string         `json:"tags,omitempty"`
	Type               string           `json:"type,omitempty"`
	Sex                string           `json:"sex,omitempty"`
	PlayerName         string           `json:"playerName,omitempty"`
	Nickname           string           `json:"nickname,omitempty"`
	OutputContract     string           `json:"outputContract,omitempty"`
	CustomInstructions string           `json:"customInstructions,omitempty"`
	TalkExample        []TalkExample    `json:"talkExample,omitempty"`
	Prologue           []string         `json:"prologue,omitempty"`
	CardMeta           json.RawMessage  `json:"cardMeta,omitempty"`
	Lorebooks          json.RawMessage  `json:"lorebooks,omitempty"` // Only []: explicit removal of tracked named sources.
	Contexts           json.RawMessage  `json:"contexts,omitempty"`  // Only []: explicit removal; declarations live in contexts/.
	Main               json.RawMessage  `json:"main,omitempty"`
	RoomFunding        json.RawMessage  `json:"roomFunding,omitempty"` // Multiplayer payment; {} takes it back.
	Model              *CardModel       `json:"model,omitempty"`
	ResponseDefaults   ResponseDefaults `json:"responseDefaults,omitempty"`
	Media              Media            `json:"media"`
	CoverSensitive     *bool            `json:"coverSensitive,omitempty"`
	Language           string           `json:"language,omitempty"`
	Extra              map[string]any   `json:"-"`
}

// TalkExample is one example line; roleType is `user` or `ai`.
type TalkExample struct {
	RoleType string `json:"roleType"`
	Content  string `json:"content"`
}

// Media references either a relative path under assets/ or an absolute URL.
type Media struct {
	Portrait   string `json:"portrait,omitempty"`
	Background string `json:"background,omitempty"` // portrait (9:16) background, the baseline
	// BackgroundLandscape is the optional landscape (16:9) background the chat
	// page prefers on wide screens; it falls back to Background when empty.
	BackgroundLandscape string `json:"backgroundLandscape,omitempty"`
	// Share is the optional link-preview image (1.91:1, 1200x630). When it is
	// empty the provider generates one from the portrait.
	Share string `json:"share,omitempty"`
	// Folder is the media-library folder the card's assets/ tree is uploaded
	// into: assets/<path> is served at <libraryPrefix>/<Folder>/<path>. Empty
	// means the CLI picks one from the card name on the first push and keeps
	// it in state. Setting it moves the card's files there on the next push,
	// and is how two cards share one folder on purpose.
	Folder string `json:"folder,omitempty"`
}

// Lorebook is lorebook.json.
type Lorebook struct {
	MainRecall  *bool           `json:"mainRecall,omitempty"`
	ID          string          `json:"id,omitempty"` // remote id after pull/push to an owned card
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Format      string          `json:"format,omitempty"`
	Entries     []LorebookEntry `json:"entries"`
}

// LorebookEntry mirrors the provider's entry fields.
type LorebookEntry struct {
	SemanticRecall    *bool           `json:"semanticRecall,omitempty"` // nil keeps the provider default (on for new entries)
	ID                string          `json:"id,omitempty"`             // remote entryId when known
	Name              string          `json:"name"`
	Content           string          `json:"content"`
	Category          string          `json:"category,omitempty"`
	Keywords          []string        `json:"keywords"`
	SecondaryKeywords []string        `json:"secondaryKeywords,omitempty"`
	Constant          bool            `json:"constant,omitempty"`
	Disabled          bool            `json:"disabled,omitempty"`
	TriggerRegion     string          `json:"triggerRegion,omitempty"`
	MatchOptions      json.RawMessage `json:"matchOptions,omitempty"`
}

// Rules is rules.json (the provider's "author asset": display rules).
type Rules struct {
	Rules        []DisplayRule `json:"rules"`
	MountTrigger string        `json:"mountTrigger,omitempty"`
	MountLayer   string        `json:"mountLayer,omitempty"` // under | over | cover (default over)
	PageMode     string        `json:"pageMode,omitempty"`   // classic | immersive | sandbox
	CardFormat   string        `json:"cardFormat,omitempty"` // "" (MMD-style) | tavern | fengyue: how <style> in rules is scoped
	// OpeningMode is the opening presentation: greeting (the opening message starts the chat; a tapped
	// opening choice fills the input) or page (the player starts from opening.html and the choices; a
	// tapped choice is sent). Omitted keeps what the site has; a new card defaults to page for
	// cardFormat fengyue and greeting otherwise, and pull writes it only when it differs from that.
	OpeningMode string `json:"openingMode,omitempty"`
	// CardCSSDialect is a retained import hint; new handwritten card.css does not need it.
	// A pointer distinguishes omission (preserve) from an explicit empty value (clear).
	CardCSSDialect *string `json:"cardCssDialect,omitempty"`
	// SharedState declares the polls and counters players may write (sdk.shared). A push without it
	// leaves the server's declaration alone; "sharedState": {} clears it.
	SharedState json.RawMessage `json:"sharedState,omitempty"`
}

// DisplayRule is one find/replace rule.
type DisplayRule struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name,omitempty"`
	Find    string `json:"find"`
	Replace string `json:"replace"`
	Enabled bool   `json:"enabled"`
	// Targets limits the rule to ai, user and/or system messages. Absent means every message;
	// an empty list means none, so the pointer keeps the two apart (same shape as the provider).
	Targets *[]string `json:"targets,omitempty"`
	// CSSDialect says how the <style> in this rule is written: fengyue, tavern or mmd.
	// Empty follows the card format; the play page reads each rule's CSS its own way.
	CSSDialect string `json:"cssDialect,omitempty"`
}

// Folder is a loaded card folder.
type Folder struct {
	Dir           string
	SaveStateHook func() error `json:"-"`
	Manifest      Manifest
	Definition    string
	// Intro is intro.md; nil when the file does not exist, so the field is
	// left alone on push. An existing empty file clears it.
	Intro *string
	// OpeningPage is opening.html; nil when the file does not exist, so the
	// stored page is left alone on push. An existing empty file clears it.
	OpeningPage *string
	// CardCSS is card.css; absence preserves the stored style, an empty file clears it.
	CardCSS *string
	// WelcomePresent distinguishes an empty welcome.md from a missing file.
	WelcomePresent  bool
	Welcome         string
	Alternates      []Opening
	Lorebook        *Lorebook
	Lorebooks       map[string]*Lorebook
	Contexts        []json.RawMessage
	ContextsPresent bool
	Rules           *Rules
	// Variables is variables.json (with variables.md and panel.hbs); nil when
	// the file does not exist.
	Variables *Variables
	State     State
}

// Opening is one alternate opening file.
type Opening struct {
	File string // e.g. openings/alt-01.md
	Text string
}

// OpeningPageTooLarge explains an opening page over the provider's limit. actual is the size
// push sends: UTF-8 bytes after assets/… references are rewritten to their URLs. max comes from
// the contract (or the provider's response), never a literal here: the limit is expected to change.
func OpeningPageTooLarge(actual, max int) string {
	return fmt.Sprintf("%s is %d bytes after URL rewriting; the opening page limit is %d bytes (%s, separate from the %s limit), %d over. "+
		"Keep only the layout in %s: upload images and scripts with `hearthroom media upload`, or put them under assets/ (push uploads them and rewrites the references), "+
		"and reference them by URL instead of embedding them as data: URLs or inline <script> code.",
		OpeningFile, actual, max, HumanBytes(max), CardCSSFile, actual-max, OpeningFile)
}

// HumanBytes writes a byte limit the way the platform states it: 524288 is "512 KB",
// 100000000 is "100 MB" (decimal), anything else "N bytes".
func HumanBytes(n int) string {
	switch {
	case n >= 1000000 && n%1000000 == 0:
		return fmt.Sprintf("%d MB", n/1000000)
	case n >= 1<<10 && n%(1<<10) == 0:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}

// HasOpeningPage: the folder has an opening page with content.
func (f *Folder) HasOpeningPage() bool {
	return f.OpeningPage != nil && strings.TrimSpace(*f.OpeningPage) != ""
}

// ClearedFile is an author file whose content the next push clears on the card.
type ClearedFile struct {
	File string `json:"file"`
	// Removed: the file is gone from the folder; otherwise it is there and empty.
	Removed bool `json:"removed"`
	// RulesOnly: rules.json lists no display rules but still holds page settings, which are saved.
	RulesOnly bool `json:"rulesOnly,omitempty"`
}

// holdContent: something in rules.json that a push without the file would lose.
func (r *Rules) holdContent() bool {
	return r != nil && (len(r.Rules) > 0 || r.MountTrigger != "" || r.CardFormat != "" || (r.PageMode != "" && r.PageMode != "classic"))
}

// NoRules: rules.json holds page settings and an empty list of display rules.
func (f *Folder) NoRules() bool { return f.Rules.holdContent() && len(f.Rules.Rules) == 0 }

func (f *Folder) hasCardCSS() bool { return f.CardCSS != nil && *f.CardCSS != "" }

// AuthorFile is one of the three files saved together as the author asset.
type AuthorFile struct {
	Name string
	// Sent: this folder pushed or pulled it with content. Has: it has content now. Gone: there is
	// no such file.
	Sent, Has, Gone bool
}

func (f *Folder) AuthorFiles() []AuthorFile {
	return []AuthorFile{
		{RulesFile, f.State.RulesSent, f.Rules.holdContent(), f.Rules == nil},
		{CardCSSFile, f.State.CardCSSSent, f.hasCardCSS(), f.CardCSS == nil},
		{OpeningFile, f.State.OpeningPageSent, f.HasOpeningPage(), f.OpeningPage == nil},
	}
}

// ClearedAuthorFiles lists the files this folder pushed or pulled with content and that are now
// removed or empty. The author did that on purpose, so push clears them; a file the folder never
// had is not listed and the card keeps its own. An empty file without a record clears too, but
// only the card knows whether it holds anything: push finds that out.
func (f *Folder) ClearedAuthorFiles() []ClearedFile {
	var out []ClearedFile
	for _, x := range f.AuthorFiles() {
		if x.Sent && !x.Has {
			out = append(out, ClearedFile{File: x.Name, Removed: x.Gone})
		} else if x.Name == RulesFile && f.NoRules() && f.State.RuleListSent {
			out = append(out, ClearedFile{File: x.Name, RulesOnly: true})
		}
	}
	return out
}

// RecordAuthorFiles notes that the card holds this folder's rules.json and card.css.
func (f *Folder) RecordAuthorFiles() {
	f.State.RulesSent, f.State.CardCSSSent = f.Rules.holdContent(), f.hasCardCSS()
	f.State.RuleListSent = f.Rules != nil && len(f.Rules.Rules) > 0
}

// ForgetAuthorFiles drops what the state says about another card's author asset. Every change of
// target needs it: a record from the previous card would clear files on the new one.
func (s *State) ForgetAuthorFiles() {
	s.AuthorAssetVersion = 0
	s.RulesSent, s.RuleListSent, s.CardCSSSent, s.OpeningPageSent = false, false, false, false
}

// State is .hearthroom/state.json: what the folder is synced to.
type LorebookUpload struct {
	RetainedMap      map[string]string `json:"retainedMap,omitempty"`
	SourceKeys       [][]string        `json:"sourceKeys,omitempty"`
	FragmentDeletes  []string          `json:"fragmentDeletes,omitempty"`
	Digest           string            `json:"digest"`
	Ops              []map[string]any  `json:"operations"`
	Keys             []string          `json:"keys"`
	Next             int               `json:"nextOperation"`
	CompletedBatches int               `json:"completedBatches"`
	BatchSize        int               `json:"batchSize"`
	BaseVersion      int32             `json:"baseVersion,omitempty"`
	CreatedUnbound   bool              `json:"createdUnbound,omitempty"`
	InFlight         bool              `json:"inFlight,omitempty"`
	BeforeIDs        []string          `json:"beforeIds,omitempty"`
}

type CardImageProvision struct {
	Target      string `json:"target,omitempty"`
	API         string `json:"api"`
	Actor       int64  `json:"actor"`
	OperationID string `json:"operationId"`
	Name        string `json:"name"`
	Language    string `json:"language"`
}

type State struct {
	Lorebooks            map[string]LorebookSync `json:"lorebooks,omitempty"`
	CardImageProvision   *CardImageProvision     `json:"cardImageProvision,omitempty"`
	CardImages           map[string]Asset        `json:"cardImages,omitempty"`
	CardImagesRoleID     string                  `json:"cardImagesRoleId,omitempty"`
	LorebookSourceIDs    map[string]string       `json:"lorebookSourceIds,omitempty"`
	LorebookEntryHashes  map[string]string       `json:"lorebookEntryHashes,omitempty"`
	IgnoreLocalLorebook  bool                    `json:"ignoreLocalLorebook,omitempty"`
	PrivatePending       bool                    `json:"privatePending,omitempty"`
	OwnedPushPending     bool                    `json:"ownedPushPending,omitempty"`
	LorebookEntryMap     map[string]string       `json:"lorebookEntryMap,omitempty"`
	LorebookUpload       *LorebookUpload         `json:"lorebookUpload,omitempty"`
	Target               string                  `json:"target,omitempty"` // "trial" or "owned"
	RoleID               string                  `json:"roleId,omitempty"`
	TrialKey             string                  `json:"trialKey,omitempty"`
	API                  string                  `json:"api,omitempty"`
	Sections             map[string]string       `json:"sections,omitempty"` // server hashes by section
	LocalHashes          map[string]string       `json:"localHashes,omitempty"`
	GameAssets           map[string]Asset        `json:"gameAssets,omitempty"`
	Assets               map[string]Asset        `json:"assets,omitempty"` // by relative path
	LegacyGameLockDigest string                  `json:"legacyGameLockDigest,omitempty"`
	GameContractVersion  int                     `json:"gameContractVersion,omitempty"`
	AuthorAssetVersion   int64                   `json:"authorAssetVersion,omitempty"`
	// OpeningPageSent: the card holds the opening page this folder last pushed or pulled. Removing
	// opening.html then removes the stored page (openingPageClear) instead of leaving it alone.
	OpeningPageSent bool `json:"openingPageSent,omitempty"`
	// RulesSent and CardCSSSent say the same of rules.json and card.css. A state written before
	// these fields existed has neither: nothing shows the author removed the file, so the card
	// keeps what it holds.
	RulesSent bool `json:"rulesSent,omitempty"`
	// RuleListSent: that rules.json listed display rules, not only page settings.
	RuleListSent     bool     `json:"ruleListSent,omitempty"`
	CardCSSSent      bool     `json:"cardCssSent,omitempty"`
	LorebookID       string   `json:"lorebookId,omitempty"`
	LorebookName     string   `json:"lorebookName,omitempty"`
	LorebookVersion  int32    `json:"lorebookVersion,omitempty"`
	LorebookEntryIDs []string `json:"lorebookEntryIds,omitempty"` // entries the CLI created or pulled; only these may be deleted remotely
	ConversationID   string   `json:"conversationId,omitempty"`
	AssetFolder      string   `json:"assetFolder,omitempty"` // media-library folder the assets were last uploaded into
	// Submission is a review submission that has not been confirmed yet. Its
	// operation id is sent again on retry, so a lost reply cannot submit twice.
	Submission          *Submission          `json:"submission,omitempty"`
	VisibilityOperation *VisibilityOperation `json:"visibilityOperation,omitempty"`
}

// ResetLorebook clears target-bound Lorebook identity, version, and entry tracking.
func (s *State) ResetLorebook() {
	s.Lorebooks = nil
	s.LorebookID = ""
	s.LorebookName = ""
	s.LorebookVersion = 0
	s.LorebookEntryIDs = nil
	s.LorebookEntryMap = nil
	s.LorebookSourceIDs = nil
	s.LorebookEntryHashes = nil
	s.LorebookUpload = nil
	s.LorebookUpload = nil
}

// VisibilityOperation is saved before sending and retained until a definitive
// receipt/rejection. Identity prevents replay against a different account/site.
type VisibilityOperation struct {
	API                      string `json:"api"`
	Site                     string `json:"site"`
	Actor                    string `json:"actor"`
	RoleID                   string `json:"roleId"`
	OperationID              string `json:"operationId"`
	TargetAccess             string `json:"targetAccess"`
	ExpectedPolicyRevision   string `json:"expectedPolicyRevision"`
	ExpectedApprovalRevision string `json:"expectedApprovalRevision"`
}

// Submission is a pending `card submit`: the operation id is reused while the
// card and what is sent stay the same, and cleared once the site accepts it.
type Submission struct {
	RoleID      string `json:"roleId"`
	OperationID string `json:"operationId"`
	Digest      string `json:"digest"` // of the answers and fandom sent with this id
	// The card's visibility when it was submitted. The site records public access on approval only
	// for a submission that names it, and a retry has to name the same one. Older CLIs left it out.
	ExpectedPolicyRevision   string `json:"expectedPolicyRevision,omitempty"`
	ExpectedApprovalRevision string `json:"expectedApprovalRevision,omitempty"`
}

// Asset records an uploaded file.
type Asset struct {
	StorageScope string `json:"storageScope,omitempty"`
	SHA256       string `json:"sha256"`
	URL          string `json:"url"`
	FileName     string `json:"fileName,omitempty"`
	ID           string `json:"id,omitempty"` // library item id; follows the file when it is renamed in the library
}

// ErrNotCardFolder is returned when card.json is missing.
var ErrNotCardFolder = errors.New("not a card folder (no card.json)")

// Init creates a minimal folder. It refuses to overwrite an existing card.json.
func Init(dir, name, language string) (*Folder, error) {
	if _, err := os.Stat(filepath.Join(dir, ManifestFile)); err == nil {
		return nil, fmt.Errorf("%s already contains %s", dir, ManifestFile)
	}
	if err := CheckLanguage(language); err != nil {
		return nil, fmt.Errorf("--language: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(dir, AssetsDir), 0o755); err != nil {
		return nil, err
	}
	f := &Folder{Dir: dir, Manifest: Manifest{FormatVersion: FormatVersion, Name: name, Type: "story", Language: language}}
	f.Welcome = ""
	f.Definition = ""
	if err := f.Save(); err != nil {
		return nil, err
	}
	// Placeholder files so the author sees where text goes.
	_ = os.WriteFile(filepath.Join(dir, DefinitionFile), []byte("<!-- Private definition of the character: who they are, how they speak, what the story is about. -->\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, WelcomeFile), []byte("<!-- Opening message the character sends first. -->\n"), 0o644)
	if _, err := WriteAgentsGuide(dir, name); err != nil {
		return nil, err
	}
	if _, err := WriteReadme(dir, name); err != nil {
		return nil, err
	}
	return Load(dir)
}

// Load reads a card folder.
func Load(dir string) (*Folder, error) {
	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w", dir, ErrNotCardFolder)
		}
		return nil, err
	}
	f := &Folder{Dir: dir}
	if err := f.Manifest.UnmarshalJSON(raw); err != nil {
		return nil, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	if f.Manifest.FormatVersion == 0 {
		return nil, fmt.Errorf("%s: missing formatVersion", ManifestFile)
	}
	if f.Manifest.FormatVersion > FormatVersion {
		return nil, fmt.Errorf("%s: formatVersion %d is newer than this build supports (%d); upgrade hearthroom", ManifestFile, f.Manifest.FormatVersion, FormatVersion)
	}
	f.Definition, err = readText(filepath.Join(dir, DefinitionFile))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, WelcomeFile)); err == nil {
		f.WelcomePresent = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f.Welcome, err = readText(filepath.Join(dir, WelcomeFile))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, IntroFile)); err == nil {
		text, err := readText(filepath.Join(dir, IntroFile))
		if err != nil {
			return nil, err
		}
		f.Intro = &text
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, OpeningFile)); err == nil {
		text, err := readText(filepath.Join(dir, OpeningFile))
		if err != nil {
			return nil, err
		}
		f.OpeningPage = &text
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, CardCSSFile)); err == nil {
		// CSS is a raw asset: keep CRLF and any UTF-8 BOM, unlike Markdown.
		data, err := os.ReadFile(filepath.Join(dir, CardCSSFile))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		if !utf8.Valid(data) {
			return nil, fmt.Errorf("%s: not valid UTF-8", CardCSSFile)
		}
		text := string(data)
		f.CardCSS = &text
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	f.Alternates, err = readOpenings(dir)
	if err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, LorebookFile)); err == nil {
		var lb Lorebook
		if err := json.Unmarshal(b, &lb); err != nil {
			return nil, fmt.Errorf("%s: %w", LorebookFile, err)
		}
		f.Lorebook = &lb
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, RulesFile)); err == nil {
		var r Rules
		if len(bytes.TrimSpace(b)) > 0 { // an empty file has no rules, like {"rules": []}
			if err := json.Unmarshal(b, &r); err != nil {
				return nil, fmt.Errorf("%s: %w", RulesFile, err)
			}
		}
		f.Rules = &r
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err := f.loadContextsAndBooks(); err != nil {
		return nil, err
	}
	f.migrateLegacyCardCSS()
	if f.Variables, err = LoadVariables(dir); err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, StateDir, StateFile)); err == nil {
		if err := json.Unmarshal(b, &f.State); err != nil {
			return nil, fmt.Errorf("%s: %w", StateFile, err)
		}
	}
	return f, nil
}

// Save writes every file of the folder (state included).
func (f *Folder) Save() error {
	if err := f.saveContextsAndBooks(); err != nil {
		return err
	}

	if err := os.MkdirAll(f.Dir, 0o755); err != nil {
		return err
	}
	if f.Manifest.FormatVersion == 0 {
		f.Manifest.FormatVersion = FormatVersion
	}
	raw, err := f.Manifest.MarshalJSON()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(f.Dir, ManifestFile), raw, 0o644); err != nil {
		return err
	}
	if err := writeText(filepath.Join(f.Dir, DefinitionFile), f.Definition); err != nil {
		return err
	}
	if f.WelcomePresent || f.Welcome != "" {
		if err := writeText(filepath.Join(f.Dir, WelcomeFile), f.Welcome); err != nil {
			return err
		}
	}
	if f.Intro != nil {
		if err := writeText(filepath.Join(f.Dir, IntroFile), *f.Intro); err != nil {
			return err
		}
	}
	if f.OpeningPage != nil {
		if err := writeText(filepath.Join(f.Dir, OpeningFile), *f.OpeningPage); err != nil {
			return err
		}
	}
	if f.CardCSS != nil {
		if err := os.WriteFile(filepath.Join(f.Dir, CardCSSFile), []byte(*f.CardCSS), 0o644); err != nil {
			return err
		}
	}
	if f.Alternates != nil {
		if err := os.MkdirAll(filepath.Join(f.Dir, OpeningsDir), 0o755); err != nil {
			return err
		}
		for i := range f.Alternates {
			if f.Alternates[i].File == "" {
				f.Alternates[i].File = filepath.ToSlash(filepath.Join(OpeningsDir, fmt.Sprintf("alt-%02d.md", i+1)))
			}
			if err := writeText(filepath.Join(f.Dir, filepath.FromSlash(f.Alternates[i].File)), f.Alternates[i].Text); err != nil {
				return err
			}
		}
	}
	if f.Lorebook != nil {
		if err := writeJSONFile(filepath.Join(f.Dir, LorebookFile), f.Lorebook); err != nil {
			return err
		}
	}
	if f.Rules != nil {
		if err := writeJSONFile(filepath.Join(f.Dir, RulesFile), f.Rules); err != nil {
			return err
		}
	}
	if f.Variables != nil {
		if err := f.Variables.save(f.Dir); err != nil {
			return err
		}
	}
	return f.SaveState()
}

// SaveState writes only .hearthroom/state.json.
func (f *Folder) SaveState() error {
	if f.SaveStateHook != nil {
		return f.SaveStateHook()
	}
	if err := os.MkdirAll(filepath.Join(f.Dir, StateDir), 0o755); err != nil {
		return err
	}
	// Atomic: a push saves state while it uploads and may be interrupted.
	raw, err := encodeJSON(f.State)
	if err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(f.Dir, StateDir, StateFile), raw)
}

// SaveLorebook writes lorebook.json (when non-nil) and .hearthroom/state.json
// atomically without rewriting unrelated files in the card folder.
func (f *Folder) SaveLorebook() error {
	if err := os.MkdirAll(f.Dir, 0o755); err != nil {
		return err
	}
	if f.Lorebook != nil {
		raw, err := encodeJSON(f.Lorebook)
		if err != nil {
			return err
		}
		if err := writeFileAtomic(filepath.Join(f.Dir, LorebookFile), raw); err != nil {
			return err
		}
	}
	return f.SaveState()
}

// MarshalJSON writes known fields plus Extra, keeping formatVersion first.
func (m Manifest) MarshalJSON() ([]byte, error) {
	type plain Manifest
	raw, err := json.Marshal(plain(m))
	if err != nil {
		return nil, err
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	// Preserve an explicit empty array through Save; nil means the key is absent.
	if m.Prologue != nil {
		obj["prologue"], _ = json.Marshal(m.Prologue)
	}
	for k, v := range m.Extra {
		if _, taken := obj[k]; taken {
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		obj[k] = b
	}
	order := []string{"formatVersion", "name", "summary", "tags", "type", "sex", "playerName", "nickname", "language",
		"outputContract", "customInstructions", "talkExample", "prologue", "tools", "cardMeta", "model", "responseDefaults", "main", "roomFunding", "contexts", "lorebooks", "media", "coverSensitive"}
	seen := map[string]bool{}
	var b strings.Builder
	b.WriteString("{\n")
	first := true
	write := func(k string) {
		v, ok := obj[k]
		if !ok || seen[k] {
			return
		}
		seen[k] = true
		if !first {
			b.WriteString(",\n")
		}
		first = false
		kb, _ := json.Marshal(k)
		b.WriteString("  ")
		b.Write(kb)
		b.WriteString(": ")
		b.Write(indent(v))
	}
	for _, k := range order {
		write(k)
	}
	rest := make([]string, 0, len(obj))
	for k := range obj {
		if !seen[k] {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	for _, k := range rest {
		write(k)
	}
	b.WriteString("\n}\n")
	return []byte(b.String()), nil
}

// UnmarshalJSON reads known fields and stashes the rest in Extra.
func (m *Manifest) UnmarshalJSON(raw []byte) error {
	type plain Manifest
	var p plain
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	if _, err := cardtools.Parse(p.Tools); err != nil {
		return fmt.Errorf("card.json: tools: invalid declaration; use the supported JSON Schema subset and limits")
	}
	var all map[string]any
	if err := json.Unmarshal(raw, &all); err != nil {
		return err
	}
	known := map[string]bool{}
	for _, k := range []string{"formatVersion", "name", "summary", "tags", "type", "sex", "playerName", "nickname", "language",
		"outputContract", "customInstructions", "talkExample", "prologue", "tools", "cardMeta", "model", "responseDefaults", "main", "roomFunding", "contexts", "lorebooks", "media"} {
		known[k] = true
	}
	for k, v := range all {
		if !known[k] {
			if p.Extra == nil {
				p.Extra = map[string]any{}
			}
			p.Extra[k] = v
		}
	}
	*m = Manifest(p)
	return nil
}

func indent(v json.RawMessage) []byte {
	var buf strings.Builder
	dec := json.NewDecoder(strings.NewReader(string(v)))
	dec.UseNumber()
	var any1 any
	if err := dec.Decode(&any1); err != nil {
		return v
	}
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("  ", "  ")
	if err := enc.Encode(any1); err != nil {
		return v
	}
	return []byte(strings.TrimRight(buf.String(), "\n"))
}

func readText(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if !utf8.Valid(b) {
		return "", fmt.Errorf("%s: not valid UTF-8", filepath.Base(path))
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n"), nil
}

func writeText(path, text string) error {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return os.WriteFile(path, []byte(text), 0o644)
}

func writeJSONFile(path string, v any) error {
	raw, err := encodeJSON(v)
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

func encodeJSON(v any) ([]byte, error) {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return []byte(buf.String()), nil
}

// writeFileAtomic replaces path in one step: a reader, or a process killed
// mid-write, sees the old file or the new one, never half of either.
func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Chmod(name, 0o644); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

func readOpenings(dir string) ([]Opening, error) {
	entries, err := os.ReadDir(filepath.Join(dir, OpeningsDir))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	out := []Opening{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		text, err := readText(filepath.Join(dir, OpeningsDir, e.Name()))
		if err != nil {
			return nil, err
		}
		out = append(out, Opening{File: OpeningsDir + "/" + e.Name(), Text: text})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].File < out[j].File })
	return out, nil
}

// Text helpers: the API wants trimmed bodies; a Markdown comment placeholder
// counts as empty.
var placeholder = regexp.MustCompile(`(?s)^\s*<!--.*?-->\s*$`)

// Body returns text ready for the API: trimmed, placeholders removed.
func Body(text string) string {
	t := strings.TrimSpace(text)
	if placeholder.MatchString(t) {
		return ""
	}
	return t
}

// Digest returns "sha256:<hex>" of the canonical JSON of v.
func Digest(v any) string {
	raw, _ := json.Marshal(v)
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// FileDigest hashes a file's bytes.
func FileDigest(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// assetRef matches relative asset references in text and JSON.
var assetRef = regexp.MustCompile("assets/[^\\s\"'`<>()\\\\]+")

// ScanAssetRefs returns distinct relative assets/... targets referenced in text.
func ScanAssetRefs(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range assetRef.FindAllString(text, -1) {
		p, _ := refTarget(strings.TrimRight(m, ".,;:!?"))
		p = strings.TrimSpace(p)
		if p != "" && strings.HasPrefix(p, AssetsDir+"/") && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// refTarget classifies one matched reference: a file, or a directory (a
// trailing "/", or a path holding a $1 / ${x} / {{…}} placeholder, which
// stands for whatever files that directory holds).
func refTarget(ref string) (p string, dir bool) {
	if i := strings.IndexAny(ref, "${"); i >= 0 {
		j := strings.LastIndex(ref[:i], "/")
		return ref[:j+1], true
	}
	return ref, strings.HasSuffix(ref, "/")
}

func (f *Folder) scanRefs(add func(string)) {
	scan := func(text string) {
		for _, m := range assetRef.FindAllString(text, -1) {
			add(strings.TrimRight(m, ".,;:!?"))
		}
	}
	scan(f.Definition)
	if f.Intro != nil {
		scan(*f.Intro)
	}
	if f.OpeningPage != nil {
		scan(*f.OpeningPage)
	}
	if f.CardCSS != nil {
		scan(*f.CardCSS)
	}
	scan(f.Welcome)
	for _, o := range f.Alternates {
		scan(o.Text)
	}
	if f.Lorebook != nil {
		for _, e := range f.Lorebook.Entries {
			scan(e.Content)
		}
	}
	if f.Rules != nil {
		for _, r := range f.Rules.Rules {
			scan(r.Replace)
		}
	}
	if f.Variables != nil && !f.Variables.Empty {
		scan(f.Variables.Rules)
		scan(f.Variables.Panel)
	}
}

// AssetDirs lists the referenced directories that exist on disk, e.g.
// "assets/art/expr/". Every file under one is uploaded, and the directory is
// rewritten to its served URL so card code can append file names at runtime.
func (f *Folder) AssetDirs() []string {
	seen := map[string]bool{}
	var out []string
	f.scanRefs(func(ref string) {
		p, dir := refTarget(ref)
		if !dir || seen[p] {
			return
		}
		seen[p] = true
		if st, err := os.Stat(filepath.Join(f.Dir, filepath.FromSlash(p))); err == nil && st.IsDir() {
			out = append(out, p)
		}
	})
	sort.Strings(out)
	return out
}

// LibraryAssetRefs excludes card-owned images unless text also references them.
func (f *Folder) LibraryAssetRefs() (present, missing []string) {
	clone := *f
	clone.Manifest.Media = Media{}
	return clone.AssetRefs()
}

// AssetRefs lists every distinct relative asset path referenced by the folder,
// in stable order, including every file under a referenced directory. Only
// paths that exist on disk are returned; missing ones are reported separately.
func (f *Folder) AssetRefs() (present, missing []string) {
	seen := map[string]bool{}
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] || !strings.HasPrefix(p, AssetsDir+"/") {
			return
		}
		seen[p] = true
	}
	add(f.Manifest.Media.Portrait)
	add(f.Manifest.Media.Background)
	add(f.Manifest.Media.BackgroundLandscape)
	add(f.Manifest.Media.Share)
	f.scanRefs(func(ref string) {
		p, _ := refTarget(ref)
		add(p)
	})
	refs := make([]string, 0, len(seen))
	for p := range seen {
		refs = append(refs, p)
	}
	for _, p := range refs {
		full := filepath.Join(f.Dir, filepath.FromSlash(p))
		st, err := os.Stat(full)
		switch {
		case err != nil:
			missing = append(missing, p)
		case st.IsDir():
			_ = filepath.WalkDir(full, func(fp string, d os.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if strings.HasPrefix(d.Name(), ".") {
					if d.IsDir() {
						return filepath.SkipDir
					}
					return nil
				}
				if !d.IsDir() {
					rel, _ := filepath.Rel(f.Dir, fp)
					if r := filepath.ToSlash(rel); !seen[r] {
						seen[r] = true
						present = append(present, r)
					}
				}
				return nil
			})
		case strings.HasSuffix(p, "/"):
			missing = append(missing, p)
		default:
			present = append(present, p)
		}
	}
	sort.Strings(present)
	sort.Strings(missing)
	return present, missing
}

var unsafeFolderRune = regexp.MustCompile(`[\\/\p{Cc}\p{Cf}]+`)

func cleanFolderSegment(s string) string {
	s = unsafeFolderRune.ReplaceAllString(strings.TrimSpace(s), "-")
	s = strings.Trim(s, "- ")
	if s == "." || s == ".." {
		return ""
	}
	if r := []rune(s); len(r) > 80 {
		s = strings.TrimRight(string(r[:80]), "- ")
	}
	return s
}

// LibraryFolder returns the media-library folder for this card: media.folder
// when set (explicit=true), else one derived from the card name, else from the
// local folder name. It does not consult state; callers keep a chosen folder.
func (f *Folder) LibraryFolder() (folder string, explicit bool) {
	if raw := strings.TrimSpace(f.Manifest.Media.Folder); raw != "" {
		var parts []string
		for _, seg := range strings.Split(strings.ReplaceAll(raw, "\\", "/"), "/") {
			if c := cleanFolderSegment(seg); c != "" {
				parts = append(parts, c)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "/"), true
		}
	}
	for _, s := range []string{f.Manifest.Name, filepath.Base(f.Dir)} {
		if c := cleanFolderSegment(s); c != "" {
			return c, false
		}
	}
	return "card", false
}

// Rewrite replaces asset references in text using the map (relative path → URL).
func Rewrite(text string, urls map[string]string) string {
	if len(urls) == 0 {
		return text
	}
	return assetRef.ReplaceAllStringFunc(text, func(m string) string {
		trail := ""
		core := m
		for len(core) > 0 && strings.ContainsRune(".,;:!?", rune(core[len(core)-1])) {
			trail = string(core[len(core)-1]) + trail
			core = core[:len(core)-1]
		}
		if u, ok := urls[core]; ok {
			return u + trail
		}
		// A directory reference followed by a runtime part ($1, ${id}, …).
		if dir, ok := refTarget(core); ok {
			if u, ok := urls[dir]; ok {
				return u + core[len(dir):] + trail
			}
		}
		return m
	})
}
