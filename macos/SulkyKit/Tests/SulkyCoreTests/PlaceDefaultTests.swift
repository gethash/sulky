import SulkyKit
import Testing

/// The place a new workspace starts at: the project's branching, except
/// where only the project folder works.
struct PlaceDefaultTests {
    @Test(arguments: [
        ("", PlaceDefault.Kind.new),
        ("new", .new),
        ("pick", .branch),
        ("direct", .direct),
    ])
    func followsBranching(branching: String, place: PlaceDefault.Kind) {
        #expect(PlaceDefault.of(noGit: false, noCommits: false, branching: branching) == place)
    }

    @Test(arguments: ["", "new", "pick", "direct"])
    func noCommitsAndNoGitWorkDirect(branching: String) {
        #expect(PlaceDefault.of(noGit: false, noCommits: true, branching: branching) == .direct)
        #expect(PlaceDefault.of(noGit: true, noCommits: false, branching: branching) == .direct)
        #expect(PlaceDefault.of(noGit: true, noCommits: true, branching: branching) == .direct)
    }
}
