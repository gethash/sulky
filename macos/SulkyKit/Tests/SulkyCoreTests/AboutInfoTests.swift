import Foundation
import SulkyKit
import Testing

/// The About window's rules: development builds, the daemon row,
/// the release notes link and the last update check.
struct AboutInfoTests {
    /// Only the release bundle with an updater is a release build.
    @Test func developmentBuild() {
        #expect(!AboutInfo.isDevelopmentBuild(bundleID: "io.sulky", updaterEnabled: true))
        #expect(AboutInfo.isDevelopmentBuild(bundleID: "io.sulky", updaterEnabled: false))
        #expect(AboutInfo.isDevelopmentBuild(bundleID: "io.sulky.dev", updaterEnabled: true))
        #expect(AboutInfo.isDevelopmentBuild(bundleID: nil, updaterEnabled: false))
    }

    /// A release links its own tag, a development build every release.
    @Test func releaseNotes() {
        #expect(AboutInfo.releaseNotes(version: "0.3.0", development: false).absoluteString == "https://github.com/gethash/sulky/releases/tag/v0.3.0")
        #expect(AboutInfo.releaseNotes(version: "v0.3.0", development: false).absoluteString == "https://github.com/gethash/sulky/releases/tag/v0.3.0")
        #expect(AboutInfo.releaseNotes(version: "0.3.0", development: true).absoluteString == "https://github.com/gethash/sulky/releases")
        #expect(AboutInfo.releaseNotes(version: "0.1", development: false).absoluteString == "https://github.com/gethash/sulky/releases")
    }

    /// The same version, another one (older only when both are versions and
    /// the daemon's is lower), external, or none.
    @Test func daemonRow() {
        typealias D = AboutInfo.Daemon
        #expect(AboutInfo.daemon(reported: "v0.3.0", bundled: "v0.3.0", external: false) == D.running("v0.3.0"))
        #expect(AboutInfo.daemon(reported: "297a75f-dirty", bundled: "297a75f-dirty", external: false) == D.running("297a75f-dirty"))
        #expect(AboutInfo.daemon(reported: "0.3.0", bundled: "v0.3.0", external: false) == D.running("0.3.0"))
        #expect(AboutInfo.daemon(reported: "v0.2.9", bundled: "v0.3.0", external: false) == D.other(daemon: "v0.2.9", app: "v0.3.0", older: true))
        #expect(AboutInfo.daemon(reported: "v0.10.0", bundled: "v0.9.0", external: false) == D.other(daemon: "v0.10.0", app: "v0.9.0", older: false))
        #expect(AboutInfo.daemon(reported: "v0.3.0-2-gabc", bundled: "v0.3.0", external: false) == D.other(daemon: "v0.3.0-2-gabc", app: "v0.3.0", older: false))
        #expect(AboutInfo.daemon(reported: "1a2b3c4", bundled: "297a75f-dirty", external: false) == D.other(daemon: "1a2b3c4", app: "297a75f-dirty", older: false))
        #expect(AboutInfo.daemon(reported: "v0.2.9", bundled: "v0.3.0", external: true) == D.external("v0.2.9"))
        #expect(AboutInfo.daemon(reported: "v0.3.0", bundled: "", external: false) == D.running("v0.3.0"))
        #expect(AboutInfo.daemon(reported: nil, bundled: "v0.3.0", external: false) == D.notRunning)
        #expect(AboutInfo.daemon(reported: "", bundled: "v0.3.0", external: true) == D.notRunning)
    }

    @Test func display() {
        #expect(AboutInfo.display("v0.3.0") == "0.3.0")
        #expect(AboutInfo.display("v0.3.0-5-g1a2b3c4") == "0.3.0-5-g1a2b3c4")
        #expect(AboutInfo.display("297a75f-dirty") == "297a75f-dirty")
    }

    /// Today shows the time, yesterday says so, earlier the day.
    @Test func checked() {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = TimeZone(identifier: "Europe/Berlin")!
        let now = cal.date(from: DateComponents(year: 2026, month: 12, day: 10, hour: 15))!
        let morning = cal.date(from: DateComponents(year: 2026, month: 12, day: 10, hour: 0, minute: 5))!
        let lateYesterday = cal.date(from: DateComponents(year: 2026, month: 12, day: 9, hour: 23, minute: 50))!
        let earlier = cal.date(from: DateComponents(year: 2026, month: 12, day: 3, hour: 9))!
        #expect(AboutInfo.checked(nil, now: now, calendar: cal) == .never)
        #expect(AboutInfo.checked(morning, now: now, calendar: cal) == .today(morning))
        #expect(AboutInfo.checked(lateYesterday, now: now, calendar: cal) == .yesterday)
        #expect(AboutInfo.checked(earlier, now: now, calendar: cal) == .earlier(earlier))
    }
}
