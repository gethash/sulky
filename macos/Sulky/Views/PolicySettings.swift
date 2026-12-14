import SulkyKit
import SwiftUI

/// Settings › Approvals: a project's approval rules in order (the
/// first match wins, without a match sulky asks), how often each decided in
/// the last 7 days, and a tester. Every change is a text edit of
/// config.toml (`policy.add`, `.update`, `.remove`, `.move`, with the rule's
/// hash so a changed file is refused instead of hit); the tester runs
/// `policy.test` and shows the rule chain up to the decision. The table
/// selects a rule (↑↓ when focused) and the + − Edit… bar under it acts on
/// it; ↩ or a double click edits, ⌫ removes after asking, ⌘↑ ⌘↓ move.
/// Actions are words, not colors.
struct PolicySettings: View {
    @Environment(AppModel.self) private var model
    @State private var project: String?
    @State private var rules: [PolicyRule] = []
    @State private var refusals: [String: String] = [:]
    @State private var editing: RuleEdit?
    @State private var removing: PolicyRule?
    @State private var command: String
    @State private var result: PolicyTestResult?
    /// The stop the tester assumes after the rules (`policy.test stop`).
    @State private var stop = StopID.ask
    /// The selected rule's place.
    @State private var selected: Int?
    @FocusState private var tableFocused: Bool
    private let staged: Bool

    init() {
        staged = false
        _command = State(initialValue: "")
    }

    /// A project's rules and a test without a daemon (the gallery).
    init(staged project: String, rules: [PolicyRule], command: String = "", result: PolicyTestResult? = nil, selected: Int? = nil) {
        staged = true
        _selected = State(initialValue: selected)
        _project = State(initialValue: project)
        _rules = State(initialValue: rules)
        _command = State(initialValue: command)
        _result = State(initialValue: result)
    }

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: Space.s3) {
                header
                table
                bar
                Text("An allow never covers chained or redirected commands (;, &&, |, $( …) unless allow_compound is set; evaluation then goes on, so a later deny applies.",
                     comment: "Settings › Approvals: foot of the table")
                    .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
                RefusalList(refusals: refusals)
                tester
            }
            .padding(.horizontal, 30)
            .padding(.vertical, Space.s5)
        }
        .scrollBounceBehavior(.basedOnSize)
        .font(.style(.body))
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .background(Palette.window)
        .task(id: project) { await load() }
        .onChange(of: project) { selected = nil }
        .onChange(of: model.projects.map(\.id)) { if project == nil { project = model.projects.first?.id } }
        // Edit Pattern… on a suggested rule: the rule prefilled in Add Rule.
        .onChange(of: model.policyDraft?.id, initial: true) {
            guard let d = model.policyDraft, !staged else { return }
            model.policyDraft = nil
            project = d.project
            editing = RuleEdit(rule: nil, draft: d.rule)
        }
        .sheet(item: $editing) { e in
            RuleSheet(edit: e) { rule in await save(e, rule) }
        }
        .confirmationDialog(Text("Remove rule \((removing?.index ?? 0) + 1)?", comment: "Settings › Approvals: confirmation"),
                            isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), presenting: removing) { r in
            Button(role: .destructive) { Task { await remove(r) } } label: { Text("Remove Rule", comment: "Settings › Approvals") }
        } message: { _ in
            Text("Requests it decided go to the next rule, or to you.", comment: "Settings › Approvals: confirmation text")
        }
    }

    private var header: some View {
        HStack(spacing: Space.s3) {
            Picker(selection: Binding(get: { project ?? "" }, set: { project = $0 })) {
                ForEach(model.projects, id: \.id) { p in Text(verbatim: p.name.isEmpty ? p.id : p.name).tag(p.id) }
            } label: { Text("Project", comment: "Settings › Approvals") }
                .labelsHidden()
                .pickerStyle(.menu)
                .fixedSize()
            Spacer()
            Text("first match wins · default ask", comment: "Settings › Approvals: how rules are evaluated")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
        }
    }

    // MARK: The rules

    /// Column widths of the table.
    private enum Col {
        static let index: CGFloat = 28
        static let name: CGFloat = 100
        static let kind: CGFloat = 120
        static let action: CGFloat = 120
        static let hits: CGFloat = 80
    }

    private var table: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: Space.s4) {
                head(LocalizedStringResource("#", comment: "Settings › Approvals: column, the rule's place")).frame(width: Col.index, alignment: .leading)
                head(LocalizedStringResource("Name", comment: "Settings › Approvals: column, the rule's optional name")).frame(width: Col.name, alignment: .leading)
                head(LocalizedStringResource("Kind", comment: "Settings › Approvals: column")).frame(width: Col.kind, alignment: .leading)
                head(LocalizedStringResource("Command / path", comment: "Settings › Approvals: column")).frame(maxWidth: .infinity, alignment: .leading)
                head(LocalizedStringResource("Action", comment: "Settings › Approvals: column")).frame(width: Col.action, alignment: .leading)
                head(LocalizedStringResource("Last 7 days", comment: "Settings › Approvals: column, how often the rule decided"))
                    .frame(width: Col.hits, alignment: .trailing)
            }
            .padding(.horizontal, Space.s2)
            .padding(.bottom, Space.s2)
            ForEach(rules, id: \.index) { r in
                Divider()
                row(r)
            }
            Divider()
            if rules.isEmpty, project != nil {
                Text("No rules – sulky asks you for every tool call the agent wants to run.", comment: "Settings › Approvals: no rules")
                    .foregroundStyle(Palette.dim)
                    .padding(.vertical, Space.s3)
            }
        }
        .focusable()
        .focused($tableFocused)
        .onKeyPress(keys: [.upArrow, .downArrow]) { press in
            let delta = press.key == .upArrow ? -1 : 1
            if press.modifiers.contains(.command) {
                guard let r = selectedRule else { return .ignored }
                Task { await move(r, by: delta) }
            } else {
                step(delta)
            }
            return .handled
        }
        .onKeyPress(.return) {
            guard let r = selectedRule else { return .ignored }
            editing = RuleEdit(rule: r)
            return .handled
        }
        .onKeyPress(keys: [.delete, .deleteForward]) { _ in
            guard let r = selectedRule else { return .ignored }
            removing = r
            return .handled
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Rules", comment: "Settings › Approvals: the table"))
    }

    private var selectedRule: PolicyRule? {
        selected.flatMap { i in rules.first { $0.index == i } }
    }

    /// ↑↓: the next rule up or down; from none, the first or the last.
    private func step(_ delta: Int) {
        guard !rules.isEmpty else { return }
        guard let i = selected else { selected = delta > 0 ? 0 : rules.count - 1; return }
        selected = min(max(i + delta, 0), rules.count - 1)
    }

    /// + − Edit… under the table, acting on the selected rule, and the keys.
    private var bar: some View {
        HStack(spacing: 6) {
            Button { editing = RuleEdit(rule: nil) } label: { Image(systemName: "plus").frame(width: 12) }
                .disabled(project == nil)
                .accessibilityIdentifier("policy.add")
                .help(Text("Add Rule…", comment: "Settings › Approvals"))
                .accessibilityLabel(Text("Add Rule…", comment: "Settings › Approvals"))
            Button { removing = selectedRule } label: { Image(systemName: "minus").frame(width: 12) }
                .disabled(selectedRule == nil)
                .help(Text("Remove Rule…", comment: "Settings › Approvals"))
                .accessibilityLabel(Text("Remove Rule…", comment: "Settings › Approvals"))
            Button { if let r = selectedRule { editing = RuleEdit(rule: r) } } label: { Text("Edit…", comment: "Settings › Approvals: the button under the table") }
                .disabled(selectedRule == nil)
                .accessibilityIdentifier("policy.edit")
            Spacer()
            Text("↑↓ select · ↩ or double-click edits · ⌫ removes · ⌘↑ ⌘↓ move", comment: "Settings › Approvals: keys of the table")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
        }
        .controlSize(.small)
    }

    private func head(_ t: LocalizedStringResource) -> some View {
        Text(t).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
    }

    // A row in three parts (cells, clicks, accessibility): as one chain it
    // took the type checker too long.
    private func row(_ r: PolicyRule) -> some View {
        let isSelected = selected == r.index
        let clickable = cells(r)
            .frame(minHeight: 33)
            .padding(.horizontal, Space.s2)
            .background(isSelected ? Palette.fill2 : .clear)
            .contentShape(Rectangle())
            .onTapGesture {
                selected = r.index
                tableFocused = true
            }
            .simultaneousGesture(TapGesture(count: 2).onEnded { editing = RuleEdit(rule: r) })
            .contextMenu { menu(r) }
        return accessible(clickable, r, selected: isSelected)
    }

    private func cells(_ r: PolicyRule) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s4) {
            Text(verbatim: "\(r.index + 1)").monospacedDigit().frame(width: Col.index, alignment: .leading)
            Text(verbatim: r.name.isEmpty ? "–" : r.name).foregroundStyle(r.name.isEmpty ? Palette.dim : Palette.ink)
                .lineLimit(1).truncationMode(.tail).frame(width: Col.name, alignment: .leading)
            Text(verbatim: r.kind.isEmpty || r.kind == "*" ? String(localized: "any", comment: "Settings › Approvals: a rule for every tool kind") : r.kind)
                .frame(width: Col.kind, alignment: .leading)
            pattern(r)
            Text(verbatim: actionWord(r.action)).fontWeight(r.action == PolicyAction.deny ? .medium : .regular)
                .frame(width: Col.action, alignment: .leading)
            Text(verbatim: "\(r.hits7d)").monospacedDigit().foregroundStyle(Palette.dim).frame(width: Col.hits, alignment: .trailing)
        }
    }

    private func accessible(_ row: some View, _ r: PolicyRule, selected isSelected: Bool) -> some View {
        // Spelled out: the combined row's own label can come back empty.
        let parts: [String] = [String(r.index + 1), r.name, r.kind, r.tool, r.command, r.path, actionWord(r.action)]
        let label: String = parts.filter { !$0.isEmpty }.joined(separator: ", ")
        // The tester's mark, which the combined row would not expose.
        let mark: String = result.flatMap { Self.traceMark(rule: r.index, $0)?.word } ?? ""
        return row
            .accessibilityAddTraits(isSelected ? .isSelected : [])
            .accessibilityElement(children: .combine)
            .accessibilityLabel(Text(verbatim: label))
            .accessibilityValue(Text(verbatim: mark))
            .accessibilityIdentifier("policy.rule.\(r.index)")
            .accessibilityAction(named: Text("Edit Rule…", comment: "Settings › Approvals")) { editing = RuleEdit(rule: r) }
            .accessibilityAction(named: Text("Move Up", comment: "Settings › Approvals")) { Task { await move(r, by: -1) } }
            .accessibilityAction(named: Text("Move Down", comment: "Settings › Approvals")) { Task { await move(r, by: 1) } }
            .accessibilityAction(named: Text("Remove Rule…", comment: "Settings › Approvals")) { removing = r }
    }

    @ViewBuilder private func menu(_ r: PolicyRule) -> some View {
        Button { editing = RuleEdit(rule: r) } label: { Text("Edit Rule…", comment: "Settings › Approvals") }
        Button { Task { await move(r, by: -1) } } label: { Text("Move Up", comment: "Settings › Approvals") }
            .disabled(r.index == 0)
        Button { Task { await move(r, by: 1) } } label: { Text("Move Down", comment: "Settings › Approvals") }
            .disabled(r.index == rules.count - 1)
        Divider()
        Button { removing = r } label: { Text("Remove Rule…", comment: "Settings › Approvals") }
    }

    /// The command and path patterns as written; a rule with neither
    /// covers every request of its kind. A tool rule names its MCP tool.
    @ViewBuilder private func pattern(_ r: PolicyRule) -> some View {
        HStack(spacing: Space.s2) {
            if !r.tool.isEmpty {
                Text("tool", comment: "Settings › Approvals: before an MCP tool's name (server.tool)").font(.style(.meta)).foregroundStyle(Palette.dim)
                Text(verbatim: r.tool).font(.style(.code))
            }
            if !r.command.isEmpty { Text(verbatim: r.command).font(.style(.code)) }
            if !r.path.isEmpty {
                Text("path", comment: "Settings › Approvals: before a path pattern").font(.style(.meta)).foregroundStyle(Palette.dim)
                Text(verbatim: r.path).font(.style(.code))
            }
            if r.allowCompound {
                Text("chained too", comment: "Settings › Approvals: allow_compound is set").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            // The tester's trace on the rule it reached: the one that
            // decided, the allows a chained command passed.
            if let result, let mark = Self.traceMark(rule: r.index, result) {
                Text(verbatim: "← " + mark.word).font(.style(.meta)).fontWeight(mark.decided ? .medium : .regular)
                    .foregroundStyle(mark.decided ? Palette.ink : Palette.dim)
                    .lineLimit(1)
                    .accessibilityIdentifier("policy.trace.\(r.index)")
            }
        }
        .lineLimit(1)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    // MARK: The tester

    private var tester: some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            HStack(spacing: Space.s2) {
                Text("Test a command", comment: "Settings › Approvals").fontWeight(.medium)
                Spacer(minLength: Space.s2)
                // Keep the stop selector in the card header so the input and result
                // stay in place.
                Picker(selection: $stop) {
                    ForEach(StopRing.order, id: \.self) { Text(verbatim: StopRing.word($0)).tag($0) }
                } label: {
                    Text("Mode after the rules", comment: "Settings › Approvals: the mode-ring stop the tester assumes once no rule decides")
                }
                .pickerStyle(.menu)
                .fixedSize()
                .accessibilityIdentifier("policy.test.stop")
            }
            TextField(text: $command, prompt: Text(verbatim: "npm test")) { Text("Test a command", comment: "Settings › Approvals") }
                .labelsHidden()
                .textFieldStyle(.roundedBorder)
                .font(.style(.code))
                .onSubmit { Task { await test() } }
                .accessibilityIdentifier("policy.test.command")
            if let result {
                HStack(spacing: Space.s2) {
                    // An ask is not a waiting approval: gray, not signal.
                    Dot(color: result.action == PolicyAction.deny ? Palette.red : result.action == PolicyAction.allow ? Palette.ok : Palette.gray)
                    Text(verbatim: verdict(result))
                }
                .accessibilityElement(children: .combine)
                .accessibilityIdentifier("policy.test.verdict")
            }
        }
        .padding(Space.s4)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.row))
        .overlay(RoundedRectangle(cornerRadius: Radius.row).strokeBorder(Palette.line, lineWidth: 0.5))
        .padding(.top, Space.s2)
        .task(id: "\(command)\u{0}\(stop)") {
            // Answers as you type, after a short pause.
            guard !staged else { return }
            try? await Task.sleep(for: .milliseconds(300))
            if !Task.isCancelled { await test() }
        }
    }

    /// The tester's answer in words: the rule chain up to the decision
    /// (“rule 2 does not match (chained) · rule 4 denies”). Of the rules
    /// that did not decide, the chain names the allows that do not cover a
    /// chained command; rules for another kind, command or path are left
    /// out. Without a trace (an older daemon), the deciding rule alone.
    private func verdict(_ r: PolicyTestResult) -> String { Self.verdict(r, rules: rules) }

    static func verdict(_ r: PolicyTestResult, rules: [PolicyRule]) -> String {
        guard !r.trace.isEmpty else { return untracedVerdict(r, rules: rules) }
        var parts = r.trace.filter { $0.stop.isEmpty && $0.outcome == RuleOutcome.chained }.map {
            String(localized: "rule \($0.rule + 1) does not match (chained)", comment: "Settings › Approvals: test result, one step of the rule chain")
        }
        // The stop's entry comes last, once no rule decided.
        if let last = r.trace.last, !last.stop.isEmpty, let said = stopVerdict(last) {
            if parts.isEmpty { parts.append(String(localized: "no rule matches", comment: "Settings › Approvals: test result, before what the stop does")) }
            parts.append(said)
        } else if let last = r.trace.last, last.outcome == RuleOutcome.match {
            parts.append(decides(last.rule + 1, r.action))
        } else if parts.isEmpty {
            return String(localized: "no rule matches – sulky asks", comment: "Settings › Approvals: test result")
        } else {
            parts.append(String(localized: "sulky asks", comment: "Settings › Approvals: test result, the end of the rule chain without a deciding rule"))
        }
        return parts.joined(separator: " · ")
    }

    /// How the tested command fared at rule `index` by the trace: “matches”
    /// on the rule that decided, “chained – not covered” on an allow it
    /// passed for a chained command; nil for every other rule.
    static func traceMark(rule index: Int, _ r: PolicyTestResult) -> (word: String, decided: Bool)? {
        guard let c = r.trace.last(where: { $0.stop.isEmpty && $0.rule == index }) else { return nil }
        switch c.outcome {
        case RuleOutcome.match:
            return (String(localized: "the test matches here", comment: "Settings › Approvals: the rule the tested command matched"), true)
        case RuleOutcome.chained:
            return (String(localized: "chained – not covered", comment: "Settings › Approvals: an allow the tested chained command passed"), false)
        default:
            return nil
        }
    }

    /// What the stop does once no rule decided; nil when it does nothing
    /// worth a word (Ask, Plan: sulky asks).
    private static func stopVerdict(_ c: RuleCheck) -> String? {
        let name = StopRing.word(c.stop)
        switch c.outcome {
        case RuleOutcome.match:
            return String(localized: "mode \(name) allows it once", comment: "Settings › Approvals: test result, the mode-ring stop answers")
        case RuleOutcome.kind:
            return String(localized: "mode \(name) answers only edits – sulky asks", comment: "Settings › Approvals: test result, the mode-ring stop")
        case RuleOutcome.outside:
            return String(localized: "mode \(name) answers only edits inside the worktree – sulky asks", comment: "Settings › Approvals: test result, the mode-ring stop")
        default:
            return nil
        }
    }

    private static func decides(_ n: Int, _ action: String) -> String {
        switch action {
        case PolicyAction.allow: String(localized: "rule \(n) allows", comment: "Settings › Approvals: test result")
        case PolicyAction.deny: String(localized: "rule \(n) denies", comment: "Settings › Approvals: test result")
        default: String(localized: "rule \(n) asks", comment: "Settings › Approvals: test result")
        }
    }

    private static func untracedVerdict(_ r: PolicyTestResult, rules: [PolicyRule]) -> String {
        guard r.rule >= 0 else { return String(localized: "no rule matches – sulky asks", comment: "Settings › Approvals: test result") }
        let n = r.rule + 1
        if let rule = rules.first(where: { $0.index == r.rule }), rule.action != r.action {
            return String(localized: "rule \(n) does not cover chained commands – sulky asks", comment: "Settings › Approvals: test result")
        }
        return decides(n, r.action)
    }

    private func actionWord(_ a: String) -> String { Self.actionWord(a) }

    static func actionWord(_ a: String) -> String {
        switch a {
        case PolicyAction.allow: String(localized: "allow", comment: "Settings › Approvals: a rule's action")
        case PolicyAction.deny: String(localized: "deny", comment: "Settings › Approvals: a rule's action")
        case PolicyAction.ask: String(localized: "ask", comment: "Settings › Approvals: a rule's action")
        default: a
        }
    }

    // MARK: Calls

    private func load() async {
        if staged { return }
        guard let id = project else { project = model.projects.first?.id; return }
        if let r = await call("policy.list", { try await model.client.call(SulkyMethods.policyList, ProjectRef(project: id)) }), id == project {
            rules = r.rules
        }
        if !command.isEmpty { await test() }
    }

    private func call(_ key: String, _ f: () async throws -> PolicyListResult) async -> PolicyListResult? {
        do {
            let r = try await f()
            refusals[key] = nil
            if r.project == project { rules = r.rules }
            return r
        } catch {
            refusals[key] = SulkyError(error).description
            return nil
        }
    }

    private func save(_ e: RuleEdit, _ rule: Policy) async -> String? {
        guard let id = project else { return nil }
        do {
            let r: PolicyListResult
            if let old = e.rule {
                r = try await model.client.call(SulkyMethods.policyUpdate, PolicyUpdateParams(project: id, index: old.index, hash: old.hash, rule: rule))
            } else {
                r = try await model.client.call(SulkyMethods.policyAdd, PolicyAddParams(project: id, rule: rule))
            }
            if r.project == project { rules = r.rules }
            if !command.isEmpty { await test() }
            return nil
        } catch {
            return SulkyError(error).description
        }
    }

    private func move(_ r: PolicyRule, by delta: Int) async {
        guard let id = project else { return }
        let to = r.index + delta
        guard to >= 0, to < rules.count else { return }
        if await call("policy.move", {
            try await model.client.call(SulkyMethods.policyMove, PolicyMoveParams(project: id, from: r.index, to: to, hash: r.hash))
        }) != nil, selected == r.index {
            selected = to
        }
        if !command.isEmpty { await test() }
    }

    private func remove(_ r: PolicyRule) async {
        guard let id = project else { return }
        _ = await call("policy.remove") {
            try await model.client.call(SulkyMethods.policyRemove, PolicyRemoveParams(project: id, index: r.index, hash: r.hash))
        }
        if let i = selected { selected = rules.isEmpty ? nil : min(i, rules.count - 1) }
        if !command.isEmpty { await test() }
    }

    private func test() async {
        guard let id = project else { return }
        let c = command.trimmingCharacters(in: .whitespaces)
        guard !c.isEmpty else { result = nil; return }
        do {
            result = try await model.client.call(SulkyMethods.policyTest, PolicyTestParams(project: id, kind: "execute", command: c, stop: stop))
            refusals["policy.test"] = nil
        } catch {
            result = nil
            refusals["policy.test"] = SulkyError(error).description
        }
    }
}

/// A rule being added (nil) or edited.
struct RuleEdit: Identifiable {
    let id = UUID()
    let rule: PolicyRule?
    /// A new rule's fields, prefilled (a suggested rule's Edit Pattern…).
    var draft: Policy? = nil
}

/// Add Rule… and Edit Rule…: kind, the command and path patterns (regular
/// expressions), the action and, for an allow, whether it covers chained
/// commands. The daemon checks the rule; its refusal shows in the sheet.
struct RuleSheet: View {
    let edit: RuleEdit
    let save: (Policy) async -> String?
    @Environment(\.dismiss) private var dismiss
    @State private var kind: String
    @State private var command: String
    @State private var path: String
    @State private var tool: String
    @State private var name: String
    @State private var action: String
    @State private var compound: Bool
    @State private var refusal: String?
    @State private var busy = false
    /// The kinds the picker offers: a rule written with kind "*" keeps it.
    private let offered: [String]

    /// ACP's tool kinds; "" matches every kind.
    static let kinds = ["", "read", "edit", "delete", "move", "search", "execute", "think", "fetch", "switch_mode", "other"]

    init(edit: RuleEdit, save: @escaping (Policy) async -> String?) {
        self.edit = edit
        self.save = save
        let r = edit.rule ?? edit.draft.map { PolicyRule(name: $0.name, kind: $0.kind, command: $0.command, path: $0.path, tool: $0.tool, action: $0.action, allowCompound: $0.allowCompound) }
        // The kind round-trips as written ("*" stays "*", an unknown one too).
        let kind = r?.kind ?? "execute"
        _kind = State(initialValue: kind)
        offered = Self.kinds.contains(kind) ? Self.kinds : [Self.kinds[0], kind] + Self.kinds.dropFirst()
        _name = State(initialValue: r?.name ?? "")
        _command = State(initialValue: r?.command ?? "")
        _path = State(initialValue: r?.path ?? "")
        _tool = State(initialValue: r?.tool ?? "")
        _action = State(initialValue: r?.action ?? PolicyAction.allow)
        _compound = State(initialValue: r?.allowCompound ?? false)
    }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            Text(edit.rule == nil ? LocalizedStringResource("Add Rule", comment: "Settings › Approvals: sheet title")
                                  : LocalizedStringResource("Edit Rule \(edit.rule!.index + 1)", comment: "Settings › Approvals: sheet title"))
                .font(.style(.title))
            Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: Space.s3, verticalSpacing: Space.s2) {
                GridRow {
                    FormLabel(LocalizedStringResource("Name", comment: "Settings › Approvals: the rule's optional name"))
                    TextField(text: $name, prompt: Text("optional, e.g. lint", comment: "Settings › Approvals: placeholder of the rule's name")) {
                        Text("Name", comment: "Settings › Approvals: the rule's optional name")
                    }
                    .labelsHidden().textFieldStyle(.roundedBorder)
                }
                GridRow {
                    FormLabel(LocalizedStringResource("Kind", comment: "Settings › Approvals: column"))
                    Picker(selection: $kind) {
                        ForEach(offered, id: \.self) { k in
                            if k.isEmpty {
                                Text("any", comment: "Settings › Approvals: a rule for every tool kind").tag(k)
                            } else if k == "*" {
                                Text("any (*)", comment: "Settings › Approvals: a rule written with kind \"*\", every tool kind").tag(k)
                            } else {
                                Text(verbatim: k).tag(k)
                            }
                        }
                    } label: { Text("Kind", comment: "Settings › Approvals: column") }
                        .labelsHidden().pickerStyle(.menu).fixedSize()
                }
                GridRow {
                    FormLabel(LocalizedStringResource("Command", comment: "Settings › Approvals: the command pattern"))
                    TextField(text: $command, prompt: Text(verbatim: "^npm test")) { Text("Command", comment: "Settings › Approvals: the command pattern") }
                        .labelsHidden().textFieldStyle(.roundedBorder).font(.style(.code))
                }
                GridRow {
                    FormLabel(LocalizedStringResource("Path", comment: "Settings › Approvals: the path pattern"))
                    TextField(text: $path, prompt: Text(verbatim: "^src/")) { Text("Path", comment: "Settings › Approvals: the path pattern") }
                        .labelsHidden().textFieldStyle(.roundedBorder).font(.style(.code))
                }
                GridRow {
                    FormLabel(LocalizedStringResource("Tool", comment: "Settings › Approvals: an MCP tool by name, server.tool"))
                    TextField(text: $tool, prompt: Text(verbatim: "sulky.commit")) { Text("Tool", comment: "Settings › Approvals: an MCP tool by name, server.tool") }
                        .labelsHidden().textFieldStyle(.roundedBorder).font(.style(.code))
                }
                GridRow {
                    FormLabel(LocalizedStringResource("Action", comment: "Settings › Approvals: column"))
                    Picker(selection: $action) {
                        Text("allow", comment: "Settings › Approvals: a rule's action").tag(PolicyAction.allow)
                        Text("ask", comment: "Settings › Approvals: a rule's action").tag(PolicyAction.ask)
                        Text("deny", comment: "Settings › Approvals: a rule's action").tag(PolicyAction.deny)
                    } label: { Text("Action", comment: "Settings › Approvals: column") }
                        .labelsHidden().pickerStyle(.segmented).fixedSize()
                }
                if action == PolicyAction.allow {
                    GridRow {
                        Color.clear.frame(width: 1, height: 1).gridCellUnsizedAxes([.horizontal, .vertical])
                        // A checkbox draws its own label on one line, and the
                        // German one is wider than the sheet's 480 pt: the box
                        // keeps the label for VoiceOver, a Text beside it wraps.
                        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                            Toggle(isOn: $compound) { Text("Also chained and redirected commands (allow_compound)", comment: "Settings › Approvals") }
                                .toggleStyle(.checkbox).labelsHidden()
                            Text("Also chained and redirected commands (allow_compound)", comment: "Settings › Approvals")
                                .lineLimit(2)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .contentShape(Rectangle())
                                .onTapGesture { compound.toggle() }
                                .accessibilityHidden(true)
                        }
                    }
                }
            }
            Text("Command and path are regular expressions; an empty one matches anything. Tool names one MCP tool as server.tool, exactly (Claude Code and OpenCode). The name shows where the rule decides (“allowed by policy “lint””).", comment: "Settings › Approvals: sheet note")
                .font(.style(.meta)).foregroundStyle(Palette.dim)
            if let refusal { RefusalList(refusals: ["": refusal]) }
            HStack {
                Spacer()
                Button { dismiss() } label: { Text("Cancel", comment: "Button") }.keyboardShortcut(.cancelAction)
                Button { Task { await submit() } } label: {
                    Text(edit.rule == nil ? LocalizedStringResource("Add Rule", comment: "Settings › Approvals: sheet button")
                                          : LocalizedStringResource("Save Rule", comment: "Settings › Approvals: sheet button"))
                }
                .keyboardShortcut(.defaultAction)
                .disabled(busy)
            }
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 480)
        // The sheet takes its height at this width: measured without it,
        // the wrapping label counts one line and is cut short.
        .fixedSize(horizontal: false, vertical: true)
    }

    private func submit() async {
        // A second ↩ while the first save runs would add the rule twice.
        guard !busy else { return }
        busy = true
        defer { busy = false }
        let rule = Policy(name: name.trimmingCharacters(in: .whitespaces), kind: kind, command: command.trimmingCharacters(in: .whitespaces), path: path.trimmingCharacters(in: .whitespaces),
                          tool: tool.trimmingCharacters(in: .whitespaces), action: action, allowCompound: action == PolicyAction.allow && compound)
        if let r = await save(rule) { refusal = r } else { dismiss() }
    }
}
