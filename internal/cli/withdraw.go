package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/output"
)

type withdrawResult struct {
	Withdrawn       bool    `json:"withdrawn"`
	CardID          *string `json:"cardId"`
	SubmissionID    string  `json:"submissionId"`
	VersionID       *string `json:"versionId"`
	PreviousStatus  string  `json:"previousStatus"`
	Status          string  `json:"status"`
	PublicVersionID *string `json:"publicVersionId"`
	Access          string  `json:"access"`
	Operation       *struct {
		OperationID string `json:"operationId"`
		State       string `json:"state"`
	} `json:"operation"`
}

func (a *App) cardWithdraw() *cobra.Command {
	var roleID string
	c := &cobra.Command{
		Use:   "withdraw [card-id-or-dir]",
		Short: "Withdraw a pending review submission for a card you own",
		Long: `Withdraws the current pending review submission for a card you own.
Pass a community card number, a provider role ID, a linked owned card folder
(current directory by default), or --role <id>.

Only a pending author submission can be withdrawn. Withdrawing removes it from
the reviewer queue while leaving any approved public version and the card's
current visibility unchanged. Already decided (approved or rejected)
submissions cannot be withdrawn.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			targetID, err := a.resolveWithdrawTarget(cmd, args, roleID)
			if err != nil {
				return err
			}
			if err := a.RequireAuth(); err != nil {
				return err
			}
			opID, err := newUUID()
			if err != nil {
				return err
			}
			var raw json.RawMessage
			path := "/me/cards/" + url.PathEscape(targetID) + "/submissions/withdraw"
			if err := a.Client().SiteDo(cmd.Context(), http.MethodPost, path, map[string]any{"operationId": opID}, &raw); err != nil {
				return withdrawError(err, targetID)
			}
			if a.Out.JSON {
				return a.Out.JSONValue(raw)
			}
			var res withdrawResult
			if err := json.Unmarshal(raw, &res); err != nil {
				return err
			}
			if !res.Withdrawn {
				pendingOp := opID
				if res.Operation != nil && res.Operation.OperationID != "" {
					pendingOp = res.Operation.OperationID
				}
				a.Out.Line("Withdrawal is pending confirmation (operation %s). Check status with `hearthroom card review-status`.", pendingOp)
				return nil
			}
			cardLabel := targetID
			if res.CardID != nil && *res.CardID != "" {
				cardLabel = *res.CardID
			}
			a.Out.Line("Withdrew pending review submission for card %s", cardLabel)
			if res.SubmissionID != "" {
				a.Out.Line("  submission: %s", res.SubmissionID)
			}
			if res.VersionID != nil && *res.VersionID != "" {
				a.Out.Line("  version: %s", *res.VersionID)
			}
			publicVer := "none"
			if res.PublicVersionID != nil && *res.PublicVersionID != "" {
				publicVer = *res.PublicVersionID
			}
			a.Out.Line("  public version: %s (unchanged)", publicVer)
			if res.Access != "" {
				a.Out.Line("  visibility: %s (unchanged)", res.Access)
			}
			return nil
		},
	}
	c.Flags().StringVar(&roleID, "role", "", "owned provider role ID or community card number (instead of a folder)")
	return c
}

func (a *App) resolveWithdrawTarget(cmd *cobra.Command, args []string, roleFlag string) (string, error) {
	if cmd.Flags().Changed("role") {
		if len(args) > 0 || strings.TrimSpace(roleFlag) == "" {
			return "", output.Exitf(2, "choose a card ID/folder or --role with a card ID")
		}
		return strings.TrimSpace(roleFlag), nil
	}
	if len(args) == 1 {
		arg := strings.TrimSpace(args[0])
		if arg == "" {
			return "", output.Exitf(2, "card ID or folder must not be empty")
		}
		if info, err := os.Stat(arg); err == nil && info.IsDir() {
			return a.ownedFolderRoleID(args)
		}
		return arg, nil
	}
	return a.ownedFolderRoleID(nil)
}

func (a *App) ownedFolderRoleID(args []string) (string, error) {
	f, err := loadFolder(args)
	if err != nil {
		return "", err
	}
	if f.State.Target != "owned" || f.State.RoleID == "" {
		return "", output.Exitf(2, "withdraw needs a card ID or a linked owned card folder; pass a card number, --role <id>, or run `hearthroom card push --create` first")
	}
	if f.State.API != "" && !a.Client().MatchesAPI(f.State.API) {
		return "", output.Exitf(2, "this folder is linked to a different provider; select its --api")
	}
	return f.State.RoleID, nil
}

func withdrawError(err error, targetID string) error {
	var ae *api.Error
	if !errors.As(err, &ae) {
		return err
	}
	if ae.Status == http.StatusConflict && ae.Code == "no_pending_submission" {
		var detail struct {
			LatestStatus *string `json:"latestStatus"`
		}
		_ = json.Unmarshal(ae.Envelope, &detail)
		if detail.LatestStatus != nil {
			switch *detail.LatestStatus {
			case "approved":
				return output.Exit(2, fmt.Errorf("%w: card %s has no pending review submission (latest submission is already approved and cannot be withdrawn)", err, targetID))
			case "rejected":
				return output.Exit(2, fmt.Errorf("%w: card %s has no pending review submission (latest submission is already rejected and cannot be withdrawn)", err, targetID))
			}
		}
		return output.Exit(2, fmt.Errorf("%w: card %s has no pending review submission to withdraw", err, targetID))
	}
	return err
}
