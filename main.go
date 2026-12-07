// ntw is a Wayland compositor that shows one fullscreen window at a time.
package main

import (
	"flag"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/Shougo/ntw/compositor"
)

func main() {
	debug := flag.Bool("d", false, "enable wlroots debug logging")
	startup := flag.String("s", "", "command to run with sh -c after startup")
	mod := flag.String("mod", "", "modifier of the key bindings, super or alt; overrides \"set mod\" in the init file")
	initPath := flag.String("c", defaultInitPath(), "init file run at startup and by reload; without one ntw has no key bindings")
	flag.Parse()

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
	// ntw has no XWayland yet. Without this, clients inherit DISPLAY from
	// the parent session and open their windows there instead.
	os.Unsetenv("DISPLAY")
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
