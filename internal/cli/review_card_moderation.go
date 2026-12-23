package cli

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/hearthroom/cli/internal/output"
	"github.com/spf13/cobra"
)

var reviewOperationIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

func validReviewOperationID(id string) bool {
	return reviewOperationIDPattern.MatchString(id) && id != "00000000-0000-0000-0000-000000000000"
}

func (a *App) reviewCardRemoval(action string) *cobra.Command {
	var operationID, reason string
	cmd := &cobra.Command{
		Use:   action + " <cardNumber>",
		Short: "Restore a card from reviewer deletion before it expires",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !reviewCardNumberPattern.MatchString(args[0]) {
				return output.Exitf(2, "card number must be digits, e.g. 100123")
			}
			body := make(map[string]string)
			if action == "delete" {
				note := strings.TrimSpace(reason)
				if note == "" {
					return output.Exitf(2, "--reason must not be blank")
				}
				body["reason"] = note
			}
			op := operationID
			if op == "" {
				var err error
				op, err = newUUID()
				if err != nil {
					return err
				}
			}
			if !validReviewOperationID(op) {
				return output.Exitf(2, "--operation-id must be a UUID")
			}
			body["operationId"] = op
			return a.reviewerCall(cmd, http.MethodPost, "/review/cards/"+args[0]+"/"+action, body)
		},
	}
	cmd.Flags().StringVar(&operationID, "operation-id", "", "stable UUID to reuse when retrying this request")
	if action == "delete" {
		cmd.Short = "Hide a card from authors and players with a 30-day restore period"
		cmd.Flags().StringVar(&reason, "reason", "", "required audit reason, also sent to the author")
		_ = cmd.MarkFlagRequired("reason")
	}
	return cmd
}

func (a *App) reviewDeletedCards() *cobra.Command {
	deleted := &cobra.Command{Use: "deleted", Short: "Manage the list of cards hidden by reviewers"}
	var after string
	list := &cobra.Command{
		Use:   "list",
		Short: "List cards still in the reviewer deletion workflow",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			path := "/review/cards/deleted"
			if after != "" {
				if !reviewCardNumberPattern.MatchString(after) {
					return output.Exitf(2, "--after must be the next card number returned by the list")
				}
				path += "?" + url.Values{"after": {after}}.Encode()
			}
			return a.reviewerCall(cmd, http.MethodGet, path, nil)
		},
	}
	list.Flags().StringVar(&after, "after", "", "next card number returned by the previous page")
	deleted.AddCommand(list)
	return deleted
}
