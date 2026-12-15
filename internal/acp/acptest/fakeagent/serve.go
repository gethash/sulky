package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
)

// serve makes the fake agent a project's dev server (`fakeagent serve
// <addr>`), so a run script in a test needs nothing installed besides the
// binaries under test. Its output follows python's http.server: a
// "Serving HTTP" line on start and one line per request, which the tests
// read from the run terminal.
func serve(addr string) {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("Serving HTTP on %s\n", l.Addr())
	err = http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(os.Stderr, "%s - %q %d\n", r.RemoteAddr, r.Method+" "+r.URL.RequestURI()+" "+r.Proto, http.StatusOK)
		fmt.Fprintln(w, "ok")
	}))
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
