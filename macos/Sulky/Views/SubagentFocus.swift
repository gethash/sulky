import SulkyKit
import SwiftUI

extension AppModel {
    /// Opens a subagent's lane beside the transcript (SubagentLane): from
    /// its head, a strip tile, the Subagents list or the Timeline. A
    /// subagent it started folds its lane to a rail; an unrelated one
    /// replaces the stack. Only the Subagents popover closes; the
    /// transcript, the files and the composer stay as they were.
    func focusSubagent(_ id: String) {
        view = .inbox
        showSubagents = false
        let was = lanes.open
        lanes.open(id, chain: SubagentTree.chain(id, byID: session.subagentsByID))
        if lanes.open != was {
            laneScrollTo = nil
            laneMentionOff = false
        }
        // A widened lane takes Chat's place: it shows only with Chat in front.
        if lanes.widened { files.showChat() }
    }

    /// Closes the lane and its rails.
    func closeLane() {
        lanes.close()
        laneScrollTo = nil
        laneFocused = false
    }

    /// Esc in the lane: a nested subagent's parent, the last one closes.
    func laneUp() {
        lanes.up()
        laneScrollTo = nil
        if lanes.isEmpty { laneFocused = false }
    }

    /// ⌘↩: the lane at the chat column's width, or back beside it.
    func toggleLaneWidened() {
        guard !lanes.isEmpty else { return }
        lanes.widened.toggle()
        if lanes.widened { files.showChat() }
    }

    /// ⌥↑ ⌥↓: the previous or next subagent in the tree's order.
    func stepLane(_ step: Int) {
        let ordered = SubagentTree.ordered(session.subagents).map(\.id)
        if let id = lanes.neighbor(step, in: ordered) { focusSubagent(id) }
    }

    /// Whether ⌥↑ ⌥↓ have somewhere to go.
    func canStepLane(_ step: Int) -> Bool {
        lanes.neighbor(step, in: SubagentTree.ordered(session.subagents).map(\.id)) != nil
    }

    /// ⌘↩ where scope `.lane` is active: in the lane, widen or go back; on
    /// a subagent's head, open its lane widened.
    func widenLane() {
        if !laneFocused, let id = focusedHead {
            focusSubagent(id)
            if !lanes.widened { toggleLaneWidened() }
        } else {
            toggleLaneWidened()
        }
    }

    /// A subagent's head on a trail gained or lost keyboard focus.
    func headFocused(_ id: String, _ on: Bool) {
        if on {
            focusedHead = id
        } else if focusedHead == id {
            focusedHead = nil
        }
    }

    /// Keeps the lanes whose subagents are still listed.
    func retainLanes(_ existing: Set<String>) {
        var l = lanes
        l.retain(existing)
        if l != lanes { lanes = l }
        if lanes.isEmpty { laneFocused = false }
    }

    /// Whether Stop Subagent is offered for `a`: the harness can stop this
    /// one alone (`Subagent.cancellable`, Claude Code with the child-session
    /// protocol) and it runs or waits. Absent otherwise, never disabled.
    static func canStop(_ a: Subagent?) -> Bool {
        guard let a else { return false }
        return a.cancellable && !TranscriptBlock.ended(a.status)
    }

    /// What Stop Subagent (⇧⌘.) acts on: the selected row while the
    /// Subagents list is open (from its chip or the “+n” chip's popover;
    /// the list clears it when it closes), else the subagent in the lane
    /// while it shows (a widened one hides behind a file tab); nil when
    /// that one cannot be stopped.
    var stopSubagentTarget: Subagent? {
        guard view == .inbox, session.session?.isActive == true else { return nil }
        let id = subagentListSelection ?? (lanes.widened && fileTabInFront ? nil : lanes.open)
        guard let id, let a = session.subagentsByID[id], Self.canStop(a) else { return nil }
        return a
    }

    /// Stops one subagent (`session.cancel_subagent`): no confirm, nothing
    /// is lost, the turn goes on and the agent answers the stop itself.
    func stopSubagent(_ a: Subagent) async {
        guard let s = session.session, s.isActive, Self.canStop(a) else { return }
        let task = SubagentLane.task(of: a)
        _ = await perform(SulkyMethods.sessionCancelSubagent, SessionCancelSubagentParams(session: s.id, subagent: a.id),
                          done: String(localized: "stopped the subagent “\(task)” – the turn goes on", comment: "Result line: Stop Subagent"))
        await session.loadSubagents()
    }

    /// A file of a subagent's list: the files sidebar on Agent, filtered to
    /// that subagent's files (a chip you can clear), the file selected.
    func openSubagentFile(_ path: String, subagent a: Subagent, row: BoardRow) {
        guard let (repo, rel) = Self.repoFile(path, in: row.workspace) else { return }
        // The browser on this workspace first: showing it later would start
        // it over and drop the filter.
        files.show(ref: row.ref)
        files.filter(subagent: a, files: a.paths.compactMap { Self.repoFile($0, in: row.workspace) })
        filesSidebarOpen = true
        files.reveal(repo, path: rel)
    }

    /// A path of `Subagent.paths` (relative to the workspace's folder, or
    /// absolute outside it) as the repo that holds it and the path in it.
    static func repoFile(_ path: String, in w: Workspace) -> (WorkspaceRepo, String)? {
        let abs = path.hasPrefix("/") ? path : (w.path as NSString).appendingPathComponent(path)
        guard let repo = w.repos.filter({ abs.hasPrefix($0.path + "/") }).max(by: { $0.path.count < $1.path.count }) else { return nil }
        return (repo, String(abs.dropFirst(repo.path.count + 1)))
    }
}

/// The widened lane's breadcrumb (SubagentFocus): “Round tax
/// per order › Find every caller of lineTax()” in `meta`, one part per
/// level of a nested subagent, each but the last a link (the workspace's
/// closes the lane); a heading for VoiceOver.
struct SubagentCrumb: View {
    let workspace: String
    let chain: [(id: String, task: String)]
    /// The level to show: a subagent's id, nil for the workspace.
    var go: (String?) -> Void = { _ in }

    var body: some View {
        HStack(spacing: 6) {
            Button { go(nil) } label: { Text(verbatim: workspace) }.buttonStyle(.plain).fixedSize()
            ForEach(Array(chain.enumerated()), id: \.offset) { i, level in
                Image(systemName: "chevron.right").font(.system(size: 9)).foregroundStyle(Palette.faint)
                if i < chain.count - 1 {
                    Button { go(level.id) } label: { Text(verbatim: level.task) }
                        .buttonStyle(.plain)
                        .lineLimit(1)
                        .truncationMode(.tail)
                } else {
                    Text(verbatim: level.task)
                        .foregroundStyle(Palette.ink)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
            }
        }
        .font(.style(.meta))
        .foregroundStyle(Palette.dim)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
        .accessibilityAddTraits(.isHeader)
        .accessibilityLabel(Text("Subagent: \(chain.last?.task ?? ""), in \(workspace)", comment: "Subagent focus: the breadcrumb for VoiceOver"))
    }
}
