import SulkyKit
import SwiftUI

/// The composer's frame: always docked at the bottom of the session, on
/// `window` with a 0.5 pt `line-strong` edge and radius 14. Above the field
/// whatever belongs to the next prompt (the queued one, attachments, the
/// start pickers); below it the hints and the Send button.
struct ComposerFrame<Above: View, Field: View>: View {
    var hints: String
    var sendTitle: LocalizedStringResource = LocalizedStringResource("Send", comment: "Composer button")
    var canSend = true
    var listening = false
    /// The session's stop, for the edge (`ComposerEdge`); nil for none.
    var stop: String? = nil
    /// While listening: seven level bars before the hints.
    var levels: [Float] = []
    var send: () -> Void = {}
    @ViewBuilder let above: () -> Above
    @ViewBuilder let field: () -> Field

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Radius.panel)
        VStack(alignment: .leading, spacing: Space.s2) {
            above()
            field()
            HStack(spacing: Space.s2) {
                if listening { LevelBars(levels: levels) }
                Text(verbatim: hints).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                Spacer(minLength: Space.s2)
                Button(action: send) {
                    HStack(spacing: 6) {
                        Text(sendTitle)
                        Text(verbatim: "↩").font(.style(.meta)).opacity(0.6)
                    }
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.small)
                .disabled(!canSend)
            }
        }
        .padding(.vertical, 10)
        .padding(.horizontal, 14)
        .background(Palette.window, in: shape)
        .clipShape(shape)
        .overlay(ComposerEdgeStroke(shape: shape, stop: stop, lit: listening))
    }
}

/// The composer's edge, always drawn inside the field's shape
/// (`strokeBorder`), so no width moves the text. The hairline is one device
/// pixel wide, so it lands on whole pixels (0.5 pt blurs on a 1× display).
///
/// Without a stop (a `!` or `#` line, no running session, handed off) it is
/// that hairline in `line-strong`, and focus or dictation change only its
/// colour to `ink`. With a stop it follows the mode's ink step (“the less
/// sulky asks, the more ink”): Plan 1 pt dashed `dim`, Ask the hairline,
/// Edits 1 pt `dim`, Auto 1.5 pt `ink`. Focus adds no second edge: Ask's
/// hairline turns 1 pt `ink`, Plan's dashes and Edits' edge turn `ink`,
/// Auto stays as it is.
struct ComposerEdge: Equatable {
    enum Ink: Equatable { case lineStrong, dim, ink }
    let ink: Ink
    let width: CGFloat
    let dashed: Bool

    /// One device pixel.
    static func width(_ displayScale: CGFloat) -> CGFloat { 1 / max(displayScale, 1) }

    /// The edge for `stop` (nil: none shown), with focus or dictation `lit`.
    static func edge(stop: String?, lit: Bool, displayScale: CGFloat) -> ComposerEdge {
        let hairline = width(displayScale)
        switch stop {
        case StopID.plan: return ComposerEdge(ink: lit ? .ink : .dim, width: 1, dashed: true)
        case StopID.ask: return lit ? ComposerEdge(ink: .ink, width: 1, dashed: false) : ComposerEdge(ink: .lineStrong, width: hairline, dashed: false)
        case StopID.edits: return ComposerEdge(ink: lit ? .ink : .dim, width: 1, dashed: false)
        case StopID.auto: return ComposerEdge(ink: .ink, width: 1.5, dashed: false)
        default: return ComposerEdge(ink: lit ? .ink : .lineStrong, width: hairline, dashed: false)
        }
    }

    var color: Color {
        switch ink {
        case .lineStrong: Palette.lineStrong
        case .dim: Palette.dim
        case .ink: Palette.ink
        }
    }

    var style: StrokeStyle { StrokeStyle(lineWidth: width, dash: dashed ? [3, 3] : []) }
}

/// The composer's edge on a field's shape.
struct ComposerEdgeStroke<S: InsettableShape>: View {
    let shape: S
    let stop: String?
    let lit: Bool
    @Environment(\.displayScale) private var displayScale

    var body: some View {
        let edge = ComposerEdge.edge(stop: stop, lit: lit, displayScale: displayScale)
        shape.strokeBorder(edge.color, style: edge.style)
    }
}

/// The mode line under the composer (Composer README, `.cx-modeline`):
/// what the stop means, 11 in `dim`, one line; or who switched the stop
/// (`AgentSwitchLine`). It keeps one line's height when it says nothing, so
/// ⇧⇥ and a change of state never move the composer. VoiceOver reads the
/// meaning as the text area's hint instead.
struct ModeLine: View {
    let text: String?
    var change: AgentSwitch? = nil

    var body: some View {
        ZStack(alignment: .leading) {
            Text(verbatim: " ").accessibilityHidden(true)
            if let change {
                AgentSwitchLine(change: change)
            } else if let text {
                Text(verbatim: text)
                    .foregroundStyle(Palette.dim)
                    .lineLimit(1)
                    .truncationMode(.tail)
                    .accessibilityHidden(true)
            }
        }
        .font(.style(.meta))
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 14)
        .padding(.top, 6)
    }
}

/// An attachment as a chip that says how it goes: a thumbnail
/// for an image, the name in `ink`, how and how big in `dim`, × removes it
/// (also ⌫ while the chip has focus). A refused chip (board 404) has a
/// hairline instead of the fill, a red dot and everything in `dim`.
struct AttachmentChip: View {
    let name: String
    let how: String
    var thumbnail: NSImage? = nil
    var refused = false
    var remove: () -> Void = {}
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: 6) {
            if refused {
                Dot(color: Palette.red)
            } else if let thumbnail {
                Image(nsImage: thumbnail).resizable().aspectRatio(contentMode: .fill).frame(width: 18, height: 18)
                    .clipShape(RoundedRectangle(cornerRadius: 3))
                    .accessibilityHidden(true)
            }
            Text(verbatim: name).font(.style(.meta)).foregroundStyle(refused ? Palette.dim : Palette.ink).lineLimit(1)
            Text(verbatim: how).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            Button(action: remove) {
                Image(systemName: "xmark").font(.system(size: 8, weight: .semibold)).foregroundStyle(Palette.dim)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Remove \(name)", comment: "Attachment chip: VoiceOver"))
        }
        .padding(.horizontal, Space.s2)
        .frame(height: 22)
        .background(refused ? .clear : Palette.fill1, in: Capsule())
        .overlay(Capsule().strokeBorder(focused ? Palette.ink : refused ? Palette.lineStrong : .clear, lineWidth: 1))
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onKeyPress(.delete) { remove(); return .handled }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text(verbatim: "\(name), \(how)"))
    }

    /// How an attachment goes to the agent, after the daemon's rules: a
    /// file in the workspace as a link (a small image as the image), an
    /// image from elsewhere or pasted as the image, any other file from
    /// elsewhere embedded. With the daemon's files elsewhere (`local`
    /// false) a path is the daemon's: it is never looked up on this Mac,
    /// so it shows no size.
    static func how(_ a: Attachment, roots: [String], local: Bool = true) -> String {
        let size: Int
        let image: Bool
        if !a.data.isEmpty {
            size = a.data.count
            image = a.mimeType.hasPrefix("image/")
        } else {
            image = ["png", "jpg", "jpeg", "gif", "webp"].contains((a.path as NSString).pathExtension.lowercased())
            let inside = roots.contains { a.path == $0 || a.path.hasPrefix($0 + "/") }
            if inside && !image { return String(localized: "link", comment: "Attachment chip: sent as a link") }
            guard local else {
                return image ? String(localized: "image", comment: "Attachment chip: an image on the daemon's machine, its size unknown here")
                    : String(localized: "embedded", comment: "Attachment chip: a file on the daemon's machine whose text goes into the prompt")
            }
            size = ((try? FileManager.default.attributesOfItem(atPath: a.path))?[.size] as? NSNumber)?.intValue ?? 0
        }
        let bytes = ByteCountFormatter.string(fromByteCount: Int64(size), countStyle: .file)
        return image ? String(localized: "image · \(bytes)", comment: "Attachment chip: sent as an image")
            : String(localized: "embedded · \(bytes)", comment: "Attachment chip: the file's text goes into the prompt")
    }

    static func thumbnail(_ a: Attachment, local: Bool = true) -> NSImage? {
        if !a.data.isEmpty { return a.mimeType.hasPrefix("image/") ? NSImage(data: a.data) : nil }
        guard local, ["png", "jpg", "jpeg", "gif", "webp"].contains((a.path as NSString).pathExtension.lowercased()) else { return nil }
        return NSImage(contentsOfFile: a.path)
    }

    /// Why a file stays on this Mac, in board 404's words. `host` is the
    /// daemon's machine; nil names no machine (a paste too large for any
    /// daemon, or a host not known yet).
    static func reason(_ r: RemoteRefusal, host: String?) -> String {
        func size(_ n: Int) -> String { UploadSizeWords.size(n) }
        switch r {
        case .unreadable:
            return String(localized: "can't be read", comment: "Refused attachment chip: the file could not be read on this Mac")
        case .overLimit(let n, let limit):
            if let host, limit > 0 {
                return String(localized: "over \(host)’s \(size(limit)) limit · \(size(n))", comment: "Refused attachment chip: over the most one file may be on the daemon's machine; the machine, the limit, the file's size")
            }
            return String(localized: "too large to send · \(size(n))", comment: "Refused attachment chip: over the image or text limit")
        case .overQuota(let n, let limit, let used):
            guard let used else {
                return String(localized: "over this workspace’s \(size(limit)) · \(size(n))", comment: "Refused attachment chip: a folder over what the workspace's upload quota holds; the quota, the folder's size")
            }
            return String(localized: "over this workspace’s \(size(limit)) · \(size(used)) used, \(size(n)) more", comment: "Refused attachment chip: over what the workspace's upload quota still holds; the quota, what it holds, the file's size")
        case .noWorkspace:
            return String(localized: "attach it once the workspace exists", comment: "Refused attachment chip: files for a daemon on another machine upload to the workspace, which a new workspace does not have yet")
        }
    }
}

/// The composer's words for its state.
enum ComposerWords {
    /// “Message the agent…” in every state: the target is in the header and
    /// in the VoiceOver label. A session's first prompt keeps its question;
    /// handed off the field is locked and names the way back, ⇧⌘R, since R
    /// does not reach a text field.
    static func placeholder(workspace: String, handedOff: Bool, starting: Bool) -> String {
        if handedOff { return String(localized: "Handed off – Reclaim (⇧⌘R) to write here again", comment: "Composer placeholder while handed off") }
        if starting { return String(localized: "What should the agent do in \(workspace)?", comment: "Composer placeholder: the first prompt starts a session") }
        return String(localized: "Message the agent…", comment: "Composer placeholder")
    }
}

/// Seven bars that show the microphone hears you.
struct LevelBars: View {
    let levels: [Float]

    var body: some View {
        HStack(alignment: .center, spacing: 2) {
            ForEach(Array(levels.enumerated()), id: \.offset) { _, l in
                Capsule().fill(Palette.ink).frame(width: 2, height: 3 + 9 * CGFloat(l))
            }
        }
        .frame(height: 12)
        .accessibilityHidden(true)
    }
}

// MARK: - The composer

/// Where you write: a reply, a new prompt, the first prompt of a session.
/// One text view with three layers in one field – chips for what goes
/// along, the text with inline references, the status line – and the
/// queue above it (Composer README). The draft lives in the workspace's
/// `ComposerModel`, so it stays when you look at another workspace.
struct Composer: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        if let ref = model.session.row?.ref {
            ComposerBody(c: model.composer(for: ref))
        }
    }
}

/// What the composer's state is, from the shown session.
private struct ComposerFacts {
    let starting: Bool
    /// Handed off: the person drives it in a terminal; a new session here
    /// would be a second agent in the same worktree. The only locked state:
    /// Reclaim stays explicit.
    let handedOff: Bool
    /// A harness that exited with an error: the next prompt reclaims it
    /// (its conversation comes back) and is sent once it is ready.
    let crashed: Bool
    /// The run ended (idle, stopped, crashed): ↩ starts the agent again.
    let ended: Bool
    /// The agent's name for “↩ starts OpenCode again”.
    let harness: String
    /// While a turn runs (or an approval waits) ↩ queues the prompt.
    let queues: Bool
    /// A stalled turn: ↩ stops it and sends (board 410).
    let stalled: Bool
    let resets: Int
    let startsHere: Bool
    let workspace: String
    let project: String
    let config: ProjectConfig?

    @MainActor init(_ s: SessionModel, configs: [String: ProjectConfig]) {
        starting = !(s.session?.isActive ?? false)
        handedOff = s.session?.state == SessionState.external
        crashed = s.session.map { $0.state == SessionState.error && $0.endedAt > 0 } ?? false
        queues = s.turnRunning
        stalled = s.stalled
        resets = s.session.map { $0.state == SessionState.rateLimited && Double($0.rateLimitResetsAt) > AppClock.now.timeIntervalSince1970 ? $0.rateLimitResetsAt : 0 } ?? 0
        startsHere = starting && !handedOff && !crashed
        ended = s.session.map { !$0.isActive && $0.endedAt > 0 } ?? false
        workspace = s.row?.workspace.displayTitle ?? ""
        project = s.row?.project.id ?? ""
        config = configs[project]
        harness = s.session?.harness ?? config?.harness ?? ""
    }
}

private struct ComposerBody: View {
    @Environment(AppModel.self) private var model
    @Bindable var c: ComposerModel
    @State private var focused = false

    var body: some View {
        let s = model.session
        let f = ComposerFacts(s, configs: model.projectConfigs)
        // The start pickers' choice once you change it; until then the
        // project's keys.
        let start = c.start ?? f.config.map(StartChoice.init) ?? StartChoice()
        VStack(alignment: .leading, spacing: Space.s2) {
            QueueList(prompts: s.queued, editing: c.editingQueued,
                      remove: { id in Task { await s.unqueue(id: id) } },
                      move: { id, before in Task { await s.requeue(id: id, before: before) } },
                      edit: { id in
                          if let q = s.queued.first(where: { $0.id == id }), c.text.isEmpty { c.editQueued(q) }
                      })
            ComposerField(c: c, f: f, start: start, choice: $c.start, focused: $focused)
            // The agent switched the stop by itself (the next prompt
            // dismisses the line); else what the stop means.
            ModeLine(text: ComposerStatusLine.lineText(c, f, s, start: start, harness: model.harnesses.first { $0.name == start.harness }),
                     change: s.agentSwitch)
        }
        .padding(.horizontal, Space.s6)
        .padding(.bottom, Space.s4)
        .disabled(c.sending || !model.isOnline)
        .modifier(ComposerEvents(c: c, f: f, start: start, focused: focused))
        .sheet(isPresented: Bindable(s).showRewind) { RewindSheet() }
        // The turns' context, for “compacted 14:02”: again when a report
        // changes it. A new session's snapshot loads it already.
        .task(id: s.session?.contextUsed ?? 0) {
            guard s.session?.contextSize ?? 0 > 0, !s.loading else { return }
            await s.loadHistory()
        }
    }
}

/// The field: chips, the text, the status line.
private struct ComposerField: View {
    @Environment(AppModel.self) private var model
    let c: ComposerModel
    let f: ComposerFacts
    let start: StartChoice
    @Binding var choice: StartChoice?
    @Binding var focused: Bool

    var body: some View {
        let s = model.session
        let shell = c.mode == .shell
        let shape = RoundedRectangle(cornerRadius: Radius.panel)
        let lit = focused || c.dictation.listening
        VStack(alignment: .leading, spacing: 6) {
            SubagentMentionChip(c: c)
            ComposerChips(c: c)
            if f.resets > 0, c.canSend {
                // The hold can be skipped.
                HStack {
                    Spacer()
                    Button { Task { await c.send(start: start, holdOff: true) } } label: { Text("Send Now Anyway", comment: "Composer: send despite the rate limit") }
                        .controlSize(.small)
                        .accessibilityIdentifier("composer.sendNowAnyway")
                }
            }
            ComposerTextField(composer: c, placeholder: placeholder, editable: !f.handedOff && c.editorApp == nil, shell: shell,
                              vim: model.settings.vimKeys, revision: c.revision, focusToken: c.focusToken, popover: c.popover) { on in
                focused = on
                model.composerFocused = on
            }
            .accessibilityLabel(f.stalled ? Text("Message to \(f.workspace), stops the stalled turn and sends", comment: "Composer for VoiceOver")
                                : f.queues ? Text("Message to \(f.workspace), sends when the turn ends", comment: "Composer for VoiceOver")
                                : Text("Message to \(f.workspace)"))
            .accessibilityHint(Text(verbatim: ComposerStatusLine.shownStop(c, f, s, start: start).flatMap(StopRing.meaning) ?? ""))
            .accessibilityIdentifier("composer.field")
            ComposerStatusLine(c: c, f: f, start: start, choice: $choice)
        }
        .padding(.vertical, 10)
        .padding(.horizontal, 14)
        .background(shell ? Palette.fill1 : Palette.window, in: shape)
        // The text view and its scroller stay inside the rounded edge.
        .clipShape(shape)
        .overlay(ComposerEdgeStroke(shape: shape, stop: ComposerStatusLine.shownStop(c, f, s, start: start), lit: lit))
        // Outside the clip and after the field: above whatever lies over
        // the composer, never over the text view.
        .overlay(alignment: .topLeading) {
            if ComposerStatusLine.showsStop(c, f, s) {
                ModeRingOverlay(model: s).padding(.leading, 14)
            }
        }
        .onDisappear { model.composerFocused = false }
        .animation(nil, value: s.turnRunning)
    }

    private var placeholder: String {
        if let app = c.editorApp { return String(localized: "editing in \(app)…", comment: "Composer placeholder while the draft is open in an editor") }
        if (f.crashed || f.ended) && !f.handedOff {
            // The next prompt starts the agent again.
            let name = harnessName(f.startsHere ? (start.harness.isEmpty ? f.harness : start.harness) : f.harness)
            return String(localized: "Message the agent… ↩ starts \(name) again", comment: "Composer placeholder: the run ended or crashed")
        }
        if f.stalled { return String(localized: "Tell the agent what to do instead…", comment: "Composer placeholder while the turn is stalled: ↩ stops it and sends") }
        return ComposerWords.placeholder(workspace: f.workspace, handedOff: f.handedOff, starting: f.startsHere)
    }
}

/// What goes along, as chips: attachments, `!` results, folded pastes;
/// under them the last lines of a finished `!` run.
struct ComposerChips: View {
    @Environment(AppModel.self) private var model
    let c: ComposerModel
    @State private var editing: UUID?

    var body: some View {
        if !c.attachments.isEmpty || !c.uploads.isEmpty || !c.runs.isEmpty || !c.pastes.isEmpty {
            let roots = (model.session.row?.workspace.repos.map(\.path) ?? []) + [model.session.row?.workspace.path ?? ""].filter { !$0.isEmpty }
            let local = model.filesAreLocal
            VStack(alignment: .leading, spacing: 4) {
                // Wraps: uploads and refusals bring long words with them.
                ChipFlow(spacing: 6, itemWidth: 720) {
                    ForEach(Array(c.attachments.enumerated()), id: \.offset) { i, a in
                        AttachmentChip(name: a.name.isEmpty ? (a.path as NSString).lastPathComponent : a.name,
                                       how: AttachmentChip.how(a, roots: roots, local: local), thumbnail: AttachmentChip.thumbnail(a, local: local)) {
                            if c.attachments.indices.contains(i) { c.attachments.remove(at: i) }
                        }
                    }
                    ForEach(c.uploads.items) { item in
                        UploadChip(item: item, host: local ? nil : model.remoteHost, retry: { c.uploads.retry(item.id) }, remove: { c.uploads.remove(item.id) })
                    }
                    ForEach(c.runs) { r in
                        ComposerChip(symbol: "terminal", name: r.command, how: Self.how(r), mono: true) { c.removeRun(r.id) }
                    }
                    ForEach(c.pastes) { p in
                        ComposerChip(symbol: "doc.plaintext", name: String(localized: "Pasted text", comment: "Composer: a folded paste's chip"),
                                     how: String(localized: "\(p.lines) lines", comment: "Composer: a folded paste's size"),
                                     open: { editing = p.id }) { c.removePaste(p.id) }
                            .popover(isPresented: Binding(get: { editing == p.id }, set: { if !$0 { editing = nil } })) {
                                PasteEditor(text: p.text, save: { c.updatePaste(p.id, text: $0) }, expand: { editing = nil; c.expandPaste(p.id) })
                            }
                    }
                }
                if let r = c.runs.last(where: { !$0.running && !$0.tail.isEmpty }) {
                    VStack(alignment: .leading, spacing: 1) {
                        ForEach(Array(r.tail.enumerated()), id: \.offset) { _, line in
                            Text(verbatim: line).font(.style(.code)).foregroundStyle(Palette.ink).lineLimit(1)
                        }
                    }
                    .padding(.leading, 4)
                    Text("the output goes with your next prompt", comment: "Composer: a ! run's output goes along")
                        .font(.style(.meta)).foregroundStyle(Palette.dim)
                }
            }
        }
    }

    /// “running…”, “exit 1 · 84 lines”, “exit 1 · 84 lines · 2 failed”.
    static func how(_ r: ShellRun) -> String {
        if let failed = r.failed { return failed }
        if r.running { return String(localized: "running…", comment: "Composer: a ! run in progress") }
        let how = String(localized: "exit \(r.exitCode ?? 0) · \(r.lines) lines", comment: "Composer: a finished ! run")
        guard let n = r.failures else { return how }
        return how + " · " + String(localized: "\(n) failed", comment: "Composer: the failed tests of a finished ! run, e.g. “2 failed”")
    }
}

/// A chip of the composer (Composer README): a symbol, the name, how it
/// goes; a click opens it, ✕ removes it (⌫ while it has focus).
struct ComposerChip: View {
    let symbol: String
    let name: String
    let how: String
    var mono = false
    var open: (() -> Void)? = nil
    var remove: () -> Void = {}
    @FocusState private var focused: Bool

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: symbol).font(.system(size: 10)).foregroundStyle(Palette.dim).accessibilityHidden(true)
            Text(verbatim: name).font(mono ? .style(.code) : .style(.meta)).foregroundStyle(Palette.ink).lineLimit(1)
            Text(verbatim: how).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            Button(action: remove) {
                Image(systemName: "xmark").font(.system(size: 8, weight: .semibold)).foregroundStyle(Palette.dim)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Remove \(name)", comment: "Attachment chip: VoiceOver"))
        }
        .padding(.horizontal, Space.s2)
        .frame(height: 22)
        .background(Palette.fill1, in: Capsule())
        .overlay(Capsule().strokeBorder(focused ? Palette.ink : .clear, lineWidth: 1))
        .contentShape(Capsule())
        .onTapGesture { open?() }
        .focusable()
        .focusEffectDisabled()
        .focused($focused)
        .onKeyPress(.delete) { remove(); return .handled }
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text(verbatim: "\(name), \(how)"))
        .accessibilityAddTraits(open == nil ? [] : .isButton)
    }
}

/// A folded paste opened from its chip: edit it, or put it into the field.
private struct PasteEditor: View {
    @State var text: String
    let save: (String) -> Void
    let expand: () -> Void

    var body: some View {
        VStack(alignment: .trailing, spacing: Space.s2) {
            TextEditor(text: $text).font(.style(.code)).frame(width: 460, height: 240)
            HStack {
                Button { expand() } label: { Text("Put into the Field", comment: "Composer: expand a folded paste into the text") }
                Spacer()
                Button { save(text) } label: { Text("Save", comment: "Composer: keep the edited paste") }.keyboardShortcut(.defaultAction)
            }
        }
        .padding(Space.s3)
    }
}

/// The status line: the mode button and its ring, model and
/// effort, then what applies now and the send button. Before the agent
/// starts, the start pickers take the same places – mode, model, effort
/// on the left, the harness and how it bills on the right – so nothing
/// moves once it runs.
private struct ComposerStatusLine: View {
    @Environment(AppModel.self) private var model
    let c: ComposerModel
    let f: ComposerFacts
    let start: StartChoice
    @Binding var choice: StartChoice?

    var body: some View {
        line
            .font(.style(.meta))
            .foregroundStyle(Palette.dim)
    }

    private var line: some View {
        let s = model.session
        return HStack(spacing: Space.s2) {
            switch c.mode {
            case .shell:
                ModeWords(title: String(localized: "Shell", comment: "Composer: ! mode"),
                          detail: String(localized: "runs in \(shellPlace), not in the agent", comment: "Composer: where a ! command runs"))
            case .memory:
                ModeWords(title: String(localized: "Memory", comment: "Composer: # mode"),
                          detail: String(localized: "the agent adds it, the edit shows in Changes", comment: "Composer: what a # note does"))
            default:
                if Self.showsStop(c, f, s) {
                    StopButton(model: s)
                    OptionMenus(s: s)
                } else if Self.startsWithStop(c, f) {
                    startPickers(.options)
                }
            }
            if c.dictation.listening { LevelBars(levels: c.dictation.levels) }
            // Whole or not at all: hints cut to “/ co… @ …” say nothing, so
            // the room left beside the mode, model and Send picks the first
            // that fits. The key hints go first, then the context's words,
            // then its numbers: the ring and Compact stay.
            ViewThatFits(in: .horizontal) {
                tail(hints: true, numbers: .whole)
                tail(hints: false, numbers: .whole)
                tail(hints: false, numbers: .short)
                tail(hints: false, numbers: .none)
            }
            .frame(maxWidth: .infinity, alignment: .trailing)
            // ⇧⌘D for the mouse; the field takes nothing while it is in an
            // editor or handed off.
            if c.editorApp == nil, !f.handedOff {
                DictateButton(listening: c.dictation.listening) { Task { await c.toggleDictation() } }
            }
            SendButton(title: sendTitle, symbol: sendSymbol, enabled: c.canSend && !f.handedOff) {
                Task { await c.submit(start: choiceForSend) }
            }
        }
    }

    private func startPickers(_ parts: StartPickers.Parts) -> some View {
        StartPickers(choice: Binding(get: { start }, set: { choice = $0 }), harnesses: model.harnesses,
                     options: model.harnessOptions[start.harness], guarded: f.config?.guarded == true,
                     parts: parts, quiet: true)
    }

    /// The mode button (and its ring) shows: a session that runs here, and
    /// no `!` or `#` line.
    static func showsStop(_ c: ComposerModel, _ f: ComposerFacts, _ s: SessionModel) -> Bool {
        c.mode != .shell && c.mode != .memory && s.session?.isActive == true && !f.handedOff
    }

    /// Before the agent starts: the start mode stands where the mode button
    /// will, and ⇧⇥ turns it (no `!` or `#` line).
    static func startsWithStop(_ c: ComposerModel, _ f: ComposerFacts) -> Bool {
        f.startsHere && c.mode != .shell && c.mode != .memory
    }

    /// The stop the edge and the mode line follow: the one the mode button
    /// shows, or before the start the one chosen; nil while there is none.
    static func shownStop(_ c: ComposerModel, _ f: ComposerFacts, _ s: SessionModel, start: StartChoice) -> String? {
        if startsWithStop(c, f) { return start.stop.isEmpty ? nil : start.stop }
        return showsStop(c, f, s) && !s.buttonStops.isEmpty ? s.currentStop : nil
    }

    /// What the mode line says: before the start an API-key harness's
    /// billing sentence (money stays visible), else what the stop means, or
    /// that the agent's own mode applies; nil for nothing.
    static func lineText(_ c: ComposerModel, _ f: ComposerFacts, _ s: SessionModel, start: StartChoice, harness: HarnessInfo?) -> String? {
        if f.startsHere, let billing = StartAuth.billing(harness) { return billing }
        if startsWithStop(c, f), start.stop.isEmpty {
            return start.mode.isEmpty ? StopRing.ownModeLine : nil
        }
        return shownStop(c, f, s, start: start).flatMap(StopRing.meaning)
    }

    /// Untouched pickers send nothing: the daemon applies the project's
    /// keys as they are now, not as they were loaded.
    private var choiceForSend: StartChoice { c.start ?? StartChoice() }

    /// “checkout-v2/web”: the workspace's folder and its repo, where a
    /// `!` command runs – the folder's name, not the title.
    private var shellPlace: String {
        let ws = model.session.row?.workspace
        let folder = ws?.name ?? f.workspace
        let repos = ws?.repos ?? []
        guard repos.count == 1, let r = repos.first else { return folder }
        let name = FileBrowsing.refName(r)
        return name.isEmpty ? folder : folder + "/" + name
    }

    /// Everything right of the mode and model up to the mic: before the
    /// start the harness and how it bills (in every variant: they never
    /// drop), then the hints and the context.
    private func tail(hints: Bool, numbers: ContextReadout.Numbers) -> some View {
        HStack(spacing: Space.s2) {
            if f.startsHere, c.mode != .shell, c.mode != .memory {
                startPickers(.harness)
                StartAuth(harness: model.harnesses.first { $0.name == start.harness }).lineLimit(1).fixedSize()
            }
            trailing(hints: hints)
            if ContextControls.shows(model.session, f) {
                ContextControls(numbers: numbers)
            }
        }
    }

    @ViewBuilder private func trailing(hints: Bool) -> some View {
        if let app = c.editorApp {
            Text("editing in \(app)…", comment: "Composer: the draft is open in an editor").lineLimit(1)
            Button { c.stopEditor() } label: { Text("Stop Waiting", comment: "Composer: stop waiting for the editor") }.controlSize(.small)
        } else if c.dictation.listening {
            Text("Listening · \(c.dictation.language) · ⇧⌘D stops · ↩ stops and sends · Esc discards", comment: "Composer hints while dictating").lineLimit(1)
        } else if f.handedOff {
            EmptyView()
        } else if c.sendsWhenUploadsFinish {
            // Not a key hint: it says where the message is, so it never drops.
            UploadQueuedNote(fraction: c.uploads.fraction)
        } else if f.resets > 0 {
            Text("sends at \(clockTime(unixSeconds: f.resets)), when the limit resets · Esc cancels", comment: "Composer hint while rate limited").lineLimit(1)
        } else if f.stalled, c.mode != .shell, c.mode != .memory, c.editingQueued == nil {
            // Not a key hint: it says what ↩ does now, so it never drops.
            Text("↩ stops the turn and sends", comment: "Composer hint while the turn is stalled").lineLimit(1)
        } else if !hints {
            // What follows only names keys: a narrow line drops it first.
            EmptyView()
        } else if c.mode == .shell {
            Text("Esc leaves · ↩ runs", comment: "Composer: ! mode keys")
        } else if c.mode == .memory {
            Text("Esc leaves · ↩ adds", comment: "Composer: # mode keys")
        } else if c.editingQueued != nil {
            Text("↩ puts it back · Esc leaves it as it was", comment: "Composer: editing a queued prompt")
        } else if f.queues {
            Text("⌘↩ send now, interrupts", comment: "Composer: while a turn runs").lineLimit(1)
        } else if !c.text.isEmpty {
            Text("⇧↩ new line", comment: "Composer: while you type")
        } else {
            HintKeys(keys: ComposerHints.shown(model.settings.composerHintUses))
        }
    }

    private var sendTitle: LocalizedStringResource? {
        if c.editingQueued != nil { return LocalizedStringResource("Put Back", comment: "Composer button: an edited queued prompt goes back to its place") }
        if f.stalled, c.mode != .shell, c.mode != .memory { return LocalizedStringResource("Stop and Send", comment: "Composer button while the turn is stalled: stops it and sends") }
        if f.queues { return QueueList.sendTitle(waiting: model.session.queued.count) }
        if f.resets > 0 { return LocalizedStringResource("Hold for \(clockTime(unixSeconds: f.resets))", comment: "Composer button while rate limited: sends at the reset") }
        if f.startsHere || f.crashed { return LocalizedStringResource("Start", comment: "Composer button: starts a session") }
        if c.mode == .shell { return LocalizedStringResource("Run", comment: "Composer button: runs a ! command") }
        if c.mode == .memory { return LocalizedStringResource("Add", comment: "Composer button: a # note") }
        return nil
    }

    /// ↩ starts too (K-Q7): an idle composer sends like any other.
    private var sendSymbol: String { "↩" }
}

/// The context in the status line, behind a thin separator: the ring and
/// the numbers (one button, opening the context popover above the composer)
/// and Compact. Compact sends the agent's own `/compact` between turns;
/// while a turn runs it waits, dimmed, and never queues.
private struct ContextControls: View {
    @Environment(AppModel.self) private var model
    let numbers: ContextReadout.Numbers

    /// Something to show: a context size the harness reported, or a
    /// `/compact` to offer, for a session that runs here.
    @MainActor static func shows(_ s: SessionModel, _ f: ComposerFacts) -> Bool {
        guard !f.handedOff, let session = s.session else { return false }
        return CompactAvailability.showsContext(size: session.contextSize, active: session.isActive) || s.compactState != .hidden
    }

    var body: some View {
        let s = model.session
        return HStack(spacing: Space.s2) {
            Rectangle().fill(Palette.line).frame(width: 1, height: 14)
                .accessibilityHidden(true)
            if let session = s.session, CompactAvailability.showsContext(size: session.contextSize, active: session.isActive) {
                let fill = ContextFill(used: session.contextUsed, size: session.contextSize,
                                       compactedAt: ContextFill.compaction(in: s.history, reported: session.compactedAt))
                Button { model.showContext.toggle() } label: {
                    ContextReadout(fill: fill, numbers: numbers)
                }
                .buttonStyle(.plain)
                .accessibilityIdentifier("composer.context")
                .help(Text(verbatim: AppCommand.command(.showContext).tooltip))
                .popover(isPresented: Bindable(model).showContext, arrowEdge: .top) { popover(session) }
            }
            let compact = s.compactState
            if compact != .hidden {
                Button { Task { await s.compact() } } label: { Text("Compact", comment: "Composer: sends the agent's /compact") }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .fixedSize() // never “Co…”: the hints and numbers make room first
                    .disabled(compact == .waiting)
                    .help(compact == .waiting ? Text("Compact waits until the turn ends", comment: "Composer: Compact's tooltip while a turn runs")
                                              : Text("Compact the context · sends /compact", comment: "Composer: Compact's tooltip"))
                    .accessibilityLabel(Text("Compact context", comment: "Composer: Compact for VoiceOver"))
                    .accessibilityIdentifier("composer.compact")
            }
        }
    }

    /// The popover's own “Compact Now” keeps its old way: it sends `/compact`
    /// whenever the agent offers it (during a turn the prompt queues).
    private func popover(_ session: Session) -> some View {
        let s = model.session
        return ContextPopover(workspace: model.session.row?.workspace.displayTitle ?? "", session: session, turns: s.history,
                              canCompact: s.compactState != .hidden) {
            model.showContext = false
            Task { _ = await s.send("/compact", attachments: []) }
        }
        .task { await s.loadHistory() }
    }
}

/// The mode's own words in `!` and `#` mode.
private struct ModeWords: View {
    let title: String
    let detail: String

    var body: some View {
        Text(verbatim: title).fontWeight(.semibold).foregroundStyle(Palette.ink)
        Text(verbatim: "· " + detail).lineLimit(1)
    }
}

/// `/ commands · @ files · ! shell · # memory · ↑ history`: the key in SF
/// Mono 600 `ink`, the word in `dim`.
struct HintKeys: View {
    let keys: [String]

    var body: some View {
        HStack(spacing: 10) {
            ForEach(keys, id: \.self) { k in
                HStack(spacing: 3) {
                    Text(verbatim: k).font(.system(size: 11, weight: .semibold, design: .monospaced)).foregroundStyle(Palette.ink)
                    Text(verbatim: ComposerHints.word(k))
                }
            }
        }
        .lineLimit(1)
        .accessibilityElement(children: .combine)
    }
}

/// The send button: a 24 pt square in `accent` with `arrow.up` while
/// nothing runs; a text button (“Queue ↩”, “Queue as 3 ↩”, “Start ⌘↩”)
/// otherwise.
///
/// Disabled it is `faint` on `fill-2` (3.2:1 and more in every theme, the
/// design system's contrast for disabled controls), not the enabled colors
/// at a lower opacity: that blends label and fill into the ground, and the
/// label all but vanished in Light and Dark.
struct SendButton: View {
    var title: LocalizedStringResource?
    var symbol = "↩"
    var enabled = true
    let action: () -> Void

    var body: some View {
        let fill = enabled ? Palette.accent : Palette.fill2
        Button(action: action) {
            if let title {
                HStack(spacing: 5) {
                    Text(title).font(.style(.bodyMedium))
                    Text(verbatim: symbol).font(.style(.meta)).opacity(enabled ? 0.7 : 1)
                }
                .padding(.horizontal, 10)
                .frame(height: 24)
                .background(fill, in: RoundedRectangle(cornerRadius: 6))
            } else {
                Image(systemName: "arrow.up").font(.system(size: 12, weight: .semibold))
                    .frame(width: 24, height: 24)
                    .background(fill, in: RoundedRectangle(cornerRadius: 6))
            }
        }
        .buttonStyle(.plain)
        .foregroundStyle(enabled ? Palette.onAccent : Palette.faint)
        .disabled(!enabled)
        .help(title.map { Text($0) } ?? Text("Send ↩", comment: "Composer: the send button's tooltip"))
        .accessibilityLabel(title.map { Text($0) } ?? Text("Send", comment: "Composer button"))
        .accessibilityIdentifier("composer.send")
    }
}

/// The microphone beside Send: starts and stops dictation like ⇧⌘D. Quiet
/// `dim` while idle, `accent` while it listens.
struct DictateButton: View {
    let listening: Bool
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: listening ? "mic.fill" : "mic")
                .font(.system(size: 12, weight: .medium))
                .frame(width: 24, height: 24)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(listening ? Palette.accent : Palette.dim)
        .help(listening ? Text("Stop Dictation ⇧⌘D", comment: "Composer: the microphone's tooltip while dictating")
                        : Text("Dictate ⇧⌘D", comment: "Composer: the microphone's tooltip"))
        .accessibilityLabel(listening ? Text("Stop Dictation", comment: "Composer: the microphone while dictating")
                                      : Text("Dictate", comment: "Menu"))
    }
}

/// Model and effort as quiet menus in the status line; ⇧⌘M opens both in
/// one popover.
private struct OptionMenus: View {
    @Bindable var s: SessionModel

    var body: some View {
        let opts = s.options?.options ?? []
        let model = opts.first { $0.kind == OptionKind.model }
        let effort = opts.first { $0.kind == OptionKind.effort }
        HStack(spacing: Space.s2) {
            if let model { menu(model) }
            if let effort { menu(effort) }
        }
        .popover(isPresented: $s.showModelMenu, arrowEdge: .top) {
            VStack(alignment: .leading, spacing: 6) {
                ForEach([model, effort].compactMap { $0 }, id: \.id) { o in
                    Text(verbatim: o.name).font(.style(.section)).foregroundStyle(Palette.dim)
                    ForEach(o.values, id: \.value) { v in
                        Button {
                            s.showModelMenu = false
                            Task { await s.configure(kind: o.kind, value: v.value) }
                        } label: {
                            HStack {
                                Image(systemName: "checkmark").opacity(v.value == o.current ? 1 : 0)
                                Text(verbatim: v.name.isEmpty ? v.value : v.name)
                                Spacer()
                            }
                        }
                        .buttonStyle(.plain)
                    }
                }
            }
            .padding(Space.s3)
            .frame(minWidth: 220)
        }
    }

    private func menu(_ o: SessionOption) -> some View {
        Menu {
            ForEach(o.values, id: \.value) { v in
                Button { Task { await s.configure(kind: o.kind, value: v.value) } } label: {
                    if v.value == o.current { Label(v.name.isEmpty ? v.value : v.name, systemImage: "checkmark") } else { Text(verbatim: v.name.isEmpty ? v.value : v.name) }
                }
            }
        } label: {
            Text(verbatim: o.values.first { $0.value == o.current }.map { $0.name.isEmpty ? $0.value : $0.name } ?? o.current)
        }
        .menuStyle(.borderlessButton)
        .menuIndicator(.hidden)
        .fixedSize()
        .accessibilityLabel(Text(verbatim: "\(o.name), \(o.current)"))
        .accessibilityIdentifier("composer." + o.kind)
    }
}

/// The composer's notifications, dictation and start defaults, apart from
/// its views (the type checker's limit on one modifier chain).
private struct ComposerEvents: ViewModifier {
    @Environment(AppModel.self) private var model
    let c: ComposerModel
    let f: ComposerFacts
    let start: StartChoice
    let focused: Bool

    // Three parts, applied in this order: as one chain the body took the
    // type checker seconds.
    func body(content: Content) -> some View {
        starts(dictation(notifications(content)))
    }

    private func notifications(_ content: Content) -> some View {
        content
            .onAppear {
                if let draft = model.session.stagedDraft, c.text.isEmpty { c.setDraft(draft) }
            }
            .onReceive(NotificationCenter.default.publisher(for: .focusComposer)) { _ in c.focus() }
            .onReceive(NotificationCenter.default.publisher(for: .attachToComposer)) { _ in pickFiles() }
            .onReceive(NotificationCenter.default.publisher(for: .sendComposer)) { _ in
                if c.canSend { Task { await c.submit() } } else { c.focus() }
            }
            .onReceive(NotificationCenter.default.publisher(for: .denyWithReason)) { _ in denyWithReason() }
            .onReceive(NotificationCenter.default.publisher(for: .toggleDictation)) { _ in
                // The peek takes dictation while it is open; a handed-off field
                // takes nothing.
                guard !model.peek.isOpen, !f.handedOff else { return }
                Task { await c.toggleDictation() }
            }
            .onReceive(NotificationCenter.default.publisher(for: .composerSent)) { _ in c.clear() }
            .onReceive(NotificationCenter.default.publisher(for: .prefillComposer)) { note in
                let text: String = note.userInfo?["text"] as? String ?? ""
                c.prefill(text: text, attach: note.userInfo?["attach"] as? String)
            }
    }

    private func dictation(_ content: some View) -> some View {
        let spoken: String = "\(c.dictation.final)\u{0}\(c.dictation.volatile)"
        return content
            // The words as the recognizer has them, into the field.
            .onChange(of: spoken) { c.writeSpoken() }
            // Ten seconds without a word stopped it.
            .onChange(of: c.dictation.silentStops) { c.finishDictation() }
            .onDisappear { Task { await c.dictation.discard() } }
    }

    private func starts(_ content: some View) -> some View {
        let project: String = f.startsHere ? f.project : ""
        let harness: String = f.startsHere ? start.harness : ""
        return content
            .task(id: project) {
                guard f.startsHere, !f.project.isEmpty, !AppRuntime.isTesting else { return }
                await model.loadStartDefaults(project: f.project)
            }
            .task(id: harness) {
                guard f.startsHere, !start.harness.isEmpty, model.harnessOptions[start.harness] == nil, !AppRuntime.isTesting else { return }
                await model.loadOptions(harness: start.harness)
            }
    }

    /// Deny with Reason… (⌥⌘⌫): what you wrote is the reason.
    private func denyWithReason() {
        let reason = c.promptText
        guard let approval = model.session.openApprovals.first else { return }
        guard !reason.isEmpty else {
            c.askForDenyReason()
            return
        }
        c.sending = true
        Task {
            if await model.session.denyWithReason(approval, reason: reason) { c.clear() }
            c.sending = false
        }
    }

    private func pickFiles() {
        let panel = NSOpenPanel()
        panel.allowsMultipleSelection = true
        panel.canChooseDirectories = false
        if panel.runModal() == .OK {
            let urls = panel.urls
            Task { await c.attachFiles(urls) }
        }
    }
}

extension Composer {
    /// Images or file URLs on the clipboard, when it holds no text, into
    /// `c`'s chips; false when there are none. Files follow
    /// `ComposerModel.attachFiles`; an image goes as PNG data either way.
    static func pasteAttachments(into c: ComposerModel) -> Bool {
        let pb = NSPasteboard.general
        if let urls = pb.readObjects(forClasses: [NSURL.self], options: [.urlReadingFileURLsOnly: true]) as? [URL], !urls.isEmpty {
            Task { await c.attachFiles(urls) }
            return true
        }
        guard pb.string(forType: .string) == nil else { return false }
        // A TIFF becomes PNG on the way (RemoteAttach.decide).
        guard let image = pb.data(forType: .png) ?? pb.data(forType: .tiff) else { return false }
        c.attachPasted(image, name: "pasted-image.png")
        return true
    }
}

/// The agent's commands and skills that match what you typed:
/// a head naming the harness, ↑↓ moves, ⇥ completes, a click picks.
struct CommandSuggestions: View {
    let prefix: String
    let commands: [AgentCommand]
    var harness = ""
    var selected = 0
    let pick: (String) -> Void

    static func matches(prefix: String, commands: [AgentCommand]) -> [AgentCommand] {
        guard prefix.hasPrefix("/"), !prefix.contains(" ") else { return [] }
        let typed = String(prefix.dropFirst())
        return Array(commands.filter { typed.isEmpty || $0.name.hasPrefix(typed) }.prefix(6))
    }

    var body: some View {
        let matches = Self.matches(prefix: prefix, commands: commands)
        if !matches.isEmpty {
            VStack(alignment: .leading, spacing: 2) {
                (harness.isEmpty ? Text("Commands and skills", comment: "Composer: the slash command list's head")
                                 : Text("Commands and skills · \(harness)", comment: "Composer: the slash command list's head"))
                    .font(.style(.section)).foregroundStyle(Palette.dim)
                    .padding(.horizontal, 6).padding(.bottom, 2)
                ForEach(Array(matches.enumerated()), id: \.element.name) { i, c in
                    Button { pick(c.name) } label: {
                        HStack {
                            Text(verbatim: "/" + c.name).font(.style(.code)).foregroundStyle(Palette.ink)
                            Text(verbatim: c.description).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                            Spacer()
                        }
                        .padding(.horizontal, 6)
                        .frame(minHeight: 22)
                        .background(i == min(selected, matches.count - 1) ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(i == selected ? .isSelected : [])
                }
                Text("⇥ completes · ↑↓ choose", comment: "Composer: keys of the slash command list").font(.style(.meta)).foregroundStyle(Palette.dim)
                    .padding(.horizontal, 6).padding(.top, 2)
            }
            .padding(Space.s2)
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
        }
    }
}

extension AppModel {
    /// ⇧⇥ can turn the shown workspace's start mode: its composer stands
    /// before the agent starts (Composer README › Before the agent starts).
    var startStopCycles: Bool {
        guard isOnline, let ref = session.row?.ref else { return false }
        return ComposerStatusLine.startsWithStop(composer(for: ref), ComposerFacts(session, configs: projectConfigs))
    }

    /// ⇧⇥ / ⌥⇧⇥ before the agent starts: the stop the first prompt starts it
    /// in, as in the New Workspace sheet; the button, the edge and the mode
    /// line follow, VoiceOver says it.
    func cycleStartStop(forward: Bool) {
        guard startStopCycles, let ref = session.row?.ref else { return }
        let c = composer(for: ref)
        let f = ComposerFacts(session, configs: projectConfigs)
        var start = c.start ?? f.config.map(StartChoice.init) ?? StartChoice()
        start.stop = StartStops.next(from: start.stop, guarded: f.config?.guarded == true, forward: forward)
        start.mode = ""
        c.start = start
        AccessibilityNotification.Announcement(StopRing.word(start.stop)).post()
    }
}
