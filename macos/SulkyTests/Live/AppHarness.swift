import AppKit
import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The app's models against a real daemon built from this repo, in a
/// throwaway SULKY_HOME with the fake agent (DaemonFixture): what the
/// window shows has to follow the daemon without a reload. Settings live in
/// a MemoryStore, so the installed app's settings stay untouched and
/// nothing lands in ~/Library/Preferences.
///
/// The daemon's log is attached to a failure; the model, the client and
/// the daemon are stopped either way.
func withApp(_ options: DaemonFixture.Options = DaemonFixture.Options(),
             settings configure: (AppSettings) -> Void = { _ in },
             notifier: Notifier? = nil,
             _ body: (DaemonFixture, AppModel, SulkyClient) async throws -> Void) async throws {
    let d = try DaemonFixture()
    try await d.start(options)
    let settings = AppSettings(store: MemoryStore())
    settings.useExternalDaemon = true
    settings.externalSocketPath = d.socket
    configure(settings)
    let model = AppModel(settings: settings, notifier: notifier ?? Notifier(center: RecordingCenter()))
    let api = SulkyClient(socketPath: d.socket)
    do {
        model.connect()
        try await waitUntil("connected") { model.isOnline && model.status != nil }
        try await body(d, model, api)
    } catch {
        Issue.record("\(error)\n--- daemon log ---\n\(d.daemonLog.suffix(3000))")
    }
    model.disconnect()
    NSApp?.dockTile.badgeLabel = nil
    await api.close()
    let left = await d.stop()
    #expect(left.isEmpty, "processes left behind: \(left)")
}

/// Polls ok every 50 ms on the main actor until it holds or the timeout
/// passes (the daemon's settle time is 1.5 s unless a test sets
/// SULKY_TEST_NOTIFY_SETTLE, the feed batches 150 ms).
func waitUntil(_ what: String, timeout: Double = 10, _ ok: () async throws -> Bool) async throws {
    let deadline = AwakeDeadline(seconds: timeout)
    while !deadline.passed {
        if (try? await ok()) == true { return }
        try await Task.sleep(for: .milliseconds(50))
    }
    throw FixtureError("timed out waiting for: \(what)")
}

/// Starts a session in a workspace of the daemon (created when needed)
/// and returns its id.
@discardableResult
func startSession(_ api: SulkyClient, workspace ref: String, prompt: String, create: Bool = true) async throws -> String {
    if create, ref.contains("/") {
        let parts = ref.split(separator: "/", maxSplits: 1).map(String.init)
        _ = try await api.call(SulkyMethods.workspaceCreate, WorkspaceCreateParams(project: parts[0], name: parts[1]))
    }
    let s = try await api.call(SulkyMethods.sessionStart, SessionStartParams(workspace: ref, prompt: prompt))
    return s.id
}

/// Gives a workspace a title of the person's (`workspace.rename`), which
/// the agent's title never replaces: the fake agent calls every session
/// “Fake session”, so a test that tells titles from short names sets its
/// own.
func retitle(_ api: SulkyClient, _ model: AppModel, _ ref: String, _ title: String) async throws {
    _ = try await api.call(SulkyMethods.workspaceRename, WorkspaceRenameParams(workspace: ref, title: title))
    try await waitUntil("\(ref) titled \(title)") { model.row(ref)?.workspace.title == title }
}

extension AppModel {
    /// The board row of a workspace, as the model holds it now.
    func row(_ ref: String) -> BoardRow? { status?.rows.first { $0.ref == ref } }

    /// The inbox entry of a workspace, if it needs you.
    func entry(_ ref: String) -> InboxEntry? { inbox.first { $0.workspace == ref } }
}
