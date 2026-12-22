package compositor

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/Shougo/ntw/internal/tabs"
)

// sessionHeader starts the output of "session".
const sessionHeader = `#!/bin/sh
# The windows of ntw, as "ntwctl session" found them. Running this file
# starts the programs again and puts their windows back in place.
#
# The commands are those of the running programs, or of the "ntwctl spawn"
# that placed the window. Check them, and delete the windows you do not
# want: a program that opens its own windows again, such as a browser,
# needs only one line.
`

// cmdSession prints the session, or keeps it in a file while ntw runs.
func cmdSession(s *Server, args []string) (string, error) {
	switch {
	case len(args) == 0:
		return s.sessionScript(), nil
	case args[0] == "autosave" && len(args) <= 2:
		if len(args) == 2 && !filepath.IsAbs(args[1]) {
			return "", fmt.Errorf("want an absolute path, not %q", args[1])
		}
		s.autosave.stop()
		s.autosave = nil
		if len(args) == 1 {
			return "", nil
		}
		s.autosave = newAutosave(s, args[1])
		return "", s.autosave.save()
	}
	return "", fmt.Errorf("want nothing or autosave")
}

// sessionScript returns a shell script that starts the programs of the open
// windows again, each with a "spawn" that puts its window on the same
// workspace, the tabs in the same order. Only what is outside a program is
// kept: what it shows (pages, files, a shell's output) is its own matter.
//
// Dialogs are left out, and so are windows pinned to another output, which
// belong to no workspace.
func (s *Server) sessionScript() string {
	var b strings.Builder
	b.WriteString(sessionHeader)
	seen := map[int]bool{}
	add := func(v View, n int, current bool) {
		if v.Dialog() {
			return
		}
		pid := v.PID()
		b.WriteString("\n# " + comment(v.Title()) + "\n")
		// The command of a "spawn" may have been corrected by hand.
		cmd := s.launches.commands[v]
		if cmd == "" && seen[pid] && pid != 0 {
			b.WriteString("# (another window of a program above)\n")
		}
		seen[pid] = true
		if cmd == "" {
			cmd = processCommand(pid)
		}
		if cmd == "" {
			b.WriteString("# The command is not known; fill it in.\n# ")
			cmd = "COMMAND"
		}
		fmt.Fprintf(&b, "ntwctl spawn --workspace %d", n)
		if id := v.AppID(); id != "" {
			b.WriteString(" --app-id " + shellQuote(id))
		}
		if v.Floating() {
			b.WriteString(" --floating")
		} else if !current {
			b.WriteString(" --no-focus")
		}
		b.WriteString(" " + shellQuote(cmd) + "\n")
	}
	for n := 1; n <= tabs.NumWorkspaces; n++ {
		t := s.ws.Tabs(n)
		cur, _ := t.Current()
		for _, v := range t.Items() {
			add(v, n, v == cur)
		}
		for _, v := range s.ws.Floats(n) {
			add(v, n, false)
		}
	}
	fmt.Fprintf(&b, "\nntwctl workspace %d", s.ws.Number())
	return b.String()
}

// comment makes a title fit on one line of a comment.
func comment(title string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, title)
}

// processCommand returns a shell command that starts process pid again, or
// "" when it cannot tell.
func processCommand(pid int) string {
	if pid == 0 {
		return ""
	}
	dir := filepath.Join("/proc", strconv.Itoa(pid))
	line, err := os.ReadFile(filepath.Join(dir, "cmdline"))
	if err != nil {
		return ""
	}
	// Either is empty when it cannot be read.
	exe, _ := os.Readlink(filepath.Join(dir, "exe"))
	cwd, _ := os.Readlink(filepath.Join(dir, "cwd"))
	own, _ := os.Getwd()
	if cwd == own {
		cwd = ""
	}
	return commandLine(string(line), exe, cwd)
}

// commandLine is processCommand for the contents of /proc/PID/cmdline, the
// program's file and its working directory, "" when it is ntw's own.
func commandLine(cmdline, exe, cwd string) string {
	args := strings.Split(strings.TrimSuffix(cmdline, "\x00"), "\x00")
	if strings.TrimSpace(args[0]) == "" {
		return ""
	}
	// X11 windows all belong to xwayland-satellite, not to the program.
	if filepath.Base(args[0]) == "xwayland-satellite" {
		return ""
	}
	// Some programs, such as Chromium, rewrite their command line as one
	// string, with spaces between the words.
	if len(args) == 1 && args[0] != exe {
		args = strings.Fields(args[0])
	}
	// "./prog" means nothing in another directory.
	if strings.Contains(args[0], "/") && args[0][0] != '/' && exe != "" {
		args[0] = exe
	}
	for i, a := range args {
		args[i] = shellQuote(a)
	}
	cmd := strings.Join(args, " ")
	// Daemons go to /; that says nothing about how to start them.
	if cwd != "" && cwd != "/" {
		cmd = "cd " + shellQuote(cwd) + " && " + cmd
	}
	return cmd
}

// shellQuote quotes s for sh where it needs it.
func shellQuote(s string) string {
	safe := func(r rune) bool {
		return r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("@%+=:,./_-", r))
	}
	if s != "" && strings.IndexFunc(s, func(r rune) bool { return !safe(r) }) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
