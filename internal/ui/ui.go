package ui

import (
	"bufio"
	"fmt"
	"io"
	"megawork/cycles"
	"megawork/internal/bell"
	"os"
	"strings"
	"time"
)

type sessionUI struct {
	cycles.Session
}

func New(s cycles.Session) *sessionUI {
	return &sessionUI{s}
}

func (s *sessionUI) prepare() error {
	fmt.Printf("PREPARE: what am I trying to accomplish this session (%s)?", s.Duration())
	line, err := readline()
	if err != nil {
		return err
	}
	s.Prepare = line
	return s.Save()
}

func (s *sessionUI) plan(p *cycles.Period) error {
	fmt.Print("PLAN: what am I trying to accomplish this cycle? ")
	line, err := readline()
	if err != nil {
		return err
	}
	p.Plan = line
	return s.Save()
}

func (s *sessionUI) review(p *cycles.Period) error {
	fmt.Print("REVIEW: did i accomplish what I planned last cycle? ")
	line, err := readline()
	if err != nil {
		return err
	}
	p.Review = line
	return s.Save()
}

func (s *sessionUI) debrief() error {
	fmt.Print("DEBRIEF: How was this session? ")
	line, err := readline()
	if err != nil {
		return err
	}
	s.Debrief = line
	return s.Save()
}

func (ui *sessionUI) Loop() error {
	var oldState = cycles.StateReady

	for {
		state := ui.State()
		fmt.Printf("state:%s oldstate:%s\n", state, oldState)
		if state != oldState {
			go bell.Play("Frog")
		}
		oldState = state

		switch state {
		case cycles.StateReady, cycles.StateCycling:
			if ui.Prepare == "" {
				err := ui.prepare()
				if err != nil {
					return err
				}
			}

			lastWorkCycle := ui.LastWorkPeriod()
			fmt.Println("lastWorkCycle", lastWorkCycle)
			if lastWorkCycle != nil {
				if lastWorkCycle.Review == "" {
					err := ui.review(lastWorkCycle)
					if err != nil {
						return err
					}
				}
			}

			nextWorkCycle := ui.NextOrCurrentWorkPeriod()
			fmt.Println("nextWorkCycle", nextWorkCycle)
			if nextWorkCycle != nil {
				if nextWorkCycle.Plan == "" {
					err := ui.plan(nextWorkCycle)
					if err != nil {
						return err
					}
				}
			}
		case cycles.StateCompleted:
			fmt.Println("session is completed")
			if ui.Debrief == "" {
				err := ui.debrief()
				if err != nil {
					return err
				}
			}
			return nil
		}
		time.Sleep(1 * time.Second)
	}
	//return nil
}

func readline() (string, error) {
	reader := bufio.NewReader(os.Stdin)

	line, err := reader.ReadString('\n')
	if err != nil && err != io.EOF {
		return "", err
	}

	return strings.TrimSpace(line), nil
	// 	fmt.Println("You entered:", line)

	// 	if err == io.EOF {
	// 		fmt.Println("Reached end of input.")
	// 		break
	// 	}
	// }
}
