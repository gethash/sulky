// Package live holds the live tests: sulky against the real harnesses the
// person is logged in to (Claude Code, OpenCode, Antigravity CLI, Codex),
// in place of the hand test's harness items. They spend the person's
// subscription, so they build only with `-tags live` (`make live`) and
// never run in `make check` or CI; docs/testing.md#live-tests says how
// they are run and what they keep.
package live
