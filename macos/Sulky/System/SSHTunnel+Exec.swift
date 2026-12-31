import Darwin
import Foundation
import SulkyKit

/// What a command on the host answered.
nonisolated struct HostShellResult: Equatable, Sendable {
    var status: Int32
    var out: String
    var err: String

    /// The last non-empty line of stderr, else of stdout: the line a
    /// failure shows, verbatim.
    var lastLine: String {
        for text in [err, out] {
            if let l = text.split(whereSeparator: \.isNewline).last(where: { !$0.trimmingCharacters(in: .whitespaces).isEmpty }) {
                return l.trimmingCharacters(in: .whitespaces)
            }
        }
        return ""
    }
}

/// Runs a command on the host through the app's own control master (board
/// 117): a mux client with the same arguments as every other client
/// (`SSHCommand.clientArguments`: `-F none`, BatchMode, no master of its
/// own), so it never asks the person anything and never dials the host by
/// itself. `input` is a file the command reads as stdin; a cancelled task
/// ends the ssh process.
nonisolated struct SSHExec: Sendable {
    let host: String
    let control: String

    init(host: String, remote: String) {
        self.host = host
        let socket = remote.isEmpty ? SSHCommand.defaultRemoteSocket : remote
        control = SSHCommand.controlPath(uid: getuid(), host: host, remote: socket)
    }

    func run(_ command: String, input: URL? = nil, timeout: TimeInterval = 60) async -> HostShellResult {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: SSHCommand.ssh)
        p.arguments = SSHCommand.clientArguments(control: control, host: host, command: command)
        if let input, let h = try? FileHandle(forReadingFrom: input) {
            p.standardInput = h
        } else {
            p.standardInput = FileHandle.nullDevice
        }
        let out = Pipe(), err = Pipe()
        p.standardOutput = out
        p.standardError = err
        let collected = Collector()
        out.fileHandleForReading.readabilityHandler = { h in collected.add(h.availableData, err: false) }
        err.fileHandleForReading.readabilityHandler = { h in collected.add(h.availableData, err: true) }
        return await withTaskCancellationHandler {
            await withCheckedContinuation { (cont: CheckedContinuation<HostShellResult, Never>) in
                p.terminationHandler = { p in
                    out.fileHandleForReading.readabilityHandler = nil
                    err.fileHandleForReading.readabilityHandler = nil
                    collected.add((try? out.fileHandleForReading.readToEnd()) ?? Data(), err: false)
                    collected.add((try? err.fileHandleForReading.readToEnd()) ?? Data(), err: true)
                    let (o, e) = collected.texts
                    cont.resume(returning: HostShellResult(status: p.terminationStatus, out: o, err: e))
                }
                do {
                    try p.run()
                } catch {
                    cont.resume(returning: HostShellResult(status: -1, out: "", err: error.localizedDescription))
                    return
                }
                try? out.fileHandleForWriting.close()
                try? err.fileHandleForWriting.close()
                Task { [weak p] in
                    try? await Task.sleep(for: .seconds(timeout))
                    if let p, p.isRunning { p.terminate() }
                }
            }
        } onCancel: {
            if p.isRunning { p.terminate() }
        }
    }

    private nonisolated final class Collector: @unchecked Sendable {
        private let lock = NSLock()
        private var out = Data()
        private var err = Data()
        func add(_ d: Data, err isErr: Bool) { lock.withLock { if isErr { err.append(d) } else { out.append(d) } } }
        var texts: (String, String) { lock.withLock { (String(decoding: out, as: UTF8.self), String(decoding: err, as: UTF8.self)) } }
    }
}

extension SSHTunnel {
    /// A client for the connection to `host` and `remote` socket (the
    /// settings'): commands run on the host over the app's control master.
    nonisolated static func exec(host: String, remote: String) -> SSHExec {
        SSHExec(host: host, remote: remote)
    }
}
