import SulkyKit
import SwiftUI

/// The ref in a row: the workspace in `ink`, “ · project” in `dim`, SF Pro,
/// truncated at the tail.
struct RowRef: View {
    let workspace: String
    var project: String = ""
    var dimmed = false

    var body: some View {
        var runs = TextRuns()
        runs.add(workspace, dimmed ? Palette.dim : Palette.ink)
        if !project.isEmpty { runs.add(" · " + project, Palette.dim) }
        return runs.text
            .font(.style(.body))
            .lineLimit(1)
            .truncationMode(.tail)
    }
}

/// One thing that waits for you: two lines in the sidebar. Line 1: the
/// dot, the ref, the age (with the context ring from 60 %, or the clock of
/// a rate limit); line 2: the ask. Hovered, quick actions replace the age.
struct InboxRow: View {
    let entry: InboxEntry
    var context: ContextFill? = nil
    var selected = false
    var density: Density = .regular
    /// A child of an open planner group stands one level in (board 216):
    /// the dot in the group row's text column, the highlight as wide as
    /// any row's.
    var nested = false
    /// Shows the quick actions (the gallery sets it; in the list it follows
    /// the pointer).
    var hovered = false
    var actions = RowActions()
    /// A snooze that waits for a session: its workspace.
    var sessionName: (String) -> String? = { _ in nil }
    /// The session's stop: named before the age unless Ask.
    var stop = ""
    /// The workspace's title; its short name while none is known.
    var title: String? = nil
    /// A proposed workspace's agent and model in words.
    var agent: @MainActor (InboxEntry) -> String = Ask.agent

    @State private var hovering = false

    var body: some View {
        let ask = Ask.of(entry, sessionName: sessionName, agent: agent)
        let rateLimited = entry.state == SessionState.rateLimited && entry.rateLimitResetsAt > 0
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 9) {
                // Review items are finished work, not a state.
                if entry.review != nil, entry.snoozed == nil { Dot(color: Palette.ok, size: Layout.dot) } else { StateDot(state: entry.state) }
                RowRef(workspace: title ?? shortName(entry.workspace), project: entry.projectName)
                    .frame(maxWidth: .infinity, alignment: .leading)
                trailing(rateLimited: rateLimited)
            }
            AskLine(label: ask.label, detail: ask.detail)
                .padding(.leading, Layout.dot + 9)
        }
        .padding(.vertical, 6)
        .padding(.leading, Space.s2 + (nested ? PlannerGroupRow.childIndent : 0))
        .padding(.trailing, Space.s2)
        .frame(minHeight: density.twoLine)
        .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .contentShape(Rectangle())
        .onHover { hovering = $0 }
        .help(Text(verbatim: ask.detail.plain))
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(accessibilityText(ask))
    }

    @ViewBuilder private func trailing(rateLimited: Bool) -> some View {
        if (hovered || hovering), !actions.isEmpty {
            HStack(spacing: 6) {
                ForEach(actions.items) { a in
                    Group {
                        if a.primary {
                            Button { a.perform() } label: { Text(a.title) }.buttonStyle(.borderedProminent).controlSize(.small)
                        } else {
                            Button { a.perform() } label: { Text(a.title) }.controlSize(.small)
                        }
                    }
                    .disabled(a.disabled)
                    .help(a.help)
                    .accessibilityLabel(Text(a.accessibility ?? a.title))
                }
            }
            .fixedSize()
            // A small button is taller than line 1. With no height of its
            // own it stays centred on the line and reaches into the row's
            // padding, so hovering never changes the row's height. (Line 1
            // lays out at the font's natural 16 pt, not the token's 18:
            // holding the buttons to the token still grew the row by 2 pt.)
            .frame(height: 0)
        } else if let h = entry.snoozed {
            // A clock in place of the age: when it returns, if known.
            HStack(spacing: 6) {
                RateLimitClock()
                if h.untilAt > 0 {
                    Text(verbatim: clockTime(unixSeconds: h.untilAt)).font(.style(.meta)).monospacedDigit().foregroundStyle(Palette.dim)
                }
            }
            .fixedSize()
        } else if let r = entry.review, r.kind == ReviewKind.prReady, r.prNumber > 0 {
            Text(verbatim: ForgeKind.label(url: r.prUrl, r.prNumber)).font(.style(.meta)).monospacedDigit().foregroundStyle(Palette.dim).fixedSize()
        } else {
            HStack(spacing: 6) {
                if rateLimited {
                    RateLimitClock(resetsAt: entry.rateLimitResetsAt)
                } else if let context, context.showsInLists {
                    ContextRing(fill: context)
                }
                Text(verbatim: StopRing.rowWord(stop).map { "\($0) · \(age(since: entry.since))" } ?? age(since: entry.since))
                    .font(.style(.meta))
                    .monospacedDigit()
                    .foregroundStyle(Palette.dim)
            }
            .fixedSize()
        }
    }

    private func accessibilityText(_ ask: (label: LocalizedStringResource?, detail: AskDetail)) -> Text {
        let word = entry.review != nil && entry.state.isEmpty ? Text(ask.label ?? StateStyle.turnEnded) : Text(StateStyle(entry.state).word)
        let ref = Text("\(title ?? shortName(entry.workspace)) in \(entry.projectName)")
        var t = Text("\(word), \(ref), \(age(since: entry.since))")
        if let l = ask.label { t = Text("\(t), \(Text(l)): \(ask.detail.plain)") }
        if let context, context.showsInLists { t = Text("\(t), context \(context.percent) percent") }
        return t
    }
}

/// A row's quick actions (hover, swipe, context menu, VoiceOver).
struct RowActions {
    struct Item: Identifiable {
        let id = UUID()
        let title: LocalizedStringResource
        var primary = false
        /// Shown but not usable; `help` says why.
        var disabled = false
        var help = ""
        /// What VoiceOver says when the visible word is shorter (“Send”).
        var accessibility: LocalizedStringResource? = nil
        let perform: () -> Void
    }

    var items: [Item] = []
    var isEmpty: Bool { items.isEmpty }
}

/// A one-line row: Working (running, starting, handed off), Done today,
/// a project. The state word is the accessory (“running 40s”).
struct OneLineRow: View {
    var state: String?
    let workspace: String
    var project: String = ""
    let accessory: String
    var context: ContextFill? = nil
    var selected = false
    var dimmed = false
    var density: Density = .regular

    var body: some View {
        HStack(spacing: 9) {
            if let state { StateDot(state: state) } else { Color.clear.frame(width: Layout.dot, height: Layout.dot) }
            RowRef(workspace: workspace, project: project, dimmed: dimmed)
                .frame(maxWidth: .infinity, alignment: .leading)
            HStack(spacing: 6) {
                if let context, context.showsInLists { ContextRing(fill: context) }
                Text(verbatim: accessory)
                    .font(.style(.meta))
                    .monospacedDigit()
                    .foregroundStyle(Palette.dim)
                    .lineLimit(1)
            }
            .fixedSize()
        }
        .padding(.vertical, 6)
        .padding(.horizontal, Space.s2)
        .frame(minHeight: density.oneLine)
        .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(state.map { Text("\(Text(StateStyle($0).word)), \(workspace) in \(project), \(accessory)") }
            ?? Text("\(workspace), \(accessory)"))
    }
}

/// A sidebar section head: the name in `section`, the count on the right;
/// the Needs-you count in `signal` while it is not zero.
struct SectionHead: View {
    let title: LocalizedStringResource
    var count: Int? = nil
    var signal = false
    /// The first head under the inbox filter has 0 above.
    var top: CGFloat = 12
    /// A + on hover (the Projects header: New Project…), with its tooltip.
    var add: (help: String, action: () -> Void)? = nil
    @State private var hovering = false
    @FocusState private var addFocused: Bool

    var body: some View {
        HStack(spacing: Space.s2) {
            Text(title)
            Spacer(minLength: Space.s2)
            if let count {
                Text(verbatim: "\(count)")
                    .monospacedDigit()
                    .foregroundStyle(signal && count > 0 ? Palette.attention : Palette.dim)
            }
            if let add {
                Button(action: add.action) { Image(systemName: "plus").font(.system(size: 12)) }
                    .buttonStyle(.borderless)
                    .foregroundStyle(Palette.dim)
                    .help(Text(verbatim: add.help))
                    .accessibilityLabel(Text(verbatim: add.help))
                    .focused($addFocused)
                    // On hover, and while the keyboard is on it.
                    .opacity(hovering || addFocused ? 1 : 0)
            }
        }
        .onHover { hovering = $0 }
        .font(.style(.section))
        .foregroundStyle(Palette.dim)
        .padding(.horizontal, Space.s2)
        .padding(.top, top)
        .padding(.bottom, 6)
        .accessibilityAddTraits(.isHeader)
    }
}

extension OneLineRow {
    /// “running 40s”: the state word and its age.
    static func accessory(state: String, since: Int, stop: String = "") -> String {
        // A stop other than Ask takes the state word's place.
        if let word = StopRing.rowWord(stop) { return "\(word) · \(age(since: since))" }
        return "\(String(localized: StateStyle(state).word)) \(age(since: since))"
    }
}

extension Workspace {
    /// What the interface calls a workspace: the agent's or your title,
    /// else its short name, which stays in folders, branches and refs. The
    /// project folder is “Your folder” wherever it is named (the word main
    /// competes with the branch called main).
    var displayTitle: String {
        if isMain { return String(localized: "Your folder", comment: "The project folder's own workspace (main), as every list names it") }
        return title.isEmpty ? name : title
    }
    /// The project folder's own workspace (archives like a direct one, and
    /// a fresh main follows).
    var isMain: Bool { kind == "main" }
    /// Works in the project folders themselves, no worktree: archiving
    /// leaves them as they are (main, direct).
    var keepsFolders: Bool { kind == "main" || kind == "direct" }
    /// Works in a git repo: commit, push, diff and rewind's files apply.
    /// A worktree always; a main or direct one when the folder has git.
    var hasGit: Bool { repos.contains(where: \.isGit) }
    /// The held start failed when it was due (`start_failed`): Retry is
    /// `workspace.setup`, which starts it again.
    var startFailed: Bool { state == WorkspaceState.error && stateMessage?.id == "start_failed" }
}
