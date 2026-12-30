import Foundation
import IOKit
import SulkyKit

/// This Mac's app-specific machine id (`MachineID.appSpecific` of its
/// IOPlatformUUID), the value a daemon on this Mac reports as `machine_id`:
/// equal ids say the daemon's files are this Mac's (`RemoteRule`).
enum LocalMachine {
    /// Read once per process; nil when the registry has no usable UUID. A
    /// UI test names another Mac (`SULKY_TEST_LOCAL_MACHINE_ID`), so that a
    /// daemon behind an SSH forward to this one counts as remote.
    static let id: String? = {
        if AppRuntime.isUITesting, let fake = ProcessInfo.processInfo.environment["SULKY_TEST_LOCAL_MACHINE_ID"], !fake.isEmpty {
            return fake
        }
        let service = IOServiceGetMatchingService(kIOMainPortDefault, IOServiceMatching("IOPlatformExpertDevice"))
        guard service != 0 else { return nil }
        defer { IOObjectRelease(service) }
        guard let raw = IORegistryEntryCreateCFProperty(service, "IOPlatformUUID" as CFString, kCFAllocatorDefault, 0)?
            .takeRetainedValue() as? String else { return nil }
        return MachineID.appSpecific(raw: raw)
    }()
}
