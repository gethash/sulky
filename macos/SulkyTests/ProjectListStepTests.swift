import Testing
@testable import Sulky

/// Settings › Projects: ↑↓ through the custom list (the system List drew the
/// focused selection in the accent colour).
struct ProjectListStepTests {
    let ids = ["a", "b", "c"]

    @Test func stepsDownAndUp() {
        #expect(ProjectSettings.step(1, from: "a", in: ids) == "b")
        #expect(ProjectSettings.step(-1, from: "c", in: ids) == "b")
    }

    @Test func stopsAtTheEnds() {
        #expect(ProjectSettings.step(-1, from: "a", in: ids) == "a")
        #expect(ProjectSettings.step(1, from: "c", in: ids) == "c")
    }

    @Test func fromNoneOrUnknownTheFirstOrTheLast() {
        #expect(ProjectSettings.step(1, from: nil, in: ids) == "a")
        #expect(ProjectSettings.step(-1, from: nil, in: ids) == "c")
        #expect(ProjectSettings.step(1, from: "gone", in: ids) == "a")
    }

    @Test func emptyListSelectsNothing() {
        #expect(ProjectSettings.step(1, from: "a", in: []) == nil)
    }
}
