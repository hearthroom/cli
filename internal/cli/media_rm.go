package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/api"
	"github.com/hearthroom/cli/internal/output"
)

// maxDeleteBatch is how many files the provider takes in one request.
const maxDeleteBatch = 100

type fileUse struct {
	ImageID string `json:"imageId"`
	Reason  string `json:"reason"`
	Cards   []struct {
		RoleID string `json:"roleId"`
		Name   string `json:"name"`
		Reason string `json:"reason"`
	} `json:"cards"`
}

// deleteReport is the provider's answer to a deletion (dry run or real).
type deleteReport struct {
	Deleted      []string  `json:"deleted"`
	Missing      []string  `json:"missing"`
	Failed       []string  `json:"failed"`
	Blocked      []fileUse `json:"blocked"`
	NeedsConfirm []fileUse `json:"needsConfirm"`
	Confirm      string    `json:"confirm"`
}

type removeResult struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
	// Blocked: a card strangers can open, or one in review, uses the file.
	Blocked bool `json:"blocked,omitempty"`
	// NeedsYes: only older or private uses are left; --yes deletes it.
	NeedsYes bool                `json:"needsYes,omitempty"`
	Reason   string              `json:"reason,omitempty"`
	UsedBy   []map[string]string `json:"usedBy,omitempty"`
	Error    string              `json:"error,omitempty"`
}

func (a *App) mediaRemoveCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "rm <id>...",
		Short: "Delete files from your media library by id (see `media ls`)",
		Long: `Deletes library files by the id shown in "media ls". A deleted file cannot be
restored, and its URL stops working everywhere.

A file used by a public card, by a card in review, or set as one of a card's
images is never deleted. Update that card so it no longer uses the file, wait for
the review if there is one, then delete the file.

A file that only drafts, older versions or cards other people have already
played still use is listed with those cards; --yes deletes it. Scripts, data files
and fonts that no card names are listed too, because another file may load them.

Only cards on your own account are checked. Cards on other accounts and Workshop
extensions are not, so a file that is not listed may still be used there.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.RequireAuth(); err != nil {
				return err
			}
			results := []removeResult{}
			for start := 0; start < len(args); start += maxDeleteBatch {
				batch := args[start:min(start+maxDeleteBatch, len(args))]
				report, err := removeFiles(cmd.Context(), a.Client(), batch, yes)
				if err != nil {
					if start == 0 {
						return err
					}
					for _, id := range batch {
						results = append(results, removeResult{ID: id, Error: err.Error()})
					}
					continue
				}
				results = append(results, removeResults(batch, report)...)
			}
			kept := false
			needsYes := false
			for _, r := range results {
				kept = kept || !r.Deleted
				needsYes = needsYes || r.NeedsYes
				if !a.Out.JSON {
					a.printRemoved(r)
				}
			}
			if a.Out.JSON {
				if err := a.Out.JSONValue(map[string]any{"results": results}); err != nil {
					return err
				}
			} else if needsYes && !yes {
				a.Out.Line("Run again with --yes to delete the files that need confirmation.")
			}
			if kept {
				return output.Exitf(1, "some files were not deleted")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&yes, "yes", false, "also delete files that only drafts, older versions or already played cards use")
	return cmd
}

// removeFiles deletes one batch. The provider accepts a confirmation only for
// the exact list it just reported, so --yes reads that list first.
func removeFiles(ctx context.Context, c *api.Client, ids []string, yes bool) (deleteReport, error) {
	send := func(extra map[string]any) (deleteReport, error) {
		body := map[string]any{"imageIds": ids}
		for k, v := range extra {
			body[k] = v
		}
		var out struct {
			Data deleteReport `json:"data"`
		}
		err := c.OpenPost(ctx, "/image/delete", body, &out)
		return out.Data, err
	}
	if !yes {
		return send(nil)
	}
	plan, err := send(map[string]any{"dryRun": true})
	if err != nil {
		return plan, err
	}
	return send(map[string]any{"confirm": plan.Confirm})
}

func removeResults(ids []string, r deleteReport) []removeResult {
	byID := map[string]removeResult{}
	for _, id := range r.Deleted {
		byID[id] = removeResult{ID: id, Deleted: true}
	}
	for _, id := range r.Missing {
		byID[id] = removeResult{ID: id, Error: "not in your media library"}
	}
	for _, id := range r.Failed {
		byID[id] = removeResult{ID: id, Error: "could not be deleted; try again"}
	}
	use := func(u fileUse, out removeResult) {
		out.ID, out.Reason = u.ImageID, u.Reason
		for _, c := range u.Cards {
			out.UsedBy = append(out.UsedBy, map[string]string{"roleId": c.RoleID, "name": c.Name, "reason": c.Reason})
		}
		byID[u.ImageID] = out
	}
	for _, u := range r.Blocked {
		use(u, removeResult{Blocked: true})
	}
	for _, u := range r.NeedsConfirm {
		use(u, removeResult{NeedsYes: true})
	}
	out := make([]removeResult, 0, len(ids))
	for _, id := range ids {
		res, ok := byID[id]
		if !ok {
			res = removeResult{ID: id, Error: "the provider did not report a result"}
		}
		out = append(out, res)
	}
	return out
}

func (a *App) printRemoved(r removeResult) {
	switch {
	case r.Deleted:
		a.Out.Line("%s deleted", r.ID)
	case r.Blocked:
		a.Out.Line("%s: not deleted, still in use. Update these cards first:", r.ID)
	case r.NeedsYes && len(r.UsedBy) == 0:
		a.Out.Line("%s: not deleted, %s", r.ID, useReason(r.Reason))
	case r.NeedsYes:
		a.Out.Line("%s: not deleted, needs confirmation. These cards stop loading it:", r.ID)
	default:
		a.Out.Line("%s: FAILED: %s", r.ID, r.Error)
	}
	for _, c := range r.UsedBy {
		a.Out.Line("%s", cardLine(c["roleId"], c["name"], useReason(c["reason"])))
	}
}

func cardLine(roleID, name, reason string) string {
	line := "    " + roleID + "  " + name
	if reason != "" {
		line += " (" + reason + ")"
	}
	return line
}

func useReason(reason string) string {
	switch reason {
	case "public":
		return "public"
	case "image":
		return "set as one of the card's images"
	case "in_review":
		return "in review"
	case "played":
		return "people who have played it can still open it"
	case "older":
		return "players' older saves may still use it"
	case "removed":
		return "taken down by the site; uses it again if restored"
	case "draft":
		return "draft"
	case "dynamic":
		return "loads files from this folder, possibly this one"
	case "unlinked":
		return "no card names it, but another file may load it"
	}
	return reason
}
