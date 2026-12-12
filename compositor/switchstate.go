package compositor

import (
	"os"
	"path/filepath"
	"strings"
)

// lidStateFiles is where the kernel's ACPI button driver tells whether
// the lid is closed, as "state:      closed". A variable so that tests can
// point it elsewhere.
var lidStateFiles = "/proc/acpi/button/lid/*/state"

// lidState returns the lid's state as a switch state: "on" when closed,
// "off" when open, "" when no file tells.
func lidState() string {
	paths, _ := filepath.Glob(lidStateFiles)
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		if st := parseLidState(string(b)); st != "" {
			return st
		}
	}
	return ""
}

// parseLidState reads the contents of a lid state file.
func parseLidState(s string) string {
	f := strings.Fields(s)
	if len(f) != 2 || f[0] != "state:" {
		return ""
	}
	switch f[1] {
	case "closed":
		return "on"
	case "open":
		return "off"
	}
	return ""
}

// switchState returns the state of the switch named name, "on" or "off":
// the last toggle seen, else for the lid what the kernel tells; "" when
// unknown. libinput reports a switch only when it toggles, so a lid
// closed before ntw started is known only from the kernel.
func (s *Server) switchState(name string) string {
	if st, ok := s.switchStates[name]; ok {
		return st
	}
	if name == "lid" {
		return lidState()
	}
	return ""
}
