import SulkyKit
import Testing

/// The card under a turn's end node (TurnChanges) and the queue that
/// fetches the cards of the turns on screen.
struct TurnChangesTests {
    @Test func aTurnsFilesWithoutCopiedOnes() {
        let d = [RepoDiff(repo: "web", path: "/w/web",
                          numstat: [FileStat(path: "src/cart/tax.ts", added: 12, deleted: 3), FileStat(path: "src/cart/tax.test.ts", added: 18),
                                    FileStat(path: "src/cart/total.ts", added: 6, deleted: 4), FileStat(path: ".env", added: 1)],
                          copyFiles: [".env"]),
                 RepoDiff(repo: "api", path: "/w/api")]
        let c = TurnChanges(d)
        #expect(c.files.map(\.path) == ["src/cart/tax.ts", "src/cart/tax.test.ts", "src/cart/total.ts"])
        #expect(c.added == 36)
        #expect(c.deleted == 7)
        #expect(c.more == 0)
        #expect(c.files.first?.id == "/w/web\u{0}src/cart/tax.ts")
    }

    @Test func fourRowsThenTheRestCounted() {
        let files = (1...7).map { TurnChanges.File(repoPath: "/w/web", path: "f\($0).ts", added: $0, deleted: 0) }
        let c = TurnChanges(files: files)
        #expect(c.shown.map(\.path) == ["f1.ts", "f2.ts", "f3.ts", "f4.ts"])
        #expect(c.more == 3)
        #expect(TurnChanges([]).files.isEmpty, "no files: no card")
    }

    @Test func fetchesEachKeyOnceAtMostLimitAtATime() {
        var q = FetchQueue<Int>(limit: 2)
        #expect(q.want(100) == [100])
        #expect(q.want(200) == [200])
        #expect(q.want(300) == [], "two run: it waits")
        #expect(q.want(100) == [], "already running")
        #expect(q.want(400) == [])
        q.drop(300)
        #expect(q.finished(100, ok: true) == [400], "300 left the screen")
        #expect(q.want(100) == [], "done")
        #expect(q.finished(200, ok: false) == [])
        #expect(q.want(200) == [200], "a failed fetch may be asked for again")
        #expect(q.running == [400, 200])
        #expect(q.done == [100])
    }
}
