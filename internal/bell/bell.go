package bell

import (
	"os/exec"
)

// var files = []string{
// 	"/System/Library/Sounds/Basso.aiff",
// 	"/System/Library/Sounds/Blow.aiff",
// 	"/System/Library/Sounds/Bottle.aiff",
// 	"/System/Library/Sounds/Frog.aiff",
// 	"/System/Library/Sounds/Funk.aiff",
// 	"/System/Library/Sounds/Glass.aiff",
// 	"/System/Library/Sounds/Hero.aiff",
// 	"/System/Library/Sounds/Morse.aiff",
// 	"/System/Library/Sounds/Ping.aiff",
// 	"/System/Library/Sounds/Pop.aiff",
// 	"/System/Library/Sounds/Purr.aiff",
// 	"/System/Library/Sounds/Sosumi.aiff",
// 	"/System/Library/Sounds/Submarine.aiff",
// 	"/System/Library/Sounds/Tink.aiff",
// }

func Play(sound string) error {
	cmd := exec.Command("afplay", "/System/Library/Sounds/"+sound+".aiff")
	if err := cmd.Run(); err != nil {
		return err
	}
	return nil
}
