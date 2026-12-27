package cli

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/output"
	"github.com/hearthroom/cli/internal/tagcatalog"
)

func init() {
	extraCommands = append(extraCommands, func(a *App) []*cobra.Command {
		return []*cobra.Command{a.searchCommand(), a.tagsCommand(), a.authorCommand(), a.whoamiCommand(), a.walletCommand(), a.modelsCommand()}
	})
}

// siteCard is the subset used for terminal display. JSON output keeps the original response.
type siteCardQualitySignal struct {
	DeepPlay *struct {
		Rate *int `json:"rate"`
	} `json:"deepPlay"`
}

// display shows the retention rate once the server publishes one. Card
// length is listed per part on the card view, never as one total.
func (s *siteCardQualitySignal) display() string {
	if s == nil {
		return ""
	}
	if p := s.DeepPlay; p != nil && p.Rate != nil {
		return fmt.Sprintf("%d%% retention rate", *p.Rate)
	}
	return ""
}

// siteCardQuality is the subset of /cards/{id}/quality the card view prints.
type siteCardQuality struct {
	Length *struct {
		Setting   *int `json:"setting"`
		Worldbook struct {
			Entries    int `json:"entries"`
			Characters int `json:"characters"`
		} `json:"worldbook"`
		Presentation struct {
			DisplayRules int `json:"displayRules"`
		} `json:"presentation"`
	} `json:"length"`
}

func charsText(n int) string {
	if n == 0 {
		return "under 1,000 chars"
	}
	value := strconv.Itoa(n)
	for at := len(value) - 3; at > 0; at -= 3 {
		value = value[:at] + "," + value[at:]
	}
	return value + " chars"
}

// lines lists the setting length, Lorebook and display rules that exist.
func (q *siteCardQuality) lines() [][2]string {
	if q == nil || q.Length == nil {
		return nil
	}
	l := q.Length
	var out [][2]string
	if l.Setting != nil {
		out = append(out, [2]string{"setting:", charsText(*l.Setting)})
	}
	if l.Worldbook.Entries > 0 {
		entries := "entries"
		if l.Worldbook.Entries == 1 {
			entries = "entry"
		}
		out = append(out, [2]string{"lorebook:", fmt.Sprintf("%d %s / %s", l.Worldbook.Entries, entries, charsText(l.Worldbook.Characters))})
	}
	if n := l.Presentation.DisplayRules; n > 0 {
		rules := "rules"
		if n == 1 {
			rules = "rule"
		}
		out = append(out, [2]string{"display rules:", fmt.Sprintf("%d %s", n, rules)})
	}
	return out
}

type siteCard struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Summary string   `json:"summary"`
	Tags    []string `json:"tags"`
	Author  *struct {
		Handle string `json:"handle"`
		Name   string `json:"name"`
	} `json:"author"`
	Zone          string                 `json:"zone"`
	QualitySignal *siteCardQualitySignal `json:"qualitySignal"`
}

type siteList struct {
	Items   []json.RawMessage `json:"items"`
	HasNext bool              `json:"hasNext"`
	Limit   int               `json:"limit"`
	Offset  int               `json:"offset"`
	Total   *int              `json:"total"`
}

func (a *App) searchCommand() *cobra.Command {
	var zone, sort, lang, author string
	var tags []string
	var limit, offset int
	c := &cobra.Command{
		Use:   "search [text]",
		Short: "Browse or search the community board (no sign-in needed)",
		Long: `Browse or search the community board (no sign-in needed).

Card statistics show the retention rate as a whole percentage once enough
players qualify. JSON output includes the server's qualitySignal when
available.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			q := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
			if len(args) > 0 {
				q.Set("q", args[0])
			}
			if zone != "" {
				q.Set("zone", zone)
			}
			if sort != "" {
				q.Set("sort", sort)
			}
			if lang != "" {
				q.Set("lang", lang)
			}
			if author != "" {
				q.Set("author", author)
			}
			for _, t := range tags {
				q.Add("tag", t)
			}
			var raw json.RawMessage
			if err := a.Client().SiteGet(cmd.Context(), "/cards", q, &raw, false); err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(raw)
			}
			var list siteList
			if err := json.Unmarshal(raw, &list); err != nil {
				return err
			}
			rows := make([][]string, 0, len(list.Items))
			for _, item := range list.Items {
				var c siteCard
				_ = json.Unmarshal(item, &c)
				by := ""
				if c.Author != nil {
					by = c.Author.Handle
				}
				rows = append(rows, []string{c.ID, clip(c.Name, 28), by, clip(strings.Join(c.Tags, ","), 30), clip(c.Summary, 48), c.QualitySignal.display()})
			}
			a.Out.Table([]string{"ID", "NAME", "AUTHOR", "TAGS", "SUMMARY", "CARD STATS"}, rows)
			if list.HasNext {
				a.Out.Line("More: --offset %d", offset+limit)
			}
			return nil
		},
	}
	c.Flags().StringVar(&zone, "zone", "", "content language zone: zh, en, ja, ko or all (site default: zh)")
	c.Flags().StringVar(&sort, "sort", "", "new or top")
	c.Flags().StringVar(&lang, "lang", "", "display language for card text")
	c.Flags().StringVar(&author, "author", "", "author handle (ignores --zone)")
	c.Flags().StringArrayVar(&tags, "tag", nil, "require a tag (repeatable)")
	c.Flags().IntVar(&limit, "limit", 20, "entries per page")
	c.Flags().IntVar(&offset, "offset", 0, "pagination offset")
	return c
}

func (a *App) cardView() *cobra.Command {
	return &cobra.Command{
		Use:   "view <id>",
		Short: "Show a community card",
		Long: `Show a community card and its public card statistics when available:
the retention rate, setting length, Lorebook entries and display rules.
JSON output includes the server's qualitySignal without changing its fields.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var raw json.RawMessage
			if err := a.Client().SiteGet(cmd.Context(), "/cards/"+url.PathEscape(args[0]), url.Values{"view": {"0"}}, &raw, true); err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(raw)
			}
			var m map[string]any
			if err := json.Unmarshal(raw, &m); err != nil {
				return err
			}
			for _, k := range []string{"id", "name", "zone", "summary", "tags", "author", "createdAt", "updatedAt"} {
				if v, ok := m[k]; ok {
					a.Out.Line("%-10s %s", k+":", flat(v))
				}
			}
			var card siteCard
			if err := json.Unmarshal(raw, &card); err == nil {
				if value := card.QualitySignal.display(); value != "" {
					a.Out.Line("%-10s %s", "card stats:", value)
				}
				// Statistics are optional: a card without them, or a request that fails, still shows the card.
				if card.QualitySignal != nil && card.ID != "" {
					var quality siteCardQuality
					if err := a.Client().SiteGet(cmd.Context(), "/cards/"+url.PathEscape(card.ID)+"/quality", nil, &quality, true); err == nil {
						for _, line := range quality.lines() {
							a.Out.Line("%-10s %s", line[0], line[1])
						}
					}
				}
			}
			if op, ok := m["opening"]; ok {
				a.Out.Line("")
				a.Out.Line("%s", flat(op))
			}
			return nil
		},
	}
}

func (a *App) tagsCommand() *cobra.Command {
	var q, zone, lang string
	var limit int
	var preset bool
	c := &cobra.Command{
		Use:   "tags",
		Short: "List community tags or platform preset category tags",
		Long: `Lists tags used on public community cards, or with --preset lists the platform's
fixed preset category and play-style catalog.

Public card publication (card submit and card visibility set public) requires at
least one preset tag in card.json tags; custom free-form tags remain allowed
alongside preset tags and do not satisfy the requirement on their own. Write a
preset tag's display name (for example from --preset --lang <card.language>),
not its URL key, into card.json tags.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if lang != "" && !preset {
				return output.Exitf(2, "--lang requires --preset")
			}
			if preset {
				if lang != "" && !tagcatalog.ValidLocale(lang) {
					return output.Exitf(2, "--lang %q is not one of %s", lang, strings.Join(tagcatalog.Locales, ", "))
				}
				if a.Out.JSON {
					return a.Out.JSONValue(tagcatalog.Catalog(lang))
				}
				loc := lang
				if loc == "" {
					loc = defaultRatingLocale("")
				}
				cat := tagcatalog.Catalog(loc)
				byGroup := map[string][]tagcatalog.Item{}
				for _, item := range cat.Items {
					byGroup[item.Group] = append(byGroup[item.Group], item)
				}
				rows := make([][]string, 0, len(cat.Items))
				for _, g := range cat.Groups {
					for _, item := range byGroup[g] {
						rows = append(rows, []string{item.Name, item.Group, item.Key})
					}
				}
				a.Out.Table([]string{"DISPLAY NAME (" + loc + ")", "GROUP", "URL KEY"}, rows)
				a.Out.Line("Write a display name (not its URL key) into card.json tags.")
				return nil
			}
			query := url.Values{"limit": {strconv.Itoa(limit)}}
			if q != "" {
				query.Set("q", q)
			}
			if zone != "" {
				query.Set("zone", zone)
			}
			var raw json.RawMessage
			if err := a.Client().SiteGet(cmd.Context(), "/tags", query, &raw, false); err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(raw)
			}
			var list siteList
			_ = json.Unmarshal(raw, &list)
			rows := [][]string{}
			for _, item := range list.Items {
				var m map[string]any
				_ = json.Unmarshal(item, &m)
				rows = append(rows, []string{flat(firstOf(m, "tag", "name")), flat(firstOf(m, "n", "count"))})
			}
			a.Out.Table([]string{"TAG", "CARDS"}, rows)
			return nil
		},
	}
	c.Flags().BoolVar(&preset, "preset", false, "list the platform preset category and play-style tags (at least one is required in card.json tags to publish publicly)")
	c.Flags().StringVar(&lang, "lang", "", "display language for --preset tag names: zh-Hant, zh-Hans, en, ja, or ko")
	c.Flags().StringVar(&q, "q", "", "tag search text")
	c.Flags().StringVar(&zone, "zone", "", "content language zone")
	c.Flags().IntVar(&limit, "limit", 40, "entries")
	return c
}

func (a *App) authorCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "author <handle>",
		Short: "Show a community author",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			var raw json.RawMessage
			if err := a.Client().SiteGet(cmd.Context(), "/authors/"+url.PathEscape(args[0]), nil, &raw, false); err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(raw)
			}
			var m map[string]any
			_ = json.Unmarshal(raw, &m)
			for _, k := range []string{"handle", "name", "bio", "cardCount", "followers"} {
				if v, ok := m[k]; ok {
					a.Out.Line("%-10s %s", k+":", flat(v))
				}
			}
			return nil
		},
	}
}

func (a *App) whoamiCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "Show the signed-in account on the provider and the community site",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.RequireAuth(); err != nil {
				return err
			}
			me, err := a.whoami(cmd.Context())
			if err != nil {
				return err
			}
			var site json.RawMessage
			siteErr := a.Client().SiteGet(cmd.Context(), "/me", nil, &site, true)
			if a.Out.JSON {
				out := map[string]any{"provider": me}
				if siteErr == nil {
					out["site"] = site
				} else {
					out["siteError"] = siteErr.Error()
				}
				return a.Out.JSONValue(out)
			}
			a.Out.Line("Provider %s: %s (%s)", a.API, displayName(me), me.AccountType)
			if siteErr != nil {
				a.Out.Line("Site %s: not available (%v)", a.Site, siteErr)
				return nil
			}
			var m map[string]any
			_ = json.Unmarshal(site, &m)
			a.Out.Line("Site %s: %s", a.Site, flat(firstOf(m, "handle", "name", "displayName")))
			return nil
		},
	}
}

func (a *App) walletCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "wallet",
		Short: "Show your credit balance and plans",
		Long:  "Show your credit balance and plans. When the provider reports it, the image generation balance shows the credits you can spend on signed-in image generation.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.RequireAuth(); err != nil {
				return err
			}
			var raw json.RawMessage
			if err := a.Client().OpenGet(cmd.Context(), "/me/wallet", nil, &raw); err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(raw)
			}
			var w struct {
				Available             int64  `json:"available"`
				ImageCreditsAvailable *int64 `json:"imageCreditsAvailable"`
				Permanent             int64  `json:"permanent"`
				Expiring              int64  `json:"expiring"`
				Reserved              int64  `json:"reserved"`
				Ledger                []struct {
					Amount int64  `json:"amount"`
					At     string `json:"at"`
					Reason string `json:"reason"`
					// A memory summary is billed apart from the turn that needed it;
					// operationId is that turn's (the streamId play reports).
					MemoryCompaction bool   `json:"memoryCompaction"`
					OperationID      string `json:"operationId"`
				} `json:"ledger"`
			}
			if err := json.Unmarshal(raw, &w); err != nil {
				return err
			}
			a.Out.Line("Available credits: %d", w.Available)
			if w.ImageCreditsAvailable != nil {
				a.Out.Line("Image generation credits: %d", *w.ImageCreditsAvailable)
			}
			if w.Expiring > 0 {
				a.Out.Line("  expiring:        %d", w.Expiring)
			}
			if w.Reserved > 0 {
				a.Out.Line("  reserved:        %d (in-progress turns)", w.Reserved)
			}
			if len(w.Ledger) > 0 {
				a.Out.Line("Recent activity:")
				for i, e := range w.Ledger {
					if i >= 5 {
						break
					}
					when := strings.Replace(clip(e.At, 16), "T", " ", 1)
					reason := e.Reason
					if e.MemoryCompaction {
						reason = "memory compaction"
						if e.OperationID != "" {
							reason += " (turn " + e.OperationID + ")"
						}
					}
					a.Out.Line("  %s  %+d  %s", when, e.Amount, reason)
				}
			}
			return nil
		},
	}
}

type modelGroup struct {
	Group    string `json:"group"`
	Families []struct {
		Family   string `json:"family"`
		Variants []struct {
			Name        string `json:"name"`
			Value       string `json:"value"`
			CostScore   int    `json:"costScore"`
			BillingType string `json:"billingType"`
			EstMinScore *int   `json:"estMinScore"`
			EstSource   string `json:"estSource"`
			EstMaxScore int    `json:"estMaxScore"`
			IsMember    bool   `json:"isMember"`
			Channel     string `json:"channel"`
			Status      *struct {
				Status string `json:"status"`
			} `json:"status"`
			SupportsMultiPass bool `json:"supportsMultiPass"`
		} `json:"variants"`
	} `json:"families"`
}

type authorModelsResponse struct {
	Groups []struct {
		Group  string `json:"group"`
		Models []struct {
			ModelID       string `json:"modelId"`
			Name          string `json:"name"`
			SupportsTools bool   `json:"supportsTools"`
		} `json:"models"`
	} `json:"groups"`
}

func (a *App) modelsCommand() *cobra.Command {
	var author bool
	cmd := &cobra.Command{
		Use:   "models",
		Short: "List models the provider offers",
		Long: `List models the provider offers. A tilde (~) marks an estimate in credits per turn.
Actual charges can be higher or lower depending on usage. If the provider
only gives a range without a typical cost, the estimate is unavailable.
Use --json for the original catalog, including any pricing ranges.
Use --author for model IDs and series without prices or lanes.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.RequireAuth(); err != nil {
				return err
			}
			if author {
				var resp authorModelsResponse
				if err := a.Client().OpenGet(cmd.Context(), "/models", url.Values{"view": {"author"}}, &resp); err != nil {
					return err
				}
				if a.Out.JSON {
					return a.Out.JSONValue(resp)
				}
				rows := [][]string{}
				for _, g := range resp.Groups {
					for _, m := range g.Models {
						capLabel := "tools"
						if !m.SupportsTools {
							capLabel = "text-only"
						}
						rows = append(rows, []string{m.ModelID, clip(m.Name, 28), g.Group, capLabel})
					}
				}
				a.Out.Table([]string{"MODEL ID", "NAME", "GROUP", "CAPABILITY"}, rows)
				a.Out.Line("Use MODEL ID or GROUP in card.json model.prefer or contexts/<id>.json model.prefer (lanes are not allowed).")
				return nil
			}
			var raw json.RawMessage
			if err := a.Client().OpenGet(cmd.Context(), "/models", nil, &raw); err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(raw)
			}
			var groups []modelGroup
			if err := json.Unmarshal(raw, &groups); err != nil {
				return err
			}
			rows := [][]string{}
			for _, g := range groups {
				for _, f := range g.Families {
					for _, v := range f.Variants {
						status := ""
						if v.Status != nil {
							status = v.Status.Status
						}
						member := ""
						if v.IsMember {
							member = "member"
						}
						cost := strconv.Itoa(v.CostScore)
						if v.BillingType == "dynamic" || v.CostScore == 0 && v.EstMaxScore > 0 {
							cost = "unavailable"
							// Tier quotes and sample medians use estMinScore for a typical
							// turn. Formula and cache ranges only supply bounds.
							switch v.EstSource {
							case "model", "conversation", "agent", "role", "global":
								if v.EstMinScore != nil {
									cost = "~" + strconv.Itoa(*v.EstMinScore)
								}
							}
						}
						rows = append(rows, []string{v.Value, clip(v.Name, 28), g.Group, cost, member, v.Channel, status})
					}
				}
			}
			a.Out.Table([]string{"MODEL", "NAME", "GROUP", "COST/TURN", "PLAN", "LANE", "STATUS"}, rows)
			a.Out.Line("Costs are in credits per turn. A tilde (~) marks an estimate. Actual charges can be higher or lower depending on usage.")
			return nil
		},
	}
	cmd.Flags().BoolVar(&author, "author", false, "list model IDs and series valid for card/context model.prefer (omits lanes)")
	return cmd
}

func clip(s string, n int) string {
	r := []rune(strings.ReplaceAll(s, "\n", " "))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n-1]) + "…"
}

func flat(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case []any:
		parts := make([]string, 0, len(x))
		for _, e := range x {
			parts = append(parts, flat(e))
		}
		return strings.Join(parts, ", ")
	case map[string]any:
		if s := firstOf(x, "handle", "name", "id"); s != nil {
			return flat(s)
		}
		b, _ := json.Marshal(x)
		return string(b)
	default:
		return fmt.Sprint(x)
	}
}

func firstOf(m map[string]any, keys ...string) any {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil && v != "" {
			return v
		}
	}
	return nil
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
