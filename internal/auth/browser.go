package auth

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// openBrowser tries to open url in the system browser. An error only means
// the user has to open the printed URL by hand.
func openBrowser(url string) error {
	if isWSL() {
		// Linux tools inside WSL usually cannot reach the Windows browser.
		return errors.New("running under WSL: open the URL by hand")
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Start()
}

func isWSL() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	if os.Getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	v, err := os.ReadFile("/proc/version")
	return err == nil && strings.Contains(strings.ToLower(string(v)), "microsoft")
}
