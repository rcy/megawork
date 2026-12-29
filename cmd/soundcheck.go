package cmd

import (
	"fmt"
	"megawork/internal/bell"

	"github.com/spf13/cobra"
)

var soundcheckCmd = &cobra.Command{
	Use:   "soundcheck",
	Short: "Check the playback of sounds",
	RunE: func(cmd *cobra.Command, args []string) error {
		fmt.Println("starting playback...")
		err := bell.Play("Hero")
		if err != nil {
			return err
		}
		fmt.Println("starting playback...done")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(soundcheckCmd)

	// Here you will define your flags and configuration settings.

	// Cobra supports Persistent Flags which will work for this command
	// and all subcommands, e.g.:
	// soundcheckCmd.PersistentFlags().String("foo", "", "A help for foo")

	// Cobra supports local flags which will only run when this command
	// is called directly, e.g.:
	// soundcheckCmd.Flags().BoolP("toggle", "t", false, "Help message for toggle")
}
