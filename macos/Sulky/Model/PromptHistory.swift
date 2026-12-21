import Foundation
import Observation
import SulkyKit

/// ↑ and ↓ through this session's prompts (Composer README › Recall):
/// sulky's history, from the transcript, so it survives a harness switch.
/// Walking starts on an empty field; ↓ past the newest brings back what
/// was there.
nonisolated struct PromptHistory: Equatable, Sendable {
    /// Into the list, newest first; nil while not walking.
    private(set) var index: Int?
    /// The prompt shown now while walking.
    private(set) var current: String?
    private var stash = ""

    /// The prompts of a transcript, newest first, a repeat once.
    static func prompts(_ entries: [Entry]) -> [String] {
        var out: [String] = []
        for e in entries.reversed() where e.kind == "prompt" {
            let t = e.text.trimmingCharacters(in: .whitespacesAndNewlines)
            if !t.isEmpty, out.last != t, !out.contains(t) { out.append(t) }
        }
        return out
    }

    /// One older prompt; nil at the oldest (the shown one stays).
    mutating func older(_ items: [String], current draft: String) -> String? {
        let next = (index ?? -1) + 1
        guard items.indices.contains(next) else { return nil }
        if index == nil { stash = draft }
        index = next
        current = items[next]
        return items[next]
    }

    /// One newer prompt; past the newest the draft from before walking.
    /// The list is rebuilt from the session on every key press, so it can
    /// shrink mid-walk: a stale index past its end ends the walk instead of
    /// reading out of range.
    mutating func newer(_ items: [String]) -> String? {
        guard let i = index else { return nil }
        if i == 0 {
            let back = stash
            reset()
            return back
        }
        guard items.indices.contains(i - 1) else { reset(); return nil }
        index = i - 1
        current = items[i - 1]
        return items[i - 1]
    }

    mutating func reset() {
        index = nil
        current = nil
        stash = ""
    }
}

/// A prompt ⌃R found.
nonisolated struct PromptHit: Identifiable, Equatable, Sendable {
    var id: String { "\(session):\(seq)" }
    let session: String
    let workspace: String
    let project: String
    let seq: Int
    /// Unix ms.
    let ts: Int
    let snippet: String
    let highlights: [SearchRange]
    /// From the session the composer belongs to: listed first.
    let mine: Bool
    /// The session's turn the prompt began (0: unknown).
    var turn = 0
}

/// ⌃R (ReferencePopover): your prompts in this project, this session's
/// first; ⌃R again: every project. An empty query lists the newest.
@Observable final class PromptSearch {
    var query = ""
    var everyProject = false
    private(set) var hits: [PromptHit] = []
    private(set) var loading = false
    @ObservationIgnored private var generation = 0

    /// The hits of this session, then the others.
    var mine: [PromptHit] { hits.filter(\.mine) }
    var others: [PromptHit] { hits.filter { !$0.mine } }

    func load(app: AppModel, project: String, session: String) async {
        generation += 1
        let g = generation
        loading = true
        defer { if g == generation { loading = false } }
        let params = SessionSearchParams(query: query.trimmingCharacters(in: .whitespaces), project: everyProject ? "" : project, limit: 30, kinds: ["prompt"])
        guard let r = try? await app.client.call(SulkyMethods.sessionSearch, params), g == generation else { return }
        hits = Self.order(r.hits, session: session)
    }

    /// This session's hits first, each part as the daemon ranked it; a
    /// prompt repeated in one session once.
    nonisolated static func order(_ hits: [SearchHit], session: String) -> [PromptHit] {
        var seen = Set<String>()
        let all = hits.compactMap { h -> PromptHit? in
            guard seen.insert(h.sessionId + "\u{0}" + h.snippet).inserted else { return nil }
            return PromptHit(session: h.sessionId, workspace: h.workspace, project: h.projectId, seq: h.seq, ts: h.ts, snippet: h.snippet,
                             highlights: h.highlights, mine: !session.isEmpty && h.sessionId == session, turn: h.turn)
        }
        return all.filter(\.mine) + all.filter { !$0.mine }
    }

    /// The gallery's hits.
    func stage(hits: [PromptHit], query: String) {
        self.hits = hits
        self.query = query
    }

    /// The whole prompt (a snippet may be cut): its transcript entry.
    func fullText(of hit: PromptHit, client: SulkyClient) async -> String {
        let t = try? await client.call(SulkyMethods.sessionTranscript, SessionTranscriptParams(session: hit.session, limit: 1, beforeSeq: hit.seq + 1))
        if let e = t?.entries.last(where: { $0.seq == hit.seq }), !e.text.isEmpty { return e.text }
        return hit.snippet
    }
}
