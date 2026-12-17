package cli

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/output"
)

func (a *App) reviewNew() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "new",
		Short: "Review first submissions with a signed-in reviewer account",
		Long: "Review first submissions as a signed-in reviewer. Claim a submission to read it, " +
			"then use its generation to approve, reject, or send it to the manual review queue.",
	}
	queue := &cobra.Command{
		Use:   "queue",
		Short: "List new cards awaiting review",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.reviewNewCall(cmd, http.MethodGet, "/review/queue?tab=new&lane=new", nil)
		},
	}
	show := &cobra.Command{
		Use:   "show <submissionId>",
		Short: "Read a claimed new card submission",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.reviewNewCall(cmd, http.MethodGet, newCardReviewPath(args[0], "detail")+"?lane=new", nil)
		},
	}
	claim := &cobra.Command{
		Use:   "claim <submissionId>",
		Short: "Claim a new card submission and return its generation",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.reviewNewCall(cmd, http.MethodPost, newCardReviewPath(args[0], "claim")+"?lane=new", nil)
		},
	}
	cmd.AddCommand(queue, show, claim, a.reviewNewDecision("approve"), a.reviewNewDecision("reject"), a.reviewNewHandover())
	return cmd
}

func newCardReviewPath(id, action string) string {
	return "/review/" + url.PathEscape(id) + "/" + action
}

func (a *App) reviewNewDecision(verdict string) *cobra.Command {
	var generation, note, notGame string
	var reasons []string
	cmd := &cobra.Command{
		Use:   verdict + " <submissionId>",
		Short: verdict + " the claimed new card",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(generation) == "" {
				return output.Exitf(2, "--generation is required")
			}
			body := map[string]any{"verdict": verdict, "generation": generation}
			if len(reasons) > 0 {
				body["reasons"] = reasons
			}
			if note != "" {
				body["note"] = note
			}
			if cmd.Flags().Changed("not-game") {
				if strings.TrimSpace(notGame) == "" {
					return output.Exitf(2, "--not-game needs a reason the author can read")
				}
				body["gameSkipReason"] = notGame
			}
			return a.reviewNewCall(cmd, http.MethodPost, newCardReviewPath(args[0], "stamp")+"?lane=new", body)
		},
	}
	cmd.Flags().StringVar(&generation, "generation", "", "generation returned by claim")
	_ = cmd.MarkFlagRequired("generation")
	if verdict == "reject" {
		cmd.Short = "Reject the claimed new card"
		cmd.Flags().StringArrayVar(&reasons, "reason", nil, "rejection reason code (repeatable)")
		_ = cmd.MarkFlagRequired("reason")
		cmd.Flags().StringVar(&note, "note", "", "explanation visible to the author")
	} else {
		cmd.Short = "Approve the claimed new card"
		cmd.Long = "Approve the claimed new card. If the author submitted the card as a game, approving also lists the card in Games; " +
			"use --not-game to publish the card without listing it."
		cmd.Flags().StringVar(&notGame, "not-game", "", "publish the card but leave it out of Games; the reason is shown to the author")
	}
	return cmd
}

func (a *App) reviewNewHandover() *cobra.Command {
	var generation, reason string
	cmd := &cobra.Command{
		Use:   "handover <submissionId>",
		Short: "Send a claimed new card to manual review",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(generation) == "" || strings.TrimSpace(reason) == "" {
				return output.Exitf(2, "--generation and --reason are required")
			}
			body := map[string]any{"generation": generation, "reason": reason}
			return a.reviewNewCall(cmd, http.MethodPost, newCardReviewPath(args[0], "transfer-to-manual"), body)
		},
	}
	cmd.Flags().StringVar(&generation, "generation", "", "generation returned by claim")
	cmd.Flags().StringVar(&reason, "reason", "", "reason visible to reviewers")
	_ = cmd.MarkFlagRequired("generation")
	_ = cmd.MarkFlagRequired("reason")
	return cmd
}

func (a *App) reviewNewCall(cmd *cobra.Command, method, path string, body any) error {
	if err := a.RequireAuth(); err != nil {
		return err
	}
	var raw json.RawMessage
	if err := a.Client().SiteDo(cmd.Context(), method, path, body, &raw); err != nil {
		return withErrorField(err)
	}
	return a.Out.JSONValue(raw)
}
