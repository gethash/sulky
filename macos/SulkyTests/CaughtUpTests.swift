import Foundation
import SulkyKit
import Testing
@testable import Sulky

/// All caught up takes the content when the last waiting entry leaves:
/// only when it was answered elsewhere, never when you work in it.
struct CaughtUpTests {
    private let ref = "shop/search-ui"

    /// Without a session id, so no notification is withdrawn.
    private var waiting: InboxEntry {
        InboxEntry(projectId: "shop", projectName: "shop", workspace: ref, state: SessionState.awaitingInput, id: "session:test")
    }

    private func model() -> AppModel {
        let m = AppModel.staged(status: Fixtures.status, inbox: [], selected: ref)
        m.applyInbox([waiting])
        #expect(m.selection == .entry(ref))
        return m
    }

    @Test func answeredElsewhereShowsCaughtUp() {
        let m = model()
        m.applyInbox([])
        #expect(m.selection == nil, "the last entry answered elsewhere makes way for All caught up")
    }

    @Test func promptSentFromHereKeepsTheWorkspace() {
        let m = model()
        m.keep(ref)
        m.applyInbox([])
        #expect(m.selection == .entry(ref), "a prompt sent from here keeps its workspace on screen")
    }

    @Test func keepingAnotherWorkspaceDoesNotHold() {
        let m = model()
        m.keep("blog/redesign")
        m.applyInbox([])
        #expect(m.selection == nil)
    }

    // MARK: Done today

    private func doneModel() -> AppModel {
        let m = AppModel.staged(status: Fixtures.status, inbox: [], connection: .offline("test"))
        m.archived["shop"] = ArchivedList(items: [Workspace(id: "w-old", projectId: "shop", name: "retired", archivedAt: 100),
                                                  Workspace(id: "w-new", projectId: "shop", name: "retired", archivedAt: 300)], loaded: true)
        return m
    }

    private let landedGone = DoneToday.Entry(ref: "shop/retired", kind: .landed)
    private let openedLive = DoneToday.Entry(ref: "shop/search-ui", kind: .opened(url: "https://github.com/a/web/pull/57", number: 57))
    private let landedLost = DoneToday.Entry(ref: "shop/lost", kind: .landed)

    @Test func anArchivedEntryOpensItsNewestHistory() async {
        let m = doneModel()
        await m.showDoneToday([landedGone, openedLive])
        #expect(m.doneToday.map(\.target) == [.archived(id: "w-new", project: "shop"), .live])
        m.openDone(m.doneToday[0])
        #expect(m.selection == .archived("w-new", project: "shop"))
    }

    @Test func aLiveEntryKeepsItsTap() async {
        let m = doneModel()
        await m.showDoneToday([openedLive])
        m.openDone(m.doneToday[0])
        #expect(m.selection == .entry("shop/search-ui"))
    }

    @Test func anEntryWithoutAnArchiveStaysDimAndOpensNothing() async {
        let m = doneModel()
        await m.showDoneToday([landedLost])
        #expect(m.doneToday.map(\.target) == [.unresolved])
        #expect(m.doneToday[0].isArchived)
        m.openDone(m.doneToday[0])
        #expect(m.selection == nil)
    }

    @Test func hideRemovesOneEntryAndItStaysAwayOnTheNextRefresh() async {
        let m = doneModel()
        await m.showDoneToday([landedGone, openedLive])
        m.hideDone(m.doneToday[0])
        #expect(m.doneToday.map(\.ref) == ["shop/search-ui"])
        await m.showDoneToday([landedGone, openedLive])
        #expect(m.doneToday.map(\.ref) == ["shop/search-ui"], "a refresh does not bring a hidden entry back")
    }

    @Test func clearEmptiesTheListForTheDay() async {
        let m = doneModel()
        await m.showDoneToday([landedGone, openedLive])
        m.clearDoneToday()
        #expect(m.doneToday.isEmpty)
        await m.showDoneToday([landedGone, openedLive])
        #expect(m.doneToday.isEmpty)
        await m.showDoneToday([landedGone, openedLive, DoneToday.Entry(ref: "shop/new", kind: .landed)])
        #expect(m.doneToday.map(\.ref) == ["shop/new"], "what finishes after Clear shows")
    }

    @Test func theHiddenSetIsKeptAcrossARelaunch() async {
        let store = MemoryStore()
        let m = AppModel(settings: AppSettings(store: store))
        m.doneTodayHidden = DoneToday.Hidden().hiding("shop/a/landed", on: DoneToday.day(Date()))
        let again = AppModel(settings: AppSettings(store: store))
        #expect(again.doneTodayHidden == m.doneTodayHidden)
    }
}
