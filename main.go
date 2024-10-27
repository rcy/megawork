package main

import (
	"fmt"
	"log"
	"megawork/cycles"
	"os"
	"time"

	flag "github.com/spf13/pflag"
)

const defaultSessionFilename = "session.json"

var numCycles = flag.IntP("numcycles", "n", 1, "number of work cycles")

func main() {
	flag.Parse()
	cmd := flag.Arg(0)

	if cmd == "init" {
		_, err := cycles.NewSession(*numCycles, defaultSessionFilename)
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
		fmt.Printf("%#v\n", session)
	default:
		switch session.State {
		case cycles.StateReady:
			err := session.Print(os.Stdout)
			if err != nil {
				log.Fatal(err)
			}
		case cycles.StateWorking:
			cp := session.CurrentPeriod()
			if cp == nil {
				log.Fatal("no current period")
			}
			fmt.Println(cp)
		default:
			log.Fatalf("unhandled state: %s", session.State)
		}
	}
}
