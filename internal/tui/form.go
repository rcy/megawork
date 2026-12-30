package tui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type fieldKind int

const (
	fieldText fieldKind = iota
	fieldInt
	fieldBool
)

type fieldSpec struct {
	kind  fieldKind
	label string
}

type field struct {
	kind    fieldKind
	label   string
	input   textinput.Model
	checked bool
}

type form struct {
	fields []*field
	focus  int
	errMsg string
}

func newForm(specs []fieldSpec) *form {
	f := &form{}
	for _, s := range specs {
		fl := &field{kind: s.kind, label: s.label}
		if s.kind != fieldBool {
			ti := textinput.New()
			ti.Prompt = ""
			ti.CharLimit = 500
			ti.Width = 60
			fl.input = ti
		}
		f.fields = append(f.fields, fl)
	}
	if len(f.fields) > 0 && f.fields[0].kind != fieldBool {
		f.fields[0].input.Focus()
	}
	return f
}

// Update processes a message for the form. It reports whether the user
// submitted the form (enter on the last field).
func (f *form) Update(msg tea.Msg) (bool, tea.Cmd) {
	if key, ok := msg.(tea.KeyMsg); ok {
		switch key.String() {
		case "tab":
			f.move(1)
			return false, nil
		case "shift+tab":
			f.move(-1)
			return false, nil
		case "enter":
			if f.focus == len(f.fields)-1 {
				return true, nil
			}
			f.move(1)
			return false, nil
		}
		fl := f.fields[f.focus]
		if fl.kind == fieldBool {
			switch key.String() {
			case "y", "Y":
				fl.checked = true
				f.errMsg = ""
			case "n", "N":
				fl.checked = false
				f.errMsg = ""
			case " ", "x", "left", "right", "h", "l":
				fl.checked = !fl.checked
				f.errMsg = ""
			}
			return false, nil
		}
	}
	fl := f.fields[f.focus]
	if fl.kind == fieldText || fl.kind == fieldInt {
		var cmd tea.Cmd
		fl.input, cmd = fl.input.Update(msg)
		f.errMsg = ""
		return false, cmd
	}
	return false, nil
}

func (f *form) move(delta int) {
	if f.fields[f.focus].kind != fieldBool {
		f.fields[f.focus].input.Blur()
	}
	f.focus = (f.focus + delta + len(f.fields)) % len(f.fields)
	if f.fields[f.focus].kind != fieldBool {
		f.fields[f.focus].input.Focus()
	}
}

func (f *form) text(i int) string {
	return strings.TrimSpace(f.fields[i].input.Value())
}

func (f *form) integer(i int) (int, error) {
	s := f.text(i)
	if s == "" {
		return 0, fmt.Errorf("%s is required (0-10)", f.fields[i].label)
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("%s must be a number from 0 to 10", f.fields[i].label)
	}
	if n < 0 || n > 10 {
		return 0, fmt.Errorf("%s must be between 0 and 10", f.fields[i].label)
	}
	return n, nil
}

func (f *form) boolean(i int) bool {
	return f.fields[i].checked
}

func (f *form) View() string {
	var b strings.Builder
	for i, fl := range f.fields {
		label := fl.label
		if fl.kind == fieldInt {
			label += " (0-10)"
		}
		if i == f.focus {
			b.WriteString(focusedLabelStyle.Render("› "+label) + "\n")
		} else {
			b.WriteString(labelStyle.Render("  "+label) + "\n")
		}
		if fl.kind == fieldBool {
			yesStyle, noStyle := toggleOffStyle, toggleOnStyle
			if fl.checked {
				yesStyle, noStyle = toggleOnStyle, toggleOffStyle
			}
			b.WriteString("    " + yesStyle.Render("yes") + " " + noStyle.Render("no") + "\n")
		} else if i == f.focus {
			b.WriteString("    " + fl.input.View() + "\n")
		} else if v := fl.input.Value(); v != "" {
			b.WriteString("    " + valueStyle.Render(v) + "\n")
		} else {
			b.WriteString("    " + faintStyle.Render("(blank)") + "\n")
		}
		b.WriteString("\n")
	}
	if f.errMsg != "" {
		b.WriteString(errStyle.Render("error: "+f.errMsg) + "\n")
	}
	return b.String()
}
