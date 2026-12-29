package cmd

import (
	"fmt"
	"megawork/cycles"
	"time"

	"github.com/spf13/cobra"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize a new work session",
	RunE: func(cmd *cobra.Command, args []string) error {
		durFlag := cmd.Flag("duration").Value.String()
		dur, err := time.ParseDuration(durFlag)
		if err != nil {
			return err
		}
		minDuration := time.Duration(1 * time.Minute)
		if dur < minDuration {
			return fmt.Errorf("duration must be at least %s", minDuration)
		}

		session, err := cycles.NewSession(dur)
		if err != nil {
			return err
		}
		fmt.Printf("created new %s session (%s)\n", dur, session.Filename())
		return nil
	},
}

func init() {
	rootCmd.AddCommand(initCmd)
	initCmd.Flags().StringP("duration", "d", "3h50m", "time to work (eg 2h, 90m)")
	//initCmd.MarkFlagRequired("duration")
}
