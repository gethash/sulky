# GitHub, GitLab and Forgejo integration findings

sulky speaks to all three forges through their REST APIs (`internal/forge`), without `gh`, `glab`, or `tea`. The tests use a fake forge (`internal/forge/forgetest`), in each dialect; here is what was tested against the real services.

## Forgejo 11.0.16 (local container)

Verified with `codeberg.org/forgejo/forgejo:11` (reports `11.0.16+gitea-1.22.0`) on 127.0.0.1, a disposable daemon (`FORGEJO_TOKEN`, `[forge.forgejo] hosts = ["127.0.0.1"]`, `api_url = "http://127.0.0.1:3300/api/v1"`), and the fake agent. The container and image are removed afterwards.

- **Token-Scopes:** `write:repository` and `read:user` are sufficient for all sulky operations: `/user`, listing, creating, modifying, and reading pull requests, as well as reading the combined commit status. Creating a repository would require `write:user`, but sulky never does that.
- **Draft:** The title prefix `WIP: ` makes the PR a draft (`draft: true` in the API, `mergeable: false`). Without the prefix in the title (renamed) it is no longer a draft.
- **Checks:** A commit status `pending` appears as `pending`, `success` as `success` in the combined status (`/commits/{sha}/status`). Afterward, the PR in the inbox is marked as "ready to merge" (READY).
- **Squash-Merge:** `merged: true`, `state: closed`, `head.sha` remains the branch head. sulky shows `PR #1 merged`, `ws prune` refers to "pull request merged" and would archive (the branch is considered landed).
- **Foreign-added PR:** A branch manually pushed, whose PR was created via the API (as in the browser), will be adopted on the next query (`PR #3 open`).
- **Tools for agents:** The Fake Agent launches the real `sulky mcp`. `commit` commits with a trailer, `pull_request` creates a proposal (`sulky inbox`: PROPOSED), `sulky ws pr` opens it with the title and text provided by the agent, `pr_status` reports `#2 …, open, checks none, can be merged`.
- Unverified: Forgejo Actions (no Runner inside the container); action status messages end up in the same combined status according to the documentation.

## Claude Code (haiku) with sulky’s tools

Disposable Daemon, project with `approvals = "ask"` and `model = "haiku"`, local repo without Forge; a few tokens of the subscription.

- Claude finds the tools without further indication. On "Open a pull request for this change titled …" it uses `sulky: pull_request`, not `gh`.
- In `default` mode, Claude prompts for a permission request before each invocation: title `sulky: commit` or `sulky: pull_request`, kind `other`, with arguments passed as rawInput. sulky's policies currently cannot target these requests specifically (they know the kind, command, and path, but not the title).
- `commit` creates the commit with `Assisted-by: Claude Haiku 5.5`. The agent's response mentions the sha and number of modified files.
- `pull_request`: The agent then states itself that the proposal is waiting in sulky's Inbox. Claude appends its own line `🤖 Generated with [Claude Code](…)` to the PR text; sulky takes over the text as it is received. Decided: This remains unchanged; anyone who prefers otherwise should specify it in the project's instructions (`AGENTS.md`), which the agent follows.

## GitLab 19.6.2 (self-hosted instance)

Disposable project, Personal Access Token with scope `api` (only in the key file of a disposable daemon), Fake agent for the tools. Then merge requests closed and test branches deleted.

- `ws pr --draft` creates `!1` with title `Draft: …`; the API reports `draft: true`, `detailed_merge_status: draft_status`.
- Immediately after creation, GitLab reports `detailed_merge_status: preparing` (sulky: unknown), shortly thereafter `mergeable`.
- An external commit status sets up its own pipeline with `source: external` (`running`, then `success`). sulky takes the latest per source; after `success` and without a draft, the MR is READY with `checks: success`.
- Agent suggestion → `!2` with agent title and text. A manually pushed branch with MR via the API (`!3`) is accepted.
- Squash-merge: `state: merged`; in a single commit, `sha` and `squash_commit_sha` are identical. sulky shows `merged`, `ws prune` refers to "pull request merged". GitLab deletes the source branch upon merge (project setting), sulky does not interfere with this.

## GitHub

Disposable Repo (public), fine-grained token only for that purpose (pull requests read/write, contents read); first actual `sulky ws pr`. After that, PRs closed and branches deleted.

- `ws pr --draft` opens `#1` as a Draft (`mergeable_state: clean`) despite being a Draft: sulky treats Drafts itself as non-mergeable. "Ready for review" can only be set via GraphQL; after that, the PR is marked as READY.
- Immediately after creation: `mergeable: null`, `mergeable_state: unknown` (sulky: unknown).
- Agent suggestion → `#2`, foreign PR `#3` accepted, Squash merge → `merged`, `ws prune` refers to "pull request merged".
- **Permissions:** Without "Commit statuses: write", the test could not simulate a check (403), but reading checks still worked in a public repository. In a private repository, sulky requires "Checks: read" and "Commit statuses: read"; without these, the entire PR query failed, and sulky missed the merge status. Now only the checks remain unknown (the PR is not marked "ready"), and sulky still receives the pull request and merge state. Use `sulky forge login github` and refer to the README for these two permissions.
