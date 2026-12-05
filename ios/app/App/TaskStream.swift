import SwiftUI

/// What follows a task's steps (ui/threadstream.go): the summaries of its
/// earlier steps, a summary that failed, and, while it runs, the summary
/// being written or the answer streaming in, its thinking folded above
/// its words.
struct StreamRows: View {
    let agent: AgentState
    @Binding var thinkingOpen: Bool

    var body: some View {
        ForEach(agent.compactions ?? [], id: \.self) { c in
            Label {
                Text(verbatim: L.compaction(c, priced: agent.priced == true)).monospacedDigit()
            } icon: {
                Image(systemName: "square.stack.3d.up")
            }
            .font(.footnote)
            .foregroundStyle(.secondary)
        }
        if agent.compact_failed == true {
            Label {
                Text("Couldn't summarize the earlier steps")
            } icon: {
                Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(Color.automanAmber)
            }
            .font(.callout)
        }
        if agent.compacting != nil {
            Label {
                Text("Summarizing earlier steps…")
            } icon: {
                ProgressView().controlSize(.small)
            }
            .font(.callout)
        } else if let live = agent.live {
            if let th = live.thinking, !th.isEmpty { thinking(th) }
            if let tx = live.text, !tx.isEmpty {
                Label {
                    Text(verbatim: tx).font(.callout).textSelection(.enabled)
                } icon: {
                    Image(systemName: "circle.fill").font(.system(size: 8)).foregroundStyle(Color.automanGreen)
                }
                .transaction { $0.animation = nil }
            }
        }
    }

    private func thinking(_ th: String) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Button {
                thinkingOpen.toggle()
            } label: {
                Label {
                    HStack(spacing: 4) {
                        Text("Thinking")
                        Image(systemName: "chevron.right")
                            .font(.caption2.weight(.semibold))
                            .rotationEffect(.degrees(thinkingOpen ? 90 : 0))
                    }
                } icon: {
                    Image(systemName: "lightbulb")
                }
                .font(.callout)
                .foregroundStyle(Color.secondary)
            }
            .buttonStyle(.borderless)
            .accessibilityAddTraits(thinkingOpen ? .isSelected : [])
            if thinkingOpen {
                Text(verbatim: th)
                    .font(.footnote)
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
                    .padding(.leading, 10)
                    .overlay(alignment: .leading) { Rectangle().fill(.quaternary).frame(width: 1) }
                    .padding(.leading, 28)
                    .transaction { $0.animation = nil }
            }
        }
    }
}

/// How much of the model's window the task fills: a ring, amber from 80%,
/// with the share beside it ("about" after a summary); its numbers on a
/// tap. Nothing while the window is unknown or before the first answer
/// (ui/contextmeter.go).
struct ContextRing: View {
    let context: ContextState?
    @State private var showing = false

    var body: some View {
        if let c = context, c.window > 0, c.tokens > 0 {
            let pct = min(100, c.tokens * 100 / c.window)
            let tint: Color = pct >= 80 ? .automanAmber : .secondary
            let full = L.context(pct, used: c.tokens, window: c.window, about: c.estimated)
            Button { showing = true } label: {
                HStack(spacing: 5) {
                    ZStack {
                        Circle().stroke(tint.opacity(0.25), lineWidth: 2)
                        Circle().trim(from: 0, to: CGFloat(pct) / 100)
                            .stroke(tint, style: StrokeStyle(lineWidth: 2, lineCap: .round))
                            .rotationEffect(.degrees(-90))
                    }
                    .frame(width: 14, height: 14)
                    Text(verbatim: L.contextShort(pct, about: c.estimated))
                        .font(.footnote.monospacedDigit())
                        .foregroundStyle(tint)
                }
            }
            .buttonStyle(.borderless)
            .accessibilityLabel(Text(verbatim: full))
            .popover(isPresented: $showing) {
                Text(verbatim: full)
                    .font(.footnote.monospacedDigit())
                    .padding()
                    .presentationCompactAdaptation(.popover)
            }
        }
    }
}
