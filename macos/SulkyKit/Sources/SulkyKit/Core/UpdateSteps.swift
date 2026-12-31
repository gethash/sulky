import Foundation

/// Copy Update Steps (board 113): the shell lines that put this app's
/// sulky on the daemon's Linux machine, as docs/guide/linux.md installs it:
/// the release archive checked against SHA256SUMS, installed into
/// `~/.local/bin` without sudo and swapped in by a rename, then `sulky
/// install`, which restarts the unit on the new binary. Running agents keep
/// running in their shims.
public enum UpdateSteps {
    /// The release the archives come from.
    public static let releases = "https://github.com/gethash/sulky/releases/download"

    /// The steps for `host`, to update to `version` (this app's, "0.5.0" or
    /// "v0.5.0"). A development build has no release: the version line
    /// then asks for one.
    public static func text(host: String, version: String) -> String {
        let v = release(version)
        let tag = v.map { "v=\($0)" } ?? "v=vX.Y.Z   # the sulky release to install: this app is a development build"
        return """
        # Update sulky on \(host) – run these there, as the user the agents run as.
        \(tag)
        arch=$(uname -m | sed -e s/x86_64/amd64/ -e s/aarch64/arm64/)
        cd "$(mktemp -d)"
        curl -fLO \(releases)/$v/sulky-$v-linux-$arch.tar.gz
        curl -fLO \(releases)/$v/SHA256SUMS
        sha256sum --ignore-missing -c SHA256SUMS
        tar -xzf sulky-$v-linux-$arch.tar.gz
        mkdir -p ~/.local/bin
        install -m 755 sulky-$v-linux-$arch/sulky ~/.local/bin/sulky.new
        mv -f ~/.local/bin/sulky.new ~/.local/bin/sulky
        ~/.local/bin/sulky install
        # Then Reconnect in sulky.app.

        """
    }

    /// "v0.5.0" for a release version, nil for a development build
    /// (empty, 0.0.0 or anything that is not x.y.z).
    public static func release(_ version: String) -> String? {
        let bare = version.hasPrefix("v") ? String(version.dropFirst()) : version
        let parts = bare.split(separator: ".", omittingEmptySubsequences: false)
        guard parts.count == 3, parts.allSatisfy({ !$0.isEmpty && $0.allSatisfy(\.isNumber) }), bare != "0.0.0" else { return nil }
        return "v" + bare
    }
}
