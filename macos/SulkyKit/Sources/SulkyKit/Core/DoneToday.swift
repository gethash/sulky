import Foundation

/// The sidebar's Done today: what finished since midnight (a pull request
/// merged or opened), which entries the person hid for the day, and where
/// an entry of an archived workspace opens.
public enum DoneToday {
    /// What happened, without its words: the app localizes them.
    public enum Kind: Equatable, Sendable {
        /// A pull request merged: the workspace landed.
        case landed
        /// A pull request opened and not merged yet.
        case opened(url: String, number: Int)
    }

    public struct Entry: Identifiable, Equatable, Sendable {
        public var ref: String
        public var kind: Kind

        public init(ref: String, kind: Kind) {
            self.ref = ref
            self.kind = kind
        }

        /// One key per workspace and event, in no language: a hidden entry
        /// stays hidden after a change of language.
        public var id: String {
            switch kind {
            case .landed: ref + "/landed"
            case .opened(_, let number): ref + "/opened/" + String(number)
            }
        }
    }

    /// The entries of a digest since midnight: the merged ones, then the
    /// opened ones that did not merge since.
    public static func items(digest: DigestResult) -> [Entry] {
        var done = digest.merged.map { Entry(ref: $0.workspace, kind: .landed) }
        for pr in digest.opened where !digest.merged.contains(where: { $0.number == pr.number && $0.repo == pr.repo }) {
            done.append(Entry(ref: pr.workspace, kind: .opened(url: pr.url, number: pr.number)))
        }
        return done
    }

    /// The entries the person hid, for one day only: a set from an older
    /// day counts for nothing, so each day starts with everything shown.
    public struct Hidden: Codable, Equatable, Sendable {
        public var day: String
        public var ids: [String]

        public init(day: String = "", ids: [String] = []) {
            self.day = day
            self.ids = ids
        }

        /// The ids hidden on `day`.
        public func hidden(on day: String) -> Set<String> {
            self.day == day ? Set(ids) : []
        }

        public func visible(_ items: [Entry], on day: String) -> [Entry] {
            let gone = hidden(on: day)
            return gone.isEmpty ? items : items.filter { !gone.contains($0.id) }
        }

        /// Hides one entry; what an older day hid is dropped.
        public func hiding(_ id: String, on day: String) -> Hidden {
            var ids = hidden(on: day)
            ids.insert(id)
            return Hidden(day: day, ids: ids.sorted())
        }

        /// Hides all of `ids` (Clear Done today).
        public func clearing(_ ids: [String], on day: String) -> Hidden {
            Hidden(day: day, ids: hidden(on: day).union(ids).sorted())
        }
    }

    /// The local calendar day of a date, “2026-12-15”: the key of `Hidden`.
    public static func day(_ date: Date, calendar: Calendar = .current) -> String {
        let c = calendar.dateComponents([.year, .month, .day], from: date)
        return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
    }

    /// The workspace an entry means once it is archived: the newest archived
    /// one of that short name (a name can be archived and made again).
    public static func archived(name: String, in archived: [Workspace]) -> Workspace? {
        archived.filter { $0.name == name }.max { $0.archivedAt < $1.archivedAt }
    }

    /// The short name of a workspace ref, “shop/search-ui” → “search-ui”.
    public static func name(ofRef ref: String) -> String {
        ref.split(separator: "/", maxSplits: 1).last.map(String.init) ?? ref
    }
}
