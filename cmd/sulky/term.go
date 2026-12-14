package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"

	"github.com/gethash/sulky/internal/api"
)

const detachKey = 0x1d // Ctrl-]

// attachTerminal streams a daemon terminal to stdout. Interactive mode puts
// the local terminal into raw mode and forwards keystrokes; Ctrl-] detaches
// (the process keeps running). Returns the exit code if the process ended.
func attachTerminal(c *api.Client, id string, interactive bool) (code int, exited bool, err error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var res api.TerminalAttachResult
	if err := c.Call(ctx, api.MTerminalAttach, api.TerminalID{ID: id}, &res); err != nil {
		return 0, false, err
	}
	os.Stdout.Write(res.Snapshot)

	stdinFd := int(os.Stdin.Fd())
	interactive = interactive && term.IsTerminal(stdinFd)
	detached := make(chan struct{})
	if interactive {
		old, err := term.MakeRaw(stdinFd)
		if err != nil {
			return 0, false, err
		}
		defer term.Restore(stdinFd, old)
		resize := func() {
			if w, h, err := term.GetSize(stdinFd); err == nil {
				_ = c.Call(ctx, api.MTerminalResize, api.TerminalResizeParams{ID: id, Rows: uint16(h), Cols: uint16(w)}, nil)
			}
		}
		resize()
		winch := make(chan os.Signal, 1)
		signal.Notify(winch, syscall.SIGWINCH)
		defer signal.Stop(winch)
		go func() {
			for range winch {
				resize()
			}
		}()
		go func() {
			buf := make([]byte, 4096)
			for {
				n, err := os.Stdin.Read(buf)
				if err != nil {
					return
				}
				data := buf[:n]
				for i, b := range data {
					if b == detachKey {
						if i > 0 {
							_ = c.Call(ctx, api.MTerminalWrite, api.TerminalWriteParams{ID: id, Data: append([]byte(nil), data[:i]...)}, nil)
						}
						close(detached)
						return
					}
				}
				if err := c.Call(ctx, api.MTerminalWrite, api.TerminalWriteParams{ID: id, Data: append([]byte(nil), data...)}, nil); err != nil {
					return
				}
			}
		}()
	}
	interrupt := make(chan os.Signal, 1)
	if !interactive {
		signal.Notify(interrupt, os.Interrupt)
		defer signal.Stop(interrupt)
	}
	for {
		select {
		case <-detached:
			_ = c.Call(ctx, api.MTerminalDetach, api.TerminalID{ID: id}, nil)
			return 0, false, nil
		case <-interrupt:
			return 0, false, nil
		case m, ok := <-c.Notifications:
			if !ok {
				return 0, false, fmt.Errorf("daemon connection closed")
			}
			switch m.Method {
			case api.NTerminalOutput:
				var o api.TerminalOutput
				if json.Unmarshal(m.Params, &o) == nil && o.ID == id {
					os.Stdout.Write(o.Data)
				}
			case api.NTerminalExit:
				var x api.TerminalExit
				if json.Unmarshal(m.Params, &x) == nil && x.ID == id {
					return x.Code, true, nil
				}
			}
		}
	}
}
