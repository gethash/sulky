import Foundation

/// The http(s) URLs written out in plain text, which the transcript turns
/// into links (messages, thoughts, your prompt, a tool's output). A URL
/// ends at white space or a character a URL never holds unescaped; the
/// punctuation that ends a sentence after it is not part of it, nor is a
/// closing bracket the URL did not open (“(see https://a.io/x).”), while a
/// balanced one stays (“https://en.wikipedia.org/wiki/Swift_(language)”).
public enum BareURLs {
    /// One URL: where it stands, in characters (`Character`, as
    /// `AttributedString.characters` counts them), and its text.
    public struct Match: Equatable, Sendable {
        public var start: Int
        public var count: Int
        public var url: String

        public init(start: Int, count: Int, url: String) {
            self.start = start
            self.count = count
            self.url = url
        }
    }

    /// Ends a URL: white space, and what RFC 3986 never allows unescaped.
    static let stops: Set<Character> = ["<", ">", "\"", "`", "{", "}", "|", "\\", "^", "“", "”", "‘", "’", "«", "»"]
    /// Ends a sentence, not a URL, when it comes last.
    static let trailing: Set<Character> = [".", ",", ";", ":", "!", "?", "'", "*", "_", "~"]
    static let pairs: [Character: Character] = [")": "(", "]": "["]

    /// Every http(s) URL in `text`, in order.
    public static func find(in text: String) -> [Match] {
        guard text.range(of: "http", options: .caseInsensitive) != nil else { return [] }
        let chars = Array(text)
        var out: [Match] = []
        var i = 0
        while i < chars.count {
            guard let scheme = schemeLength(chars, at: i) else {
                i += 1
                continue
            }
            // A scheme inside a word (“xhttps://”) is no URL's start.
            if i > 0, chars[i - 1].isLetter || chars[i - 1].isNumber {
                i += scheme
                continue
            }
            var end = i + scheme
            while end < chars.count, !chars[end].isWhitespace, !stops.contains(chars[end]) { end += 1 }
            end = trimmed(chars, from: i, to: end)
            // Something after the scheme, and not just punctuation.
            if end > i + scheme, chars[(i + scheme)..<end].contains(where: { $0.isLetter || $0.isNumber }) {
                out.append(Match(start: i, count: end - i, url: String(chars[i..<end])))
                i = end
            } else {
                i += scheme
            }
        }
        return out
    }

    /// The length of “http://” or “https://” at `i`, any case; nil: none.
    static func schemeLength(_ c: [Character], at i: Int) -> Int? {
        func has(_ s: String) -> Bool {
            let p = Array(s)
            guard i + p.count <= c.count else { return false }
            for (k, ch) in p.enumerated() where c[i + k].lowercased() != String(ch) { return false }
            return true
        }
        if has("https://") { return 8 }
        if has("http://") { return 7 }
        return nil
    }

    /// The end of the URL once a sentence's punctuation and unbalanced
    /// closing brackets are off it.
    static func trimmed(_ c: [Character], from start: Int, to end: Int) -> Int {
        var end = end
        while end > start {
            let last = c[end - 1]
            if trailing.contains(last) {
                end -= 1
            } else if let open = pairs[last] {
                let span = c[start..<end]
                if span.filter({ $0 == open }).count < span.filter({ $0 == last }).count { end -= 1 } else { break }
            } else {
                break
            }
        }
        return end
    }
}
