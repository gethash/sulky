package daemon

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/supervisor"
)

// oneLine refuses a title of more than one line or more than max runes.
func oneLine(what, s string, max int) error {
	if strings.ContainsAny(s, "\r\n") || utf8.RuneCountInString(s) > max {
		return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf("the %s must be one line of at most %d characters", what, max)}
	}
	return nil
}

// loadTerminalTitles gives the terminal manager the titles kept in the
// store, before terminals are reattached.
func (d *Daemon) loadTerminalTitles() {
	titles, err := d.store.TerminalTitles()
	if err != nil {
		d.log.Warn("terminal titles", "err", err)
		return
	}
	for id, t := range titles {
		d.terms.SetTitle(id, t)
	}
}

// titleLoop tells clients when a workspace's title follows a new title of
// its agent (store.Apply writes it before the report is published).
func (d *Daemon) titleLoop(ctx context.Context) {
	sub := d.bus.Subscribe("all")
	defer d.bus.Unsubscribe(sub)
	last := map[string]string{}
	for {
		var ev bus.Event
		select {
		case <-ctx.Done():
			return
		case ev = <-sub.C:
		}
		if ev.Type != bus.SessionReport || ev.WorkspaceID == "" {
			continue
		}
		r, ok := ev.Data.(supervisor.SessionReport)
		if !ok || r.Title == "" || last[ev.WorkspaceID] == r.Title {
			continue
		}
		w, err := d.store.Workspace(ev.WorkspaceID)
		if err != nil || w.TitleByPerson || w.Title != r.Title {
			continue
		}
		last[ev.WorkspaceID] = r.Title
		d.publishWS(w)
	}
}
