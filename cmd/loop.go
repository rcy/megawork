package cmd

import (
	"megawork/cycles"
	"megawork/internal/ui"

	"github.com/spf13/cobra"
)

var loopCmd = &cobra.Command{
	Use:   "loop",
	Short: "Run interactive loop",
	RunE: func(cmd *cobra.Command, args []string) error {
		session, err := cycles.LoadSession(defaultSessionFilename)
		if err != nil {
			return err
		}

		return ui.New(*session).Loop()
	},
}

func init() {
	rootCmd.AddCommand(loopCmd)
}
