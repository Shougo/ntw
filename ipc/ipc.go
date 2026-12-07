// Package ipc is the protocol between ntw and ntwctl. It is pure Go, so
// ntwctl does not link wlroots.
//
// A client connects to the Unix socket named by $NTW_SOCK and sends one
// request per line; ntw answers each with one response line. Both are
// JSON objects. A request is the command line split into words, exactly
// as ntwctl received it:
//
//	{"args":["bind","mod+Return","spawn","ghostty"]}
//	{"ok":true}
//	{"args":["frobnicate"]}
//	{"ok":false,"error":"unknown command \"frobnicate\""}
package ipc

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
)

// Version changes whenever requests or responses change incompatibly.
// ntwctl sends it first, so a stale ntwctl fails with a clear message
// instead of a confusing one.
const Version = 1

// SocketEnv names the environment variable that holds the socket path,
// like SWAYSOCK for sway.
const SocketEnv = "NTW_SOCK"

// Request is one command.
type Request struct {
	Args []string `json:"args"`
}

// Response is the result of one command. Output is printed by ntwctl.
type Response struct {
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Output string `json:"output,omitempty"`
}

// SocketPath returns the socket path for the given Wayland display, in
// $XDG_RUNTIME_DIR, which only the user can read.
func SocketPath(waylandDisplay string) (string, error) {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" {
		return "", errors.New("XDG_RUNTIME_DIR is not set")
	}
	return filepath.Join(dir, fmt.Sprintf("ntw.%s.%d.sock", waylandDisplay, os.Getpid())), nil
}

// Conn is a client connection.
type Conn struct {
	c   net.Conn
	r   *bufio.Scanner
	enc *json.Encoder
}

// Dial connects to path and checks that ntw speaks the same Version.
func Dial(path string) (*Conn, error) {
	c, err := net.Dial("unix", path)
	if err != nil {
		return nil, err
	}
	conn := &Conn{c: c, r: newScanner(c), enc: json.NewEncoder(c)}
	resp, err := conn.Do([]string{"version", fmt.Sprint(Version)})
	if err != nil {
		c.Close()
		return nil, err
	}
	if !resp.OK {
		c.Close()
		return nil, fmt.Errorf("ntw: %s", resp.Error)
	}
	return conn, nil
}

// Do sends args and waits for the response.
func (c *Conn) Do(args []string) (Response, error) {
	if err := c.enc.Encode(Request{Args: args}); err != nil {
		return Response{}, err
	}
	if !c.r.Scan() {
		if err := c.r.Err(); err != nil {
			return Response{}, err
		}
		return Response{}, errors.New("ntw closed the connection")
	}
	var resp Response
	if err := json.Unmarshal(c.r.Bytes(), &resp); err != nil {
		return Response{}, err
	}
	return resp, nil
}

// Close closes the connection.
func (c *Conn) Close() error { return c.c.Close() }

func newScanner(c net.Conn) *bufio.Scanner {
	s := bufio.NewScanner(c)
	s.Buffer(make([]byte, 64*1024), 1024*1024)
	return s
}
