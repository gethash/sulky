import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// The session view's edits and turns against a real daemon (diff round):
/// an edit folds open to the hunks its turn wrote (EditPatch), a finished
/// turn's end carries what it changed (TurnChanges), and both open the
/// Diff window on that turn and file.
@Suite(.serialized)
struct TranscriptEditsTests {
    @Test func editFoldsOpenAndTheTurnSaysWhatItChanged() async throws {
        try await withApp { d, model, api in
            let path = try await R4cDiffTests.workspace(d, api, model, name: "e", files: ["base.txt": "x\n"])
            _ = try await startSession(api, workspace: "web/e", prompt: "WRITE:a.txt", create: false)
            try await waitUntil("the turn ended") { model.entry("web/e")?.review?.kind == ReviewKind.turnEnded }
            model.select(ref: "web/e")
            try await waitUntil("the turn end in the transcript") { model.session.entries.contains { $0.kind == "turn_end" } }
            let end = try #require(model.session.entries.first { $0.kind == "turn_end" }).seq

            // The edit's hunk with its line, by its turn (the view's task).
            try await waitUntil("the edit's patch") {
                await model.session.loadEditHunks()
                return model.session.editPatches["w1"] != nil
            }
            let patch = try #require(model.session.editPatches["w1"])
            #expect(patch.turn == end)
            #expect(patch.path == "a.txt")
            #expect(patch.file == path + "\u{0}a.txt")
            #expect(patch.hunks.flatMap(\.lines).map(\.text) == ["written 1"])
            #expect(patch.more == 0)
            #expect(model.session.editHunks["w1"] == 1)

            // The turn's card: its numstat, fetched once when its node shows.
            try await waitUntil("the turn's facts") { await model.session.loadHistory(); return model.session.turnFacts[end]?.files == 1 }
            let store = try #require(model.session.turnChanges)
            #expect(store.owner == model.session.session?.id)
            store.want(end)
            try await waitUntil("the turn's changes") { store.changes[end] != nil }
            let changes = try #require(store.changes[end])
            #expect(changes.files.map(\.path) == ["a.txt"])
            #expect(changes.added == 1 && changes.deleted == 0)
            store.want(end)
            #expect(store.fetches == 1)

            // A row of the card (or Open in Diff) opens the Diff window on
            // the turn, at the file.
            var opened: [String] = []
            model.openDiffWindow = { opened.append($0) }
            let open = try #require(model.session.turnFileAction)
            open(TurnFileTarget(turn: end, file: changes.files[0].id))
            #expect(opened == ["web/e"])
            let diff = model.diffModel(for: "web/e")
            try await waitUntil("the turn's diff") { await diff.load(); return !diff.visibleFiles.isEmpty }
            #expect(diff.scope == .lastTurn)
            #expect(diff.file?.path == "a.txt")
        }
    }
}
