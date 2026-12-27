package cli

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/media"
	"github.com/hearthroom/cli/internal/output"
	"github.com/hearthroom/cli/internal/sync"
)

func init() {
	extraCommands = append(extraCommands, func(a *App) []*cobra.Command { return []*cobra.Command{a.cardCommand()} })
}

func (a *App) cardCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "card",
		Short: "Work with card folders: init, check, push, validate, render, preview, pull, import, list, rate, submit, withdraw",
		Long: `Work with card folders. A card is a folder of plain files (see
https://cli.hearthroom.club/guides/card-folder/). init and import write an
AGENTS.md into the folder so a coding agent knows the loop and where the
card-writing skills are: ` + card.SkillsRepo + `.`,
	}
	cmd.AddCommand(a.cardInit(), a.cardImport(), a.cardCheck(), a.cardPush(), a.cardValidate(), a.cardRender(), a.cardPreview(), a.cardPull(), a.cardRevert(), a.cardList(), a.cardStatus(), a.cardReviewStatus(), a.cardView(), a.cardRate(), a.cardSubmit(), a.cardWithdraw(), a.cardVisibility(), a.cardState())
	return cmd
}

func dirArg(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return "."
}

func loadFolder(args []string) (*card.Folder, error) {
	dir := dirArg(args)
	f, err := card.Load(dir)
	if err != nil {
		return nil, output.Exit(2, err)
	}
	return f, nil
}

func (a *App) cardInit() *cobra.Command {
	var name, language string
	c := &cobra.Command{
		Use:   "init <dir>",
		Short: "Create a new card folder",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := args[0]
			if name == "" {
				name = filepath.Base(absPath(dir))
			}
			f, err := card.Init(dir, name, language)
			if err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(map[string]any{"dir": dir, "name": f.Manifest.Name, "files": []string{card.ManifestFile, card.DefinitionFile, card.WelcomeFile, card.ReadmeFile, card.AgentsFile}})
			}
			a.Out.Line("Created %s", dir)
			a.Out.Line("  %-14s name, tags and short fields", card.ManifestFile)
			a.Out.Line("  %-14s the private definition", card.DefinitionFile)
			a.Out.Line("  %-14s the opening message", card.WelcomeFile)
			a.Out.Line("  %-14s optional: the card page introduction in Markdown (not sent to the model)", card.IntroFile)
			a.Out.Line("  %-14s working notes: uiRole, decisions, evidence by version (never sent)", card.ReadmeFile)
			a.Out.Line("  %-14s what an AI agent should read first", card.AgentsFile)
			a.Out.Line("Next: edit the files, then `hearthroom card push %s`", dir)
			a.Out.Note("Writing with an agent? The card-writing skills live at %s", card.SkillsRepo)
			return nil
		},
	}
	c.Flags().StringVar(&name, "name", "", "card name (default: folder name)")
	c.Flags().StringVar(&language, "language", "", "the language the card is written in (required): "+strings.Join(card.Languages, ", "))
	_ = c.MarkFlagRequired("language")
	return c
}

func (a *App) cardPush() *cobra.Command {
	var opts sync.PushOptions
	var validate bool
	var concurrency int
	c := &cobra.Command{
		Use:   "push [dir]",
		Short: "Sync the folder to the provider (a private trial card by default)",
		Long: `Uploads referenced assets, then writes the card in sections.

Without --to or --create the target is a trial card: a private card the
provider keeps for three days after the last push (five per account; --evict
frees the oldest). The website's card inventory does not list trial cards.
To keep the card, push with --create once. The new card appears in your
inventory and defaults to unlisted: anyone with its link can play the latest
saved content, including changes that have not passed review.
The folder remembers the new card and later pushes update it.
--to <roleId> writes into a card you already own.

To change an owned card's visibility, use card visibility set private <dir>,
set unlisted <dir> or set public <dir>. Creating a card does not submit it for
review or add it to public listings.

The Play link it prints opens your saved draft (?mode=source). The website's
"Play draft" button opens the same draft.

For public cards, players keep the approved version until an update passes
review. For unlisted cards, anyone with the link can play the latest saved
content, including changes that have not passed review. A push preserves the
card's current visibility and does not submit it for review.

Files under assets/ go to one folder of your media library, named after the
card unless media.folder in card.json names it: assets/art/a.webp is served at
<libraryPrefix>/<folder>/art/a.webp. A referenced directory ("assets/art/", or
"assets/art/$1.webp" in a display rule) uploads every file in it and becomes
that folder's URL, so card code can add file names at runtime. Changing
media.folder uploads the files again under the new name; the old copies stay
in the library until you remove them.

Files are uploaded several at a time (--concurrency, default 6, or
HEARTHROOM_UPLOAD_CONCURRENCY), and the folder state is saved while they go,
so a push that is interrupted picks up with the files that are left.

Lorebook writes use the provider's batch limits. Progress is saved in
.hearthroom/state.json after the card, Lorebook and each batch are saved;
rerun the same command after an interruption to continue. Keep that state file.
Long entries without group settings are split at paragraph or sentence boundaries,
with shared groupId and increasing groupOrder. Push reports each split, updates
the original entry with the first part and saves fragment IDs only in sync state;
source files and IDs stay unchanged. Existing group settings are sent as written. Trial cards hold at most the
provider's entry limit; use --create for a larger owned card. New owned cards
default to unlisted; anyone with the link can play the latest saved content.

Disabled Lorebook entries are uploaded and remain disabled. Only entries whose
local content or options changed since the last sync are sent as updates. Push
checks the Lorebook version recorded in .hearthroom/state.json and stops on a
409 version_conflict (or if the card's bound Lorebook changed on the server) so
online edits are not silently overwritten; run card pull --force to merge, or
pass --force to overwrite online Lorebook changes. Entries removed locally are
deleted from an owned card only with --prune; otherwise push lists them and
stops before writing the Lorebook. Entries created by other tools are kept.

Advanced configurations can declare contexts/ with private preset documents,
main.assembly in card.json, and stable sources in lorebooks/<id>.json. When the
provider supports and enables contexts, push asks it to validate declarations
and estimate each context before uploading assets. Reports include fixed-prefix
size, materials and the expected credits per call when available. Actual charges
can be higher or lower depending on usage.
Named sources keep independent sync progress. Removing a tracked source from
an owned configuration requires --prune; untracked books are kept.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.RequireAuth(); err != nil {
				return err
			}
			f, err := loadFolder(args)
			if err != nil {
				return err
			}
			if problems := sync.LocalCheck(f); len(problems) > 0 && f.State.RoleID == "" && !opts.Force {
				// A first push with an empty definition or opening is almost
				// always a mistake; later pushes may be partial on purpose.
				for _, p := range problems {
					a.Out.Note("  - %s", p)
				}
				return output.Exitf(2, "the folder is not ready to push (use --force to push anyway)")
			}
			opts.Concurrency, err = uploadConcurrency(concurrency, cmd.Flags().Changed("concurrency"))
			if err != nil {
				return err
			}
			var progress *uploadProgress
			if !a.Out.JSON {
				progress = newUploadProgress(a.Out.Err, isTerminal(os.Stderr) && a.Out.Err == os.Stderr)
				opts.Progress = progress.update
				opts.AssetReport = func(report string) { a.Out.Note("%s", report) }
			}
			opts.GroupProgress = func(g sync.GroupedEntry) {
				a.Out.Note("Lorebook entry %d (%s) has %d characters, exceeding the %d-character limit; split into %d upload parts", g.Index+1, g.Name, g.Characters, g.Limit, g.Parts)
			}
			res, err := sync.Push(cmd.Context(), a.Client(), f, opts)
			if progress != nil {
				progress.done()
			}
			if err != nil {
				return err
			}
			var report *sync.Report
			if validate && !opts.DryRun && res.RoleID != "" {
				report, err = sync.Validate(cmd.Context(), a.Client(), res.RoleID)
				if err != nil {
					return err
				}
			}
			if a.Out.JSON {
				out := map[string]any{"push": res}
				if report != nil {
					out["validation"] = report
				}
				if err := a.Out.JSONValue(out); err != nil {
					return err
				}
			} else {
				a.printPush(res)
				if report != nil {
					a.printReport(report)
					if report.Status != "blocker" {
						a.Out.Note("Valid is not the same as good. The card-writing skills: %s", card.SkillsRepo)
					}
				}
			}
			if res.AssetError {
				return output.Exitf(1, "some assets failed to upload")
			}
			if report != nil && report.Status == "blocker" {
				return output.Exitf(2, "validation found blockers")
			}
			return nil
		},
	}
	c.Flags().StringVar(&opts.To, "to", "", "write to a card you own by id instead of a trial card")
	c.Flags().BoolVar(&opts.Create, "create", false, "create a new owned card (unlisted by default) and write to it")
	c.Flags().BoolVar(&opts.Evict, "evict", false, "free the least recently used trial slot when all are in use")
	c.Flags().BoolVar(&opts.DryRun, "dry-run", false, "check limits and show planned changes without uploading media or writing card content or local state")
	c.Flags().BoolVar(&opts.Prune, "prune", false, "delete removed CLI-managed entries and unbind removed tracked named Lorebooks")
	c.Flags().BoolVar(&opts.Force, "force", false, "send every section even if unchanged, overwrite online Lorebook changes, and skip the readiness check")
	c.Flags().BoolVar(&opts.SkipMedia, "skip-media", false, "do not upload assets; keep previously uploaded URLs")
	c.Flags().BoolVar(&opts.RefreshManifest, "refresh-manifest", false, "regenerate assets/manifest.json from local game assets before pushing")
	c.Flags().BoolVar(&validate, "validate", false, "run the server validation after pushing")
	c.Flags().IntVar(&concurrency, "concurrency", media.DefaultConcurrency, fmt.Sprintf("files uploaded at once, 1 to %d; %s changes the default", media.MaxConcurrency, envUploadConcurrency))
	return c
}

func (a *App) printPush(res *sync.PushResult) {
	verb := "Pushed"
	if res.DryRun {
		verb = "Would push"
	}
	target := "trial card"
	if res.Target == "owned" {
		target = "card"
	}
	if res.Created {
		target = "new " + target
	}
	a.Out.Line("%s to %s %s", verb, target, res.RoleID)
	if res.RoleVisibility == "unlisted" {
		a.Out.Line("Visibility: unlisted (anyone with the link can play the latest saved content)")
	} else if res.RoleVisibility == "private" || res.RoleVisibility == "public" {
		a.Out.Line("Visibility: %s", res.RoleVisibility)
	}
	for _, o := range res.Assets {
		switch {
		case o.Err != "":
			a.Out.Line("  asset %-30s FAILED: %s", o.Path, o.Err)
		case o.Uploaded && res.DryRun:
			a.Out.Line("  asset %-30s would upload", o.Path)
		case o.Uploaded && o.Previous != "":
			a.Out.Line("  asset %-30s uploaded (old copy still served at %s)", o.Path, o.Previous)
		case o.Uploaded:
			a.Out.Line("  asset %-30s uploaded", o.Path)
		default:
			a.Out.Line("  asset %-30s unchanged", o.Path)
		}
	}
	if res.MediaDir != "" && len(res.Assets) > 0 {
		a.Out.Line("  media folder:       %s", res.MediaDir)
	}

	for _, context := range res.Contexts {
		a.Out.Line("Context %s: fixed prefix %d tokens; materials: %s", context.ID, context.FixedPrefixTokens, strings.Join(context.Materials, ", "))
	}
	hasEstimate := false
	for _, quote := range res.ContextQuotes {
		if quote.ExpectedCharge == nil {
			a.Out.Line("  %s (%s)  estimate unavailable", quote.ID, quote.Model.Name)
			continue
		}
		unit := "credits"
		if *quote.ExpectedCharge == 1 {
			unit = "credit"
		}
		a.Out.Line("  %s (%s)  about %d %s per call", quote.ID, quote.Model.Name, *quote.ExpectedCharge, unit)
		hasEstimate = true
	}
	if hasEstimate {
		a.Out.Line("Actual charges can be higher or lower depending on usage.")
	}
	if len(res.Rules) > 0 {
		a.Out.Line("Display rule replacement sizes after URL rewriting (UTF-8 bytes):")
		for _, r := range res.Rules {
			a.Out.Line("  Rule %d (%q, %q): %d of %d bytes; %d bytes remaining", r.Index, r.ID, r.Name, r.RewrittenBytes, r.LimitBytes, r.RemainingBytes)
		}
	}
	if r := res.RulesTotal; r != nil {
		a.Out.Line("Rules total (find + replacement + name): %d of %d bytes; %d bytes remaining", r.Bytes, r.LimitBytes, r.RemainingBytes)
	}
	if len(res.Changed) > 0 {
		label := "sections sent:"
		if res.DryRun {
			label = "sections to send:"
		}
		a.Out.Line("  %-20s %s", label, strings.Join(res.Changed, ", "))
	}
	if len(res.Unchanged) > 0 {
		a.Out.Line("  sections unchanged: %s", strings.Join(res.Unchanged, ", "))
	}
	if len(res.PruneEntries) > 0 {
		names := make([]string, len(res.PruneEntries))
		for i, name := range res.PruneEntries {
			names[i] = fmt.Sprintf("%q", name)
		}
		a.Out.Line("  Lorebook entries would be deleted: %s", strings.Join(names, ", "))
	}
	stored := map[string]string{card.RulesFile: "display rules and page settings", card.CardCSSFile: "card styles", card.OpeningFile: "opening page"}
	keep := "kept"
	if res.DryRun {
		keep = "will keep"
	}
	for _, name := range res.Kept {
		a.Out.Line("  %s the site's %s (no %s in this folder)", keep, stored[name], name)
	}
	for _, x := range res.Cleared {
		verb, why := "cleared", "is empty"
		if res.DryRun {
			verb = "will clear"
		}
		if x.Removed {
			why = "was removed from this folder"
		}
		what := stored[x.File]
		if x.RulesOnly {
			what, why = "display rules", "lists no rules; its page settings are saved"
		}
		a.Out.Line("  %s the site's %s (%s %s)", verb, what, x.File, why)
	}
	if res.OpeningModeReset {
		verb := "set"
		if res.DryRun {
			verb = "will set"
		}
		a.Out.Line("  %s new chats to start from the opening message (the card has no opening page or opening choices left)", verb)
	}
	for _, s := range res.Skipped {
		a.Out.Line("  skipped: %s", s)
	}
	for _, w := range res.Warnings {
		a.Out.Note("warning: %s", w)
	}
	if res.ExpiresAt != "" {
		a.Out.Line("  trial expires:      %s", res.ExpiresAt)
	}
	if res.Slots != nil {
		a.Out.Line("  trial slots:        %v of %v used", res.Slots["used"], res.Slots["max"])
	}
	if res.RoleID != "" && !res.DryRun {
		a.Out.Line("Play: %s", sync.PreviewURL(a.Site, res.RoleID))
	}
}

func (a *App) cardValidate() *cobra.Command {
	var push, strict bool
	c := &cobra.Command{
		Use:   "validate [dir]",
		Short: "Show the provider's pre-publish validation for the pushed card",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := loadFolder(args)
			if err != nil {
				return err
			}
			problems := sync.LocalCheck(f)
			if len(problems) > 0 && !push {
				if a.Out.JSON {
					_ = a.Out.JSONValue(map[string]any{"status": "blocker", "local": problems})
				} else {
					a.Out.Line("Local checks failed:")
					for _, p := range problems {
						a.Out.Line("  - %s", p)
					}
				}
				return output.Exitf(2, "fix the local problems first")
			}
			if err := a.RequireAuth(); err != nil {
				return err
			}
			if push {
				if _, err := sync.Push(cmd.Context(), a.Client(), f, sync.PushOptions{}); err != nil {
					return err
				}
			}
			if f.State.RoleID == "" {
				return output.Exit(2, sync.ErrNoTarget)
			}
			report, err := sync.Validate(cmd.Context(), a.Client(), f.State.RoleID)
			if err != nil {
				return err
			}
			if a.Out.JSON {
				if err := a.Out.JSONValue(report); err != nil {
					return err
				}
			} else {
				a.printReport(report)
			}
			switch report.Status {
			case "blocker":
				return output.Exitf(2, "validation found blockers")
			case "warning":
				if strict {
					return output.Exitf(1, "validation produced warnings (--strict)")
				}
			}
			return nil
		},
	}
	c.Flags().BoolVar(&push, "push", false, "push the folder first so the report reflects the current files")
	c.Flags().BoolVar(&strict, "strict", false, "exit non-zero on warnings as well as blockers")
	return c
}

func (a *App) cardRender() *cobra.Command {
	var push bool
	var opening int
	var htmlPath string
	c := &cobra.Command{
		Use:   "render [dir]",
		Short: "Show an opening after the card's display rules, as the player's renderer receives it",
		Long: `Runs the pushed card's display rules over one opening on the provider, with the same
engine the play page uses, and prints what the renderer receives before Markdown
expansion, how each rule fared, and a static scan of the result, including author-API calls the card's chat page does not
provide (the sandbox sdk on a classic-page card, for example). It never spends credits.

Use --opening N to render the Nth alternate opening (0 is the main one). Write the
result to a file with --html to open it in a browser. Layout, contrast and HTML card
components are only visible on the play page; the preview link is printed for that.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := loadFolder(args)
			if err != nil {
				return err
			}
			if err := a.RequireAuth(); err != nil {
				return err
			}
			if push {
				if _, err := sync.Push(cmd.Context(), a.Client(), f, sync.PushOptions{}); err != nil {
					return err
				}
			}
			if f.State.RoleID == "" {
				return output.Exit(2, sync.ErrNoTarget)
			}
			r, err := sync.Render(cmd.Context(), a.Client(), f.State.RoleID, opening)
			if err != nil {
				return err
			}
			r.PreviewURL = sync.PreviewURL(a.Site, f.State.RoleID)
			if htmlPath != "" {
				if err := os.WriteFile(htmlPath, []byte(r.Rendered), 0o644); err != nil {
					return err
				}
			}
			if a.Out.JSON {
				return a.Out.JSONValue(r)
			}
			a.printRender(r, htmlPath)
			return nil
		},
	}
	c.Flags().BoolVar(&push, "push", false, "push the folder first so the render reflects the current files")
	c.Flags().IntVar(&opening, "opening", 0, "which opening to render: 0 is the main one, N the Nth alternate")
	c.Flags().StringVar(&htmlPath, "html", "", "also write the rendered text to this file")
	return c
}

func (a *App) printRender(r *sync.RenderReport, htmlPath string) {
	a.Out.Line("Opening %d of %d for %s (player: %s)", r.Opening.Index, r.Opening.Count, r.Names.Character, r.Names.Player)
	if r.AuthorAsset == nil {
		a.Out.Line("Display rules: none")
	} else {
		a.Out.Line("Display rules: %d (%d enabled), page mode %s, layer %s", r.AuthorAsset.Rules, r.AuthorAsset.Enabled, r.AuthorAsset.PageMode, r.AuthorAsset.MountLayer)
		for _, rule := range r.Rules {
			label := rule.ID
			if rule.Name != "" {
				label = rule.Name + " (" + rule.ID + ")"
			}
			if rule.Reason != "" {
				a.Out.Line("  %-12s %s: %s", rule.Status, label, rule.Reason)
			} else {
				a.Out.Line("  %-12s %s", rule.Status, label)
			}
		}
	}
	s := r.Report
	a.Out.Line("Result: %d chars (~%d tokens), %d script, %d style, %d inline handler, %d component, %d external URL",
		s.Chars, s.EstimatedTokens, s.Scripts, s.Styles, s.InlineHandlers, len(s.Components), len(s.ExternalURLs))
	for _, u := range s.Unsupported {
		a.Out.Line("  not provided: %s (%d, in %s): %s", u.API, u.Count, strings.Join(u.Where, ", "), u.Hint)
	}
	for _, w := range r.Warnings {
		a.Out.Line("Warning: %s", w)
	}
	if htmlPath != "" {
		a.Out.Line("Rendered text written to %s", htmlPath)
	} else {
		a.Out.Line("Rendered:")
		a.Out.Line("%s", r.Rendered)
	}
	a.Out.Line("Preview: %s", r.PreviewURL)
	a.Out.Note("%s", r.Capture.Recommended)
}

func (a *App) printReport(r *sync.Report) {
	a.Out.Line("Validation: %s (score %.1f)", strings.ToUpper(r.Status), r.Score)
	if len(r.Blockers) > 0 {
		a.Out.Line("Blockers:")
		for _, b := range r.Blockers {
			a.Out.Line("  - %s", b)
		}
	}
	if len(r.Warnings) > 0 {
		a.Out.Line("Warnings:")
		for _, w := range r.Warnings {
			a.Out.Line("  - %s", w)
		}
	}
	if len(r.SuggestedFixes) > 0 {
		a.Out.Line("Suggested fixes:")
		for _, s := range r.SuggestedFixes {
			a.Out.Line("  - %s", s)
		}
	}
	if tb := r.TokenBudget; tb != nil {
		a.Out.Line("Budget (~%d tokens):", tb.EstimatedTokens)
		row := func(label string, n int64, limitKey string) {
			if lim, ok := tb.Limits[limitKey]; ok {
				a.Out.Line("  %-20s %6d / %d", label, n, lim)
			} else {
				a.Out.Line("  %-20s %6d", label, n)
			}
		}
		row("summary", tb.RoleDescChars, "roleDescMaxChars")
		row("intro", tb.RoleReadmeChars, "roleReadmeMaxChars")
		row("definition", tb.RoleDetailDescChars, "roleDetailDescMaxChars")
		row("opening", tb.RoleWelcomeChars, "roleWelcomeMaxChars")
		row("output contract", tb.RoleOutputContractChars, "roleOutputContractMaxChars")
		row("custom instructions", tb.CustomInstructionsChars, "customInstructionsMaxChars")
		for _, g := range tb.Guidance {
			a.Out.Line("  note: %s", g)
		}
	}
}

func (a *App) cardPull() *cobra.Command {
	var opts sync.PullOptions
	c := &cobra.Command{
		Use:   "pull <roleId> [dir]",
		Short: "Write one of your cards to a folder",
		Long: `Reads one of your cards from the provider into a folder, including its latest
bound Lorebook (written to lorebook.json) and display rules, and records the
remote Lorebook version and per-entry digests in .hearthroom/state.json.

If the folder also keeps worldbook/*.md source files, pull updates lorebook.json
only and warns before you run lorebook build so pulled changes are not overwritten.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.RequireAuth(); err != nil {
				return err
			}
			roleID := args[0]
			dir := roleID
			if len(args) > 1 {
				dir = args[1]
			}
			res, err := sync.Pull(cmd.Context(), a.Client(), roleID, dir, opts)
			if err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(res)
			}
			a.Out.Line("Pulled %s into %s", res.RoleID, res.Dir)
			for _, f := range res.Files {
				a.Out.Line("  %s", f)
			}
			for _, d := range res.Downloaded {
				a.Out.Line("  %s (downloaded)", d)
			}
			for _, w := range res.Warnings {
				a.Out.Note("warning: %s", w)
			}
			return nil
		},
	}
	c.Flags().BoolVar(&opts.Download, "download", false, "download referenced media into assets/")
	c.Flags().BoolVar(&opts.Force, "force", false, "overwrite an existing card folder")
	return c
}

type mineOutput struct {
	HasNextPage bool `json:"hasNextPage"`
	Total       int  `json:"total"`
	RoleList    []struct {
		RoleID         string `json:"characterRoleId"`
		RoleName       string `json:"roleName"`
		RoleDesc       string `json:"roleDesc"`
		Visibility     string `json:"roleVisibility"`
		ReviewStatus   string `json:"reviewStatus"`
		CreationMethod string `json:"creationMethod"`
		Language       string `json:"language"`
		TalkNum        int64  `json:"talkNum"`
	} `json:"roleList"`
}

func (a *App) cardList() *cobra.Command {
	var q string
	var page, size int
	c := &cobra.Command{
		Use:   "list",
		Short: "List your cards on the provider",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.RequireAuth(); err != nil {
				return err
			}
			query := url.Values{"pageNum": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(size)}}
			if q != "" {
				query.Set("q", q)
			}
			var out mineOutput
			if err := a.Client().OpenGet(cmd.Context(), "/role/mine", query, &out); err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(out)
			}
			rows := make([][]string, 0, len(out.RoleList))
			for _, r := range out.RoleList {
				rows = append(rows, []string{r.RoleID, r.RoleName, r.Visibility, r.ReviewStatus, r.CreationMethod, r.Language, strconv.FormatInt(r.TalkNum, 10)})
			}
			a.Out.Table([]string{"ID", "NAME", "VISIBILITY", "REVIEW", "SOURCE", "LANG", "CHATS"}, rows)
			if out.HasNextPage {
				a.Out.Line("More: --page %d", page+1)
			}
			return nil
		},
	}
	c.Flags().StringVar(&q, "q", "", "filter by name")
	c.Flags().IntVar(&page, "page", 1, "page number")
	c.Flags().IntVar(&size, "limit", 50, "entries per page")
	return c
}

func changedSections(f *card.Folder) ([]string, error) {
	p, err := f.Build(sync.StoredURLs(f))
	if err != nil {
		return nil, err
	}
	imagesMatch := sync.ApplySavedCardImages(f, p.Card)
	digests := p.Digests()
	changed := []string{}
	for _, s := range card.Sections {
		if _, ok := digests[s]; !ok {
			continue
		}
		if (s == card.SectionCard && !imagesMatch) || f.State.LocalHashes[s] != sync.OwnedDigest(f, digests, s) {
			changed = append(changed, s)
		}
	}
	return changed, nil
}

func (a *App) cardStatus() *cobra.Command {
	return &cobra.Command{
		Use:   "status [dir]",
		Short: "Show what a folder is linked to and which sections changed",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := loadFolder(args)
			if err != nil {
				return err
			}
			changed, err := changedSections(f)
			if err != nil {
				return err
			}
			present, missing := f.AssetRefs()
			if a.Out.JSON {
				return a.Out.JSONValue(map[string]any{"state": f.State, "changedSections": changed, "assets": present, "missingAssets": missing, "local": sync.LocalCheck(f)})
			}
			if f.State.RoleID == "" {
				a.Out.Line("Not pushed yet.")
			} else {
				a.Out.Line("Linked to %s card %s on %s", f.State.Target, f.State.RoleID, f.State.API)
			}
			if len(changed) > 0 {
				a.Out.Line("Changed since last push: %s", strings.Join(changed, ", "))
			} else if f.State.RoleID != "" {
				a.Out.Line("No changes since last push.")
			}
			for _, m := range missing {
				a.Out.Line("Missing asset: %s", m)
			}
			for _, pr := range sync.LocalCheck(f) {
				a.Out.Line("Check: %s", pr)
			}
			return nil
		},
	}
}

func absPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// exists is a small helper used by import.
func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

var _ = fmt.Sprintf
