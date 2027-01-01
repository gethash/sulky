import Foundation
import SulkyKit
import Testing

/// Board 804 with a daemon on another machine: the generated topic, the URL
/// it makes with the server, the token field, Send Test's line and the QR code.
struct NtfySetupTests {
    @Test func aTopicIs128BitsOfBase32AfterSulky() {
        let zeros = NtfyTopic.generate(random: { Array(repeating: 0, count: $0) })
        #expect(zeros == "sulky-" + String(repeating: "a", count: 26))
        // 16 bytes of 0xFF: 25 characters of ones, the last holding three bits.
        let ones = NtfyTopic.generate(random: { Array(repeating: 0xFF, count: $0) })
        #expect(ones == "sulky-" + String(repeating: "7", count: 25) + "4")
        // A known vector: "foobar" is RFC 4648's "mzxw6ytboi".
        #expect(NtfyTopic.base32(Array("foobar".utf8)) == "mzxw6ytboi")
        // Ask for 16 bytes exactly, once.
        let asked = Box()
        _ = NtfyTopic.generate(random: { n in asked.counts.append(n); return Array(repeating: 7, count: n) })
        #expect(asked.counts == [16])
    }

    @Test func theSystemsTopicsDifferAndKeepToTheAlphabet() {
        let allowed = Set("abcdefghijklmnopqrstuvwxyz234567")
        var seen = Set<String>()
        for _ in 0..<50 {
            let t = NtfyTopic.generate()
            #expect(t.hasPrefix("sulky-") && t.count == 6 + 26)
            #expect(t.dropFirst(6).allSatisfy(allowed.contains))
            seen.insert(t)
        }
        #expect(seen.count == 50)
    }

    @Test func theUrlIsTheServerAndTheTopic() {
        let s = NtfySetup(server: "https://ntfy.sh", topic: "sulky-abc")
        #expect(s.url == "https://ntfy.sh/sulky-abc" && s.host == "ntfy.sh" && s.usesDefaultServer)
        // Typed loosely: no scheme, spaces, a trailing slash.
        #expect(NtfySetup(server: " ntfy.example.com:8080/ ", topic: "t").url == "https://ntfy.example.com:8080/t")
        #expect(NtfySetup(server: "http://10.0.0.2", topic: "t").url == "http://10.0.0.2/t")
        #expect(NtfySetup(server: "https://ntfy.sh", topic: "").url == nil)
        #expect(NtfySetup(server: "", topic: "t").url == nil)
        #expect(NtfySetup(server: "ftp://x", topic: "t").url == nil)
        #expect(NtfySetup(server: "https://u:p@x.example", topic: "t").url == nil)
        #expect(!NtfySetup(server: "https://ntfy.example.com", topic: "t").usesDefaultServer)
    }

    @Test func theDaemonsUrlSplitsIntoServerAndTopic() {
        #expect(NtfySetup(url: "") == NtfySetup(server: "https://ntfy.sh", topic: ""))
        #expect(NtfySetup(url: "https://ntfy.sh/sulky-abc") == NtfySetup(server: "https://ntfy.sh", topic: "sulky-abc"))
        #expect(NtfySetup(url: "http://127.0.0.1:8080/t") == NtfySetup(server: "http://127.0.0.1:8080", topic: "t"))
        // A server under a path keeps it; user info and query values are not carried over.
        #expect(NtfySetup(url: "https://x.example/ntfy/topic?auth=***") == NtfySetup(server: "https://x.example/ntfy", topic: "topic"))
        #expect(NtfySetup(url: "https://***@x.example/topic") == NtfySetup(server: "https://x.example", topic: "topic"))
        #expect(NtfySetup(url: "not a url") == NtfySetup())
        // What the setup writes is what it reads back.
        let s = NtfySetup(server: "https://ntfy.example.com", topic: NtfyTopic.generate())
        #expect(NtfySetup(url: s.url ?? "") == s)
    }

    @Test func onlyAHostWithoutNotificationCenterGetsThePhoneTab() {
        #expect(NtfySetup.phoneHost(remoteHost: "devbox", os: "linux") == "devbox")
        #expect(NtfySetup.phoneHost(remoteHost: "devbox", os: nil) == "devbox")
        #expect(NtfySetup.phoneHost(remoteHost: "devbox", os: "darwin") == nil)
        #expect(NtfySetup.phoneHost(remoteHost: nil, os: "linux") == nil)
        #expect(NtfySetup.phoneHost(remoteHost: "", os: "linux") == nil)
    }

    @Test func theTokenFieldNeverDeletesByAccident() {
        let dots = NtfyToken.dots
        #expect(NtfyToken.shown(isSet: true) == dots && NtfyToken.shown(isSet: false) == "")
        // Untouched: dots, or nothing where nothing is set.
        #expect(NtfyToken.commit(text: dots, isSet: true, submitted: true) == .none)
        #expect(NtfyToken.commit(text: "", isSet: false, submitted: true) == .none)
        // Leaving an emptied field keeps the token; ↩ on it removes.
        #expect(NtfyToken.commit(text: "", isSet: true, submitted: false) == .none)
        #expect(NtfyToken.commit(text: "", isSet: true, submitted: true) == .remove)
        // A typed token is set, trimmed, whether or not one was there.
        #expect(NtfyToken.commit(text: " tk_abc \n", isSet: false, submitted: false) == .set("tk_abc"))
        #expect(NtfyToken.commit(text: "tk_new", isSet: true, submitted: true) == .set("tk_new"))
    }

    @Test func sendTestSaysWhatHappened() {
        func outcome(_ status: String, _ detail: String = "", tokenSet: Bool = false) -> NtfyTestOutcome? {
            NtfyTestOutcome.of(NotifyTestResult(sent: [NotifySend(sender: "macos", status: "sent"), NotifySend(sender: "ntfy", status: status, detail: detail)]),
                               tokenSet: tokenSet)
        }
        #expect(outcome("sent") == .sent)
        #expect(outcome("skipped", "no ntfy_url in [notify]") == .notSet)
        #expect(outcome("failed", "ntfy: HTTP 401") == .answered(status: 401, token: .add))
        #expect(outcome("failed", "ntfy: HTTP 403", tokenSet: true) == .answered(status: 403, token: .check))
        #expect(outcome("failed", "ntfy: HTTP 429") == .answered(status: 429, token: .none))
        #expect(outcome("failed", "Post \"https://ntfy.sh/x\": dial tcp: lookup ntfy.sh: no such host") == .unreachable)
        #expect(outcome("failed", "Post \"https://ntfy.sh/x\": context deadline exceeded") == .unreachable)
        #expect(outcome("failed", "something else") == .failed("something else"))
        // No ntfy sender in the answer.
        #expect(NtfyTestOutcome.of(NotifyTestResult(sent: [NotifySend(sender: "macos", status: "sent")]), tokenSet: false) == nil)
    }

    @Test func theQRCodeIsAMatrixOfModulesWithThreeFinders() throws {
        let m = try #require(QRMatrix.modules(for: "https://ntfy.sh/sulky-k3j9x2m7q1v8b4n6c0d5w2z9ht"))
        let n = m.count
        // A QR code is 21 modules plus 4 per version.
        #expect(n >= 25 && (n - 21) % 4 == 0)
        #expect(m.allSatisfy { $0.count == n })
        // The finder pattern: a dark ring, a light ring, a dark 3×3 centre,
        // in three corners; the fourth (bottom right) has none.
        func finder(_ x0: Int, _ y0: Int) -> Bool {
            for y in 0..<7 {
                for x in 0..<7 {
                    let ring = max(abs(x - 3), abs(y - 3))
                    if m[y0 + y][x0 + x] != (ring != 2) { return false }
                }
            }
            return true
        }
        #expect(finder(0, 0) && finder(n - 7, 0) && finder(0, n - 7))
        #expect(!finder(n - 7, n - 7))
        // The same text, the same code.
        #expect(QRMatrix.modules(for: "https://ntfy.sh/sulky-k3j9x2m7q1v8b4n6c0d5w2z9ht") == m)
        #expect(QRMatrix.modules(for: "") == nil)
    }

    private final class Box: @unchecked Sendable { var counts: [Int] = [] }
}
