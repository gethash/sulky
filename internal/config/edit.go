package config

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Edit changes the config file at path as text: fn gets the current
// content and returns the new one, which must still load and validate.
// It holds the file lock throughout and writes atomically, so comments and
// layout outside what fn touches survive and nobody sees half a change.
func Edit(path string, fn func(cfg []byte) ([]byte, error)) error {
	defer LockFile()()
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	updated, err := fn(old)
	if err != nil {
		return err
	}
	if _, err := Parse(updated); err != nil {
		return fmt.Errorf("updated config invalid: %w", err)
	}
	return WriteFile(path, updated)
}

// The editors read TOML's layout line by line, not as a full parser:
// table headers, assignments and multi-line values. Dotted keys (a.b = 1)
// and inline tables are not modelled as tables; an edit that clashes with
// them yields a file that does not load, which Edit refuses.

// SetKeyText sets key = value in [table]: an existing assignment (also one
// spanning several lines, like a long array) is replaced, otherwise the key
// goes right below the table header, or a new table is appended.
func SetKeyText(cfg []byte, table, key string, value any) ([]byte, error) {
	b, err := toml.Marshal(map[string]any{key: value})
	if err != nil {
		return nil, err
	}
	return setKey(cfg, table, key, strings.TrimSpace(string(b)))
}

// DeleteKeyText removes key from [table], with all lines of its value; a
// missing key or table changes nothing.
func DeleteKeyText(cfg []byte, table, key string) ([]byte, error) {
	lines := strings.Split(string(cfg), "\n")
	hs, err := headers(lines)
	if err != nil {
		return nil, err
	}
	from, to, ok := findKey(lines, hs, table, key)
	if !ok {
		return cfg, nil
	}
	return []byte(strings.Join(append(lines[:from:from], lines[to+1:]...), "\n")), nil
}

func setKey(cfg []byte, table, key, line string) ([]byte, error) {
	lines := strings.Split(string(cfg), "\n")
	hs, err := headers(lines)
	if err != nil {
		return nil, err
	}
	if from, to, ok := findKey(lines, hs, table, key); ok {
		return []byte(strings.Join(append(append(lines[:from:from], line), lines[to+1:]...), "\n")), nil
	}
	at := -1
	for _, h := range hs {
		if !h.array && h.name == table {
			at = h.line
			break
		}
	}
	if at < 0 {
		out := strings.TrimRight(string(cfg), "\n")
		if out != "" {
			out += "\n\n"
		}
		return []byte(out + "[" + table + "]\n" + line + "\n"), nil
	}
	lines = append(lines[:at+1], append([]string{line}, lines[at+1:]...)...)
	return []byte(strings.Join(lines, "\n")), nil
}

// findKey finds the lines of key's assignment in [table].
func findKey(lines []string, hs []header, table, key string) (from, to int, ok bool) {
	for k, h := range hs {
		if h.array || h.name != table {
			continue
		}
		end := len(lines)
		if k+1 < len(hs) {
			end = hs[k+1].line
		}
		for i := h.line + 1; i < end; i++ {
			if assigns(lines[i], key) {
				return i, valueEnd(lines, i), true
			}
			if keyLine.MatchString(lines[i]) {
				i = valueEnd(lines, i) // skip the rest of another key's value
			}
		}
	}
	return 0, 0, false
}

// assigns reports whether line assigns key (bare, or in double or single
// quotes).
func assigns(line, key string) bool {
	rest := strings.TrimLeft(line, " \t")
	quote := ""
	if strings.HasPrefix(rest, `"`) || strings.HasPrefix(rest, "'") {
		quote, rest = rest[:1], rest[1:]
	}
	rest, ok := strings.CutPrefix(rest, key)
	if !ok || key == "" {
		return false
	}
	if rest, ok = strings.CutPrefix(rest, quote); !ok {
		return false
	}
	return strings.HasPrefix(strings.TrimLeft(rest, " \t"), "=")
}

// header is one table header line of a TOML file.
type header struct {
	line  int
	name  string // dotted, without spaces and quotes: project.web.repo
	array bool   // [[name]]
}

// keyLine is a line that starts an assignment (not a comment).
var keyLine = regexp.MustCompile(`^[ \t]*[A-Za-z0-9_"'.-][A-Za-z0-9_"'. \t-]*=`)

var headerRe = regexp.MustCompile(`^[ \t]*(\[\[?)[ \t]*([^\[\]]+?)[ \t]*\]\]?[ \t]*(#.*)?\r?$`) // CRLF files too

var (
	quotedPart = regexp.MustCompile(`"[^"]*"|'[^']*'`)
	bareKey    = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// plainQuotes reports whether every quoted segment of a header name would
// do as a bare key, so dropping the quotes names the same table.
func plainQuotes(name string) bool {
	for _, q := range quotedPart.FindAllString(name, -1) {
		if !bareKey.MatchString(q[1 : len(q)-1]) {
			return false
		}
	}
	return true
}

// headers lists the table headers, skipping the inside of multi-line
// values (an array of arrays may have lines starting with "["). A header
// it cannot read for sure (a quoted segment that is not also a bare key,
// such as "my.app") is an
// error: an edit guessing the table could land in the wrong one.
func headers(lines []string) ([]header, error) {
	var out []header
	for i := 0; i < len(lines); i++ {
		if m := headerRe.FindStringSubmatch(lines[i]); m != nil && plainQuotes(m[2]) {
			name := strings.NewReplacer(" ", "", "\t", "", `"`, "", "'", "").Replace(m[2])
			out = append(out, header{line: i, name: name, array: m[1] == "[["})
			continue
		}
		if strings.HasPrefix(strings.TrimLeft(lines[i], " \t"), "[") {
			return nil, fmt.Errorf("cannot edit config.toml as text: line %d (%s) is a table header sulky does not read for sure – edit the file by hand", i+1, strings.TrimSpace(lines[i]))
		}
		if keyLine.MatchString(lines[i]) {
			i = valueEnd(lines, i)
		}
	}
	return out, nil
}

// valueEnd returns the last line of the assignment starting on line i: it
// follows brackets, braces and multi-line strings past the line's end.
func valueEnd(lines []string, i int) int {
	depth, str := 0, ""
	line := lines[i]
	j := strings.Index(line, "=") + 1
	for {
		for j < len(line) {
			c := line[j]
			switch str {
			case `"""`, `'''`:
				if strings.HasPrefix(line[j:], str) {
					str, j = "", j+3
					continue
				}
				if str == `"""` && c == '\\' {
					j++
				}
			case `"`:
				if c == '\\' {
					j++
				} else if c == '"' {
					str = ""
				}
			case `'`:
				if c == '\'' {
					str = ""
				}
			default:
				switch {
				case strings.HasPrefix(line[j:], `"""`), strings.HasPrefix(line[j:], `'''`):
					str, j = line[j:j+3], j+3
					continue
				case c == '"' || c == '\'':
					str = string(c)
				case c == '[' || c == '{':
					depth++
				case c == ']' || c == '}':
					depth--
				case c == '#':
					j = len(line)
					continue
				}
			}
			j++
		}
		multi := str == `"""` || str == `'''`
		if (depth <= 0 && !multi) || i+1 >= len(lines) {
			return i
		}
		if !multi {
			str = "" // a one-line string never goes on
		}
		i++
		line, j = lines[i], 0
	}
}

// EditBlocksText edits the [[name]] blocks of an array of tables (such as
// project.web.repo). edit gets the current blocks as text, each from the
// comment lines right above its header (they describe it) up to the next
// header without trailing blank and comment lines, and returns the new
// list: text of old blocks kept as is, new ones from RepoBlock or
// PolicyBlock. The new list fills the old blocks' places in order
// (comments set apart by a blank line stay where they are); more go after
// the last one, fewer leave places out. Without any block, new ones go after
// the last table of scope (e.g. project.web), which must exist. A block's
// own sub-tables ([[project.web.mcp]] then [project.web.mcp.env]) are not
// part of its text: fine for repos and policies, which have none.
func EditBlocksText(cfg []byte, name, scope string, edit func(blocks []string) ([]string, error)) ([]byte, error) {
	lines := strings.Split(string(cfg), "\n")
	hs, err := headers(lines)
	if err != nil {
		return nil, err
	}
	type span struct{ from, to int } // lines [from, to)
	end := func(k int) int { return tableEnd(lines, hs, k) }
	start := func(k int) int { return tableStart(lines, hs, k) }
	var slots []span
	after := -1 // where new blocks go without slots
	for k, h := range hs {
		if h.array && h.name == name {
			slots = append(slots, span{start(k), end(k)})
		}
		if h.name == scope || strings.HasPrefix(h.name, scope+".") {
			after = end(k)
		}
	}
	old := make([]string, len(slots))
	for i, s := range slots {
		old[i] = strings.Join(lines[s.from:s.to], "\n")
	}
	blocks, err := edit(old)
	if err != nil {
		return nil, err
	}
	if len(slots) == 0 && len(blocks) > 0 && after < 0 {
		return nil, fmt.Errorf("no [%s] table to add [[%s]] to", scope, name)
	}
	if len(slots) > 0 {
		after = slots[len(slots)-1].to
	}
	var extra []string
	for _, b := range blocks[min(len(blocks), len(slots)):] {
		extra = append(extra, "", strings.TrimRight(b, "\n"))
	}
	// From the end backwards, so earlier line numbers stay valid.
	out := append([]string{}, lines...)
	if len(extra) > 0 {
		out = append(out[:after], append(extra, out[after:]...)...)
	}
	for i := len(slots) - 1; i >= 0; i-- {
		s := slots[i]
		if i < len(blocks) {
			out = append(out[:s.from], append(strings.Split(strings.TrimRight(blocks[i], "\n"), "\n"), out[s.to:]...)...)
			continue
		}
		from := s.from
		if from > 0 && strings.TrimSpace(out[from-1]) == "" {
			from-- // the blank line that separated it
		}
		out = append(out[:from], out[s.to:]...)
	}
	return []byte(strings.Join(out, "\n")), nil
}

// tableEnd is the line after table k's last value: up to the next header
// without trailing blank and comment lines (those describe the next one).
func tableEnd(lines []string, hs []header, k int) int {
	e := len(lines)
	if k+1 < len(hs) {
		e = hs[k+1].line
	}
	for e > hs[k].line+1 {
		t := strings.TrimSpace(lines[e-1])
		if t != "" && !strings.HasPrefix(t, "#") {
			break
		}
		e--
	}
	return e
}

// tableStart is the first line of table k: the comment lines right above
// its header (no blank line between), which describe it. Only lines after
// the last value of the table before count, since a multi-line string may
// hold lines starting with "#".
func tableStart(lines []string, hs []header, k int) int {
	from := 0
	if k > 0 {
		from = hs[k-1].line + 1
	}
	for i := from; i < hs[k].line; i++ {
		if keyLine.MatchString(lines[i]) {
			i = valueEnd(lines, i)
			from = i + 1
		}
	}
	s := hs[k].line
	for s > from && strings.HasPrefix(strings.TrimSpace(lines[s-1]), "#") {
		s--
	}
	return s
}

// DeleteTablesText removes [scope] and every table below it ([scope.x],
// [[scope.repo]], …), each with the comment lines right above its header
// and the blank line before them. Comments set apart by a blank line stay.
// Keys of scope written elsewhere (dotted keys, inline tables) are not
// found: the caller checks the result.
func DeleteTablesText(cfg []byte, scope string) ([]byte, error) {
	lines := strings.Split(string(cfg), "\n")
	hs, err := headers(lines)
	if err != nil {
		return nil, err
	}
	drop := make([]bool, len(lines))
	for k, h := range hs {
		if h.name != scope && !strings.HasPrefix(h.name, scope+".") {
			continue
		}
		from, to := tableStart(lines, hs, k), tableEnd(lines, hs, k)
		if from > 0 && strings.TrimSpace(lines[from-1]) == "" {
			from-- // the blank line that separated it
		}
		for i := from; i < to; i++ {
			drop[i] = true
		}
	}
	out := make([]string, 0, len(lines))
	for i, l := range lines {
		if !drop[i] {
			out = append(out, l)
		}
	}
	return []byte(strings.Join(out, "\n")), nil
}

// RepoBlock is the [[project.<id>.repo]] block for r.
func RepoBlock(id string, r Repo) string {
	s := fmt.Sprintf("[[project.%s.repo]]\nname = %s\npath = %s", id, quote(r.Name), quote(r.Path))
	if r.DefaultBranch != "" {
		s += "\ndefault_branch = " + quote(r.DefaultBranch)
	}
	return s
}

// PolicyBlock is the [[project.<id>.policy]] block for p.
func PolicyBlock(id string, p Policy) string {
	s := fmt.Sprintf("[[project.%s.policy]]", id)
	for _, kv := range [][2]string{{"name", p.Name}, {"kind", p.Kind}, {"command", p.Command}, {"path", p.Path}, {"tool", p.Tool}, {"action", p.Action}} {
		if kv[1] != "" {
			s += "\n" + kv[0] + " = " + quote(kv[1])
		}
	}
	if p.AllowCompound {
		s += "\nallow_compound = true"
	}
	return s
}
