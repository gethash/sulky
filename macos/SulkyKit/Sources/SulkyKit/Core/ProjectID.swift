import Foundation

/// The project id the New Project sheet derives from a name: what the
/// daemon accepts (`ids.ValidProjectID`, `[a-z0-9][a-z0-9_-]{0,62}`).
/// The id is a bare key in config.toml, so it carries no dot: `[project.a.b]`
/// would be the table `b` inside the project `a`.
public enum ProjectID {
    /// The name in lower case; spaces and dots become one “-” per run,
    /// everything else a ref cannot carry is dropped, and the id starts and
    /// ends with a letter or digit. "Site - nws.netways.de" →
    /// "site-nws-netways-de".
    public static func derive(from name: String) -> String {
        var out = ""
        var pendingDash = false
        for scalar in name.lowercased().unicodeScalars {
            if scalar.isASCII, CharacterSet.alphanumerics.contains(scalar) || scalar == "_" {
                if pendingDash, !out.isEmpty { out += "-" }
                pendingDash = false
                if out.isEmpty, scalar == "_" { continue }
                out.unicodeScalars.append(scalar)
            } else if scalar == "-" || scalar == "." || CharacterSet.whitespaces.contains(scalar) {
                pendingDash = true
            }
        }
        while out.count > 63 { out.removeLast() }
        while let last = out.last, last == "-" || last == "_" { out.removeLast() }
        return out
    }
}
