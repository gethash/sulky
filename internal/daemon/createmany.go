package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/workspace"
)

// createMany is workspace.create_many: the person's way to follow one
// change up in several projects, one ordinary workspace.create per
// project. Every project gets the same name, so the workspaces are found
// together; a project where it is taken is reported with its next free
// name rather than given another one.
func (d *Daemon) createMany(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.WorkspaceCreateManyParams
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	projects, err := d.manyProjects(q)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(q.Name)
	if name == "" {
		name = workspace.Slug(q.Prompt)
	}
	if name == "" {
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "the workspaces need a name or a prompt to take one from"}
	}
	res := api.WorkspaceCreateManyResult{Name: name, Items: []api.WorkspaceCreateManyItem{}, Applied: !q.DryRun}
	for _, id := range projects {
		cq := api.WorkspaceCreateParams{Project: id, Name: name, Place: api.PlaceNew, Base: q.Base, Prompt: q.Prompt,
			Harness: q.Harness, Model: q.Model, Effort: q.Effort, Stop: q.Stop, DryRun: q.DryRun}
		item := api.WorkspaceCreateManyItem{Project: id}
		w, err := d.previewWorkspace(cq)
		if err == nil && !q.DryRun {
			w, err = d.createWorkspace(cq)
		}
		if err != nil {
			item.Error = err.Error()
			var ae *api.Error
			if errors.As(err, &ae) {
				item.ErrorMsg = ae.Msg
			}
		}
		// A create that failed after making the workspace still names it.
		if err == nil || w.ID != "" {
			item.Workspace = &w
		}
		item.Done = err == nil && !q.DryRun
		res.Items = append(res.Items, item)
	}
	return res, nil
}

// manyProjects are the projects of workspace.create_many in order, each
// once: the list given, or a sidebar group's.
func (d *Daemon) manyProjects(q api.WorkspaceCreateManyParams) ([]string, error) {
	group := strings.TrimSpace(q.Group)
	var ids []string
	switch {
	case len(q.Projects) > 0 && group != "":
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "give projects or a group, not both"}
	case group != "":
		cfg := d.config()
		for _, g := range cfg.Layout().Group {
			if g.Name == group {
				ids = g.Projects
			}
		}
		if ids == nil {
			return nil, &api.Error{Code: api.CodeNotFound, Message: "no sidebar group " + group}
		}
	default:
		ids = q.Projects
	}
	var out []string
	for _, id := range ids {
		if id = strings.TrimSpace(id); id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return nil, &api.Error{Code: acp.CodeInvalidParams, Message: "give the projects to create in, or a sidebar group"}
	}
	return out, nil
}
