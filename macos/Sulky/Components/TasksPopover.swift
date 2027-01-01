import SulkyKit
import SwiftUI

/// The words of the agent's checklist, one place for the header chip, its
/// popover, the activity line and the workspace card (board 414).
enum TaskWords {
    static var title: String {
        String(localized: "Tasks", comment: "The agent's checklist: the header chip, its popover and the workspace card")
    }

    /// “6 of 10”.
    static func count(_ progress: TaskProgress) -> String {
        String(localized: "\(progress.done) of \(progress.total)", comment: "Tasks: how many entries of the checklist are done")
    }

    /// “all 10 done”.
    static func allDone(_ progress: TaskProgress) -> String {
        String(localized: "all \(progress.total) done", comment: "Tasks: every entry of the checklist is done")
    }

    /// “step 7 of 10”: the entry the agent works on, in the activity line.
    static func step(_ step: Int, of total: Int) -> String {
        String(localized: "step \(step) of \(total)", comment: "Activity line: the checklist entry the agent works on, of all of them")
    }

    /// The chip's text after “Tasks”: “6/10”, “10/10 done”.
    static func chipCount(_ progress: TaskProgress) -> String {
        let fraction = "\(progress.done)/\(progress.total)"
        return progress.allDone ? fraction + " " + String(localized: "done", comment: "Tasks chip: every entry is done, after “10/10”") : fraction
    }

    /// “Tasks, 6 of 10 done”.
    static func spoken(_ progress: TaskProgress) -> String {
        String(localized: "Tasks, \(progress.done) of \(progress.total) done", comment: "Header chip for VoiceOver: the checklist's progress")
    }

    /// An entry's status for VoiceOver.
    static func statusWord(_ status: String) -> String {
        switch status {
        case TaskProgress.completed: String(localized: "done", comment: "Plan list: an entry's status for VoiceOver")
        case TaskProgress.inProgress: String(localized: "in progress", comment: "Plan list: an entry's status for VoiceOver")
        default: String(localized: "to do", comment: "Plan list: an entry's status for VoiceOver")
        }
    }
}

/// The Tasks chip's popover: the agent's whole checklist with how far it
/// has come. Done entries are dim with a check, the open one has the ink
/// dot, the rest a faint ring (board 414).
struct TasksPopover: View {
    let entries: [PlanEntry]

    /// The list scrolls past this height.
    static let maxHeight: CGFloat = 320

    var body: some View {
        let progress = TaskProgress(entries)
        VStack(alignment: .leading, spacing: Space.s3) {
            HStack(alignment: .firstTextBaseline, spacing: 5) {
                Text(verbatim: TaskWords.title).font(.style(.bodyMedium)).foregroundStyle(Palette.ink)
                Text(verbatim: "· " + (progress.allDone ? TaskWords.allDone(progress) : TaskWords.count(progress)))
                    .font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            .accessibilityElement(children: .combine)
            .accessibilityAddTraits(.isHeader)
            bar(progress)
            ScrollView {
                VStack(alignment: .leading, spacing: 6) {
                    ForEach(Array(entries.enumerated()), id: \.offset) { i, e in
                        row(e, open: i == progress.current)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(maxHeight: Self.maxHeight)
            .fixedSize(horizontal: false, vertical: true)
        }
        .foregroundStyle(Palette.ink)
        .padding(.horizontal, Space.s4)
        .padding(.vertical, 14)
        .frame(width: 330, alignment: .leading)
        .popoverTakesKeys()
        .accessibilityIdentifier("tasks.popover")
    }

    /// 3 pt: `fill-2` track, `ink` for what is done.
    private func bar(_ progress: TaskProgress) -> some View {
        let fraction = progress.total > 0 ? CGFloat(progress.done) / CGFloat(progress.total) : 0
        return Rectangle().fill(Palette.fill2)
            .frame(height: 3)
            .overlay(alignment: .leading) {
                GeometryReader { g in Rectangle().fill(Palette.ink).frame(width: g.size.width * fraction) }
            }
            .accessibilityHidden(true)
    }

    private func row(_ e: PlanEntry, open: Bool) -> some View {
        HStack(alignment: .firstTextBaseline, spacing: Space.s2) {
            mark(e.status, open: open).frame(width: 12)
            Text(verbatim: e.content)
                .font(.style(.meta))
                .foregroundStyle(e.status == TaskProgress.completed ? Palette.dim : Palette.ink)
                .fixedSize(horizontal: false, vertical: true)
                .frame(maxWidth: .infinity, alignment: .leading)
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: "\(e.content), \(TaskWords.statusWord(e.status))"))
    }

    @ViewBuilder private func mark(_ status: String, open: Bool) -> some View {
        if status == TaskProgress.completed {
            Image(systemName: "checkmark").font(.system(size: 9, weight: .semibold)).foregroundStyle(Palette.dim)
        } else if open {
            Dot(color: Palette.ink, size: 7)
        } else {
            Dot(color: Palette.faint, size: 7, hollow: true)
        }
    }
}
