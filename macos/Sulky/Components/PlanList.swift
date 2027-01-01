import SulkyKit
import SwiftUI

/// The agent's markdown plan (`Session.last_plan`: Claude's plan mode,
/// Codex' plan review): one line, collapsed to its first heading behind a
/// disclosure, with Read Plan at its trailing end (the Plan window) and how
/// it ended after the line count: the transcript row at the end of the turn
/// that made it. The live checklist (`Session.plan`) is the header's Tasks
/// chip (`TasksPopover`), not part of this view.
struct PlanList: View {
    var markdown = ""
    /// How the plan ended (“approved 14:02”), after the “· 21 lines”.
    var outcome: String? = nil
    /// Opens the plan in its own window; nil: no Read Plan.
    var read: (() -> Void)? = nil
    @State private var expanded: Bool

    /// The expanded markdown plan scrolls past this height.
    static let markdownHeight: CGFloat = 220

    init(markdown: String = "", outcome: String? = nil, read: (() -> Void)? = nil, expanded: Bool = false) {
        self.markdown = markdown
        self.outcome = outcome
        self.read = read
        _expanded = State(initialValue: expanded)
    }

    /// A markdown plan's title (its first heading, else its first line,
    /// without the marks) and the lines after it.
    nonisolated static func outline(_ md: String) -> (title: String, rest: [String]) {
        let o = PlanReader.outline(md)
        return (o.title, o.rest)
    }

    /// A Markdown heading's text (“## Steps” → “Steps”); nil for other lines.
    nonisolated static func heading(_ line: String) -> String? { PlanReader.heading(line) }

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            if !markdown.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty { markdownPlan }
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
}

/// `PlanEntry.status` as ACP sends it.
enum PlanStatus {
    static let pending = "pending"
    static let inProgress = TaskProgress.inProgress
    static let completed = TaskProgress.completed
}
