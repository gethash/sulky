import Foundation
import SulkyKit
import Testing

/// The workspace tooltip shared by the sidebar tree and the session header.
struct WorkspaceTooltipTests {
    /// Name, then the path with the home folder as ~, then further parts;
    /// empty parts leave no stray separator.
    @Test func partsInOrder() {
        let home = NSHomeDirectory()
        let w = Workspace(name: "fix-tax", path: home + "/src/shop/.sulky/fix-tax")
        #expect(w.tooltip() == "fix-tax · ~/src/shop/.sulky/fix-tax")
        #expect(w.tooltip("started by main") == "fix-tax · ~/src/shop/.sulky/fix-tax · started by main")
        #expect(w.tooltip("") == "fix-tax · ~/src/shop/.sulky/fix-tax")
        #expect(Workspace(name: "", path: "/opt/shop").tooltip() == "/opt/shop")
        #expect(Workspace(name: "main").tooltip("x") == "main · x")
        #expect(Workspace().tooltip() == "")
    }
}
