import Foundation
import SulkyKit
import Testing

/// What ssh's stderr means for the reconnect decision, and the last line
/// worth showing.
struct SSHFailureTests {
    /// ssh's host-key-changed banner, verbatim.
    private let hostKeyBanner = """
    @@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@
    @    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @
    @@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@@
    Host key verification failed.
    """

    /// The real ssh output each rule must catch.
    @Test func classifyRealOutputs() {
        #expect(SSHFailure.classify("ssh: Could not resolve hostname devbox: nodename nor servname provided, or not known") == .dns)
        #expect(SSHFailure.classify("ssh: connect to host devbox port 22: Operation timed out") == .timeout)
        #expect(SSHFailure.classify("ssh: connect to host 10.0.0.5 port 22: Connection refused") == .refused)
        #expect(SSHFailure.classify("ssh: connect to host 10.0.0.5 port 22: No route to host") == .unreachable)
        #expect(SSHFailure.classify("kex_exchange_identification: read: Connection reset by peer") == .closed)
        #expect(SSHFailure.classify("Timeout, server devbox not responding.") == .timeout)
        #expect(SSHFailure.classify("berk@devbox: Permission denied (publickey).") == .publicKeyDenied)
        #expect(SSHFailure.classify(hostKeyBanner) == .hostKeyChanged)
        #expect(SSHFailure.classify("Host key verification failed.") == .hostKeyDeclined)
        #expect(SSHFailure.classify("channel 3: open failed: connect failed: open failed") == .daemonNotRunning)
        #expect(SSHFailure.classify("ControlSocket /tmp/sulky-501/cm-ab already exists, disabling multiplexing") == .muxDisabled)
        #expect(SSHFailure.classify("something else entirely") == .unknown)
    }

    @Test func lastLine() {
        #expect(SSHFailure.lastLine(hostKeyBanner) == "Host key verification failed.")
        #expect(SSHFailure.lastLine("Warning: Permanently added 'devbox' (ED25519) to the list of known hosts.\nberk@devbox: Permission denied (publickey).") == "berk@devbox: Permission denied (publickey).")
        #expect(SSHFailure.lastLine("\n\n") == nil)
    }

    /// Only what no retry can fix waits for the person.
    @Test func needsPerson() {
        for f in [SSHFailure.hostKeyChanged, .hostKeyDeclined, .publicKeyDenied, .passphraseNeeded, .pinNeeded, .passwordNeeded] {
            #expect(f.needsPerson, "\(f)")
        }
        for f in [SSHFailure.dns, .timeout, .refused, .unreachable, .closed, .daemonNotRunning, .muxDisabled, .unknown] {
            #expect(!f.needsPerson, "\(f)")
        }
    }
}
