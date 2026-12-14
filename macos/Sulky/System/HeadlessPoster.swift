import Foundation
import SulkyKit
import UserNotifications

/// The process's entry: the app, or – with `--post-notification` – the
/// headless poster the daemon runs while the app is closed.
@main
enum SulkyMain {
    static func main() {
        if CommandLine.arguments.dropFirst().contains(HeadlessPoster.flag) {
            HeadlessPoster.run()
        }
        SulkyApp.main()
    }
}

/// Posts one notification for the daemon while the app is closed, so it
/// shows as sulky (the bundle's identity) instead of the Script Editor that
/// `osascript` posts as. The daemon runs the app's executable directly with
/// `--post-notification` and the `Notification` as JSON on stdin; no
/// window, no menu bar item, no connection to the daemon.
///
/// Plain, without buttons: a click launches the app through LaunchServices,
/// whose `Notifier` opens the workspace. The identifier is the app's own,
/// so the app's later notification for the same session replaces it.
///
/// The exit status tells the daemon what happened.
enum HeadlessPoster {
    static let flag = "--post-notification"

    enum Exit: Int32 {
        case posted = 0
        case failed = 1
        case badInput = 2
        /// macOS has not asked yet (the app asks in first-run setup): the
        /// daemon posts through osascript, as before the first answer.
        case notAsked = 3
        /// Off for sulky in macOS: a no is a no, nothing goes out.
        case denied = 4
    }

    /// Reads, posts and exits; never returns.
    static func run() -> Never {
        let data = FileHandle.standardInput.readDataToEndOfFile()
        guard let n = try? JSONDecoder().decode(SulkyKit.Notification.self, from: data) else {
            fail(.badInput, "no notification on stdin")
        }
        // Notification Center answers on its own queues; a hung answer
        // must not keep the daemon's sender waiting.
        DispatchQueue.main.asyncAfter(deadline: .now() + 5) { fail(.failed, "Notification Center did not answer") }
        Task { @MainActor in
            let center = center()
            switch await center.authorizationStatus() {
            case .notDetermined: exit(Exit.notAsked.rawValue)
            case .denied: exit(Exit.denied.rawValue)
            default: break
            }
            let settings = AppSettings(store: AppRuntime.store)
            let request = Notifier.request(for: n, name: shortName(n.workspace), settings: settings, category: "")
            do {
                try await center.add(request)
            } catch {
                fail(.failed, error.localizedDescription)
            }
            exit(Exit.posted.rawValue)
        }
        dispatchMain()
    }

    /// Notification Center, or a file of JSON lines when a test names one
    /// (`SULKY_TEST_NOTIFY_FILE`, as in `Notifier`).
    private static func center() -> NotificationCenterLike {
        if let file = ProcessInfo.processInfo.environment["SULKY_TEST_NOTIFY_FILE"], !file.isEmpty {
            return FileNotificationCenter(path: file)
        }
        return SystemNotificationCenter()
    }

    private static func fail(_ code: Exit, _ why: String) -> Never {
        FileHandle.standardError.write(Data("sulky: \(why)\n".utf8))
        exit(code.rawValue)
    }
}
