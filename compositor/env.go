package compositor

import (
	"fmt"
	"os"
	"strings"

	"github.com/Shougo/ntw/ipc"
)

// ntw sets these itself; changing them would cut spawned programs off
// from this session.
var reservedEnv = []string{"WAYLAND_DISPLAY", ipc.SocketEnv}

func checkEnvName(name string) error {
	if name == "" || strings.ContainsAny(name, "=\x00") {
		return fmt.Errorf("bad variable name %q", name)
	}
	for _, r := range reservedEnv {
		if name == r {
			return fmt.Errorf("%s is set by ntw", name)
		}
	}
	return nil
}

// cmdSetenv sets a variable in ntw's own environment, which spawned
// programs, the status command and the init file on reload inherit. The
// init file cannot do this with export: its environment is a copy, and
// ntwctl sends only the command's words.
func cmdSetenv(_ *Server, args []string) (string, error) {
	if len(args) != 2 {
		return "", fmt.Errorf("want a name and a value")
	}
	if err := checkEnvName(args[0]); err != nil {
		return "", err
	}
	if strings.ContainsRune(args[1], 0) {
		return "", fmt.Errorf("bad value")
	}
	return "", os.Setenv(args[0], args[1])
}

func cmdUnsetenv(_ *Server, args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("want a name")
	}
	if err := checkEnvName(args[0]); err != nil {
		return "", err
	}
	return "", os.Unsetenv(args[0])
}
