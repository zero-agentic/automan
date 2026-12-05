import SwiftUI

/// The person's messages Automan has not read yet, in a card right above
/// the message box: while the task runs, each with Edit and Withdraw, which
/// the model reads at its next step; once it ended and can go on, those
/// left unread, which Continue sends. It scrolls past `most` points.
struct PendingCard: View {
    @EnvironmentObject var m: AppModel
    let agent: AgentState
    let most: CGFloat
    /// The box's error line.
    @Binding var problem: String?
    @State private var editing: String?
    @State private var draft = ""
    /// The message being saved or withdrawn: it leaving the pending list
    /// is no sign that the model read it.
    @State private var changing: String?
    /// The rows' height, which the card takes up to `most`.
    @State private var height: CGFloat = 0

    private var running: Bool { agent.running }
    private var pending: [PendingMessage] { agent.pending ?? [] }

    var body: some View {
        ScrollView {
            rows.onGeometryChange(for: CGFloat.self) { $0.size.height } action: { height = $0 }
        }
        .scrollBounceBehavior(.basedOnSize)
        .frame(height: min(height, most))
        .background(RoundedRectangle(cornerRadius: 16, style: .continuous).fill(Color.boxCard))
        .overlay(RoundedRectangle(cornerRadius: 16, style: .continuous).strokeBorder(Color.boxLine2, lineWidth: 1))
        .onChange(of: pending.map(\.id)) { _, ids in
            // The model read the message while the person was editing it.
            if let e = editing, e != changing, !ids.contains(e) {
                editing = nil
                if running { problem = L.alreadyRead }
            }
        }
        .onChange(of: running) { editing = nil }
    }

    private var rows: some View {
        VStack(alignment: .leading, spacing: 10) {
            if !running {
                Text("Automan didn't read these before the task ended. Continue to send them.")
                    .font(.footnote).foregroundStyle(.secondary)
            }
            ForEach(pending) { row($0) }
        }
        .padding(.horizontal, 14)
        .padding(.vertical, 10)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private func row(_ msg: PendingMessage) -> some View {
        if running && editing == msg.id {
            VStack(alignment: .leading, spacing: 8) {
                TextField("Message for Automan", text: $draft, axis: .vertical)
                    .lineLimit(1...6)
                MessageTags(images: msg.images, screen: msg.screen)
                HStack {
                    Spacer()
                    Button("Cancel") { editing = nil }
                        .buttonStyle(.bordered)
                    Button("Save") { save(msg.id) }
                        .buttonStyle(.borderedProminent)
                        .disabled(changing != nil)
                }
                .controlSize(.small)
            }
        } else {
            Label {
                VStack(alignment: .leading, spacing: 4) {
                    Text(verbatim: msg.text).font(.callout)
                    MessageTags(images: msg.images, screen: msg.screen)
                    if running {
                        HStack(spacing: 16) {
                            Text("Automan reads this at its next step").font(.footnote).foregroundStyle(.secondary)
                            Spacer(minLength: 0)
                            Button("Edit") {
                                problem = nil
                                draft = msg.text
                                editing = msg.id
                            }
                            Button("Withdraw", role: .destructive) { withdraw(msg.id) }
                        }
                        .font(.footnote)
                        .buttonStyle(.borderless)
                        .disabled(changing != nil)
                    }
                }
            } icon: {
                Image(systemName: "ellipsis.bubble").foregroundStyle(.secondary)
            }
        }
    }

    private func save(_ id: String) {
        let t = draft
        problem = nil
        changing = id
        Task {
            defer { changing = nil }
            switch await m.editMessage(id, t) {
            case .ok, .gone, .ended:
                editing = nil
            case .read:
                editing = nil
                problem = L.alreadyRead
            case .failed(let why):
                problem = why
            }
        }
    }

    private func withdraw(_ id: String) {
        problem = nil
        changing = id
        Task {
            defer { changing = nil }
            switch await m.withdraw(id) {
            case .ok, .gone, .ended:
                break
            case .read:
                problem = L.alreadyRead
            case .failed(let why):
                problem = why
            }
        }
    }
}
