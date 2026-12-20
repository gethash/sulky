import AppKit
import SulkyKit
import SwiftUI

/// The files sidebar's Agent lens: what the agent has in its
/// head, newest first and grouped by turn – what it is editing now (the
/// 6 pt green dot), what it edited (pencil, +/−), what it read (the eye) –
/// then each subagent's files under its task. A file that changed after
/// the agent read it carries `eye.trianglebadge` and “changed since”. The
/// filter above (⌥⌘F) shows everyone, the agent only or one subagent, and
/// can keep only the files changed since; a subagent's focus view opens
/// the lens filtered to it. A row opens the file as a tab. FilesSidebar
/// draws the lens picker above it.
struct AgentLens: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow

    var body: some View {
        let files = model.files
        let byCaller = model.turnEditsByCaller
        let subs = subagents(byCaller)
        let edits = FileBrowserModel.ownEdits(byCaller, subs: subs, in: row.workspace)
        let groups = files.agentGroups(editing: edits.editing, edited: edits.edited, subagents: subs)
        let items = groups.flatMap { g in g.rows.map { LensItem.file($0.repo, $0.path, patch: false, section: g.id) } }
        VStack(spacing: 0) {
            // A tool row like All's Filter field, 8 above the rows.
            AgentFilterField(who: files.agentWho, staleOnly: files.staleOnly, subagents: subs.map { ($0.id, $0.task) },
                             pick: { files.setAgentWho($0, subagents: subs) },
                             toggleStale: { files.staleOnly.toggle() })
                .padding(.horizontal, Layout.lensSurface)
                .padding(.bottom, Space.s2)
            if groups.isEmpty {
                Text(files.staleOnly ? String(localized: "No file changed since the agent last saw it", comment: "Files: the Agent lens filtered to stale files is empty")
                                     : String(localized: "The agent has not read or edited a file yet", comment: "Files: the Agent lens is empty"))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
                    .padding(.horizontal, Layout.lensText)
                    .padding(.vertical, Space.s1)
                    .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            } else {
                LensList(items: items, label: Text("Files the agent saw in \(row.workspace.displayTitle)", comment: "Agent lens for VoiceOver")) {
                    ForEach(groups) { g in
                        LensSectionHead(title: title(g), trailing: counts(g), top: g.id == groups.first?.id ? 0 : Space.s3)
                        ForEach(g.rows) { r in fileRow(r, group: g) }
                    }
                }
            }
        }
    }

    // MARK: Data

    /// The workspace's subagents with their files, newest first (only
    /// those of the shown run are known).
    private func subagents(_ edits: [String: (editing: Set<String>, edited: Set<String>)]) -> [AgentGroup.Sub] {
        guard model.session.row?.ref == row.ref else { return [] }
        return model.files.agentSubs(model.session.subagents, in: row.workspace, edits: edits)
    }

    // MARK: Rows

    /// “Now · turn 8”, “Turn 7”, “Subagent · Find every caller of lineTax()”.
    private func title(_ g: AgentGroup) -> String {
        switch g.kind {
        case .now(let n?): String(localized: "Now · turn \(n)", comment: "Agent lens: the running turn's section")
        case .now(nil): String(localized: "Now", comment: "Agent lens: the running turn's section, its number not known")
        case .turn(_, let n?): withTime(String(localized: "Turn \(n)", comment: "Agent lens: an ended turn's section"), g)
        case .turn(_, nil): withTime(String(localized: "Earlier turn", comment: "Agent lens: an ended turn whose number is not known"), g)
        case .subagent(let id, let task):
            if model.files.agentWho == .subagent(id), let a = model.session.subagentsByID[id] {
                // Filtered to one subagent: its state and tools.
                [SubagentWords.state(a.status, SubagentWords.duration(a)), String(localized: "\(a.tools) tools", comment: "Agent lens: a subagent's tool calls")]
                    .filter { !$0.isEmpty }.joined(separator: " · ")
            } else {
                String(localized: "Subagent · \(task)", comment: "Agent lens: a subagent's section, under its task")
            }
        }
    }

    /// “Turn 3 · 1m 40s”; the bare title where the turn's length is not known.
    private func withTime(_ title: String, _ g: AgentGroup) -> String {
        g.seconds.map { "\(title) · \(StripWords.duration($0))" } ?? title
    }

    /// “2 edited”, “4 read”, “1 edited · 3 read”; nothing for Now.
    private func counts(_ g: AgentGroup) -> String {
        if case .now = g.kind { return "" }
        let c = g.counts
        return [c.edited > 0 ? String(localized: "\(c.edited) edited", comment: "Agent lens: files the agent edited in a turn") : "",
                c.read > 0 ? String(localized: "\(c.read) read", comment: "Agent lens: files the agent read in a turn") : ""]
            .filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func fileRow(_ r: AgentRow, group: AgentGroup) -> some View {
        let item = LensItem.file(r.repo, r.path, patch: false, section: group.id)
        let stat = stat(r)
        return LensRow(model: model, item: item, voice: voice(r)) {
            Group {
                switch r.mark {
                case .editing: Dot(color: Palette.green)
                case .edited: Image(systemName: "pencil").font(.system(size: 11)).foregroundStyle(Palette.dim)
                case .read, .stale: ReadMark(stale: r.mark == .stale)
                }
            }
            .frame(width: 14)
            LensFileName(path: r.path, deleted: stat?.status == "D")
            if row.workspace.repos.count > 1 {
                Text(verbatim: FileBrowsing.refName(r.repo)).font(.style(.meta)).foregroundStyle(Palette.faint).lineLimit(1)
            }
            Spacer(minLength: 6)
            switch r.mark {
            case .editing:
                Text("editing", comment: "Agent lens: the agent edits the file now").font(.style(.meta)).foregroundStyle(Palette.dim)
            case .edited:
                if let stat { LineCounts(stat: stat) }
            case .read:
                Text("read", comment: "Agent lens: the agent read the file").font(.style(.meta)).foregroundStyle(Palette.dim)
            case .stale:
                if let line = changeLine(r) {
                    Text(verbatim: line).font(.style(.meta)).foregroundStyle(Palette.dim)
                        .lineLimit(1).truncationMode(.middle)
                } else {
                    Text("changed since", comment: "Agent lens: the file changed after the agent read it").font(.style(.meta)).foregroundStyle(Palette.dim)
                }
            }
        }
        .help(Text(verbatim: changeLine(r).map { r.path + "\n" + $0 } ?? r.path))
    }

    /// A stale row's “Changed by … · 5m ago”; nil when the daemon did not say.
    private func changeLine(_ r: AgentRow) -> String? {
        guard r.mark == .stale, let c = r.change else { return nil }
        return StaleCardView.changeLine(c, title: model.title(of:))
    }

    /// An edited file's +/− against the base, from the workspace's diff.
    private func stat(_ r: AgentRow) -> FileStat? {
        model.diff(for: row.ref).first { $0.path == r.repo.path || $0.repo == r.repo.repoId }?.numstat.first { $0.path == r.path }
    }

    private func voice(_ r: AgentRow) -> String {
        var parts = [r.name]
        if !r.folder.isEmpty { parts[0] += " " + String(localized: "in \(r.folder)", comment: "File tree for VoiceOver: the folder of a file") }
        switch r.mark {
        case .editing: parts.append(String(localized: "the agent is editing it now", comment: "Changes lens for VoiceOver"))
        case .edited: parts.append(String(localized: "edited by the agent", comment: "Agent lens for VoiceOver"))
        case .read: parts.append(String(localized: "in the agent's context", comment: "File tree for VoiceOver"))
        case .stale:
            parts.append(String(localized: "changed since the agent last saw it", comment: "File tree for VoiceOver"))
            if let line = changeLine(r) { parts.append(line) }
        }
        return parts.joined(separator: ", ")
    }
}

/// The Agent lens's filter: “Agent and 1 subagent”, “The
/// agent only”, each subagent by its task, and “Only Files Changed Since
/// Read”. A pop-up drawn as a field, so the three lenses with a tool row
/// look alike: `line.3.horizontal.decrease` on the text line, the choice
/// in `ink` on the name line, `chevron.up.chevron.down` ending on the text
/// line. A click or ⌥⌘F (`.openAgentFilter`) opens its menu over it.
struct AgentFilterField: View {
    let who: AgentWho
    let staleOnly: Bool
    let subagents: [(id: String, task: String)]
    let pick: (AgentWho) -> Void
    let toggleStale: () -> Void
    @State private var anchor = MenuAnchor.Box()

    var body: some View {
        let title = choices.first { $0.who == who }?.title ?? choices[0].title
        Button(action: open) {
            HStack(spacing: 6) {
                Image(systemName: "line.3.horizontal.decrease").font(.system(size: 11)).foregroundStyle(Palette.dim)
                    .frame(width: 14)
                Text(verbatim: title)
                    .font(.style(.body)).foregroundStyle(Palette.ink)
                    .lineLimit(1).truncationMode(.tail)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Image(systemName: "chevron.up.chevron.down").font(.system(size: 9, weight: .semibold)).foregroundStyle(Palette.dim)
            }
            .padding(.horizontal, Layout.lensText - Layout.lensSurface)
            .frame(height: 26)
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
            .contentShape(RoundedRectangle(cornerRadius: Radius.row))
        }
        .buttonStyle(.plain)
        .background(MenuAnchor(box: anchor))
        .help(Text(verbatim: title))
        .onReceive(NotificationCenter.default.publisher(for: .openAgentFilter)) { _ in open() }
        .accessibilityLabel(Text("Show files of", comment: "Agent lens: the filter for VoiceOver"))
        .accessibilityValue(Text(verbatim: staleOnly ? title + ", " + Self.staleTitle : title))
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("files.agentFilter")
    }

    private static var staleTitle: String {
        String(localized: "Only Files Changed Since Read", comment: "Agent lens filter: keep the stale files")
    }

    /// The menu's choices of whose files show, in order; nil a separator.
    private var choices: [(title: String, who: AgentWho)] {
        var out: [(String, AgentWho)] = [(subagents.isEmpty ? String(localized: "The agent", comment: "Agent lens filter: everyone, without subagents")
                                          : String(localized: "Agent and \(subagents.count) subagents", comment: "Agent lens filter: the agent and its subagents"), .everyone)]
        if !subagents.isEmpty {
            out.append((String(localized: "The agent only", comment: "Agent lens filter: without the subagents"), .agent))
            for s in subagents { out.append((s.task, .subagent(s.id))) }
        }
        if case .subagent(let id) = who, !subagents.contains(where: { $0.id == id }) {
            // A subagent of an earlier run, from its focus view.
            out.append((String(localized: "One subagent", comment: "Agent lens filter: a subagent no longer listed"), who))
        }
        return out
    }

    /// The menu over the field, the chosen item on the field's words, as a
    /// pop-up button opens it.
    private func open() {
        guard let view = anchor.view, view.window != nil else { return }
        let menu = NSMenu()
        var chosen: NSMenuItem?
        for (i, c) in choices.enumerated() {
            // The subagents stand apart from the agent's two choices.
            if i == 2, !subagents.isEmpty { menu.addItem(.separator()) }
            let item = MenuAnchor.item(c.title) { pick(c.who) }
            if c.who == who { item.state = .on; chosen = item }
            menu.addItem(item)
        }
        menu.addItem(.separator())
        let stale = MenuAnchor.item(Self.staleTitle) { toggleStale() }
        stale.state = staleOnly ? .on : .off
        menu.addItem(stale)
        menu.popUp(positioning: chosen, at: NSPoint(x: 0, y: 2), in: view)
    }
}

/// The view a SwiftUI-drawn pop-up opens its `NSMenu` from.
struct MenuAnchor: NSViewRepresentable {
    /// Holds the anchor's view for the SwiftUI side.
    final class Box {
        weak var view: NSView?
    }

    let box: Box

    func makeNSView(context: Context) -> NSView {
        let v = Flipped()
        box.view = v
        return v
    }

    func updateNSView(_ v: NSView, context: Context) { box.view = v }

    /// Top-left origin, so the menu's item lands at the field's top.
    final class Flipped: NSView {
        override var isFlipped: Bool { true }
        override func hitTest(_ point: NSPoint) -> NSView? { nil }
    }

    /// A menu item that runs `run`; the item keeps its action alive.
    static func item(_ title: String, _ run: @escaping () -> Void) -> NSMenuItem {
        let action = Action(run)
        let item = NSMenuItem(title: title, action: #selector(Action.fire), keyEquivalent: "")
        item.target = action
        item.representedObject = action
        return item
    }

    final class Action: NSObject {
        let run: () -> Void
        init(_ run: @escaping () -> Void) { self.run = run }
        @objc func fire() { run() }
    }
}

extension Foundation.Notification.Name {
    /// ⌥⌘F: the Agent lens's filter menu opens.
    static let openAgentFilter = Foundation.Notification.Name("io.sulky.openAgentFilter")
}
