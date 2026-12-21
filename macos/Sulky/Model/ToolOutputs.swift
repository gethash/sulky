import Observation
import SulkyKit
import SwiftUI

/// The tool calls of one session whose output the person opened, and the
/// output fetched for them (`session.tool_output`), by tool call id: kept
/// per session, not per row, so what is open survives the lazy list
/// recycling a row (Transcript README, “Tool output, per call”).
///
/// The transcript comes without output (`session.transcript {output}`
/// would carry up to 16 KB per call) but says which calls have some
/// (`Entry.hasOutput`), so a call's output is asked for when it opens or
/// is copied. An open call still running asks again after each of its
/// live frames (`touched`, then `refreshStale` with the coalesced
/// transcript refresh).
@MainActor @Observable final class ToolOutputs {
    struct Output: Equatable {
        var text: String
        var cut: Int

        var isEmpty: Bool { ToolOutputSlice.lines(text).isEmpty }
    }

    /// The session the calls belong to.
    let session: String
    /// The calls opened by hand (a click, →); ⌥⌘O shows every call
    /// besides these.
    private(set) var open: Set<String> = []
    /// The calls the person closed after they opened by themselves (a
    /// failed command's card, board 15j): they stay closed.
    private(set) var closed: Set<String> = []
    /// The open calls whose block shows every kept line (Show all); a
    /// block closed and opened again starts at the last ten.
    private(set) var all: Set<String> = []
    /// What each asked-for call put out; an empty text: nothing.
    private(set) var outputs: [String: Output] = [:]
    @ObservationIgnored private var asking: Set<String> = []
    @ObservationIgnored private var stale: Set<String> = []
    /// Asks the daemon; nil: it could not be asked (no connection), so a
    /// later appearance asks again. An error answer (an unknown call) is
    /// an empty output.
    private let fetch: @MainActor (_ session: String, _ toolCallID: String) async -> Output?

    init(session: String, fetch: @escaping @MainActor (_ session: String, _ toolCallID: String) async -> Output?) {
        self.session = session
        self.fetch = fetch
    }

    func isOpen(_ id: String) -> Bool { open.contains(id) }

    /// A card that opens by itself (a failed command's) shows unless the
    /// person closed it.
    func opensItself(_ id: String) -> Bool { !closed.contains(id) }

    func showsAll(_ id: String) -> Bool { all.contains(id) }

    func output(_ id: String) -> Output? { outputs[id] }

    func setOpen(_ id: String, _ on: Bool) {
        guard !id.isEmpty else { return }
        if on {
            open.insert(id)
            closed.remove(id)
            ask(id)
        } else {
            open.remove(id)
            all.remove(id)
            closed.insert(id)
        }
    }

    func showAll(_ id: String) { all.insert(id) }

    /// Asks for the call's output unless it is known or on its way.
    func ask(_ id: String) {
        guard !id.isEmpty, outputs[id] == nil, !asking.contains(id) else { return }
        load(id)
    }

    /// A live frame of the call arrived: a call asked for before is asked
    /// again at the next `refreshStale`.
    func touched(_ id: String) {
        guard !id.isEmpty, outputs[id] != nil || open.contains(id) else { return }
        stale.insert(id)
    }

    /// Asks again for the calls `touched` marked.
    func refreshStale() {
        let ids = stale
        stale = []
        for id in ids where !asking.contains(id) { load(id) }
    }

    /// The call's whole kept output, asked for if it is not known yet
    /// (Copy Output on a closed row); nil: none.
    func text(_ id: String) async -> String? {
        if outputs[id] == nil, let o = await fetch(session, id) { outputs[id] = o }
        guard let o = outputs[id], !o.isEmpty else { return nil }
        return o.text
    }

    private func load(_ id: String) {
        asking.insert(id)
        Task {
            let o = await fetch(session, id)
            asking.remove(id)
            if let o, o != outputs[id] { outputs[id] = o }
        }
    }
}
