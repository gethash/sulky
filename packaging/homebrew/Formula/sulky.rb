# The formula of gethash/homebrew-tap (M7 phase 8): only the CLI (daemon,
# shims, TUI), built from the tagged source; the app is the cask sulky-app.
# Kept here beside the code; packaging/homebrew/bump.sh sets url and sha256
# for a release, then the file is copied to the tap.
class Sulky < Formula
  desc "Cockpit for coding agents in git worktrees"
  homepage "https://sulky.io"
  url "https://github.com/gethash/sulky/archive/refs/tags/v0.1.0.tar.gz"
  sha256 "d5f2528d287f55995ce49b3e7499817c0aaf9fa140cae8989a9fed83ef52c941"
  license "Apache-2.0"
  head "https://github.com/gethash/sulky.git", branch: "main"

  depends_on "go" => :build

  def install
    # modernc sqlite is pure Go: no cgo.
    ENV["CGO_ENABLED"] = "0"
    system "go", "build", *std_go_args(ldflags: "-s -w -X main.version=v#{version}"), "./cmd/sulky"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/sulky --version")
    ENV["SULKY_HOME"] = testpath/".sulky"
    assert_match "daemon", shell_output("#{bin}/sulky status 2>&1", 1)
  end
end
