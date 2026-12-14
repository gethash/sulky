import SulkyKit
import SwiftUI

/// The agent's plan (ACP `plan`, `Session.plan`) pinned above the activity
/// line while a turn runs: each entry with its status – a
/// check when done (dim), a dot while in progress, a ring before –, at most
/// six, then “+N more”. A markdown plan (`Session.plan_markdown`: Claude's
/// plan mode, Codex' plan review) stands above the checklist, collapsed to
/// its first heading behind a disclosure, with Read Plan at its trailing
/// end (the Plan window). The line stays after the plan was decided,
/// naming how it ended, until a newer plan replaces it.
struct PlanList: View {
    let entries: [PlanEntry]
    var markdown = ""
    /// How the plan ended (“approved 14:02”), after the “· 21 lines”.
    var outcome: String? = nil
    /// Opens the plan in its own window; nil: no Read Plan.
    var read: (() -> Void)? = nil
    @State private var expanded: Bool

    static let visible = 6
    /// The expanded markdown plan scrolls past this height.
    static let markdownHeight: CGFloat = 220

    init(entries: [PlanEntry], markdown: String = "", outcome: String? = nil, read: (() -> Void)? = nil, expanded: Bool = false) {
        self.entries = entries
        self.markdown = markdown
        self.outcome = outcome
        self.read = read
        _expanded = State(initialValue: expanded)
    }

    /// The checklist shows while a turn runs; a markdown plan also after
    /// its decision, as the session's last plan, until a newer one
    /// replaces it.
    static func shows(_ s: Session, turnRunning: Bool) -> Bool {
        (turnRunning && !s.plan.isEmpty) || PlanReader.plan(of: s) != nil
    }

    /// A markdown plan's title (its first heading, else its first line,
    /// without the marks) and the lines after it.
    nonisolated static func outline(_ md: String) -> (title: String, rest: [String]) {
        let o = PlanReader.outline(md)
        return (o.title, o.rest)
    }

    /// A Markdown heading's text (“## Steps” → “Steps”); nil for other lines.
    nonisolated static func heading(_ line: String) -> String? { PlanReader.heading(line) }

    /// What shows: the first in-progress or pending entries keep their
    /// place, so the window slides past finished ones when the plan is long.
    static func rows(_ entries: [PlanEntry]) -> (shown: [PlanEntry], more: Int) {
        guard entries.count > visible else { return (entries, 0) }
        let firstOpen = entries.firstIndex { $0.status != PlanStatus.completed } ?? entries.count - visible
        let start = max(0, min(firstOpen - 1, entries.count - visible))
        let shown = Array(entries[start..<start + visible])
        return (shown, entries.count - visible)
    }

    var body: some View {
        let (shown, more) = Self.rows(entries)
        VStack(alignment: .leading, spacing: 2) {
            if !markdown.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { markdownPlan }
            ForEach(Array(shown.enumerated()), id: \.offset) { _, e in
                HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                    mark(e.status).frame(width: 12)
                    Text(verbatim: e.content)
                        .foregroundStyle(e.status == PlanStatus.completed ? Palette.dim : Palette.ink)
                        .lineLimit(1)
                        .truncationMode(.tail)
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: "\(e.content), \(Self.statusWord(e.status))"))
            }
            if more > 0 {
                Text("+\(more) more", comment: "Plan list: entries not shown")
                    .foregroundStyle(Palette.dim)
                    .padding(.leading, 12 + Space.s2)
            }
        }
        .font(.style(.meta))
        .frame(maxWidth: .infinity, alignment: .leading)
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("The agent's plan", comment: "Plan list: VoiceOver"))
    }

    /// The markdown plan: a disclosure with its title; open, the rest of
    /// it, headings in 600, the rest as inline Markdown.
    private var markdownPlan: some View {
        let (title, rest) = Self.outline(markdown)
        return VStack(alignment: .leading, spacing: 2) {
            HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                Button { withAnimation(.snappy(duration: 0.15)) { expanded.toggle() } } label: {
                    HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
                        Image(systemName: expanded ? "chevron.down" : "chevron.right")
                            .font(.system(size: 9, weight: .semibold)).foregroundStyle(Palette.dim).frame(width: 12)
                        Text(verbatim: title).foregroundStyle(Palette.ink).lineLimit(1).truncationMode(.tail)
                        if !expanded, !rest.isEmpty {
                            Text("· \(rest.count) lines", comment: "Plan list: the lines of a collapsed markdown plan")
                                .foregroundStyle(Palette.dim).fixedSize()
                        }
                        if !expanded, let outcome {
                            Text(verbatim: "· " + outcome).foregroundStyle(Palette.dim).fixedSize()
                        }
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .disabled(rest.isEmpty)
                .accessibilityLabel(Text("The agent's plan: \(title)", comment: "Plan list: VoiceOver for a markdown plan"))
                .accessibilityValue(expanded ? Text("expanded", comment: "Plan list: VoiceOver") : Text("collapsed", comment: "Plan list: VoiceOver"))
                Spacer(minLength: Space.s2)
                if let read {
                    Button(action: read) {
                        HStack(spacing: 4) {
                            Image(systemName: "arrow.up.forward.app")
                            Text("Read Plan", comment: "Approve plan card, row menu and plan line: open the plan in its own window")
                        }
                        .fontWeight(.medium).foregroundStyle(Palette.ink)
                    }
                    .buttonStyle(.plain)
                    .accessibilityIdentifier("plan.readPlan")
                }
            }
            if expanded, !rest.isEmpty {
                ScrollView {
                    VStack(alignment: .leading, spacing: 2) {
                        ForEach(Array(rest.enumerated()), id: \.offset) { _, line in
                            if let h = Self.heading(line) {
                                Text(verbatim: h).fontWeight(.semibold).foregroundStyle(Palette.ink)
                            } else {
                                Text(Sulky.markdown(line)).foregroundStyle(Palette.ink)
                            }
                        }
                    }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .textSelection(.enabled)
                }
                .frame(maxHeight: Self.markdownHeight)
                .fixedSize(horizontal: false, vertical: true)
                .padding(.leading, 12 + Space.s2)
            }
        }
    }

    @ViewBuilder private func mark(_ status: String) -> some View {
        switch status {
        case PlanStatus.completed:
            Image(systemName: "checkmark").font(.system(size: 9, weight: .semibold)).foregroundStyle(Palette.dim)
        case PlanStatus.inProgress:
            Dot(color: Palette.ink, size: 7)
        default:
            Dot(color: Palette.faint, size: 7, hollow: true)
        }
    }

    static func statusWord(_ status: String) -> String {
        switch status {
        case PlanStatus.completed: String(localized: "done", comment: "Plan list: an entry's status for VoiceOver")
        case PlanStatus.inProgress: String(localized: "in progress", comment: "Plan list: an entry's status for VoiceOver")
        default: String(localized: "to do", comment: "Plan list: an entry's status for VoiceOver")
        }
    }
}

/// `PlanEntry.status` as ACP sends it.
enum PlanStatus {
    static let pending = "pending"
    static let inProgress = "in_progress"
    static let completed = "completed"
}
