// ntw is a Wayland compositor that shows one fullscreen window at a time.
package main

import (
	"flag"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/Shougo/ntw/compositor"
)

func main() {
	debug := flag.Bool("d", false, "enable wlroots debug logging")
	startup := flag.String("s", "", "command to run with sh -c after startup")
	mod := flag.String("mod", "super", "modifier of the key bindings: super or alt")
	flag.Parse()

	compositor.SetDebug(*debug)
	if err := compositor.SetMod(*mod); err != nil {
		log.Fatalf("ntw: %v", err)
	}

	s, err := compositor.NewServer()
	if err != nil {
		log.Fatalf("ntw: %v", err)
	}

	sock, err := s.Start()
	if err != nil {
		s.Destroy()
		log.Fatalf("ntw: %v", err)
	}
	os.Setenv("WAYLAND_DISPLAY", sock)
	// ntw has no XWayland yet. Without this, clients inherit DISPLAY from
	// the parent session and open their windows there instead.
	os.Unsetenv("DISPLAY")
	log.Printf("ntw: running on WAYLAND_DISPLAY=%s", sock)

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
