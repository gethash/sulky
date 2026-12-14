import AppKit
import SulkyKit
import SwiftUI

/// ⌘P in the palette's panel: the same width, place and row
/// geometry as ⌘K. Its state is `FileBrowserModel`'s; ↩ opens the file in
/// the tree and the preview, ⌥↩ adds it to the prompt. ⇧⌘F is the files
/// sidebar's Search lens (FileSearchLens.swift).

// MARK: - ⌘P

/// Open any file by a few letters (⌘P): ranked like @ –
/// changed and in the agent's context first, then recent, then the rest. With
/// nothing typed the daemon's ranking stands under three heads; with a
/// query one list, why in `dim`.
struct QuickOpenPanel: View {
    @Environment(AppModel.self) private var model
    @FocusState private var focused: Bool

    var body: some View {
        @Bindable var files = model.files
        let repos = files.row?.workspace.repos ?? []
        let typed = !files.quickQuery.isEmpty
        let shown = files.quickShown
        let groups = typed ? [] : QuickOpenGroups.group(files.quickResults)
        let starts = Self.starts(groups)
        PaletteShell(sections: typed ? (shown.isEmpty ? [] : [shown.count]) : groups.map(\.entries.count),
                     headless: typed,
                     selected: "q\(files.quickIndex)",
                     label: String(localized: "Quick Open", comment: "Files: ⌘P panel for VoiceOver")) {
            HStack(spacing: Space.s2) {
                Image(systemName: "magnifyingglass").font(.system(size: 12)).foregroundStyle(Palette.dim)
                TextField(String(localized: "Open a file by a few letters", comment: "Files: ⌘P field"), text: $files.quickQuery)
                    .textFieldStyle(.plain)
                    .font(.style(.body))
                    .focused($focused)
                    .onKeyPress(.upArrow) { files.moveQuick(-1); return .handled }
                    .onKeyPress(.downArrow) { files.moveQuick(1); return .handled }
                    .onKeyPress(.return, phases: .down) { press in
                        if press.modifiers.contains(.option) { addReference(files.quickIndex) } else { files.openQuickResult() }
                        return .handled
                    }
                    .onKeyPress(.escape) { model.palette.close(); return .handled }
                Text(verbatim: repos.map { repoShortName($0.repoId, path: $0.path) }.joined(separator: " · "))
                    .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            }
            .onAppear { focused = true }
        } rows: { gaps in
            if typed {
                ForEach(Array(shown.enumerated()), id: \.offset) { i, e in
                    row(e, i, grouped: false, multiRepo: repos.count > 1)
                }
            } else {
                ForEach(Array(groups.enumerated()), id: \.offset) { k, g in
                    Section {
                        ForEach(Array(g.entries.enumerated()), id: \.offset) { j, e in
                            row(e, starts[k] + j, grouped: true, multiRepo: repos.count > 1)
                        }
                        Color.clear.frame(height: k + 1 < gaps.count ? gaps[k + 1] : 0)
                    } header: {
                        PaletteHead(title: head(g.why))
                    }
                }
            }
        } foot: {
            PaletteFoot(keys: [String(localized: "↩ open", comment: "Files: ⌘P foot"),
                               String(localized: "⌥↩ add to prompt", comment: "Files: ⌘P foot")])
        }
    }

    /// Where each group starts in the flat list ↑↓ walks.
    private static func starts(_ groups: [QuickOpenGroup]) -> [Int] {
        var n = 0
        return groups.map { g in defer { n += g.entries.count }; return n }
    }

    private func row(_ e: FileEntry, _ i: Int, grouped: Bool, multiRepo: Bool) -> some View {
        QuickOpenRow(entry: e, selected: i == model.files.quickIndex, multiRepo: multiRepo, grouped: grouped)
            .id("q\(i)")
            .onTapGesture { model.files.openQuickResult(i) }
    }

    private func head(_ why: String) -> String {
        switch why {
        case "changed": String(localized: "Changed", comment: "⌘P: the files in the diff")
        case "read": String(localized: "In the agent's context", comment: "⌘P: the files the agent read or edited")
        default: String(localized: "Changed in the last day", comment: "⌘P: files modified within a day (the daemon's window)")
        }
    }

    private func addReference(_ i: Int) {
        let files = model.files
        let shown = files.quickShown
        guard shown.indices.contains(i), let repo = FileBrowsing.repo(shown[i].repo, in: files.row?.workspace.repos ?? []) else { return }
        files.addReference(FileReference(repo: FileBrowsing.refName(repo), path: shown[i].path))
        files.quickOpen = false
    }
}

/// A ⌘P result: the symbol, the name, the folder in 11 pt `dim`, why (only
/// in a list without heads), the agent's eye and git's letter.
struct QuickOpenRow: View {
    let entry: FileEntry
    let selected: Bool
    let multiRepo: Bool
    var grouped = false

    var body: some View {
        let dir = (entry.path as NSString).deletingLastPathComponent
        HStack(spacing: 8) {
            Image(systemName: "doc").font(.system(size: 11)).foregroundStyle(Palette.dim)
            Text(verbatim: entry.name).font(.style(.body)).foregroundStyle(Palette.ink).lineLimit(1)
            Text(verbatim: [multiRepo || !entry.repo.isEmpty ? entry.repo : "", dir].filter { !$0.isEmpty }.joined(separator: "/"))
                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.head)
            Spacer(minLength: 6)
            if !grouped, let why = Self.why(entry.why) {
                Text(verbatim: why).font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            if entry.read || entry.stale {
                Image(systemName: entry.stale ? "eye.trianglebadge.exclamationmark" : "eye").font(.system(size: 10)).foregroundStyle(Palette.faint)
            }
            if !entry.status.isEmpty, entry.status != "!" {
                Text(verbatim: entry.status == "?" ? "U" : String(entry.status.prefix(1))).font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
        .paletteRow(selected: selected)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    /// The daemon's reason, as a dim suffix.
    static func why(_ w: String) -> String? {
        switch w {
        case "changed": String(localized: "changed", comment: "⌘P: why a file ranks first – it is in the diff")
        case "read": String(localized: "read", comment: "⌘P: why a file ranks high – the agent read or edited it")
        case "recent": String(localized: "recent", comment: "⌘P: why a file ranks high – modified within a day")
        default: nil
        }
    }
}
