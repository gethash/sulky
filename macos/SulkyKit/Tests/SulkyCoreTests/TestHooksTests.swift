import Foundation
import SulkyKit
import Testing

/// The app's `SULKY_TEST_*` hooks count only in a Debug build driven by a
/// UI test (`SULKY_TEST_NO_NOTIFY=1`).
struct TestHooksTests {
    private let uiTest = ["SULKY_TEST_NO_NOTIFY": "1", "SULKY_TEST_SOCKET": "/tmp/skk/run/sulky.sock"]

    @Test func aReleaseBuildIgnoresEveryHook() {
        let h = TestHooks(environment: uiTest.merging(["SULKY_TEST_SYSTEM": "1", "SULKY_TEST_DIGEST_TICK": "1"]) { $1 }, debugBuild: false)
        #expect(!h.uiTesting)
        #expect(h.value("SULKY_TEST_SOCKET") == nil)
        #expect(!h.flag("SULKY_TEST_SYSTEM"))
        #expect(h.seconds("SULKY_TEST_DIGEST_TICK") == nil)
    }

    @Test func withoutTheMarkerNothingCounts() {
        for marker in [nil, "0", "", "yes"] {
            var env = uiTest
            env["SULKY_TEST_NO_NOTIFY"] = marker
            let h = TestHooks(environment: env, debugBuild: true)
            #expect(!h.uiTesting, "marker \(marker ?? "unset")")
            #expect(h.value("SULKY_TEST_SOCKET") == nil, "marker \(marker ?? "unset")")
        }
    }

    @Test func aDebugBuildDrivenByAUITestReadsTheHooks() {
        let h = TestHooks(environment: uiTest, debugBuild: true)
        #expect(h.uiTesting)
        #expect(h.value("SULKY_TEST_SOCKET") == "/tmp/skk/run/sulky.sock")
        #expect(h.value("SULKY_TEST_KNOWN_HOSTS") == nil)
    }

    @Test func anEmptyValueCountsAsUnset() {
        let h = TestHooks(environment: uiTest.merging(["SULKY_TEST_DEFAULTS": ""]) { $1 }, debugBuild: true)
        #expect(h.value("SULKY_TEST_DEFAULTS") == nil)
    }

    @Test func aFlagIsOnlyOne() {
        for (v, on) in [("1", true), ("0", false), ("true", false), ("", false)] {
            let h = TestHooks(environment: uiTest.merging(["SULKY_TEST_SYSTEM": v]) { $1 }, debugBuild: true)
            #expect(h.flag("SULKY_TEST_SYSTEM") == on, "value \(v)")
        }
    }

    @Test func secondsArePositiveNumbers() {
        for (v, want) in [("6", 6.0), ("0.5", 0.5), ("0", nil), ("-1", nil), ("x", nil), ("inf", nil), ("", nil)] as [(String, TimeInterval?)] {
            let h = TestHooks(environment: uiTest.merging(["SULKY_TEST_AWAY_AFTER": v]) { $1 }, debugBuild: true)
            #expect(h.seconds("SULKY_TEST_AWAY_AFTER") == want, "value \(v)")
        }
    }
}
