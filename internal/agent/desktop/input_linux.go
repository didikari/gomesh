//go:build linux

package desktop

import (
	"fmt"
	"os"
	"os/exec"
	"sync"
	"unicode/utf8"

	"gomesh/internal/protocol"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

var (
	xConnMu sync.Mutex
	xConn   *xgb.Conn
	xRoot   xproto.Window
	xInited bool
)

var x11KeysymMap = map[string]string{
	" ":          "space",
	"Enter":      "Return",
	"Backspace":  "BackSpace",
	"Tab":        "Tab",
	"Escape":     "Escape",
	"Delete":     "Delete",
	"ArrowUp":    "Up",
	"ArrowDown":  "Down",
	"ArrowLeft":  "Left",
	"ArrowRight": "Right",
	"Home":       "Home",
	"End":        "End",
	"PageUp":     "Page_Up",
	"PageDown":   "Page_Down",
	"Shift":      "Shift_L",
	"Control":    "Control_L",
	"Alt":        "Alt_L",
	"Meta":       "Super_L",
	"CapsLock":   "Caps_Lock",
	"F1":         "F1",
	"F2":         "F2",
	"F3":         "F3",
	"F4":         "F4",
	"F5":         "F5",
	"F6":         "F6",
	"F7":         "F7",
	"F8":         "F8",
	"F9":         "F9",
	"F10":        "F10",
	"F11":        "F11",
	"F12":        "F12",
}

func mapKeyToX11Keysym(key string) (string, bool) {
	sym, ok := x11KeysymMap[key]
	return sym, ok
}

func getXConn() (*xgb.Conn, xproto.Window, error) {
	xConnMu.Lock()
	defer xConnMu.Unlock()

	if xInited && xConn != nil {
		return xConn, xRoot, nil
	}

	display := os.Getenv("DISPLAY")
	if display == "" {
		display = ":0"
		os.Setenv("DISPLAY", ":0")
	}

	c, err := xgb.NewConnDisplay(display)
	if err != nil {
		return nil, 0, err
	}

	if err := xtest.Init(c); err != nil {
		c.Close()
		return nil, 0, err
	}

	setup := xproto.Setup(c)
	screen := setup.DefaultScreen(c)
	xConn = c
	xRoot = screen.Root
	xInited = true

	return xConn, xRoot, nil
}

func injectInput(payload protocol.DesktopInputPayload) error {
	// 1. Try pure Go X11 / XTest protocol for pointer/mouse events
	if payload.Event != "keydown" && payload.Event != "keyup" {
		if c, root, err := getXConn(); err == nil && c != nil {
			switch payload.Event {
			case "mousemove":
				xtest.FakeInput(c, 6, 0, 0, root, int16(payload.X), int16(payload.Y), 0)
				return nil

			case "mousedown":
				btn := byte(1)
				if payload.Button == 2 {
					btn = 3 // X11 right click
				} else if payload.Button == 1 {
					btn = 2 // X11 middle click
				}
				xtest.FakeInput(c, 6, 0, 0, root, int16(payload.X), int16(payload.Y), 0)
				xtest.FakeInput(c, 4, btn, 0, root, int16(payload.X), int16(payload.Y), 0) // ButtonPress
				return nil

			case "mouseup":
				btn := byte(1)
				if payload.Button == 2 {
					btn = 3
				} else if payload.Button == 1 {
					btn = 2
				}
				xtest.FakeInput(c, 5, btn, 0, root, int16(payload.X), int16(payload.Y), 0) // ButtonRelease
				return nil

			case "click":
				btn := byte(1)
				if payload.Button == 2 {
					btn = 3
				} else if payload.Button == 1 {
					btn = 2
				}
				xtest.FakeInput(c, 6, 0, 0, root, int16(payload.X), int16(payload.Y), 0)
				xtest.FakeInput(c, 4, btn, 0, root, int16(payload.X), int16(payload.Y), 0)
				xtest.FakeInput(c, 5, btn, 0, root, int16(payload.X), int16(payload.Y), 0)
				return nil

			case "wheel":
				btn := byte(5) // Scroll down
				if payload.DeltaY < 0 {
					btn = 4 // Scroll up
				}
				if payload.X > 0 || payload.Y > 0 {
					xtest.FakeInput(c, 6, 0, 0, root, int16(payload.X), int16(payload.Y), 0)
				}
				xtest.FakeInput(c, 4, btn, 0, root, int16(payload.X), int16(payload.Y), 0)
				xtest.FakeInput(c, 5, btn, 0, root, int16(payload.X), int16(payload.Y), 0)
				return nil
			}
		}
	}

	// 2. Keyboard events & fallback via xdotool CLI
	return injectLinuxCLI(payload)
}

func injectLinuxCLI(payload protocol.DesktopInputPayload) error {
	path, err := exec.LookPath("xdotool")
	if err != nil {
		return nil
	}

	switch payload.Event {
	case "mousemove":
		_ = exec.Command(path, "mousemove", fmt.Sprint(int(payload.X)), fmt.Sprint(int(payload.Y))).Run()
	case "mousedown":
		btn := "1"
		if payload.Button == 2 {
			btn = "3"
		} else if payload.Button == 1 {
			btn = "2"
		}
		_ = exec.Command(path, "mousemove", fmt.Sprint(int(payload.X)), fmt.Sprint(int(payload.Y)), "mousedown", btn).Run()
	case "mouseup":
		btn := "1"
		if payload.Button == 2 {
			btn = "3"
		} else if payload.Button == 1 {
			btn = "2"
		}
		_ = exec.Command(path, "mousemove", fmt.Sprint(int(payload.X)), fmt.Sprint(int(payload.Y)), "mouseup", btn).Run()
	case "click":
		btn := "1"
		if payload.Button == 2 {
			btn = "3"
		} else if payload.Button == 1 {
			btn = "2"
		}
		_ = exec.Command(path, "mousemove", fmt.Sprint(int(payload.X)), fmt.Sprint(int(payload.Y)), "click", btn).Run()
	case "wheel":
		btn := "5"
		if payload.DeltaY < 0 {
			btn = "4"
		}
		_ = exec.Command(path, "mousemove", fmt.Sprint(int(payload.X)), fmt.Sprint(int(payload.Y)), "click", btn).Run()
	case "keydown":
		if payload.Key == "" {
			return nil
		}
		if sym, ok := mapKeyToX11Keysym(payload.Key); ok {
			_ = exec.Command(path, "keydown", sym).Run()
		} else if utf8.RuneCountInString(payload.Key) == 1 {
			_ = exec.Command(path, "type", "--clearmodifiers", "--delay", "0", "--", payload.Key).Run()
		}
	case "keyup":
		if payload.Key == "" {
			return nil
		}
		if sym, ok := mapKeyToX11Keysym(payload.Key); ok {
			_ = exec.Command(path, "keyup", sym).Run()
		}
	}
	return nil
}
