import Foundation
import SulkyKit
import Testing

/// Ports, editors and Hand Off with a daemon on another machine (board
/// 523): the workspace's block and what a use of a port needs, the picks
/// and arguments of an ssh forward, `localhost` links, the editor command's
/// call and answer, the Settings pop-up's groups and the Hand Off command.
struct RemoteRuntimeTests {
    // MARK: The block and what a port needs

    @Test func aBlockNeedsABaseAndASize() throws {
        let block = try #require(PortBlock(base: 10040, size: 10))
        #expect(block.ports == 10040...10049)
        #expect(block.contains(10040) && block.contains(10049))
        #expect(!block.contains(10039) && !block.contains(10050))
        #expect(PortBlock(base: 0, size: 10) == nil)
        #expect(PortBlock(base: 10040, size: 0) == nil)
        #expect(PortBlock(base: 65530, size: 10) == nil)
    }

    @Test func aBlockPortForwardsTheWholeBlockWithoutAsking() throws {
        let block = PortBlock(base: 10040, size: 3)
        var f = PortForwards()
        #expect(f.need(for: 10040, block: block) == .forwardBlock([10040, 10041, 10042]))
        f.add([10040: 52011, 10041: 52012, 10042: 52013])
        #expect(f.need(for: 10041, block: block) == .ready(local: 52012))
        #expect(f.local(for: 10040) == 52011)
        #expect(f.locals == [52011, 52012, 52013])
        // One of the block lost (cancelled): only that one is missing.
        var some = PortForwards()
        some.add([10040: 52011])
        #expect(some.need(for: 10041, block: block) == .forwardBlock([10041, 10042]))
    }

    @Test func anotherPortAsksOnceAndRemembersNo() {
        let block = PortBlock(base: 10040, size: 10)
        var f = PortForwards()
        #expect(f.need(for: 5173, block: block) == .ask(port: 5173))
        #expect(f.need(for: 5173, block: nil) == .ask(port: 5173))
        f.decline(5173)
        #expect(f.need(for: 5173, block: block) == .declined(port: 5173))
        #expect(f.need(for: 3000, block: block) == .ask(port: 3000))
        f.add([5173: 52014])
        #expect(f.need(for: 5173, block: block) == .ready(local: 52014))
        // A new connection starts with nothing: it asks again.
        f.reset()
        #expect(f.need(for: 5173, block: block) == .ask(port: 5173))
        #expect(f.need(for: 10040, block: block) == .forwardBlock(Array(10040...10049)))
    }

    @Test func theTooltipNamesTheDaemonsPortFirst() {
        #expect(PortForwards.arrow(port: 10040, local: 52011) == "10040 → localhost:52011")
    }

    // MARK: Local ports

    @Test func eachPortGetsADifferentFreeLocalPort() throws {
        // 52000 twice (taken), 52001 busy, 40000 outside the range.
        let candidates = [52000, 52000, 52001, 40000, 52002, 52003]
        var i = 0
        let random = { () -> Int in
            defer { i += 1 }
            return candidates[min(i, candidates.count - 1)]
        }
        let picked = try #require(LocalPorts.assign([10040, 10041, 10042], random: random, isFree: { $0 != 52001 }))
        #expect(picked == [10040: 52000, 10041: 52002, 10042: 52003])
    }

    @Test func aTakenOrBusyPortIsNeverPicked() {
        #expect(LocalPorts.assign([1, 2], avoiding: [49152], attempts: 5, random: { 49152 }, isFree: { _ in true }) == nil)
        #expect(LocalPorts.assign([1], attempts: 3, random: { 50000 }, isFree: { _ in false }) == nil)
        #expect(LocalPorts.assign([], random: { 0 }, isFree: { _ in false }) == [:])
    }

    // MARK: ssh arguments

    @Test func forwardsBindLoopbackOnBothEnds() {
        #expect(PortForwardCommand.spec(port: 10040, local: 52011) == "127.0.0.1:52011:127.0.0.1:10040")
        let args = PortForwardCommand.forward(control: "/tmp/sulky-501/cm-abc", host: "devbox", pairs: [10041: 52012, 10040: 52011])
        #expect(args == ["-F", "none", "-o", "BatchMode=yes", "-o", "ControlMaster=no", "-o", "ProxyCommand=/usr/bin/false", "-S", "/tmp/sulky-501/cm-abc",
                         "-O", "forward", "-L", "127.0.0.1:52011:127.0.0.1:10040", "-L", "127.0.0.1:52012:127.0.0.1:10041", "--", "devbox"])
        let cancel = PortForwardCommand.cancel(control: "/c", host: "devbox", pairs: [5173: 52014])
        #expect(cancel.contains("cancel") && cancel.contains("127.0.0.1:52014:127.0.0.1:5173"))
        #expect(!args.joined(separator: " ").contains("0.0.0.0"))
    }

    // MARK: Links

    @Test func onlyLocalhostLinksWithAPortAreThePortsOfTheDaemon() throws {
        func port(_ s: String) -> Int? { LocalhostLink.port(of: URL(string: s)!) }
        #expect(port("http://localhost:5173") == 5173)
        #expect(port("https://localhost:8443/x?y=1#z") == 8443)
        #expect(port("http://127.0.0.1:10040/") == 10040)
        #expect(port("http://LOCALHOST:3000") == 3000)
        #expect(port("http://localhost/") == nil)
        #expect(port("http://example.com:5173") == nil)
        #expect(port("http://0.0.0.0:5173") == nil)
        #expect(port("ftp://localhost:21") == nil)
        let url = try #require(URL(string: "http://127.0.0.1:5173/app?x=1#top"))
        #expect(LocalhostLink.rewritten(url, local: 52014)?.absoluteString == "http://localhost:52014/app?x=1#top")
    }

    @Test func aRemoteDaemonsLocalhostLinkForwardsAPort() {
        let remote = DaemonFiles(local: false, host: "devbox", workspace: "shop/checkout-v2")
        #expect(remote.link(URL(string: "http://localhost:5173")!) == .forward(port: 5173))
        #expect(remote.link(URL(string: "https://example.com")!) == .asBefore)
        #expect(DaemonFiles().link(URL(string: "http://localhost:5173")!) == .asBefore)
    }

    // MARK: The editor command

    @Test func theCallPassesEverythingTheDaemonSaid() {
        #expect(RemoteEditorCommand.arguments(host: "devbox", pref: "auto", folder: "/home/b/w") ==
                ["editor", "argv", "--remote", "devbox", "--remote-pref", "auto", "--", "/home/b/w"])
        #expect(RemoteEditorCommand.arguments(host: "devbox", pref: "", folder: "/w", file: "/w/a.go", line: 12) ==
                ["editor", "argv", "--remote", "devbox", "--remote-pref", "auto", "--", "/w", "/w/a.go:12"])
        #expect(RemoteEditorCommand.arguments(host: "devbox", pref: "zed", editor: "vscode", folders: ["/w/a", "/w/b"], codeWorkspace: "/w/x.code-workspace",
                                              folder: "/w/x.code-workspace") ==
                ["editor", "argv", "--remote", "devbox", "--remote-pref", "zed", "--editor", "vscode", "--folder", "/w/a", "--folder", "/w/b",
                 "--code-workspace", "/w/x.code-workspace", "--", "/w/x.code-workspace"])
    }

    @Test func theAnswerIsOneLineOfJSONOrAReason() {
        let json = #"{"id":"vscode","editor":"VS Code","argv":["/usr/local/bin/code","--remote","ssh-remote+devbox","/w"],"remote":true}"#
        let ok = RemoteEditorCommand.parse(status: 0, output: json + "\n")
        #expect(ok.resolved?.editor == "VS Code" && ok.resolved?.id == "vscode")
        #expect(ok.resolved?.argv == ["/usr/local/bin/code", "--remote", "ssh-remote+devbox", "/w"])
        #expect(ok.resolved?.form(host: "devbox") == "ssh-remote+devbox")
        #expect(ok.resolved?.form(host: "other") == nil)
        let zed = RemoteEditorCommand.parse(status: 0, output: #"{"id":"zed","editor":"Zed","argv":["/bin/zed","ssh://devbox/w"],"remote":true}"#)
        #expect(zed.resolved?.form(host: "devbox") == "ssh://devbox")
        // A shell's noise before the line does not matter.
        #expect(RemoteEditorCommand.parse(status: 0, output: "note\n" + json).resolved != nil)
        #expect(RemoteEditorCommand.parse(status: 1, output: "sulky: GoLand cannot open files on another machine\n")
            == .unavailable("GoLand cannot open files on another machine"))
        #expect(RemoteEditorCommand.parse(status: 1, output: "sulky: no editor here can open files on another machine: install VS Code, Grok Build, Windsurf or Zed")
            .reason?.hasPrefix("no editor here can open files on another machine") == true)
        #expect(RemoteEditorCommand.parse(status: 1, output: "").reason == "exit 1")
        #expect(RemoteEditorCommand.parse(status: 0, output: "garbage").reason != nil)
        // Never an empty command.
        #expect(RemoteEditorCommand.parse(status: 0, output: #"{"id":"x","editor":"X","argv":[],"remote":true}"#).resolved == nil)
    }

    @Test func aReasonStandsBesideTheEditorsName() {
        #expect(RemoteEditorCommand.shortReason("VS Code is not installed on this machine", name: "VS Code") == "not installed on this machine")
        #expect(RemoteEditorCommand.shortReason("Zed has no command on this machine, which opening files on devbox needs", name: "Zed")
            == "has no command on this machine, which opening files on devbox needs")
        #expect(RemoteEditorCommand.shortReason("something else", name: "Zed") == "something else")
    }

    // MARK: Open in Editor

    private func config(remote: String = "", known: [EditorInfo]) -> EditorConfig {
        EditorConfig(name: "auto", remote: remote, known: known)
    }

    @Test func theMenuNamesTheEditorOnTheHost() {
        let vscode = RemoteEditorCommand.Outcome.resolved(.init(id: "vscode", editor: "VS Code", argv: ["code"]))
        let a = EditorAction(config: nil, remote: true, remoteEditor: vscode, host: "devbox")
        #expect(a.usable && a.menuEnabled && a.inlineVisible)
        #expect(a.titleName == "VS Code on devbox")
        #expect(a.opensCodeWorkspace)
        // The editor the daemon found on its own machine is no help here.
        let found = EditorConfig(name: "auto", resolved: EditorInfo(id: "zed", name: "Zed", path: "/usr/bin/zed"), available: true)
        #expect(!EditorAction(config: found, remote: true).usable)
        #expect(EditorAction(config: found, remote: true, remoteEditor: .unavailable("nothing"), host: "devbox").titleName == nil)
        // Without the host the app cannot name, so cannot open.
        #expect(!EditorAction(config: nil, remote: true, remoteEditor: vscode, host: nil).usable)
        // A local daemon ignores all of it.
        let local = EditorAction(config: found, remote: false, remoteEditor: vscode, host: "devbox")
        #expect(local.titleName == "Zed" && local.onHost == nil)
    }

    @Test func thePopUpGroupsWhatWorksAndWhatDoesNot() {
        let known = [EditorInfo(id: "vscode", name: "VS Code", remote: true), EditorInfo(id: "zed", name: "Zed", remote: true),
                     EditorInfo(id: "goland", name: "GoLand", remote: false), EditorInfo(id: "textmate", name: "TextMate", remote: false)]
        let vs = RemoteEditorCommand.Outcome.resolved(.init(id: "vscode", editor: "VS Code", argv: ["code", "--remote", "ssh-remote+devbox", "/"]))
        let probes: [String: RemoteEditorCommand.Outcome] = ["auto": vs, "vscode": vs, "zed": .unavailable("Zed is not installed on this machine")]
        let c = RemoteEditorChoices(config(known: known), probes: probes, host: "devbox")
        #expect(c.selection == "auto")
        #expect(c.automatic?.editor == "VS Code")
        #expect(c.opens.map(\.id) == ["vscode"])
        #expect(c.unavailable.map(\.id) == ["zed"] && c.unavailable.first?.reason == "not installed on this machine")
        #expect(c.noForm.map(\.id) == ["goland", "textmate"])
        #expect(c.note == .via("ssh-remote+devbox"))
        // Off and an editor set that stopped working.
        #expect(RemoteEditorChoices(config(remote: "off", known: known), probes: probes, host: "devbox").note == .off)
        let broken = RemoteEditorChoices(config(remote: "zed", known: known), probes: probes, host: "devbox")
        #expect(broken.selection == "zed" && broken.note == .none(reason: "Zed is not installed on this machine"))
        // Nothing opens, nothing probed yet.
        let none = RemoteEditorChoices(config(known: known), probes: ["auto": .unavailable("no editor here can open files on another machine: install VS Code")], host: "devbox")
        #expect(none.automatic == nil)
        #expect(none.note == .none(reason: "no editor here can open files on another machine: install VS Code"))
        #expect(RemoteEditorChoices(config(known: known), probes: [:], host: "devbox").note == .unknown)
    }

    // MARK: Hand Off

    /// The CLI's own line (cmd/sulky's TestHandoffFromHere).
    @Test func theHandOffCommandIsTheCLIs() {
        #expect(HandOff.sshCommand(host: "devbox", resume: "cd /srv/w && claude --resume abc")
            == "ssh -t devbox 'bash -lc '\\''cd /srv/w && claude --resume abc'\\'''")
    }

    @Test func theHintIsQuotedForTheRemoteShellAndThisOne() {
        let hint = "cd '/home/b/it'\\''s here' && claude --resume 3f2a91c0"
        let line = HandOff.sshCommand(host: "devbox", resume: hint)
        #expect(line.hasPrefix("ssh -t devbox '"))
        // This Mac's shell hands ssh one word; undoing one level gives the remote command line.
        #expect(Self.unquoteOnce(String(line.dropFirst("ssh -t devbox ".count))) == "bash -lc " + Self.quoteWord(hint))
        // An alias with a space or a quote cannot split the command.
        #expect(HandOff.sshCommand(host: "a b", resume: "x").hasPrefix("ssh -t 'a b' "))
        #expect(HandOff.sshCommand(host: "devbox", resume: "").hasSuffix("''"))
    }

    // MARK: SULKY_SSH_HOST

    @Test func terminalsAndTheTUIGetTheSSHHost() {
        let reach = DaemonReach.socket("/tmp/sulky-501/x.sock")
        #expect(reach.export(sshHost: "devbox") == "export SULKY_SOCKET=/tmp/sulky-501/x.sock\nexport SULKY_SSH_HOST=devbox")
        #expect(reach.export() == "export SULKY_SOCKET=/tmp/sulky-501/x.sock")
        #expect(reach.export(sshHost: "") == reach.export())
        let script = reach.script(binary: "sulky", arguments: ["ui"], sshHost: "dev box")
        #expect(script == "#!/bin/sh\nexport SULKY_SOCKET=/tmp/sulky-501/x.sock\nexport SULKY_SSH_HOST='dev box'\nexec sulky ui\n")
        #expect(DaemonReach.home("/h").script(binary: "sulky", arguments: ["ui"]) == "#!/bin/sh\nexport SULKY_HOME=/h\nexec sulky ui\n")
    }

    // The words a shell reads, for the test only: one level of single quotes.
    private static func quoteWord(_ s: String) -> String { "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'" }

    private static func unquoteOnce(_ s: String) -> String {
        var out = ""
        var i = s.startIndex
        var quoted = false
        while i < s.endIndex {
            let c = s[i]
            if quoted {
                if c == "'" { quoted = false } else { out.append(c) }
            } else if c == "'" {
                quoted = true
            } else if c == "\\", s.index(after: i) < s.endIndex {
                i = s.index(after: i)
                out.append(s[i])
            } else {
                out.append(c)
            }
            i = s.index(after: i)
        }
        return out
    }
}
