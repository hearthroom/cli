package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"unicode/utf16"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/output"
)

// originalityOverlapBudget is how much overlapping text all sources share, as
// in the automated reviewer's report.
const originalityOverlapBudget = 4000

// reviewPageOriginality is the review page's report. It gives overlaps as
// UTF-16 offsets into the submission's setting, not as text.
type reviewPageOriginality struct {
	Available     bool            `json:"available"`
	Similarity    json.RawMessage `json:"similarity"`
	Units         json.RawMessage `json:"units"`
	ComparedCards json.RawMessage `json:"comparedCards"`
	Sources       []struct {
		CardID      json.RawMessage `json:"cardId"`
		Name        json.RawMessage `json:"name"`
		Status      json.RawMessage `json:"status"`
		Earlier     json.RawMessage `json:"earlier"`
		FirstSeenAt json.RawMessage `json:"firstSeenAt"`
		Similarity  json.RawMessage `json:"similarity"`
		Segments    [][2]int        `json:"segments"`
	} `json:"sources"`
}

type quotedOriginality struct {
	Available     bool                      `json:"available"`
	Similarity    json.RawMessage           `json:"similarity"`
	Units         json.RawMessage           `json:"units"`
	ComparedCards json.RawMessage           `json:"comparedCards"`
	Sources       []quotedOriginalitySource `json:"sources"`
}

type quotedOriginalitySource struct {
	CardID       json.RawMessage `json:"cardId"`
	Name         json.RawMessage `json:"name"`
	Status       json.RawMessage `json:"status"`
	Earlier      json.RawMessage `json:"earlier"`
	FirstSeenAt  json.RawMessage `json:"firstSeenAt"`
	Similarity   json.RawMessage `json:"similarity"`
	OverlapChars int             `json:"overlapChars"`
	Overlap      []string        `json:"overlap"`
	Clipped      bool            `json:"clipped"`
}

func (a *App) reviewNewOriginality() *cobra.Command {
	return &cobra.Command{
		Use:   "originality <submissionId>",
		Short: "List other authors' cards whose setting overlaps a claimed new card, with the overlapping text",
		Long: `Lists the cards by other authors whose character setting overlaps this
submission's setting: overall similarity, then for each similar card its card
number, name, similarity (0 to 1), whether it entered review earlier, its status
(approved, pending or removed) and the overlapping passages quoted from this
submission (at most 4,000 characters in all; overlapChars is the full length).

Claim the submission first. Submissions claimed from the updates, manual and
entries queues work too. The output has the same fields as review originality,
which is for the automated reviewer. available is false when the setting is too
short to compare (too_short) or was not kept (no_snapshot). The author's own
cards are not listed.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.printNewOriginality(cmd, args[0])
		},
	}
}

func (a *App) printNewOriginality(cmd *cobra.Command, id string) error {
	if err := a.RequireAuth(); err != nil {
		return err
	}
	var raw json.RawMessage
	if err := a.Client().SiteDo(cmd.Context(), http.MethodGet, reviewerSubmissionPath(id, "originality"), nil, &raw); err != nil {
		return withErrorField(err)
	}
	var report reviewPageOriginality
	if err := json.Unmarshal(raw, &report); err != nil {
		return err
	}
	if !report.Available {
		return a.Out.JSONValue(raw)
	}

	var setting []uint16
	if len(report.Sources) > 0 {
		var response struct {
			Detail struct {
				Document struct {
					Setting string `json:"roleDetailDesc"`
				} `json:"document"`
			} `json:"detail"`
		}
		// No lane=new: the report is not limited to new cards either.
		if err := a.Client().SiteDo(cmd.Context(), http.MethodGet, reviewerSubmissionPath(id, "detail"), nil, &response); err != nil {
			return withErrorField(err)
		}
		setting = utf16.Encode([]rune(response.Detail.Document.Setting))
	}

	quoted := quotedOriginality{
		Available: true, Similarity: report.Similarity, Units: report.Units, ComparedCards: report.ComparedCards,
		Sources: []quotedOriginalitySource{},
	}
	for _, source := range report.Sources {
		overlap, total, ok := quoteOverlap(setting, source.Segments, originalityOverlapBudget/len(report.Sources))
		if !ok {
			return output.Exitf(1, "The overlapping passages do not match the setting this submission returned. Check them on the review page on the website.")
		}
		quoted.Sources = append(quoted.Sources, quotedOriginalitySource{
			CardID: source.CardID, Name: source.Name, Status: source.Status, Earlier: source.Earlier,
			FirstSeenAt: source.FirstSeenAt, Similarity: source.Similarity,
			OverlapChars: total, Overlap: overlap, Clipped: total > originalityOverlapBudget/len(report.Sources),
		})
	}
	return a.Out.JSONValue(quoted)
}

// quoteOverlap returns the passages at segments, up to limit UTF-16 units, and
// their full length. ok is false when a segment is outside the setting.
func quoteOverlap(setting []uint16, segments [][2]int, limit int) (overlap []string, total int, ok bool) {
	overlap = []string{}
	for _, segment := range segments {
		start, end := segment[0], segment[1]
		if start < 0 || end < start || end > len(setting) {
			return nil, 0, false
		}
		if left := limit - total; left > 0 {
			overlap = append(overlap, string(utf16.Decode(setting[start:min(end, start+left)])))
		}
		total += end - start
	}
	return overlap, total, true
}

// agentOnlyAdvice tells a signed-in reviewer what to use instead of each
// command that only the automated reviewer's key may run.
var agentOnlyAdvice = map[string]string{
	"queue":        "Signed-in reviewers use `hearthroom review new queue`, or review updates queue, review manual queue or review entries queue.",
	"show":         "Signed-in reviewers claim the submission with `hearthroom review new claim <submissionId>`, then read it with `hearthroom review new show <submissionId>`. Use review updates, review manual or review entries for those queues.",
	"originality":  "Signed-in reviewers use `hearthroom review new originality <submissionId>` after claiming the submission.",
	"author":       "Signed-in reviewers use `hearthroom review new show <submissionId>` after claiming the submission; authorProfile describes the author. Use review updates, review manual or review entries for those queues.",
	"author-cards": "There is no command for signed-in reviewers. The review page on the website lists the author's other cards.",
	"card":         "Signed-in reviewers use `hearthroom card view <cardNumber>` for the card's public information, or open the card on the website.",
	"author-note":  "The note belongs to the automated reviewer, and there is no command for signed-in reviewers. Mark the author on the review page on the website.",
	"suggest":      "Signed-in reviewers decide a claimed submission with `hearthroom review new approve` or `hearthroom review new reject`. Use review updates, review manual or review entries for those queues.",
	"tag":          "The flags belong to the automated reviewer's suggestion, and there is no command for signed-in reviewers.",
}

// agentOnlyHint adds that advice when the server refuses a signed-in reviewer
// on a command of the automated reviewer. The server error stays in the chain.
func agentOnlyHint(cmd *cobra.Command, err error) error {
	var remote *api.Error
	if !errors.As(err, &remote) || remote.Status != http.StatusForbidden || remote.Code != "review_agent_only" {
		return err
	}
	return fmt.Errorf("%w. This command is for the automated reviewer. %s", err, agentOnlyAdvice[cmd.Name()])
}
