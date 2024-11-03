package main

import (
	"bufio"
	"fmt"
	"io"
	"log"
	"megawork/bell"
	"megawork/cycles"
	"os"
	"os/exec"
	"strings"
	"time"

	flag "github.com/spf13/pflag"
)

const defaultSessionFilename = "session.json"

var numCycles = flag.IntP("numcycles", "n", 1, "number of work cycles")

func main() {
	flag.Parse()
	cmd := flag.Arg(0)

	if cmd == "init" {
		fmt.Println("how long do want to work (2h, 30m, etc)? ")
		line, err := readline()
		if err != nil {
			log.Fatal(err)
		}
		dur, err := time.ParseDuration(line)
		if err != nil {
			log.Fatal(err)
		}
		_, err = cycles.NewSession(dur, defaultSessionFilename)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println("created new session")
		return
	}

	session, err := cycles.LoadSession(defaultSessionFilename)
	if err != nil {
		log.Fatal(err)
	}
	ui := SessionUI{*session}

	switch cmd {
	case "start":
		err := session.Start(time.Now())
		if err != nil {
			log.Fatal(err)
		}
		err = session.Save()
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println("session started")
	case "schedule":
		err := session.Print(os.Stdout)
		if err != nil {
			log.Fatal(err)
		}
	case "dump":
		fmt.Println(session.EndAt())
		fmt.Printf("%#v\n", session)
	case "loop":
		ui.loop()
	case "edit":
		editor := os.Getenv("EDITOR")
		if editor == "" {
			fmt.Println("The $EDITOR environment variable is not set")
			return
		}
		cmd := exec.Command(editor, "session.json")
		cmd.Stdin = os.Stdin
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		err := cmd.Run()
		if err != nil {
			log.Fatal(err)
		}
	case "bell":
		bell.Play("Hero")
	default:
		switch session.State() {
		case cycles.StateReady, cycles.StateCompleted:
			fmt.Println(session.State())
			err := session.Print(os.Stdout)
			if err != nil {
				log.Fatal(err)
			}
		case cycles.StateCycling:
			cp := session.CurrentPeriod()
			if cp == nil {
				log.Fatal("no current period")
			}
			fmt.Println(cp)
		default:
			log.Fatalf("unhandled state: %s", session.State())
		}
	}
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

type SessionUI struct {
	cycles.Session
}

func (s *SessionUI) prepare() error {
	fmt.Printf("PREPARE: what am I trying to accomplish this session (%s)?", s.Duration())
	line, err := readline()
	if err != nil {
		return err
	}
	s.Prepare = line
	return s.Save()
}

func (s *SessionUI) plan(p *cycles.Period) error {
	fmt.Print("PLAN: what am I trying to accomplish this cycle? ")
	line, err := readline()
	if err != nil {
		return err
	}
	p.Plan = line
	return s.Save()
}

func (s *SessionUI) review(p *cycles.Period) error {
	fmt.Print("REVIEW: did i accomplish what I planned last cycle? ")
	line, err := readline()
	if err != nil {
		return err
	}
	p.Review = line
	return s.Save()
}

func (s *SessionUI) debrief() error {
	fmt.Print("DEBRIEF: How was this session? ")
	line, err := readline()
	if err != nil {
		return err
	}
	s.Debrief = line
	return s.Save()
}

func (ui *SessionUI) loop() error {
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
		}
		time.Sleep(1 * time.Second)
	}
	return nil
}
