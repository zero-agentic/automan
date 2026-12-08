import SwiftUI

/// The person's messages Automan has not read yet, in a card right above
/// the message box while the task runs, as pi shows them above its editor:
/// one row each, those sent now first, and Edit queued, which takes them
/// back into the box. It scrolls past `most` points.
struct QueuedCard: View {
    let agent: AgentState
    let most: CGFloat
    let edit: () -> Void
    /// The rows' height, which the card takes up to `most`.
    @State private var height: CGFloat = 0

    var body: some View {
        ScrollView {
            rows.onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
        }
        .scrollBounceBehavior(.basedOnSize)
        .frame(height: min(height, most))
        .background(RoundedRectangle(cornerRadius: 16, style: .continuous).fill(Color.boxCard))
        .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous).strokeBorder(Color.boxLine2, lineWidth: 1))
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text("Messages waiting for Automan"))
    }

    private var rows: some View {
        VStack(alignment: .leading, spacing: 8) {
            ForEach(agent.steering ?? []) { row($0, Text("Send now")) }
            ForEach(agent.follow_up ?? []) { row($0, Text("Send when done")) }
            Button(action: edit) {
                Label("Edit queued", systemImage: "arrow.turn.left.up")
            }
            .font(.footnote.weight(.semibold))
            .foregroundStyle(Color.automanAccent)
            .buttonStyle(.borderless)
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func row(_ msg: QueuedMessage, _ label: Text) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            (label.foregroundStyle(Color.boxInk3) + Text(verbatim: " · ").foregroundStyle(Color.boxInk3)
                + Text(verbatim: msg.text).foregroundStyle(Color.boxInk2))
                .font(.footnote)
                .lineLimit(2)
            MessageTags(images: msg.images, screen: msg.screen)
        }
    }
}
