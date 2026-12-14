#!/bin/bash
# Runs once as root inside the test VM (`vm.sh provision`): what XCUITest
# needs from a Mac nobody sits at. Safe to run again; a step that fails is
# reported and the others still run.
set -uo pipefail
user=${SUDO_USER:?run with sudo}
xcode=/Applications/Xcode.app
failed=0

step() {
	local what=$1
	shift
	if "$@"; then
		echo "vm-provision: ok      $what"
	else
		echo "vm-provision: FAILED  $what" >&2
		failed=1
	fi
}

step "select Xcode" xcode-select --switch "$xcode"
step "accept the Xcode license" xcodebuild -license accept
step "Xcode's first launch" xcodebuild -runFirstLaunch
# Lets the user run tests and debug without an admin prompt.
step "developer mode" DevToolsSecurity -enable
step "user in _developer" dseditgroup -o edit -a "$user" -t user _developer
# No sleep and no locked screen in the middle of a run.
step "no sleep" pmset -a sleep 0 displaysleep 0 disksleep 0
step "no screen saver" sudo -u "$user" defaults -currentHost write com.apple.screensaver idleTime -int 0
# XCUITest may drive the UI without the "control this computer" prompt.
# The tool asks for an admin's name and password itself, even under sudo.
echo "vm-provision: automation mode asks for the VM user's name and password:"
step "automation mode without authentication" automationmodetool enable-automationmode-without-authentication
automationmodetool | sed 's/^/vm-provision:   /'

echo "vm-provision: Accessibility for the test runner (MenusUITests) is a click"
echo "in the VM: System Settings › Privacy & Security › Accessibility."
exit $failed
