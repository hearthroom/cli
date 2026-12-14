package cli

import (
	"github.com/spf13/cobra"

	"github.com/hearthroom/cli/internal/game"
)

func (a *App) mediaManifest() *cobra.Command {
	return &cobra.Command{
		Use:   "manifest [dir]",
		Short: "Generate the game asset manifest with local sizes and SHA-256 digests",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dir := dirArg(args)
			manifest, err := game.Manifest(dir)
			if err != nil {
				return err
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
