package tui

import (
	"encoding/base64"
	"fmt"
	"math"
	"strings"
	"time"
)

// OSC 7501 is the program-status protocol understood by herdr (herdr-core).
// Format: ESC ] 7501 ; state=<state>[:app=<app>][:msg=<base64>] ESC \
func oscStatus(state, msg string) string {
	body := "state=" + state + ":app=megawork"
	if msg != "" {
		body += ":msg=" + base64.StdEncoding.EncodeToString([]byte(msg))
	}
	return "\x1b]7501;" + body + "\x1b\\"
}

// oscClear tells herdr the program no longer has a status (used on exit).
func oscClear() string {
	return "\x1b]7501;state=clear\x1b\\"
}

// oscTitle sets the terminal title (OSC 0). Herdr shows it in the tab bar and,
// for unnamed tabs, as the agent's label in the sidebar.
func oscTitle(title string) string {
	title = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, title)
	return "\x1b]0;" + title + "\x07"
}

// minutesLeft formats remaining time as whole minutes, rounded up so a running
// phase shows 30m..1m rather than starting at 29m.
func minutesLeft(remaining time.Duration) string {
	m := int(math.Ceil(remaining.Minutes()))
	if m < 0 {
		m = 0
	}
	return fmt.Sprintf("%dm", m)
}

// timeLeft formats remaining time as minutes and seconds (e.g. "28m30s").
func timeLeft(remaining time.Duration) string {
	if remaining < 0 {
		remaining = 0
	}
	secs := int(math.Ceil(remaining.Seconds()))
	return fmt.Sprintf("%dm%ds", secs/60, secs%60)
}
