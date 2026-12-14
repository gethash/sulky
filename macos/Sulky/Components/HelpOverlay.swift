import SwiftUI

/// `?` shows the keys over the window, grouped by what they act on. Groups,
/// rows and their order all come from the register (`AppCommand.help`), the
/// menus' source. Key caps are the only boxes; the panel is opaque `raised`.
struct HelpOverlay: View {
    var singleKeys = true
    /// The gallery includes reserved shortcuts. The app lists available
    /// commands.
    var includeUnready = false

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s4) {
            Grid(alignment: .topLeading, horizontalSpacing: 18, verticalSpacing: 0) {
                GridRow {
                    ForEach(HelpGroup.allCases, id: \.self) { g in
                        VStack(alignment: .leading, spacing: 6) {
                            Text(g.title).font(.style(.section)).foregroundStyle(Palette.dim)
                            ForEach(Self.rows(g, singleKeys: singleKeys, includeUnready: includeUnready)) { row in
                                HStack(spacing: Space.s2) {
                                    KeyCap(row.key).frame(minWidth: 30, alignment: .leading)
                                    Text(row.text).foregroundStyle(Palette.ink)
                                }
                            }
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
            }
            HStack {
                Text(singleKeys ? LocalizedStringResource("Single-key shortcuts are on – Settings › Keyboard", comment: "Help overlay foot")
                                : LocalizedStringResource("Single-key shortcuts are off – Settings › Keyboard", comment: "Help overlay foot"))
                Spacer()
                Text("? or Esc closes", comment: "Help overlay foot")
            }
            .font(.style(.meta))
            .foregroundStyle(Palette.dim)
        }
        .font(.style(.body))
        .padding(Space.s6)
        .frame(width: 760)
        .background(Palette.raised, in: RoundedRectangle(cornerRadius: Radius.panel))
        .accessibilityElement(children: .contain)
        .accessibilityAddTraits(.isModal)
    }

    /// One row: the key in its cap and what it does.
    struct Row: Identifiable {
        let id: CommandID
        let key: String
        let text: LocalizedStringResource
    }

    /// A group's rows in the order the register gives them.
    static func rows(_ g: HelpGroup, singleKeys: Bool, includeUnready: Bool = false) -> [Row] {
        AppCommand.all
            .compactMap { c -> (Int, Row)? in
                guard let h = c.help, h.group == g, includeUnready || c.ready, let key = cap(c, singleKeys: singleKeys) else { return nil }
                return (h.order, Row(id: c.id, key: key, text: h.text))
            }
            .sorted { $0.0 < $1.0 }
            .map(\.1)
    }

    /// The key a command's row shows, if it has one in this setting.
    static func cap(_ c: AppCommand, singleKeys: Bool) -> String? {
        switch c.help?.cap ?? .key {
        case .key:
            return (singleKeys ? c.key.map(display) : nil) ?? c.shortcut?.display
        case .shortcut:
            return c.shortcut?.display
        case .through(let last):
            guard let first = c.shortcut?.display, let end = AppCommand.command(last).shortcut?.display else { return nil }
            // “⌃1” … “⌃4” → “⌃1–4”: the shared modifiers once.
            let shared = zip(first, end).prefix { $0 == $1 }.count
            return first + "–" + end.dropFirst(shared)
        }
    }

    private static func display(_ key: String) -> String {
        key == " " ? String(localized: "Space", comment: "Key cap") : key
    }
}

/// A key in a cap: radius 4, a 0.5 pt `line-strong` edge, 11 pt.
struct KeyCap: View {
    let key: String
    init(_ key: String) { self.key = key }

    var body: some View {
        Text(verbatim: key)
            .font(.style(.meta))
            .foregroundStyle(Palette.ink)
            .padding(.horizontal, 5)
            .frame(minWidth: 18, minHeight: 16)
            .background(Palette.window, in: RoundedRectangle(cornerRadius: Radius.key))
            .overlay(RoundedRectangle(cornerRadius: Radius.key).strokeBorder(Palette.lineStrong, lineWidth: 0.5))
    }
}
