import AppKit
import SulkyKit
import SwiftUI

/// The files sidebar's fourth lens, Search: a search in the files whose
/// results stay beside the preview while you work through them, as in
/// Xcode's Find navigator. The field with Aa, .* and “changed only” at its
/// end (under it when the column is narrow); while words are typed “File
/// names” first – at most five files whose names hold them, ranked as ⌘P
/// ranks them – then “In contents”, the hits grouped by file, each file a
/// row that folds. No foot of its own: the
/// count stands on the lens's segment and the preview tab, ⌃⌘G steps from
/// anywhere, a cut list says so at the In contents head's end. With
/// nothing typed the workspace's recent searches, Clear on their head, ⌫
/// or the × on hover removing one. ↩ or a click opens a name or a hit in
/// the preview as a preview tab, and the lens and the selection stay; ↑↓
/// step names and hits as one list, ←→ fold a file, ⌥↩ adds the file or
/// the line to the prompt.
///
/// The lens grid: surfaces (the field, a
/// row's fill) `Layout.lensSurface` from both column edges, text from
/// `Layout.lensText` and trailing content ending there; the field's icon
/// on the text line, its words on the rows' name line (36). The state is
/// `FileBrowserModel`'s, per workspace.
struct FileSearchLens: View {
    @Environment(AppModel.self) private var model
    let row: BoardRow
    @FocusState private var focus: Focus?

    enum Focus: Hashable { case field, list }

    /// From a surface's edge to the text line: a row's and a field's
    /// inner padding.
    static let inset = Layout.lensText - Layout.lensSurface

    var body: some View {
        let files = model.files
        let typed = !files.grepQuery.isEmpty
        VStack(spacing: 0) {
            ViewThatFits(in: .horizontal) {
                field(inline: true)
                VStack(alignment: .leading, spacing: Space.s1) {
                    field(inline: false)
                    // Under the field the options start on the text line.
                    GrepOptions().padding(.leading, Self.inset)
                }
            }
            // The tool row: 8 from both edges, 8 to the content (the lens
            // control above keeps its own 8 below).
            .padding(.horizontal, Layout.lensSurface)
            .padding(.bottom, Layout.lensSurface)
            Group {
                if !typed {
                    recents
                } else if let failure = files.grepFailure {
                    // A pattern that does not compile, a daemon that failed.
                    failed(failure)
                } else if files.grepHits.isEmpty, files.grepNames.isEmpty {
                    if !files.grepSearching { noHits(inList: false) }
                } else {
                    results
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Search in files", comment: "Files: ⇧⌘F field"))
        .accessibilityIdentifier("files.search")
        .onAppear { takeFocus() }
        .onChange(of: files.searchFocusPending) { takeFocus() }
    }

    // MARK: The field

    private func field(inline: Bool) -> some View {
        @Bindable var files = model.files
        return HStack(spacing: 6) {
            Image(systemName: "magnifyingglass").font(.system(size: 11)).foregroundStyle(Palette.dim)
                .frame(width: 14)
            let prompt = String(localized: "Search in files", comment: "Files: ⇧⌘F field")
            TextField(prompt, text: $files.grepQuery)
                .textFieldStyle(.plain)
                .font(.style(.code))
                .focused($focus, equals: .field)
                // Its ideal width decides whether the options fit beside it:
                // the whole placeholder, which a field narrower than it cuts
                // without an ellipsis.
                .frame(minWidth: inline ? Self.promptWidth(prompt) : 0, idealWidth: Self.promptWidth(prompt), maxWidth: .infinity)
                .onKeyPress(.upArrow) { files.moveGrep(-1); return .handled }
                .onKeyPress(.downArrow) { files.moveGrep(1); return .handled }
                .onKeyPress(.return, phases: .down) { press in
                    if press.modifiers.contains(.option) { files.addGrepSelection() } else { files.grepEnter() }
                    return .handled
                }
                // ⌫ in the empty field: the selected recent search goes.
                // Not on a held key: it would empty the list.
                .onKeyPress(.delete, phases: .down) { _ in
                    guard files.grepQuery.isEmpty, files.recentIndex != nil else { return .ignored }
                    files.removeRecent()
                    return .handled
                }
                .onKeyPress(.escape) {
                    guard model.fileTabInFront else { return .ignored }
                    files.showChat()
                    return .handled
                }
                .accessibilityIdentifier("files.search.field")
            if !files.grepQuery.isEmpty {
                Button {
                    files.grepQuery = ""
                    focus = .field
                } label: {
                    Image(systemName: "xmark.circle.fill").font(.system(size: 11)).foregroundStyle(Palette.faint)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(Text("Clear", comment: "Files: the Search lens's clear button"))
                .accessibilityLabel(Text("Clear", comment: "Files: the Search lens's clear button"))
            }
            if inline { GrepOptions() }
        }
        .padding(.horizontal, Self.inset)
        .frame(height: 26)
        .background(Palette.fill1, in: RoundedRectangle(cornerRadius: Radius.row))
    }

    /// The width the placeholder needs in the field's font.
    private static func promptWidth(_ text: String) -> CGFloat {
        let font = NSFont.monospacedSystemFont(ofSize: TypeStyle.code.size, weight: .regular)
        return ceil((text as NSString).size(withAttributes: [.font: font]).width) + 4
    }

    /// ⇧⌘F: the field takes the keys with its words selected, so typing
    /// replaces them. The sidebar may only now be opening: a few tries.
    private func takeFocus() {
        let files = model.files
        guard files.searchFocusPending else { return }
        files.searchFocusPending = false
        Task { @MainActor in
            for _ in 0..<6 {
                focus = .field
                try? await Task.sleep(for: .milliseconds(50))
                if focus == .field { break }
            }
            NSApp.sendAction(#selector(NSResponder.selectAll(_:)), to: nil, from: nil)
        }
    }

    // MARK: Nothing typed

    @ViewBuilder private var recents: some View {
        let files = model.files
        let recent = files.recent
        if !recent.isEmpty {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 1) {
                    SearchSectionHead(title: String(localized: "Recent searches in \(row.workspace.name)", comment: "⇧⌘F: the searches run before in this workspace"), top: 0) {
                        Button { files.clearRecent() } label: {
                            Text("Clear", comment: "⇧⌘F: removes every recent search of this workspace")
                                .font(.style(.meta)).underline().foregroundStyle(Palette.dim)
                                .contentShape(Rectangle())
                        }
                        .buttonStyle(.plain)
                        .help(Text("Remove the recent searches of this workspace", comment: "⇧⌘F: the tooltip of Clear on the recent searches"))
                        .accessibilityLabel(Text("Clear Recent Searches", comment: "⇧⌘F: Clear on the recent searches for VoiceOver"))
                        .accessibilityIdentifier("files.search.clearRecent")
                    }
                    ForEach(Array(recent.enumerated()), id: \.offset) { i, s in
                        RecentSearchRow(search: s, selected: i == files.recentIndex, hovered: i == files.recentHover,
                                        run: { files.runRecent(i) }, remove: { files.removeRecent(i) })
                            .onTapGesture { files.runRecent(i) }
                            .onHover { inside in
                                if inside { files.recentHover = i } else if files.recentHover == i { files.recentHover = nil }
                            }
                    }
                }
                .padding(.horizontal, Layout.lensSurface)
                .padding(.bottom, Layout.lensSurface)
            }
        }
    }

    // MARK: No hits, an error

    /// Nothing found: alone where the results would be, or under In
    /// contents while names were found (`inList`, inside the list's 8).
    private func noHits(inList: Bool) -> some View {
        let files = model.files
        let q = files.grepQuery
        return VStack(alignment: .leading, spacing: Space.s3) {
            Text(files.grepChangedOnly ? String(localized: "No results for \(q) in the changed files; ignored files are skipped.", comment: "Files: the Search lens found nothing in the changed files")
                : String(localized: "No results for \(q); ignored files are skipped.", comment: "Files: the Search lens found nothing"))
                .font(.style(.meta)).foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
            if files.grepChangedOnly {
                // On the text line, like every control inside the content.
                Button { files.grepChangedOnly = false } label: {
                    Text("Search All Files", comment: "Files: the Search lens found nothing with changed only on: search every file")
                }
                .controlSize(.small)
                .accessibilityIdentifier("files.search.all")
            }
        }
        .padding(.horizontal, inList ? Self.inset : Layout.lensText)
        .padding(.bottom, Space.s2)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// Where the hits would be: git's reason in `dim`; for a
    /// pattern that does not compile, how to search for the words as typed.
    private func failed(_ f: GrepFailure) -> some View {
        let q = model.files.grepQuery
        return VStack(alignment: .leading, spacing: Space.s2) {
            Text(verbatim: f.pattern ? String(localized: "The pattern does not compile: \(f.reason).", comment: "Files: the Search lens's regular expression does not compile, with git's reason")
                : f.reason)
            if f.pattern {
                Text(verbatim: String(localized: "Turn off .* to search for the text as typed, or write \(GrepFailure.escaped(q)).",
                                      comment: "Files: the Search lens's regular expression does not compile: the words escaped"))
            }
        }
        .font(.style(.meta)).foregroundStyle(Palette.dim)
        .fixedSize(horizontal: false, vertical: true)
        .padding(.horizontal, Layout.lensText)
        .padding(.bottom, Space.s2)
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityIdentifier("files.search.error")
    }

    // MARK: Names and hits

    private var results: some View {
        let files = model.files
        let names = files.grepNames
        let groups = files.grepGroups
        let starts = Self.starts(groups)
        let selected = files.grepIndex
        let selectedName = files.grepNameIndex
        let folded = files.grepFolded
        let listFocused = focus == .list
        return ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 1) {
                    if !names.isEmpty {
                        SearchSectionHead(title: String(localized: "File names", comment: "⇧⌘F: the files whose names match, above the hits in their contents"),
                                          trailing: Self.nameCount(shown: names.count, of: files.grepNameCount, more: files.grepNamesMore), top: 0)
                        ForEach(Array(names.enumerated()), id: \.offset) { i, e in
                            GrepNameRow(entry: e, match: files.grepNameMatch, selected: i == selectedName, focused: listFocused)
                                .id("n\(i)")
                                .onTapGesture {
                                    focus = .list
                                    // The second click of a double click keeps the tab.
                                    files.openGrepName(i, keep: (NSApp.currentEvent?.clickCount ?? 1) >= 2)
                                }
                                .accessibilityAction { files.openGrepName(i) }
                                .contextMenu {
                                    Button { files.addGrepName(i) } label: { Text("Add to Prompt", comment: "File tree menu") }
                                    Button { files.openGrepName(i, keep: true) } label: { Text("Open in a Tab", comment: "Files sidebar: keep a file's tab open") }
                                }
                        }
                    }
                    // A list the daemon cut off says so at the head's end
                    // (the lens has no foot of its own: one foot line).
                    SearchSectionHead(title: String(localized: "In contents", comment: "⇧⌘F: the hits in the files' contents, grouped by file"),
                                      trailing: files.grepTruncated
                                          ? String(localized: "first \(files.grepHits.count) · refine the search", comment: "⇧⌘F: the In contents head when the daemon cut the hits off")
                                          : "",
                                      top: names.isEmpty ? 0 : 12)
                    if groups.isEmpty {
                        if !files.grepSearching { noHits(inList: true) }
                    }
                    ForEach(Array(groups.enumerated()), id: \.element.id) { k, g in
                        let isFolded = folded.contains(g.id)
                        let range = starts[k]..<(starts[k] + g.hits.count)
                        GrepFileRow(group: g, folded: isFolded, selected: isFolded && selected.map { range.contains($0) } == true, focused: listFocused)
                            .id("f" + g.id)
                            .onTapGesture {
                                focus = .list
                                files.setFolded(g.id, !isFolded)
                            }
                        if !isFolded {
                            ForEach(Array(g.hits.enumerated()), id: \.offset) { j, h in
                                let i = starts[k] + j
                                GrepHitRow(hit: h, match: files.grepMatch, selected: i == selected, focused: listFocused)
                                    .id("h\(i)")
                                    .onTapGesture {
                                        focus = .list
                                        // The second click of a double click keeps the tab.
                                        files.openGrepHit(i, keep: (NSApp.currentEvent?.clickCount ?? 1) >= 2)
                                    }
                                    .accessibilityAction { files.openGrepHit(i) }
                                    .contextMenu {
                                        Button { files.addGrepHit(i) } label: { Text("Add to Prompt", comment: "File tree menu") }
                                        Button { files.openGrepHit(i, keep: true) } label: { Text("Open in a Tab", comment: "Files sidebar: keep a file's tab open") }
                                    }
                            }
                        }
                    }
                }
                .padding(.horizontal, Layout.lensSurface)
                .padding(.bottom, Layout.lensSurface)
            }
            .focusable()
            .focusEffectDisabled()
            .focused($focus, equals: .list)
            .onKeyPress(phases: .down) { press in key(press) }
            .onChange(of: selected) { _, i in
                guard let i, files.grepHits.indices.contains(i) else { return }
                let file = GrepCursor.file(files.grepHits[i])
                withAnimation(nil) { proxy.scrollTo(folded.contains(file) ? "f" + file : "h\(i)") }
            }
            .onChange(of: selectedName) { _, n in
                guard let n else { return }
                withAnimation(nil) { proxy.scrollTo("n\(n)") }
            }
            .accessibilityElement(children: .contain)
            .accessibilityLabel(Text("Search results", comment: "Files: the Search lens's hits for VoiceOver"))
        }
    }

    /// “5 of 9” on the File names head, only when more names matched than
    /// it shows (“5 of 200+” when the daemon's ranking stopped).
    static func nameCount(shown: Int, of count: Int, more: Bool) -> String {
        guard count > shown else { return "" }
        let total = "\(count)" + (more ? "+" : "")
        return String(localized: "\(shown) of \(total)", comment: "⇧⌘F: the File names head, names shown of names that match (“5 of 9”)")
    }

    /// Where each file's hits start in `grepHits`.
    private static func starts(_ groups: [GrepGroup]) -> [Int] {
        var n = 0
        return groups.map { g in defer { n += g.hits.count }; return n }
    }

    private func key(_ press: KeyPress) -> KeyPress.Result {
        let files = model.files
        let mods = press.modifiers.intersection([.command, .option, .control, .shift])
        let file = files.grepIndex.flatMap { files.grepHits.indices.contains($0) ? GrepCursor.file(files.grepHits[$0]) : nil }
        switch press.key {
        case .upArrow where mods.isEmpty, .downArrow where mods.isEmpty:
            files.moveGrep(press.key == .upArrow ? -1 : 1)
            return .handled
        case .leftArrow where mods.isEmpty, .rightArrow where mods.isEmpty:
            guard let file else { return .ignored }
            files.setFolded(file, press.key == .leftArrow)
            return .handled
        case .return where mods.isEmpty:
            guard files.grepHasSelection else { return .ignored }
            if let n = files.grepNameIndex { files.openGrepName(n) } else { files.openGrepHit() }
            return .handled
        case .return where mods == .option:
            // ⌥↩: the name's file or the hit's line as a reference in the
            // prompt; nothing is sent.
            guard files.grepHasSelection else { return .ignored }
            files.addGrepSelection()
            return .handled
        case .escape where mods.isEmpty && model.fileTabInFront:
            files.showChat()
            return .handled
        default:
            return SingleKeys.handle(press.characters, modifiers: press.modifiers, model: model, scopes: [.files],
                                     firstResponder: NSApp.keyWindow?.firstResponder)
        }
    }
}

/// A section's head in the Search lens: its name in `section` on the text
/// line, a count or a button ending on the trailing text line; 12 above
/// (0 for the first in a list), 4 below. `LensSectionHead` without its 6
/// pt inset and with a view at its end.
struct SearchSectionHead<Trailing: View>: View {
    let title: String
    var top: CGFloat = 12
    @ViewBuilder var trailing: () -> Trailing

    var body: some View {
        HStack(spacing: Space.s2) {
            Text(verbatim: title).font(.style(.section)).lineLimit(1).truncationMode(.tail)
                .frame(maxWidth: .infinity, alignment: .leading)
                .accessibilityAddTraits(.isHeader)
            trailing()
        }
        .foregroundStyle(Palette.dim)
        .padding(.horizontal, FileSearchLens.inset)
        .padding(.top, top)
        .padding(.bottom, 4)
        .accessibilityElement(children: .contain)
    }
}

extension SearchSectionHead where Trailing == AnyView {
    /// A head with a count in `meta` at its end (none when empty).
    init(title: String, trailing: String = "", top: CGFloat = 12) {
        self.init(title: title, top: top) {
            AnyView(Group {
                if !trailing.isEmpty { Text(verbatim: trailing).font(.style(.meta)).monospacedDigit().fixedSize() }
            })
        }
    }
}

/// Aa, .* and “changed only”: small toggles at the field's
/// end, the one that is on in `ink` on `fill-2`.
struct GrepOptions: View {
    @Environment(AppModel.self) private var model

    var body: some View {
        @Bindable var files = model.files
        HStack(spacing: 2) {
            GrepOption(label: "Aa", help: String(localized: "Match Case", comment: "Files: ⇧⌘F option"), on: $files.grepCase)
            GrepOption(label: ".*", help: String(localized: "Regular Expression", comment: "Files: ⇧⌘F option"), on: $files.grepRegex)
            GrepOption(label: String(localized: "changed only", comment: "Files: ⇧⌘F option"), help: nil, on: $files.grepChangedOnly)
        }
        .fixedSize()
    }
}

private struct GrepOption: View {
    let label: String
    let help: String?
    @Binding var on: Bool

    var body: some View {
        Button { on.toggle() } label: {
            Text(verbatim: label)
                .font(.style(.meta))
                .foregroundStyle(on ? Palette.ink : Palette.dim)
                .padding(.horizontal, 5)
                .frame(height: 18)
                .background(on ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: 4))
                .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(on ? Palette.lineStrong : Palette.line, lineWidth: 1))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .help(Text(verbatim: help ?? label))
        .accessibilityLabel(Text(verbatim: help ?? label))
        .accessibilityAddTraits(on ? [.isButton, .isSelected] : .isButton)
    }
}

/// A file whose name matches (File names): `doc` on the text
/// line, the name on the name line (36) with the match underlined in
/// `ink`, its repo and folder in `meta`; at its end the agent's eye, +/−
/// and git's letter, as ⌘P's rows and the tree carry them.
struct GrepNameRow: View {
    let entry: FileEntry
    var match = GrepMatch()
    let selected: Bool
    var focused = false

    var body: some View {
        let dir = (entry.path as NSString).deletingLastPathComponent
        let letter = Self.letter(entry.status)
        HStack(spacing: 6) {
            Image(systemName: "doc").font(.system(size: 11)).foregroundStyle(Palette.dim).frame(width: 14)
            Text(GrepHitRow.underlined(entry.name, match.ranges(in: entry.name)))
                .font(.style(.body))
                .lineLimit(1).truncationMode(.middle).layoutPriority(1)
            Text(verbatim: [entry.repo, dir].filter { !$0.isEmpty }.joined(separator: "/"))
                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.head)
            Spacer(minLength: 6)
            HStack(spacing: 6) {
                if entry.read || entry.stale { ReadMark(stale: entry.stale) }
                if entry.added > 0 || entry.deleted > 0 { LineCounts(stat: FileStat(path: entry.path, added: entry.added, deleted: entry.deleted)) }
            }
            if !letter.isEmpty {
                Text(verbatim: letter).font(.style(.meta)).foregroundStyle(Palette.dim).frame(minWidth: 10, alignment: .trailing)
            }
        }
        .padding(.horizontal, FileSearchLens.inset)
        .frame(height: FileTreeView.rowH)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(selected ? (focused ? Palette.fill2 : Palette.fill1) : .clear, in: RoundedRectangle(cornerRadius: 7))
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: voice))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("files.search.name")
    }

    /// git's letter as the rows show it: untracked is U, ignored none.
    static func letter(_ status: String) -> String {
        guard !status.isEmpty, status != "!" else { return "" }
        return status == "?" ? "U" : String(status.prefix(1))
    }

    /// “tax.ts in web/src/cart, modified, 12 added, 3 removed, in the agent's context”.
    var voice: String {
        var parts = [entry.name]
        let dir = [entry.repo, (entry.path as NSString).deletingLastPathComponent].filter { !$0.isEmpty }.joined(separator: "/")
        if !dir.isEmpty { parts[0] += " " + String(localized: "in \(dir)", comment: "File tree for VoiceOver: the folder of a file") }
        if let w = FileTreeView.letterWord(Self.letter(entry.status)) { parts.append(w) }
        if entry.added > 0 { parts.append(String(localized: "\(entry.added) added", comment: "Header chip for VoiceOver")) }
        if entry.deleted > 0 { parts.append(String(localized: "\(entry.deleted) removed", comment: "Header chip for VoiceOver")) }
        if entry.stale {
            parts.append(String(localized: "changed since the agent last saw it", comment: "File tree for VoiceOver"))
        } else if entry.read {
            parts.append(String(localized: "in the agent's context", comment: "File tree for VoiceOver"))
        }
        return parts.joined(separator: ", ")
    }
}

/// A file of the hits: the chevron on the text line, `doc`
/// on the name line (36), the name in medium after it, its repo and
/// folder in `meta`, the count. A click folds it.
struct GrepFileRow: View {
    let group: GrepGroup
    let folded: Bool
    let selected: Bool
    var focused = false

    var body: some View {
        let dir = (group.path as NSString).deletingLastPathComponent
        HStack(spacing: 6) {
            Image(systemName: folded ? "chevron.right" : "chevron.down")
                .font(.system(size: 9, weight: .semibold)).foregroundStyle(Palette.dim)
                .frame(width: 14)
            Image(systemName: "doc").font(.system(size: 11)).foregroundStyle(Palette.dim).frame(width: 14)
            Text(verbatim: group.name).font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                .lineLimit(1).truncationMode(.middle).layoutPriority(1)
            Text(verbatim: [group.repo, dir].filter { !$0.isEmpty }.joined(separator: "/"))
                .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.head)
            Spacer(minLength: 6)
            Text(verbatim: "\(group.hits.count)").font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit().fixedSize()
        }
        .padding(.horizontal, FileSearchLens.inset)
        .frame(height: FileTreeView.rowH)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(selected ? (focused ? Palette.fill2 : Palette.fill1) : .clear, in: RoundedRectangle(cornerRadius: 7))
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: "\(group.name), \(group.path), \(group.hits.count)"))
        .accessibilityValue(folded ? Text("collapsed", comment: "Files: a folded file of the Search lens for VoiceOver")
            : Text("expanded", comment: "Files: an open file of the Search lens for VoiceOver"))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
    }
}

/// A hit: the line number right-aligned in a 34 pt column
/// from the text line, 11 pt `dim`; the line in SF Mono 12 without its
/// indent on its file's name line (56), the matches underlined in `ink`,
/// and pulled to the front when the line is long.
struct GrepHitRow: View {
    let hit: GrepHit
    var match = GrepMatch()
    let selected: Bool
    var focused = false

    var body: some View {
        HStack(spacing: 6) {
            Text(verbatim: "\(hit.line)")
                .font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit()
                .frame(width: 34, alignment: .trailing)
            Text(Self.line(hit.text, match: match))
                .font(.style(.code))
                .lineLimit(1).truncationMode(.tail)
        }
        .padding(.horizontal, FileSearchLens.inset)
        .frame(height: FileTreeView.rowH)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(selected ? (focused ? Palette.fill2 : Palette.fill1) : .clear, in: RoundedRectangle(cornerRadius: 7))
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text("Line \(hit.line): \(hit.text.trimmingCharacters(in: .whitespaces))", comment: "Files: a hit of the Search lens for VoiceOver"))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityIdentifier("files.search.hit")
    }

    /// The line as the row shows it (`GrepMatch.excerpt`): `ink`, the
    /// matches underlined.
    static func line(_ text: String, match: GrepMatch) -> AttributedString {
        let (shown, matches) = match.excerpt(text)
        return underlined(shown, matches)
    }

    /// `text` in `ink`, `matches` (in order) underlined: one match style
    /// for hits and names.
    static func underlined(_ text: String, _ matches: [Range<String.Index>]) -> AttributedString {
        var out = AttributedString()
        var at = text.startIndex
        func add(_ s: Substring, underline: Bool) {
            var run = AttributedString(String(s))
            run.foregroundColor = Palette.ink
            if underline { run.underlineStyle = .single }
            out.append(run)
        }
        for r in matches where r.lowerBound >= at {
            add(text[at..<r.lowerBound], underline: false)
            add(text[r], underline: true)
            at = r.upperBound
        }
        add(text[at...], underline: false)
        return out
    }
}

/// A search from before (nothing typed): the words in mono on the text
/// line, how it went on the trailing side (“7 results · 3 files”,
/// “changed only · 1 result”, “.* · 4 results · 2 files”). Under the
/// pointer `fill-1` and an × (`xmark.circle.fill`, `faint`) at its end
/// that removes it. A click runs it again.
struct RecentSearchRow: View {
    let search: RecentSearch
    let selected: Bool
    var hovered = false
    var run: () -> Void = {}
    var remove: () -> Void = {}

    var body: some View {
        HStack(spacing: Space.s2) {
            Text(verbatim: search.query).font(.style(.code)).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
            Spacer(minLength: Space.s2)
            HStack(spacing: 6) {
                Text(verbatim: meta).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).fixedSize()
                if hovered {
                    Button(action: remove) {
                        Image(systemName: "xmark.circle.fill").font(.system(size: 11)).foregroundStyle(Palette.faint)
                            .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .help(Text("Remove", comment: "⇧⌘F: the × on a recent search"))
                    .accessibilityIdentifier("files.search.removeRecent")
                }
            }
        }
        .padding(.horizontal, FileSearchLens.inset)
        .frame(height: FileTreeView.rowH)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(selected ? Palette.fill2 : (hovered ? Palette.fill1 : .clear), in: RoundedRectangle(cornerRadius: 7))
        .contentShape(Rectangle())
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: search.query + ", " + voice))
        .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction(named: Text("Search Again", comment: "⇧⌘F: VoiceOver action on a recent search")) { run() }
        .accessibilityAction(named: Text("Remove", comment: "⇧⌘F: the × on a recent search")) { remove() }
        .accessibilityIdentifier("files.search.recent")
    }

    var meta: String {
        let results = search.results == 1 ? String(localized: "1 result", comment: "⇧⌘F: a recent search found one hit")
            : String(localized: "\(search.results) results", comment: "⇧⌘F: a recent search found hits")
        var parts: [String] = []
        if search.regex { parts.append(".*") }
        if search.matchCase { parts.append("Aa") }
        if search.changedOnly { return (parts + [String(localized: "changed only", comment: "Files: ⇧⌘F option"), results]).joined(separator: " · ") }
        let files = search.files == 1 ? String(localized: "1 file", comment: "⇧⌘F: a recent search, one file")
            : String(localized: "\(search.files) files", comment: "⇧⌘F: a recent search, in files")
        return (parts + [results, files]).joined(separator: " · ")
    }

    /// “7 results in 3 files” for VoiceOver (the row's own words else).
    private var voice: String {
        guard !search.changedOnly, !search.regex, !search.matchCase else { return meta }
        return String(localized: "\(search.results) results in \(search.files) files", comment: "Files: ⇧⌘F count")
    }
}
