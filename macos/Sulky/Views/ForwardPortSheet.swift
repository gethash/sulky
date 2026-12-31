import SulkyKit
import SwiftUI

/// “Forward port 5173 from devbox?” (board 523): a link to a port outside
/// the workspace's own. A sheet, not an alert: it names the port, the one
/// on this Mac and what stays closed. Asked once per port and connection.
struct ForwardPortSheet: View {
    let ask: RemotePorts.Ask
    let answer: (Bool) -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: Space.s3) {
            Text("Forward port \(String(ask.port)) from \(ask.host)?", comment: "Forward port sheet: title")
                .font(.style(.title))
                .foregroundStyle(Palette.ink)
            Text(verbatim: explanation(ask))
                .foregroundStyle(Palette.dim)
                .fixedSize(horizontal: false, vertical: true)
            HStack(spacing: Space.s2) {
                Spacer()
                Button { answer(false) } label: { Text("Don't Forward", comment: "Forward port sheet") }
                    .keyboardShortcut(.cancelAction)
                    .accessibilityIdentifier("forward.decline")
                Button { answer(true) } label: { Text("Forward Port", comment: "Forward port sheet") }
                    .keyboardShortcut(.defaultAction)
                    .accessibilityIdentifier("forward.accept")
            }
            .padding(.top, Space.s1)
        }
        .font(.style(.body))
        .padding(Space.s5)
        .frame(width: 440)
        .accessibilityIdentifier("forward.sheet")
    }

    /// Where the port stands against the workspace's block, what the
    /// forward does and what it leaves closed.
    private func explanation(_ a: RemotePorts.Ask) -> String {
        let outside: String
        if let block = a.block {
            outside = String(localized: "Port \(String(a.port)) is outside this workspace's ports (\(String(block.lowerBound))–\(String(block.upperBound))).",
                             comment: "Forward port sheet: the port is not one of the workspace's block")
        } else {
            outside = String(localized: "Port \(String(a.port)) is not one of this workspace's ports.", comment: "Forward port sheet: the workspace has no block")
        }
        let does = String(localized: "sulky would open localhost:\(String(a.local)) on this Mac and carry it to port \(String(a.port)) on \(a.host) for as long as the connection lasts. Nothing else on \(a.host) becomes reachable.",
                          comment: "Forward port sheet: what the forward does")
        return outside + " " + does
    }
}
