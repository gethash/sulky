import Foundation

/// Which daemon API versions a client may talk to, the same rule as Go's
/// `api.Compatible`: the daemon reports `api` and `api_min` (the oldest
/// client API whose meanings it still honours), the client keeps the oldest
/// daemon API it works with. Either side can move on without locking the
/// other out at once.
public enum APIRange {
    /// True when the daemon is not older than the client supports
    /// (`daemonAPI >= clientMinDaemon`) and still honours the client's
    /// meanings (`daemonMin <= client`). A daemon from before `api_min`
    /// sends none (0), which counts as its own `api`.
    public static func compatible(daemonAPI: Int, daemonMin: Int, client: Int, clientMinDaemon: Int) -> Bool {
        let least = daemonMin == 0 ? daemonAPI : daemonMin
        return daemonAPI >= clientMinDaemon && least <= client
    }
}
