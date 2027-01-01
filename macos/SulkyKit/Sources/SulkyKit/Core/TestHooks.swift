import Foundation

/// The one reader of the app's `SULKY_TEST_*` variables (listed in
/// docs/testing.md, "Test hooks"): stand-ins and shortened waits the UI
/// tests set when they launch the app. A hook counts only in a Debug build
/// (the app passes `#if DEBUG`; the tests build Debug, `make app` Release)
/// driven by a UI test (`SULKY_TEST_NO_NOTIFY=1`), so a stray variable
/// changes nothing in the app a person runs.
///
/// The daemon's rule (`internal/testhook`: only under a throwaway
/// `SULKY_HOME`) does not fit the app: a UI test finds its daemon through
/// the settings suite, not `SULKY_HOME`; an app XCUITest launches carries
/// no XCTest marker; and `HandLaunchdUITests` runs on purpose against the
/// real `~/.sulky`.
public struct TestHooks: Sendable {
    /// The UI tests' marker: no Notification Center, no global hotkey.
    public static let marker = "SULKY_TEST_NO_NOTIFY"

    /// Driven by a UI test in a Debug build; every hook depends on it.
    public let uiTesting: Bool
    private let environment: [String: String]

    public init(environment: [String: String], debugBuild: Bool) {
        uiTesting = debugBuild && environment[Self.marker] == "1"
        self.environment = uiTesting ? environment : [:]
    }

    /// The hook's value; nil when it is unset, empty or not honoured.
    public func value(_ name: String) -> String? {
        guard let v = environment[name], !v.isEmpty else { return nil }
        return v
    }

    /// Whether the hook is set to `1`.
    public func flag(_ name: String) -> Bool {
        value(name) == "1"
    }

    /// The hook as a number of seconds above zero, else nil: the caller
    /// keeps its default then.
    public func seconds(_ name: String) -> TimeInterval? {
        guard let v = value(name), let n = TimeInterval(v), n.isFinite, n > 0 else { return nil }
        return n
    }
}
