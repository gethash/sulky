# macOS Notification Center

Probed on 2026-12-14, macOS 27.2 (Darwin 27.2.0), Apple silicon, with the dev build of sulky.app (`io.sulky.dev`, signed with Apple Development, Hardened Runtime) installed in `/Applications` and already allowed to notify.

## osascript posts as Script Editor

`osascript -e 'display notification …'` is credited to Script Editor: its name and icon in the banner, a click opens Script Editor, and the switch sits under Script Editor in System Settings › Notifications. This is what the daemon's own notifications looked like while the app was closed.

## The app's executable, run directly, posts as the app

Running `/Applications/sulky.app/Contents/MacOS/Sulky --post-notification` from a shell (not through LaunchServices, the app not running) and posting through `UNUserNotificationCenter`:

- The banner shows as sulky, with its icon, under sulky's entry in System Settings.
- The permission is the app's: `authorizationStatus` reads what the person answered in the app.
- A click on the banner launches the app through LaunchServices and opens it.

## A bundle macOS has not allowed is refused without a prompt

A throwaway bundle (`io.sulky.probe`) under `/private/tmp`, signed ad hoc and later with Apple Development, got `UNErrorDomain` code 1 "Notifications are not allowed for this application" from `requestAuthorization`. That happened both when it was run directly and when it was launched with `open`, and macOS never showed a prompt. The location or the bare bundle is the likely cause; it was not narrowed down. The poster therefore never asks itself: before the app's first-run setup has asked, the daemon falls back to osascript.
