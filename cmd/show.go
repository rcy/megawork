package cmd

import (
	"errors"
	"fmt"
	"log"
	"megawork/cycles"
	"os"

	"github.com/spf13/cobra"
)

var showCmd = &cobra.Command{
	Use:   "show",
	Short: "Show the current work session",
	Run: func(cmd *cobra.Command, args []string) {
		session, err := cycles.LoadSession()
		if err != nil {
			if errors.Is(err, cycles.ErrNoSessions) {
				fmt.Fprintln(os.Stderr, "no initialized session")
				return
			}
			log.Fatal(err)
		}
		err = session.Print(os.Stdout)
		if err != nil {
			log.Fatal(err)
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
	},
}

func init() {
	rootCmd.AddCommand(showCmd)
}
