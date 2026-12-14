import Foundation

/// A source an agent cited at the end of its answer (chips since that
/// evening): shown as a chip with the site's icon and domain instead of an
/// inline Markdown link.
public struct SourceLink: Equatable, Hashable, Sendable {
    /// The link's text, Markdown escapes removed.
    public let title: String
    public let url: URL

    public init(title: String, url: URL) {
        self.title = title
        self.url = url
    }

    /// The host as the URL names it, lowercased: what the icon is fetched
    /// and cached by.
    public var host: String { url.host(percentEncoded: false)?.lowercased() ?? "" }

    /// The host for the chip, without a leading `www.`.
    public var displayHost: String { Sources.displayHost(host) }
}

/// Finds the sources list at the end of an agent's message.
///
/// A message counts as ending in sources when its last lines are a list
/// whose every item is only a link to an http(s) URL (`- [title](url)`,
/// `* `, `+ `, `1. `, `1) `), either under a heading line "Sources",
/// "Quellen", "References" or "Referenzen" (with or without a colon, bold
/// or as a `#` heading), or, without a heading, when there are at least
/// two such items. Everything else keeps its inline links: a list in the
/// middle of the message, an item with words beside its link, a list
/// whose earlier items are not links, a link to anything but http(s), a
/// list inside an unclosed code fence.
///
/// While the message is still being written (`streaming`), the list's
/// unfinished end is cut from the body instead of showing as raw Markdown
/// until it completes: a trailing sources heading with no items yet, and a
/// trailing half-written item (`- [Ti`, `- [Title](https://exa`, a bare
/// `- `) right after a sources heading or after items that already make a
/// sources list (two, or one when the half item has reached its URL). Only
/// the end of a message streams, and a finished message is split as above,
/// so the tolerance never changes what a finished message shows.
public enum Sources {
    /// The split of a message: its body without the list (trailing blank
    /// lines removed) and the sources in their order.
    public struct Split: Equatable, Sendable {
        public let body: String
        public let sources: [SourceLink]
    }

    static let headings: Set<String> = ["sources", "source", "quellen", "quelle", "references", "referenzen"]

    /// The body and the sources, or nil when the message does not end in
    /// a sources list. `streaming`: the message is still being written,
    /// its unfinished sources end is cut (see above); the sources may then
    /// be empty (only the heading has arrived).
    public static func split(_ text: String, streaming: Bool = false) -> Split? {
        if streaming { return splitStreaming(text) }
        // Cheap for the many messages without: every item ends in ")".
        guard text.last(where: { !$0.isWhitespace }) == ")" else { return nil }
        return split(lines: lines(text))
    }

    /// The message's lines, without "\r" and trailing blank lines.
    static func lines(_ text: String) -> [String] {
        var lines = text.components(separatedBy: "\n").map { $0.hasSuffix("\r") ? String($0.dropLast()) : $0 }
        while let last = lines.last, isBlank(last) { lines.removeLast() }
        return lines
    }

    /// The last line that is not blank, found from the end without
    /// splitting the whole text.
    static func lastLine(_ text: String) -> String? {
        guard let end = text.lastIndex(where: { !$0.isWhitespace }) else { return nil }
        let head = text[...end]
        // "\r\n" is one Character: look for any line end.
        let start = head.lastIndex(where: \.isNewline).map { head.index(after: $0) } ?? head.startIndex
        return String(head[start...])
    }

    static func splitStreaming(_ text: String) -> Split? {
        // Cheap for the many chunks without: the last line must be a
        // heading or an item, finished or not.
        guard let last = lastLine(text) else { return nil }
        let heading = isHeading(last)
        let done = !heading && item(last) != nil
        let half = heading || done ? nil : partial(last)
        guard heading || done || half != nil else { return nil }
        var lines = lines(text)
        if heading {
            // Only the heading so far.
            lines.removeLast()
            return trimmedBody(lines, sources: [])
        }
        guard let half else { return split(lines: lines) }
        lines.removeLast()
        while let l = lines.last, isBlank(l) { lines.removeLast() }
        if let l = lines.last, isHeading(l) {
            // The heading, then the first item half written.
            lines.removeLast()
            return trimmedBody(lines, sources: [])
        }
        // After items: they must make a list already; a half item that
        // reached its URL counts toward the two a list without heading needs.
        return split(lines: lines, unheadedMinimum: half ? 1 : 2)
    }

    /// The split of a message's lines (trailing blanks removed): items from
    /// the end, the heading before them; without a heading at least
    /// `unheadedMinimum` items.
    static func split(lines: [String], unheadedMinimum: Int = 2) -> Split? {
        var i = lines.count - 1
        var found: [SourceLink] = []
        // Items from the end; blank lines between them (a loose list) are fine.
        while i >= 0 {
            if isBlank(lines[i]) { i -= 1; continue }
            guard let link = item(lines[i]) else { break }
            found.append(link)
            i -= 1
        }
        guard !found.isEmpty else { return nil }
        // What stands right before the items: the heading, another
        // list item (a mixed list: leave it), or the body.
        var cut = i + 1
        var headed = false
        if i >= 0 {
            if isHeading(lines[i]) {
                headed = true
                cut = i
            } else if isListItem(lines[i]) || lines[i].hasPrefix("    ") || lines[i].hasPrefix("\t") {
                return nil
            }
        }
        guard headed || found.count >= unheadedMinimum else { return nil }
        return trimmedBody(Array(lines[..<cut]), sources: found.reversed())
    }

    /// The split with `body` as the message's body, trailing blank lines
    /// removed; nil when the body leaves a code fence open (the list sits
    /// inside a code block).
    static func trimmedBody(_ lines: [String], sources: [SourceLink]) -> Split? {
        var body = lines
        while let last = body.last, isBlank(last) { body.removeLast() }
        let fences = body.filter { let t = $0.trimmingCharacters(in: .whitespaces); return t.hasPrefix("```") || t.hasPrefix("~~~") }
        guard fences.count % 2 == 0 else { return nil }
        return Split(body: body.joined(separator: "\n"), sources: sources)
    }

    /// A host for the chip: lowercased, without a leading `www.`.
    public static func displayHost(_ host: String) -> String {
        let h = host.lowercased()
        return h.hasPrefix("www.") && h.count > 4 ? String(h.dropFirst(4)) : h
    }

    /// Second-level labels under a country code that belong to the suffix
    /// (`co.uk`, `com.au`): enough for a letter, no public suffix list.
    static let secondLevels: Set<String> = ["co", "com", "org", "net", "ac", "gov", "edu", "ne", "or", "gv", "go"]

    /// The letter of the tile shown until the icon loads or when it does
    /// not: the first letter of the host's registrable part
    /// (de.motorsport.com → "M", news.bbc.co.uk → "B").
    public static func tileLetter(host: String) -> String {
        let labels = displayHost(host).split(separator: ".").map(String.init)
        var name = labels.first ?? ""
        if labels.count >= 2 {
            name = labels[labels.count - 2]
            if labels.count >= 3, labels[labels.count - 1].count == 2, secondLevels.contains(name) {
                name = labels[labels.count - 3]
            }
        }
        guard let c = name.first(where: { $0.isLetter || $0.isNumber }) ?? host.first(where: { $0.isLetter || $0.isNumber }) else { return "?" }
        return String(c).uppercased()
    }

    // MARK: - Lines

    static func isBlank(_ s: String) -> Bool { s.allSatisfy(\.isWhitespace) }

    /// The text after a list marker (up to three spaces of indent), or nil.
    static func afterMarker(_ line: String) -> Substring? {
        var s = line[...]
        var indent = 0
        while let f = s.first, f == " ", indent < 4 { s = s.dropFirst(); indent += 1 }
        guard indent <= 3, let f = s.first else { return nil }
        if f == "-" || f == "*" || f == "+" {
            s = s.dropFirst()
        } else {
            let digits = s.prefix(while: \.isASCIIDigit)
            guard (1...3).contains(digits.count) else { return nil }
            s = s.dropFirst(digits.count)
            guard let d = s.first, d == "." || d == ")" else { return nil }
            s = s.dropFirst()
        }
        guard let sp = s.first, sp == " " || sp == "\t" else { return nil }
        return s.drop(while: { $0 == " " || $0 == "\t" })
    }

    static func isListItem(_ line: String) -> Bool { afterMarker(line) != nil }

    /// A list item that is only a link to an http(s) URL.
    static func item(_ line: String) -> SourceLink? {
        guard let rest = afterMarker(line) else { return nil }
        let s = rest.trimmingCharacters(in: .whitespaces)
        guard s.hasPrefix("["), s.hasSuffix(")") else { return nil }
        // The last "](" whose target has no whitespace: titles may hold
        // brackets, URLs may hold parentheses (Wikipedia's).
        var search = s.endIndex
        while let r = s.range(of: "](", options: .backwards, range: s.startIndex..<search) {
            let target = s[r.upperBound..<s.index(before: s.endIndex)]
            if !target.contains(where: \.isWhitespace), balanced(target) {
                let raw = s[s.index(after: s.startIndex)..<r.lowerBound]
                // Two links on the line: not a link-only item.
                guard !raw.contains("](") else { return nil }
                return link(title: unescape(String(raw)), target: String(target))
            }
            search = r.lowerBound
        }
        return nil
    }

    /// A list item still being written that may become a link-only item:
    /// a bare marker (`-`, `- `, `1.`), `[` and part of the title, or the
    /// title and part of an http(s) URL. Nil when it cannot become one (a
    /// task box `- [ ] x`, words after the link, a space or another scheme
    /// in the target); true when it has reached its URL.
    static func partial(_ line: String) -> Bool? {
        let bare = line.drop(while: { $0 == " " })
        if line.count - bare.count <= 3, !bare.isEmpty {
            if bare == "-" || bare == "*" || bare == "+" { return false }
            let digits = bare.prefix(while: \.isASCIIDigit)
            let after = bare.dropFirst(digits.count)
            if (1...3).contains(digits.count), after.isEmpty || after == "." || after == ")" { return false }
        }
        guard let rest = afterMarker(line) else { return nil }
        if rest.isEmpty { return false }
        guard rest.first == "[" else { return nil }
        // The title: brackets nest, a backslash escapes.
        var depth = 0
        var escaped = false
        var i = rest.startIndex
        while i < rest.endIndex {
            let c = rest[i]
            if escaped {
                escaped = false
            } else if c == "\\" {
                escaped = true
            } else if c == "[" {
                depth += 1
            } else if c == "]" {
                depth -= 1
                if depth == 0 { break }
            }
            i = rest.index(after: i)
        }
        // The title goes on, or it closed at the end (`(` comes next).
        guard i < rest.endIndex else { return false }
        let next = rest.index(after: i)
        if next == rest.endIndex { return false }
        guard rest[next] == "(" else { return nil }
        // The target so far: no space, unclosed, on its way to http(s).
        let target = rest[rest.index(after: next)...]
        guard !target.contains(where: \.isWhitespace) else { return nil }
        var parens = 0
        for c in target {
            if c == "(" { parens += 1 } else if c == ")" { parens -= 1; if parens < 0 { return nil } }
        }
        let t = (target.hasPrefix("<") ? target.dropFirst() : target).lowercased()
        guard t.hasPrefix("http://") || t.hasPrefix("https://") || "https://".hasPrefix(t) || "http://".hasPrefix(t) else { return nil }
        return !t.isEmpty
    }

    static func balanced(_ s: Substring) -> Bool {
        var depth = 0
        for c in s {
            if c == "(" { depth += 1 } else if c == ")" { depth -= 1; if depth < 0 { return false } }
        }
        return depth == 0
    }

    static func link(title: String, target: String) -> SourceLink? {
        var t = target
        if t.hasPrefix("<"), t.hasSuffix(">") { t = String(t.dropFirst().dropLast()) }
        guard let url = URL(string: t), let scheme = url.scheme?.lowercased(), scheme == "http" || scheme == "https",
              let host = url.host(percentEncoded: false), !host.isEmpty else { return nil }
        let name = title.trimmingCharacters(in: .whitespaces)
        return SourceLink(title: name.isEmpty ? displayHost(host) : name, url: url)
    }

    /// Markdown escapes and a wrapping emphasis removed from a link's text.
    static func unescape(_ s: String) -> String {
        var out = ""
        var escaped = false
        for c in s {
            if escaped { out.append(c); escaped = false } else if c == "\\" { escaped = true } else { out.append(c) }
        }
        for mark in ["**", "__", "*", "_", "`"] where out.count > 2 * mark.count && out.hasPrefix(mark) && out.hasSuffix(mark) {
            out = String(out.dropFirst(mark.count).dropLast(mark.count))
            break
        }
        return out
    }

    /// "Sources:", "**Quellen:**", "**References**:", "## Sources".
    static func isHeading(_ line: String) -> Bool {
        var s = line.trimmingCharacters(in: .whitespaces)
        if s.hasPrefix("#") {
            let hashes = s.prefix(while: { $0 == "#" })
            guard hashes.count <= 6 else { return false }
            s = String(s.dropFirst(hashes.count))
            guard s.first == " " else { return false }
            s = s.trimmingCharacters(in: .whitespaces)
        }
        for _ in 0..<2 {
            if s.hasSuffix(":") { s.removeLast() }
            for mark in ["**", "__", "*", "_"] where s.count > 2 * mark.count && s.hasPrefix(mark) && s.hasSuffix(mark) {
                s = String(s.dropFirst(mark.count).dropLast(mark.count))
                break
            }
        }
        return headings.contains(s.trimmingCharacters(in: .whitespaces).lowercased())
    }

    /// Where the source chips stand: left to right in the order given,
    /// `spacing` apart, a new line when the next would pass `width`; a
    /// chip wider than the line still gets a line of its own. Each line is
    /// as high as its highest chip. The chips' origins from the block's
    /// top left, and the block's size.
    public static func flow(_ sizes: [CGSize], width: CGFloat, spacing: CGFloat) -> (origins: [CGPoint], size: CGSize) {
        var origins: [CGPoint] = []
        origins.reserveCapacity(sizes.count)
        var x: CGFloat = 0, y: CGFloat = 0, lineHeight: CGFloat = 0, widest: CGFloat = 0
        for s in sizes {
            if x > 0, x + s.width > width {
                y += lineHeight + spacing
                x = 0
                lineHeight = 0
            }
            origins.append(CGPoint(x: x, y: y))
            widest = max(widest, x + s.width)
            lineHeight = max(lineHeight, s.height)
            x += s.width + spacing
        }
        return (origins, CGSize(width: widest, height: sizes.isEmpty ? 0 : y + lineHeight))
    }
}

/// What the app may ask a cited site for its icon. The icon comes from the
/// site itself, never through a third-party service: first
/// `https://<host>/favicon.ico`, and when that is no image (some sites
/// answer with HTML) the `<link rel=icon>` of the site's root page.
public enum Favicons {
    /// How long a found icon is used before it is fetched again.
    public static let hitLifetime: TimeInterval = 7 * 24 * 3600
    /// How long a host without an icon is left alone.
    public static let missLifetime: TimeInterval = 24 * 3600

    /// Endings of names that only resolve in a local network.
    static let localSuffixes = [".local", ".localhost", ".internal", ".lan", ".home.arpa", ".intranet", ".corp", ".localdomain"]

    /// Whether the host may be contacted: a public name with a dot, never
    /// localhost, a local-network name or an IP literal (a site cited by
    /// its address is rare, and a private one must never be reached).
    public static func mayFetch(host: String) -> Bool {
        let h = host.lowercased().trimmingCharacters(in: CharacterSet(charactersIn: "."))
        guard !h.isEmpty, h.contains("."), h != "localhost" else { return false }
        guard !h.contains(":"), !h.hasPrefix("[") else { return false }
        if h.split(separator: ".").allSatisfy({ $0.allSatisfy(\.isASCIIDigit) }) { return false }
        guard h.allSatisfy({ $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "-" || $0 == ".") }) else { return false }
        return !localSuffixes.contains { h.hasSuffix($0) }
    }

    /// Whether an address a host resolved to may be contacted: public
    /// unicast only. A public name can point into the person's network
    /// (DNS rebinding, a split-horizon name), so the fetch checks every
    /// address before it connects. `bytes` is an IPv4 (4) or IPv6 (16)
    /// address in network order; IPv4 embedded in IPv6 (mapped, NAT64) is
    /// judged as IPv4.
    public static func isPublic(address bytes: [UInt8]) -> Bool {
        switch bytes.count {
        case 4:
            let (a, b, c) = (bytes[0], bytes[1], bytes[2])
            if a == 0 || a == 10 || a == 127 || a >= 224 { return false }   // this net, private, loopback, multicast, reserved
            if a == 100 && (64...127).contains(b) { return false }           // shared address space (CGNAT)
            if a == 169 && b == 254 { return false }                         // link-local
            if a == 172 && (16...31).contains(b) { return false }            // private
            if a == 192 && b == 168 { return false }                         // private
            if a == 192 && b == 0 && (c == 0 || c == 2) { return false }     // IETF protocol, TEST-NET-1
            if a == 198 && (b == 18 || b == 19) { return false }             // benchmarking
            if a == 198 && b == 51 && c == 100 { return false }              // TEST-NET-2
            if a == 203 && b == 0 && c == 113 { return false }               // TEST-NET-3
            return true
        case 16:
            let head = bytes.prefix(12)
            if head.allSatisfy({ $0 == 0 }) { return false }                 // ::, ::1, IPv4-compatible
            if head.prefix(10).allSatisfy({ $0 == 0 }) && bytes[10] == 0xff && bytes[11] == 0xff {
                return isPublic(address: Array(bytes.suffix(4)))             // ::ffff:a.b.c.d
            }
            if bytes.prefix(12) == [0x00, 0x64, 0xff, 0x9b, 0, 0, 0, 0, 0, 0, 0, 0] {
                return isPublic(address: Array(bytes.suffix(4)))             // 64:ff9b::/96 NAT64
            }
            if bytes[0] & 0xfe == 0xfc { return false }                      // fc00::/7 unique local
            if bytes[0] == 0xfe && bytes[1] & 0xc0 == 0x80 { return false }  // fe80::/10 link-local
            if bytes[0] == 0xfe && bytes[1] & 0xc0 == 0xc0 { return false }  // fec0::/10 site-local
            if bytes[0] == 0xff { return false }                             // multicast
            if bytes[0] == 0x20 && bytes[1] == 0x01 && bytes[2] == 0x0d && bytes[3] == 0xb8 { return false } // documentation
            return bytes[0] & 0xe0 == 0x20                                   // 2000::/3, the global unicast space
        default:
            return false
        }
    }

    /// Whether a URL the fetch reaches (an icon's href, a redirect) may be
    /// requested: https to a host `mayFetch` allows, on the default port.
    public static func mayRequest(_ url: URL) -> Bool {
        guard url.scheme?.lowercased() == "https", url.port == nil || url.port == 443,
              let host = url.host(percentEncoded: false) else { return false }
        return mayFetch(host: host)
    }

    /// The first URL to try for a host.
    public static func iconURL(host: String) -> URL? {
        guard mayFetch(host: host) else { return nil }
        return URL(string: "https://\(host.lowercased())/favicon.ico")
    }

    /// The page to read `<link rel=icon>` from when /favicon.ico is none.
    public static func pageURL(host: String) -> URL? {
        guard mayFetch(host: host) else { return nil }
        return URL(string: "https://\(host.lowercased())/")
    }

    /// Whether a cache entry written at `savedAt` is still good at `now`:
    /// a week for an icon, a day for a host that had none. An entry from
    /// the future (the clock moved back) is stale.
    public static func isFresh(savedAt: Date, found: Bool, now: Date = Date()) -> Bool {
        let age = now.timeIntervalSince(savedAt)
        return age >= 0 && age < (found ? hitLifetime : missLifetime)
    }

    /// A host as a cache file name: only letters, digits, dots and dashes.
    public static func cacheKey(host: String) -> String {
        String(host.lowercased().map { $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "." || $0 == "-") ? $0 : "_" })
    }

    /// The icons a page's head names, best first, resolved against the
    /// page's URL (or its `<base href>`), only those `mayRequest` allows:
    /// `icon` and `shortcut icon` by how close their size is to 32 px
    /// (SVG last, the image check may not read it), then
    /// `apple-touch-icon`. `mask-icon` (a one-colour stencil) is left out.
    public static func iconLinks(html: String, base: URL) -> [URL] {
        var head = html
        if let end = head.range(of: "</head", options: .caseInsensitive) { head = String(head[..<end.lowerBound]) }
        var baseURL = base
        var found: [(url: URL, rank: Int, order: Int)] = []
        for tag in tags(head) {
            let a = attributes(tag.body)
            if tag.name == "base", let href = a["href"], let u = URL(string: href, relativeTo: base)?.absoluteURL {
                baseURL = u
                continue
            }
            guard tag.name == "link", let rel = a["rel"]?.lowercased(), let href = a["href"], !href.isEmpty else { continue }
            let rels = Set(rel.split(whereSeparator: \.isWhitespace).map(String.init))
            let rank: Int
            if rels.contains("icon") {
                let svg = a["type"]?.lowercased().contains("svg") == true || href.lowercased().hasSuffix(".svg")
                rank = svg ? 2000 : sizeRank(a["sizes"])
            } else if rels.contains("apple-touch-icon") || rels.contains("apple-touch-icon-precomposed") {
                rank = 1000
            } else {
                continue
            }
            guard let u = URL(string: href.trimmingCharacters(in: .whitespacesAndNewlines), relativeTo: baseURL)?.absoluteURL,
                  mayRequest(u) else { continue }
            found.append((u, rank, found.count))
        }
        var seen = Set<URL>()
        return found.sorted { ($0.rank, $0.order) < ($1.rank, $1.order) }.map(\.url).filter { seen.insert($0).inserted }
    }

    /// 0 for 32 px or no size given, more the further from it.
    static func sizeRank(_ sizes: String?) -> Int {
        guard let sizes, !sizes.isEmpty else { return 8 }
        let best = sizes.lowercased().split(separator: " ").compactMap { s -> Int? in
            if s == "any" { return 64 }
            return s.split(separator: "x").first.flatMap { Int($0) }
        }.map { abs($0 - 32) }.min()
        return min(best ?? 8, 999)
    }

    /// The tags of an HTML text, by name (lowercased) and the text of
    /// their attributes; comments skipped.
    static func tags(_ html: String) -> [(name: String, body: Substring)] {
        var out: [(String, Substring)] = []
        var s = html[...]
        while let lt = s.firstIndex(of: "<") {
            s = s[s.index(after: lt)...]
            if s.hasPrefix("!--") {
                guard let end = s.range(of: "-->") else { break }
                s = s[end.upperBound...]
                continue
            }
            guard let gt = s.firstIndex(of: ">") else { break }
            let inner = s[..<gt]
            s = s[s.index(after: gt)...]
            let name = inner.prefix(while: { $0.isLetter || $0.isNumber }).lowercased()
            guard !name.isEmpty else { continue }
            out.append((name, inner.dropFirst(name.count)))
        }
        return out
    }

    /// A tag's attributes, names lowercased, values with `&amp;` & co.
    /// decoded; quoted in either quote or unquoted.
    static func attributes(_ s: Substring) -> [String: String] {
        var out: [String: String] = [:]
        var s = s
        while true {
            s = s.drop(while: { $0.isWhitespace || $0 == "/" })
            let name = s.prefix(while: { !$0.isWhitespace && $0 != "=" && $0 != "/" && $0 != ">" })
            guard !name.isEmpty else { break }
            s = s.dropFirst(name.count).drop(while: \.isWhitespace)
            var value = ""
            if s.first == "=" {
                s = s.dropFirst().drop(while: \.isWhitespace)
                if let q = s.first, q == "\"" || q == "'" {
                    s = s.dropFirst()
                    let v = s.prefix(while: { $0 != q })
                    value = String(v)
                    s = s.dropFirst(v.count + 1)
                } else {
                    let v = s.prefix(while: { !$0.isWhitespace })
                    value = String(v)
                    s = s.dropFirst(v.count)
                }
            }
            let key = name.lowercased()
            if out[key] == nil { out[key] = entities(value) }
        }
        return out
    }

    static func entities(_ s: String) -> String {
        guard s.contains("&") else { return s }
        return s.replacingOccurrences(of: "&amp;", with: "&").replacingOccurrences(of: "&#38;", with: "&")
            .replacingOccurrences(of: "&quot;", with: "\"").replacingOccurrences(of: "&#39;", with: "'")
            .replacingOccurrences(of: "&#x2F;", with: "/").replacingOccurrences(of: "&#47;", with: "/")
    }
}

private extension Character {
    var isASCIIDigit: Bool { ("0"..."9").contains(self) }
}
