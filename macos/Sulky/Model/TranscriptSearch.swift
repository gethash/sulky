import Observation
import SulkyKit
import SwiftUI

/// ⌘F across transcripts: `session.search` over the daemon's
/// index, debounced; a newer query always wins over an older answer.
@Observable final class TranscriptSearch {
    enum Phase: Equatable { case idle, searching, done, failed(String) }

    private(set) var query = ""
    private(set) var hits: [SearchHit] = []
    private(set) var phase: Phase = .idle
    /// The hit ↑↓ in the search field move over; ↩ opens it.
    var selected: Int?
    /// The gallery's hits: shown without a daemon.
    private(set) var staged = false

    private var task: Task<Void, Never>?
    private var generation = 0

    /// The daemon caps a search at 200; the sidebar asks for its default.
    static let limit = 50

    /// The number of sessions the hits come from.
    var sessions: Int { Set(hits.map(\.sessionId)).count }

    func stage(query: String, hits: [SearchHit], selected: Int? = nil) {
        staged = true
        self.query = query
        self.hits = hits
        self.selected = selected
        phase = .done
    }

    /// A new query: searches after a pause in typing; an empty one clears.
    func update(_ text: String, client: SulkyClient) {
        guard !staged else { return }
        let q = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard q != query else { return }
        query = q
        generation += 1
        let gen = generation
        task?.cancel()
        selected = nil
        // The last query's hits go at once: ↩ never opens one of them.
        hits = []
        guard !q.isEmpty else {
            phase = .idle
            return
        }
        phase = .searching
        task = Task { [weak self] in
            try? await Task.sleep(for: .milliseconds(250))
            guard !Task.isCancelled else { return }
            let result: Result<SessionSearchResult, Error>
            do {
                result = .success(try await client.call(SulkyMethods.sessionSearch, SessionSearchParams(query: q, limit: Self.limit)))
            } catch {
                result = .failure(error)
            }
            guard let self, gen == generation else { return }
            switch result {
            case .success(let r):
                hits = r.hits
                phase = .done
            case .failure(let error):
                hits = []
                let e = SulkyError(error)
                // Only punctuation: no words to look for, nothing to say.
                if case .rpc(let rpc) = e, rpc.code == -32602 {
                    phase = .done
                } else {
                    phase = .failed(e.description)
                }
            }
        }
    }

    /// ↑↓ in the search field.
    func move(_ by: Int) {
        guard !hits.isEmpty else { return }
        let i = selected.map { $0 + by } ?? (by > 0 ? 0 : hits.count - 1)
        selected = max(0, min(hits.count - 1, i))
    }
}

extension SearchHit: @retroactive Identifiable {
    public var id: String { "\(sessionId):\(seq)" }

    /// Who spoke, as the row's label: You, Agent, the tool's verb, …
    var speaker: String {
        switch kind {
        case "prompt": String(localized: "You", comment: "Search hit: your prompt")
        case "message": String(localized: "Agent", comment: "Search hit: the agent's words")
        case "tool_call", "tool_failed":
            if let cut = verbCut { String(String.UnicodeScalarView(snippet.unicodeScalars.prefix(cut - 1))) } else { String(localized: "Tool", comment: "Search hit") }
        case "subagent": String(localized: "Subagent", comment: "Search hit")
        case "permission": String(localized: "Approval", comment: "Search hit: an approval request")
        case "error": String(localized: "Error", comment: "Search hit")
        default: kind
        }
    }

    /// The matched words, as the snippet spells them.
    var matchedWords: [String] {
        let scalars = Array(snippet.unicodeScalars)
        return highlights.compactMap { h in
            guard h.from >= 0, h.to <= scalars.count, h.from < h.to else { return nil }
            var v = String.UnicodeScalarView()
            v.append(contentsOf: scalars[h.from..<h.to])
            return String(v)
        }
    }

    /// Where a tool call's verb ends (code points, with its space): only
    /// when the snippet starts at the entry's start (no “…”) and no match
    /// lies in the verb.
    var verbCut: Int? {
        guard kind == "tool_call" || kind == "tool_failed", !snippet.hasPrefix("…") else { return nil }
        let scalars = Array(snippet.unicodeScalars)
        guard let space = scalars.firstIndex(of: " "), space > 0 else { return nil }
        let cut = space + 1
        guard !highlights.contains(where: { $0.from < cut }) else { return nil }
        return cut
    }

    /// The snippet without the tool's verb that the label already says.
    var shownSnippet: String {
        guard let cut = verbCut else { return snippet }
        return String(String.UnicodeScalarView(snippet.unicodeScalars.dropFirst(cut)))
    }

    /// The snippet with the matched words underlined in `ink`; offsets are
    /// Unicode code points (SearchRange), counted on the shown part.
    var highlighted: AttributedString {
        let shown = shownSnippet
        let cut = snippet.unicodeScalars.count - shown.unicodeScalars.count
        let scalars = Array(shown.unicodeScalars)
        var out = AttributedString()
        var at = 0
        func add(_ from: Int, _ to: Int, match: Bool) {
            guard to > from else { return }
            var s = String.UnicodeScalarView()
            s.append(contentsOf: scalars[from..<to])
            var run = AttributedString(String(s))
            run.foregroundColor = match ? Palette.ink : Palette.dim
            if match { run.underlineStyle = .single }
            out.append(run)
        }
        for h in highlights.sorted(by: { $0.from < $1.from }) {
            let from = max(at, min(scalars.count, h.from - cut)), to = max(from, min(scalars.count, h.to - cut))
            add(at, from, match: false)
            add(from, to, match: true)
            at = to
        }
        add(at, scalars.count, match: false)
        return out
    }
}
