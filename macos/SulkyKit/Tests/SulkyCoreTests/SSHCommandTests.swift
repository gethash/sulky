import Foundation
import SulkyKit
import Testing

/// The app's own ssh connection: its paths, the checks before ssh sees a
/// host, and the argument lists of the master and its clients.
struct SSHCommandTests {
    /// Paths stay under macOS's 104-byte socket limit with ssh's suffix,
    /// differ per host and remote socket, and live in the 0700 directory.
    @Test func paths() {
        let ctl = SSHCommand.controlPath(uid: 501, host: "devbox", remote: "~/.sulky/run/sulky.sock")
        #expect(ctl.hasPrefix("/tmp/sulky-501/cm-"))
        #expect(ctl.utf8.count + 17 < 104)
        #expect(ctl != SSHCommand.controlPath(uid: 501, host: "devbox", remote: "/srv/sulky.sock"))
        #expect(ctl != SSHCommand.controlPath(uid: 501, host: "other", remote: "~/.sulky/run/sulky.sock"))
        let local = SSHCommand.localSocket(uid: 501, host: "devbox", remote: "~/.sulky/run/sulky.sock")
        #expect(local.hasPrefix("/tmp/sulky-501/") && local.hasSuffix(".sock"))
        #expect(local != SSHCommand.localSocket(uid: 501, host: "devbox", remote: "/srv/sulky.sock"))
        #expect(!local.contains(":"))
        #expect(SSHCommand.askpassSocket(uid: 501, pid: 42) == "/tmp/sulky-501/ask-42.sock")
        #expect(SSHCommand.oldLayoutSocket(uid: 501, host: "berk@localhost") == "/tmp/sulky-501-berk_localhost.sock")
    }

    @Test func validate() {
        #expect(SSHCommand.validate(host: "devbox", remote: "~/.sulky/run/sulky.sock") == nil)
        #expect(SSHCommand.validate(host: "berk@10.0.0.5", remote: "/run/sulky.sock") == nil)
        #expect(SSHCommand.validate(host: "", remote: "/a") == .emptyHost)
        #expect(SSHCommand.validate(host: "-oProxyCommand=x", remote: "/a") == .hostLooksLikeOption)
        #expect(SSHCommand.validate(host: "dev box", remote: "/a") == .hostHasSpace)
        #expect(SSHCommand.validate(host: "dev\u{7}box", remote: "/a") == .hostHasSpace)
        #expect(SSHCommand.validate(host: "devbox", remote: "/a:b") == .remoteHasColon)
        #expect(SSHCommand.validate(host: "devbox", remote: "run/sulky.sock") == .remoteNotAbsolute)
    }

    @Test func resolve() {
        #expect(SSHCommand.resolve(remote: "~/.sulky/run/sulky.sock", home: "/home/berk\n") == "/home/berk/.sulky/run/sulky.sock")
        #expect(SSHCommand.resolve(remote: "~/s.sock", home: "/") == "/s.sock")
        #expect(SSHCommand.resolve(remote: "/srv/s.sock", home: "") == "/srv/s.sock")
        #expect(SSHCommand.resolve(remote: "~/s.sock", home: "") == nil)
        #expect(SSHCommand.resolve(remote: "~/s.sock", home: "/odd:home") == nil)
    }

    /// `ssh -G` prints "true" for yes; ask and accept-new stay ask.
    @Test func strictKeepsYes() {
        #expect(SSHCommand.strictKeepsYes(sshG: "user berk\nstricthostkeychecking true\nport 22"))
        #expect(SSHCommand.strictKeepsYes(sshG: "stricthostkeychecking yes"))
        #expect(!SSHCommand.strictKeepsYes(sshG: "stricthostkeychecking ask"))
        #expect(!SSHCommand.strictKeepsYes(sshG: "stricthostkeychecking accept-new"))
        #expect(!SSHCommand.strictKeepsYes(sshG: ""))
    }

    /// The master forwards nothing from the config, never forks, never
    /// takes a password, and the host comes after `--`.
    @Test func masterArguments() {
        let a = SSHCommand.masterArguments(control: "/tmp/sulky-501/cm-x", host: "devbox", strictYes: false)
        #expect(Array(a.prefix(4)) == ["-M", "-S", "/tmp/sulky-501/cm-x", "-N"])
        #expect(Array(a.suffix(2)) == ["--", "devbox"])
        for o in ["ClearAllForwardings=yes", "ControlPersist=no", "ForkAfterAuthentication=no", "ForwardAgent=no",
                  "PasswordAuthentication=no", "KbdInteractiveAuthentication=no", "StrictHostKeyChecking=ask", "StreamLocalBindUnlink=yes"] {
            #expect(a.contains(o), "\(o)")
        }
        #expect(!a.contains("-L"))
        #expect(!a.contains { $0.hasPrefix("UserKnownHostsFile") })
        let strict = SSHCommand.masterArguments(control: "c", host: "h", strictYes: true, knownHosts: "/tmp/kh")
        #expect(strict.contains("StrictHostKeyChecking=yes"))
        #expect(strict.contains("UserKnownHostsFile=/tmp/kh"))
    }

    /// Every client ignores the config, never becomes a master and never
    /// dials the host itself.
    @Test func clientArguments() {
        let check = SSHCommand.clientArguments(control: "c", host: "devbox", operation: ["-O", "check"])
        #expect(check == ["-F", "none", "-o", "BatchMode=yes", "-o", "ControlMaster=no", "-o", "ProxyCommand=/usr/bin/false",
                          "-S", "c", "-O", "check", "--", "devbox"])
        let home = SSHCommand.clientArguments(control: "c", host: "devbox", command: "printf %s \"$HOME\"")
        #expect(Array(home.suffix(3)) == ["--", "devbox", "printf %s \"$HOME\""])
        #expect(SSHCommand.forward(local: "/tmp/a.sock", remote: "/home/b/s.sock") == ["-O", "forward", "-L", "/tmp/a.sock:/home/b/s.sock"])
    }

    @Test func masterPID() {
        #expect(SSHCommand.masterPID(check: "Master running (pid=4242)\r\n") == 4242)
        #expect(SSHCommand.masterPID(check: "Control socket connect(/tmp/x): No such file or directory") == nil)
    }

    @Test func keyWords() {
        #expect(SSHCommand.hostKeyFile(keyType: "ED25519") == "/etc/ssh/ssh_host_ed25519_key.pub")
        #expect(SSHCommand.hostKeyFile(keyType: "ECDSA") == "/etc/ssh/ssh_host_ecdsa_key.pub")
        #expect(SSHCommand.hostKeyFile(keyType: "weird") == nil)
        #expect(SSHCommand.presenceKeyType("Confirm user presence for key ED25519-SK SHA256:abc") == "ED25519-SK")
        #expect(SSHCommand.presenceKeyType("Touch it") == nil)
    }

    /// The tail keeps the last bytes from a whole line on.
    @Test func stderrTail() {
        var t = StderrTail(capacity: 16)
        t.append(Array("first line\n".utf8))
        #expect(t.text == "first line\n")
        t.append(Array("second\nthird\n".utf8))
        #expect(t.text == "second\nthird\n")
        var short = StderrTail()
        short.append(Array("a\nb".utf8))
        #expect(short.text == "a\nb")
    }
}
