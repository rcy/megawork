package cmd

import (
	"megawork/cycles"
	"os"

	"github.com/spf13/cobra"
)

var showCmd = &cobra.Command{
	Use:   "show",
	Short: "Show the current work session",
	RunE: func(cmd *cobra.Command, args []string) error {
		session, err := cycles.LoadSession(defaultSessionFilename)
		if err != nil {
			return err
		}
		err = session.Print(os.Stdout)
		if err != nil {
			return err
		}

		// switch session.State() {
		// case cycles.StateReady, cycles.StateCompleted:
		// 	fmt.Println(session.State())
		// 	err := session.Print(os.Stdout)
		// 	if err != nil {
		// 		return err
		// 	}
		// case cycles.StateCycling:
		// 	cp := session.CurrentPeriod()
		// 	if cp == nil {
		// 		return errors.New("no current period")
		// 	}
		// 	fmt.Println(cp)
		// default:
		// 	return fmt.Errorf("unhandled state: %s", session.State())
		// }
		return nil
	},
}

func init() {
	rootCmd.AddCommand(showCmd)
}
