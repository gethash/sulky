import SulkyKit
import Testing

/// The id the New Project sheet derives: what the daemon accepts, no dots.
struct ProjectIDTests {
    @Test(arguments: [
        ("Site - nws.netways.de", "site-nws-netways-de"),
        ("Protect & Prevent", "protect-prevent"),
        ("OSMC", "osmc"),
        ("  Website Builder  ", "website-builder"),
        ("a..b", "a-b"),
        ("-lead.", "lead"),
        ("_x_", "x"),
        ("snake_case", "snake_case"),
        ("Größe", "gre"),
        ("...", ""),
    ])
    func derives(name: String, id: String) {
        #expect(ProjectID.derive(from: name) == id)
    }

    @Test func capsAtSixtyThreeWithoutTrailingDash() {
        let id = ProjectID.derive(from: String(repeating: "a", count: 62) + " b")
        #expect(id == String(repeating: "a", count: 62))
    }
}
