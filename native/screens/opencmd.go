package screens

import "os/exec"

// openCommand returns the program and arguments that hand one target (an
// already validated web address, or an absolute file path) to the system's
// default handler. The target is always one argument and never goes through a
// shell. goos is a parameter so tests can check every platform.
func openCommand(goos, target string) (name string, args []string) {
	switch goos {
	case "darwin":
		return "open", []string{target}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", target}
	default: // linux and the other unixes
		return "xdg-open", []string{target}
	}
}

// openCmd builds the command for the running system.
func openCmd(goos, target string) *exec.Cmd {
	name, args := openCommand(goos, target)
	return exec.Command(name, args...)
}
