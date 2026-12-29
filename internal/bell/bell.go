package bell

import "os/exec"

// Play plays a macOS system sound (afplay). Failures are ignored by callers on
// platforms without afplay.
func Play(sound string) error {
	cmd := exec.Command("afplay", "/System/Library/Sounds/"+sound+".aiff")
	return cmd.Run()
}
