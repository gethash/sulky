import Foundation

extension Workspace {
    /// The workspace's tooltip in the sidebar tree and the session header:
    /// “fix-tax · ~/src/shop/.sulky/fix-tax”, then the caller's further
    /// parts (the tree adds who started it). Empty parts are left out.
    public func tooltip(_ more: String...) -> String {
        ([name, (path as NSString).abbreviatingWithTildeInPath] + more)
            .filter { !$0.isEmpty }.joined(separator: " · ")
    }
}
