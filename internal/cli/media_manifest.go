package cli

import (
	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/game"
	"github.com/hearthroom/cli/internal/media"
)

func (a *App) mediaManifest() *cobra.Command {
	return &cobra.Command{
		Use:   "manifest [dir]",
		Short: "Generate the game asset manifest with local sizes and SHA-256 digests",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := dirArg(args)
			manifest, files, err := game.ScanAssets(dir, false)
			if err != nil {
				return err
			}
			if !a.Out.JSON && len(files) > 0 {
				report, _ := media.Report(files, nil, 0, false)
				a.Out.Note("%s", report)
			}
			if err := game.SaveAssets(dir, manifest); err != nil {
				return err
			}
			if a.Out.JSON {
				return a.Out.JSONValue(manifest)
			}
			a.Out.Line("Wrote %s with %d entries.", game.AssetFile, len(manifest.Assets))
			return nil
		},
	}
}
