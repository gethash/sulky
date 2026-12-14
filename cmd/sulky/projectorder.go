package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/gethash/sulky/internal/api"
)

// The order of the projects and their groups: every command reads the
// layout, changes it here and sends the whole new one (project.arrange).

func currentLayout() (api.ProjectLayout, error) {
	var l api.ProjectLayout
	err := call(api.MProjectLayout, nil, &l)
	return l, err
}

func arrange(l api.ProjectLayout) error {
	return call(api.MProjectArrange, api.ProjectArrangeParams(l), nil)
}

// groupOf names the group that holds id, "" for an ungrouped project.
func groupOf(l api.ProjectLayout, id string) string {
	for _, g := range l.Groups {
		if slices.Contains(g.Projects, id) {
			return g.Name
		}
	}
	return ""
}

// listOf returns the list that holds id (the ungrouped ones, or a group's
// projects) and whether there is one.
func listOf(l *api.ProjectLayout, id string) (*[]string, bool) {
	if slices.Contains(l.Projects, id) {
		return &l.Projects, true
	}
	for i := range l.Groups {
		if slices.Contains(l.Groups[i].Projects, id) {
			return &l.Groups[i].Projects, true
		}
	}
	return nil, false
}

// moveProject takes id to its new place: next to the anchor (before or
// after it, in the anchor's list), or at the end of the named group or of
// the ungrouped ones. A group that does not exist yet is created at the end
// of the groups.
func moveProject(l api.ProjectLayout, id, before, after, group string, noGroup bool) (api.ProjectLayout, error) {
	// Work on copies: the caller's layout stays as it was.
	next := api.ProjectLayout{Projects: slices.Clone(l.Projects)}
	for _, g := range l.Groups {
		next.Groups = append(next.Groups, api.ProjectGroup{Name: g.Name, Projects: slices.Clone(g.Projects)})
	}
	if _, ok := listOf(&next, id); !ok {
		return l, fmt.Errorf("no project %q", id)
	}
	anchor := before + after
	switch {
	case before != "" && after != "":
		return l, errors.New("--before and --after exclude each other")
	case group != "" && noGroup:
		return l, errors.New("--group and --no-group exclude each other")
	case anchor == "" && group == "" && !noGroup:
		return l, errors.New("say where: --before <project>, --after <project>, --group <name> or --no-group")
	case anchor == id:
		return l, errors.New("a project cannot go before or after itself")
	}
	if anchor != "" {
		if _, ok := listOf(&next, anchor); !ok {
			return l, fmt.Errorf("no project %q", anchor)
		}
		if g := groupOf(next, anchor); (group != "" && g != group) || (noGroup && g != "") {
			where := "ungrouped"
			if g != "" {
				where = "in group " + g
			}
			return l, fmt.Errorf("%s is %s, not where you asked to put %s", anchor, where, id)
		}
	}
	from, _ := listOf(&next, id)
	*from = slices.DeleteFunc(*from, func(x string) bool { return x == id })

	var to *[]string
	switch {
	case anchor != "":
		to, _ = listOf(&next, anchor)
	case noGroup:
		to = &next.Projects
	default:
		i := slices.IndexFunc(next.Groups, func(g api.ProjectGroup) bool { return g.Name == group })
		if i < 0 {
			next.Groups = append(next.Groups, api.ProjectGroup{Name: group})
			i = len(next.Groups) - 1
		}
		to = &next.Groups[i].Projects
	}
	at := len(*to)
	if anchor != "" {
		at = slices.Index(*to, anchor)
		if after != "" {
			at++
		}
	}
	*to = slices.Insert(*to, at, id)
	return next, nil
}

// renameGroup renames a group; the new name must not be used.
func renameGroup(l api.ProjectLayout, old, name string) (api.ProjectLayout, error) {
	name = strings.TrimSpace(name)
	i := slices.IndexFunc(l.Groups, func(g api.ProjectGroup) bool { return g.Name == old })
	switch {
	case i < 0:
		return l, fmt.Errorf("no group %q", old)
	case name == "":
		return l, errors.New("a group needs a name")
	case name != old && slices.ContainsFunc(l.Groups, func(g api.ProjectGroup) bool { return g.Name == name }):
		return l, fmt.Errorf("there is a group %q already", name)
	}
	next := api.ProjectLayout{Projects: l.Projects, Groups: slices.Clone(l.Groups)}
	next.Groups[i].Name = name
	return next, nil
}

// removeGroup drops a group; its projects go to the end of the ungrouped
// ones, in their order.
func removeGroup(l api.ProjectLayout, name string) (api.ProjectLayout, error) {
	i := slices.IndexFunc(l.Groups, func(g api.ProjectGroup) bool { return g.Name == name })
	if i < 0 {
		return l, fmt.Errorf("no group %q", name)
	}
	next := api.ProjectLayout{Projects: append(slices.Clone(l.Projects), l.Groups[i].Projects...)}
	next.Groups = append(slices.Clone(l.Groups[:i]), l.Groups[i+1:]...)
	return next, nil
}

func projectMoveCmd() *cobra.Command {
	var before, after, group string
	var noGroup bool
	c := &cobra.Command{
		Use:   "move <project> --before|--after <project> | --group <name> | --no-group",
		Short: "Move a project in the list, or into a group",
		Long: long("The projects are listed in the order you give them, ungrouped ones first, then the groups. "+
			"--before and --after put the project next to another one, in that one's group. "+
			"--group <name> puts it at the end of that group, --no-group at the end of the ungrouped ones; "+
			"a group that does not exist yet is made, at the end of the groups, and a group left without projects goes.",
			"The layout is the [sidebar] table of config.toml, which these commands write as text. "+
				"A project that no list names follows the ungrouped ones, by id."),
		Example: examples(
			"sulky project move shop --before blog",
			"sulky project move shop --group Work",
			"sulky project move shop --after api --group Work",
			"sulky project move shop --no-group",
		),
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			l, err := currentLayout()
			if err != nil {
				return err
			}
			next, err := moveProject(l, args[0], before, after, strings.TrimSpace(group), noGroup)
			if err != nil {
				return err
			}
			if err := arrange(next); err != nil {
				return err
			}
			if g := groupOf(next, args[0]); g != "" {
				fmt.Printf("project %s moved, in group %s\n", args[0], g)
			} else {
				fmt.Printf("project %s moved\n", args[0])
			}
			return nil
		},
	}
	c.Flags().StringVar(&before, "before", "", "put it before this `project`")
	c.Flags().StringVar(&after, "after", "", "put it after this `project`")
	c.Flags().StringVar(&group, "group", "", "put it in this `group`; with no --before or --after at its end")
	c.Flags().BoolVar(&noGroup, "no-group", false, "take it out of its group")
	return c
}

func projectGroupCmd() *cobra.Command {
	c := &cobra.Command{
		Use:   "group",
		Short: "Rename and remove project groups",
		Long: long("Groups come to be when a project is moved into one (`sulky project move --group`) " +
			"and go when they have no project left."),
	}
	rename := &cobra.Command{
		Use:   "rename <old> <new>",
		Short: "Rename a group",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			l, err := currentLayout()
			if err != nil {
				return err
			}
			next, err := renameGroup(l, args[0], args[1])
			if err != nil {
				return err
			}
			if err := arrange(next); err != nil {
				return err
			}
			fmt.Printf("group %s is now %s\n", args[0], strings.TrimSpace(args[1]))
			return nil
		},
	}
	rm := &cobra.Command{
		Use:   "rm <name>",
		Short: "Remove a group, keeping its projects",
		Long:  long("The group's projects go to the end of the ungrouped ones, in their order."),
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			l, err := currentLayout()
			if err != nil {
				return err
			}
			next, err := removeGroup(l, args[0])
			if err != nil {
				return err
			}
			if err := arrange(next); err != nil {
				return err
			}
			fmt.Printf("group %s removed; its projects are ungrouped\n", args[0])
			return nil
		},
	}
	c.AddCommand(rename, rm)
	return c
}
