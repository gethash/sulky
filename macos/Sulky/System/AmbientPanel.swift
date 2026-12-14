import AppKit
import SulkyKit
import SwiftUI

/// The ambient panel (off by default, Settings ›
/// Notifications): a floating panel that never takes focus, under the menu
/// bar in the screen's corner, only while something needs you – the first
/// ask with its buttons, the rest as rows. It fades out when the last ask
/// is answered. The global hotkey focuses it: then a, A and x
/// answer the first ask, p replies to a question, ↩ opens, Esc goes back
/// to your app.
final class AmbientPanel {
    private var panel: NSPanel?
    private weak var model: AppModel?
    /// Bumped on every update: a fade-out that a newer update overtook
    /// does not hide the panel.
    private var generation = 0

    func attach(_ model: AppModel) {
        self.model = model
        // Only while you work in another app.
        let nc = NotificationCenter.default
        for name in [NSApplication.didBecomeActiveNotification, NSApplication.didResignActiveNotification] {
            nc.addObserver(forName: name, object: nil, queue: .main) { [weak self] _ in MainActor.assumeIsolated { self?.update() } }
        }
    }

    /// Whether the panel is up: the global hotkey focuses it then.
    var isShowing: Bool { panel?.isVisible == true && (panel?.alphaValue ?? 0) > 0 }

    /// Takes the keyboard without activating sulky: your app stays in front.
    func focus() {
        guard let panel, isShowing else { return }
        panel.makeKey()
    }

    /// Gives the keyboard back to the app you work in.
    func unfocus() {
        panel?.resignKey()
    }

    private var fade: TimeInterval { NSWorkspace.shared.accessibilityDisplayShouldReduceMotion ? 0 : Motion.duration }

    /// Shows, refits or hides the panel for the inbox now.
    func update() {
        guard let model else { return }
        generation += 1
        let show = model.settings.ambientPanel && model.isOnline && !model.needsYou.isEmpty && !NSApp.isActive
        if !show {
            if let panel, panel.isVisible {
                let gen = generation
                NSAnimationContext.runAnimationGroup({ ctx in
                    ctx.duration = fade
                    panel.animator().alphaValue = 0
                }, completionHandler: { MainActor.assumeIsolated { if self.generation == gen { panel.orderOut(nil) } } })
            }
            return
        }
        let panel = self.panel ?? make(model)
        self.panel = panel
        let size = panel.contentView?.fittingSize ?? NSSize(width: 340, height: 160)
        // The screen with the menu bar.
        if let screen = NSScreen.screens.first {
            let frame = screen.visibleFrame
            panel.setFrame(NSRect(x: frame.maxX - size.width - 12, y: frame.maxY - size.height - 8, width: size.width, height: size.height), display: true)
        }
        if !panel.isVisible || panel.alphaValue < 1 {
            if !panel.isVisible { panel.alphaValue = 0 }
            panel.orderFrontRegardless()
            NSAnimationContext.runAnimationGroup { ctx in
                ctx.duration = fade
                panel.animator().alphaValue = 1
            }
            // What waits, not only how much (AmbientPanel README).
            if let first = model.needsYou.first {
                AccessibilityNotification.Announcement("sulky: " + Notifier.announcement(SulkyKit.Notification(workspace: first.workspace, state: first.state), name: model.title(of: first.workspace))).post()
            }
        }
    }

    private func make(_ model: AppModel) -> NSPanel {
        let panel = KeyablePanel(contentRect: NSRect(x: 0, y: 0, width: 340, height: 160),
                                 styleMask: [.nonactivatingPanel, .borderless], backing: .buffered, defer: false)
        panel.becomesKeyOnlyIfNeeded = true
        panel.isFloatingPanel = true
        panel.level = .floating
        panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary]
        panel.hidesOnDeactivate = false
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        let host = NSHostingView(rootView: AmbientContent(unfocus: { [weak self] in self?.unfocus() }).environment(model))
        host.sizingOptions = [.intrinsicContentSize]
        panel.contentView = host
        return panel
    }
}

/// A borderless panel that may take the keyboard (the global hotkey);
/// it never activates the app.
final class KeyablePanel: NSPanel {
    override var canBecomeKey: Bool { true }
}

/// What the panel shows: Needs you with the global hotkey, the first ask
/// with its command and buttons – or a reply field for a question – the
/// rest as rows.
struct AmbientContent: View {
    @Environment(AppModel.self) private var model
    var unfocus: () -> Void = {}
    @State private var reply = ""
    @FocusState private var replying: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s2) {
            HStack {
                Text("Needs you", comment: "Ambient panel").font(.style(.section)).foregroundStyle(Palette.ink)
                Text(verbatim: "\(model.needsYou.count)").font(.style(.section)).foregroundStyle(Palette.attention).monospacedDigit()
                Spacer()
                Text(verbatim: GlobalHotKey.display(keyCode: model.settings.hotKeyCode, modifiers: model.settings.hotKeyModifiers))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            if let first = model.needsYou.first {
                let ask = Ask.of(first)
                HStack(spacing: Space.s2) {
                    StateDot(state: first.state)
                    Text(verbatim: model.title(of: first.workspace)).font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                    if let a = first.approvals.first(where: \.isOpen) {
                        Text(verbatim: "·").font(.style(.meta)).foregroundStyle(Palette.dim)
                        Text(verbatim: Self.inMeta(String(localized: ApprovalCard.what(a)))).font(.style(.meta)).foregroundStyle(Palette.dim)
                    }
                }
                if let a = first.approvals.first(where: \.isOpen) {
                    CodeBlock(text: stripGlyph(a.detail.isEmpty ? a.title : a.detail))
                    HStack(spacing: 6) {
                        Spacer()
                        if model.canQuickDecide(a, Decision.rejectOnce) {
                            Button { Task { await model.decide(a, decision: Decision.rejectOnce) } } label: { KeyedLabel(title: Text("Deny", comment: "Card"), key: "x") }
                        }
                        if model.canQuickDecide(a, Decision.allowOnce) {
                            Button { Task { await model.decide(a, decision: Decision.allowOnce) } } label: { KeyedLabel(title: Text("Allow Once", comment: "Card"), key: "a") }
                                .buttonStyle(.borderedProminent)
                                .accessibilityIdentifier("ambient.allowOnce")
                        } else {
                            Button { open(first.workspace) } label: { Text("Open", comment: "Ambient panel") }
                        }
                    }
                    .controlSize(.small)
                } else {
                    AskLine(label: ask.label, detail: ask.detail).lineLimit(2)
                    if first.state == SessionState.awaitingInput {
                        // Questions may interrupt: answer them here (p).
                        HStack(spacing: 6) {
                            TextField(text: $reply, prompt: Text("Reply to \(model.title(of: first.workspace))…", comment: "Ambient panel: the reply field")) { EmptyView() }
                                .textFieldStyle(.roundedBorder)
                                .focused($replying)
                                .onSubmit { send(first) }
                            Button { send(first) } label: { Text("Send", comment: "Ambient panel") }
                                .disabled(reply.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        }
                        .controlSize(.small)
                    }
                }
            }
            if model.needsYou.count > 1 {
                Rectangle().fill(Palette.line).frame(height: 1)
                ForEach(model.needsYou.dropFirst().prefix(4), id: \.id) { e in
                    let ask = Ask.of(e)
                    HStack(spacing: Space.s2) {
                        StateDot(state: e.state)
                        Text(verbatim: model.title(of: e.workspace)).font(.style(.bodyMedium)).foregroundStyle(Palette.ink).fixedSize()
                        // The name is the row's only weight, as in the menu.
                        AskLine(label: ask.label, detail: ask.detail, labelColor: Palette.dim).lineLimit(1)
                    }
                    .contentShape(Rectangle())
                    .onTapGesture { open(e.workspace) }
                }
            }
        }
        .font(.style(.body))
        .padding(14)
        .frame(width: 340)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
        .overlay(RoundedRectangle(cornerRadius: Radius.panel).strokeBorder(Palette.line, lineWidth: 0.5))
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("sulky, needs you, \(model.needsYou.count)", comment: "Ambient panel for VoiceOver"))
        .onKeyPress(characters: CharacterSet(charactersIn: "aAxp")) { press in
            guard !replying, let first = model.needsYou.first else { return .ignored }
            if press.characters == "p" {
                guard first.state == SessionState.awaitingInput else { return .ignored }
                replying = true
                return .handled
            }
            guard let a = first.approvals.first(where: \.isOpen) else { return .ignored }
            let d = press.characters == "a" ? Decision.allowOnce : press.characters == "A" ? Decision.allowAlways : Decision.rejectOnce
            guard model.canQuickDecide(a, d) else { return .ignored }
            Task { await model.decide(a, decision: d) }
            return .handled
        }
        .onKeyPress(.return) {
            guard !replying, let first = model.needsYou.first else { return .ignored }
            open(first.workspace)
            return .handled
        }
        .onKeyPress(.escape) {
            if replying {
                replying = false
            } else {
                unfocus()
            }
            return .handled
        }
    }

    /// After “·” in meta the kind continues the sentence: lower case in
    /// English (“checkout-v2 · run a command”); German nouns keep theirs.
    static func inMeta(_ s: String) -> String {
        guard Locale.current.language.languageCode == .english, let first = s.first else { return s }
        return first.lowercased() + s.dropFirst()
    }

    private func send(_ e: InboxEntry) {
        let text = reply.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        let running = model.row(for: e.workspace)?.session?.state == SessionState.running
        Task {
            if await model.perform(SulkyMethods.sessionPrompt, SessionPromptParams(session: e.sessionId, text: text, afterTurn: running),
                                   done: String(localized: "replied to \(model.title(of: e.workspace))", comment: "Result line")) != nil {
                reply = ""
                replying = false
            }
        }
    }

    private func open(_ ref: String) {
        model.openWindow?()
        model.view = .inbox
        model.choose(.entry(ref))
    }
}

/// A button title with its single key after it in dim (“Allow Once a”).
struct KeyedLabel: View {
    let title: Text
    let key: String

    var body: some View {
        HStack(spacing: 6) {
            title
            Text(verbatim: key).font(.style(.meta)).opacity(0.6)
        }
    }
}
