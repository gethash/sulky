import SwiftUI

/// What a pane says when there is nothing to show: calm, in words, without
/// illustrations. The title in `display`, the sentence in `dim`, at most two
/// buttons, a raw error in SF Mono under them.
struct EmptyState: View {
    var title: LocalizedStringResource? = nil
    var message: String
    var detail: String? = nil
    var actions: [CardAction] = []

    var body: some View {
        VStack(spacing: Space.s3) {
            if let title { Text(title).font(.style(.display)).foregroundStyle(Palette.ink) }
            Text(verbatim: message).foregroundStyle(Palette.dim).multilineTextAlignment(.center)
            if !actions.isEmpty {
                HStack(spacing: Space.s2) {
                    ForEach(actions) { a in
                        if a.role == .primary {
                            Button(action: a.perform) { Text(a.title) }.buttonStyle(.borderedProminent)
                                .accessibilityIdentifier(a.identifier)
                        } else {
                            Button(action: a.perform) { Text(a.title) }.buttonStyle(.bordered)
                                .accessibilityIdentifier(a.identifier)
                        }
                    }
                }
                .controlSize(.large)
                .padding(.top, Space.s1)
            }
            if let detail {
                Text(verbatim: detail).font(.style(.code)).foregroundStyle(Palette.dim).textSelection(.enabled).multilineTextAlignment(.center)
            }
        }
        .font(.style(.body))
        .frame(maxWidth: 480)
        .padding(Space.s6)
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityElement(children: .contain)
    }
}

extension EmptyState {
    static func noProjects(add: @escaping () -> Void) -> EmptyState {
        EmptyState(title: LocalizedStringResource("No projects yet", comment: "Empty state"),
                   message: String(localized: "A project is one or more repos the agents work in.", comment: "Empty state"),
                   actions: [CardAction(title: LocalizedStringResource("Add Project…", comment: "Empty state"), role: .primary, perform: add)])
    }

    static func offline(error: String, restart: (() -> Void)?) -> EmptyState {
        EmptyState(title: LocalizedStringResource("Daemon not reachable", comment: "Empty state"),
                   message: String(localized: "retrying every 2s – your agents keep running in their shims", comment: "Empty state"),
                   detail: error,
                   actions: restart.map { [CardAction(title: LocalizedStringResource("Restart Daemon", comment: "Empty state"), role: .primary, perform: $0)] } ?? [])
    }

    /// The daemon speaks another API version.
    static func mismatch(daemon: Int, app: Int, external: Bool, restart: @escaping () -> Void,
                         openSettings: @escaping () -> Void = {}, takeOver: @escaping () -> Void = {}) -> EmptyState {
        let older = daemon < app
        let actions: [CardAction]
        if older && external {
            // The bundled daemon is newer – take over, or update yours.
            actions = [CardAction(title: LocalizedStringResource("Open Settings", comment: "Empty state"), perform: openSettings),
                       CardAction(title: LocalizedStringResource("Take Over", comment: "Empty state"), role: .primary, perform: takeOver)]
        } else if older {
            actions = [CardAction(title: LocalizedStringResource("Restart Daemon", comment: "Empty state"), role: .primary, perform: restart)]
        } else {
            actions = []
        }
        return EmptyState(title: older ? LocalizedStringResource("Daemon too old", comment: "Empty state") : LocalizedStringResource("Daemon too new", comment: "Empty state"),
                          message: older
                            ? (external ? String(localized: "the daemon speaks API \(daemon), this app needs \(app) – the bundled daemon is newer: Take Over, or update the one you run", comment: "Empty state")
                                        : String(localized: "the daemon speaks API \(daemon), this app needs \(app) – restart it to run the bundled one", comment: "Empty state"))
                            : String(localized: "the daemon speaks API \(daemon), this app needs \(app) – update the app", comment: "Empty state"),
                          actions: actions)
    }

    /// A daemon on another machine speaks another API (board 113): never
    /// Take Over, which would leave its agents behind. Update sulky on
    /// <host>… opens the host setup sheet in update mode (board 117); Copy
    /// Update Steps is the same by hand. `version` is the daemon's sulky
    /// once asked.
    static func remoteMismatch(daemon: Int, app: Int, host: String, version: String?, openSettings: @escaping () -> Void,
                               update: @escaping () -> Void = {}, copySteps: @escaping () -> Void, reconnect: @escaping () -> Void) -> EmptyState {
        let older = daemon < app
        let who = version.map { String(localized: "sulky \($0) on \(host)", comment: "Remote mismatch: the daemon, e.g. “sulky 0.4.0 on devbox”") }
            ?? String(localized: "The daemon on \(host)", comment: "Remote mismatch: the daemon while its version is unknown")
        var actions: [CardAction] = []
        if older {
            actions.append(CardAction(title: LocalizedStringResource("Update sulky on \(host)…", comment: "Empty state: remote mismatch, opens the host setup sheet"), role: .primary, identifier: "remote.update", perform: update))
        }
        actions.append(CardAction(title: LocalizedStringResource("Open Settings", comment: "Empty state"), perform: openSettings))
        if older {
            actions.append(CardAction(title: LocalizedStringResource("Copy Update Steps", comment: "Empty state: remote mismatch"), identifier: "remote.copyUpdateSteps", perform: copySteps))
        }
        actions.append(CardAction(title: LocalizedStringResource("Reconnect", comment: "Empty state: remote mismatch"), role: older ? .normal : .primary, identifier: "remote.reconnect", perform: reconnect))
        return EmptyState(title: older ? LocalizedStringResource("The daemon on \(host) is too old", comment: "Empty state: remote mismatch")
                                       : LocalizedStringResource("The daemon on \(host) is too new", comment: "Empty state: remote mismatch"),
                          message: older
                            ? String(localized: "\(who) speaks API \(daemon), this app needs \(app). Update it there – your agents keep running while you do.", comment: "Empty state: remote mismatch; the first part is e.g. “sulky 0.4.0 on devbox”")
                            : String(localized: "\(who) speaks API \(daemon), this app needs \(app). Update the app – your agents keep running on \(host).", comment: "Empty state: remote mismatch; the first part is e.g. “sulky 0.6.0 on devbox”"),
                          actions: actions)
    }

    /// ssh to the host works but nothing answers on the daemon's socket
    /// (board 113): sulky is not installed there or not started. Set up
    /// <host>… opens the host setup sheet from step 1 (board 117).
    static func remoteNoDaemon(host: String, socket: String, setUp: @escaping () -> Void,
                               openSettings: @escaping () -> Void, reconnect: @escaping () -> Void) -> EmptyState {
        EmptyState(title: LocalizedStringResource("No sulky is running on \(host)", comment: "Empty state: remote, no daemon"),
                   message: String(localized: "ssh works, but nothing answers on \(socket). sulky is not installed there, or not started.", comment: "Empty state: remote, no daemon"),
                   actions: [CardAction(title: LocalizedStringResource("Set up \(host)…", comment: "Empty state: remote, no daemon; opens the host setup sheet"), role: .primary, identifier: "remote.setup", perform: setUp),
                             CardAction(title: LocalizedStringResource("Open Settings", comment: "Empty state"), perform: openSettings),
                             CardAction(title: LocalizedStringResource("Reconnect", comment: "Empty state: remote, no daemon"), identifier: "remote.reconnect", perform: reconnect)])
    }

    static func noSelection() -> EmptyState {
        EmptyState(message: String(localized: "Select something in the inbox – n jumps to the next one that needs you", comment: "Empty state"))
    }
}
