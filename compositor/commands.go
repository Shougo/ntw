package compositor

import (
	"fmt"
	"log"
	"os"
	"os/exec"

	"github.com/Shougo/ntw/internal/tabs"
	"github.com/Shougo/ntw/ipc"
)

// A command is what ntwctl sends and what a key binding runs. It returns
// text for ntwctl to print.
type command struct {
	usage string
	run   func(s *Server, args []string) (string, error)
}

var commands map[string]command

func init() {
	// Assigned in init because "bind" refers to the commands table.
	commands = map[string]command{
		"version":             {"version N", cmdVersion},
		"bind":                {"bind [--inhibited] KEYS COMMAND [ARGS...]", cmdBind},
		"unbind":              {"unbind KEYS", cmdUnbind},
		"bindings":            {"bindings", cmdBindings},
		"bindswitch":          {"bindswitch lid:on|lid:off|tablet:on|tablet:off COMMAND [ARGS...]", cmdBindSwitch},
		"set":                 {"set mod super|alt", cmdSet},
		"shortcuts-inhibitor": {"shortcuts-inhibitor activate|deactivate|toggle", cmdShortcutsInhibitor},
		"keyboard":            {"keyboard xkb [layout L] [variant V] [options O] [model M] [rules R] | keyboard repeat RATE DELAY", cmdKeyboard},
		"touchpad":            {"touchpad [accel -1..1] [tap on|off] [dwt on|off] [natural-scroll on|off]", cmdTouchpad},
		"output":              {"output [NAME|* power on|off|toggle | NAME|* scale FACTOR | NAME|* tearing on|off | NAME primary | NAME|* enable|disable]", cmdOutput},
		"bar":                 {"bar status-command [SHELL-COMMAND] | bar mode dock|hide|invisible|toggle | bar font [FAMILY[, FAMILY...]] [SIZE]", cmdBar},
		"rule":                {"rule [app_id=REGEXP] [title=REGEXP] floating|tab|fullscreen|workspace N|tearing on|off", cmdRule},
		"rules":               {"rules", cmdRules},
		"spawn":               {"spawn [--workspace N] [--app-id ID] [--floating] [--no-focus] SHELL-COMMAND", cmdSpawn},
		"session":             {"session [autosave [FILE]]", cmdSession},
		"setenv":              {"setenv NAME VALUE", cmdSetenv},
		"unsetenv":            {"unsetenv NAME", cmdUnsetenv},
		"tab":                 {"tab next|prev|move left|move right|move workspace N", cmdTab},
		"workspace":           {"workspace N|next|prev | workspace N name [NAME]", cmdWorkspace},
		"fullscreen":          {"fullscreen [toggle|enable|disable]", cmdFullscreen},
		"floating":            {"floating [toggle|enable|disable]", cmdFloating},
		"close":               {"close", cmdClose},
		"exit":                {"exit", cmdExit},
		"reload":              {"reload", cmdReload},
		"latency":             {"latency start FILE | latency stop", cmdLatency},
	}
}

// runCommand runs one command. It must run on the event loop thread.
func (s *Server) runCommand(args []string) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("no command")
	}
	c, ok := commands[args[0]]
	if !ok {
		return "", fmt.Errorf("unknown command %q", args[0])
	}
	out, err := c.run(s, args[1:])
	if err != nil {
		return out, fmt.Errorf("%v (usage: %s)", err, c.usage)
	}
	return out, nil
}

// runBound runs the command bound to a key or a switch. Nobody waits for
// an answer, so an error goes to the log.
func (s *Server) runBound(trigger string, args []string) {
	if _, err := s.runCommand(args); err != nil {
		log.Printf("ntw: %s: %v", trigger, err)
	}
}

func cmdVersion(_ *Server, args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("want one argument")
	}
	if args[0] != fmt.Sprint(ipc.Version) {
		return "", fmt.Errorf("ntwctl speaks protocol %s, ntw speaks %d; rebuild both", args[0], ipc.Version)
	}
	return "", nil
}

// SetInit sets the init file run at startup and by "reload". With an
// empty path or a missing file ntw has no key bindings: every binding
// comes from an init file, so none is hidden in ntw itself. To try ntw
// without writing one, pass -c examples/init-nested.
func (s *Server) SetInit(path string) {
	s.initPath = path
}

// RunInit runs the init file. Call it once the IPC socket is listening:
// the init file talks to ntw through it.
func (s *Server) RunInit() {
	s.runInit(false)
}

// reload forgets the bindings and runs the init file again, with
// NTW_RELOAD=1 so it can skip starting programs a second time.
func (s *Server) reload() {
	s.bindings = nil
	s.switchBindings = nil
	s.rules = nil
	s.wsNames = [tabs.NumWorkspaces]string{}
	s.runInit(true)
}

func (s *Server) runInit(reload bool) {
	if s.initPath == "" {
		log.Printf("ntw: no init file; no key bindings (Ctrl+Alt+F1..F12 still switch VTs)")
		return
	}
	if _, err := os.Stat(s.initPath); err != nil {
		log.Printf("ntw: no init file (%v); no key bindings (Ctrl+Alt+F1..F12 still switch VTs)", err)
		return
	}
	cmd := exec.Command(s.initPath)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	cmd.Env = os.Environ()
	if reload {
		cmd.Env = append(cmd.Env, "NTW_RELOAD=1")
	}
	// Do not wait here: the init file sends commands back to ntw, which
	// are run by this same event loop.
	if err := cmd.Start(); err != nil {
		log.Printf("ntw: init: %v", err)
		return
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("ntw: init: %v", err)
		}
	}()
}

// Spawn runs cmd with sh -c and does not wait for it.
func Spawn(cmd string) {
	if _, err := startShell(cmd); err != nil {
		log.Printf("ntw: %s: %v", cmd, err)
	}
}

// startShell runs cmd with sh -c, does not wait for it, and returns the
// shell's process ID.
func startShell(cmd string) (int, error) {
	c := exec.Command("/bin/sh", "-c", cmd)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Start(); err != nil {
		return 0, err
	}
	go c.Wait() // reap the child
	return c.Process.Pid, nil
}

func cmdExit(s *Server, _ []string) (string, error) {
	s.Terminate()
	return "", nil
}

func cmdReload(s *Server, _ []string) (string, error) {
	s.reload()
	return "", nil
}

// cmdLatency starts or stops measuring input latency into a file (see
// latencyLog).
func cmdLatency(s *Server, args []string) (string, error) {
	switch {
	case len(args) == 2 && args[0] == "start":
		if s.lat != nil {
			return "", fmt.Errorf("already measuring; stop first")
		}
		f, err := os.Create(args[1])
		if err != nil {
			return "", err
		}
		s.lat = newLatencyLog(f)
		return "", nil
	case len(args) == 1 && args[0] == "stop":
		if s.lat == nil {
			return "", fmt.Errorf("not measuring")
		}
		l := s.lat
		s.lat = nil
		return l.close()
	}
	return "", fmt.Errorf("want start FILE or stop")
}
