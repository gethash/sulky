import SulkyKit
import SwiftUI
import UniformTypeIdentifiers

/// Prompts waiting for the running turn to end, above the composer
/// (QueueList): one row each on `fill-1`, a grip, the number they go in,
/// the prompt in one line, ✕. Drag reorders, ⌫ on a focused row or ✕
/// removes without asking (it was not sent); the one being edited in the
/// field is marked.
struct QueueList: View {
    let prompts: [QueuedPrompt]
    var editing: String?
    var remove: (String) -> Void = { _ in }
    /// Moves a prompt before another one ("" = to the end).
    var move: (_ id: String, _ before: String) -> Void = { _, _ in }
    var edit: (String) -> Void = { _ in }

    var body: some View {
        if !prompts.isEmpty {
            Group {
                if prompts.count <= 3 {
                    VStack(alignment: .leading, spacing: Space.s2) { rows }
                } else {
                    ScrollViewReader { reader in
                        ScrollView {
                            LazyVStack(alignment: .leading, spacing: Space.s2) { rows }
                        }
                        .frame(maxHeight: 112)
                        .scrollBounceBehavior(.basedOnSize)
                        .accessibilityIdentifier("queue.scroll")
                        .onChange(of: editing, initial: true) { _, id in
                            if let id { reader.scrollTo(id) }
                        }
                    }
                }
            }
            .accessibilityElement(children: .contain)
            .accessibilityLabel(Text("Queued prompts, \(prompts.count)", comment: "QueueList: VoiceOver"))
        }
    }

    private var rows: some View {
        ForEach(Array(prompts.enumerated()), id: \.element.id) { i, p in
            row(i, p)
        }
    }

    /// One prompt, draggable to another place. The moves typed apart: as
    /// optional closures inline they took the type checker too long.
    private func row(_ i: Int, _ p: QueuedPrompt) -> some View {
        let count = prompts.count
        let moveUp: (() -> Void)? = i > 0 ? { move(p.id, prompts[i - 1].id) } : nil
        let moveDown: (() -> Void)? = i + 1 < count ? { move(p.id, i + 2 < count ? prompts[i + 2].id : "") } : nil
        return QueueRow(prompt: p, number: i + 1, count: count, editing: p.id == editing,
                        remove: { remove(p.id) }, edit: { edit(p.id) }, moveUp: moveUp, moveDown: moveDown)
            .accessibilityIdentifier("queue.row." + p.id)
            .draggable(p.id)
            .dropDestination(for: String.self) { ids, _ in
                guard let id = ids.first, id != p.id, let from = prompts.firstIndex(where: { $0.id == id }) else { return false }
                // Down: after this row; up: before it.
                let before: String = from < i ? (i + 1 < prompts.count ? prompts[i + 1].id : "") : p.id
                move(id, before)
                return true
            }
    }

    /// The send button's words while a turn runs: “Queue”, “Queue as 3”
    /// when two wait.
    static func sendTitle(waiting: Int) -> LocalizedStringResource {
        waiting == 0 ? LocalizedStringResource("Queue", comment: "Composer button while a turn runs")
            : LocalizedStringResource("Queue as \(waiting + 1)", comment: "Composer button while a turn runs and prompts wait: the place it takes")
    }
}

private struct QueueRow: View {
    let prompt: QueuedPrompt
    let number: Int
    let count: Int
    let editing: Bool
    let remove: () -> Void
    let edit: () -> Void
    let moveUp: (() -> Void)?
    let moveDown: (() -> Void)?

    /// The workspace whose agent sent it, by title; nil for yours.
    private var sender: String? {
        guard let f = prompt.from, !(f.title.isEmpty && f.workspace.isEmpty) else { return nil }
        return f.title.isEmpty ? shortName(f.workspace) : f.title
    }

    var body: some View {
        HStack(spacing: Space.s2) {
            Image(systemName: "line.3.horizontal").font(.system(size: 11)).foregroundStyle(Palette.dim)
            Text(verbatim: "\(number)").font(.style(.meta)).foregroundStyle(Palette.dim).monospacedDigit()
            Text(verbatim: prompt.text.replacingOccurrences(of: "\n", with: " "))
                .foregroundStyle(editing ? Palette.dim : Palette.ink)
                .lineLimit(1).truncationMode(.tail)
                .frame(maxWidth: .infinity, alignment: .leading)
            if let sender {
                // A planner's prompt, held like yours: who sent it.
                Text("from \(sender)", comment: "QueueList: a prompt another workspace's agent sent; the workspace's title")
                    .font(.style(.meta)).foregroundStyle(Palette.dim).lineLimit(1)
                    .accessibilityIdentifier("queue.from")
            }
            if editing {
                Text("editing below", comment: "QueueList: this prompt is in the field").font(.style(.meta)).foregroundStyle(Palette.dim)
            }
            Button(action: remove) {
                Image(systemName: "xmark").font(.system(size: 9, weight: .semibold)).foregroundStyle(Palette.dim)
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Remove", comment: "QueueList row action"))
        }
        .font(.style(.body))
        .padding(.vertical, 6)
        .padding(.horizontal, 10)
        .background(Palette.fill1, in: RoundedRectangle(cornerRadius: 10))
        .contentShape(Rectangle())
        .focusable()
        .onKeyPress(.delete) { remove(); return .handled }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(sender.map { Text("\(number) of \(count), \(prompt.text), queued from the agent in \($0)", comment: "QueueList row: VoiceOver, a prompt another workspace's agent sent") }
            ?? Text("\(number) of \(count), \(prompt.text), queued", comment: "QueueList row: VoiceOver"))
        .accessibilityAction(named: Text("Remove", comment: "QueueList row action"), remove)
        .accessibilityAction(named: Text("Edit", comment: "QueueList row action"), edit)
        .modifier(MoveActions(up: moveUp, down: moveDown))
    }
}

private struct MoveActions: ViewModifier {
    let up: (() -> Void)?
    let down: (() -> Void)?

    func body(content: Content) -> some View {
        content
            .accessibilityAction(named: Text("Move Up", comment: "QueueList row action")) { up?() }
            .accessibilityAction(named: Text("Move Down", comment: "QueueList row action")) { down?() }
    }
}
