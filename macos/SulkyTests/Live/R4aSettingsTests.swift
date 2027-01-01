import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// Settings › Projects, Harnesses and
/// Approvals – every change a text edit of config.toml that keeps its
/// comments, refusals in place, the confirmation before approvals go off.
@Suite(.serialized)
struct R4aSettingsTests {
    static func toml(_ d: DaemonFixture) throws -> String {
        try String(contentsOfFile: d.home + "/config.toml", encoding: .utf8)
    }

    /// A project that asks, with a harness that has an ask mode.
    static var asking: DaemonFixture.Options {
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.name = "Web"
        web.approvals = "ask"
        o.projects = [web]
        o.harnessExtra = "ask_mode = \"default\"\nask_modes = [\"default\", \"plan\"]"
        return o
    }

    /// Changing the name writes config.toml and keeps its comments; the
    /// sidebar follows.
    @Test func renameWritesConfigKeepingComments() async throws {
        try await withApp { d, model, api in
            let editor = model.projectEditor
            editor.selected = "web"
            await editor.load(projects: model.projects)
            #expect(editor.config?.id == "web")
            editor.update("name", "web") { $0.name = "Web Two" }
            await editor.settle()
            #expect(editor.config?.name == "Web Two")
            #expect(editor.refusals.isEmpty)
            let toml = try Self.toml(d)
            #expect(toml.contains("Web Two") && toml.contains("# kept by config.Edit"), "config.toml:\n\(toml)")
            try await waitUntil("the sidebar's name") { model.projects.first { $0.id == "web" }?.name == "Web Two" }
        }
    }

    /// A field written after switching projects lands in the project whose
    /// form showed it.
    @Test func writeLandsOnTheProjectThatShowedTheField() async throws {
        var o = DaemonFixture.Options()
        var api = DaemonFixture.Project.web
        api.id = "api"
        api.repos = ["api"]
        o.projects = [.web, api]
        try await withApp(o) { d, model, client in
            let editor = model.projectEditor
            editor.selected = "api"
            await editor.load(projects: model.projects)
            #expect(editor.config?.id == "api")
            // The name field of web's form, committed after the switch.
            editor.update("name", "web") { $0.name = "Renamed" }
            await editor.settle()
            #expect(editor.config?.id == "api" && editor.config?.name != "Renamed", "\(String(describing: editor.config))")
            let web = try await client.call(SulkyMethods.projectConfig, ProjectRef(project: "web"))
            let apiConfig = try await client.call(SulkyMethods.projectConfig, ProjectRef(project: "api"))
            #expect(web.name == "Renamed" && apiConfig.name != "Renamed", "web \(web.name), api \(apiConfig.name)")
        }
    }

    /// Turning “Ask before tools run” off asks first (−32010); Stop Asking
    /// writes it, turning it back on needs nothing.
    @Test func turningAskOffNeedsConfirm() async throws {
        try await withApp(Self.asking) { d, model, api in
            let editor = model.projectEditor
            editor.selected = "web"
            await editor.load(projects: model.projects)
            #expect(editor.config?.approvals == "ask" && editor.config?.guarded == true)
            editor.update("approvals", "web") { $0.approvals = "" }
            await editor.settle()
            let pending = try #require(editor.pending)
            #expect(pending.title == "Stop asking for approvals in Web?")
            #expect(pending.button == "Stop Asking")
            #expect(editor.config?.approvals == "ask", "nothing written before the yes")
            editor.pending = nil
            pending.resend()
            await editor.settle()
            #expect(editor.config?.approvals == "" && editor.pending == nil)
            #expect(!(try Self.toml(d)).contains("approvals"))

            editor.update("approvals", "web") { $0.approvals = "ask" }
            await editor.settle()
            #expect(editor.pending == nil && editor.config?.approvals == "ask")
        }
    }

    /// In a project that asks, with a running session of its harness, the
    /// modes that never ask are known and not offered as the default; the
    /// daemon refuses one as the default.
    @Test func neverAskingModesDisabledAndRefused() async throws {
        try await withApp(Self.asking) { d, model, api in
            try await startSession(api, workspace: "web/a", prompt: "hello")
            try await waitUntil("web/a done") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            let editor = model.projectEditor
            editor.selected = "web"
            await editor.load(projects: model.projects)
            try await waitUntil("the session's options") { editor.options != nil }
            let modes = editor.values(OptionKind.mode, "")
            let never = modes.filter(editor.neverAsks).map(\.value)
            #expect(Set(never) == ["acceptEdits", "auto", "bypassPermissions"], "\(never)")
            #expect(modes.filter { !editor.neverAsks($0) }.map(\.value).contains("default"))

            editor.update("mode", "web") { $0.mode = "bypassPermissions" }
            await editor.settle()
            #expect(editor.refusals["mode"]?.isEmpty == false)
            #expect(editor.config?.mode == "")
            editor.update("mode", "web") { $0.mode = "default" }
            await editor.settle()
            #expect(editor.refusals["mode"] == nil && editor.config?.mode == "default")
        }
    }

    /// Add Repo… adds a second repo, − removes it after a yes; the last
    /// repo cannot go.
    @Test func addAndRemoveRepo() async throws {
        try await withApp { d, model, api in
            let editor = model.projectEditor
            editor.selected = "web"
            await editor.load(projects: model.projects)
            let dir = try await d.createRepo("api")
            editor.addRepo(path: dir)
            await editor.settle()
            #expect(editor.config?.repos.map(\.name) == ["web", "api"])
            #expect((try Self.toml(d)).components(separatedBy: "[[project.web.repo]]").count == 3)

            editor.confirmRemoveRepo("api", from: try #require(editor.config))
            let pending = try #require(editor.pending)
            #expect(pending.title.contains("api"))
            editor.pending = nil
            pending.resend()
            await editor.settle()
            #expect(editor.config?.repos.map(\.name) == ["web"])
            #expect((try Self.toml(d)).contains("# kept by config.Edit"))

            editor.removeRepo("web")
            await editor.settle()
            #expect(editor.refusals["repos"]?.isEmpty == false)
            #expect(editor.config?.repos.count == 1)
        }
    }

    /// − under the project list asks, `project.remove` takes the project
    /// out of config.toml and the list; a project with an active session
    /// asks again in the daemon's words and stays until the second yes.
    @Test func removeProjectAsksAndLeavesTheList() async throws {
        var o = DaemonFixture.Options()
        var api = DaemonFixture.Project.web
        api.id = "api"
        api.repos = ["api"]
        o.projects = [.web, api]
        try await withApp(o) { d, model, client in
            let editor = model.projectEditor
            var removed: [String] = []
            editor.onRemoved = { removed.append($0) }
            editor.selected = "api"
            await editor.load(projects: model.projects)
            editor.confirmRemoveProject("api", name: "")
            let pending = try #require(editor.pending)
            #expect(pending.title == "Remove project api?")
            #expect(pending.message.hasPrefix("Its workspaces stay on disk."))
            editor.pending = nil
            pending.resend()
            await editor.settle()
            #expect(removed == ["api"] && editor.selected == nil, "\(removed)")
            let toml = try Self.toml(d)
            #expect(!toml.contains("[project.api]") && toml.contains("# kept by config.Edit"), "config.toml:\n\(toml)")
            try await waitUntil("api leaves the sidebar") { !model.projects.contains { $0.id == "api" } }

            try await startSession(client, workspace: "web/a", prompt: "hello")
            try await waitUntil("web/a done") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            editor.selected = "web"
            await editor.load(projects: model.projects)
            editor.removeProject("web", name: "web")
            await editor.settle()
            let again = try #require(editor.pending)
            #expect(again.button == "Remove Anyway" && again.message.contains("active session"), "\(again.message)")
            #expect((try Self.toml(d)).contains("[project.web]"), "nothing removed before the second yes")
        }
    }

    /// Add Project… puts the project into config.toml, the list and the
    /// sidebar, with a note about its instructions; a bad name is refused.
    @Test func addProjectAppearsInListAndSidebar() async throws {
        try await withApp { d, model, api in
            let dir = try await d.createRepo("shop")
            try d.write("AGENTS.md", "# shop\n", in: dir)
            try await d.commit(in: dir, "instructions")
            let (p, err) = await model.addProject(ProjectAddParams(id: "shop", harness: "fake", repos: [ProjectRepo(name: "shop", path: dir)]))
            #expect(p?.id == "shop" && err == nil)
            #expect(model.result?.text.contains("AGENTS.md found in shop") == true)
            try await waitUntil("in the sidebar") { model.projects.contains { $0.id == "shop" } }
            let toml = try Self.toml(d)
            #expect(toml.contains("[project.shop]") && toml.contains("# kept by config.Edit"))

            let (bad, refusal) = await model.addProject(ProjectAddParams(id: "Not Valid!", harness: "fake", repos: [ProjectRepo(name: "shop", path: dir)]))
            #expect(bad == nil && refusal?.isEmpty == false)
        }
    }

    /// Set Key… stores the key for the daemon; the list says it is there
    /// and never shows it; Remove Key… takes it away.
    @Test func setAndRemoveKeyNeverEchoesIt() async throws {
        var o = DaemonFixture.Options()
        o.harnessAuth = "api_key"
        o.harnessExtra = "key_env = \"FAKE_KEY\""
        try await withApp(o) { d, model, api in
            let set = try await api.call(SulkyMethods.harnessSetKey, HarnessKeyParams(name: "fake", key: "sk-secret-123"))
            #expect(set.keyStored)
            let list = try await api.call(SulkyMethods.harnessList)
            let shown = String(decoding: try JSONEncoder().encode(list), as: UTF8.self)
            #expect(list.first { $0.name == "fake" }?.keyStored == true && !shown.contains("sk-secret"))
            let keys = try String(contentsOfFile: d.home + "/keys.json", encoding: .utf8)
            #expect(keys.contains("sk-secret-123"))

            let removed = try await api.call(SulkyMethods.harnessDeleteKey, HarnessKeyParams(name: "fake"))
            #expect(!removed.keyStored)
            #expect(!(try String(contentsOfFile: d.home + "/keys.json", encoding: .utf8)).contains("sk-secret"))
        }
    }

    /// Settings › Harnesses' rows from the model's `harness.list`: a key in
    /// the daemon's environment is named (sessions never get it), an npx
    /// adapter's pin read from its version; after a session the harness's
    /// options, with the modes that ask marked.
    @Test func harnessRowsFromTheList() async throws {
        var o = Self.asking
        o.harnessAuth = "api_key"
        o.harnessExtra += "\nkey_env = \"FAKE_KEY\""
        o.env["FAKE_KEY"] = "sk-from-env"
        try await withApp(o) { d, model, api in
            try await waitUntil("the list") { model.harnesses.contains { $0.name == "fake" } }
            let fake = try #require(model.harnesses.first { $0.name == "fake" })
            #expect(fake.keyInEnv && !fake.keyStored && fake.installed)
            #expect(fake.cliVersion.isEmpty && HarnessSettings.adapterVersion(fake) == nil)
            #expect(HarnessSettings.adapterVersion(HarnessInfo(version: "@agentclientprotocol/claude-agent-acp@0.9.3")) == "0.9.3")
            #expect(model.harnessOptions["fake"] == nil, "no session has run yet")

            _ = try await api.call(SulkyMethods.harnessSetKey, HarnessKeyParams(name: "fake", key: "sk-keychain"))
            try await startSession(api, workspace: "web/a", prompt: "hello")
            try await waitUntil("web/a done") { model.row("web/a")?.session?.state == SessionState.awaitingInput }
            await model.loadOptions(harness: "fake")
            let options = try #require(model.harnessOptions["fake"])
            let modes = options.options.first { $0.kind == OptionKind.mode }?.values ?? []
            #expect(Set(modes.filter(\.asks).map(\.value)) == ["default", "plan"])
            #expect(model.harnesses.first { $0.name == "fake" }?.keyStored == true)
            let never = modes.filter { ProjectEditor.neverAsks($0, guarded: true, options: options) }.map(\.value)
            #expect(Set(never) == ["acceptEdits", "auto", "bypassPermissions"], "\(never)")
        }
    }

    /// The GitHub token: from the keychain after Set Token…, gone after
    /// Sign Out; from the daemon's environment otherwise. The fixture's
    /// fake GitHub is another api_url than api.github.com, so GH_TOKEN does
    /// not go there, only the enterprise variables do.
    @Test func forgeTokenSourcesKeychainAndEnv() async throws {
        var o = DaemonFixture.Options()
        o.forge = true
        o.forgeToken = false
        try await withApp(o) { d, model, api in
            var st = try await api.call(SulkyMethods.forgeStatus, ForgeStatusParams())
            #expect(st.user.isEmpty && st.tokenSource.isEmpty)
            st = try await api.call(SulkyMethods.forgeSetToken, ForgeTokenParams(forge: "github", token: FakeGH.token))
            #expect(st.user == FakeGH.user && st.tokenSource == "keychain")
            st = try await api.call(SulkyMethods.forgeLogout, ForgeTokenParams(forge: "github"))
            #expect(st.user.isEmpty && st.tokenSource.isEmpty)
        }
        o.env["GH_ENTERPRISE_TOKEN"] = FakeGH.token
        try await withApp(o) { d, model, api in
            let st = try await api.call(SulkyMethods.forgeStatus, ForgeStatusParams())
            #expect(st.user == FakeGH.user && st.tokenSource == "GH_ENTERPRISE_TOKEN")
        }
    }

    /// Add Account…: a GitLab host the config does not list goes into
    /// `[forge.gitlab] hosts` with its token in the keychain; Accounts
    /// lists it; a host another forge serves is refused. (127.0.0.1 has no
    /// API on 443: the account says so without a lookup.)
    @Test func addAccountAddsAGitLabHost() async throws {
        try await withApp { d, model, api in
            var form = AddAccountForm()
            #expect(form.forge == ForgeType.gitlab && !form.canAdd)
            form.host = "https://127.0.0.1/group/project"
            form.token = " gl-token \n"
            #expect(form.canAdd && form.params == ForgeTokenParams(forge: "gitlab", host: "127.0.0.1", token: "gl-token"))
            let st = try await api.call(SulkyMethods.forgeSetToken, form.params)
            let gl = try #require(st.forges.first { $0.forge == "gitlab" && $0.host == "127.0.0.1" })
            #expect(gl.tokenSource == "keychain")
            let toml = try Self.toml(d)
            #expect(toml.contains("'127.0.0.1'") && toml.contains("# kept by config.Edit"), "config.toml:\n\(toml)")
            let keys = try String(contentsOfFile: d.home + "/keys.json", encoding: .utf8)
            #expect(keys.contains("forge:gitlab:127.0.0.1") && keys.contains("gl-token"))
            let listed = try await api.call(SulkyMethods.forgeStatus, ForgeStatusParams())
            #expect(HarnessSettings.accountList(listed).contains { $0.forge == "gitlab" && $0.host == "127.0.0.1" })

            var other = AddAccountForm()
            other.forge = ForgeType.forgejo
            other.host = "127.0.0.1"
            other.token = "x"
            await #expect(throws: (any Error).self) { _ = try await api.call(SulkyMethods.forgeSetToken, other.params) }
        }
    }

    /// Settings › Projects: “Give sessions sulky's tools” and “Agent pull
    /// requests” write `sulky_tools` and `agent_prs` as text edits; both
    /// start at the daemon's defaults (on, propose).
    @Test func sulkyToolsAndAgentPullRequests() async throws {
        try await withApp { d, model, api in
            let editor = model.projectEditor
            editor.selected = "web"
            await editor.load(projects: model.projects)
            #expect(editor.config?.sulkyTools == true && editor.config?.agentPrs == "propose")
            editor.setSulkyTools(false, "web")
            await editor.settle()
            #expect(editor.config?.sulkyTools == false && editor.refusals.isEmpty)
            #expect(try Self.toml(d).contains("sulky_tools = false"))
            editor.setSulkyTools(true, "web")
            await editor.settle()
            editor.setAgentPRs("open", "web")
            await editor.settle()
            #expect(editor.config?.sulkyTools == true && editor.config?.agentPrs == "open" && editor.refusals.isEmpty, "\(editor.refusals)")
            let toml = try Self.toml(d)
            #expect(toml.contains("sulky_tools = true") && toml.contains("agent_prs = 'open'") && toml.contains("# kept by config.Edit"), "config.toml:\n\(toml)")
            #expect(ProjectEditor.agentPRChoices.map(\.value) == ["propose", "open"])
        }
    }

    @Test func agentWorkspaceLimitWritesAndResets() async throws {
        try await withApp { d, model, _ in
            let editor = model.projectEditor
            editor.selected = "web"
            await editor.load(projects: model.projects)
            #expect(editor.config?.maxAgentWorkspaces == 3)
            editor.setMaxAgentWorkspaces("5", "web")
            await editor.settle()
            #expect(editor.config?.maxAgentWorkspaces == 5)
            let changed = try Self.toml(d)
            #expect(changed.contains("max_agent_workspaces = 5"))
            editor.setMaxAgentWorkspaces("-1", "web")
            #expect(editor.refusals["max_agent_workspaces"] != nil)
            editor.setMaxAgentWorkspaces("0", "web")
            await editor.settle()
            #expect(editor.config?.maxAgentWorkspaces == 0)
            editor.setMaxAgentWorkspaces("", "web")
            await editor.settle()
            #expect(editor.config?.maxAgentWorkspaces == 3)
            let reset = try Self.toml(d)
            #expect(!reset.contains("max_agent_workspaces"))
        }
    }

    /// Settings › Harnesses names whose login a subscription is, unless
    /// the harness is named after it.
    @Test func loginProviderBesideTheLogin() {
        #expect(HarnessSettings.loginProvider(HarnessInfo(name: "codex", loginProvider: "ChatGPT")) == "ChatGPT")
        #expect(HarnessSettings.loginProvider(HarnessInfo(name: "claude", loginProvider: "Claude")) == nil)
        #expect(HarnessSettings.loginProvider(HarnessInfo(name: "opencode")) == nil)
        #expect(HarnessSettings.loginProvider(HarnessInfo(name: "antigravity", loginProvider: "Google")) == "Google")
    }

    /// The tester against the project's rules, in the words of Settings ›
    /// Approvals; add, move and remove keep config.toml's order and
    /// comments.
    @Test func policyTestAgainstRules() async throws {
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.policies = ["kind = \"execute\"\ncommand = \"^npm test\"\naction = \"allow\"",
                        "kind = \"execute\"\ncommand = \"rm -rf\"\naction = \"deny\""]
        o.projects = [web]
        try await withApp(o) { d, model, api in
            var list = try await api.call(SulkyMethods.policyList, ProjectRef(project: "web"))
            #expect(list.rules.count == 2)
            let denied = try await api.call(SulkyMethods.policyTest, PolicyTestParams(project: "web", kind: "execute", command: "npm test && rm -rf ~"))
            #expect(PolicySettings.verdict(denied, rules: list.rules) == "rule 1 does not match (chained) · rule 2 denies", "\(denied)")
            let chained = try await api.call(SulkyMethods.policyTest, PolicyTestParams(project: "web", kind: "execute", command: "npm test && ls"))
            #expect(PolicySettings.verdict(chained, rules: list.rules) == "rule 1 does not match (chained) · sulky asks", "\(chained)")
            let plain = try await api.call(SulkyMethods.policyTest, PolicyTestParams(project: "web", kind: "execute", command: "npm test"))
            #expect(PolicySettings.verdict(plain, rules: list.rules) == "rule 1 allows")
            let none = try await api.call(SulkyMethods.policyTest, PolicyTestParams(project: "web", kind: "execute", command: "ls"))
            #expect(PolicySettings.verdict(none, rules: list.rules) == "no rule matches – sulky asks")

            list = try await api.call(SulkyMethods.policyAdd, PolicyAddParams(project: "web", rule: Policy(kind: "execute", command: "^ls", action: PolicyAction.allow)))
            #expect(list.rules.map(\.command) == ["^npm test", "rm -rf", "^ls"])
            list = try await api.call(SulkyMethods.policyMove, PolicyMoveParams(project: "web", from: 2, to: 0, hash: list.rules[2].hash))
            #expect(list.rules.map(\.command) == ["^ls", "^npm test", "rm -rf"])
            list = try await api.call(SulkyMethods.policyRemove, PolicyRemoveParams(project: "web", index: 2, hash: list.rules[2].hash))
            #expect(list.rules.map(\.command) == ["^ls", "^npm test"])
            let toml = try Self.toml(d)
            #expect(toml.contains("# kept by config.Edit"))
            #expect((toml.range(of: "^ls")?.lowerBound)! < (toml.range(of: "^npm test")?.lowerBound)!)
        }
    }

    /// A rule's name shows where it decides: the transcript says “allowed
    /// by policy “echo””, a rule without a name by its pattern.
    @Test func namedRuleShowsInTheTranscript() async throws {
        var o = DaemonFixture.Options()
        var web = DaemonFixture.Project.web
        web.policies = ["name = \"echo\"\nkind = \"execute\"\ncommand = \"^echo \"\naction = \"allow\""]
        o.projects = [web]
        try await withApp(o) { d, model, api in
            let list = try await api.call(SulkyMethods.policyList, ProjectRef(project: "web"))
            #expect(list.rules.map(\.name) == ["echo"])
            try await startSession(api, workspace: "web/a", prompt: "PERMIT")
            model.select(ref: "web/a")
            try await waitUntil("the rule decided") { model.session.entries.contains { $0.kind == "decision" && $0.decidedBy == "policy" } }
            let entry = try #require(model.session.entries.first { $0.kind == "decision" })
            #expect(entry.rule == "echo")
            #expect(ToolLine.decision(entry.text, by: entry.decidedBy, rule: entry.rule)?.words == "allowed by policy “echo”")
            #expect(ToolLine.decision(entry.text, by: entry.decidedBy)?.words == "allowed by policy")
            #expect(ToolLine.decision(entry.text)?.words == "allowed once")
        }
    }
}
