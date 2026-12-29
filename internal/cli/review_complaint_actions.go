package cli

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/hearthroom/cli/internal/output"
	"github.com/spf13/cobra"
)

type complaintWrite struct {
	operationID string
	yes         bool
}

func (w *complaintWrite) flags(c *cobra.Command, confirm string) {
	c.Flags().StringVar(&w.operationID, "operation-id", "", "stable UUID to reuse for the same request")
	if confirm != "" {
		c.Flags().BoolVar(&w.yes, "yes", false, confirm)
	} else {
		w.yes = true
	}
	c.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if cmd.Flags().Changed("operation-id") && !validReviewOperationID(w.operationID) {
			return output.Exitf(2, "--operation-id must be a UUID")
		}
		return nil
	}
}

func (a *App) sendComplaint(cmd *cobra.Command, w complaintWrite, path string, body map[string]any, impact string) error {
	if err := a.RequireAuth(); err != nil {
		return err
	}
	op := w.operationID
	if op == "" {
		var err error
		op, err = newUUID()
		if err != nil {
			return err
		}
	}
	body["operationId"] = op
	if !w.yes {
		return a.printComplaintResult(map[string]any{
			"preview": true, "path": path, "request": body, "impact": impact,
			"next": "No changes were made. Run again with --yes and --operation-id " + op + " to confirm.",
		})
	}
	var result map[string]any
	if err := a.complaintRequest(cmd, http.MethodPost, path, body, &result); err != nil {
		return fmt.Errorf("%w (operation ID %s)", err, op)
	}
	if result == nil {
		return fmt.Errorf("empty response. Check the case before retrying (operation ID %s)", op)
	}
	result["operationId"] = op
	return a.printComplaintResult(result)
}

const maxSafeRevision = 1<<53 - 1

func (a *App) complaintClaim() *cobra.Command {
	var w complaintWrite
	var takeover bool
	var revision int64
	c := &cobra.Command{Use: "claim <groupId>", Short: "Claim a complaint group immediately", Args: complaintIDs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			body := map[string]any{}
			if takeover != cmd.Flags().Changed("revision") || takeover && (revision < 1 || revision > maxSafeRevision) {
				return output.Exitf(2, "use --takeover together with a positive --revision only for an overdue assignment")
			}
			if takeover {
				body["revision"] = revision
			}
			return a.sendComplaint(cmd, w, complaintsPath+"/"+args[0]+"/claim", body, "")
		}}
	c.Flags().BoolVar(&takeover, "takeover", false, "take over an overdue group when canTakeOver is true")
	c.Flags().Int64Var(&revision, "revision", 0, "group revision from show for a takeover")
	w.flags(c, "")
	return c
}

func (a *App) complaintReopen() *cobra.Command {
	var w complaintWrite
	var reason string
	c := &cobra.Command{Use: "reopen <cardNumber> --reason <text>", Short: "Send a published card back for review (preview unless --yes)",
		Long: `Send a published card back for review. This leaves the complaint open.
The site ignores the operation ID on this route. Check for a pending review before retrying.`,
		Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
			if err := complaintCard(args[0]); err != nil {
				return err
			}
			note := strings.TrimSpace(reason)
			if note == "" || len(utf16.Encode([]rune(note))) > 2000 {
				return output.Exitf(2, "--reason must be 1 to 2000 UTF-16 units")
			}
			return a.sendComplaint(cmd, w, "/moderation/cards/"+args[0]+"/reopen", map[string]any{"reason": note},
				"Send this card back for review. The site ignores the operation ID here. Check for a pending review before retrying.")
		}}
	c.Flags().StringVar(&reason, "reason", "", "why the card needs another review")
	_ = c.MarkFlagRequired("reason")
	w.flags(c, "send the card back for review now")
	return c
}

func (a *App) complaintPropose() *cobra.Command {
	var w complaintWrite
	var action, reason, authorNote string
	c := &cobra.Command{Use: "propose <groupId> <reportId> --action <action> --reason <text>", Short: "Propose making a card private or deleting it (preview unless --yes)", Args: complaintIDs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if action != "make_private" && action != "delete" {
				return output.Exitf(2, "--action must be make_private or delete")
			}
			reason, authorNote = strings.TrimSpace(reason), strings.TrimSpace(authorNote)
			if reason == "" || utf8.RuneCountInString(reason) > 500 {
				return output.Exitf(2, "--reason must be 1 to 500 characters")
			}
			if utf8.RuneCountInString(authorNote) > 200 {
				return output.Exitf(2, "--author-note must be at most 200 characters")
			}
			var view struct {
				ReportGroupID string   `json:"reportGroupId"`
				ReportID      string   `json:"reportId"`
				CardID        int64    `json:"cardId"`
				Version       string   `json:"version"`
				ExpectedEpoch *int64   `json:"expectedEpoch"`
				Availability  string   `json:"availability"`
				Actions       []string `json:"actions"`
				Proposal      struct {
					Action      string `json:"action"`
					CreatedByMe bool   `json:"createdByMe"`
				} `json:"proposal"`
			}
			if err := a.complaintRequest(cmd, http.MethodGet, complaintContentPath(args), nil, &view); err != nil {
				return err
			}
			if view.ReportGroupID != args[0] || view.ReportID != args[1] || view.CardID < 1 || view.CardID > 999999999999 ||
				view.Availability != "available" || strings.TrimSpace(view.Version) == "" ||
				view.ExpectedEpoch == nil || *view.ExpectedEpoch < 0 || *view.ExpectedEpoch > maxSafeRevision {
				return output.Exitf(1, "reported edition unavailable or mismatched. Check content before proposing an action")
			}
			// The server checks operation replay before eligibility. A successful proposal
			// removes the available actions, but a retry must still reach that check.
			retry := w.yes && w.operationID != "" && view.Proposal.CreatedByMe && view.Proposal.Action == action
			if !slices.Contains(view.Actions, action) && !retry {
				return output.Exitf(1, "action unavailable. Check the group assignment and any pending proposal with content")
			}
			body := map[string]any{"cardId": view.CardID, "reportGroupId": args[0], "reportId": args[1], "expectedVersion": view.Version, "expectedEpoch": *view.ExpectedEpoch, "action": action, "reason": reason}
			if authorNote != "" {
				body["authorNote"] = authorNote
			}
			return a.sendComplaint(cmd, w, "/moderation/proposals", body, "Propose "+action+". It takes effect only after another reviewer approves it.")
		}}
	c.Flags().StringVar(&action, "action", "", "make_private or delete")
	c.Flags().StringVar(&reason, "reason", "", "reason for reviewers (up to 500 characters)")
	c.Flags().StringVar(&authorNote, "author-note", "", "message for the author (up to 200 characters)")
	_ = c.MarkFlagRequired("action")
	_ = c.MarkFlagRequired("reason")
	w.flags(c, "submit the proposal for another reviewer's approval")
	return c
}

func (a *App) complaintClose() *cobra.Command {
	var w complaintWrite
	var result, note, message string
	var revision int64
	c := &cobra.Command{Use: "close <groupId> --result <result> --revision <n> --note <text>", Short: "Close a group permanently and notify reporters (preview unless --yes)", Args: complaintIDs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if result != "upheld" && result != "dismissed" {
				return output.Exitf(2, "--result must be upheld or dismissed")
			}
			if revision < 1 || revision > maxSafeRevision {
				return output.Exitf(2, "use the current positive --revision from show")
			}
			note, message = strings.TrimSpace(note), strings.TrimSpace(message)
			if note == "" || utf8.RuneCountInString(note) > 2000 {
				return output.Exitf(2, "--note must be 1 to 2000 characters")
			}
			if utf8.RuneCountInString(message) > 180 {
				return output.Exitf(2, "--message must be at most 180 characters")
			}
			path := complaintsPath + "/" + args[0]
			if result == "upheld" {
				var group struct {
					Actions []string `json:"actions"`
				}
				if err := a.complaintRequest(cmd, http.MethodGet, path, nil, &group); err != nil {
					return err
				}
				if len(group.Actions) == 0 {
					a.Out.Note("Warning: this complaint has no recorded action. Closing it as upheld will not change the card.")
				}
			}
			body := map[string]any{"revision": revision, "result": result, "note": note}
			if message != "" {
				body["message"] = message
			}
			return a.sendComplaint(cmd, w, path+"/close", body, "Close all reports in this group and notify reporters. The decision cannot be changed.")
		}}
	c.Flags().StringVar(&result, "result", "", "upheld or dismissed")
	c.Flags().Int64Var(&revision, "revision", 0, "current group revision from show")
	c.Flags().StringVar(&note, "note", "", "internal note (up to 2000 characters)")
	c.Flags().StringVar(&message, "message", "", "message to reporters (up to 180 characters)")
	for _, name := range []string{"result", "revision", "note"} {
		_ = c.MarkFlagRequired(name)
	}
	w.flags(c, "close permanently and notify reporters now")
	return c
}
