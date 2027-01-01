import AppKit
import SulkyKit
import SwiftUI

/// The window that sets up or updates sulky on the daemon's Linux host
/// (board 117): a vertical step rail like the welcome window's, the step
/// that runs beside it, ssh's and the download's own lines in mono. The
/// runner is the model's; closing the window ends nothing on the host.
struct HostSetupWindow: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismissWindow) private var dismissWindow

    var body: some View {
        Group {
            if let runner = model.hostSetup {
                HostSetupView(runner: runner, close: { dismissWindow(id: "host-setup") },
                              copyUpdateSteps: { model.copyUpdateSteps() })
            } else {
                Color.clear.frame(width: HostSetupView.width, height: HostSetupView.height)
            }
        }
    }
}

struct HostSetupView: View {
    static let width: CGFloat = 820
    static let height: CGFloat = 400

    let runner: HostSetupRunner
    var close: () -> Void = {}
    var copyUpdateSteps: () -> Void = {}

    private var state: HostSetupPlan.State { runner.state }
    private var host: String { state.host }

    var body: some View {
        HStack(spacing: 0) {
            rail.frame(width: 250).frame(maxHeight: .infinity).background(Palette.sidebar)
            Rectangle().fill(Palette.line).frame(width: 0.5)
            detail
        }
        .font(.style(.body))
        .frame(width: Self.width, height: Self.height)
        .background(Palette.window)
        .navigationTitle(Text(verbatim: title))
        .onDisappear { runner.windowClosed() }
        .onExitCommand { if state.canCancel { cancel() } else { close() } }
        .accessibilityIdentifier("hostsetup.window")
    }

    // MARK: The rail

    private var rail: some View {
        VStack(alignment: .leading, spacing: 2) {
            VStack(alignment: .leading, spacing: 2) {
                ForEach(HostSetupPlan.Step.allCases, id: \.rawValue) { step in row(step) }
            }
            .accessibilityElement(children: .contain)
            Spacer(minLength: 0)
            Rectangle().fill(Palette.line).frame(height: 0.5)
            Text(verbatim: foot).font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.horizontal, Space.s2)
                .padding(.vertical, Space.s2)
        }
        .padding(.horizontal, Space.s3)
        .padding(.top, Space.s4)
    }

    private func row(_ step: HostSetupPlan.Step) -> some View {
        let mark = state.marks[step] ?? .waiting
        let running = mark == .running
        return HStack(spacing: Space.s2) {
            Group {
                switch mark {
                case .done:
                    Image(systemName: "checkmark").font(.system(size: 9, weight: .bold)).foregroundStyle(Palette.ink)
                case .running:
                    Dot(color: Palette.ink, size: Layout.smallDot)
                case .attention:
                    Dot(color: Palette.yellow, size: Layout.smallDot)
                case .failed:
                    Dot(color: Palette.red, size: Layout.smallDot)
                case .waiting, .skipped:
                    Dot(color: Palette.gray, size: Layout.smallDot, hollow: true)
                }
            }
            .frame(width: 12)
            Text(verbatim: name(step))
                .font(.style(running ? .bodyMedium : .body))
                .foregroundStyle(mark == .waiting || mark == .skipped ? Palette.dim : Palette.ink)
                .lineLimit(1)
                .fixedSize()
            Spacer(minLength: Space.s1)
            if let note = state.notes[step] ?? progressNote(step) {
                Text(verbatim: note).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).fixedSize()
            }
        }
        .padding(.horizontal, Space.s2)
        .frame(height: 32)
        .background(running ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: Radius.row))
        .opacity(mark == .skipped ? 0.6 : 1)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("hostsetup.step.\(step.rawValue)")
    }

    private func progressNote(_ step: HostSetupPlan.Step) -> String? {
        guard step == .download, state.marks[.download] == .running, let total = state.total else { return nil }
        return Self.megabytes(state.received, of: total)
    }

    /// "14 of 21 MB".
    static func megabytes(_ received: Int64, of total: Int64) -> String {
        let done = Int((Double(received) / 1_000_000).rounded())
        let all = Int((Double(total) / 1_000_000).rounded())
        return String(localized: "\(done) of \(all) MB", comment: "Host setup: the download's progress")
    }

    func name(_ step: HostSetupPlan.Step) -> String {
        switch step {
        case .check: String(localized: "Check \(host)", comment: "Host setup: step 1 of the rail")
        case .download: String(localized: "Download", comment: "Host setup: step 2")
        case .copy: String(localized: "Copy to \(host)", comment: "Host setup: step 3")
        case .install: String(localized: "Install the service", comment: "Host setup: step 4")
        case .linger: String(localized: "Keep it after logout", comment: "Host setup: step 5")
        }
    }

    private var foot: String {
        switch state.foot {
        case .step(let n, of: let total): String(localized: "Step \(n) of \(total)", comment: "Host setup: the rail's foot")
        case .doneExcept: String(localized: "Done except step 5", comment: "Host setup: the rail's foot while linger is left")
        case .nothingToDo: String(localized: "Nothing to do", comment: "Host setup: the rail's foot")
        case .none: ""
        }
    }

    // MARK: The detail

    private var title: String {
        switch state.phase {
        case .finished: state.isUpdate ? String(localized: "sulky on \(host) is updated", comment: "Host setup: title") : String(localized: "\(host) is set up", comment: "Host setup: title")
        case .upToDate: String(localized: "sulky on \(host) is up to date", comment: "Host setup: title")
        case .noRelease: String(localized: "No release to install", comment: "Host setup: title for a development build")
        case .notLinux: String(localized: "\(host) is not Linux", comment: "Host setup: title")
        case .unsupportedArch: String(localized: "No sulky release for this machine", comment: "Host setup: title")
        case .failed(let f): Self.failureTitle(f, host: host)
        case .running, .cancelled: state.isUpdate ? String(localized: "Update sulky on \(host)", comment: "Host setup: title") : String(localized: "Set up \(host)", comment: "Host setup: title")
        }
    }

    static func failureTitle(_ f: HostSetupPlan.Failure, host: String) -> String {
        switch f.step {
        case .check: String(localized: "Could not check \(host)", comment: "Host setup: a failed step")
        case .download:
            switch f.kind {
            case .checksum: String(localized: "Download does not match", comment: "Host setup: a failed step")
            case .noSumsLine: String(localized: "The download cannot be checked", comment: "Host setup: a failed step")
            case .archive: String(localized: "Could not open the download", comment: "Host setup: a failed step")
            default: String(localized: "Could not download sulky", comment: "Host setup: a failed step")
            }
        case .copy: String(localized: "Could not copy sulky to \(host)", comment: "Host setup: a failed step")
        case .install: String(localized: "Could not start the service on \(host)", comment: "Host setup: a failed step")
        case .linger: String(localized: "Could not check linger on \(host)", comment: "Host setup: a failed step")
        }
    }

    private var detail: some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            Text(verbatim: title).font(.style(.title)).foregroundStyle(Palette.ink)
            ScrollView {
                VStack(alignment: .leading, spacing: Space.s3) { content }
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .scrollBounceBehavior(.basedOnSize)
            buttons
        }
        .padding(.horizontal, Space.s6)
        .padding(.vertical, Space.s5)
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
    }

    @ViewBuilder private var content: some View {
        switch state.phase {
        case .running: runningContent
        case .finished(let lingerOff): finishedContent(lingerOff: lingerOff)
        case .upToDate: upToDateContent
        case .failed(let f): failedContent(f)
        case .noRelease:
            dim(String(localized: "This app is a development build, so there is no release to put on \(host). Copy Update Steps gives the lines to run there with the release you choose.", comment: "Host setup: a development build"))
        case .notLinux(let os):
            dim(String(localized: "The headless tier of sulky runs on Linux with systemd. \(host) says \(os).", comment: "Host setup: the host is not Linux"))
        case .unsupportedArch(let machine):
            dim(String(localized: "The releases carry Linux for amd64 and arm64; \(host) is \(machine).", comment: "Host setup: an architecture without a release"))
        case .cancelled:
            EmptyView()
        }
    }

    @ViewBuilder private var runningContent: some View {
        let update = state.isUpdate
        switch state.current ?? .check {
        case .check:
            dim(String(localized: "Looking at \(host): what it runs, whether sulky is there, whether it keeps services after logout. Nothing changes on \(host).", comment: "Host setup: step 1 running"))
        case .download:
            dim(update
                ? String(localized: "The app downloads the release that matches this app on this Mac, checks it against the release's SHA256SUMS and copies it over your ssh connection. No sudo, and nothing runs on \(host) until the copy is in place.", comment: "Host setup: step 2 running, an update")
                : String(localized: "sulky is not on \(host) yet. The app downloads the release that fits \(host) on this Mac, checks it, copies it over your ssh connection and starts it as a service of your user. No sudo, and nothing runs on \(host) until the copy is in place.", comment: "Host setup: step 2 running, a first setup"))
            if let asset = state.asset, let tag = state.plan?.tag {
                Text("Now · \(asset) from the \(tag) release on github.com", comment: "Host setup: what is downloaded").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            progressBar
        case .copy:
            dim(String(localized: "The download passed its check. The app copies it to ~/.local/bin/sulky.new on \(host) and renames it into place: a running daemon keeps its old file.", comment: "Host setup: step 3 running"))
        case .install:
            dim(update
                ? String(localized: "The new sulky is in place. The next step restarts the daemon service on \(host) with it.", comment: "Host setup: step 4 running, an update")
                : String(localized: "sulky is in place. The next step starts it as a service of your user.", comment: "Host setup: step 4 running, a first setup"))
            if state.agents > 0 {
                note(dot: Palette.green, String(localized: "Your \(state.agents) agents keep running: each runs in its own process that outlives the daemon. The app reconnects by itself, and nothing in the inbox is lost.", comment: "Host setup: the sessions survive the restart"))
            }
            code(["$ ~/.local/bin/sulky install"] + state.installOutput, bold: false)
        case .linger:
            EmptyView()
        }
        if state.current != .install, !state.log.isEmpty { checkLines }
    }

    private var checkLines: some View {
        code(state.log, bold: true)
    }

    private func finishedContent(lingerOff: Bool) -> some View {
        let version = state.plan?.tag.map { String($0.dropFirst()) } ?? ""
        return VStack(alignment: .leading, spacing: Space.s3) {
            dim(state.isUpdate
                ? (state.agents > 0
                    ? String(localized: "sulky \(version) runs on \(host). Your \(state.agents) agents kept running through the restart. The app connects to it now.", comment: "Host setup: done, an update")
                    : String(localized: "sulky \(version) runs on \(host). The app connects to it now.", comment: "Host setup: done, an update with no agents running"))
                : String(localized: "sulky \(version) runs on \(host) as a service of your user and starts when you log in. The app connects to it now.", comment: "Host setup: done, a first setup"))
            if lingerOff { lingerBlock }
        }
    }

    private var lingerBlock: some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            note(dot: Palette.stateStalled, String(localized: "\(host) stops your services when you log out of it, and your agents with them. To keep them running, run this once on \(host):", comment: "Host setup: linger is off"))
            HStack(spacing: Space.s3) {
                Text(verbatim: lingerCommand).font(.style(.code)).foregroundStyle(Palette.ink).textSelection(.enabled)
                    .accessibilityIdentifier("hostsetup.lingerCommand")
                Spacer(minLength: Space.s2)
                Button { copyLinger() } label: {
                    Label { Text("Copy", comment: "Host setup: copy the linger command") } icon: { Image(systemName: "doc.on.doc") }
                }
                .controlSize(.small)
                .accessibilityIdentifier("hostsetup.copyLinger")
            }
            .padding(.horizontal, Space.s3)
            .padding(.vertical, Space.s2)
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
            Text("It needs sudo, so sulky does not run it. Skip it if you stay logged in; Settings › Daemon shows when linger is still off.", comment: "Host setup: why the app does not run it")
                .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
        }
    }

    private var lingerCommand: String { HostSetupPlan.lingerCommand(user: state.facts?.user ?? "") }

    private var upToDateContent: some View {
        let version = state.plan?.installed ?? ""
        let path = HostRows.tilde(HostSetupPlan.binaryPath(home: state.facts?.home ?? ""), home: state.facts?.home ?? "")
        return VStack(alignment: .leading, spacing: Space.s3) {
            dim(String(localized: "sulky \(version) at \(path) speaks API \(SulkyAPI.version), the same as this app. There is nothing to download or restart.", comment: "Host setup: up to date"))
            if state.facts?.linger == .off {
                lingerBlock
            } else if state.facts?.linger == .on {
                Text("Linger is on: \(host) keeps your services running after you log out.", comment: "Host setup: up to date, linger on")
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
    }

    @ViewBuilder private func failedContent(_ f: HostSetupPlan.Failure) -> some View {
        switch f.step {
        case .check:
            dim(String(localized: "ssh could not run the check on \(host). Nothing changed there.", comment: "Host setup: the check failed"))
            code([f.line], bold: false, highlight: f.line)
            hint(String(localized: "Look at the connection in Settings › Daemon, then Retry.", comment: "Host setup: the check failed"))
        case .download:
            switch f.kind {
            case .checksum(let expected, let got, let second):
                dim(String(localized: "The file from the release does not match the release's SHA256SUMS. sulky discarded it and copied nothing to \(host).", comment: "Host setup: checksum mismatch"))
                code([f.line, "expected " + HostSetupPlan.short(digest: expected), "got      " + HostSetupPlan.short(digest: got)], bold: false, highlight: "FAILED")
                hint(second
                     ? String(localized: "It failed its check twice. Nothing on \(host) was touched. Try again later or from another network, or use Copy Update Steps.", comment: "Host setup: the second mismatch")
                     : String(localized: "A bad download or a proxy that rewrites it. Retry downloads again; if it fails twice, nothing on \(host) is touched and the error stays.", comment: "Host setup: the first mismatch"))
            case .noSumsLine:
                dim(String(localized: "The release's SHA256SUMS has no line for the archive, so the download cannot be checked. sulky copies nothing it cannot check.", comment: "Host setup: no checksum line"))
                code([f.line], bold: false, highlight: f.line)
            case .archive:
                dim(String(localized: "The archive passed its check but does not hold the sulky binary. Nothing changed on \(host).", comment: "Host setup: archive without the binary"))
                code([f.line], bold: false, highlight: f.line)
            default:
                dim(String(localized: "The release could not be fetched on this Mac. Nothing changed on \(host).", comment: "Host setup: the download failed"))
                code([f.line], bold: false, highlight: f.line)
                hint(String(localized: "Check this Mac's connection to github.com, then Retry.", comment: "Host setup: the download failed"))
            }
        case .copy:
            dim(String(localized: "The download is checked and waits on this Mac. Nothing changed on \(host): the sulky that ran there before, if any, is still in place.", comment: "Host setup: the copy failed"))
            code([f.line, "(step 3: copy to ~/.local/bin/sulky.new, then mv)"], bold: false, highlight: f.line)
            hint(String(localized: "Fix what the line says, then Retry. Retry starts at this step; the download is not repeated.", comment: "Host setup: the copy failed"))
        case .install:
            dim(String(localized: "The new sulky is in place on \(host), but starting the service failed.", comment: "Host setup: the install failed"))
            code(["$ ~/.local/bin/sulky install"] + (state.installOutput.isEmpty ? [f.line] : state.installOutput), bold: false, highlight: f.line)
            hint(String(localized: "Fix what the line says, then Retry. Retry starts at this step.", comment: "Host setup: the install failed"))
        case .linger:
            code([f.line], bold: false)
        }
    }

    // MARK: Pieces

    private func dim(_ text: String) -> some View {
        Text(verbatim: text).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
    }

    private func hint(_ text: String) -> some View {
        Text(verbatim: text).font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize(horizontal: false, vertical: true)
    }

    private func note(dot: Color, _ text: String) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            Dot(color: dot).alignmentGuide(.firstTextBaseline) { $0[.bottom] - 2 }
            Text(verbatim: text).foregroundStyle(Palette.ink).fixedSize(horizontal: false, vertical: true)
        }
    }

    /// ssh's or the tool's own lines, verbatim in mono; `highlight` is bold
    /// where it occurs, and a leading check mark always is when `bold`.
    private func code(_ lines: [String], bold: Bool, highlight: String? = nil) -> some View {
        Text(Self.codeText(lines, boldCheck: bold, highlight: highlight))
            .font(.style(.code))
            .foregroundStyle(Palette.ink)
            .textSelection(.enabled)
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(.horizontal, Space.s3)
            .padding(.vertical, Space.s2)
            .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
            .accessibilityIdentifier("hostsetup.lines")
    }

    static func codeText(_ lines: [String], boldCheck: Bool, highlight: String?) -> AttributedString {
        var out = AttributedString()
        for (i, line) in lines.enumerated() {
            var a = AttributedString(line + (i < lines.count - 1 ? "\n" : ""))
            if boldCheck, line.hasPrefix("✓"), let r = a.range(of: "✓") { a[r].inlinePresentationIntent = .stronglyEmphasized }
            if let highlight, !highlight.isEmpty, let r = a.range(of: highlight) { a[r].inlinePresentationIntent = .stronglyEmphasized }
            out += a
        }
        return out
    }

    private var progressBar: some View {
        let fraction = state.total.map { $0 > 0 ? min(1, Double(state.received) / Double($0)) : 0 } ?? 0
        return HStack(spacing: Space.s3) {
            GeometryReader { g in
                ZStack(alignment: .leading) {
                    Capsule().fill(Palette.fill2)
                    Capsule().fill(Palette.ink.opacity(0.75)).frame(width: g.size.width * fraction)
                }
            }
            .frame(height: 4)
            if let total = state.total {
                Text(verbatim: Self.megabytes(state.received, of: total)).font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().fixedSize()
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Download progress", comment: "Host setup: VoiceOver"))
        .accessibilityValue(Text(verbatim: "\(Int(fraction * 100)) %"))
    }

    // MARK: Buttons

    @ViewBuilder private var buttons: some View {
        HStack(spacing: Space.s2) {
            Spacer()
            switch state.phase {
            case .running:
                if state.canCancel {
                    Button { cancel() } label: { Text("Cancel", comment: "Host setup") }
                        .keyboardShortcut(.cancelAction).accessibilityIdentifier("hostsetup.cancel")
                } else {
                    Button { close() } label: { Text("Close", comment: "Host setup: the run goes on without the window") }
                        .accessibilityIdentifier("hostsetup.close")
                }
            case .finished(let lingerOff):
                if lingerOff {
                    Button { runner.checkAgain() } label: { Text("Check Again", comment: "Host setup: look at linger again") }
                        .accessibilityIdentifier("hostsetup.checkAgain")
                }
                done
            case .upToDate:
                Button { runner.reinstall() } label: { Text("Reinstall", comment: "Host setup: every step again") }
                    .accessibilityIdentifier("hostsetup.reinstall")
                done
            case .failed:
                Button { cancel() } label: { Text("Cancel", comment: "Host setup") }
                    .keyboardShortcut(.cancelAction).accessibilityIdentifier("hostsetup.cancel")
                if state.canRetry {
                    Button { runner.retry() } label: { Text("Retry", comment: "Host setup: start again at the failed step") }
                        .buttonStyle(.borderedProminent).keyboardShortcut(.defaultAction).accessibilityIdentifier("hostsetup.retry")
                }
            case .noRelease:
                Button { close() } label: { Text("Cancel", comment: "Host setup") }.keyboardShortcut(.cancelAction)
                Button { copyUpdateSteps() } label: { Text("Copy Update Steps", comment: "Host setup: a development build") }
                    .buttonStyle(.borderedProminent).keyboardShortcut(.defaultAction).accessibilityIdentifier("hostsetup.copySteps")
            case .notLinux, .unsupportedArch, .cancelled:
                done
            }
        }
        .controlSize(.large)
    }

    private var done: some View {
        Button { close() } label: { Text("Done", comment: "Host setup") }
            .buttonStyle(.borderedProminent).keyboardShortcut(.defaultAction).accessibilityIdentifier("hostsetup.done")
    }

    private func cancel() {
        runner.cancel()
        close()
    }

    private func copyLinger() {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(lingerCommand, forType: .string)
    }
}
