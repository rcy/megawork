package cmd

import (
	"megawork/cycles"
	"time"

	"github.com/spf13/cobra"
)

var startCmd = &cobra.Command{
	Use:   "start",
	Short: "Start a work session",
	RunE: func(cmd *cobra.Command, args []string) error {
		session, err := cycles.LoadSession(defaultSessionFilename)
		if err != nil {
			return err
		}
		err = session.Start(time.Now())
		if err != nil {
			return err
		}
		err = session.Save()
		if err != nil {
			return err
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(startCmd)
}
