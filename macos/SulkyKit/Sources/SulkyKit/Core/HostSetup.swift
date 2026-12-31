import CryptoKit
import Foundation

/// Setting up and updating sulky on a Linux host from the app (board 117,
/// #70 phase 6): what the host has, which steps it needs, which release
/// asset fits, whether the download is the release's, and the shell lines
/// that run on the host. Nothing here runs anything; the app's runner does.
///
/// The decisions the plan keeps: the binary lands in `~/.local/bin/sulky`
/// by a rename, without sudo; the one step that needs sudo (linger) is a
/// command to copy, never run; nothing of the app's own ssh agent goes
/// there.
public enum HostSetupPlan {
    /// The steps of the sheet's rail, in order.
    public enum Step: Int, CaseIterable, Sendable, Comparable {
        case check, download, copy, install, linger
        public static func < (a: Step, b: Step) -> Bool { a.rawValue < b.rawValue }
    }

    /// How the sheet was opened: from "Set up devbox…" or from "Update
    /// sulky on devbox…". The check decides the title that stays.
    public enum Entry: Sendable, Equatable {
        case setup, update
    }

    /// systemd's linger for the host user, as `loginctl` says.
    public enum Linger: Sendable, Equatable {
        case on, off, unknown
    }

    /// What the check found on the host.
    public struct Facts: Sendable, Equatable {
        /// `uname -s`, e.g. "Linux".
        public var os = ""
        /// `uname -m`, e.g. "aarch64".
        public var machine = ""
        /// `command -v sulky` in a non-login ssh command; nil when none.
        public var onPath: String?
        /// What `sulky --version` said for the binary the app installs to
        /// (or the one it remembers); nil when it is not there or does not run.
        public var binaryVersion: String?
        public var user = ""
        public var home = ""
        /// Whether `~/.local/bin` is on the PATH of a non-login ssh command,
        /// which only the person's own `ssh host sulky …` needs.
        public var localBinOnPath = false
        public var linger = Linger.unknown

        public init() {}

        public var isLinux: Bool { os == "Linux" }

        /// "amd64" or "arm64"; nil for an architecture the releases do not carry.
        public var arch: String? {
            switch machine {
            case "x86_64", "amd64": "amd64"
            case "aarch64", "arm64": "arm64"
            default: nil
            }
        }

        /// "Linux arm64": the check's note on the rail.
        public var platform: String { (isLinux ? "Linux" : os) + " " + (arch ?? machine) }
    }

    /// What the sheet will do for a host.
    public enum Outcome: Sendable, Equatable {
        /// sulky is not there: all steps.
        case install
        /// A binary of another version is there: all steps.
        case update
        /// The binary is the release already, the daemon is not on it:
        /// no download, no copy.
        case restart
        /// Nothing to do.
        case current
        /// This app is a development build: no release to fetch.
        case noRelease
        /// The host is not Linux.
        case notLinux(os: String)
        /// A Linux architecture the releases do not carry.
        case unsupportedArch(machine: String)
    }

    /// The decision for one host.
    public struct Plan: Sendable, Equatable {
        public var outcome: Outcome
        /// The release tag ("v0.9.0"); nil for a development build.
        public var tag: String?
        public var arch: String?
        /// The version the host has, as "0.4.0"; nil when none.
        public var installed: String?

        public init(outcome: Outcome, tag: String?, arch: String?, installed: String?) {
            self.outcome = outcome
            self.tag = tag
            self.arch = arch
            self.installed = installed
        }

        /// Whether `step` runs. The check always did; linger is a step
        /// only while it is off.
        public func runs(_ step: Step, linger: Linger) -> Bool {
            switch outcome {
            case .install, .update:
                return step != .linger || linger == .off
            case .restart:
                return step == .check || step == .install || (step == .linger && linger == .off)
            case .current, .noRelease, .notLinux, .unsupportedArch:
                return step == .check
            }
        }
    }

    // MARK: The check

    /// Where the app installs sulky on a host with home `home`.
    public static func binaryPath(home: String) -> String { home + "/.local/bin/sulky" }

    /// The shell lines of step 1, as one remote command. `binary` is the
    /// absolute path the app remembers from an earlier setup, else the
    /// default `~/.local/bin/sulky`. The output is `key=value` lines
    /// (`parse`); it is wrapped in `sh -c` so the person's login shell
    /// (fish too) only sees one quoted word.
    public static func checkCommand(binary: String? = nil) -> String {
        let b = binary.map { ShellWords.quote($0) } ?? #""$HOME/.local/bin/sulky""#
        let script = """
        b=\(b)
        echo "uname=$(uname -sm)"
        echo "user=$(id -un)"
        echo "home=$HOME"
        echo "path=$(command -v sulky)"
        if [ -x "$b" ]; then echo "bin=$("$b" --version 2>/dev/null | head -n 1)"; else echo "bin="; fi
        echo "linger=$(loginctl show-user "$(id -un)" -p Linger --value 2>/dev/null)"
        case ":$PATH:" in *":$HOME/.local/bin:"*) echo "onpath=yes";; *) echo "onpath=no";; esac
        """
        return "sh -c " + ShellWords.quote(script)
    }

    /// Reads the check's output. Unknown lines are ignored.
    public static func parse(check output: String) -> Facts {
        var f = Facts()
        for line in output.split(separator: "\n", omittingEmptySubsequences: true) {
            guard let eq = line.firstIndex(of: "=") else { continue }
            let key = line[..<eq]
            let value = line[line.index(after: eq)...].trimmingCharacters(in: .whitespacesAndNewlines)
            switch key {
            case "uname":
                let parts = value.split(separator: " ", maxSplits: 1).map(String.init)
                f.os = parts.first ?? ""
                f.machine = parts.count > 1 ? parts[1] : ""
            case "user": f.user = value
            case "home": f.home = value
            case "path": f.onPath = value.isEmpty ? nil : value
            case "bin": f.binaryVersion = binaryVersion(value)
            case "linger": f.linger = value == "yes" ? .on : value == "no" ? .off : .unknown
            case "onpath": f.localBinOnPath = value == "yes"
            default: break
            }
        }
        return f
    }

    /// The version in `sulky --version`'s line ("sulky version v0.3.0",
    /// "sulky version dev", "…version v0.3.0-4-gabc1234-dirty"), without a
    /// leading "v"; nil for no line.
    public static func binaryVersion(_ line: String) -> String? {
        let t = line.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !t.isEmpty, let last = t.split(separator: " ").last else { return nil }
        let v = String(last)
        return v.hasPrefix("v") && v.count > 1 && v.dropFirst().first?.isNumber == true ? String(v.dropFirst()) : v
    }

    /// The plan for a host: `appVersion` is this app's sulky (git describe);
    /// `daemonMatches` says the daemon the app reaches on the host already
    /// speaks this app's API (then a binary of this release needs nothing).
    public static func plan(facts: Facts, appVersion: String, daemonMatches: Bool) -> Plan {
        let tag = UpdateSteps.release(appVersion)
        var p = Plan(outcome: .install, tag: tag, arch: facts.arch, installed: facts.binaryVersion)
        if !facts.isLinux {
            p.outcome = .notLinux(os: facts.os.isEmpty ? "?" : facts.os)
        } else if facts.arch == nil {
            p.outcome = .unsupportedArch(machine: facts.machine)
        } else if tag == nil {
            p.outcome = .noRelease
        } else if let have = facts.binaryVersion {
            if have == String(tag!.dropFirst()) {
                p.outcome = daemonMatches ? .current : .restart
            } else {
                p.outcome = .update
            }
        }
        return p
    }

    /// Whether the app's sulky is a development build: no release to fetch.
    public static func isDevelopment(_ appVersion: String) -> Bool { UpdateSteps.release(appVersion) == nil }

    // MARK: The release

    /// The release's Linux archive for an architecture: what `make dist`
    /// writes and the release carries (`sulky-v0.9.0-linux-arm64.tar.gz`).
    public static func assetName(tag: String, arch: String) -> String { "sulky-\(tag)-linux-\(arch).tar.gz" }

    /// The file inside the archive: the static binary.
    public static func memberPath(tag: String, arch: String) -> String { "sulky-\(tag)-linux-\(arch)/sulky" }

    /// The one checksum file of a release.
    public static let sumsName = "SHA256SUMS"

    public static func assetURL(tag: String, arch: String) -> URL? {
        URL(string: "\(UpdateSteps.releases)/\(tag)/\(assetName(tag: tag, arch: arch))")
    }

    public static func sumsURL(tag: String) -> URL? {
        URL(string: "\(UpdateSteps.releases)/\(tag)/\(sumsName)")
    }

    /// A release's `SHA256SUMS` (`sha256sum`'s or `shasum`'s lines:
    /// "<hex>  <name>" or "<hex> *<name>") as name to lower-case hex.
    public static func parse(sums text: String) -> [String: String] {
        var out: [String: String] = [:]
        for line in text.split(whereSeparator: \.isNewline) {
            let parts = line.split(separator: " ", maxSplits: 1, omittingEmptySubsequences: true)
            guard parts.count == 2 else { continue }
            let hex = parts[0].lowercased()
            guard hex.count == 64, hex.allSatisfy(\.isHexDigit) else { continue }
            var name = parts[1].trimmingCharacters(in: .whitespaces)
            if name.hasPrefix("*") { name.removeFirst() }
            out[name] = hex
        }
        return out
    }

    /// The result of checking a download against the release's sums.
    public enum Verdict: Sendable, Equatable {
        case ok
        /// SHA256SUMS has no line for the asset.
        case noLine
        case mismatch(expected: String, got: String)
    }

    public static func verify(asset: String, sha256 got: String, sums: [String: String]) -> Verdict {
        guard let expected = sums[asset] else { return .noLine }
        return expected == got.lowercased() ? .ok : .mismatch(expected: expected, got: got.lowercased())
    }

    /// "7c1e…a9f4": the board's short form of a digest.
    public static func short(digest: String) -> String {
        digest.count > 10 ? String(digest.prefix(4)) + "…" + String(digest.suffix(4)) : digest
    }

    // MARK: Copy, install, linger

    /// Step 3 on the host: stdin to `~/.local/bin/sulky.new`, the new file
    /// must run (a cut transfer or the wrong architecture fails here), then
    /// `mv`. The rename is atomic and a running daemon keeps its old file.
    /// A failure removes the `.new` file and leaves what ran before.
    public static func copyCommand() -> String {
        let script = """
        d="$HOME/.local/bin"; n="$d/sulky.new"
        mkdir -p "$d" || exit 1
        umask 077
        cat > "$n" && chmod 755 "$n" && "$n" --version >/dev/null && mv -f "$n" "$d/sulky" || { s=$?; rm -f "$n"; exit "$s"; }
        """
        return "sh -c " + ShellWords.quote(script)
    }

    /// Step 4: `sulky install` through the person's login shell, so the
    /// PATH it saves for the harnesses (`[daemon] path`) is the one of a
    /// login, not of a bare ssh command. It restarts the unit; the sessions
    /// stay in their shims.
    public static func installCommand(binary: String) -> String {
        "\"$SHELL\" -lc " + ShellWords.quote(ShellWords.quote(binary) + " install")
    }

    /// Step 5: the one command the app does not run.
    public static func lingerCommand(user: String) -> String {
        let safe = !user.isEmpty && user.allSatisfy { $0.isLetter || $0.isNumber || "._-".contains($0) }
        return "sudo loginctl enable-linger " + (safe ? user : #""$USER""#)
    }

    // MARK: The sheet's state

    /// A step on the rail.
    public enum Mark: Sendable, Equatable {
        /// Not reached.
        case waiting
        case running
        case done
        /// Not needed.
        case skipped
        /// Done, but a thing is left for the person (linger).
        case attention
        case failed
    }

    /// What went wrong, verbatim where a machine said it.
    public enum FailureKind: Sendable, Equatable {
        /// ssh or the shell, at `step`.
        case command
        /// The release could not be fetched.
        case network
        /// SHA256SUMS has no line for the archive.
        case noSumsLine
        /// The download is not the release's. `second`: the second one in a row.
        case checksum(expected: String, got: String, second: Bool)
        /// The archive does not hold the binary.
        case archive
    }

    public struct Failure: Sendable, Equatable {
        public var step: Step
        public var kind: FailureKind
        /// The line of the failing tool, verbatim.
        public var line: String

        public init(step: Step, kind: FailureKind, line: String) {
            self.step = step
            self.kind = kind
            self.line = line
        }
    }

    /// How the sheet ended or where it is.
    public enum Phase: Sendable, Equatable {
        case running
        /// All needed steps are done; `lingerOff` leaves the copyable command.
        case finished(lingerOff: Bool)
        case upToDate
        case failed(Failure)
        /// A development build: no release; Copy Update Steps instead.
        case noRelease
        case notLinux(os: String)
        case unsupportedArch(machine: String)
        /// Cancelled before the copy began.
        case cancelled
    }

    /// Everything the sheet draws, so a gallery scene or a test can set it.
    public struct State: Sendable, Equatable {
        public var host: String
        public var entry: Entry
        public var phase: Phase = .running
        public var marks: [Step: Mark] = Dictionary(uniqueKeysWithValues: Step.allCases.map { ($0, Mark.waiting) })
        /// The short words at the rail's right edge ("Linux arm64", "verified").
        public var notes: [Step: String] = [:]
        public var facts: Facts?
        public var plan: Plan?
        /// The step that runs, or the one that failed.
        public var current: Step? = .check
        /// The download's progress in bytes.
        public var received: Int64 = 0
        public var total: Int64?
        /// The release asset being fetched ("sulky-v0.9.0-linux-arm64.tar.gz").
        public var asset: String?
        /// The lines of finished work, shown under the step ("✓ …").
        public var log: [String] = []
        /// The service step's output, verbatim.
        public var installOutput: [String] = []
        /// The daemon's version and API after the restart, once known.
        public var daemon: String?
        /// Sessions that keep running through the restart.
        public var agents = 0

        public init(host: String, entry: Entry) {
            self.host = host
            self.entry = entry
        }

        /// Whether this is an update: a binary was there.
        public var isUpdate: Bool { facts.map { $0.binaryVersion != nil } ?? (entry == .update) }

        /// "Step 2 of 5" or the foot's words once it ended.
        public enum Foot: Sendable, Equatable {
            case step(Int, of: Int)
            case doneExcept(Step)
            case nothingToDo
            case none
        }

        public var foot: Foot {
            switch phase {
            case .upToDate, .noRelease, .notLinux, .unsupportedArch: return .nothingToDo
            case .finished(let lingerOff): return lingerOff ? .doneExcept(.linger) : .none
            case .cancelled: return .none
            case .running, .failed:
                guard let c = current else { return .none }
                return .step(c.rawValue + 1, of: Step.allCases.count)
            }
        }

        /// Cancel works until the copy starts; after it the sheet
        /// finishes the step it is in.
        public var canCancel: Bool {
            guard case .running = phase else { return true }
            return (current ?? .check) < .copy
        }

        /// Retry is there after a failure, except a second checksum failure:
        /// then the error stays.
        public var canRetry: Bool {
            guard case .failed(let f) = phase else { return false }
            if case .checksum(_, _, let second) = f.kind { return !second }
            return true
        }
    }
}

/// SHA-256 of a file, streamed, as lower-case hex.
public enum FileDigest {
    public static func sha256(of url: URL) throws -> String {
        let h = try FileHandle(forReadingFrom: url)
        defer { try? h.close() }
        var hasher = SHA256()
        while let chunk = try h.read(upToCount: 1 << 20), !chunk.isEmpty {
            hasher.update(data: chunk)
        }
        return hasher.finalize().map { String(format: "%02x", $0) }.joined()
    }
}
