package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/gethash/sulky/internal/acp"
	"github.com/gethash/sulky/internal/api"
	"github.com/gethash/sulky/internal/bus"
	"github.com/gethash/sulky/internal/config"
	"github.com/gethash/sulky/internal/forge"
	"github.com/gethash/sulky/internal/harness"
	"github.com/gethash/sulky/internal/keystore"
)

// registerPreferences serves the daemon-wide settings: [notify] with each
// project's notify switch, a test notification, [daemon] and [editor]. Writes are
// text edits of config.toml like the project settings; values the daemon
// would silently replace by its default are refused instead.
func (d *Daemon) registerPreferences() {
	h := d.api.Handle
	h(api.MConfigNotify, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return d.notifyConfig(), nil
	})
	h(api.MConfigSetNotify, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.NotifyPatch
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		cur := d.config()
		for id := range q.Projects {
			if _, ok := cur.Project[id]; !ok {
				return nil, noProject(id)
			}
		}
		if q.MinInterval != nil && *q.MinInterval != "" {
			if v, err := time.ParseDuration(*q.MinInterval); err != nil || v < 0 {
				return nil, invalid("min_interval %q is not a duration like 60s or 2m", *q.MinInterval)
			}
		}
		if q.NtfyURL != nil && *q.NtfyURL != "" {
			if u, err := url.Parse(*q.NtfyURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				return nil, invalid("ntfy_url %q is not an http(s) URL of a topic, like https://ntfy.sh/my-topic", *q.NtfyURL)
			}
		}
		tok := ""
		if q.NtfyToken != nil {
			tok = strings.TrimSpace(*q.NtfyToken)
			if strings.ContainsAny(tok, "\r\n") {
				return nil, invalid("ntfy_token must be one line")
			}
		}
		// The token is independent of the file and the likelier step to fail
		// (key store unusable), so it goes first: a failure leaves the
		// config.toml and the running config as they were.
		if q.NtfyToken != nil {
			if err := d.setNtfyToken(tok); err != nil {
				return nil, fmt.Errorf("the ntfy token could not be stored, nothing was changed: %w", err)
			}
		}
		err := d.editKeys(func(e *keyEdit) {
			if q.MacOS != nil {
				e.set("notify", "macos", *q.MacOS)
			}
			if q.NtfyDetails != nil {
				e.set("notify", "ntfy_details", *q.NtfyDetails)
			}
			if q.NtfyURL != nil {
				e.setOrDelete("notify", "ntfy_url", *q.NtfyURL, *q.NtfyURL == "")
			}
			if q.MinInterval != nil {
				e.setOrDelete("notify", "min_interval", *q.MinInterval, *q.MinInterval == "")
			}
			for _, id := range slices.Sorted(maps.Keys(q.Projects)) {
				e.set("project."+id, "notify", q.Projects[id])
			}
		})
		if err != nil {
			if q.NtfyToken != nil {
				const note = "the ntfy token was stored but config.toml was not changed: "
				var ae *api.Error
				if errors.As(err, &ae) {
					return nil, &api.Error{Code: ae.Code, Message: note + ae.Message}
				}
				return nil, fmt.Errorf(note+"%w", err)
			}
			return nil, err
		}
		reloadErr := d.reload()
		return d.notifyConfig(), reloadErr
	})
	h(api.MNotifyTest, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		var q api.NotifyTestParams
		if err := api.Decode(p, &q); err != nil {
			return nil, err
		}
		switch q.Sender {
		case "", "macos", "ntfy":
		default:
			return nil, invalid("sender must be macos, ntfy or empty (all), not %q", q.Sender)
		}
		return api.NotifyTestResult{Sent: d.notifier.Test(ctx, q.Sender)}, nil
	})
	h(api.MConfigDaemon, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return d.daemonConfig(), nil
	})
	h(api.MConfigSetDaemon, d.setDaemon)
	h(api.MConfigEditor, func(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
		return d.editorConfig(), nil
	})
	h(api.MConfigSetEditor, d.setEditor)
}

// ntfyTokenAccount is the key store account of the ntfy server's bearer
// token (a private server): the same stores as harness keys, never
// config.toml.
const ntfyTokenAccount = "notify:ntfy"

// setNtfyToken stores the token, or removes it when tok is empty. It goes
// nowhere else: not into config.toml, a result or the log.
func (d *Daemon) setNtfyToken(tok string) error {
	if tok == "" {
		if err := d.keys.Delete(harness.KeychainService, ntfyTokenAccount); err != nil && !errors.Is(err, keystore.ErrNotFound) {
			return fmt.Errorf("remove the ntfy token: %v", err)
		}
	} else if err := d.keys.Set(harness.KeychainService, ntfyTokenAccount, tok); err != nil {
		return err
	}
	d.keychainSeen.forget(keyStoredKey(ntfyTokenAccount))
	return nil
}

// ntfyToken reads the token for the ntfy sender ("" for none).
func (d *Daemon) ntfyToken() string {
	tok, err := d.keys.Get(harness.KeychainService, ntfyTokenAccount)
	if err != nil {
		return ""
	}
	return tok
}

// ntfyTokenSet says whether a token is stored (cached like a harness's key).
func (d *Daemon) ntfyTokenSet() bool {
	return d.keychainSeen.has(keyStoredKey(ntfyTokenAccount), func() bool {
		_, err := d.keys.Get(harness.KeychainService, ntfyTokenAccount)
		return err == nil
	})
}

func (d *Daemon) notifyConfig() api.NotifyConfig {
	cfg := d.config()
	out := api.NotifyConfig{
		MacOS: cfg.Notify.MacOSEnabled(), NtfyURL: forge.Redact(cfg.Notify.NtfyURL), NtfyDetails: cfg.Notify.NtfyDetails,
		NtfyTokenSet: d.ntfyTokenSet(),
		MinInterval:  fmtDuration(cfg.Notify.MinIntervalDuration()), Projects: map[string]bool{}, Claimed: d.claimed(),
	}
	for id, p := range cfg.Project {
		out.Projects[id] = p.NotifyEnabled()
	}
	return out
}

func (d *Daemon) daemonConfig() api.DaemonConfig {
	cfg := d.config()
	return api.DaemonConfig{
		Path: cfg.Daemon.Path, StalledAfter: fmtDuration(cfg.StalledAfterDuration()), ConflictCheck: fmtDuration(cfg.Daemon.ConflictCheckInterval()),
		PortRange: append([]int{}, cfg.Daemon.PortRange...), PortBlock: cfg.Daemon.PortBlock, KeyStore: cmp.Or(cfg.Daemon.KeyStore, keystore.Auto),
		CloneDir:   cmp.Or(strings.TrimSpace(cfg.Daemon.CloneDir), config.DefaultCloneDir),
		ConfigFile: d.opts.Layout.Config(),
	}
}

// minConflictCheck keeps the periodic git check from running all the time.
const minConflictCheck = 5 * time.Second

func (d *Daemon) setDaemon(ctx context.Context, c *api.Conn, p json.RawMessage) (any, error) {
	var q api.DaemonPatch
	if err := api.Decode(p, &q); err != nil {
		return nil, err
	}
	if q.StalledAfter != nil && *q.StalledAfter != "" {
		if v, err := time.ParseDuration(*q.StalledAfter); err != nil || v <= 0 {
			return nil, invalid("stalled_after %q is not a duration above 0, like 10m", *q.StalledAfter)
		}
	}
	if q.ConflictCheck != nil && *q.ConflictCheck != "" {
		if v, err := time.ParseDuration(*q.ConflictCheck); err != nil || v < 0 || (v > 0 && v < minConflictCheck) {
			return nil, invalid("conflict_check %q must be 0 (only after turns) or a duration of at least %s, like 30s", *q.ConflictCheck, fmtDuration(minConflictCheck))
		}
	}
	if q.KeyStore != nil && *q.KeyStore != "" && !slices.Contains(keystore.Settings, *q.KeyStore) {
		return nil, invalid("key_store %q is not one of %s", *q.KeyStore, strings.Join(keystore.Settings, ", "))
	}
	if q.CloneDir != nil && *q.CloneDir != "" {
		if _, err := (config.Daemon{CloneDir: *q.CloneDir}).CloneDirOrDefault(); err != nil {
			return nil, invalid("clone_dir %v", err)
		}
	}
	// The range and the block are checked together, as they will be.
	cur := d.config().Daemon
	rng, block := cur.PortRange, cur.PortBlock
	if q.PortBlock != nil {
		if block = *q.PortBlock; block == 0 {
			block = 10
		} else if block < 1 || block > 1000 {
			return nil, invalid("port_block %d must be between 1 and 1000", block)
		}
	}
	if q.PortRange != nil {
		switch r := *q.PortRange; {
		case len(r) == 0:
			rng = []int{20000, 29999}
		case len(r) != 2 || r[0] < 1024 || r[1] > 65535 || r[0] > r[1]:
			return nil, invalid("port_range %v must be two ports [from, to] with 1024 ≤ from ≤ to ≤ 65535", r)
		default:
			rng = r
		}
	}
	if q.PortRange != nil || q.PortBlock != nil {
		if rng[1]-rng[0]+1 < block {
			return nil, invalid("port_range %v is smaller than one block of %d ports", rng, block)
		}
		// Workspaces keep their base port, but every process there is told
		// the new block size, and new blocks are laid out from the new
		// range: a base off that grid would overlap a new workspace's ports.
		used, err := d.store.UsedPorts()
		if err != nil {
			return nil, err
		}
		for base := range used {
			if base < rng[0] || base+block-1 > rng[1] || (base-rng[0])%block != 0 {
				return nil, invalid("a workspace has ports %d–%d, which do not fit blocks of %d from %d to %d; archive it first, or edit config.toml by hand", base, base+cur.PortBlock-1, block, rng[0], rng[1])
			}
		}
	}
	err := d.editKeys(func(e *keyEdit) {
		if q.StalledAfter != nil {
			e.setOrDelete("daemon", "stalled_after", *q.StalledAfter, *q.StalledAfter == "")
		}
		if q.ConflictCheck != nil {
			e.setOrDelete("daemon", "conflict_check", *q.ConflictCheck, *q.ConflictCheck == "")
		}
		if q.PortRange != nil {
			e.setOrDelete("daemon", "port_range", *q.PortRange, len(*q.PortRange) == 0)
		}
		if q.PortBlock != nil {
			e.setOrDelete("daemon", "port_block", *q.PortBlock, *q.PortBlock == 0)
		}
		if q.KeyStore != nil {
			e.setOrDelete("daemon", "key_store", *q.KeyStore, *q.KeyStore == "")
		}
		if q.CloneDir != nil {
			dir := strings.TrimSpace(*q.CloneDir)
			e.setOrDelete("daemon", "clone_dir", dir, dir == "")
		}
	})
	if err != nil {
		return nil, err
	}
	reloadErr := d.reload()
	if q.KeyStore != nil { // keys of the other store are not these
		d.keychainSeen.clear()
		forgeTokens.clear()
		d.bus.Publish(bus.Event{Type: bus.ProjectChanged})
	}
	out := d.daemonConfig()
	if q.PortRange != nil || q.PortBlock != nil {
		out.Note = "new workspaces get ports from the new range; existing ones keep their base port, with the new block size"
	}
	return out, reloadErr
}

// keyEdit collects key changes to config.toml; the first error stops it.
type keyEdit struct {
	cfg []byte
	err error
}

func (e *keyEdit) set(table, key string, v any) { e.setOrDelete(table, key, v, false) }

func (e *keyEdit) setOrDelete(table, key string, v any, remove bool) {
	if e.err != nil {
		return
	}
	if remove {
		e.cfg, e.err = config.DeleteKeyText(e.cfg, table, key)
		return
	}
	e.cfg, e.err = config.SetKeyText(e.cfg, table, key, v)
}

// editKeys changes keys of config.toml as text under its lock; the result
// must load (config.Edit).
func (d *Daemon) editKeys(fn func(e *keyEdit)) error {
	return config.Edit(d.opts.Layout.Config(), func(cfg []byte) ([]byte, error) {
		e := &keyEdit{cfg: cfg}
		fn(e)
		if e.err != nil {
			return nil, e.err
		}
		if _, err := config.Parse(e.cfg); err != nil {
			return nil, &api.Error{Code: acp.CodeInvalidParams, Message: err.Error()}
		}
		return e.cfg, nil
	})
}

// fmtDuration writes a duration as a person would: 10m, 90s, 1h30m, 0.
func fmtDuration(v time.Duration) string {
	if v == 0 {
		return "0"
	}
	s := v.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

func invalid(format string, a ...any) error {
	return &api.Error{Code: acp.CodeInvalidParams, Message: fmt.Sprintf(format, a...)}
}
