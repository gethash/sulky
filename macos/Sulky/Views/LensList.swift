import AppKit
import SulkyKit
import SwiftUI

/// The rows of the Changes and Agent lenses as one
/// keyboard list: ↑↓ move the selection over every row of every section,
/// ↩ opens it as a tab (a single click: a preview tab; a double click
/// keeps it), ⌥↩ adds its file to the prompt, Space shows its file in
/// Quick Look (again: closes it), Esc brings Chat back in front of a tab,
/// `1`–`4` switch lenses (single keys). `items` are the
/// selectable rows in their order; the content draws them with
/// `LensRow`, which reads the selection and the click from here.
struct LensList<Content: View>: View {
    @Environment(AppModel.self) private var model
    let items: [LensItem]
    let label: Text
    @ViewBuilder let content: () -> Content
    @FocusState private var focused: Bool
    @State private var quickLook: URL?

    var body: some View {
        let files = model.files
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 1) { content() }
                    // Rows from one surface line to the other;
                    // the list ends 8 above the foot.
                    .padding(.horizontal, Layout.lensSurface)
                    .padding(.bottom, Space.s2)
            }
            .focusable()
            .focusEffectDisabled()
            .focused($focused)
            .onKeyPress(phases: .down) { press in key(press, proxy: proxy) }
            .environment(\.lensActivate, LensActivate { item, keep in
                focused = true
                files.lensSelected = item.id
                files.openTab(item.tab, keep: keep)
            })
            .environment(\.lensFocused, focused)
        }
        .quickLookPreview($quickLook)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(label)
    }

    private func key(_ press: KeyPress, proxy: ScrollViewProxy) -> KeyPress.Result {
        let files = model.files
        let mods = press.modifiers.intersection([.command, .option, .control, .shift])
        switch press.key {
        case .upArrow where mods.isEmpty, .downArrow where mods.isEmpty:
            guard let next = LensItem.step(items, from: files.lensSelected, by: press.key == .upArrow ? -1 : 1) else { return .ignored }
            files.lensSelected = next.id
            proxy.scrollTo(next.id)
            return .handled
        case .return where mods.isEmpty:
            guard let item = items.first(where: { $0.id == files.lensSelected }) else { return .ignored }
            files.openTab(item.tab, keep: false)
            return .handled
        case .return where mods == .option:
            // ⌥↩: the selected file as a reference in the prompt; nothing is sent.
            guard let r = items.first(where: { $0.id == files.lensSelected })?.reference else { return .ignored }
            files.addReference(r)
            return .handled
        case .space where mods.isEmpty:
            // Space again closes it, as in Finder and the All lens.
            if quickLook != nil {
                quickLook = nil
                return .handled
            }
            let item = items.first(where: { $0.id == files.lensSelected })
            // The daemon's machine: fetched, then looked at (board 611).
            if !model.filesAreLocal, let tab = item?.tab, let path = tab.path {
                return model.quickLookRemote(repoPath: tab.repo, path: path) ? .handled : .ignored
            }
            guard let url = item?.quickLookURL(remote: !model.filesAreLocal) else { return .ignored }
            quickLook = url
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

/// What a click on a lens row does: select it and open its tab.
struct LensActivate {
    let run: (LensItem, Bool) -> Void
    init(_ run: @escaping (LensItem, Bool) -> Void) { self.run = run }
}

extension EnvironmentValues {
    @Entry var lensActivate: LensActivate?
    @Entry var lensFocused = false
}

/// One selectable row of a lens: 24 pt, `fill-2` when selected, a click
/// opens a preview tab and a double click keeps it.
struct LensRow<Content: View>: View {
    /// Passed in, not read from the environment: a lazy list may update
    /// a row it has detached, and that row has no environment then.
    let model: AppModel
    @Environment(\.lensActivate) private var activate
    @Environment(\.lensFocused) private var focused
    let item: LensItem
    let voice: String
    /// From the fill's edge to the first mark: the icon on the text line,
    /// the name on the name line 20 further.
    var leading: CGFloat = Layout.lensText - Layout.lensSurface
    /// 24, or `row-commit` for History's commits.
    var height: CGFloat = 24
    /// Drawn from the text line at the row's leading edge, behind the
    /// content and over the selection (History's graph).
    var underlay: AnyView? = nil
    /// The row's own menu instead of the file menu (History's commits).
    var menu: AnyView? = nil
    @ViewBuilder let content: () -> Content

    var body: some View {
        let selected = model.files.lensSelected == item.id
        HStack(spacing: 6) { content() }
            .padding(.leading, leading)
            .padding(.trailing, Layout.lensText - Layout.lensSurface)
            .frame(height: height)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(alignment: .leading) {
                if let underlay { underlay.padding(.leading, Layout.lensText - Layout.lensSurface) }
            }
            .background(selected ? (focused ? Palette.fill2 : Palette.fill1) : .clear, in: RoundedRectangle(cornerRadius: 7))
            .contentShape(Rectangle())
            .onTapGesture {
                // The second click of a double click keeps the tab.
                activate?.run(item, (NSApp.currentEvent?.clickCount ?? 1) >= 2)
            }
            .id(item.id)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: voice))
            .accessibilityAddTraits(selected ? [.isButton, .isSelected] : .isButton)
            .accessibilityAction { activate?.run(item, false) }
            .contextMenu {
                if let menu {
                    menu
                } else if let r = item.reference {
                    Button { model.files.addReference(r) } label: { Text("Add to Prompt", comment: "File tree menu") }
                    Button { model.files.openTab(item.tab, keep: true) } label: { Text("Open in a Tab", comment: "Files sidebar: keep a file's tab open") }
                }
            }
    }
}

/// A section's head in a lens (`fs-sec`): its name in `section`, a count
/// on the trailing side in 400; 12 above and 4 below, the first in a list
/// 0 above.
struct LensSectionHead: View {
    let title: String
    var trailing = ""
    var top: CGFloat = Space.s3

    var body: some View {
        // 8 pt between title and count (`fs-sec`'s gap), no Spacer: it
        // would add the gap twice and cut a subagent's task short.
        HStack(spacing: Space.s2) {
            Text(verbatim: title).font(.style(.section)).lineLimit(1).truncationMode(.tail)
                .frame(maxWidth: .infinity, alignment: .leading)
            if !trailing.isEmpty { Text(verbatim: trailing).font(.style(.meta)).fixedSize() }
        }
        .foregroundStyle(Palette.dim)
        .padding(.horizontal, Layout.lensText - Layout.lensSurface)
        .padding(.top, top)
        .padding(.bottom, Space.s1)
        .accessibilityAddTraits(.isHeader)
    }
}

/// A file's name and folder in a lens row: the name in 13 (struck through
/// and dim when deleted), the folder in `meta` beside it.
struct LensFileName: View {
    let path: String
    var deleted = false

    var body: some View {
        let name = (path as NSString).lastPathComponent
        let folder = (path as NSString).deletingLastPathComponent
        Text(verbatim: name)
            .font(.style(.body))
            .foregroundStyle(deleted ? Palette.dim : Palette.ink)
            .strikethrough(deleted)
            .lineLimit(1)
            .truncationMode(.middle)
            .layoutPriority(1)
        if !folder.isEmpty {
            Text(verbatim: folder).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.head)
        }
    }
}

/// What the agent knows of a file, as the rows mark it: the eye when it
/// read it, `eye.trianglebadge` when the file changed since.
struct ReadMark: View {
    let stale: Bool

    var body: some View {
        Image(systemName: stale ? "eye.trianglebadge.exclamationmark" : "eye")
            .font(.system(size: 10))
            .foregroundStyle(stale ? Palette.dim : Palette.faint)
            .help(stale ? Text("changed since the agent last saw it", comment: "File tree for VoiceOver")
                        : Text("in the agent's context", comment: "File tree for VoiceOver"))
            .accessibilityHidden(true)
    }
}

/// “+12 −3” in `add` and `del`, digits aligned.
struct LineCounts: View {
    let stat: FileStat

    var body: some View {
        FileTreeRow.numberRuns(stat).text.font(.style(.meta)).monospacedDigit().fixedSize()
    }
}
