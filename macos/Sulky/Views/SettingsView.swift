import SulkyKit
import SwiftUI

/// Settings (⌘,) after the boards (50–55): projects, harnesses, approval
/// policies, notifications, keyboard and the daemon, as toolbar tabs. Every
/// tab has one width, so switching never moves the toolbar or the window's
/// sides; only the height follows the tab.
struct SettingsView: View {
    /// The one width of every tab.
    static let width: CGFloat = 940

    @Environment(AppModel.self) private var model

    var body: some View {
        @Bindable var model = model
        // The tab is the model's, so the palette and Edit Pattern… open a pane.
        TabView(selection: $model.settingsTab) {
            Tab(String(localized: "Projects", comment: "Settings tab"), systemImage: "folder", value: SettingsTab.projects) {
                ProjectSettings().frame(width: Self.width, height: 680)
            }
            Tab(String(localized: "Harnesses", comment: "Settings tab"), systemImage: "cpu", value: SettingsTab.harnesses) {
                HarnessSettings(fit: 420...640).frame(width: Self.width)
            }
            Tab(String(localized: "Approvals", comment: "Settings tab"), systemImage: "checkmark.shield", value: SettingsTab.approvals) {
                PolicySettings().frame(width: Self.width, height: 500)
            }
            Tab(String(localized: "Notifications", comment: "Settings tab"), systemImage: "bell.badge", value: SettingsTab.notifications) {
                NotificationSettings().frame(width: Self.width)
            }
            Tab(String(localized: "Keyboard", comment: "Settings tab"), systemImage: "keyboard", value: SettingsTab.keyboard) {
                KeyboardSettings().frame(width: Self.width)
            }
            Tab(String(localized: "Daemon", comment: "Settings tab"), systemImage: "server.rack", value: SettingsTab.daemon) {
                DaemonSettings().frame(width: Self.width)
            }
        }
    }
}
