package doccheck

import (
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"
)

// The code map (docs/MAP.md) is a table with one row per component: the
// Where column names the component's directories, the Files and Tests
// columns name its files in code spans. A name there is usually short: a
// file's base name or its path below one of the row's directories
// (`contract/gen.go`), wherever below it the file lies, so the map needs no
// edit when a package moves its sources one folder down. A full path from
// the repository's root works in every row. A name may hold '*'
// (`migrations/*.sql`); a name with an extension that is a directory
// (`Sulky.xcodeproj`) stands for everything in it; a name that ends in '/'
// only groups the names after it and must exist, but names no file. A row
// may mention another row's file (`Core/Diff.swift` in the app's model):
// such a name must exist somewhere in the repository, but only the row
// whose directories hold a file names it.

var codeSpanText = regexp.MustCompile("`([^`]+)`")

// A mapName is one path named in a row of the map.
type mapName struct {
	row  string   // the row's component, for messages
	dirs []string // the row's Where directories, with a trailing '/'
	name string
}

// CheckMap checks the code map's text against the repository's files
// (paths relative to the root, with '/'). It returns one problem per name
// in the map that matches no file and per file for which mustName is true
// that no row names.
func CheckMap(text string, files []string, mustName func(string) bool) []string {
	exts := map[string]bool{}
	for _, f := range files {
		for _, c := range strings.Split(f, "/") {
			if i := strings.LastIndex(c, "."); i > 0 {
				exts[c[i+1:]] = true
			}
		}
	}
	var problems []string
	var names []mapName
	rows := 0
	for i, line := range strings.Split(text, "\n") {
		if !strings.HasPrefix(line, "|") || strings.HasPrefix(line, "|---") {
			continue
		}
		cells := strings.Split(line, "|")
		if len(cells) != 6 {
			problems = append(problems, fmt.Sprintf("MAP.md:%d: a row needs four cells, has %d", i+1, len(cells)-2))
			continue
		}
		rows++
		if rows == 1 {
			continue // the header
		}
		row := strings.TrimSpace(cells[1])
		var dirs []string
		for _, m := range codeSpanText.FindAllStringSubmatch(cells[2], -1) {
			if d := m[1]; strings.HasSuffix(d, "/") {
				dirs = append(dirs, d)
				names = append(names, mapName{row: row, name: d})
			}
		}
		for _, cell := range cells[3:5] {
			for _, m := range codeSpanText.FindAllStringSubmatch(cell, -1) {
				if isPathName(m[1], exts) {
					names = append(names, mapName{row: row, dirs: dirs, name: m[1]})
				}
			}
		}
	}
	if rows < 2 {
		return append(problems, "MAP.md: no table rows found")
	}

	named := map[string]bool{}
	for _, n := range names {
		found := false
		for _, f := range files {
			whole, inside := n.matches(f)
			if whole || inside {
				found = true
			}
			if (whole || inside) && !strings.HasSuffix(n.name, "/") {
				named[f] = true
			}
		}
		if !found && n.dirs != nil {
			anywhere := mapName{dirs: []string{""}, name: n.name}
			for _, f := range files {
				if whole, inside := anywhere.matches(f); whole || inside {
					found = true
					break
				}
			}
		}
		if !found {
			problems = append(problems, fmt.Sprintf("MAP.md, row %q: %s does not exist", n.row, n.name))
		}
	}
	var missing []string
	for _, f := range files {
		if mustName(f) && !named[f] {
			missing = append(missing, f)
		}
	}
	sort.Strings(missing)
	for _, f := range missing {
		problems = append(problems, fmt.Sprintf("MAP.md: no row names %s", f))
	}
	return problems
}

// isPathName tells a path in a code span from the other code there:
// method names (`session.fork`), keys, flags. A path has no spaces and
// either ends in '/' or has an extension some file of the repository has.
// Git refs (`refs/sulky/snapshots/`) look like directories but are none.
func isPathName(s string, exts map[string]bool) bool {
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_.-+/*", r)) {
			return false
		}
	}
	if strings.HasPrefix(s, "refs/") {
		return false
	}
	if strings.HasSuffix(s, "/") {
		return len(s) > 1
	}
	base := path.Base(s)
	i := strings.LastIndex(base, ".")
	return i >= 0 && exts[base[i+1:]]
}

// matches reports whether the name names file f itself (whole) or a
// directory f lies in (inside): from the root, or below one of the row's
// directories, its components matching the last ones of the path.
func (n mapName) matches(f string) (whole, inside bool) {
	pat := strings.Split(strings.TrimSuffix(n.name, "/"), "/")
	try := func(comps []string, anchored bool) {
		for i := 0; i+len(pat) <= len(comps); i++ {
			if anchored && i > 0 {
				return
			}
			ok := true
			for j, p := range pat {
				if m, _ := path.Match(p, comps[i+j]); !m {
					ok = false
					break
				}
			}
			if ok {
				if i+len(pat) == len(comps) {
					whole = true
				} else {
					inside = true
				}
			}
		}
	}
	try(strings.Split(f, "/"), true)
	for _, d := range n.dirs {
		if rel, ok := strings.CutPrefix(f, d); ok {
			try(strings.Split(rel, "/"), false)
		}
	}
	if strings.HasSuffix(n.name, "/") {
		whole = false // a directory is never a file
	}
	return whole, inside
}
