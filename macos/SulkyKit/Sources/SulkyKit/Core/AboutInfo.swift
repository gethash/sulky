import Foundation

/// What the About window says (`AboutWindow`), without its
/// words: the view turns these cases into localized text.
public enum AboutInfo {
    /// The repository the links lead to.
    public static let repository = URL(string: "https://github.com/gethash/sulky")!

    /// A development build: the bundle `make app` builds (io.sulky.dev), or
    /// any build without an updater. It shows its commit instead of the
    /// last update check and offers no Check for Updates.
    public static func isDevelopmentBuild(bundleID: String?, updaterEnabled: Bool) -> Bool {
        bundleID != "io.sulky" || !updaterEnabled
    }

    /// Release Notes: the release of this version on GitHub, or the list of
    /// releases for a development build (it has no release of its own).
    public static func releaseNotes(version: String, development: Bool) -> URL {
        let releases = repository.appendingPathComponent("releases")
        guard !development, parse(version) != nil else { return releases }
        return releases.appendingPathComponent("tag").appendingPathComponent("v" + version.trimmingPrefix("v"))
    }

    /// The daemon row.
    public enum Daemon: Equatable, Sendable {
        /// Runs the version the app carries.
        case running(String)
        /// Runs another version: `older` when both are versions and the
        /// daemon's is lower (a restart moves it to the app's).
        case other(daemon: String, app: String, older: Bool)
        /// An external daemon the app only connects to: never restarted
        /// from here, never compared.
        case external(String)
        case notRunning
    }

    /// The daemon row from the daemon's version as `api.version` reports it
    /// (nil while there is no connection) and the helper version the bundle
    /// carries (SulkyVersion, empty in builds that did not set it).
    public static func daemon(reported: String?, bundled: String, external: Bool) -> Daemon {
        guard let reported, !reported.isEmpty else { return .notRunning }
        if external { return .external(reported) }
        if bundled.isEmpty || reported == bundled { return .running(reported) }
        if let d = parse(reported), let a = parse(bundled), d == a, isTagged(reported) == isTagged(bundled) {
            return .running(reported)
        }
        let older: Bool = {
            guard let d = parse(reported), let a = parse(bundled) else { return false }
            return d.lexicographicallyPrecedes(a)
        }()
        return .other(daemon: reported, app: bundled, older: older)
    }

    /// A version as the user reads it: “v0.3.0” → “0.3.0”; a `git describe`
    /// beyond a tag keeps its suffix (“0.3.0-5-g1a2b3c4”), a bare commit
    /// stays as it is.
    public static func display(_ version: String) -> String {
        String(version.trimmingPrefix("v"))
    }

    /// When Sparkle last checked, as the view words it.
    public enum Checked: Equatable, Sendable {
        case never
        /// Today: the view shows the time.
        case today(Date)
        case yesterday
        /// Earlier: the view shows the day.
        case earlier(Date)
    }

    public static func checked(_ date: Date?, now: Date = Date(), calendar: Calendar = .current) -> Checked {
        guard let date else { return .never }
        if calendar.isDate(date, inSameDayAs: now) { return .today(date) }
        if let y = calendar.date(byAdding: .day, value: -1, to: now), calendar.isDate(date, inSameDayAs: y) { return .yesterday }
        return .earlier(date)
    }

    /// x.y.z of “v0.3.0”, “0.3.0”, “v0.3.0-5-gabc-dirty” or “0.3.0-rc1”;
    /// nil for a bare commit (“297a75f-dirty”).
    static func parse(_ v: String) -> [Int]? {
        let core = v.trimmingPrefix("v").prefix { $0 != "-" && $0 != "+" }
        let parts = core.split(separator: ".", omittingEmptySubsequences: false).map { Int($0) }
        guard parts.count == 3, parts.allSatisfy({ $0 != nil }) else { return nil }
        return parts.compactMap { $0 }
    }

    /// Exactly a tag: no `git describe` suffix and not dirty.
    private static func isTagged(_ v: String) -> Bool {
        !v.trimmingPrefix("v").contains("-")
    }
}
