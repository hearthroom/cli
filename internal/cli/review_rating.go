package cli

import (
	"net/http"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/hearthroom/cli/internal/output"
	"github.com/spf13/cobra"
)

var contentRatings = []string{"G", "P", "PG12", "PG15", "R"}

// maxRatingReason is the site's limit, counted in UTF-16 units as it does.
const maxRatingReason = 500

// ratingChange is what the reviewer sees before and after changing a rating.
type ratingChange struct {
	CardNumber  string  `json:"cardNumber"`
	Name        string  `json:"name"`
	From        *string `json:"from"`
	To          string  `json:"to"`
	Floor       *string `json:"floor"` // the lowest rating the author can submit
	Allowed     bool    `json:"allowed"`
	Changed     bool    `json:"changed"`
	OperationID string  `json:"operationId,omitempty"`
	Next        string  `json:"next,omitempty"`
}

func (a *App) reviewRating() *cobra.Command {
	var set, reason, operationID string
	var yes bool
	c := &cobra.Command{
		Use:   "rating <cardNumber> --set <rating> --reason <text>",
		Short: "Correct a card's content rating (for reviewers)",
		Long: `For reviewers. Corrects a card's content rating: G, P, PG12, PG15 or R.

Without --yes this only shows the card's name, its rating now and the new one;
"allowed" is false when your account cannot change this card. Check them, then
run the same command again with --yes. The new rating also becomes the lowest
one the author can submit for this card. The author of a published card is
notified and reads your --reason. The site records the change and decides
whether your account may make it.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !reviewCardNumberPattern.MatchString(args[0]) {
				return output.Exitf(2, "card number must be digits, e.g. 100123")
			}
			to, note := strings.ToUpper(strings.TrimSpace(set)), strings.TrimSpace(reason)
			if !slices.Contains(contentRatings, to) {
				return output.Exitf(2, "--set must be one of %s", strings.Join(contentRatings, ", "))
			}
			if note == "" {
				return output.Exitf(2, "--reason must not be blank")
			}
			if len(utf16.Encode([]rune(note))) > maxRatingReason {
				return output.Exitf(2, "--reason must be at most %d characters", maxRatingReason)
			}
			if operationID != "" && !validReviewOperationID(operationID) {
				return output.Exitf(2, "--operation-id must be a UUID")
			}
			if err := a.RequireAuth(); err != nil {
				return err
			}
			path := "/moderation/cards/" + args[0]
			var view struct {
				Card struct {
					Name    string  `json:"name"`
					Rating  *string `json:"rating"`
					Floor   *string `json:"ratingFloor"`
					Allowed bool    `json:"canCorrectRating"`
				} `json:"card"`
			}
			if err := a.Client().SiteDo(cmd.Context(), http.MethodGet, path, nil, &view); err != nil {
				return withErrorField(err)
			}
			change := ratingChange{CardNumber: args[0], Name: view.Card.Name, From: view.Card.Rating, To: to, Floor: view.Card.Floor, Allowed: view.Card.Allowed}
			if !yes {
				change.Next = "Nothing was changed. Run again with --yes to change the rating."
				return a.Out.JSONValue(change)
			}
			if operationID == "" {
				var err error
				if operationID, err = newUUID(); err != nil {
					return err
				}
			}
			body := map[string]string{"rating": to, "reason": note, "operationId": operationID}
			var done struct {
				Before struct {
					Rating *string `json:"rating"`
				} `json:"before"`
				Rating string  `json:"rating"`
				Floor  *string `json:"floor"`
			}
			if err := a.Client().SiteDo(cmd.Context(), http.MethodPost, path+"/rating", body, &done); err != nil {
				return withErrorField(err)
			}
			// The site's answer, not the read above: a retry reports the original change.
			change.From, change.To, change.Floor = done.Before.Rating, done.Rating, done.Floor
			change.Changed, change.OperationID = true, operationID
			return a.Out.JSONValue(change)
		},
	}
	c.Flags().StringVar(&set, "set", "", "new rating: "+strings.Join(contentRatings, ", "))
	c.Flags().StringVar(&reason, "reason", "", "why the rating is wrong; the author of a published card reads it")
	c.Flags().StringVar(&operationID, "operation-id", "", "stable UUID to reuse when retrying this request")
	c.Flags().BoolVar(&yes, "yes", false, "change the rating now")
	_ = c.MarkFlagRequired("set")
	_ = c.MarkFlagRequired("reason")
	return c
}
