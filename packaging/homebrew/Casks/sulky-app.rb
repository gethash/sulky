# The cask of gethash/homebrew-tap (M7 phase 8): sulky.app with the daemon
# and the CLI inside. Kept here beside the code; packaging/homebrew/bump.sh
# sets version and sha256 for a release, then the file is copied to the tap.
cask "sulky-app" do
  version "0.1.0"
  sha256 "18dd281ae13b289f4dae0f165d427c27356666a1a68d94fb9cebf53c97901733"

  url "https://github.com/gethash/sulky/releases/download/v#{version}/sulky-#{version}.dmg"
  name "sulky"
  desc "Cockpit for coding agents in git worktrees"
  homepage "https://sulky.io/"

  livecheck do
    url "https://github.com/gethash/sulky/releases/latest/download/appcast.xml"
    strategy :sparkle, &:short_version
  end

  auto_updates true
  depends_on arch: :arm64
  depends_on formula: "node"
  depends_on macos: :tahoe

  app "sulky.app"
  binary "#{appdir}/sulky.app/Contents/Helpers/sulky"

  # The daemon's agent (SMAppService, io.sulky.daemon) goes first, then
  # the app. Sessions keep running in their shims; the next daemon
  # reattaches them.
  uninstall launchctl: "io.sulky.daemon",
            quit:      "io.sulky"

  zap trash: [
    "~/.sulky",
    "~/Library/*/io.sulky*",
  ]

  caveats do
    license "https://github.com/gethash/sulky/blob/main/LICENSE"
  end
end
