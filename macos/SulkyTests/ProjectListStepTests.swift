import Testing
@testable import Sulky

/// Settings › Projects: ↑↓ through the custom list (the system List drew the
/// focused selection in the accent colour).
struct ProjectListStepTests {
    static let ids = ["a", "b", "c"]

    @Test(arguments: [
        (1, "a", ids, "b"),
        (-1, "c", ids, "b"),
        (-1, "a", ids, "a"),
        (1, "c", ids, "c"),
        (1, nil, ids, "a"),
        (-1, nil, ids, "c"),
        (1, "gone", ids, "a"),
        (1, "a", [], nil),
    ] as [(Int, String?, [String], String?)])
    func stepsThroughTheList(_ delta: Int, from: String?, in ids: [String], expected: String?) {
        #expect(ProjectSettings.step(delta, from: from, in: ids) == expected)
    }
}
