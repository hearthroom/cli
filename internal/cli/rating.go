package cli

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/auth"
	"github.com/hearthroom/cli/internal/card"
	"github.com/hearthroom/cli/internal/output"
	"github.com/hearthroom/cli/internal/tagcatalog"
)

// questionnaire is GET /v1/rating/questionnaire.
type questionnaire struct {
	Version  int    `json:"version"`
	Locale   string `json:"locale"`
	Intro    string `json:"intro"`
	PickRule string `json:"pickRule"`
	Ratings  []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"ratings"`
	Topics []ratingTopic `json:"topics"`
	Other  struct {
		Title   string         `json:"title"`
		Options []ratingOption `json:"options"`
	} `json:"other"`
}

type ratingTopic struct {
	ID      string         `json:"id"`
	Title   string         `json:"title"`
	Options []ratingOption `json:"options"`
}

type ratingOption struct {
	ID     string `json:"id"`
	Rating string `json:"rating"`
	Text   string `json:"text"`
}

// ratingResult is what the site computes from answers.
type ratingResult struct {
	Rating      string             `json:"rating"`
	Descriptors []string           `json:"descriptors"`
	Answers     card.RatingAnswers `json:"answers"`
}

// ratingLocales are the questionnaire's languages.
var ratingLocales = []string{"zh-Hant", "zh-Hans", "en", "ja", "ko"}

// defaultRatingLocale picks the questionnaire language from the environment
// (LC_ALL, LC_MESSAGES, LANG), then the card's language, then English.
func defaultRatingLocale(cardLanguage string) string {
	if l := envLocale(); l != "" {
		return l
	}
	for _, l := range ratingLocales {
		if l == cardLanguage {
			return l
		}
	}
	return "en"
}

// envLocale is the display language from LC_ALL, LC_MESSAGES or LANG, or "".
func envLocale() string {
	for _, k := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if l := localeFromEnv(os.Getenv(k)); l != "" {
			return l
		}
	}
	return ""
}

func localeFromEnv(v string) string {
	v = strings.ToLower(strings.SplitN(strings.SplitN(v, ".", 2)[0], "@", 2)[0])
	v = strings.ReplaceAll(v, "-", "_")
	switch {
	case v == "" || v == "c" || v == "posix":
		return ""
	case strings.HasPrefix(v, "zh_tw"), strings.HasPrefix(v, "zh_hk"), strings.HasPrefix(v, "zh_mo"), strings.HasPrefix(v, "zh_hant"):
		return "zh-Hant"
	case strings.HasPrefix(v, "zh"):
		return "zh-Hans"
	case strings.HasPrefix(v, "ja"):
		return "ja"
	case strings.HasPrefix(v, "ko"):
		return "ko"
	case strings.HasPrefix(v, "en"):
		return "en"
	}
	return ""
}

func (a *App) cardRate() *cobra.Command {
	var locale, answersPath string
	var questions bool
	c := &cobra.Command{
		Use:   "rate [dir]",
		Short: "Answer the content-rating questionnaire and write rating.json",
		Long: `Submitting a card for review needs a content rating. The questionnaire follows
Taiwan's game software rating (GSRR): pick which content types the card has, then
for each one the closest option that is not milder than the actual content, then
one question about anything else. The site computes the rating (G, P, PG12, PG15,
R) from the answers; the CLI only sends them.

In a terminal the command asks the questions. Without one, read the questionnaire
with --questions --json, write the answers as JSON and pass them with --answers
(a file, or - for stdin):

  {"version": 1, "topics": {"violence": "violence.bloody"}, "other": "other.none"}

topics lists only the content types the card has ({} for none); other is required.
The answers are checked by the site and written to rating.json in the folder,
which card submit sends with the card. rating.json never goes to the provider.
When the folder is linked to a card you own and you are signed in, the answers
are also saved as the website's rating draft for that card.

The questionnaire language is --locale, else LC_ALL / LC_MESSAGES / LANG, else
the card's language, else English. Rating is free and never submits the card.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			if locale != "" && !contains(ratingLocales, locale) {
				return output.Exitf(2, "--locale must be one of %s", strings.Join(ratingLocales, ", "))
			}
			var f *card.Folder
			if !questions || len(args) > 0 {
				var err error
				if f, err = loadFolder(args); err != nil {
					return err
				}
			}
			if locale == "" {
				lang := ""
				if f != nil {
					lang = f.Manifest.Language
				}
				locale = defaultRatingLocale(lang)
			}
			if questions {
				raw, err := a.fetchQuestionnaire(ctx, locale)
				if err != nil {
					return err
				}
				if a.Out.JSON {
					return a.Out.JSONValue(raw)
				}
				var q questionnaire
				if err := json.Unmarshal(raw, &q); err != nil {
					return err
				}
				a.printQuestionnaire(&q)
				return nil
			}

			var answers json.RawMessage
			switch {
			case answersPath != "":
				var err error
				if answers, err = a.readAnswers(answersPath); err != nil {
					return output.Exit(2, err)
				}
			case a.Interactive():
				raw, err := a.fetchQuestionnaire(ctx, locale)
				if err != nil {
					return err
				}
				var q questionnaire
				if err := json.Unmarshal(raw, &q); err != nil {
					return err
				}
				picked, err := a.askRating(&q, bufio.NewReader(a.In))
				if err != nil {
					return err
				}
				if answers, err = json.Marshal(picked); err != nil {
					return err
				}
			default:
				return output.Exitf(2, "no terminal to ask the questions in: run `hearthroom card rate --questions --json` to read the questionnaire, then `hearthroom card rate %s --answers <file|->` with the answers as JSON", dirArg(args))
			}

			var res ratingResult
			if err := a.Client().SitePost(ctx, "/rating/evaluate", answers, &res, false); err != nil {
				return ratingError(err, dirArg(args))
			}
			if err := card.WriteRating(f.Dir, &card.Rating{Answers: res.Answers, Rating: res.Rating, Descriptors: res.Descriptors}); err != nil {
				return err
			}
			file := filepath.Join(f.Dir, card.RatingFile)
			a.saveRatingDraft(cmd, f, res.Answers)
			if a.Out.JSON {
				return a.Out.JSONValue(map[string]any{"rating": res.Rating, "descriptors": orEmpty(res.Descriptors), "answers": res.Answers, "file": file})
			}
			if len(res.Descriptors) > 0 {
				a.Out.Line("Rating: %s (%s)", res.Rating, strings.Join(res.Descriptors, ", "))
			} else {
				a.Out.Line("Rating: %s", res.Rating)
			}
			a.Out.Line("Wrote %s. `hearthroom card submit %s` sends it with the card.", file, dirArg(args))
			return nil
		},
	}
	c.Flags().BoolVar(&questions, "questions", false, "print the questionnaire (with --json, as the site returns it) and exit")
	c.Flags().StringVar(&answersPath, "answers", "", "answers JSON file, or - for stdin, instead of asking")
	c.Flags().StringVar(&locale, "locale", "", "questionnaire language: "+strings.Join(ratingLocales, ", "))
	return c
}

// fetchQuestionnaire reads the site's questionnaire in one locale.
func (a *App) fetchQuestionnaire(ctx context.Context, locale string) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := a.Client().SiteGet(ctx, "/rating/questionnaire", url.Values{"locale": {locale}}, &raw, false); err != nil {
		return nil, err
	}
	var probe struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(raw, &probe) != nil || probe.Version == 0 {
		return nil, fmt.Errorf("%s did not return a rating questionnaire; the site may not support content ratings yet", a.Site)
	}
	return raw, nil
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// readAnswers reads answers JSON from a file or stdin. A rating.json (answers
// under "answers") is accepted too.
func (a *App) readAnswers(path string) (json.RawMessage, error) {
	var b []byte
	var err error
	if path == "-" {
		b, err = io.ReadAll(a.In)
	} else {
		b, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(b, &probe); err != nil {
		return nil, fmt.Errorf("--answers: not a JSON object: %w", err)
	}
	if inner, ok := probe["answers"]; ok {
		if _, versioned := probe["version"]; !versioned {
			return inner, nil
		}
	}
	return json.RawMessage(b), nil
}

// ratingError explains the site's answer errors in terms of what to run next.
func ratingError(err error, dir string) error {
	var ae *api.Error
	if errors.As(err, &ae) {
		switch ae.Code {
		case "rating_version_outdated", "rating_answers_invalid", "rating_required":
			return output.Exit(2, fmt.Errorf("%w: read the current questionnaire with `hearthroom card rate --questions --json` and answer again with `hearthroom card rate %s`", err, dir))
		}
	}
	return err
}

// saveRatingDraft keeps the answers as the website's draft for an owned card.
// rating.json is the source; a failure here is only reported.
func (a *App) saveRatingDraft(cmd *cobra.Command, f *card.Folder, answers card.RatingAnswers) {
	if f.State.Target != "owned" || f.State.RoleID == "" || !auth.HasCredential(a.Store, a.API) {
		return
	}
	if err := a.Client().SiteDo(cmd.Context(), "PUT", "/cards/"+url.PathEscape(f.State.RoleID)+"/rating-draft?lang="+defaultRatingLocale(""), answers, nil); err != nil {
		a.Out.Note("The website's rating draft was not saved (%v); rating.json is written and card submit sends it.", submitError(err, f.Dir))
		return
	}
	a.Out.Note("Saved as the website's rating draft for card %s.", f.State.RoleID)
}

func (a *App) printQuestionnaire(q *questionnaire) {
	a.Out.Line("%s", q.Intro)
	a.Out.Line("")
	a.Out.Line("%s", q.PickRule)
	names := make([]string, 0, len(q.Ratings))
	for _, r := range q.Ratings {
		names = append(names, r.ID+" "+r.Name)
	}
	a.Out.Line("Ratings, low to high: %s", strings.Join(names, " · "))
	for _, t := range q.Topics {
		a.Out.Line("")
		a.Out.Line("%s  (topic %s)", t.Title, t.ID)
		for _, o := range t.Options {
			a.Out.Line("  %-24s %-5s %s", o.ID, o.Rating, o.Text)
		}
	}
	a.Out.Line("")
	a.Out.Line("%s  (other, required)", q.Other.Title)
	for _, o := range q.Other.Options {
		a.Out.Line("  %-24s %-5s %s", o.ID, o.Rating, o.Text)
	}
	a.Out.Line("")
	a.Out.Line(`Answers (version %d): {"version": %d, "topics": {"<topic>": "<option id>"}, "other": "<option id>"}`, q.Version, q.Version)
	a.Out.Line("List only the topics the card has. Pass the file with `hearthroom card rate <dir> --answers <file>`.")
}

// askRating asks the three steps on stderr and reads numbers from in.
func (a *App) askRating(q *questionnaire, in *bufio.Reader) (card.RatingAnswers, error) {
	ans := card.RatingAnswers{Version: q.Version, Topics: map[string]string{}}
	say := func(format string, args ...any) { a.Out.Note(format, args...) }
	if q.Intro != "" {
		say("%s", q.Intro)
		say("")
	}
	say("Step 1. Content types: numbers separated by spaces, 0 for none.")
	for i, t := range q.Topics {
		say("  %d. %s", i+1, t.Title)
	}
	var picked []ratingTopic
	for picked == nil {
		line, err := readAnswer(in, "Topics: ", a)
		if err != nil {
			return ans, err
		}
		picked = parseTopics(line, q.Topics)
		if picked == nil {
			say("Enter numbers from 1 to %d, or 0 for none.", len(q.Topics))
		}
	}
	if len(picked) > 0 {
		say("")
		say("Step 2. %s", q.PickRule)
	}
	for _, t := range picked {
		o, err := a.askOption(in, t.Title, t.Options)
		if err != nil {
			return ans, err
		}
		ans.Topics[t.ID] = o.ID
	}
	say("")
	say("Step 3.")
	o, err := a.askOption(in, q.Other.Title, q.Other.Options)
	if err != nil {
		return ans, err
	}
	ans.Other = o.ID
	return ans, nil
}

func (a *App) askOption(in *bufio.Reader, title string, options []ratingOption) (ratingOption, error) {
	a.Out.Note("%s", title)
	for i, o := range options {
		a.Out.Note("  %d. %s", i+1, o.Text)
	}
	for {
		line, err := readAnswer(in, "Option: ", a)
		if err != nil {
			return ratingOption{}, err
		}
		if n, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && n >= 1 && n <= len(options) {
			return options[n-1], nil
		}
		a.Out.Note("Enter a number from 1 to %d.", len(options))
	}
}

func readAnswer(in *bufio.Reader, prompt string, a *App) (string, error) {
	fmt.Fprint(a.Out.Err, prompt)
	line, err := in.ReadString('\n')
	if err != nil && (line == "" || !errors.Is(err, io.EOF)) {
		if errors.Is(err, io.EOF) {
			return "", output.Exitf(2, "no answer given; to answer without a terminal use `hearthroom card rate --questions --json` and --answers")
		}
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// parseTopics reads "1 3" or "1,3" (or "0" for none); nil means invalid.
func parseTopics(line string, topics []ratingTopic) []ratingTopic {
	fields := strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == ',' || r == '，' || r == '、' })
	if len(fields) == 0 {
		return nil
	}
	if len(fields) == 1 && fields[0] == "0" {
		return []ratingTopic{}
	}
	seen := map[int]bool{}
	out := []ratingTopic{}
	for _, f := range fields {
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 || n > len(topics) {
			return nil
		}
		if !seen[n] {
			seen[n] = true
			out = append(out, topics[n-1])
		}
	}
	return out
}

func (a *App) cardSubmit() *cobra.Command {
	var fandom, updateNote string
	var majorUpdate bool
	c := &cobra.Command{
		Use:   "submit [dir]",
		Short: "Submit the linked card for review on the community site, with its content rating",
		Long: `Sends the card the folder is linked to, as last pushed, for review on the
community site, together with the answers in rating.json (see card rate).
Only a card you own can be submitted. A trial card cannot; to keep it first,
run "hearthroom card push --create". The new card defaults to unlisted:
anyone with its link can play the latest saved content before review.
Local edits that were not pushed are not part of the submission.
JSON includes submissionId and submissionStatus (initially pending); status is
the public listing status. A replay returns the submission's current status.
Use card review-status to check it later.

Review uses the last pushed version. The combined character count for the character definition and enabled always-on Lorebook entries must reach 3001; content in either section counts toward the minimum. Opening messages and example conversations do not count. Public publication also requires a name, a character definition, at least one opening (welcome.md, a nonempty file in openings/, prologue in card.json, or opening.html), a portrait cover in media.portrait or media.background, and at least one platform preset category or play-style tag in card.json tags (custom tags do not count; run "hearthroom tags --preset" to list valid display names). Push local changes before submitting.

Each submission carries an operation id kept in .hearthroom/state.json until
the site accepts it, so running submit again after a lost reply does not submit
twice. --fandom names the work the card is based on, if any.

The default is a silent update, with no update notification.

Leading and trailing whitespace is trimmed. A changelog needs at least 10 non-whitespace Unicode code points and no more than 500 code points in total; internal whitespace and line breaks count toward the total limit.

Each card can send one update notification every 3 days; silent updates remain available between notifications.

Notifications follow each recipient’s notification settings.

Submitting publishes the card once reviewers approve it and may use your weekly
listing quota. Run it only when the author asks.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			kind, note, err := submissionUpdate(majorUpdate, updateNote)
			if err != nil {
				return output.Exit(2, err)
			}
			f, err := loadFolder(args)
			if err != nil {
				return err
			}
			dir := dirArg(args)
			rating, err := card.ReadRating(f.Dir)
			if card.IsNotExist(err) {
				return output.Exitf(2, "no %s in %s: run `hearthroom card rate %s` first; review needs the content rating", card.RatingFile, dir, dir)
			}
			if err != nil {
				return output.Exit(2, fmt.Errorf("%w; run `hearthroom card rate %s` again", err, dir))
			}
			switch {
			case f.State.RoleID == "":
				return output.Exitf(2, "this folder is not linked to a card: `hearthroom card push --create %s` creates a card you own, unlisted by default; anyone with its link can play the latest saved content before review", dir)
			case f.State.Target != "owned":
				return output.Exitf(2, "this folder is linked to trial card %s, which cannot be submitted for review: `hearthroom card push --create %s` creates a card you own, unlisted by default; anyone with its link can play the latest saved content before review", f.State.RoleID, dir)
			}
			if !tagcatalog.HasPresetTag(f.Manifest.Tags) {
				return presetTagMissingLocalError(dir, f.Manifest.Language)
			}
			if f.State.Submission == nil && strings.TrimSpace(f.Manifest.Media.Portrait) == "" && strings.TrimSpace(f.Manifest.Media.Background) == "" {
				return output.Exitf(2, "Public cards need a portrait cover. Set media.portrait (or media.background) in card.json, push with `hearthroom card push %s`, then submit again.", dir)
			}
			if f.State.Submission == nil {
				if strings.TrimSpace(f.Manifest.Name) == "" || card.Body(f.Definition) == "" {
					return output.Exitf(2, "Public cards need a name in card.json and a character definition in definition.md. Complete them, push with `hearthroom card push %s`, then submit again.", dir)
				}
				if !hasSubmitOpening(f) {
					return output.Exitf(2, "Public cards need at least one opening. Add welcome.md, a nonempty alternate in openings/, prologue in card.json, or opening.html, then run `hearthroom card push %s` and submit again.", dir)
				}
			}
			if err := a.RequireAuth(); err != nil {
				return err
			}
			if changed := unpushedSections(f); len(changed) > 0 {
				a.Out.Note("Not pushed yet: %s. The review sees the card as last pushed; run `hearthroom card push %s` first to include them.", strings.Join(changed, ", "), dir)
			}

			fandom = strings.TrimSpace(fandom)
			// The digest covers the card as last pushed: the site answers a known
			// operation id with the version it already made, so a retry may reuse
			// the id only while the card is the one that id was first sent for.
			digestFields := map[string]any{"roleId": f.State.RoleID, "answers": rating.Answers, "fandom": fandom, "sections": f.State.Sections}
			legacyDigest := card.Digest(digestFields)
			digestFields["updateKind"], digestFields["updateNote"] = kind, note
			digest := card.Digest(digestFields)
			sub := f.State.Submission
			// Old clients did not record update metadata. Their pending default
			// submission is the same silent intent; keep its uncertain operation.
			if sub != nil && sub.RoleID == f.State.RoleID && kind == "minor" && sub.Digest == legacyDigest {
				sub.Digest = digest
				if err := f.SaveState(); err != nil {
					return err
				}
			}
			restart := sub == nil || sub.RoleID != f.State.RoleID || sub.Digest != digest
			if !restart {
				if restart, err = a.submissionClosed(cmd.Context(), sub); err != nil {
					return err
				}
			}
			if restart {
				if sub, err = a.newSubmission(cmd.Context(), f.State.RoleID, digest); err != nil {
					return err
				}
				f.State.Submission = sub
				if err := f.SaveState(); err != nil {
					return err
				}
			}
			body := map[string]any{"roleId": f.State.RoleID, "ratingAnswers": rating.Answers, "operationId": sub.OperationID, "updateKind": kind, "updateNote": note}
			if sub.ExpectedPolicyRevision != "" {
				body["expectedPolicyRevision"], body["expectedApprovalRevision"] = sub.ExpectedPolicyRevision, sub.ExpectedApprovalRevision
			}
			if fandom != "" {
				body["fandom"] = fandom
			}
			var raw json.RawMessage
			if err := a.Client().SiteDo(cmd.Context(), "POST", "/cards?lang="+defaultRatingLocale(""), body, &raw); err != nil {
				return submitError(err, dir)
			}
			f.State.Submission = nil
			if err := f.SaveState(); err != nil {
				return err
			}
			// Listing status and submission status are separate. An idempotent
			// replay may return a submission that reviewers have already decided.
			var out struct {
				Status           string `json:"status"`
				VersionID        string `json:"versionId"`
				SubmissionID     string `json:"submissionId"`
				SubmissionStatus string `json:"submissionStatus"`
				Notice           struct {
					Message string `json:"message"`
				} `json:"notice"`
			}
			_ = json.Unmarshal(raw, &out)
			if out.SubmissionStatus == "" {
				out.SubmissionStatus = "pending"
			} // Older community servers.
			// The repeated submission has to stay as the older CLI sent it, so approval still leaves
			// the card without a public access record.
			again := ""
			if sub.ExpectedPolicyRevision == "" {
				again = fmt.Sprintf("An older CLI version started this submission without the card's visibility, so approving it does not give the card a public access record. Run `hearthroom card submit %s` again to add one.", dir)
				if out.SubmissionStatus == "pending" {
					again = fmt.Sprintf("An older CLI version started this submission without the card's visibility, so approving it does not give the card a public access record. To add one, run `hearthroom card withdraw %s` and then `hearthroom card submit %s`, or submit again after the review.", dir, dir)
				}
			}
			if a.Out.JSON {
				reply := map[string]any{}
				if err := json.Unmarshal(raw, &reply); err != nil {
					return a.Out.JSONValue(raw)
				}
				reply["review"] = out.SubmissionStatus
				if again != "" {
					reply["next"] = again
				}
				return a.Out.JSONValue(reply)
			}
			if again != "" {
				defer a.Out.Note("%s", again)
			}
			statusText := out.SubmissionStatus
			if statusText == "pending" {
				statusText = "waiting for review"
			}
			a.Out.Line("Submitted card %s for review with rating %s: %s", f.State.RoleID, rating.Rating, statusText)
			if out.Notice.Message != "" {
				a.Out.Line("%s", out.Notice.Message)
			}
			if out.SubmissionID != "" {
				a.Out.Line("  submission: %s", out.SubmissionID)
			}
			if out.VersionID != "" {
				a.Out.Line("  version: %s", out.VersionID)
			}
			if out.Status == "approved" && out.SubmissionStatus == "pending" {
				a.Out.Line("  the listed version stays up until reviewers approve this one")
			}
			return nil
		},
	}
	c.Flags().StringVar(&fandom, "fandom", "", "the work the card is based on, if any")
	c.Flags().BoolVar(&majorUpdate, "notify", false, "Send an update notification to people who saved this card or follow its creator after the new version is approved and published; requires --update-note.")
	c.Flags().StringVar(&updateNote, "update-note", "", "Public changelog shown in the notification: at least 10 characters excluding whitespace, with a total limit of 500; requires --notify.")
	return c
}

// newSubmission starts a submission for the card's visibility as it is now. Without it the site
// still reviews and lists the card, but approval leaves it without a public access record.
func (a *App) newSubmission(ctx context.Context, roleID, digest string) (*card.Submission, error) {
	var current visibilityResult
	if err := a.Client().SiteDo(ctx, http.MethodGet, "/me/cards/"+url.PathEscape(roleID)+"/visibility", nil, &current); err != nil {
		return nil, fmt.Errorf("read the card's visibility before submitting: %w", err)
	}
	v := current.WorkVisibility
	if visibilityString(v, "syncState") != "complete" {
		return nil, output.Exitf(1, "the card's visibility is still changing and nothing was submitted; try again shortly")
	}
	id, err := newUUID()
	if err != nil {
		return nil, err
	}
	sub := &card.Submission{RoleID: roleID, OperationID: id, Digest: digest,
		ExpectedPolicyRevision: visibilityString(v, "policyRevision"), ExpectedApprovalRevision: visibilityString(v, "approvalRevision")}
	if sub.ExpectedPolicyRevision == "" || sub.ExpectedApprovalRevision == "" {
		return nil, errors.New("the site did not say which visibility the card has; nothing was submitted")
	}
	return sub, nil
}

// submissionClosed: the site never took this earlier submission, or gave it up, so repeating it
// cannot succeed and a new one cannot be a duplicate.
func (a *App) submissionClosed(ctx context.Context, sub *card.Submission) (bool, error) {
	var out struct {
		Operation struct {
			State string `json:"state"`
		} `json:"operation"`
	}
	err := a.Client().SiteDo(ctx, http.MethodGet, "/me/cards/"+url.PathEscape(sub.RoleID)+"/publication/operations/"+url.PathEscape(sub.OperationID), nil, &out)
	var remote *api.Error
	if errors.As(err, &remote) && remote.Status == http.StatusNotFound && remote.Code == "publication_operation_not_found" {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("check the earlier submission: %w", err)
	}
	return out.Operation.State == "conflict", nil
}

// submissionUpdate normalizes the metadata before both validation and operation
// hashing, so retries of equivalent text keep their original operation identity.
func submissionUpdate(major bool, note string) (string, string, error) {
	note = strings.ReplaceAll(strings.ReplaceAll(note, "\r\n", "\n"), "\r", "\n")
	note = strings.TrimFunc(note, unicode.IsSpace)
	if !major {
		if note != "" {
			return "", "", errors.New("A changelog requires Update and notify. Add --notify or remove --update-note before submitting.")
		}
		return "minor", "", nil
	}
	if note == "" {
		return "", "", errors.New("An update notification needs a changelog. Use --update-note to describe what changed.")
	}
	nonWhitespace := 0
	for _, r := range note {
		if !unicode.IsSpace(r) {
			nonWhitespace++
		}
	}
	if nonWhitespace < 10 {
		return "", "", errors.New("Add details about what is new or changed to reach 10 characters, excluding whitespace.")
	}
	if utf8.RuneCountInString(note) > 500 {
		return "", "", errors.New("Shorten the changelog to 500 characters or fewer before submitting.")
	}
	return "major", note, nil
}

// Submission uses the last pushed version, so the local warning is best-effort.
func unpushedSections(f *card.Folder) []string {
	changed, _ := changedSections(f)
	return changed
}

// presetTagMissingLocalError explains how to add a required preset category tag before submitting.
func presetTagMissingLocalError(dir, language string) error {
	manifestPath := dir + "/" + card.ManifestFile
	if dir == "." {
		manifestPath = card.ManifestFile
	}
	tagCmd := "hearthroom tags --preset"
	if lang := strings.TrimSpace(language); card.CheckLanguage(lang) == nil {
		tagCmd += " --lang " + lang
	}
	return output.Exitf(2, "no preset category or play-style tag in %s: public publication requires at least one platform preset tag in `tags` (custom tags do not count). Run `%s` to list valid tag names, add at least one display name (not its key) to `tags` in card.json, run `hearthroom card push %s`, then submit again", manifestPath, tagCmd, dir)
}

func hasSubmitOpening(f *card.Folder) bool {
	if card.Body(f.Welcome) != "" || f.HasOpeningPage() {
		return true
	}
	for _, opening := range f.Alternates {
		if card.Body(opening.Text) != "" {
			return true
		}
	}
	for _, choice := range f.Manifest.Prologue {
		if strings.TrimSpace(choice) != "" {
			return true
		}
	}
	return false
}

func reviewSubmissionNotSent(locale string) string {
	switch locale {
	case "zh-Hant":
		return "這次沒有送出，請重新送審。"
	case "zh-Hans":
		return "这次没有送出，请重新提交审核。"
	case "ja":
		return "審査に提出できませんでした。もう一度提出してください。"
	case "ko":
		return "심사 요청을 보내지 못했어요. 다시 제출해 주세요."
	default:
		return "Your card wasn't submitted. Please submit it for review again."
	}
}

func submitError(err error, dir string) error {
	var ae *api.Error
	if !errors.As(err, &ae) {
		return err
	}
	switch ae.Code {
	case "rating_r18_locked":
		var response struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(ae.Envelope, &response) != nil || response.Message == "" {
			response.Message = "You can’t lower the rating once it’s set to 18+."
		}
		return output.Exit(2, hintError{response.Message, err})
	case "visibility_sync_pending":
		var response struct {
			Reason string `json:"reason"`
		}
		if ae.Status == 503 && json.Unmarshal(ae.Envelope, &response) == nil && response.Reason == "submission_not_sent" {
			return hintError{reviewSubmissionNotSent(envLocale()), err}
		}
	case "rating_required", "rating_version_outdated", "rating_answers_invalid":
		return ratingError(err, dir)
	case "visibility_operation_conflict":
		return output.Exit(1, fmt.Errorf("%w: the card changed while it was being submitted; run `hearthroom card submit %s` again", err, dir))
	case "visibility_restricted":
		var detail struct {
			Hint string `json:"hint"`
		}
		raw, _ := json.Marshal(ae.Detail)
		if json.Unmarshal(raw, &detail) == nil && detail.Hint != "" {
			return output.Exit(2, hintError{detail.Hint, err})
		}
	case "submission_pending":
		return output.Exit(2, fmt.Errorf("%w: the card is already waiting for review", err))
	case "weekly_quota_exceeded":
		return output.Exit(2, fmt.Errorf("%w: this week's listing quota is used up", err))
	case "publication_use_original":
		return output.Exit(2, fmt.Errorf("%w: this card is a copy of one already listed; submit the original card instead", err))
	case "cover_required":
		return output.Exit(2, fmt.Errorf("%w: the last pushed version needs a portrait cover. Set media.portrait (or media.background) in card.json, push with `hearthroom card push %s`, then submit again", err, dir))
	case "publication_fields_required":
		return output.Exit(2, fmt.Errorf("%w: the last pushed version needs a name, preset category, character definition and at least one opening. Complete the missing fields, push with `hearthroom card push %s`, then submit again", err, dir))
	case "preset_tag_required":
		return output.Exit(2, fmt.Errorf("%w: the last pushed version has no platform preset category or play-style tag in card.json `tags` (custom tags do not count). Run `hearthroom tags --preset` to list valid tag names, add at least one display name (not its key) to `tags` in card.json, push with `hearthroom card push %s`, then submit again", err, dir))
	case "review_length_insufficient":
		var detail struct {
			ReviewLength struct {
				Persona           int `json:"persona"`
				ConstantWorldbook int `json:"constantWorldbook"`
				Total             int `json:"total"`
				Required          int `json:"required"`
				Remaining         int `json:"remaining"`
			} `json:"reviewLength"`
		}
		raw, _ := json.Marshal(ae.Detail)
		if json.Unmarshal(raw, &detail) == nil && detail.ReviewLength.Required > 0 && detail.ReviewLength.Remaining > 0 {
			n := detail.ReviewLength
			return output.Exit(2, fmt.Errorf("%w: Counted characters: character definition %d, enabled always-on Lorebook entries %d, total %d. The submission minimum is %d; add %d more in either section, push your changes, then submit again.", err, n.Persona, n.ConstantWorldbook, n.Total, n.Required, n.Remaining))
		}
		return output.Exit(2, err)
	}
	return err
}

// newUUID returns a random (version 4) UUID.
func newUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
