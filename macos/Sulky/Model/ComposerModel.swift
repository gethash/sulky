import AppKit
import Observation
import SulkyKit
import SwiftUI

// MARK: - Wording (the pure parts: SulkyKit, Core/Composer.swift)

extension ComposerToken {
    /// VoiceOver: “reference, web/src/cart/total.ts”.
    var spoken: String { String(localized: "reference, \(String(label.dropFirst()))", comment: "Composer: a reference token for VoiceOver") }
}

extension MemoryTarget {
    /// The project's file for every harness, the person's own where the
    /// harness has one (Claude's `~/.claude/CLAUDE.md`).
    static func targets(harness: String) -> [MemoryTarget] {
        let project = harness == "claude" ? "CLAUDE.md" : "AGENTS.md"
        let own: String? = switch harness {
        case "claude": "~/.claude/CLAUDE.md"
        case "opencode": "~/.config/opencode/AGENTS.md"
        case "codex": "~/.codex/AGENTS.md"
        case "antigravity": "~/.gemini/AGENTS.md"
        default: nil
        }
        var list = [MemoryTarget(id: "project", title: String(localized: "This project", comment: "Composer: # target, the repo's memory file"), file: project,
                                 detail: String(localized: "in the repo, for everyone", comment: "Composer: # target"))]
        if let own {
            list.append(MemoryTarget(id: "user", title: String(localized: "All my projects", comment: "Composer: # target, the person's own memory file"), file: own,
                                     detail: String(localized: "only you", comment: "Composer: # target")))
        }
        return list
    }
}

/// The hints under an empty field; each fades once its key was used three
/// times (Composer README), Settings › Keyboard › Show Composer Hints
/// brings them back.
enum ComposerHints {
    static let fadeAfter = 3
    static let keys = ["/", "@", "!", "#", "↑"]

    static func word(_ key: String) -> String {
        switch key {
        case "/": String(localized: "commands", comment: "Composer hint: / opens the commands")
        case "@": String(localized: "files", comment: "Composer hint: @ references files")
        case "!": String(localized: "shell", comment: "Composer hint: ! runs a shell command")
        case "#": String(localized: "memory", comment: "Composer hint: # adds a note to the agent's memory file")
        default: String(localized: "history", comment: "Composer hint: ↑ walks your prompts")
        }
    }

    /// The keys whose hint still shows.
    static func shown(_ uses: [String: Int]) -> [String] {
        keys.filter { (uses[$0] ?? 0) < fadeAfter }
    }
}

// MARK: - The model

/// One workspace's composer: the draft with its reference
/// tokens, chips (attachments, `!` results, folded pastes), the list at the
/// caret, the recall of prompts, editing a queued prompt and the round trip
/// through an external editor. The text view (`ComposerTextField`) shows it;
/// everything it does lives here, so the live tests drive it without one.
@Observable final class ComposerModel {
    let ref: String
    @ObservationIgnored weak var app: AppModel?

    /// The draft; each token sits on a `tokenMark`, in order.
    private(set) var text = ""
    private(set) var tokens: [ComposerToken] = []
    /// The caret or selection, UTF-16 like the text view's.
    private(set) var selection = NSRange(location: 0, length: 0)
    /// Changes when the draft changes from here (not from typing): the text
    /// view loads it again.
    private(set) var revision = 0
    /// Changes when the field should take focus.
    private(set) var focusToken = 0
    var attachments: [Attachment] = []
    /// Files that stay on this Mac, each a chip that says why (board 404);
    /// sending leaves them out.
    private(set) var refused: [RefusedAttachment] = []
    private(set) var pastes: [FoldedPaste] = []
    private(set) var runs: [ShellRun] = []

    private(set) var popover: ComposerPopover?
    private(set) var popoverIndex = 0
    private(set) var references: [ReferenceRow] = []
    private(set) var referenceRange: NSRange?
    /// ⌃R: your prompts across sessions.
    let search = PromptSearch()
    private(set) var history = PromptHistory()
    /// The queued prompt being edited in the field (↑ on an empty field);
    /// ↩ puts it back at its place.
    private(set) var editingQueued: String?
    /// ⌥⌘E: the app the draft is open in; the field is read-only meanwhile.
    private(set) var editorApp: String?
    var sending = false
    /// Deny with Reason… without a reason yet: the field waits for one and
    /// the hint is up. The first Esc leaves it (`escape()`) instead of
    /// cancelling the turn the open approval belongs to.
    private(set) var awaitingDenyReason = false
    /// The start pickers' choice once you change them; nil
    /// leaves harness, model, stop and effort to the project.
    var start: StartChoice?
    let dictation = Dictation()
    /// Where dictated words go in the draft.
    @ObservationIgnored var spoken = SpokenSpan()

    @ObservationIgnored private var lastEscape = Date.distantPast
    /// The refused chips' line as last shown, to take it down with them.
    @ObservationIgnored private var refusalHint: String?
    @ObservationIgnored private var referenceTask: Task<Void, Never>?
    @ObservationIgnored private var runTasks: [UUID: Task<Void, Never>] = [:]
    @ObservationIgnored private var editorWatch: DispatchSourceFileSystemObject?
    @ObservationIgnored private var editorFile: URL?
    @ObservationIgnored private var editorWritten = ""
    /// The terminals of the workspace, for the `@` list (fetched when it opens).
    @ObservationIgnored private var terminals: [TerminalInfo]?
    /// The gallery's `@` results: shown without a daemon.
    @ObservationIgnored var staged: (entries: [FileEntry], terminals: [TerminalInfo])?
    /// New workspace: ↩ creates the workspace with the prompt
    /// instead of sending it to a session.
    @ObservationIgnored var create: ((String, [Attachment]) async -> Bool)?
    /// New workspace: ↩ with nothing typed (and nothing attached) creates
    /// the workspace and starts no agent. Asked while the field is empty;
    /// false for several projects, which need a prompt.
    @ObservationIgnored var createsEmpty: (() -> Bool)?
    /// New workspace: Esc with nothing else to close leaves creating.
    @ObservationIgnored var leave: (() -> Void)?
    /// New workspace: ⇧⇥ (true) and ⌥⇧⇥ (false) turn its stop, not the
    /// hidden session's.
    @ObservationIgnored var cycleStop: ((Bool) -> Void)?

    init(ref: String, app: AppModel?) {
        self.ref = ref
        self.app = app
    }

    // MARK: Reading the draft

    var mode: ComposerMode { ComposerPrefix.mode(of: text) }

    private var row: BoardRow? { app?.row(for: ref) }
    private var session: SessionModel? { create != nil ? nil : app.flatMap { $0.session.ref == ref ? $0.session : nil } }

    /// The draft with each token as its label.
    var plainText: String {
        var out = ""
        var i = 0
        for ch in text {
            if ch == tokenMark {
                if i < tokens.count { out += tokens[i].label }
                i += 1
            } else {
                out.append(ch)
            }
        }
        return out
    }

    /// What goes out: the draft, then each folded paste in full.
    var promptText: String {
        ([plainText.trimmingCharacters(in: .whitespacesAndNewlines)] + pastes.map(\.text)).filter { !$0.isEmpty }.joined(separator: "\n\n")
    }

    /// Attachments, the tokens' and the `!` runs' outputs, each once.
    var promptAttachments: [Attachment] {
        var seen = Set<String>()
        var out: [Attachment] = []
        for a in attachments + tokens.map(\.attachment) + runs.compactMap(\.attachment) {
            let key = "\(a.path)#\(a.range?.from ?? 0)-\(a.range?.to ?? 0)|\(a.terminal?.id ?? "")|\(a.name)|\(a.data.count)"
            if seen.insert(key).inserted { out.append(a) }
        }
        return out
    }

    var canSend: Bool {
        guard editorApp == nil else { return false }
        if !promptText.isEmpty { return true }
        // Only the new-workspace composer may send an empty field; a
        // session's stays a no-op. Attachments need words: the daemon
        // starts no agent only for a call with nothing at all.
        return create != nil && createsEmpty?() == true && promptAttachments.isEmpty
    }

    /// A `!` run still in front: ⌃B moves it to the drawer.
    var hasRunningRun: Bool { runs.contains(where: \.running) }

    /// The caret as a character offset (dictation counts characters).
    var caretCharacter: Int {
        let loc = min(selection.location + selection.length, (text as NSString).length)
        return String(text.utf16.prefix(loc)).map(\.count) ?? text.count
    }

    // MARK: Changing the draft

    /// The text view changed the draft (typing, ⌫ on a token).
    func viewChanged(text: String, tokens: [ComposerToken], selection: NSRange) {
        let typed = text != self.text
        self.text = text
        self.tokens = tokens
        self.selection = selection
        if typed {
            if history.index != nil, history.current != plainText { history.reset() }
            if text.isEmpty { editingQueued = nil }
        }
        updatePopover()
    }

    func viewSelected(_ r: NSRange) {
        guard r != selection else { return }
        selection = r
        updatePopover()
    }

    /// Replaces the draft from here; the caret goes to `caret` (UTF-16) or the end.
    func setDraft(_ text: String, tokens: [ComposerToken] = [], caret: Int? = nil) {
        self.text = text
        self.tokens = tokens
        let n = (text as NSString).length
        selection = NSRange(location: min(caret ?? n, n), length: 0)
        revision += 1
        updatePopover()
    }

    /// Typed into the test's draft as the text view would get it.
    func type(_ s: String) {
        let ns = text as NSString
        let r = NSRange(location: min(selection.location, ns.length), length: min(selection.length, ns.length - min(selection.location, ns.length)))
        let next = ns.replacingCharacters(in: r, with: s)
        viewChanged(text: next, tokens: tokens, selection: NSRange(location: r.location + (s as NSString).length, length: 0))
    }

    /// Dictation writes into the draft at its own place.
    func edit(_ change: (inout String) -> Void) {
        var t = text
        change(&t)
        guard t != text else { return }
        let marks = t.filter { $0 == tokenMark }.count
        setDraft(t, tokens: Array(tokens.prefix(marks)), caret: nil)
    }

    func clear() {
        attachments = []
        if !refused.isEmpty { removeRefused(refused.map(\.id)) }
        pastes = []
        runs.removeAll { !$0.running }
        editingQueued = nil
        awaitingDenyReason = false
        history.reset()
        popover = nil
        setDraft("")
    }

    /// Deny with Reason… (⌥⌘⌫) with an empty field: asks for the reason.
    func askForDenyReason() {
        awaitingDenyReason = true
        focus()
        // A hint, not a result: it belongs to this composer and leaves
        // with the view (AppModel.showHint).
        app?.showHint(Self.denyReasonHint)
    }

    private static var denyReasonHint: String {
        String(localized: "write the reason below, then Deny with Reason again", comment: "Result line")
    }

    /// Esc in that state: back to a plain field, hint gone.
    private func leaveDenyReason() {
        awaitingDenyReason = false
        if app?.result?.text == Self.denyReasonHint { app?.result = nil }
    }

    func focus() { focusToken += 1 }

    /// Go There (New workspace): the draft of `other` moves here, after
    /// what was typed here already – words, references, pastes and files.
    func take(_ other: ComposerModel) {
        guard other !== self else { return }
        if !other.text.isEmpty {
            let lead = text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? "" : text + "\n"
            setDraft(lead + other.text, tokens: (lead.isEmpty ? [] : tokens) + other.tokens)
        }
        attachments += other.attachments
        refused += other.refused
        pastes += other.pastes
    }

    /// A reference at the caret, replacing what `range` covers (the typed `@query`).
    func insert(_ token: ComposerToken, replacing range: NSRange? = nil) {
        let ns = text as NSString
        let r = range ?? selection
        let lo = min(r.location, ns.length)
        let hi = min(lo + r.length, ns.length)
        let index = (ns.substring(to: lo)).filter { $0 == tokenMark }.count
        let removed = ns.substring(with: NSRange(location: lo, length: hi - lo)).filter { $0 == tokenMark }.count
        var next = tokens
        next.removeSubrange(index..<min(next.count, index + removed))
        next.insert(token, at: min(index, next.count))
        let inserted = String(tokenMark) + " "
        let t = ns.replacingCharacters(in: NSRange(location: lo, length: hi - lo), with: inserted)
        popover = nil
        referenceRange = nil
        setDraft(t, tokens: next, caret: lo + (inserted as NSString).length)
    }

    /// Files from this Mac – Attach…, a drop, a pasted file. With the
    /// daemon's files here they go as paths; with a daemon on another
    /// machine each file's content goes instead, read off the main thread,
    /// or its chip stays and says why (board 404).
    func attachFiles(_ urls: [URL]) async {
        defer { focus() }
        let urls = urls.filter(\.isFileURL)
        guard app?.filesAreLocal == false else {
            for url in urls where !attachments.contains(where: { $0.path == url.path }) {
                attachments.append(Attachment(path: url.path))
            }
            return
        }
        var refusedAny = false
        for url in urls {
            let outcome = await Task.detached(priority: .userInitiated) { LocalAttachments.read(url) }.value
            refusedAny = add(outcome, name: url.lastPathComponent) || refusedAny
        }
        if refusedAny { showRefusalHint() }
    }

    /// A pasted image: its bytes go in every case, within the daemon's
    /// limits; one over them stays as a refused chip.
    func attachPasted(_ data: Data, name: String) {
        let refusedIt = add(RemoteAttach.decide(name: name, data: data, convert: LocalAttachments.png), name: name)
        if refusedIt, app?.filesAreLocal == false { showRefusalHint() }
    }

    /// × on refused chips; the line under the transcript leaves with the
    /// last one.
    func removeRefused(_ ids: [UUID]) {
        refused.removeAll { ids.contains($0.id) }
        guard refused.isEmpty else { return }
        if let hint = refusalHint, app?.result?.text == hint { app?.result = nil }
        refusalHint = nil
    }

    /// Adds an accepted attachment, or a refused chip when it is refused
    /// or would tip the prompt over the total; true for a refused one.
    private func add(_ outcome: RemoteOutcome, name: String) -> Bool {
        switch RemoteAttach.admit(outcome, after: attachments) {
        case .accepted(let a):
            if !attachments.contains(a) { attachments.append(a) }
            return false
        case .refused(let reason):
            refused.append(RefusedAttachment(name: name, reason: reason))
            return true
        }
    }

    /// The line between transcript and composer while files stay here
    /// (board 404); it leaves with the last refused chip.
    private func showRefusalHint() {
        guard let first = refused.first else { return }
        let tail = app?.remoteHost.map { String(localized: "the daemon on \($0) gets images up to 5 MB and text up to 1 MB from this Mac – uploads come later", comment: "Composer: why files stay on this Mac, after “2 files stay here:”") }
            ?? String(localized: "the daemon gets images up to 5 MB and text up to 1 MB from this Mac – uploads come later", comment: "Composer: why files stay on this Mac while the daemon's host is unknown")
        let text = refused.count == 1
            ? String(localized: "\(first.name) stays here: \(tail)", comment: "Composer: one file not sent to a daemon on another machine")
            : String(localized: "\(refused.count) files stay here: \(tail)", comment: "Composer: several files not sent to a daemon on another machine")
        refusalHint = text
        app?.showHint(text)
    }

    /// Add to Prompt, Ask About Lines…, Tell another workspace…:
    /// text into the draft, a file as an attachment. The files browser's
    /// lines (`AppModel.pendingReference`) become a token where their text is.
    func prefill(text add: String, attach: String?) {
        if let path = attach, !path.isEmpty, !attachments.contains(where: { $0.path == path }) {
            attachments.append(Attachment(path: path))
        }
        defer { focus() }
        guard !add.isEmpty else { return }
        let lead = text.isEmpty || text.hasSuffix(" ") || text.hasSuffix("\n") ? "" : " "
        if let r = app?.pendingReference, let token = token(for: r), let found = add.range(of: r.text) {
            app?.pendingReference = nil
            let before = lead + String(add[..<found.lowerBound])
            let after = String(add[found.upperBound...])
            setDraft(text + before, tokens: tokens)
            insert(token)
            // “About @tax.ts:15-24:” – the text after the token without the space insert added.
            if !after.isEmpty { setDraft(String(text.dropLast()) + after, tokens: tokens) }
            return
        }
        setDraft(text + lead + add, tokens: tokens)
    }

    // MARK: Chips

    func addPaste(_ s: String) {
        pastes.append(FoldedPaste(text: s))
    }

    func removePaste(_ id: UUID) { pastes.removeAll { $0.id == id } }

    func updatePaste(_ id: UUID, text: String) {
        guard let i = pastes.firstIndex(where: { $0.id == id }) else { return }
        if text.isEmpty { pastes.remove(at: i) } else { pastes[i].text = text }
    }

    /// A click on the chip: the text into the field at the caret.
    func expandPaste(_ id: UUID) {
        guard let p = pastes.first(where: { $0.id == id }) else { return }
        removePaste(id)
        let ns = text as NSString
        let at = min(selection.location, ns.length)
        let t = ns.replacingCharacters(in: NSRange(location: at, length: 0), with: p.text)
        setDraft(t, tokens: tokens, caret: at + (p.text as NSString).length)
    }

    func removeRun(_ id: UUID) {
        runTasks[id]?.cancel()
        runTasks[id] = nil
        runs.removeAll { $0.id == id }
    }

    // MARK: The list at the caret

    private func updatePopover() {
        if mode == .command, let typed = ComposerPrefix.command(in: text), session?.session?.isActive == true,
           !CommandSuggestions.matches(prefix: "/" + typed, commands: session?.commands ?? []).isEmpty {
            if popover != .commands { popoverIndex = 0 }
            popover = .commands
            return
        }
        if popover == .commands { popover = nil }
        let caret = selection.location
        if selection.length == 0, mode != .shell, let ref = ComposerPrefix.reference(in: text, caret: caret) {
            if popover != .references { popoverIndex = 0; terminals = nil }
            popover = .references
            referenceRange = ref.range
            scheduleReferences(ref.query)
            return
        }
        if popover == .references {
            popover = nil
            referenceRange = nil
            referenceTask?.cancel()
        }
    }

    func closePopover() {
        if popover == .references { referenceTask?.cancel() }
        popover = nil
        popoverIndex = 0
    }

    /// How many rows the open list has.
    var popoverCount: Int {
        switch popover {
        case .commands: CommandSuggestions.matches(prefix: text, commands: session?.commands ?? []).count
        case .references: references.count
        case .history: search.hits.count
        case .memory: memoryTargets.count
        case nil: 0
        }
    }

    func move(_ by: Int) {
        let n = popoverCount
        guard n > 0 else { return }
        popoverIndex = (popoverIndex + by + n) % n
        announceSelection()
    }

    func choose(_ i: Int) { popoverIndex = i }

    private func announceSelection() {
        guard popover == .references, references.indices.contains(popoverIndex) else { return }
        let r = references[popoverIndex]
        let words = [r.name, r.folder, r.read ? String(localized: "in the agent's context", comment: "Reference list: VoiceOver") : "", r.detail].filter { !$0.isEmpty }.joined(separator: ", ")
        AccessibilityNotification.Announcement("\(words), \(popoverIndex + 1) / \(references.count)").post()
    }

    /// ↩ (⌥↩: the folder) on the open list.
    func pick(folder: Bool = false) async {
        switch popover {
        case .commands:
            let matches = CommandSuggestions.matches(prefix: text, commands: session?.commands ?? [])
            guard matches.indices.contains(popoverIndex) else { return }
            // ↩ runs the command; ⇥ completes it to add arguments.
            use("/")
            popover = nil
            setDraft("/" + matches[popoverIndex].name)
            _ = await send()
        case .references:
            guard references.indices.contains(popoverIndex) else { return }
            let r = references[popoverIndex]
            use("@")
            insert(folder ? (r.folderToken ?? r.token) : r.token, replacing: referenceRange)
        case .history:
            await pickHistory(popoverIndex)
        case .memory:
            guard memoryTargets.indices.contains(popoverIndex) else { return }
            await remember(in: memoryTargets[popoverIndex])
        case nil:
            break
        }
        focus()
    }

    /// ⇥: completes the command or the path; false when there is nothing.
    @discardableResult func complete() -> Bool {
        switch popover {
        case .commands:
            let matches = CommandSuggestions.matches(prefix: text, commands: session?.commands ?? [])
            guard matches.indices.contains(popoverIndex) else { return false }
            use("/")
            setDraft("/" + matches[popoverIndex].name + " ")
            return true
        case .references:
            guard references.indices.contains(popoverIndex), let range = referenceRange, let path = references[popoverIndex].completion else { return false }
            let ns = text as NSString
            let t = ns.replacingCharacters(in: range, with: "@" + path)
            setDraft(t, tokens: tokens, caret: range.location + ("@" + path as NSString).length)
            return true
        default:
            return false
        }
    }

    private func scheduleReferences(_ query: String) {
        referenceTask?.cancel()
        referenceTask = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(AppRuntime.isTesting ? 0 : 120))
            guard !Task.isCancelled else { return }
            await self?.loadReferences(query)
        }
    }

    /// Fills the `@` list: the daemon's ranking (changed and read first,
    /// then recent, then the rest), the folders of what matched, then the
    /// workspace's terminals and your selection in Files.
    func loadReferences(_ query: String) async {
        guard let app else { return }
        let repos = row?.workspace.repos ?? []
        let list: FileList?
        if let staged {
            list = FileList(entries: staged.entries)
            terminals = staged.terminals
        } else {
            list = try? await app.client.call(SulkyMethods.workspaceFiles, WorkspaceFilesParams(workspace: ref, query: query, limit: 20))
        }
        guard !Task.isCancelled else { return }
        if terminals == nil, staged == nil {
            terminals = (try? await app.client.call(SulkyMethods.terminalList, WorkspaceRef(workspace: ref))) ?? []
        }
        let multi = repos.count > 1
        var rows: [ReferenceRow] = []
        var folders: [String: ReferenceRow] = [:]
        for e in list?.entries ?? [] {
            guard let repo = repos.first(where: { FileBrowsing.refName($0) == e.repo }) ?? repos.first else { continue }
            let shown = multi && !e.repo.isEmpty ? e.repo + "/" + e.path : e.path
            let abs = (repo.path as NSString).appendingPathComponent(e.path)
            let image = ["png", "jpg", "jpeg", "gif", "webp"].contains((e.path as NSString).pathExtension.lowercased())
            let dir = (shown as NSString).deletingLastPathComponent
            var folderToken: ComposerToken?
            if !dir.isEmpty {
                let absDir = (abs as NSString).deletingLastPathComponent
                let t = ComposerToken(kind: .folder, label: "@" + dir + "/", attachment: Attachment(path: absDir))
                folderToken = t
                let last = (dir as NSString).lastPathComponent
                if !query.isEmpty, last.localizedCaseInsensitiveContains(query), folders[dir] == nil {
                    folders[dir] = ReferenceRow(id: "dir:" + dir, section: .files, symbol: "folder", name: last + "/", folder: (dir as NSString).deletingLastPathComponent,
                                                detail: String(localized: "folder", comment: "Reference list: a folder"), read: false, token: t, folderToken: t, completion: dir + "/")
                }
            }
            let detail = image ? String(localized: "image", comment: "Reference list: an image file") : e.status
            rows.append(ReferenceRow(id: "file:" + abs, section: .files, symbol: image ? "photo" : "doc", name: e.name.isEmpty ? (e.path as NSString).lastPathComponent : e.name,
                                     folder: dir, detail: detail, read: e.read,
                                     token: ComposerToken(kind: .file, label: "@" + shown, attachment: Attachment(path: abs)),
                                     folderToken: folderToken, completion: shown, added: e.added, deleted: e.deleted))
        }
        rows += folders.values.sorted { $0.name < $1.name }.prefix(3)
        // Terminals and lines.
        for t in terminals ?? [] where query.isEmpty || t.name.localizedCaseInsensitiveContains(query) {
            let command = t.command.joined(separator: " ")
            rows.append(ReferenceRow(id: "term:" + t.id, section: .terminals, symbol: "terminal", name: t.name, folder: command,
                                     detail: String(localized: "last 200 lines", comment: "Reference list: a terminal's output goes along"), read: false,
                                     token: ComposerToken(kind: .terminal, label: "@" + t.name, attachment: Attachment(terminal: AttachmentTerminal(id: t.id, lines: 200)))))
        }
        if let r = app.files.reference, r.from > 0, app.files.ref == ref, let token = token(for: r),
           query.isEmpty || r.path.localizedCaseInsensitiveContains(query) {
            rows.append(ReferenceRow(id: "lines:" + r.text, section: .terminals, symbol: "text.cursor", name: String(token.label.dropFirst()),
                                     folder: String(localized: "your selection in Files", comment: "Reference list: lines selected in Files"),
                                     detail: String(localized: "lines", comment: "Reference list: a line range"), read: false, token: token))
        }
        references = rows
        if popoverIndex >= rows.count { popoverIndex = 0 }
    }

    /// The token for lines or a file from the files browser.
    func token(for r: FileReference) -> ComposerToken? {
        let repos = row?.workspace.repos ?? []
        guard let repo = repos.first(where: { FileBrowsing.refName($0) == r.repo }) ?? (r.repo.isEmpty ? repos.first : nil) else { return nil }
        let abs = (repo.path as NSString).appendingPathComponent(r.path)
        if r.from > 0 {
            let name = (r.path as NSString).lastPathComponent
            let label = "@\(name):\(r.from)" + (r.to > r.from ? "-\(r.to)" : "")
            return ComposerToken(kind: .lines, label: label, attachment: Attachment(path: abs, range: AttachmentRange(from: r.from, to: r.to > r.from ? r.to : 0)))
        }
        return ComposerToken(kind: .file, label: r.text, attachment: Attachment(path: abs))
    }

    // MARK: ↑, ⌃R and the queue

    /// This session's prompts, newest first (from the transcript).
    private var ownPrompts: [String] { PromptHistory.prompts(session?.entries ?? []) }

    /// ↑ on the first line: the last queued prompt to edit (on an empty
    /// field), else the session's previous prompt. False: the caret moves.
    func up() -> Bool {
        if text.isEmpty, editingQueued == nil, history.index == nil, let last = session?.queued.last {
            editQueued(last)
            return true
        }
        guard text.isEmpty || history.index != nil else { return false }
        guard let older = history.older(ownPrompts, current: plainText) else { return history.index != nil }
        use("↑")
        setDraft(older)
        return true
    }

    /// A queued prompt into the field to edit; ↩ puts it back at its place.
    func editQueued(_ q: QueuedPrompt) {
        editingQueued = q.id
        setDraft(q.text)
        focus()
    }

    /// ↓ while walking the history: the newer prompt, at the end the draft
    /// as it was.
    func down() -> Bool {
        guard history.index != nil, let newer = history.newer(ownPrompts) else { return false }
        setDraft(newer)
        return true
    }

    /// ⌃R: the search over your prompts in this project; again: every project.
    func searchPrompts() {
        guard let app else { return }
        if popover == .history {
            search.everyProject.toggle()
        } else {
            search.query = ""
            search.everyProject = false
            popover = .history
            popoverIndex = 0
        }
        let project = row?.project.id ?? ""
        let current = session?.session?.id ?? ""
        Task { await search.load(app: app, project: project, session: current) }
    }

    /// A character typed while ⌃R's list is open goes to its query.
    func searchType(_ s: String) {
        search.query += s
        reloadSearch()
    }

    func searchBackspace() {
        guard !search.query.isEmpty else { return }
        search.query.removeLast()
        reloadSearch()
    }

    private func reloadSearch() {
        guard let app else { return }
        popoverIndex = 0
        let project = row?.project.id ?? ""
        let current = session?.session?.id ?? ""
        Task { await search.load(app: app, project: project, session: current) }
    }

    private func pickHistory(_ i: Int) async {
        guard let app, search.hits.indices.contains(i) else { return }
        let text = await search.fullText(of: search.hits[i], client: app.client)
        popover = nil
        use("↑")
        setDraft(text)
    }

    // MARK: # memory

    var memoryTargets: [MemoryTarget] {
        MemoryTarget.targets(harness: session?.session?.harness ?? row?.session?.harness ?? "")
    }

    private func remember(in target: MemoryTarget) async {
        guard let app else { return }
        let note = ComposerPrefix.body(of: plainText)
        guard !note.isEmpty else { return }
        popover = nil
        sending = true
        defer { sending = false }
        if await app.session.send(target.prompt(note: note), attachments: []) {
            use("#")
            clear()
        }
    }

    // MARK: ! shell

    /// ↩ on a `!` line: runs it in a daemon terminal of its own (live in
    /// the drawer) and keeps a chip whose output goes with the next prompt.
    func runShell() async {
        guard let app else { return }
        let command = ComposerPrefix.body(of: plainText)
        guard !command.isEmpty else { return }
        var run = ShellRun(command: command)
        runs.append(run)
        use("!")
        setDraft("")
        do {
            // A chip still points at its terminal: a new run takes another name.
            let t = try await app.terminalDrawer.run(command: command, in: ref, avoiding: Set(runs.map(\.terminalName)))
            run.terminal = t.id
            run.startedAt = t.startedAt
            update(run)
        } catch {
            run.running = false
            run.failed = SulkyError(error).description
            update(run)
            return
        }
        let id = run.id
        // The loop lives here, not in a `self?.follow(id)` call: that would
        // hold the composer for the whole poll. Each step re-acquires
        // `self` weakly, so a released composer ends the loop.
        runTasks[id] = Task { [weak self] in
            while !Task.isCancelled {
                guard let self, let app = self.app else { return }
                guard var run = self.runs.first(where: { $0.id == id }), run.running else { break }
                let list = try? await app.client.call(SulkyMethods.terminalList, WorkspaceRef(workspace: self.ref))
                let info = list?.first { $0.id == run.terminal }
                if let out = try? await app.client.call(SulkyMethods.terminalRead, TerminalID(id: run.terminal)) {
                    let text = ShellRun.plain(String(decoding: out.output, as: UTF8.self))
                    let s = ShellRun.scan(text)
                    run.lines = s.lines
                    run.tail = s.tail
                    run.failures = TestSummary.failures(text)
                }
                if let info, !info.running || info.startedAt != run.startedAt {
                    run.running = false
                    run.exitCode = info.startedAt == run.startedAt ? info.exitCode : nil
                }
                guard self.runs.contains(where: { $0.id == id }) else { break }
                self.update(run)
                if !run.running { break }
                try? await Task.sleep(for: .milliseconds(400))
            }
            self?.runTasks[id] = nil
        }
    }

    private func update(_ run: ShellRun) {
        if let i = runs.firstIndex(where: { $0.id == run.id }) { runs[i] = run }
    }

    /// ⌃B: the running command stays in the drawer, the composer lets go of it.
    func moveRunToDrawer() {
        guard let run = runs.last(where: \.running) else { return }
        removeRun(run.id)
        app?.terminalDrawer.setOpen(true)
        app?.terminalDrawer.focusPending = true
    }

    // MARK: Keys

    /// ↩: picks in the open list, runs a `!` line, asks where a `#` note
    /// goes, puts an edited queued prompt back, else sends (or queues).
    func submit(start: StartChoice = StartChoice()) async {
        if popover != nil, popoverCount > 0 {
            await pick()
            return
        }
        if dictation.listening { await stopDictation() }
        switch mode {
        case .shell:
            await runShell()
        case .memory:
            guard !ComposerPrefix.body(of: plainText).isEmpty else { return }
            popover = .memory
            popoverIndex = 0
        default:
            _ = await send(start: start)
        }
    }

    /// Sends the draft: queued while a turn runs, held at a rate limit,
    /// at once after stopping a stalled turn.
    @discardableResult func send(start: StartChoice = StartChoice(), holdOff: Bool = false) async -> Bool {
        if let create {
            guard canSend, !sending else { return false }
            sending = true
            defer { sending = false }
            if await create(promptText, promptAttachments) {
                clear()
                return true
            }
            return false
        }
        // Only the shown workspace's composer sends (the session model is its).
        guard let app, app.session.ref == ref, canSend, !sending else { return false }
        sending = true
        defer { sending = false }
        if let id = editingQueued, let s = session {
            guard await s.requeue(id: id, text: promptText) else { return false }
            clear()
            return true
        }
        // Stalled, the queue would wait behind a turn that may never end:
        // stop it and send, as ⌘↩ does. It follows the state at the
        // moment of ↩, like the rate limit's hold.
        if let s = session, s.stalled {
            if await s.sendNow(sentText, attachments: promptAttachments) {
                clear()
                return true
            }
            return false
        }
        // ↩ in the field passes no choice: the pickers'.
        let choice = start == StartChoice() ? self.start ?? StartChoice() : start
        if await app.session.send(sentText, attachments: promptAttachments, start: choice, now: holdOff) {
            clear()
            return true
        }
        return false
    }

    /// ⌘↩: interrupts the running turn and sends at once.
    func sendNow() async {
        guard canSend, !sending else { return }
        guard let s = session, s.turnRunning else {
            await submit()
            return
        }
        sending = true
        defer { sending = false }
        if await s.sendNow(sentText, attachments: promptAttachments) { clear() }
    }

    /// Esc: closes the list, stops dictation, leaves `!` or `#`, gives the
    /// queued prompt back, leaves the wait for a deny reason, drops what a
    /// rate limit would hold, interrupts the turn; a second Esc within
    /// 0.5 s opens Rewind.
    func escape() -> Bool {
        let now = Date()
        // Only an Esc that interrupts (or finds nothing to do) counts
        // toward Esc Esc; one that closes a list or leaves a mode does not.
        let second = now.timeIntervalSince(lastEscape) < 0.5
        lastEscape = .distantPast
        if popover != nil {
            closePopover()
            return true
        }
        if dictation.listening {
            var t = text
            spoken.discard(&t)
            edit { $0 = t }
            Task { await dictation.discard() }
            return true
        }
        if mode == .shell || mode == .memory {
            setDraft(String(text.dropFirst()), tokens: tokens)
            return true
        }
        if editingQueued != nil {
            editingQueued = nil
            setDraft("")
            return true
        }
        if create != nil {
            leave?()
            return true
        }
        if awaitingDenyReason {
            // The open approval counts as a running turn: without this the
            // Esc that only means "never mind the reason" would cancel it.
            // An approval answered meanwhile leaves nothing to leave.
            let stillOpen = session?.openApprovals.isEmpty == false
            leaveDenyReason()
            if stillOpen { return true }
        }
        guard let s = session, let state = s.session else { return false }
        if second {
            s.showRewind = true
            return true
        }
        lastEscape = now
        if state.state == SessionState.rateLimited, state.rateLimitResetsAt > 0, !text.isEmpty {
            setDraft("")
            return true
        }
        if s.turnRunning {
            Task { await s.cancelTurn() }
        }
        // Nothing to interrupt: taken anyway, the second Esc rewinds.
        return true
    }

    // MARK: Dictation

    func toggleDictation() async {
        if dictation.listening {
            await stopDictation()
            return
        }
        spoken.begin(at: caretCharacter, in: text)
        do { try await dictation.start() } catch {
            spoken.end()
            app?.show(ok: false, error.localizedDescription)
        }
    }

    func stopDictation() async {
        await dictation.stop()
        finishDictation()
    }

    func finishDictation() {
        writeSpoken()
        spoken.end()
        _ = dictation.take()
        focus()
    }

    func writeSpoken() {
        var t = text
        spoken.apply(final: dictation.final, volatile: dictation.volatile, to: &t)
        edit { $0 = t }
    }

    // MARK: ⌥⌘E edit in your editor

    /// The draft (references as `@path`) goes to a temporary file in your
    /// editor; it comes back on save. The field is read-only meanwhile.
    func editInEditor() {
        guard editorApp == nil, !AppRuntime.isTesting else { return }
        let safe = ref.replacingOccurrences(of: "/", with: "-")
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("sulky-\(safe)-\(UUID().uuidString.prefix(6)).md")
        let body = plainText + (pastes.isEmpty ? "" : "\n\n" + pastes.map(\.text).joined(separator: "\n\n"))
        do { try body.write(to: url, atomically: true, encoding: .utf8) } catch {
            app?.report(error)
            return
        }
        pastes = []
        editorWritten = body
        editorFile = url
        let editor = NSWorkspace.shared.urlForApplication(toOpen: url)
        editorApp = editor.map { FileManager.default.displayName(atPath: $0.path).replacingOccurrences(of: ".app", with: "") }
            ?? String(localized: "your editor", comment: "Composer: the editor's name when it is not known")
        NSWorkspace.shared.open(url)
        watchEditor()
    }

    private func watchEditor() {
        editorWatch?.cancel()
        guard let url = editorFile else { return }
        let fd = open(url.path, O_EVTONLY)
        guard fd >= 0 else { return }
        let source = DispatchSource.makeFileSystemObjectSource(fileDescriptor: fd, eventMask: [.write, .extend, .rename, .delete], queue: .main)
        source.setEventHandler { [weak self] in
            MainActor.assumeIsolated { self?.editorChanged() }
        }
        source.setCancelHandler { close(fd) }
        editorWatch = source
        source.resume()
    }

    /// A save: the text comes back with its references as tokens again.
    private func editorChanged() {
        guard let url = editorFile else { return }
        // An atomic save replaces the file: read the new one a moment later.
        Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(100))
            guard let self, let read = try? String(contentsOf: url, encoding: .utf8) else { return }
            guard read != editorWritten else { return watchEditor() }
            take(fromEditor: read)
        }
    }

    func take(fromEditor read: String) {
        let back = read.hasSuffix("\n") ? String(read.dropLast()) : read
        let (t, kept) = ComposerToken.retokenize(back, tokens: tokens)
        stopEditor()
        setDraft(t, tokens: kept)
        focus()
    }

    /// Stops waiting for the editor; the draft stays as it is.
    func stopEditor() {
        editorWatch?.cancel()
        editorWatch = nil
        if let f = editorFile { try? FileManager.default.removeItem(at: f) }
        editorFile = nil
        editorApp = nil
    }

    // MARK: Gallery

    /// The gallery's composer: chips, a list at the caret, ⌃R hits, shown
    /// without a daemon (the text view then opens no popover).
    func stage(text: String = "", tokens: [ComposerToken] = [], runs: [ShellRun] = [], pastes: [FoldedPaste] = [], attachments: [Attachment] = [], refused: [RefusedAttachment] = [],
               popover: ComposerPopover? = nil, references: [ReferenceRow] = [], hits: [PromptHit] = [], query: String = "", editingQueued: String? = nil) {
        staged = staged ?? ([], [])
        self.runs = runs
        self.pastes = pastes
        self.attachments = attachments
        self.refused = refused
        self.references = references
        self.editingQueued = editingQueued
        search.stage(hits: hits, query: query)
        setDraft(text, tokens: tokens)
        self.popover = popover
        popoverIndex = 0
    }

    // MARK: Hints

    private func use(_ key: String) {
        guard let settings = app?.settings else { return }
        settings.composerHintUses[key, default: 0] += 1
    }
}

extension AppModel {
    /// The composer of a workspace: one per workspace, so a draft stays
    /// with its workspace when you look at another one.
    func composer(for ref: String) -> ComposerModel {
        ComposerModel.of(self, ref: ref)
    }
}

extension ComposerModel {
    private static var byModel: [ObjectIdentifier: [String: ComposerModel]] = [:]

    static func of(_ app: AppModel, ref: String) -> ComposerModel {
        let key = ObjectIdentifier(app)
        if let c = byModel[key]?[ref], c.app === app { return c }
        byModel = byModel.filter { $0.value.values.first?.app != nil }
        let c = ComposerModel(ref: ref, app: app)
        byModel[key, default: [:]][ref] = c
        return c
    }

    /// Drops a workspace's composer when its workspace is archived: the
    /// cache entry leaves, and the composer's polling, reference and editor
    /// tasks stop, so nothing keeps reading a workspace that is gone.
    static func forget(_ app: AppModel, ref: String) {
        let key = ObjectIdentifier(app)
        guard let c = byModel[key]?[ref] else { return }
        for task in c.runTasks.values { task.cancel() }
        c.runTasks.removeAll()
        c.referenceTask?.cancel()
        c.referenceTask = nil
        c.stopEditor()
        byModel[key]?[ref] = nil
    }
}
