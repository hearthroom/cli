package cli

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/output"
)

var numericCardID = regexp.MustCompile(`^[1-9][0-9]*$`)
var fullCommit = regexp.MustCompile(`^[a-f0-9]{40}$`)

func (a *App) reviewGame() *cobra.Command {
	var confirm, deny bool
	var reason, version, generation string
	cmd := &cobra.Command{
		Use:   "game <card>",
		Short: "Confirm or deny a game declaration after playing the submitted version",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !numericCardID.MatchString(args[0]) {
				return output.Exitf(2, "use the numeric card number")
			}
			if confirm == deny || strings.TrimSpace(reason) == "" || version == "" || generation == "" {
				return output.Exitf(2, "specify --confirm or --deny, plus --reason, --version-id and --generation")
			}
			action := "deny"
			if confirm {
				action = "confirm"
			}
			body := map[string]string{"action": action, "reason": reason, "versionId": version, "generation": generation}
			return a.reviewNewCall(cmd, http.MethodPost, "/review/games/"+args[0], body)
		},
	}
	cmd.Flags().BoolVar(&confirm, "confirm", false, "confirm the game declaration")
	cmd.Flags().BoolVar(&deny, "deny", false, "deny the game declaration")
	cmd.Flags().StringVar(&reason, "reason", "", "reason recorded in the review")
	cmd.Flags().StringVar(&version, "version-id", "", "submitted version returned by review game show")
	cmd.Flags().StringVar(&generation, "generation", "", "submit generation returned by review game show")
	cmd.AddCommand(
		&cobra.Command{
			Use: "queue", Short: "List game cards awaiting manual play review", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return a.readGameReviews(cmd, "/review/games")
			},
		},
		&cobra.Command{
			Use: "show <card>", Short: "Read a game's version, generation and review status", Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				if !numericCardID.MatchString(args[0]) {
					return output.Exitf(2, "use the numeric card number")
				}
				return a.readGameReviews(cmd, "/review/games/"+args[0])
			},
		},
	)
	return cmd
}

// Older sites may still include the retired instructions on review items.
func (a *App) readGameReviews(cmd *cobra.Command, path string) error {
	if err := a.RequireAuth(); err != nil {
		return err
	}
	var page map[string]json.RawMessage
	if err := a.Client().SiteDo(cmd.Context(), http.MethodGet, path, nil, &page); err != nil {
		return withErrorField(err)
	}
	if raw, ok := page["items"]; ok {
		var items []map[string]json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return err
		}
		for _, item := range items {
			delete(item, "howToPlay")
		}
		data, err := json.Marshal(items)
		if err != nil {
			return err
		}
		page["items"] = data
	}
	return a.Out.JSONValue(page)
}

func (a *App) reviewRelay() *cobra.Command {
	cmd := &cobra.Command{Use: "relay", Short: "Review GitHub relay source blocks"}
	cmd.AddCommand(a.reviewRelayAction("show"), a.reviewRelayAction("block"), a.reviewRelayAction("unblock"))
	return cmd
}

func (a *App) reviewRelayAction(action string) *cobra.Command {
	var reason, generation string
	cmd := &cobra.Command{
		Use:   action + " <owner/repo[@commit]>",
		Short: action + " a GitHub relay source or pinned commit",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rawRepo, commit, at := strings.Cut(args[0], "@")
			repo, err := component.Repository(rawRepo, "")
			if err != nil {
				return output.Exit(2, err)
			}
			if at && !fullCommit.MatchString(commit) {
				return output.Exitf(2, "the commit must be a full lowercase Git SHA")
			}
			const path = "/review/relay-blocks"
			if action == "show" {
				q := url.Values{"source": {"github:" + repo}}
				if at {
					q.Set("commit", commit)
				}
				return a.reviewNewCall(cmd, http.MethodGet, path+"?"+q.Encode(), nil)
			}
			if strings.TrimSpace(reason) == "" || generation == "" {
				return output.Exitf(2, "specify --reason and --generation from review relay show")
			}
			body := map[string]string{"source": "github:" + repo, "reason": reason, "generation": generation, "action": action}
			if at {
				body["commit"] = commit
			}
			return a.reviewNewCall(cmd, http.MethodPost, path, body)
		},
	}
	if action != "show" {
		cmd.Flags().StringVar(&reason, "reason", "", "reason recorded in the review")
		cmd.Flags().StringVar(&generation, "generation", "", "generation returned by review relay show")
	}
	return cmd
}
