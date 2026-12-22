package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
)

var update = flag.Bool("update", false, "rewrite api/schema.json and api/swift/SulkyAPI.swift")

var (
	schemaFile = filepath.Join("..", "..", "..", "api", "schema.json")
	swiftFile  = filepath.Join("..", "..", "..", "api", "swift", "SulkyAPI.swift")
)

// TestGenerated fails when the checked-in contract files no longer match
// the Go types; `make api` rewrites them.
func TestGenerated(t *testing.T) {
	for file, gen := range map[string]func() ([]byte, error){schemaFile: Schema, swiftFile: Swift} {
		want, err := gen()
		if err != nil {
			t.Fatal(err)
		}
		if *update {
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, want, 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		have, err := os.ReadFile(file)
		if err != nil || !bytes.Equal(have, want) {
			t.Errorf("%s is out of date with internal/api – run `make api` and review the diff", file)
		}
	}
}

// constants returns the string values of the constants in Go files whose
// names match re (e.g. the method names in types*.go); pattern is a glob.
func constants(t *testing.T, pattern string, re *regexp.Regexp) []string {
	t.Helper()
	files, err := filepath.Glob(pattern)
	if err != nil || len(files) == 0 {
		t.Fatalf("no files %s: %v", pattern, err)
	}
	var out []string
	for _, file := range files {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(b), -1) {
			out = append(out, m[1])
		}
	}
	slices.Sort(out)
	return out
}

// Every method, notification and event type is described, and nothing else.
func TestEverythingDescribed(t *testing.T) {
	check := func(what string, want, have []string) {
		slices.Sort(have)
		if !slices.Equal(want, have) {
			t.Errorf("%s differ\n in Go:       %v\n described:   %v", what, want, have)
		}
	}
	var methods, notes, events []string
	for _, m := range Methods {
		methods = append(methods, m.Name)
	}
	for _, n := range Notifications {
		notes = append(notes, n.Name)
	}
	for _, e := range Events {
		events = append(events, e.Name)
	}
	types := filepath.Join("..", "types*.go") // types.go and the files beside it (types_composer.go)
	check("methods", constants(t, types, regexp.MustCompile(`(?m)^\s*(?:const\s+)?M\w+\s*=\s*"([^"]+)"`)), methods)
	check("notifications", constants(t, types, regexp.MustCompile(`(?m)^\s*N\w+\s*=\s*"([^"]+)"`)), notes)
	check("event types", constants(t, filepath.Join("..", "..", "bus", "bus.go"), regexp.MustCompile(`(?m)^\s*[A-Z]\w+\s*=\s*"([^"]+)"`)), events)
}

// TestSwiftRoundTrip compiles the generated Swift with a small program: Go
// encodes a filled sample of every type, Swift decodes and re-encodes it,
// and Go decodes that back into an equal value. Zero values (nil slices
// written as null) must decode too. Needs swiftc; skipped without it. The
// compiled checker is cached (swiftChecker), so an unchanged contract skips
// swiftc and only a changed one recompiles.
func TestSwiftRoundTrip(t *testing.T) {
	swiftc, err := exec.LookPath("swiftc")
	if err != nil || testing.Short() {
		t.Skip("swiftc not available (or -short)")
	}
	m, err := build()
	if err != nil {
		t.Fatal(err)
	}
	src, err := Swift()
	if err != nil {
		t.Fatal(err)
	}
	var main strings.Builder
	main.WriteString(`import Foundation
func roundTrip<T: Codable & Equatable>(_ t: T.Type, _ b64: String) {
    do {
        let v = try JSONDecoder().decode(T.self, from: Data(base64Encoded: b64)!)
        let out = try JSONEncoder().encode(v)
        let again = try JSONDecoder().decode(T.self, from: out)
        if again != v { print("FAIL \(T.self): Swift round trip differs"); exit(1) }
        print(out.base64EncodedString())
    } catch { print("FAIL \(T.self): \(error)"); exit(1) }
}
`)
	var samples []reflect.Value
	for _, typ := range m.types {
		if typ == emptyType {
			continue
		}
		v := reflect.New(typ).Elem()
		fill(v, 0)
		samples = append(samples, v)
		filled, _ := json.Marshal(v.Interface())
		zero, _ := json.Marshal(reflect.Zero(typ).Interface())
		fmt.Fprintf(&main, "roundTrip(%s.self, %q)\nroundTrip(%s.self, %q)\n", m.name[typ], base64.StdEncoding.EncodeToString(filled), m.name[typ], base64.StdEncoding.EncodeToString(zero))
	}
	bin := swiftChecker(t, swiftc, string(src), main.String())
	out, err := exec.Command(bin).CombinedOutput()
	if err != nil {
		t.Fatalf("swift check: %v\n%s", err, out)
	}
	lines := strings.Fields(string(out))
	if len(lines) != 2*len(samples) {
		t.Fatalf("want %d lines, got %d:\n%s", 2*len(samples), len(lines), out)
	}
	for i, want := range samples {
		b, err := base64.StdEncoding.DecodeString(lines[2*i])
		if err != nil {
			t.Fatal(err)
		}
		got := reflect.New(want.Type())
		if err := json.Unmarshal(b, got.Interface()); err != nil {
			t.Fatalf("%s: Swift wrote %s: %v", m.name[want.Type()], b, err)
		}
		if !reflect.DeepEqual(got.Elem().Interface(), want.Interface()) {
			orig, _ := json.Marshal(want.Interface())
			t.Errorf("%s changed on the way through Swift:\n Go:    %s\n Swift: %s", m.name[want.Type()], orig, b)
		}
	}
}

// swiftChecker compiles the generated Swift (apiSrc) and the test's main
// (mainSrc) with swiftc into a checker binary and returns its path. The
// binary is cached under the user's cache directory and keyed by the two
// sources and the swiftc version, the way testenv caches the sulky
// binaries (build.go): a cache directory, a lock while compiling, and a
// hard link into this run's own directory. An unchanged contract skips
// swiftc; a changed one recompiles.
func swiftChecker(t *testing.T, swiftc, apiSrc, mainSrc string) string {
	t.Helper()
	ver, err := exec.Command(swiftc, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("swiftc --version: %v", err)
	}
	h := sha256.New()
	h.Write(ver)
	h.Write([]byte{0})
	h.Write([]byte(apiSrc))
	h.Write([]byte{0})
	h.Write([]byte(mainSrc))
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "sulky-swiftcheck", hex.EncodeToString(h.Sum(nil))[:16])
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	unlock, err := lockDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "check")
	if _, err := os.Stat(bin); err != nil {
		os.WriteFile(filepath.Join(dir, "SulkyAPI.swift"), []byte(apiSrc), 0o644)
		os.WriteFile(filepath.Join(dir, "main.swift"), []byte(mainSrc), 0o644)
		if out, err := exec.Command(swiftc, "-swift-version", "6", "-o", bin,
			filepath.Join(dir, "SulkyAPI.swift"), filepath.Join(dir, "main.swift")).CombinedOutput(); err != nil {
			unlock()
			os.Remove(bin) // a failed compile must not leave a binary to be cached
			t.Fatalf("swiftc: %v\n%s", err, out)
		}
	}
	unlock()
	dst := filepath.Join(t.TempDir(), "check")
	if err := linkFile(bin, dst); err != nil {
		t.Fatal(err)
	}
	return dst
}

// lockDir locks dir (flock on the directory), as testenv's build.go does,
// so that test processes compiling the same checker at once do not fight
// over the binary. A lock on a directory that was removed meanwhile
// protects nothing, so then it starts over.
func lockDir(dir string) (unlock func(), err error) {
	for {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		f, err := os.Open(dir)
		if err != nil {
			return nil, err
		}
		if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
			f.Close()
			return nil, err
		}
		held, err1 := f.Stat()
		now, err2 := os.Stat(dir)
		if err1 == nil && err2 == nil && os.SameFile(held, now) {
			return func() { f.Close() }, nil
		}
		f.Close()
	}
}

// linkFile puts the cached binary src at dst, as testenv's build.go does:
// a hard link where possible (swiftc replaces a stale target with a new
// file, so a link keeps the binary it was made from), a copy across file
// systems. dst is a fresh path, so it need not exist first.
func linkFile(src, dst string) error {
	if os.Link(src, dst) == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// fill sets every field of v to a non-zero sample value.
func fill(v reflect.Value, depth int) {
	t := v.Type()
	switch {
	case t == rawMessage:
		v.SetBytes([]byte(`{"a":1}`))
		return
	case t.Kind() == reflect.Slice && t.Elem().Kind() == reflect.Uint8:
		v.SetBytes([]byte("hi\x00"))
		return
	}
	switch t.Kind() {
	case reflect.String:
		v.SetString("x")
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint8, reflect.Uint16, reflect.Uint32:
		v.SetUint(7)
	case reflect.Float64:
		v.SetFloat(1.5)
	case reflect.Interface:
		v.Set(reflect.ValueOf(map[string]any{"k": "v"}))
	case reflect.Pointer:
		if depth < 4 {
			p := reflect.New(t.Elem())
			fill(p.Elem(), depth+1)
			v.Set(p)
		}
	case reflect.Slice:
		if depth >= 4 { // a type may hold a slice of itself (SulkyCall.More); empty, as Swift decodes it
			v.Set(reflect.MakeSlice(t, 0, 0))
			return
		}
		s := reflect.MakeSlice(t, 1, 1)
		fill(s.Index(0), depth+1)
		v.Set(s)
	case reflect.Map:
		mv := reflect.MakeMap(t)
		e := reflect.New(t.Elem()).Elem()
		fill(e, depth+1)
		mv.SetMapIndex(reflect.ValueOf("k").Convert(t.Key()), e)
		v.Set(mv)
	case reflect.Struct:
		for i := range t.NumField() {
			if f := t.Field(i); f.IsExported() && f.Tag.Get("json") != "-" {
				fill(v.Field(i), depth)
			}
		}
	}
}
