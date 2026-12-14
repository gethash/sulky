import AppKit
import SulkyKit
import SwiftUI

/// sulky › About sulky (layout A; `AboutWindow`): the icon, the
/// wordmark, the version, whether the daemon runs and on which version, and
/// when Sparkle last checked. It replaces the system's standard panel, which
/// could show only the icon, the name and the version. The rules are in
/// SulkyKit's AboutInfo; this view only words and lays them out.
struct AboutWindow: View {
    @Environment(AppModel.self) private var model
    @Environment(\.dismiss) private var dismiss
    @State private var showAcknowledgements = false

    private var info: Bundle { .main }
    private var version: String { info.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "" }
    private var build: String { info.object(forInfoDictionaryKey: "CFBundleVersion") as? String ?? "" }
    private var development: Bool { AboutInfo.isDevelopmentBuild(bundleID: info.bundleIdentifier, updaterEnabled: AppUpdater.isEnabled) }
    private var daemon: AboutInfo.Daemon {
        AboutInfo.daemon(reported: model.isOnline ? model.version?.daemon : nil, bundled: DaemonService.bundledHelperVersion,
                         external: model.settings.useExternalDaemon)
    }

    var body: some View {
        VStack(spacing: 10) {
            Image(nsImage: NSApp.applicationIconImage)
                .resizable()
                .frame(width: 96, height: 96)
                .accessibilityHidden(true)
            Image("Wordmark")
                .resizable()
                .aspectRatio(contentMode: .fit)
                .frame(height: 30)
                .padding(.top, Space.s1)
                .accessibilityHidden(true)
            versionLine
            if development {
                Text("development build", comment: "About: the chip under the version of a build that is not a release")
                    .font(.style(.meta))
                    .foregroundStyle(Palette.dim)
                    .padding(.horizontal, Space.s2)
                    .padding(.vertical, 2)
                    .background(Capsule().fill(Palette.fill1))
            }
            facts
            if let note {
                Text(note)
                    .font(.style(.meta))
                    .foregroundStyle(Palette.dim)
                    .multilineTextAlignment(.center)
                    .frame(maxWidth: 250)
                    .fixedSize(horizontal: false, vertical: true)
            }
            action
            links.padding(.top, Space.s5)
            Text("© 2026 the sulky authors", comment: "About: the copyright line")
                .font(.style(.meta))
                .foregroundStyle(Palette.dim)
            Text(verbatim: "Apache-2.0")
                .font(.style(.meta))
                .foregroundStyle(Palette.dim)
        }
        .padding(.horizontal, Space.s6)
        .padding(.top, Space.s2)
        .padding(.bottom, Space.s4)
        .frame(width: 320)
        .background(Palette.window)
        .onExitCommand { dismiss() }
        .sheet(isPresented: $showAcknowledgements) { AcknowledgementsSheet() }
    }

    private var versionLine: some View {
        HStack(alignment: .firstTextBaseline, spacing: 4) {
            Text("Version \(version)", comment: "About: the version under the wordmark; the build follows in parentheses")
                .font(.style(.body))
            Text(verbatim: "(\(build))").font(.style(.meta))
        }
        .foregroundStyle(Palette.dim)
        .monospacedDigit()
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text("sulky, version \(version), build \(build)", comment: "VoiceOver: the About window's name and version"))
    }

    // MARK: Facts

    private var facts: some View {
        VStack(spacing: 0) {
            if development {
                factRow(Text("Build", comment: "About: the row naming the commit of a development build")) {
                    Text(verbatim: DaemonService.bundledHelperVersion.isEmpty ? build : DaemonService.bundledHelperVersion)
                        .font(.style(.code))
                        .foregroundStyle(Palette.ink)
                        .textSelection(.enabled)
                }
                Rectangle().fill(Palette.line).frame(height: 0.5)
            }
            factRow(Text("Daemon", comment: "About: the row with the daemon's state")) { daemonValue }
            if !development {
                Rectangle().fill(Palette.line).frame(height: 0.5)
                factRow(Text("Updates", comment: "About: the row with the last update check")) {
                    Text(checkedText).foregroundStyle(Palette.ink)
                }
            }
        }
        .padding(.horizontal, Space.s3)
        .padding(.vertical, Space.s1)
        .frame(width: 248)
        .background(RoundedRectangle(cornerRadius: Radius.card).fill(Palette.raised))
        .overlay(RoundedRectangle(cornerRadius: Radius.card).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
    }

    private func factRow<V: View>(_ label: Text, @ViewBuilder value: () -> V) -> some View {
        HStack(spacing: 10) {
            label.foregroundStyle(Palette.dim)
            Spacer(minLength: Space.s2)
            value()
        }
        .font(.style(.body))
        .padding(.vertical, 5)
        .accessibilityElement(children: .combine)
    }

    @ViewBuilder private var daemonValue: some View {
        HStack(spacing: 6) {
            switch daemon {
            case .running(let v):
                Dot(color: Palette.stateRunning, size: Layout.dot)
                Text("running \(AboutInfo.display(v))", comment: "About: the daemon runs this version")
            case .other(let d, _, _):
                Dot(color: Palette.stateStalled, size: Layout.dot)
                Text("running \(AboutInfo.display(d))", comment: "About: the daemon runs this version")
            case .external(let v):
                Dot(color: Palette.stateRunning, size: Layout.dot)
                Text("external · \(AboutInfo.display(v))", comment: "About: an external daemon and its version")
            case .notRunning:
                Dot(color: Palette.stateStopped, size: Layout.dot, hollow: true)
                Text("not running", comment: "About: no daemon answers")
            }
        }
        .foregroundStyle(Palette.ink)
        .lineLimit(1)
        .monospacedDigit()
    }

    private var checkedText: String {
        switch AboutInfo.checked(AppUpdater.shared.lastCheck) {
        case .never:
            return String(localized: "not checked yet", comment: "About: Sparkle has never checked for updates")
        case .today(let d):
            return String(localized: "checked \(d.formatted(date: .omitted, time: .shortened))", comment: "About: the last update check, with its time today or its day earlier")
        case .yesterday:
            return String(localized: "checked yesterday", comment: "About: the last update check was yesterday")
        case .earlier(let d):
            return String(localized: "checked \(d.formatted(.dateTime.day().month(.abbreviated)))", comment: "About: the last update check, with its time today or its day earlier")
        }
    }

    // MARK: Note and action

    private var note: String? {
        switch daemon {
        case .other(_, let app, let older):
            return older
                ? String(localized: "The daemon is older than the app. A restart moves it to \(AboutInfo.display(app)); your agents keep running.",
                         comment: "About: the note under a daemon older than the app")
                : String(localized: "The daemon runs another version than the app. A restart moves it to \(AboutInfo.display(app)); your agents keep running.",
                         comment: "About: the note under a daemon on another version than the app")
        case .running, .external, .notRunning:
            return development ? String(localized: "Development builds don’t update themselves.", comment: "About: the note in a development build") : nil
        }
    }

    @ViewBuilder private var action: some View {
        switch daemon {
        case .other:
            Button { model.restartDaemon() } label: { Text("Restart Daemon", comment: "About: button") }
        case .notRunning:
            Button {
                model.settingsTab = .daemon
                model.openSettings?()
            } label: { Text("Open Daemon Settings", comment: "About: button") }
        case .running, .external:
            if !development {
                Button { AppUpdater.shared.checkForUpdates() } label: { Text("Check for Updates…", comment: "Menu") }
                    .disabled(!AppUpdater.shared.canCheck)
            }
        }
    }

    // MARK: Links

    private var links: some View {
        HStack(spacing: Space.s2) {
            AboutLink(title: Text("Release Notes", comment: "About: link to the release on GitHub")) {
                NSWorkspace.shared.open(AboutInfo.releaseNotes(version: version, development: development))
            }
            Text(verbatim: "·").foregroundStyle(Palette.dim).accessibilityHidden(true)
            AboutLink(title: Text(verbatim: "GitHub")) { NSWorkspace.shared.open(AboutInfo.repository) }
            Text(verbatim: "·").foregroundStyle(Palette.dim).accessibilityHidden(true)
            AboutLink(title: Text("Acknowledgements", comment: "About: link to the list of projects sulky is built on")) { showAcknowledgements = true }
        }
        .font(.style(.body))
        .fixedSize()
    }
}

/// A link in the app's own chrome: `ink` with a `line-strong` underline, no
/// blue.
private struct AboutLink: View {
    let title: Text
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            title
                .foregroundStyle(Palette.ink)
                .underline(color: Palette.lineStrong)
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(.isLink)
        .pointerStyle(.link)
    }
}

/// About › Acknowledgements: the projects sulky ships that others wrote, from
/// Acknowledgements.json (generated by macos/Support/acknowledgements.py); a
/// row opens its license text.
private struct AcknowledgementsSheet: View {
    @Environment(\.dismiss) private var dismiss
    @State private var open: String?
    private let data = Acknowledgements.load()

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Acknowledgements", comment: "About: the sheet's title").font(.style(.title))
            Text("sulky is built on these projects. Select one to read its license.", comment: "About › Acknowledgements")
                .foregroundStyle(Palette.dim)
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    ForEach(data.projects) { p in
                        row(p)
                        Rectangle().fill(Palette.line).frame(height: 0.5)
                    }
                }
            }
            .frame(height: 300)
            HStack {
                Spacer()
                Button { dismiss() } label: { Text("Done", comment: "Button") }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .font(.style(.body))
        .padding(.horizontal, Space.s6)
        .padding(.vertical, Space.s5)
        .frame(width: 500)
    }

    @ViewBuilder private func row(_ p: Acknowledgements.Project) -> some View {
        Button { open = open == p.id ? nil : p.id } label: {
            HStack(spacing: 10) {
                Image(systemName: open == p.id ? "chevron.down" : "chevron.right")
                    .font(.system(size: 9, weight: .semibold))
                    .foregroundStyle(Palette.dim)
                    .frame(width: 10)
                Text(verbatim: p.name).font(.style(.bodyMedium)).lineLimit(1).truncationMode(.middle)
                Spacer(minLength: Space.s2)
                Text(verbatim: p.version).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                Text(verbatim: p.license).font(.style(.meta)).foregroundStyle(Palette.dim).frame(width: 84, alignment: .trailing)
            }
            .padding(.vertical, 6)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(verbatim: "\(p.name), \(p.version), \(p.license)"))
        if open == p.id {
            VStack(alignment: .leading, spacing: 6) {
                if let note = p.note { Text(verbatim: note).foregroundStyle(Palette.dim) }
                if let t = p.text.flatMap({ data.texts[$0] }) {
                    Text(verbatim: t).font(.style(.code)).foregroundStyle(Palette.ink).textSelection(.enabled)
                }
                if let u = p.url.flatMap(URL.init(string:)), !(p.url ?? "").isEmpty {
                    AboutLink(title: Text(verbatim: u.absoluteString)) { NSWorkspace.shared.open(u) }
                }
            }
            .padding(.leading, 20)
            .padding(.bottom, Space.s2)
        }
    }
}

/// Acknowledgements.json as the sheet reads it.
struct Acknowledgements: Decodable {
    struct Project: Decodable, Identifiable {
        let group: String
        let name: String
        let version: String
        let license: String
        let url: String?
        let note: String?
        let text: String?
        var id: String { group + "/" + name }
    }

    let projects: [Project]
    let texts: [String: String]

    static func load(bundle: Bundle = .main) -> Acknowledgements {
        guard let u = bundle.url(forResource: "Acknowledgements", withExtension: "json"), let d = try? Data(contentsOf: u),
              let a = try? JSONDecoder().decode(Acknowledgements.self, from: d) else { return Acknowledgements(projects: [], texts: [:]) }
        return a
    }
}
