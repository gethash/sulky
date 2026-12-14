// Command fakegh runs the fake forge of package forgetest for tests in
// other processes (the app's tests): GitHub, or with -forge gitlab or
// forgejo that one. It listens on a free port of
// 127.0.0.1, prints its URL as the first line of stdout and serves until
// stdin closes, so it dies with the test that started it.
package main

import (
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"

	"github.com/gethash/sulky/internal/forge/forgetest"
)

func main() {
	kind := flag.String("forge", "github", "the forge to fake: github, gitlab or forgejo")
	flag.Parse()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("http://%s\n", l.Addr())
	go func() {
		io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}()
	if err := http.Serve(l, forgetest.NewForge(*kind)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
