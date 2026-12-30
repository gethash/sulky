import Foundation
import SulkyKit
import Testing

/// Paths short in the row, full one step away (board 307, panel 8; the
/// rule in order, panel 9).
struct PathDisplayTests {
    static let root = "/Users/dev/.sulky/worktrees/app-sulky/transcript-let-go/sulky"
    let d = PathDisplay(root: Self.root, home: "/Users/dev")

    @Test func insideTheRootRelativeUnderHomeTilde() {
        #expect(d.short(Self.root + "/macos/SulkyTests/TranscriptLayoutTests.swift") == "macos/SulkyTests/TranscriptLayoutTests.swift")
        #expect(d.short(Self.root) == "." && d.short(Self.root + "/") == ".")
        #expect(d.short("/Users/dev/.claude/projects/x/memory/a.md") == "~/.claude/projects/x/memory/a.md")
        #expect(d.short("/Users/dev") == "~")
        // A sibling whose name starts like the root is not inside it.
        #expect(d.short(Self.root + "-other/a") == "~/.sulky/worktrees/app-sulky/transcript-let-go/sulky-other/a")
        #expect(d.short("/Users/devx/a") == "/Users/devx/a")
        #expect(d.short("relative/path") == "relative/path")
    }

    /// A daemon on another machine: its home reads `~`, this Mac's does
    /// not; unknown, no `~` at all; local, this Mac's home as before.
    @Test func theDaemonsHomeWhenItsFilesAreElsewhere() {
        let there = PathDisplay(root: "/home/berk/w", remoteHome: "/home/berk")
        #expect(there.short("/home/berk/notes/a.md") == "~/notes/a.md")
        #expect(there.short("/home/berk/w/src/a.ts") == "src/a.ts")
        #expect(there.short(NSHomeDirectory() + "/x") == NSHomeDirectory() + "/x")
        let unknown = PathDisplay(remoteHome: "")
        #expect(unknown.short("/home/berk/notes/a.md") == "/home/berk/notes/a.md")
        #expect(PathDisplay(root: "/w", remoteHome: nil) == PathDisplay(root: "/w"))
    }

    @Test func privateTmpAndVarLoseTheirPrefix() {
        #expect(d.short("/private/tmp/claude-501/x") == "/tmp/claude-501/x")
        #expect(d.short("/private/var/folders/x") == "/var/folders/x")
        #expect(d.short("/private/etc/hosts") == "/private/etc/hosts")
        // A root under /private/tmp matches either spelling.
        let tmp = PathDisplay(root: "/private/tmp/ws", home: "/Users/dev")
        #expect(tmp.short("/tmp/ws/a/b.go") == "a/b.go" && tmp.short("/private/tmp/ws/a/b.go") == "a/b.go")
    }

    /// The board's rows, cut to the width they had there.
    @Test func theMiddleCutKeepsTheLastTwoSegments() {
        let memory = "/Users/dev/.claude/projects/-Users-dev-Development-sulky/memory/sulky-foreground-runs.md"
        #expect(d.cut(memory, max: 60) == "~/.claude/projects/…/memory/sulky-foreground-runs.md")
        let scratch = "/private/tmp/claude-501/-Users-dev--sulky-worktrees-app-sulky-transcript-let-go-sulky/11a0582b-48fb-48d3-a34d-1028d992af44/scratchpad/bisect/"
        #expect(d.cut(scratch, max: 40) == "/tmp/claude-501/…/scratchpad/bisect/")
        let map = "/Users/dev/.sulky/worktrees/app-sulky/hallo/sulky/docs/MAP.md"
        #expect(d.cut(map, max: 44) == "~/.sulky/worktrees/…/hallo/sulky/docs/MAP.md")
        // Room enough: no cut.
        #expect(d.cut(map, max: 200) == "~/.sulky/worktrees/app-sulky/hallo/sulky/docs/MAP.md")
        // No room at all: the last two segments still whole.
        #expect(d.cut(memory, max: 5) == "…/memory/sulky-foreground-runs.md")
        // Nothing between the first and the last two: nothing to cut.
        #expect(PathDisplay.levels("~/docs/MAP.md") == ["~/docs/MAP.md"])
        #expect(d.cut("/a/b/c", fits: { _ in false }) == "/a/b/c")
    }

    @Test func eachLevelIsShorter() {
        let levels = PathDisplay.levels("/tmp/a/bbbbbbbb/cc/dddddd/e/f.go")
        #expect(levels.first == "/tmp/a/bbbbbbbb/cc/dddddd/e/f.go")
        #expect(levels.last == "/…/e/f.go")
        for (a, b) in zip(levels, levels.dropFirst()) { #expect(b.count < a.count, "\(a) → \(b)") }
        #expect(levels.allSatisfy { $0.hasSuffix("/e/f.go") })
    }

    @Test func pathsInsideATextAreShortened() {
        let title = "Read " + Self.root + "/docs/MAP.md"
        #expect(d.shortText(title) == "Read docs/MAP.md")
        let cmd = "grep -rn foo /Users/dev/.claude/projects/x/memory/a.md \"/private/tmp/x/y\" 2>/dev/null"
        #expect(d.shortText(cmd) == "grep -rn foo ~/.claude/projects/x/memory/a.md \"/tmp/x/y\" 2>/dev/null")
        // A URL's slashes are no path; neither is a lone slash.
        #expect(d.shortText("curl https://example.com/Users/dev/a | head / x") == "curl https://example.com/Users/dev/a | head / x")
        #expect(d.shortText("ls ~/a/b") == "ls ~/a/b")
        // Levels cut every long path a step further each time.
        let two = "diff /a/bbbbbbbb/cccccccc/d/e /x/yyyyyyyy/z/w"
        let levels = d.textLevels(two)
        #expect(levels.first == two)
        #expect(levels.last == "diff /…/d/e /…/z/w")
        #expect(d.text(two, max: 0) == "diff /…/d/e /…/z/w")
    }

    @Test func aLeadingCdLeavesTheRow() {
        func split(_ s: String) -> [String]? { PathDisplay.splitCd(s).map { [$0.dir, $0.rest] } }
        #expect(split("cd /tmp/x && git log -1") == ["/tmp/x", "git log -1"])
        #expect(split("cd \"/tmp/a b\" && ls") == ["/tmp/a b", "ls"])
        #expect(split("cd web&&npm test") == ["web", "npm test"])
        #expect(PathDisplay.splitCd("cd /tmp/x") == nil)
        #expect(PathDisplay.splitCd("cd /tmp/x && ") == nil)
        #expect(PathDisplay.splitCd("cd /tmp/x; ls") == nil)
        #expect(PathDisplay.splitCd("cdx /tmp && ls") == nil)
    }

    @Test func aCommandsFolderFromTheDaemonOrItsTitle() {
        // The daemon split it: the command alone, its folder short.
        let split = Entry(kind: "tool_call", text: "Ran cd /private/tmp/s/bisect && git log", toolKind: "execute",
                          command: "git log", cwd: "/private/tmp/s/bisect")
        #expect(d.command(split).command == "git log" && d.command(split).dir == "/tmp/s/bisect")
        #expect(CommandInput.asRun(split) == "cd /private/tmp/s/bisect && git log", "the IN card and Copy keep the cd")
        // Relative to the root already, or the root itself.
        #expect(d.command(Entry(kind: "tool_call", toolKind: "execute", command: "npm test", cwd: "web")).dir == "web")
        #expect(d.command(Entry(kind: "tool_call", toolKind: "execute", command: "npm test", cwd: Self.root)).dir == nil)
        // An older daemon: the title's own cd.
        let old = Entry(kind: "tool_call", text: "Run cd /Users/dev/src && make", toolKind: "execute")
        #expect(d.command(old).command == "make" && d.command(old).dir == "~/src")
        #expect(CommandInput.asRun(old) == "cd /Users/dev/src && make")
        let plain = Entry(kind: "tool_call", text: "Run make", toolKind: "execute", command: "make")
        #expect(d.command(plain).dir == nil && CommandInput.asRun(plain) == "make")
    }

    @Test func theFactsFolder() {
        #expect(d.folder("") == nil && d.folder(".") == nil && d.folder(Self.root) == nil)
        #expect(d.folder("/private/tmp/x/") == "/tmp/x/")
        #expect(d.folder("web") == "web")
    }
}
