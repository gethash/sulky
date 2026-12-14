import SulkyKit
import SwiftUI

/// The composer's lists at the caret (ReferencePopover):
/// `/` commands, `@` references, ⌃R prompts and the `#` target. A head
/// names the list and how it ranks, a foot says the keys; the selected
/// row on `fill-2`. The text view keeps focus: ↑↓ ↩ ⇥ Esc reach the list
/// through it, a click picks too.
struct ReferencePopover: View {
    let composer: ComposerModel

    var body: some View {
        if let app = composer.app {
            lists.environment(app)
        }
    }

    private var lists: some View {
        VStack(alignment: .leading, spacing: 0) {
            switch composer.popover {
            case .commands: CommandList(composer: composer)
            case .references: ReferenceList(composer: composer)
            case .history: HistoryList(composer: composer)
            case .memory: MemoryList(composer: composer)
            case nil: EmptyView()
            }
        }
        .frame(width: width, alignment: .leading)
        .background(Palette.raised)
    }

    private var width: CGFloat {
        switch composer.popover {
        case .references, .history: 600
        default: 420
        }
    }
}

/// The popover's head: what the list is, on the trailing side how it ranks.
struct PopoverHead: View {
    let title: String
    var trailing = ""

    var body: some View {
        HStack {
            Text(verbatim: title)
            Spacer(minLength: Space.s2)
            if !trailing.isEmpty { Text(verbatim: trailing) }
        }
        .font(.style(.section)).foregroundStyle(Palette.dim)
        .padding(.horizontal, 12).padding(.top, 10).padding(.bottom, 4)
    }
}

/// The popover's foot under a hairline: the keys.
struct PopoverFoot: View {
    let text: String

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Rectangle().fill(Palette.line).frame(height: 0.5)
            Text(verbatim: text).font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.horizontal, 12).padding(.vertical, 6)
        }
    }
}

/// A section's head inside a list (“Terminals and lines”).
private struct PopoverSection: View {
    let title: String

    var body: some View {
        Text(verbatim: title).font(.style(.meta)).foregroundStyle(Palette.dim)
            .padding(.horizontal, 12).padding(.top, 8).padding(.bottom, 2)
    }
}

/// A 28 pt row; selected on `fill-2`, radius 7.
private struct PopoverRow<Content: View>: View {
    let selected: Bool
    let pick: () -> Void
    @ViewBuilder let content: () -> Content

    var body: some View {
        Button(action: pick) {
            HStack(spacing: Space.s2) { content() }
                .padding(.horizontal, 8)
                .frame(minHeight: 28)
                .background(selected ? Palette.fill2 : .clear, in: RoundedRectangle(cornerRadius: 7))
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .padding(.horizontal, 4)
        .accessibilityAddTraits(selected ? .isSelected : [])
    }
}

/// The matched letters of a name in 600 (case-insensitive, in order).
func matched(_ name: String, _ query: String) -> Text {
    guard !query.isEmpty else { return Text(verbatim: name) }
    var runs = TextRuns()
    var q = query.lowercased()[...]
    for ch in name {
        if let f = q.first, String(ch).lowercased() == String(f) {
            runs.add(String(ch), Palette.ink, font: .system(size: 13, weight: .semibold))
            q = q.dropFirst()
        } else {
            runs.add(String(ch), Palette.ink)
        }
    }
    return runs.text
}

// MARK: - Lists

private struct CommandList: View {
    let composer: ComposerModel
    @Environment(AppModel.self) private var model

    var body: some View {
        let s = model.session
        let matches = CommandSuggestions.matches(prefix: composer.text, commands: s.commands)
        let harness: String = harnessName(s.session?.harness ?? "")
        // Typed apart: inline the two branches took the type checker too long.
        let title: String = harness.isEmpty ? String(localized: "Commands and skills", comment: "Composer: the slash command list's head")
                                            : String(localized: "Commands and skills · \(harness)", comment: "Composer: the slash command list's head")
        PopoverHead(title: title)
        ForEach(Array(matches.enumerated()), id: \.element.name) { i, c in
            row(i, c)
        }
        PopoverFoot(text: String(localized: "⇥ completes · ↑↓ choose", comment: "Composer: keys of the slash command list"))
    }

    private func row(_ i: Int, _ c: AgentCommand) -> some View {
        PopoverRow(selected: i == composer.popoverIndex, pick: { composer.choose(i); Task { await composer.pick() } }) {
            Text(verbatim: "/" + c.name).font(.style(.code)).foregroundStyle(Palette.ink)
            Text(verbatim: c.description).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
            Spacer(minLength: 0)
        }
    }
}

private struct ReferenceList: View {
    let composer: ComposerModel
    @Environment(AppModel.self) private var model

    var body: some View {
        let rows = composer.references
        let query = composer.referenceRange.map { _ in ComposerPrefix.reference(in: composer.text, caret: composer.selection.location)?.query ?? "" } ?? ""
        PopoverHead(title: String(localized: "Files · \(model.row(for: composer.ref)?.workspace.displayTitle ?? composer.ref)", comment: "Reference list head"),
                    trailing: String(localized: "fuzzy · changed and read first", comment: "Reference list head: how it ranks"))
        if rows.isEmpty {
            Text("No match", comment: "Reference list: nothing found").font(.style(.meta)).foregroundStyle(Palette.dim)
                .padding(.horizontal, 12).padding(.vertical, 6)
        }
        ForEach(Array(rows.enumerated()), id: \.element.id) { i, r in
            if r.section == .terminals, i == 0 || rows[i - 1].section != .terminals {
                PopoverSection(title: String(localized: "Terminals and lines", comment: "Reference list section"))
            }
            PopoverRow(selected: i == composer.popoverIndex, pick: { composer.choose(i); Task { await composer.pick() } }) {
                Image(systemName: r.symbol).font(.system(size: 12)).foregroundStyle(Palette.dim).frame(width: 16)
                matched(r.name, query).lineLimit(1)
                Text(verbatim: r.folder).font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1).truncationMode(.head)
                Spacer(minLength: Space.s2)
                if r.read {
                    Image(systemName: "eye").font(.system(size: 11)).foregroundStyle(Palette.dim)
                        .accessibilityLabel(Text("in the agent's context", comment: "Reference list: VoiceOver"))
                }
                if r.added > 0 || r.deleted > 0 {
                    Text(verbatim: "+\(r.added) −\(r.deleted)").font(.style(.meta)).foregroundStyle(Palette.dim)
                        .accessibilityLabel(Text("\(r.added) lines added, \(r.deleted) removed", comment: "Reference list: VoiceOver for “+6 −4”"))
                }
                if !r.detail.isEmpty { Text(verbatim: r.detail).font(.style(.meta)).foregroundStyle(Palette.dim) }
            }
        }
        PopoverFoot(text: String(localized: "↑↓ choose · ↩ insert · ⇥ completes the path · ⌥↩ inserts the folder", comment: "Reference list foot"))
    }
}

struct HistoryList: View {
    let composer: ComposerModel
    @Environment(AppModel.self) private var model

    var body: some View {
        let search = composer.search
        let project = model.row(for: composer.ref).map { $0.project.name.isEmpty ? $0.project.id : $0.project.name } ?? ""
        HStack(spacing: Space.s2) {
            Image(systemName: "magnifyingglass").foregroundStyle(Palette.dim)
            TextRuns().adding(search.query, Palette.ink).adding("|", Palette.dim).text
            Spacer()
            Text(verbatim: "⌃R").font(.style(.meta)).foregroundStyle(Palette.dim)
        }
        .padding(.horizontal, 12).frame(height: 32)
        .background(Palette.fill1, in: RoundedRectangle(cornerRadius: 8))
        .padding(8)
        .accessibilityElement(children: .combine)
        .accessibilityLabel(Text("Search your prompts, \(search.query)", comment: "Prompt search: VoiceOver"))
        let mine = search.mine
        let others = search.others
        if search.hits.isEmpty {
            (search.loading ? Text("Searching…", comment: "Prompt search: loading") : Text("No prompts found", comment: "Prompt search: nothing found"))
                .font(.style(.meta)).foregroundStyle(Palette.dim).padding(.horizontal, 12).padding(.vertical, 6)
        }
        if !mine.isEmpty { PopoverSection(title: model.row(for: composer.ref)?.workspace.displayTitle ?? composer.ref) }
        ForEach(Array(mine.enumerated()), id: \.element.id) { i, h in row(h, index: i) }
        if !others.isEmpty {
            PopoverSection(title: search.everyProject ? String(localized: "Every project", comment: "Prompt search section")
                                                   : String(localized: "Other workspaces in \(project)", comment: "Prompt search section"))
        }
        ForEach(Array(others.enumerated()), id: \.element.id) { i, h in row(h, index: mine.count + i) }
        PopoverFoot(text: String(localized: "↩ puts it in the composer · ⌃R again: every project · ↑ alone walks this workspace's prompts", comment: "Prompt search foot"))
    }

    private func row(_ h: PromptHit, index: Int) -> some View {
        PopoverRow(selected: index == composer.popoverIndex, pick: { composer.choose(index); Task { await composer.pick() } }) {
            highlighted(h).lineLimit(1).truncationMode(.tail)
            Spacer(minLength: Space.s2)
            Text(verbatim: HistoryList.meta(h))
                .font(.style(.meta)).foregroundStyle(Palette.dim).fixedSize()
        }
    }

    /// “turn 7 · 14:02” for this session's prompts, the
    /// workspace and age for others'.
    static func meta(_ h: PromptHit) -> String {
        guard h.mine else { return "\(h.workspace) · \(age(since: h.ts))" }
        let time = clockTime(unixSeconds: h.ts / 1000)
        guard h.turn > 0 else { return time }
        return String(localized: "turn \(h.turn) · \(time)", comment: "Prompt search: the turn a prompt began and when, e.g. “turn 7 · 14:02”")
    }

    /// The snippet with the matched ranges in 600 (offsets in code points).
    private func highlighted(_ h: PromptHit) -> Text {
        let scalars = Array(h.snippet.unicodeScalars)
        var runs = TextRuns()
        var at = 0
        func add(_ from: Int, _ to: Int, bold: Bool) {
            guard to > from else { return }
            var v = String.UnicodeScalarView()
            v.append(contentsOf: scalars[from..<to])
            runs.add(String(v).replacingOccurrences(of: "\n", with: " "), Palette.ink, font: bold ? .system(size: 13, weight: .semibold) : nil)
        }
        for r in h.highlights.sorted(by: { $0.from < $1.from }) {
            let from = max(at, min(scalars.count, r.from)), to = max(from, min(scalars.count, r.to))
            add(at, from, bold: false)
            add(from, to, bold: true)
            at = to
        }
        add(at, scalars.count, bold: false)
        return runs.text
    }
}

private struct MemoryList: View {
    let composer: ComposerModel

    var body: some View {
        PopoverHead(title: String(localized: "Remember it in", comment: "Composer: # target list head"))
        ForEach(Array(composer.memoryTargets.enumerated()), id: \.element.id) { i, t in
            PopoverRow(selected: i == composer.popoverIndex, pick: { composer.choose(i); Task { await composer.pick() } }) {
                TextRuns().adding(t.title + " · ", Palette.ink).adding(t.file, Palette.ink, font: .style(.code)).text
                Spacer(minLength: Space.s2)
                Text(verbatim: t.detail).font(.style(.meta)).foregroundStyle(Palette.dim)
            }
        }
        PopoverFoot(text: String(localized: "↑↓ choose · ↩ adds · Esc keeps the line", comment: "Composer: # target list foot"))
    }
}
