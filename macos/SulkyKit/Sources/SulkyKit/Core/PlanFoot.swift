import Foundation

/// Which plan windows the sidebar's foot shows of each account, and how
/// (SidebarFoot): a block per account with the main limit's windows and
/// another limit's window only when it binds; from three accounts one row
/// per account with its binding window, its meter dropped below 240 pt of
/// sidebar width; one head with the readings' ages. Pure: words and drawing
/// stay in the app.
public enum PlanFoot {
    /// Below this sidebar width the dense rows drop their meter, so the
    /// accounts' names keep their room (German at 220 pt cut “Antigrav…”).
    public static let meterFrom: Double = 240

    /// The dense rows draw a meter at this width; 0 is a width not measured
    /// yet, which draws it.
    public static func showsMeter(width: Double) -> Bool { width <= 0 || width >= meterFrom }

    /// How the foot draws `count` accounts: a block each, dense from
    /// `PlanAccounts.denseFrom` on.
    public static func layout(accounts count: Int) -> PlanAccounts.Layout {
        count >= PlanAccounts.denseFrom ? .dense : .full
    }

    /// The windows of an account's block, compact and expanded: the main
    /// limit's (an older daemon's Claude weeks per model, which it files
    /// under the main limit, left out), the shortest first, then the binding
    /// window when it belongs to another limit. A week-only account has its
    /// week alone.
    public static func windows(_ a: PlanAccounts.Account) -> [PlanWindow] {
        let main = a.main
        var ws = (main?.windows ?? []).filter { !(main?.limit.isEmpty == true && $0.window.hasPrefix("seven_day_")) }
        if let b = a.bindingWindow, !ws.contains(where: { $0.ref == b.ref }) { ws.append(b) }
        return ws
    }

    /// The limit a window of the block belongs to when it is not the
    /// block's main one (“Opus”, “Gemini Models”), for its row; nil for the
    /// main limit's windows.
    public static func otherLimit(_ w: PlanWindow, of a: PlanAccounts.Account) -> String? {
        let main = a.main?.limit ?? ""
        if w.limit != main {
            if !w.limitName.isEmpty { return w.limitName }
            return w.limit.isEmpty ? nil : w.limit
        }
        // An older daemon: Claude's week per model under the main limit.
        if w.limit.isEmpty, w.window.hasPrefix("seven_day_") {
            let model = w.window.dropFirst("seven_day_".count)
            return model.prefix(1).uppercased() + model.dropFirst()
        }
        return nil
    }

    /// The window a dense row shows: the binding one while it has a share
    /// or is at its limit; nil (“not near the limit”) while it names none.
    public static func denseWindow(_ a: PlanAccounts.Account, now: Date) -> PlanWindow? {
        guard let b = a.bindingWindow, !b.outdated(at: now), b.utilization != nil || b.reached(at: now) else { return nil }
        return b
    }

    /// The ages of the accounts' newest readings in seconds, the youngest
    /// and the oldest: the dense head's “1–8m ago”. Nil without accounts.
    public static func ages(_ accounts: [PlanAccounts.Account], now: Date) -> (low: Int, high: Int)? {
        let ages = accounts.compactMap { a in a.windows.map(\.reportedAt).max() }.map { max(0, Int(now.timeIntervalSince($0))) }
        guard let low = ages.min(), let high = ages.max() else { return nil }
        return (low, high)
    }

    /// Two compact durations as a range: “1m”, “8m” → “1–8m”; “1 Min.”,
    /// “8 Min.” → “1–8 Min.”; units that differ stay on both (“40s–8m”), the
    /// same duration once.
    public static func range(_ low: String, _ high: String) -> String {
        if low == high { return low }
        func split(_ s: String) -> (number: Substring, unit: Substring) {
            let i = s.firstIndex { !$0.isNumber } ?? s.endIndex
            return (s[..<i], s[i...])
        }
        let l = split(low), h = split(high)
        guard !l.number.isEmpty, !h.number.isEmpty, l.unit == h.unit else { return low + "–" + high }
        return l.number + "–" + high
    }
}
