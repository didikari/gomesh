//go:build !windows

package agent

import (
	"os"
	"syscall"
)

// restartSelf replaces the current agent process in-place with the newly updated binary.
// Keeping the same PID ensures systemd / launchd continue supervising the service seamlessly.
func restartSelf(execPath string) {
	_ = syscall.Exec(execPath, os.Args, os.Environ())
	// If syscall.Exec fails, exit non-zero so service manager restarts the new binary.
	os.Exit(1)
}
