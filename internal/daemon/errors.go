package daemon

import (
	"errors"
	"fmt"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/msg"
	"github.com/gethash/sulky/internal/store"
	"github.com/gethash/sulky/internal/terminal"
	"github.com/gethash/sulky/internal/workspace"
)

// The errors the API answers with, one shape per kind, so a client can
// branch on the code alone: invalid params for a call the caller got
// wrong, CodeNotFound for something it named that does not exist,
// CodeConfirm only where the same call with confirm goes ahead (see
// confirmError), CodeApp for the rest.

// invalid refuses a call whose params are wrong.
func invalid(format string, a ...any) error {
	return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf(format, a...)}
}

// invalidErr is invalid for a check that said why already.
func invalidErr(err error) error {
	return &api.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
}

// invalidMsg is invalid with a text clients translate.
func invalidMsg(text string, m *msg.Message) error {
	return &api.Error{Code: acp.CodeInvalidParams, Message: text, Msg: m}
}

func noProject(id string) error {
	return &api.Error{Code: api.CodeNotFound, Message: fmt.Sprintf("no project %q", id)}
}

func noSession(id string) error {
	return &api.Error{Code: api.CodeNotFound, Message: "no session " + id}
}

func noApproval(id string) error {
	return &api.Error{Code: api.CodeNotFound, Message: "no approval " + id}
}

func noTerminal(id string) error {
	return &api.Error{Code: api.CodeNotFound, Message: "no terminal " + id}
}

// approvalError answers CodeNotFound when the approval a call named does
// not exist; a row missing further in (its session) stays what it was.
func (d *Daemon) approvalError(id string, err error) error {
	if errors.Is(err, store.ErrNotFound) {
		if _, aerr := d.store.Approval(id); errors.Is(aerr, store.ErrNotFound) {
			return noApproval(id)
		}
	}
	return err
}

// term finds a terminal the caller named; Manager.Get fails only when
// there is none.
func (d *Daemon) term(id string) (*terminal.Term, error) {
	t, err := d.terms.Get(id)
	if err != nil {
		return nil, noTerminal(id)
	}
	return t, nil
}

// resolveRepo finds the repo of w the caller named (an id or short name;
// "" for the only one). Naming none in a workspace of several is a wrong
// call, a name w has no repo of is not found.
func resolveRepo(w store.Workspace, name string) (store.WorkspaceRepo, error) {
	r, err := workspace.ResolveRepo(w, name)
	switch {
	case err == nil:
		return r, nil
	case name == "":
		return r, invalidErr(err)
	default:
		return r, &api.Error{Code: api.CodeNotFound, Message: err.Error()}
	}
}
