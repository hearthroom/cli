package cli

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/output"
)

func reviewerSubmissionPath(id, action string) string {
	return "/review/" + url.PathEscape(id) + "/" + action
}

func (a *App) reviewerDecision(verdict string, category reviewCategory, laneQuery string) *cobra.Command {
	subject := category.subject
	var generation, note, notGame string
	var reasons []string
	cmd := &cobra.Command{
		Use:   verdict + " <submissionId>",
		Short: verdict + " the claimed " + subject,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(generation) == "" {
				return output.Exitf(2, "--generation is required")
			}
			body := map[string]any{"verdict": verdict, "generation": generation}
			if note != "" {
				body["note"] = note
			}
			if cmd.Flags().Changed("not-game") {
				if strings.TrimSpace(notGame) == "" {
					return output.Exitf(2, "--not-game needs a reason the author can read")
				}
				body["gameSkipReason"] = notGame
			}
			if laneQuery == "" {
				if err := a.RequireAuth(); err != nil {
					return err
				}
				var detail reviewSelection
				if err := a.Client().SiteDo(cmd.Context(), http.MethodGet, reviewerSubmissionPath(args[0], "detail"), nil, &detail); err != nil {
					return withErrorField(err)
				}
				// A recorded approval can still be waiting for publication.
				// Finished details omit the active manual handover.
				retryingManualApproval := category.tab == "manual" && verdict == "approve" &&
					detail.Submission.StampedByMe && (detail.Submission.Decided || detail.Submission.Status == "approved")
				if !retryingManualApproval {
					if err := detail.checkCategory(category.tab); err != nil {
						return err
					}
				}
				// Reopened reviews use the original decision route. Ordinary
				// decisions identify the CLI's human decision, as the web does.
				if detail.Submission.Reopen {
					if verdict == "reject" && strings.TrimSpace(note) == "" {
						return output.Exitf(2, "--note is required to reject a reopened review")
					}
				} else {
					if verdict == "reject" && len(reasons) == 0 {
						return output.Exitf(2, "--reason is required")
					}
					body["finalSource"] = "human_no_ai"
					if len(reasons) > 0 {
						body["reasons"] = reasons
					}
				}
			} else if len(reasons) > 0 {
				body["reasons"] = reasons
			}
			return a.reviewerCall(cmd, http.MethodPost, reviewerSubmissionPath(args[0], "stamp")+laneQuery, body)
		},
	}
	cmd.Flags().StringVar(&generation, "generation", "", "generation returned by claim")
	_ = cmd.MarkFlagRequired("generation")
	if verdict == "reject" {
		cmd.Short = "Reject the claimed " + subject
		cmd.Flags().StringArrayVar(&reasons, "reason", nil, "rejection reason code (repeatable)")
		if laneQuery != "" {
			_ = cmd.MarkFlagRequired("reason")
		} else {
			cmd.Long = "Reject the claimed " + subject + " with at least one --reason. For a reopened review, supply --note as the explanation."
		}
		cmd.Flags().StringVar(&note, "note", "", "explanation visible to the author")
	} else {
		cmd.Short = "Approve the claimed " + subject
		cmd.Long = "Approve the claimed " + subject + ". If the author submitted the card as a game, approving also lists the card in Games; " +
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
			return a.reviewerCall(cmd, http.MethodPost, reviewerSubmissionPath(args[0], "transfer-to-manual"), body)
		},
	}
	cmd.Flags().StringVar(&generation, "generation", "", "generation returned by claim")
	cmd.Flags().StringVar(&reason, "reason", "", "reason visible to reviewers")
	_ = cmd.MarkFlagRequired("generation")
	_ = cmd.MarkFlagRequired("reason")
	return cmd
}

func (a *App) reviewerCall(cmd *cobra.Command, method, path string, body any) error {
	var raw json.RawMessage
	if err := a.reviewerRequest(cmd, method, path, body, &raw); err != nil {
		return err
	}
	return a.Out.JSONValue(raw)
}

func (a *App) reviewerRequest(cmd *cobra.Command, method, path string, body, out any) error {
	if err := a.RequireAuth(); err != nil {
		return err
	}
	return withErrorField(a.Client().SiteDo(cmd.Context(), method, path, body, out))
}
