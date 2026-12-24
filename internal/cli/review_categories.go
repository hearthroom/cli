package cli

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/output"
)

type reviewCategory struct {
	tab, subject, description, standard, showHelp string
}

type reviewSelection struct {
	ManualReview *struct{} `json:"manualReview"`
	Submission   struct {
		Reopen      bool   `json:"reopen"`
		Type        string `json:"type"`
		Kind        string `json:"kind"`
		Status      string `json:"status"`
		Decided     bool   `json:"decided"`
		StampedByMe bool   `json:"stampedByMe"`
		Event       *struct {
			ID string `json:"id"`
		} `json:"event"`
	} `json:"submission"`
}

func (s reviewSelection) checkCategory(tab string) error {
	switch {
	case s.ManualReview != nil && tab != "manual":
		return output.Exitf(2, "This submission is in manual review. Use review manual.")
	case s.ManualReview == nil && tab == "manual":
		return output.Exitf(2, "This submission has no active manual handover.")
	case s.Submission.Event != nil && tab != "manual" && tab != "entries":
		return output.Exitf(2, "This submission is in event review. Use review entries.")
	case tab == "entries" && (s.Submission.Event == nil || s.Submission.Event.ID == ""):
		return output.Exitf(2, "The server did not identify an event for this submission.")
	case tab == "updates" && (s.Submission.Type == "first" || s.Submission.Type == "resubmit" && s.Submission.Kind == "first"):
		return output.Exitf(2, "This submission is awaiting first approval. Use review new.")
	}
	return nil
}

var reviewerCategories = []reviewCategory{
	{
		tab: "new", subject: "new card", description: "Review first submissions with a signed-in reviewer account",
		standard: "Apply the new-card review standards. For a resubmission, check the previous rejection reasons.",
		showHelp: "Includes the submission type and the previous rejection, when available.",
	},
	{
		tab: "updates", subject: "update submission", description: "Review the Updates queue with a signed-in reviewer account",
		standard: "Review what changed against the baseline version. Check whether the baseline was approved or rejected.",
		showHelp: "Includes the diff state, baseline kind, summary, and changed content when available. The card field includes the pending update kind and changelog when provided by the server.",
	},
	{
		tab: "manual", subject: "manual review submission", description: "Review submissions handed over for manual review",
		standard: "Independently verify the handover concerns before making a decision.",
		showHelp: "Includes the reviewer handover record and reason when available.",
	},
	{
		tab: "entries", subject: "event submission", description: "Review contest and event submissions",
		standard: "Apply both the new-card review standards and the requirements for this contest or event.",
		showHelp: "Includes the event title and, when available, the localized introduction in submission.event and the event rules source.",
	},
}

func (a *App) reviewerCategory(category reviewCategory) *cobra.Command {
	lane := ""
	queuePath := "/review/queue?tab=" + category.tab
	long := category.description + ". " + category.standard + " Claim a submission, review it, then use the returned generation to approve or reject it."
	if category.tab == "new" {
		lane = "?lane=new"
		long += " Use originality to see text it shares with other authors' cards, and handover to send it to the manual review queue."
	}
	cmd := &cobra.Command{Use: category.tab, Short: category.description, Long: long}
	queue := &cobra.Command{
		Use:   "queue",
		Short: "List pending submissions in the " + category.tab + " review queue",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if category.tab == "new" {
				return a.reviewerNewQueue(cmd, queuePath)
			}
			return a.reviewerCall(cmd, http.MethodGet, queuePath, nil)
		},
	}
	claim := &cobra.Command{
		Use:   "claim <submissionId>",
		Short: "Claim a " + category.subject + " and return its generation",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.reviewerCall(cmd, http.MethodPost, reviewerSubmissionPath(args[0], "claim")+lane, nil)
		},
	}
	show := &cobra.Command{
		Use:   "show <submissionId>",
		Short: "Read a claimed " + category.subject,
		Long:  "Read a claimed " + category.subject + ". " + category.standard + " " + category.showHelp,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.reviewerShow(cmd, args[0], lane, category)
		},
	}
	cmd.AddCommand(queue, claim, show, a.reviewerDecision("approve", category, lane), a.reviewerDecision("reject", category, lane))
	if category.tab == "new" {
		cmd.AddCommand(a.reviewNewOriginality(), a.reviewNewHandover())
	}
	return cmd
}

func (a *App) reviewerNewQueue(cmd *cobra.Command, path string) error {
	if err := a.RequireAuth(); err != nil {
		return err
	}
	var response map[string]json.RawMessage
	if err := a.Client().SiteDo(cmd.Context(), http.MethodGet, path, nil, &response); err != nil {
		return withErrorField(err)
	}
	if raw, ok := response["items"]; ok {
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return err
		}
		// The website tab excludes event entries before applying its limit.
		// Flip decisions belong to their existing workflow, outside lane=new.
		ordinary := items[:0]
		for _, item := range items {
			var classified struct {
				Flip *struct{} `json:"flip"`
			}
			if err := json.Unmarshal(item, &classified); err != nil {
				return err
			}
			if classified.Flip == nil {
				ordinary = append(ordinary, item)
			}
		}
		response["items"], _ = json.Marshal(ordinary)
	}
	return a.Out.JSONValue(response)
}

func (a *App) reviewerShow(cmd *cobra.Command, id, lane string, category reviewCategory) error {
	if err := a.RequireAuth(); err != nil {
		return err
	}

	// Keep the existing response keys at the top level for scripts.
	var response map[string]json.RawMessage
	if err := a.Client().SiteDo(cmd.Context(), http.MethodGet, reviewerSubmissionPath(id, "detail")+lane, nil, &response); err != nil {
		return withErrorField(err)
	}
	if response == nil {
		return output.Exitf(1, "The server returned no review detail.")
	}

	var selection reviewSelection
	if raw := response["submission"]; raw != nil {
		if err := json.Unmarshal(raw, &selection.Submission); err != nil {
			return err
		}
	}
	if raw := response["manualReview"]; raw != nil {
		if err := json.Unmarshal(raw, &selection.ManualReview); err != nil {
			return err
		}
	}
	if err := selection.checkCategory(category.tab); err != nil {
		return err
	}
	switch category.tab {
	case "updates":
		var diff struct {
			State    string `json:"state"`
			BaseKind string `json:"baseKind,omitempty"`
			Diff     struct {
				Summary   json.RawMessage `json:"summary"`
				Fields    json.RawMessage `json:"fields"`
				Worldbook json.RawMessage `json:"worldbook"`
				Rules     json.RawMessage `json:"rules"`
			} `json:"diff"`
		}
		var diffError string
		if err := a.Client().SiteDo(cmd.Context(), http.MethodGet, reviewerSubmissionPath(id, "diff"), nil, &diff); err != nil {
			var apiErr *api.Error
			if !errors.As(err, &apiErr) || apiErr.Status != http.StatusForbidden || apiErr.Code != "age_verification_required" {
				return withErrorField(err)
			}
			// The current version can be readable even if the comparison
			// baseline requires age verification.
			diff.State, diffError = "unavailable", apiErr.Code
		}
		response["diff"], _ = json.Marshal(struct {
			State     string          `json:"state"`
			Error     string          `json:"error,omitempty"`
			BaseKind  string          `json:"baseKind,omitempty"`
			Summary   json.RawMessage `json:"summary,omitempty"`
			Fields    json.RawMessage `json:"fields,omitempty"`
			Worldbook json.RawMessage `json:"worldbook,omitempty"`
			Rules     json.RawMessage `json:"rules,omitempty"`
		}{diff.State, diffError, diff.BaseKind, diff.Diff.Summary, diff.Diff.Fields, diff.Diff.Worldbook, diff.Diff.Rules})
	case "entries":
		if err := a.addEventReviewReference(cmd, response, selection.Submission.Event.ID); err != nil {
			return err
		}
	}

	header, _ := json.Marshal(struct {
		Category string `json:"reviewCategory"`
		Standard string `json:"reviewStandard"`
	}{category.tab, category.standard})
	detail, err := json.Marshal(response)
	if err != nil {
		return err
	}
	result := header[:len(header)-1]
	if len(response) > 0 {
		result = append(result, ',')
	}
	result = append(result, detail[1:]...)
	return a.Out.JSONValue(json.RawMessage(result))
}

func (a *App) addEventReviewReference(cmd *cobra.Command, response map[string]json.RawMessage, eventID string) error {
	id := url.PathEscape(eventID)
	var data struct {
		Event struct {
			Intro json.RawMessage `json:"intro"`
		} `json:"event"`
	}
	if err := a.Client().SiteDo(cmd.Context(), http.MethodGet, "/review/card-events/"+id, nil, &data); err != nil {
		return withErrorField(err)
	}
	response["eventRules"], _ = json.Marshal(struct {
		Intro  json.RawMessage `json:"intro,omitempty"`
		Source string          `json:"source"`
	}{data.Event.Intro, strings.TrimRight(a.Site, "/") + "/review/events/" + id})
	return nil
}
