import Foundation

/// The socket forward to an external daemon on another machine:
/// `ssh -N -L <local socket>:<remote socket> <host>`, and the app connects
/// to the local end. ssh runs with BatchMode, so it never asks for a
/// password: keys or an agent must be set up. A forward that ends is
/// started again while the setting stays.
@MainActor final class SSHTunnel {
    private var process: Process?
    private var host = ""
    private var remote = ""
    private var wanted = false
    private(set) var lastError: String?

    /// Where the local end lives: short, because macOS limits socket paths
    /// to 104 bytes.
    nonisolated static func localSocket(host: String) -> String {
        let safe = host.map { $0.isLetter || $0.isNumber || $0 == "." || $0 == "-" ? String($0) : "_" }.joined()
        return "/tmp/sulky-\(getuid())-\(safe.prefix(40)).sock"
    }

    var isRunning: Bool { process?.isRunning == true }

    /// Starts the forward unless it already runs to the same place. Returns
    /// an error in words, or nil once the local socket exists.
    func ensure(host: String, remote: String) async -> String? {
        wanted = true
        if isRunning, self.host == host, self.remote == remote { return nil }
        stopProcess()
        self.host = host
        self.remote = remote
        let resolved: String
        if remote.hasPrefix("~/") {
            // The remote end opens the path without a shell: ask for $HOME.
            let out = await Task.detached {
                DaemonService.run("/usr/bin/ssh", ["-o", "BatchMode=yes", "-o", "ConnectTimeout=10", host, "printf %s \"$HOME\""], timeout: 20)
            }.value
            guard out.status == 0, !out.output.isEmpty else {
                return fail(String(localized: "ssh to \(host) failed: \(Self.firstLine(out.output))", comment: "SSH tunnel"))
            }
            resolved = out.output.trimmingCharacters(in: .whitespacesAndNewlines) + "/" + remote.dropFirst(2)
        } else {
            resolved = remote
        }
        let local = Self.localSocket(host: host)
        try? FileManager.default.removeItem(atPath: local)
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/ssh")
        p.arguments = ["-N", "-o", "BatchMode=yes", "-o", "ExitOnForwardFailure=yes", "-o", "ServerAliveInterval=30",
                       "-o", "StreamLocalBindUnlink=yes", "-L", "\(local):\(resolved)", host]
        let err = Pipe()
        p.standardError = err
        p.standardOutput = FileHandle.nullDevice
        p.terminationHandler = { [weak self] _ in
            Task { @MainActor in self?.ended(p) }
        }
        do {
            try p.run()
        } catch {
            return fail(error.localizedDescription)
        }
        process = p
        for _ in 0..<40 {
            if FileManager.default.fileExists(atPath: local) {
                lastError = nil
                return nil
            }
            if !p.isRunning { break }
            try? await Task.sleep(for: .milliseconds(150))
        }
        let text = String(data: err.fileHandleForReading.availableData, encoding: .utf8) ?? ""
        stopProcess()
        return fail(String(localized: "ssh -L to \(host) did not come up: \(Self.firstLine(text))", comment: "SSH tunnel"))
    }

    /// Ends the forward for good (the setting changed).
    func stop() {
        wanted = false
        stopProcess()
    }

    private func stopProcess() {
        if let process, process.isRunning { process.terminate() }
        process = nil
    }

    private func ended(_ p: Process) {
        guard p === process else { return }
        process = nil
        guard wanted else { return }
        let host = self.host, remote = self.remote
        Task {
            try? await Task.sleep(for: .seconds(3))
            guard wanted, self.process == nil else { return }
            _ = await ensure(host: host, remote: remote)
        }
    }

    private func fail(_ message: String) -> String {
        lastError = message
        return message
    }

    private static func firstLine(_ s: String) -> String {
        let line = s.split(separator: "\n").first.map(String.init) ?? ""
        return line.isEmpty ? String(localized: "no answer", comment: "SSH tunnel") : line
    }
}
