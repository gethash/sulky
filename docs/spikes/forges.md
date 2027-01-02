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
- In `default` mode, Claude prompts for a permission request before each invocation: title `sulky: commit` or `sulky: pull_request`, kind `other`, with arguments passed as rawInput. sulky's policies do not match the title, but a rule can name the tool: `tool = "sulky.commit"` (or `sulky.pull_request`, `sulky.pr_status`) targets only that tool.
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
- **Permissions:** Without "Commit statuses: write", the test could not simulate a check (403), but reading checks still worked in a public repository. In a private repository, sulky requires "Checks: read" and "Commit statuses: read"; without these, the entire PR query failed, and sulky missed the merge status. Now only the checks remain unknown (the PR is not marked "ready"), and sulky still receives the pull request and merge state. Use `sulky forge login github` and refer to the workspace guide for these two permissions.

## Public forges: branch names with a slash, compare (2026-12-15)

Read-only, without a token, against public repositories (`internal/forge/live_test.go`, `go test -tags forgelive ./internal/forge -run Live -v`): GitHub `microsoft/vscode` (branch `release/1.100`; unauthenticated limit 60 requests an hour), GitLab.com `gitlab-org/gitlab` (a branch found through the branches API with `search=/`, here `10io/mrf-m65-wrap-long-lines-layout-linelength-in-34-non-api`), Codeberg `forgejo/forgejo` (`v11.0/forgejo`). No finding needed a code change; nothing personal is sent.

- **Escaping a branch in `…/branches/<name>`:** GitHub and Forgejo accept both the slash as it is and `%2F` (`branchPath` keeps the slash). GitLab accepts only `%2F` (`url.PathEscape`); the slash as it is answers 404. A branch that does not exist is a 404 on all three.
- **BranchHead:** `commit.sha` (GitHub) or `commit.id` (GitLab, Forgejo), 40 hex digits on all three.
- **Compare** with two commit ids: GitHub `GET /repos/{o}/{n}/compare/{from}...{to}` answers `status`, `ahead_by`, `behind_by`, `total_commits` and `commits` (`per_page=1` keeps the list short, `ahead_by` still counts all). A comparison of a commit with itself has `ahead_by` 0. Parent and a regular tip: 1; parent and a merge commit's tip: 7 (`release/1.100`), the commits the merge brought.
- GitLab `GET /projects/:id/repository/compare?from=&to=` has no count: the length of `commits` (`compare_same_ref` is true for identical ends; `compare_timeout` and `diffs` come along). Codeberg `GET /repos/{o}/{n}/compare/{from}...{to}` answers `total_commits`, `commits` and `files`; the same commit twice gives 0.
- Parent lookups the test uses: GitHub `commits/{sha}` → `parents[].sha`; GitLab `repository/commits/{sha}` → `parent_ids`; Forgejo `git/commits/{sha}` → `parents[].sha`.
- Versions: Codeberg reported `17.0.0-166-9de2751+gitea-1.22.0` at `/api/v1/version`; GitLab.com answers `/api/v4/version` only with a token (401 without); GitHub is called with `X-GitHub-Api-Version: 2022-11-28`.
- **Check runs** (GitHub) come 100 to a page; `Checks` follows `page=N` until `total_count` is read, at most 10 pages (1,000 runs). A failure seen wins even beyond the cap; a list longer than the cap with no failure is `pending`. GitLab's pipelines are read newest first (`per_page=50`, the newest of each source is on the first page) and Forgejo answers one combined status, so neither pages.
- A compare answer also carries GitLab's `diffs` and GitHub's and Forgejo's `files` (none can be switched off), so after a big move of the base it can exceed the 4 MB body cap; the daemon remembers such a failure for ten minutes instead of asking at every pass.
- Commit ids are checked (4 to 64 hex digits) before a compare URL is built; the endpoints take any revision (`main`, `HEAD~1`), which sulky never passes.
