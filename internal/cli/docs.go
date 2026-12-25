package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/output"
	"github.com/hearthroom/cli/internal/stagedocs"
)

func init() {
	extraCommands = append(extraCommands, func(a *App) []*cobra.Command { return []*cobra.Command{a.docsCommand()} })
}

func (a *App) docsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "docs",
		Short: "Read the reference documentation offline",
	}
	cmd.AddCommand(a.docsStageCommand())
	return cmd
}

func (a *App) docsStageCommand() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use:   "stage [topic | function | event]",
		Short: "Read the Stage API: what a card's rules, styles and scripts can use on the chat page",
		Long: `Print the Stage API as Markdown. It describes every sdk function and event with
its parameters, errors, limits and an example, the parts of the page with
guaranteed names, and what display rules and card styles can do.

Without an argument the command lists the topics. The text belongs to this
version of the command line tool and needs no network. The current text is at
https://sukisuki.ai/en/developers/stage.`,
		Example: `  hearthroom docs stage
  hearthroom docs stage saves
  hearthroom docs stage sdk.save.set
  hearthroom docs stage message:done
  hearthroom docs stage --all > stage-api.md`,
		Args: func(cmd *cobra.Command, args []string) error {
			if all && len(args) > 0 {
				return output.Exit(2, fmt.Errorf("give a name or --all, not both"))
			}
			return cobra.MaximumNArgs(1)(cmd, args)
		},
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
			return stageNames(), cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(_ *cobra.Command, args []string) error {
			if all {
				return a.printStageText("", stageText())
			}
			if len(args) == 0 {
				return a.printStageTopics()
			}
			return a.printStageName(args[0])
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "print all topics in one text")
	return cmd
}

func stageText() string {
	var b strings.Builder
	for i, t := range stagedocs.Topics() {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(stagedocs.Page(t.Name))
	}
	return b.String()
}

func stageNames() []string {
	var out []string
	for _, t := range stagedocs.Topics() {
		out = append(out, t.Name)
	}
	for _, it := range stagedocs.Items() {
		out = append(out, it.Name)
	}
	return out
}

func (a *App) printStageTopics() error {
	topics := stagedocs.Topics()
	if a.Out.JSON {
		return a.Out.JSONValue(map[string]any{"topics": topics})
	}
	for _, t := range topics {
		a.Out.Line("%-15s %s\n%-15s %s", t.Name, t.Title, "", t.Summary)
	}
	a.Out.Line("\nRead a topic with `hearthroom docs stage <topic>`, or one function with\n`hearthroom docs stage sdk.save.set`.")
	return nil
}

func (a *App) printStageText(name, text string) error {
	if a.Out.JSON {
		return a.Out.JSONValue(map[string]string{"name": name, "content": text})
	}
	a.Out.Line("%s", strings.TrimRight(text, "\n"))
	return nil
}

// printStageName accepts a topic, an event, a function with or without `sdk.`
// and the brackets, the way it stands in a script, or a name from a table such
// as an error code.
func (a *App) printStageName(arg string) error {
	name, _, _ := strings.Cut(strings.TrimSpace(arg), "(")
	for _, t := range stagedocs.Topics() {
		if t.Name != name {
			continue
		}
		if a.Out.JSON {
			return a.Out.JSONValue(struct {
				stagedocs.Topic
				Content string `json:"content"`
			}{t, stagedocs.Page(name)})
		}
		return a.printStageText(name, stagedocs.Page(name))
	}
	for _, full := range []string{name, "sdk." + name} {
		if it, ok := stagedocs.Entry(full); ok {
			if a.Out.JSON {
				return a.Out.JSONValue(it)
			}
			return a.printStageText(full, it.Content)
		}
	}
	if it, ok := stagedocs.Row(name); ok {
		if a.Out.JSON {
			return a.Out.JSONValue(it)
		}
		return a.printStageText(name, it.Content)
	}
	msg := fmt.Sprintf("the Stage API has no %q", arg)
	if near := nearStageNames(name); len(near) > 0 {
		msg += "; it has " + strings.Join(near, ", ")
	}
	return output.Exit(1, fmt.Errorf("%s. `hearthroom docs stage` lists the topics", msg))
}

// nearStageNames finds the entries of the same group (sdk.save.put gives the
// sdk.save functions), or else the names that contain the word.
func nearStageNames(name string) []string {
	bare := strings.ToLower(strings.TrimPrefix(name, "sdk."))
	names := stageNames()
	pick := func(match func(string) bool) []string {
		return slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !match(strings.ToLower(n)) })
	}
	var out []string
	if i := strings.LastIndexAny(bare, ".:"); i > 0 {
		group := bare[:i+1]
		out = pick(func(n string) bool { return strings.HasPrefix(strings.TrimPrefix(n, "sdk."), group) })
	}
	if len(out) == 0 && bare != "" {
		out = pick(func(n string) bool { return strings.Contains(n, bare) })
	}
	return out[:min(len(out), 12)]
}
