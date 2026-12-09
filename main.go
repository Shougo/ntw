// ntw is a Wayland compositor that shows one fullscreen window at a time.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/Shougo/ntw/compositor"
	"github.com/Shougo/ntw/version"
)

func main() {
	debug := flag.Bool("d", false, "enable wlroots debug logging")
	startup := flag.String("s", "", "command to run with sh -c after startup")
	mod := flag.String("mod", "", "modifier of the key bindings, super or alt; overrides \"set mod\" in the init file")
	initPath := flag.String("c", defaultInitPath(), "init file run at startup and by reload; without one ntw has no key bindings")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("ntw", version.String())
		return
	}
	// In the journal, so a log in a bug report says which build it was.
	log.Printf("ntw: ntw %s starting", version.String())

	compositor.SetDebug(*debug)

	s, err := compositor.NewServer()
	if err != nil {
		log.Fatalf("ntw: %v", err)
	}
	if *mod != "" {
		if err := s.SetMod(*mod); err != nil {
			s.Destroy()
			log.Fatalf("ntw: %v", err)
		}
	}
	s.SetInit(*initPath)

	sock, err := s.Start()
	if err != nil {
		s.Destroy()
		log.Fatalf("ntw: %v", err)
	}
	// When nested, keep the parent's display for programs that need to
	// reach the parent session, such as examples/clipboard-from-parent.
	if parent := os.Getenv("WAYLAND_DISPLAY"); parent != "" {
		os.Setenv("NTW_PARENT_WAYLAND_DISPLAY", parent)
	}
	os.Setenv("WAYLAND_DISPLAY", sock)
	// ntw starts no X server itself. Without this, clients inherit
	// DISPLAY from the parent session and open their windows there
	// instead. To run X11 programs, start xwayland-satellite from the
	// init file and set DISPLAY with "ntwctl setenv".
	os.Unsetenv("DISPLAY")
	// Login managers set these from ntw.desktop, but not all do, and a
	// session started from a TTY has none. xdg-desktop-portal picks its
	// backends by XDG_CURRENT_DESKTOP: "wlroots" selects
	// xdg-desktop-portal-wlr for screen sharing. Nested, the parent's
	// values are kept.
	setDefaultEnv("XDG_CURRENT_DESKTOP", "ntw:wlroots")
	setDefaultEnv("XDG_SESSION_TYPE", "wayland")
	log.Printf("ntw: running on WAYLAND_DISPLAY=%s", sock)

	if err := s.ListenIPC(); err != nil {
		// ntw still works without ntwctl, with the default bindings.
		log.Printf("ntw: ntwctl socket: %v", err)
	}
	s.RunInit()

	if *startup != "" {
		cmd := exec.Command("/bin/sh", "-c", *startup)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			log.Printf("ntw: startup command: %v", err)
		} else {
			// Reap the child so it does not stay a zombie.
			go cmd.Wait()
		}
	}

	// Ctrl-C in the parent terminal ends the session cleanly.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sig
		s.Terminate()
	}()

	s.Run()
	s.Destroy()
}

// defaultInitPath is $XDG_CONFIG_HOME/ntw/init, or ~/.config/ntw/init.
func defaultInitPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "ntw", "init")
}

// setDefaultEnv sets key to value unless it is set already.
func setDefaultEnv(key, value string) {
	if os.Getenv(key) == "" {
		os.Setenv(key, value)
	}
}
