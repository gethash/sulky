import SulkyKit
import Testing

/// The Branch field of New Workspace: what typing leaves of a name, and
/// the state the field is in.
struct BranchNameTests {
    @Test(arguments: [
        ("Checkout V2", "checkout-v2"),
        ("fix/login redirect", "fix-login-redirect"),
        ("a.b_c-d", "a.b_c-d"),
        ("über!?*", "ber"),
        ("-.__x", "x"),
        ("  x", "x"),
        ("x  ", "x--"),
        ("", ""),
        ("---", ""),
        ("1st", "1st"),
    ])
    func normalizes(typed: String, name: String) {
        #expect(BranchName.normalize(typed) == name)
    }

    @Test func caps63Characters() {
        let long = String(repeating: "a", count: 80)
        #expect(BranchName.normalize(long).count == 63)
        #expect(BranchName.normalize(long) == String(repeating: "a", count: 63))
    }

    @Test(arguments: ["Checkout V2", "a/b", "x__", "--x", String(repeating: "Z", count: 100)])
    func normalizingTwiceChangesNothing(typed: String) {
        let once = BranchName.normalize(typed)
        #expect(BranchName.normalize(once) == once)
    }

    @Test func resultMatchesTheDaemonsRule() {
        let name = BranchName.normalize("  Fix: the (login) /redirect_2.0! ")
        let allowed = Set("abcdefghijklmnopqrstuvwxyz0123456789._-")
        #expect(!name.isEmpty && name.count <= 63)
        #expect(name.allSatisfy { allowed.contains($0) })
        #expect(allowed.subtracting("._-").contains(name.first!))
    }

    @Test func chosenIsNilWhileNothingUsableIsTyped() {
        #expect(BranchName.chosen("") == nil)
        #expect(BranchName.chosen("  ") == nil)
        #expect(BranchName.chosen("!!") == nil)
        #expect(BranchName.chosen("Foo Bar") == "foo-bar")
    }

    @Test func shortDropsThePrefix() {
        #expect(BranchName.short("sulky/round-shipping") == "round-shipping")
        #expect(BranchName.short("feature/x") == "feature/x")
        #expect(BranchName.short("") == "")
    }

    @Test func emptyFieldFollowsThePrompt() {
        #expect(BranchName.state(field: "", derived: "round-shipping", taken: nil, continuing: false) == .follows(derived: "round-shipping"))
        #expect(BranchName.state(field: "", derived: nil, taken: nil, continuing: false) == .follows(derived: nil))
        // Typed characters the field drops leave it empty: still the prompt's.
        #expect(BranchName.state(field: "!", derived: "x", taken: nil, continuing: true) == .follows(derived: "x"))
    }

    @Test func typedNameIsTheirsAndTheDerivedOneIsIgnored() {
        #expect(BranchName.state(field: "Mine", derived: "round-shipping", taken: nil, continuing: false) == .own(name: "mine"))
    }

    @Test func takenCountsForItsOwnNameOnly() {
        let t = BranchName.Taken(name: "checkout-v2", suggestion: "checkout-v2-2")
        #expect(BranchName.state(field: "checkout-v2", derived: nil, taken: t, continuing: false) == .taken(t))
        #expect(BranchName.state(field: "checkout-v3", derived: nil, taken: t, continuing: false) == .own(name: "checkout-v3"))
        #expect(BranchName.state(field: "", derived: nil, taken: t, continuing: false) == .follows(derived: nil))
    }

    @Test func continuingNeedsAnOwnName() {
        #expect(BranchName.state(field: "tax", derived: nil, taken: nil, continuing: true) == .continues(name: "tax"))
        #expect(BranchName.state(field: "", derived: "tax", taken: nil, continuing: true) == .follows(derived: "tax"))
        let t = BranchName.Taken(name: "tax", suggestion: "tax-2")
        #expect(BranchName.state(field: "tax", derived: nil, taken: t, continuing: true) == .taken(t))
    }
}
