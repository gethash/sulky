package config

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
)

// MaxGroupName is the longest name a sidebar group may have, in characters.
const MaxGroupName = 64

// Sidebar is [sidebar]: the order of the projects and one level of named
// groups, for every client that lists projects. Ungrouped projects come
// first, then the groups in the order given. Read it through
// Config.Layout, which applies the reading rules; the fields are what the
// file says.
type Sidebar struct {
	// Projects are the ungrouped projects, in order.
	Projects []string `toml:"projects"`
	// Group are the groups, in order.
	Group []SidebarGroup `toml:"group"`
}

// SidebarGroup is one [[sidebar.group]].
type SidebarGroup struct {
	Name     string   `toml:"name"`
	Projects []string `toml:"projects"`
}

// Layout is the sidebar as it reads: every known project exactly once.
//
//   - A project the lists do not name goes to the end of the ungrouped ones,
//     in id order among those.
//   - An unknown id is skipped.
//   - An id listed twice counts at its first place (the ungrouped list, then
//     the groups in order).
//   - A group without a known project is dropped.
//
// Without [sidebar] that is every project by id, none grouped.
func (c *Config) Layout() Sidebar {
	known := make(map[string]bool, len(c.Project))
	for id := range c.Project {
		known[id] = true
	}
	return resolveLayout(known, c.Sidebar)
}

// ProjectOrder lists the project ids as the layout shows them: the
// ungrouped ones, then each group's.
func (c *Config) ProjectOrder() []string {
	l := c.Layout()
	out := append([]string{}, l.Projects...)
	for _, g := range l.Group {
		out = append(out, g.Projects...)
	}
	return out
}

// GroupOf is the name of the group that holds project id in the layout, ""
// for an ungrouped (or unknown) project.
func (s Sidebar) GroupOf(id string) string {
	for _, g := range s.Group {
		if slices.Contains(g.Projects, id) {
			return g.Name
		}
	}
	return ""
}

// Equal reports whether two layouts are the same arrangement.
func (s Sidebar) Equal(o Sidebar) bool {
	if !slices.Equal(s.Projects, o.Projects) || len(s.Group) != len(o.Group) {
		return false
	}
	for i, g := range s.Group {
		if g.Name != o.Group[i].Name || !slices.Equal(g.Projects, o.Group[i].Projects) {
			return false
		}
	}
	return true
}

func resolveLayout(known map[string]bool, raw Sidebar) Sidebar {
	seen := map[string]bool{}
	take := func(ids []string) []string {
		var out []string
		for _, id := range ids {
			if known[id] && !seen[id] {
				seen[id] = true
				out = append(out, id)
			}
		}
		return out
	}
	out := Sidebar{Projects: take(raw.Projects)}
	for _, g := range raw.Group {
		if ids := take(g.Projects); len(ids) > 0 {
			out.Group = append(out.Group, SidebarGroup{Name: strings.TrimSpace(g.Name), Projects: ids})
		}
	}
	var rest []string
	for id := range known {
		if !seen[id] {
			rest = append(rest, id)
		}
	}
	sort.Strings(rest)
	out.Projects = append(out.Projects, rest...)
	return out
}

// validate checks the group names. An unknown project id is no error: the
// reading rules skip it, so a project removed by hand does not break the
// file.
func (s Sidebar) validate() []string {
	var errs []string
	seen := map[string]bool{}
	for i, g := range s.Group {
		name := strings.TrimSpace(g.Name)
		switch {
		case name == "":
			errs = append(errs, fmt.Sprintf("sidebar.group %d: name is empty", i+1))
		case utf8.RuneCountInString(name) > MaxGroupName:
			errs = append(errs, fmt.Sprintf("sidebar.group %q: name is longer than %d characters", name, MaxGroupName))
		case seen[name]:
			errs = append(errs, fmt.Sprintf("sidebar.group %q: name is used twice", name))
		}
		seen[name] = true
	}
	return errs
}

// SetSidebarText writes layout as [sidebar] and its [[sidebar.group]]
// blocks into cfg, replacing the whole old section where it stood; without
// one the section goes right before the first [project.…] table, else at
// the end. What is written is the layout as it reads against the projects
// of cfg (Config.Layout): unknown ids, empty groups and an empty projects
// list are left out, and the projects it does not name are added to the
// ungrouped ones. A layout that reads like no [sidebar] at all (every
// project by id, no groups) removes the section instead, so a file that
// was never arranged stays as it is. Comments elsewhere survive; those
// right above the old section's headers go with it.
func SetSidebarText(cfg []byte, layout Sidebar) ([]byte, error) {
	var parsed Config
	if err := toml.Unmarshal(cfg, &parsed); err != nil {
		return nil, err
	}
	return setSidebar(cfg, parsed.Project, layout)
}

func setSidebar(cfg []byte, projects map[string]Project, layout Sidebar) ([]byte, error) {
	known := make(map[string]bool, len(projects))
	for id := range projects {
		known[id] = true
	}
	res := resolveLayout(known, layout)
	var block []string
	if !res.Equal(resolveLayout(known, Sidebar{})) {
		block = strings.Split(res.text(), "\n")
	}
	if strings.TrimSpace(string(cfg)) == "" {
		if block == nil {
			return cfg, nil
		}
		return []byte(strings.Join(block, "\n") + "\n"), nil
	}

	lines := strings.Split(string(cfg), "\n")
	hs, err := headers(lines)
	if err != nil {
		return nil, err
	}
	drop := make([]bool, len(lines))
	at, old := len(lines), false // where the block goes; whether a [sidebar] stood there
	for k, h := range hs {
		if h.name != "sidebar" && !strings.HasPrefix(h.name, "sidebar.") {
			continue
		}
		from, to := tableStart(lines, hs, k), tableEnd(lines, hs, k)
		if from > 0 && strings.TrimSpace(lines[from-1]) == "" {
			from-- // the blank line that separated it
		}
		for i := from; i < to; i++ {
			drop[i] = true
		}
		if !old {
			at, old = from, true
		}
	}
	if !old {
		for k, h := range hs {
			if h.name == "project" || strings.HasPrefix(h.name, "project.") {
				at = tableStart(lines, hs, k)
				break
			}
		}
	}
	out := make([]string, 0, len(lines)+len(block)+2)
	ins := -1
	for i, l := range lines {
		if i == at {
			ins = len(out)
		}
		if !drop[i] {
			out = append(out, l)
		}
	}
	if ins < 0 {
		ins = len(out)
	}
	if block != nil {
		// Set apart by a blank line from what comes before and after.
		var add []string
		if ins > 0 && strings.TrimSpace(out[ins-1]) != "" {
			add = append(add, "")
		}
		add = append(add, block...)
		if ins == len(out) || strings.TrimSpace(out[ins]) != "" {
			add = append(add, "")
		}
		out = slices.Insert(out, ins, add...)
	}
	return []byte(strings.Join(out, "\n")), nil
}

// RemoveFromSidebarText takes project id out of [sidebar], if it is named
// there; the layout reads as before for the others. A file without the id
// in [sidebar] comes back as it is.
func RemoveFromSidebarText(cfg []byte, id string) ([]byte, error) {
	var parsed Config
	if err := toml.Unmarshal(cfg, &parsed); err != nil {
		return nil, err
	}
	s := parsed.Sidebar
	named := slices.Contains(s.Projects, id)
	for _, g := range s.Group {
		named = named || slices.Contains(g.Projects, id)
	}
	if !named {
		return cfg, nil
	}
	drop := func(ids []string) []string {
		return slices.DeleteFunc(slices.Clone(ids), func(x string) bool { return x == id })
	}
	next := Sidebar{Projects: drop(s.Projects)}
	for _, g := range s.Group {
		next.Group = append(next.Group, SidebarGroup{Name: g.Name, Projects: drop(g.Projects)})
	}
	// The project's own tables may still be in cfg: it no longer counts.
	delete(parsed.Project, id)
	return setSidebar(cfg, parsed.Project, next)
}

func (s Sidebar) text() string {
	var b strings.Builder
	b.WriteString("[sidebar]\n")
	if len(s.Projects) > 0 {
		fmt.Fprintf(&b, "projects = %s\n", quoteList(s.Projects))
	}
	for _, g := range s.Group {
		fmt.Fprintf(&b, "\n[[sidebar.group]]\nname = %s\nprojects = %s\n", dq(g.Name), quoteList(g.Projects))
	}
	return strings.TrimRight(b.String(), "\n")
}

// dq writes s as a TOML basic string where that needs no escapes (ids and
// ordinary names), else as quote does.
func dq(s string) string {
	for _, r := range s {
		if r == '"' || r == '\\' || r < ' ' || r == 0x7f {
			return quote(s)
		}
	}
	return `"` + s + `"`
}

func quoteList(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = dq(s)
	}
	return "[" + strings.Join(q, ", ") + "]"
}
