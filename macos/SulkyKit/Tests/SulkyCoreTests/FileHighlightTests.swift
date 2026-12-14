import Foundation
import SulkyKit
import Testing

/// Code shading without color: which
/// spans the preview and the patches draw as keyword, string or comment.
struct FileHighlightTests {
    private func shaded(_ text: String, _ path: String, lineLocal: Bool = false) -> [String] {
        FileHighlight.spans(text, path: path, lineLocal: lineLocal).map { span in
            let tag = switch span.kind {
            case .keyword: "k"
            case .string: "s"
            case .comment: "c"
            }
            return "\(tag):" + (text as NSString).substring(with: span.range)
        }
    }

    /// Keywords, strings and comments in text order; a keyword inside a
    /// word, after a dot or inside a string stays plain.
    @Test func typeScript() {
        let ts = "import { rate } from './rates'\nexport const tax = (n) => rate.type // why\n"
        #expect(shaded(ts, "src/cart/tax.ts") == ["k:import", "k:from", "s:'./rates'", "k:export", "k:const", "c:// why"])
        #expect(shaded("const imported = 'return'", "a.js") == ["k:const", "s:'return'"])
    }

    /// The keyword list follows the language; an unknown one gets strings
    /// and comments only.
    @Test func perLanguage() {
        #expect(shaded("func f() -> Int { return 1 } // n", "a.swift") == ["k:func", "k:return", "c:// n"])
        #expect(shaded("def f(): return None  # n", "a.py") == ["k:def", "k:return", "k:None", "c:# n"])
        #expect(shaded("package main\nfunc main() {}", "main.go") == ["k:package", "k:func"])
        #expect(shaded("SELECT a from t -- n", "q.sql") == ["k:SELECT", "k:from", "c:-- n"], "SQL in any case")
        #expect(shaded("#include <a.h>\nint main() { return 0; }", "a.c") == ["k:include", "k:return"])
        #expect(shaded("if x then 'y' // z", "notes.xyz") == ["s:'y'", "c:// z"])
        #expect(shaded("all: build # n", "Makefile") == ["c:# n"])
    }

    /// Prose is not code: no strings, no comments, no keywords, and an
    /// apostrophe does not dim the rest.
    @Test func prose() {
        #expect(FileHighlight.spans("# heading\nit's fine to return\n", path: "notes.md").isEmpty)
        #expect(shaded("it's here\nreturn x", "a.ts") == ["k:return"], "a lone ' ends at the line")
    }

    /// The preview carries block comments and backtick strings across
    /// lines; a patch line stands alone.
    @Test func lineLocal() {
        let open = "x = /* begins\n still */ const y"
        #expect(shaded(open, "a.ts") == ["c:/* begins\n still */", "k:const"])
        #expect(shaded("x = /* begins", "a.ts", lineLocal: true) == ["c:/* begins"], "an unclosed /* runs to the line's end")
        #expect(shaded("a /* b */ let", "a.ts", lineLocal: true) == ["c:/* b */", "k:let"])
        #expect(shaded("const t = `one", "a.ts", lineLocal: true) == ["k:const"], "an unclosed backtick is no string")
        #expect(shaded("const t = `one\ntwo`", "a.ts") == ["k:const", "s:`one\ntwo`"])
    }

    /// dimRanges keeps meaning strings and comments.
    @Test func dimRanges() {
        let ts = "const a = 'x' // note\n/* block */ let b = 2\n"
        let ranges = FileHighlight.dimRanges(ts, path: "a.ts").map { (ts as NSString).substring(with: $0) }
        #expect(ranges == ["'x'", "// note", "/* block */"])
    }

    /// Ranges count UTF-16, so they fit NSString and AttributedString.
    @Test func utf16() {
        let s = "let ä = \"😀\" // ü"
        #expect(shaded(s, "a.swift") == ["k:let", "s:\"😀\"", "c:// ü"])
    }
}
