import Foundation
import SulkyKit
import Testing

/// The Changes lens's diff comes from calls the daemon answers
/// concurrently: an older answer arriving last must not replace a newer one.
struct FetchOrderTests {
    @Test func olderAnswerAfterNewerIsDropped() {
        var order = FetchOrder()
        let before = order.ask()  // sent before the agent's write
        let after = order.ask()  // sent after it
        let newer = order.accept(after)
        let older = order.accept(before)
        #expect(newer)
        #expect(!older, "the stale answer must not show 0 files again")
    }

    @Test func answersInOrderAreAllApplied() {
        var order = FetchOrder()
        let a = order.ask()
        let first = order.accept(a)
        let b = order.ask()
        let second = order.accept(b)
        let again = order.accept(b)
        #expect(first && second)
        #expect(!again, "an answer applies once")
    }

    @Test func aFailedNewerAskStillLetsTheOlderAnswerIn() {
        var order = FetchOrder()
        let old = order.ask()
        _ = order.ask()  // its call threw: never accepted
        let accepted = order.accept(old)
        #expect(accepted)
    }
}
