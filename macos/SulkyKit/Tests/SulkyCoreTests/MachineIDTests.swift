import Foundation
import SulkyKit
import Testing

/// The app-specific machine id: the exact vectors the Go daemon produces,
/// the whitespace/case/dash normalisation, and the inputs that are not a
/// usable UUID.
struct MachineIDTests {
    /// The three accepted forms all derive the daemon's value byte for byte.
    @Test func derivesTheDaemonValue() {
        #expect(MachineID.appSpecific(raw: "0123456789abcdef0123456789abcdef") == "7b7478213fa3cc62363594a4f87fb682")
        #expect(MachineID.appSpecific(raw: "6F2C1E8A-3B4D-4E5F-9A0B-1C2D3E4F5A6B") == "da0e3f3c9af52871e933043894b11cba")
        #expect(MachineID.appSpecific(raw: " 0123456789ABCDEF0123456789ABCDEF\n") == "7b7478213fa3cc62363594a4f87fb682")
    }

    /// Empty, a placeholder, all zeros and a non-hex string are all nil.
    @Test func rejectsInvalidInput() {
        #expect(MachineID.appSpecific(raw: "") == nil)
        #expect(MachineID.appSpecific(raw: "uninitialized") == nil)
        #expect(MachineID.appSpecific(raw: "00000000000000000000000000000000") == nil)
        #expect(MachineID.appSpecific(raw: "xyz") == nil)
    }
}
