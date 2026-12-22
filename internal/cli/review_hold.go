package cli

import (
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/output"
)

// A hold belongs to the review team and follows the card, whichever queue the
// submission is in, so these commands sit beside the queues instead of in one.
// They always use the signed-in reviewer, never the automated review key.

func (a *App) reviewHold() *cobra.Command {
	var generation, reason string
	cmd := &cobra.Command{
		Use:   "hold <submissionId>",
		Short: "Put a claimed card on hold for discussion",
		Long: `Put a card you have claimed on hold. Nobody can approve or reject it until a
reviewer releases the hold. Holding returns your claim, so other reviewers can
claim the submission to read it. Reviewers see who placed the hold, when, and
the reason if you give one; the author does not.

After a timeout, repeat the command with the same generation. If the hold was
released in the meantime, the response reports "hold": null and the card is not
held again.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(generation) == "" {
				return output.Exitf(2, "--generation is required")
			}
			body := map[string]any{"generation": generation}
			if strings.TrimSpace(reason) != "" {
				body["reason"] = reason
			}
			return a.reviewerCall(cmd, http.MethodPost, reviewerSubmissionPath(args[0], "hold"), body)
		},
	}
	cmd.Flags().StringVar(&generation, "generation", "", "generation returned by claim")
	cmd.Flags().StringVar(&reason, "reason", "", "reason visible to reviewers")
	_ = cmd.MarkFlagRequired("generation")
	return cmd
}

func (a *App) reviewUnhold() *cobra.Command {
	var heldAt int64
	var reason string
	cmd := &cobra.Command{
		Use:   "unhold <submissionId>",
		Short: "Release a hold, including one placed by another reviewer",
		Long: `Release the hold on a card. Any reviewer can release any hold without claiming
the submission first. Releasing another reviewer's hold needs --reason; that
reviewer is notified and sees it. If another reviewer put your own card on hold,
someone else has to release it.

--held-at names the hold you are releasing: pass hold.at from the queue or from
show. If that hold was already released, or the card was held again, nothing
changes and the error includes the current hold.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if heldAt <= 0 {
				return output.Exitf(2, "--held-at is required; use hold.at from the review queue")
			}
			body := map[string]any{"heldAt": heldAt}
			if strings.TrimSpace(reason) != "" {
				body["reason"] = reason
			}
			return a.reviewerCall(cmd, http.MethodPost, reviewerSubmissionPath(args[0], "unhold"), body)
		},
	}
	cmd.Flags().Int64Var(&heldAt, "held-at", 0, "hold.at of the hold to release")
	cmd.Flags().StringVar(&reason, "reason", "", "reason; required for another reviewer's hold")
	_ = cmd.MarkFlagRequired("held-at")
	return cmd
}
