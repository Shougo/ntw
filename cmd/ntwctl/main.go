// ntwctl sends one command to the running ntw, like riverctl for river or
// swaymsg for sway. It is pure Go and does not link wlroots, so it starts
// fast enough to be called many times from ~/.config/ntw/init.
//
//	ntwctl bind mod+Return spawn ghostty
//	ntwctl tab next
package main

import (
	"fmt"
	"os"

	"github.com/Shougo/ntw/ipc"
	"github.com/Shougo/ntw/version"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: ntwctl command [args...]")
		os.Exit(2)
	}
	// Answered here, without ntw: no command of ntw starts with "-".
	if a := os.Args[1]; a == "--version" || a == "-version" {
		fmt.Println("ntwctl", version.String())
		return
	}
	path := os.Getenv(ipc.SocketEnv)
	if path == "" {
		fmt.Fprintf(os.Stderr, "ntwctl: %s is not set; is ntw running?\n", ipc.SocketEnv)
		os.Exit(1)
	}
	c, err := ipc.Dial(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ntwctl: %v\n", err)
		os.Exit(1)
	}
	defer c.Close()

	resp, err := c.Do(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "ntwctl: %v\n", err)
		os.Exit(1)
	}
	if resp.Output != "" {
		fmt.Println(resp.Output)
	}
	if !resp.OK {
		fmt.Fprintf(os.Stderr, "ntwctl: %s\n", resp.Error)
		os.Exit(1)
	}
}
