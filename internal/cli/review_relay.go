package cli

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/component"
	"github.com/hearthroom/cli/internal/output"
)

var fullCommit = regexp.MustCompile(`^[a-f0-9]{40}$`)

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
