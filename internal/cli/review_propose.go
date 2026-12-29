package cli

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/output"
	"github.com/spf13/cobra"
)

const proposalImpact = "A proposal takes effect only after another reviewer approves it."

// Keep the sealed edition, artwork, identities and existing notes out of output.
type cardProposal struct {
	ID            string `json:"id"`
	CardID        int64  `json:"cardId"`
	Action        string `json:"action"`
	Status        string `json:"status"`
	Version       string `json:"version"`
	ExpectedEpoch *int64 `json:"expectedEpoch"`
}

func (a *App) reviewPropose() *cobra.Command {
	var w complaintWrite
	var action, reason, authorNote, expectedVersion string
	var expectedEpoch int64
	c := &cobra.Command{
		Use:   "propose <cardNumber> --action make_private --reason <text>",
		Short: "Propose making a card private without a complaint (preview unless --yes)",
		Long: `Propose making a card private by card number. Only reviewers see --reason.
The author receives --author-note or the site's default message on approval.
A proposal takes effect only after another reviewer approves it.
Eligible existing players can continue playing. If a proposal is pending or
being applied, this command shows its status without submitting another one.
To confirm the edition you previewed, pass --expected-version and --expected-epoch
together. Without these flags, --yes targets the current edition.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			number := args[0]
			if err := complaintCard(number); err != nil {
				return err
			}
			if action != "make_private" {
				return output.Exitf(2, "--action must be make_private")
			}
			reason, authorNote = strings.TrimSpace(reason), strings.TrimSpace(authorNote)
			if reason == "" || utf8.RuneCountInString(reason) > 500 {
				return output.Exitf(2, "--reason must be 1 to 500 characters")
			}
			if utf8.RuneCountInString(authorNote) > 200 {
				return output.Exitf(2, "--author-note must be at most 200 characters")
			}
			pinned := cmd.Flags().Changed("expected-version")
			if pinned != cmd.Flags().Changed("expected-epoch") || (pinned && (strings.TrimSpace(expectedVersion) == "" || expectedEpoch < 0 || expectedEpoch > maxSafeRevision)) {
				return output.Exitf(2, "use --expected-version and --expected-epoch together with the values from the preview")
			}
			if err := a.RequireAuth(); err != nil {
				return err
			}
			ctx, client := cmd.Context(), a.Client()
			var mode struct {
				V2 bool `json:"moderationV2"`
			}
			if err := client.SiteDo(ctx, http.MethodGet, "/moderation/capabilities", nil, &mode); err != nil {
				return proposalError(err)
			}
			if !mode.V2 {
				return errors.New("proposals are unavailable in this site's moderation mode")
			}
			path := "/moderation/cards/" + number
			var history struct {
				Card struct {
					ID               string `json:"id"`
					Status           string `json:"status"`
					Version          string `json:"version"`
					Blocked          *bool  `json:"publicBlocked"`
					Deleted          bool   `json:"reviewerDeleted"`
					CanCorrectRating *bool  `json:"canCorrectRating"`
				} `json:"card"`
			}
			if err := client.SiteDo(ctx, http.MethodGet, path, nil, &history); err != nil {
				return proposalError(err)
			}
			card := history.Card
			if card.ID != number || card.Status == "" || card.Blocked == nil {
				return errors.New("could not verify the card's current state")
			}
			// On approved cards this field is false only for the author. The
			// detail and proposal routes independently enforce reviewer eligibility.
			if card.Status == "approved" && card.CanCorrectRating != nil && !*card.CanCorrectRating {
				return errProposeOwn
			}
			if card.Deleted {
				return errors.New("this card has already been deleted")
			}
			var view struct {
				CardID        int64         `json:"cardId"`
				Version       string        `json:"version"`
				ExpectedEpoch *int64        `json:"expectedEpoch"`
				Availability  string        `json:"availability"`
				Detail        *struct{}     `json:"detail"`
				Actions       []string      `json:"actions"`
				Proposal      *cardProposal `json:"proposal"`
			}
			if err := client.SiteDo(ctx, http.MethodGet, path+"/detail", nil, &view); err != nil {
				var e *api.Error
				if !errors.As(err, &e) || e.Status != http.StatusNotFound {
					return proposalError(err)
				}
				// An applying deletion hides the detail before the proposal closes.
				// Only allow status display on this path, never a new submission.
				linked, lookupErr := a.openCardProposal(cmd, number)
				if lookupErr != nil {
					return lookupErr
				}
				if linked == nil {
					return proposalError(err)
				}
				view.CardID, view.Proposal = linked.CardID, linked
			}
			if strconv.FormatInt(view.CardID, 10) != number {
				return errors.New("the site returned a different card")
			}
			public := card.Status == "approved" && !*card.Blocked
			if p := view.Proposal; p != nil {
				if p.CardID != view.CardID || p.ID == "" || (p.Status != "pending" && p.Status != "applying") || (p.Action != "make_private" && p.Action != "delete") {
					return errors.New("could not verify the open proposal for this card")
				}
				return a.Out.JSONValue(map[string]any{
					"cardNumber": number, "public": public, "submitted": false, "hasOpenProposal": true,
					"proposalId": p.ID, "action": p.Action, "status": p.Status, "impact": proposalImpact,
					"next": "This card already has an open proposal. No new proposal was submitted.",
				})
			}
			if card.Status == "unshared" {
				return errors.New("this card is already private")
			}
			if *card.Blocked {
				return errors.New("public access to this card is already blocked")
			}
			if (!public && card.Status != "unlisted") || view.Availability != "available" || view.Detail == nil || !slices.Contains(view.Actions, action) {
				return errors.New("making this card private is unavailable. Check the current edition and reviewer eligibility")
			}
			if strings.TrimSpace(view.Version) == "" || card.Version != view.Version {
				return errors.New("card version changed or unavailable. Preview again")
			}
			if view.ExpectedEpoch == nil || *view.ExpectedEpoch < 0 || *view.ExpectedEpoch > maxSafeRevision {
				return errors.New("missing or invalid card epoch. Preview again")
			}
			if pinned && (view.Version != expectedVersion || *view.ExpectedEpoch != expectedEpoch) {
				return errors.New("card version or visibility changed since the preview. Preview again")
			}
			op := w.operationID
			if op == "" {
				var err error
				if op, err = newUUID(); err != nil {
					return err
				}
			}
			if !w.yes {
				authorSees := "The author receives the site's default message on approval."
				if authorNote != "" {
					authorSees = "The author receives your author note on approval."
					if withoutImageLinks(authorNote) != authorNote {
						authorSees = "Image links are hidden only in this preview. On approval the author receives the original note, including links."
					}
				}
				return a.printComplaintResult(map[string]any{
					"cardNumber": number, "public": public, "hasOpenProposal": false, "action": action, "submitted": false,
					"reviewerReason": reason, "authorNote": authorNote, "authorSees": authorSees,
					"expectedVersion": view.Version, "expectedEpoch": *view.ExpectedEpoch, "operationId": op, "impact": proposalImpact,
					"next": "No changes were made. Run again with --yes, --operation-id, --expected-version and --expected-epoch using the values above.",
				})
			}
			body := map[string]any{"cardId": view.CardID, "action": action, "reason": reason, "authorNote": authorNote, "operationId": op, "expectedVersion": view.Version, "expectedEpoch": *view.ExpectedEpoch}
			var result cardProposal
			if err := client.SiteDo(ctx, http.MethodPost, "/moderation/proposals", body, &result); err != nil {
				return fmt.Errorf("%w (operation ID %s)", proposalError(err), op)
			}
			if result.CardID != view.CardID || result.ID == "" || result.Action != action || result.Version != view.Version || result.ExpectedEpoch == nil || *result.ExpectedEpoch != *view.ExpectedEpoch || result.Status == "" {
				return fmt.Errorf("could not confirm the proposal. Check the card before retrying (operation ID %s)", op)
			}
			return a.Out.JSONValue(map[string]any{"cardNumber": number, "submitted": true, "operationId": op, "proposalId": result.ID, "action": result.Action, "status": result.Status, "impact": proposalImpact})
		},
	}
	c.Flags().StringVar(&expectedVersion, "expected-version", "", "require the version from the preview")
	c.Flags().Int64Var(&expectedEpoch, "expected-epoch", 0, "require the visibility epoch from the preview")
	c.Flags().StringVar(&action, "action", "", "make_private only")
	c.Flags().StringVar(&reason, "reason", "", "reason visible only to reviewers (up to 500 characters)")
	c.Flags().StringVar(&authorNote, "author-note", "", "message for the author on approval (up to 200 characters)")
	_ = c.MarkFlagRequired("action")
	_ = c.MarkFlagRequired("reason")
	w.flags(c, "submit the proposal for another reviewer's approval")
	return c
}

// The site's search also matches titles, so a numeric query alone does not
// identify the proposal. Ignore other cards even on subsequent pages.
func (a *App) openCardProposal(cmd *cobra.Command, number string) (*cardProposal, error) {
	q := url.Values{"q": {number}}
	seen := map[string]bool{}
	for {
		var page struct {
			Items []cardProposal `json:"items"`
			Next  string         `json:"nextCursor"`
		}
		if err := a.Client().SiteDo(cmd.Context(), http.MethodGet, "/moderation/proposals?"+q.Encode(), nil, &page); err != nil {
			return nil, proposalError(err)
		}
		for _, p := range page.Items {
			if strconv.FormatInt(p.CardID, 10) == number {
				return &p, nil
			}
		}
		if page.Next == "" {
			return nil, nil
		}
		if seen[page.Next] {
			return nil, errors.New("could not verify open proposals")
		}
		seen[page.Next] = true
		q.Set("cursor", page.Next)
	}
}

var errProposeOwn = errors.New("you cannot propose making your own card private")

// Do not forward response bodies or detail fields from a sealed card.
func proposalError(err error) error {
	var e *api.Error
	if !errors.As(err, &e) {
		return err
	}
	switch e.Code {
	case "moderation_self_review":
		return errProposeOwn
	case "age_verification_required":
		return errors.New("verify your age before reviewing this card")
	case "region_unavailable":
		return errors.New("this card cannot be reviewed in your region")
	}
	switch e.Status {
	case 401:
		return errors.New("sign in again to review cards")
	case 403:
		return errors.New("this account does not have reviewer permission for this card")
	case 404:
		return errors.New("card or edition unavailable. Check the number and make sure this is not your own card")
	case 409:
		return errors.New("moderation conflict. Check the current proposal and operation ID before retrying")
	}
	return fmt.Errorf("moderation request failed (HTTP %d)", e.Status)
}
