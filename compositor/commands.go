package compositor

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strconv"
	"strings"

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
		"version": {"version N", cmdVersion},
		"bind":    {"bind [--inhibited] KEYS COMMAND [ARGS...]", cmdBind},
		"unbind":  {"unbind KEYS", cmdUnbind},
		"bindings": {"bindings", func(s *Server, _ []string) (string, error) {
			var lines []string
			for _, b := range s.bindings {
				keys := b.keys
				if b.inhibited {
					keys = "--inhibited " + keys
				}
				lines = append(lines, keys+"\t"+strings.Join(b.args, " "))
			}
			return strings.Join(lines, "\n"), nil
		}},
		"set":                 {"set mod super|alt", cmdSet},
		"bindswitch":          {"bindswitch lid:on|lid:off|tablet:on|tablet:off COMMAND [ARGS...]", cmdBindSwitch},
		"shortcuts-inhibitor": {"shortcuts-inhibitor activate|deactivate|toggle", cmdShortcutsInhibitor},
		"keyboard":            {"keyboard xkb [layout L] [variant V] [options O] [model M] [rules R] | keyboard repeat RATE DELAY", cmdKeyboard},
		"touchpad": {"touchpad [accel -1..1] [tap on|off] [dwt on|off] [natural-scroll on|off]", func(s *Server, args []string) (string, error) {
			kv, err := keyValues(args, "accel", "tap", "dwt", "natural-scroll")
			if err != nil {
				return "", err
			}
			return "", s.setTouchpad(kv)
		}},
		"spawn":     {"spawn SHELL-COMMAND", cmdSpawn},
		"bar":       {"bar status-command [SHELL-COMMAND] | bar mode dock|hide|invisible|toggle", cmdBar},
		"tab":       {"tab next|prev|move left|move right|move workspace N", cmdTab},
		"workspace": {"workspace N|next|prev | workspace N name [NAME]", cmdWorkspace},
		"rule":      {"rule [app_id=REGEXP] [title=REGEXP] floating|tab|fullscreen|workspace N", cmdRule},
		"output":    {"output [NAME|* power on|off|toggle | NAME|* scale FACTOR]", cmdOutput},
		"rules": {"rules", func(s *Server, _ []string) (string, error) {
			var lines []string
			for _, r := range s.rules {
				lines = append(lines, r.text)
			}
			return strings.Join(lines, "\n"), nil
		}},
		"fullscreen": {"fullscreen [toggle|enable|disable]", cmdFullscreen},
		"floating":   {"floating [toggle|enable|disable]", cmdFloating},
		"close": {"close", func(s *Server, _ []string) (string, error) {
			s.closeView()
			return "", nil
		}},
		"exit": {"exit", func(s *Server, _ []string) (string, error) {
			s.Terminate()
			return "", nil
		}},
		"reload": {"reload", func(s *Server, _ []string) (string, error) {
			s.reload()
			return "", nil
		}},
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

func cmdVersion(_ *Server, args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("want one argument")
	}
	if args[0] != fmt.Sprint(ipc.Version) {
		return "", fmt.Errorf("ntwctl speaks protocol %s, ntw speaks %d; rebuild both", args[0], ipc.Version)
	}
	return "", nil
}

func cmdBind(s *Server, args []string) (string, error) {
	inhibited := len(args) > 0 && args[0] == "--inhibited"
	if inhibited {
		args = args[1:]
	}
	if len(args) < 2 {
		return "", fmt.Errorf("want keys and a command")
	}
	return "", s.bindWith(args[0], args[1:], inhibited)
}

func cmdUnbind(s *Server, args []string) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("want keys")
	}
	return "", s.unbind(args[0])
}

func cmdSet(s *Server, args []string) (string, error) {
	if len(args) != 2 || args[0] != "mod" {
		return "", fmt.Errorf("unknown setting")
	}
	m, ok := modNames[args[1]]
	if !ok {
		return "", fmt.Errorf("unknown modifier %q", args[1])
	}
	if s.modLocked {
		debugf("set mod %s ignored: -mod was given", args[1])
		return "", nil
	}
	s.mod = m
	return "", nil
}

func cmdRule(s *Server, args []string) (string, error) {
	r, err := parseRule(args)
	if err != nil {
		return "", err
	}
	s.rules = append(s.rules, r)
	return "", nil
}

func cmdWorkspace(s *Server, args []string) (string, error) {
	// "workspace N name NAME" names a workspace for the bar; without
	// NAME the name is removed.
	if len(args) >= 2 && args[1] == "name" {
		n, err := workspaceNumber(args[0])
		if err != nil {
			return "", err
		}
		s.wsNames[n-1] = strings.Join(args[2:], " ")
		s.updateBar()
		return "", nil
	}
	if len(args) != 1 {
		return "", fmt.Errorf("want a number, next or prev")
	}
	switch args[0] {
	case "next":
		s.stepWorkspace(1)
	case "prev":
		s.stepWorkspace(-1)
	default:
		n, err := workspaceNumber(args[0])
		if err != nil {
			return "", err
		}
		s.switchWorkspace(n)
	}
	return "", nil
}

// workspaceNumber parses a workspace number from 1 to numWorkspaces.
func workspaceNumber(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > numWorkspaces {
		return 0, fmt.Errorf("workspace wants a number from 1 to %d, not %q", numWorkspaces, s)
	}
	return n, nil
}

func cmdKeyboard(s *Server, args []string) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("want xkb or repeat")
	}
	switch args[0] {
	case "xkb":
		kv, err := keyValues(args[1:], "rules", "model", "layout", "variant", "options")
		if err != nil {
			return "", err
		}
		n := s.xkb
		n.set(kv)
		return "", s.setXKB(n)
	case "repeat":
		r, err := parseRepeat(args[1:])
		if err != nil {
			return "", err
		}
		s.setRepeat(r)
		return "", nil
	}
	return "", fmt.Errorf("want xkb or repeat, not %q", args[0])
}

func cmdSpawn(_ *Server, args []string) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("want a command")
	}
	spawn(strings.Join(args, " "))
	return "", nil
}

func cmdBar(s *Server, args []string) (string, error) {
	if len(args) == 0 {
		return "", fmt.Errorf("want status-command or mode")
	}
	switch args[0] {
	case "mode":
		if len(args) != 2 {
			return "", fmt.Errorf("want one mode")
		}
		return "", s.setBarMode(args[1])
	case "status-command":
		// Without a command, the status program is stopped.
		return "", s.setStatusCommand(strings.Join(args[1:], " "))
	}
	return "", fmt.Errorf("unknown bar command %q", args[0])
}

func cmdFloating(s *Server, args []string) (string, error) {
	v, ok := s.ws.focused()
	on, err := toggleArg(ok && s.ws.isFloat(v), args)
	if err != nil || !ok {
		return "", err
	}
	s.setFloating(v, on)
	return "", nil
}

func cmdFullscreen(s *Server, args []string) (string, error) {
	v, ok := s.ws.current().current()
	cur := ok && v.Fullscreen()
	on, err := toggleArg(cur, args)
	if err != nil || !ok {
		return "", err
	}
	s.setFullscreen(v, on)
	return "", nil
}

// toggleArg returns the state "fullscreen ARGS" or "floating ARGS" asks
// for when the current state is cur. No argument means toggle, as in sway.
func toggleArg(cur bool, args []string) (bool, error) {
	switch strings.Join(args, " ") {
	case "", "toggle":
		return !cur, nil
	case "enable":
		return true, nil
	case "disable":
		return false, nil
	}
	return cur, fmt.Errorf("want toggle, enable or disable, not %q", strings.Join(args, " "))
}

func cmdTab(s *Server, args []string) (string, error) {
	switch strings.Join(args, " ") {
	case "next":
		s.nextView()
	case "prev":
		s.prevView()
	case "move left":
		s.moveView(-1)
	case "move right":
		s.moveView(1)
	default:
		if len(args) == 3 && args[0] == "move" && args[1] == "workspace" {
			n, err := workspaceNumber(args[2])
			if err != nil {
				return "", err
			}
			s.moveViewToWorkspace(n)
			return "", nil
		}
		return "", fmt.Errorf("unknown tab command %q", strings.Join(args, " "))
	}
	return "", nil
}

// SetMod sets the binding modifier from the -mod flag. It wins over
// "set mod" in the init file, so a nested test session can use another
// modifier than the real session without editing the init file.
func (s *Server) SetMod(name string) error {
	m, ok := modNames[name]
	if !ok {
		return fmt.Errorf("unknown modifier %q (want super or alt)", name)
	}
	s.mod = m
	s.modLocked = true
	return nil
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
	s.wsNames = [numWorkspaces]string{}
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

// spawn runs cmd with sh -c and does not wait for it.
func spawn(cmd string) {
	c := exec.Command("/bin/sh", "-c", cmd)
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	if err := c.Start(); err != nil {
		log.Printf("ntw: %s: %v", cmd, err)
		return
	}
	go c.Wait() // reap the child
}
