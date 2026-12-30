import Foundation
import SulkyKit
import Testing

/// The "are the daemon's files on this Mac" rule: every branch of
/// filesAreLocal and the "on <host>" label's nil-while-unknown case.
struct RemoteRuleTests {
    /// Bundled daemon, equal ids, different ids, empty ids with no hosts,
    /// an older daemon matched by short host name, different hosts, and
    /// everything unknown.
    @Test func filesAreLocalCoversEveryBranch() {
        // Bundled (the app's own daemon) is always local.
        #expect(RemoteRule.filesAreLocal(external: false, daemonMachineID: nil, localMachineID: nil, daemonHost: nil, localHost: nil))

        // Equal machine ids are local.
        #expect(RemoteRule.filesAreLocal(external: true, daemonMachineID: "abc", localMachineID: "abc", daemonHost: nil, localHost: nil))

        // Different machine ids are remote.
        #expect(!RemoteRule.filesAreLocal(external: true, daemonMachineID: "abc", localMachineID: "def", daemonHost: nil, localHost: nil))

        // Empty ids on both sides with no hosts: unknown, so remote.
        #expect(!RemoteRule.filesAreLocal(external: true, daemonMachineID: "", localMachineID: "", daemonHost: nil, localHost: nil))

        // An older daemon (no id) matched by short host name.
        #expect(RemoteRule.filesAreLocal(external: true, daemonMachineID: nil, localMachineID: nil, daemonHost: "devbox.local", localHost: "DEVBOX"))

        // Different short host names are remote.
        #expect(!RemoteRule.filesAreLocal(external: true, daemonMachineID: nil, localMachineID: nil, daemonHost: "devbox.local", localHost: "otherbox"))

        // Everything unknown while external is remote.
        #expect(!RemoteRule.filesAreLocal(external: true, daemonMachineID: nil, localMachineID: nil, daemonHost: nil, localHost: nil))
    }

    /// No "on <host>" label while the daemon host is unknown.
    @Test func remoteHostNilWhileHostUnknown() {
        #expect(RemoteRule.remoteHost(external: true, daemonMachineID: nil, localMachineID: nil, daemonHost: nil, localHost: nil) == nil)
    }
}
