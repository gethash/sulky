import Foundation

extension AppSettings {
    /// The absolute path the app installed sulky to on each host
    /// ("/home/berk/.local/bin/sulky"), by the ssh host as typed. A host
    /// without `~/.local/bin` on its non-login PATH needs the absolute path
    /// for everything that runs sulky there. Not a setting of the person's:
    /// it is what the app last did, kept beside the other app settings.
    var hostSulkyPaths: [String: String] {
        get { store.dictionary(forKey: "hostSulkyPaths") as? [String: String] ?? [:] }
        set { store.set(newValue, forKey: "hostSulkyPaths") }
    }

    /// The remembered path on the current external host, if any.
    var sulkyPathOnHost: String? {
        sshHost.isEmpty ? nil : hostSulkyPaths[sshHost]
    }
}
