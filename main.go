package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"megawork/internal/app"
	"megawork/internal/session"
	"megawork/internal/tui"
)

func defaultDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ".megawork"
	}
	return filepath.Join(home, ".megawork")
}

func main() {
	work := flag.Duration("work", session.DefaultWorkDuration, "length of a work cycle")
	breakDur := flag.Duration("break", session.DefaultBreakDuration, "length of a break between cycles")
	datadir := flag.String("datadir", defaultDataDir(), "directory for the event store")
	flag.Parse()

	a, err := app.Open(*datadir, *work, *breakDur)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer func() {
		if err := a.Close(); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
	}()

	p := tea.NewProgram(tui.New(a), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
