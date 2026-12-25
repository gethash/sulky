import Foundation
import SulkyKit
import Testing

/// Where the Approve Plan card's Space and 1–4 are heard (issue #75).
struct PlanCardKeysTests {
    @Test func spaceAndTheFirstFourDigitsAreTheCards() {
        #expect(PlanCardKeys.action(" ", command: false, option: false, control: false) == .readPlan)
        #expect(PlanCardKeys.action("1", command: false, option: false, control: false) == .option(1))
        #expect(PlanCardKeys.action("4", command: false, option: false, control: false) == .option(4))
        #expect(PlanCardKeys.action("5", command: false, option: false, control: false) == nil)
        #expect(PlanCardKeys.action("0", command: false, option: false, control: false) == nil)
        #expect(PlanCardKeys.action("a", command: false, option: false, control: false) == nil)
        #expect(PlanCardKeys.action("", command: false, option: false, control: false) == nil)
    }

    @Test func aModifierMakesItAShortcut() {
        #expect(PlanCardKeys.action(" ", command: true, option: false, control: false) == nil)
        #expect(PlanCardKeys.action(" ", command: false, option: true, control: false) == nil)
        #expect(PlanCardKeys.action("1", command: false, option: false, control: true) == nil)
    }

    /// What only swallows the key loses it to the card; what types or
    /// presses keeps it; a view of the window's own may use it first.
    @Test func routeByResponder() {
        #expect(PlanCardKeys.route(.readOnlyText) == .now)
        #expect(PlanCardKeys.route(.list) == .now)
        #expect(PlanCardKeys.route(.nothing) == .ifUnhandled)
        #expect(PlanCardKeys.route(.view) == .ifUnhandled)
        #expect(PlanCardKeys.route(.typing) == .never)
        #expect(PlanCardKeys.route(.terminal) == .never)
        #expect(PlanCardKeys.route(.control) == .never)
        #expect(PlanCardKeys.route(.files) == .never)
    }
}
