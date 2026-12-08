//go:build darwin

package desktop

import (
	"fmt"
	"os/exec"
	"strings"
	"unicode/utf8"

	"gomesh/internal/protocol"
)

var darwinCliclickKeys = map[string]string{
	" ":          "kp:space",
	"Enter":      "kp:return",
	"Backspace":  "kp:delete",
	"Delete":     "kp:fwd-delete",
	"Tab":        "kp:tab",
	"Escape":     "kp:esc",
	"ArrowUp":    "kp:arrow-up",
	"ArrowDown":  "kp:arrow-down",
	"ArrowLeft":  "kp:arrow-left",
	"ArrowRight": "kp:arrow-right",
	"Home":       "kp:home",
	"End":        "kp:end",
	"PageUp":     "kp:page-up",
	"PageDown":   "kp:page-down",
}

var darwinKeyCodes = map[string]string{
	" ":          "49",
	"Enter":      "36",
	"Backspace":  "51",
	"Delete":     "117",
	"Tab":        "48",
	"Escape":     "53",
	"ArrowUp":    "126",
	"ArrowDown":  "125",
	"ArrowLeft":  "123",
	"ArrowRight": "124",
	"Home":       "115",
	"End":        "119",
	"PageUp":     "116",
	"PageDown":   "121",
}

func isModifierOnlyKey(key string) bool {
	switch key {
	case "Shift", "Control", "Alt", "Meta", "CapsLock", "NumLock", "ScrollLock", "OS":
		return true
	}
	return false
}

func injectInput(payload protocol.DesktopInputPayload) error {
	// 1. If cliclick is installed, it provides sub-millisecond native Quartz input injection
	if cliclickPath, err := exec.LookPath("cliclick"); err == nil {
		switch payload.Event {
		case "mousemove":
			return exec.Command(cliclickPath, fmt.Sprintf("m:%d,%d", int(payload.X), int(payload.Y))).Run()
		case "click", "mousedown":
			cmd := "c"
			if payload.Button == 2 {
				cmd = "rc"
			}
			return exec.Command(cliclickPath, fmt.Sprintf("%s:%d,%d", cmd, int(payload.X), int(payload.Y))).Run()
		case "wheel":
			dist := 5
			if payload.DeltaY > 0 {
				dist = -5
			}
			return exec.Command(cliclickPath, fmt.Sprintf("m:%d,%d", int(payload.X), int(payload.Y)), fmt.Sprintf("w:%d", dist)).Run()
		case "keydown":
			if payload.Key == "" || isModifierOnlyKey(payload.Key) {
				return nil
			}
			if kp, ok := darwinCliclickKeys[payload.Key]; ok {
				return exec.Command(cliclickPath, kp).Run()
			}
			if utf8.RuneCountInString(payload.Key) == 1 {
				return exec.Command(cliclickPath, fmt.Sprintf("t:%s", payload.Key)).Run()
			}
		}
		return nil
	}

	// 2. Fallback to built-in macOS osascript (standard on 100% of Macs)
	switch payload.Event {
	case "click", "mousedown":
		script := fmt.Sprintf(`tell application "System Events" to click at {%d, %d}`, int(payload.X), int(payload.Y))
		if payload.Button == 2 {
			script = fmt.Sprintf(`
				tell application "System Events"
					key down control
					click at {%d, %d}
					key up control
				end tell`, int(payload.X), int(payload.Y))
		}
		_ = exec.Command("osascript", "-e", script).Run()

	case "wheel":
		// osascript scroll simulation via key codes (PageUp / PageDown)
		keyCode := "121" // PageDown
		if payload.DeltaY < 0 {
			keyCode = "116" // PageUp
		}
		script := fmt.Sprintf(`tell application "System Events" to key code %s`, keyCode)
		_ = exec.Command("osascript", "-e", script).Run()

	case "keydown":
		if payload.Key == "" || isModifierOnlyKey(payload.Key) {
			return nil
		}
		if code, ok := darwinKeyCodes[payload.Key]; ok {
			script := fmt.Sprintf(`tell application "System Events" to key code %s`, code)
			_ = exec.Command("osascript", "-e", script).Run()
		} else if utf8.RuneCountInString(payload.Key) == 1 {
			escaped := strings.ReplaceAll(payload.Key, `\`, `\\`)
			escaped = strings.ReplaceAll(escaped, `"`, `\"`)
			script := fmt.Sprintf(`tell application "System Events" to keystroke "%s"`, escaped)
			_ = exec.Command("osascript", "-e", script).Run()
		}
	}

	return nil
}
