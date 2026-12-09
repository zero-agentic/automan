import SwiftUI

/// A task's steps with the summaries of its earlier steps where they were
/// written, and a summary that failed where it failed (apps/desktop/ui/threadstream.go).
struct StepLines: View {
    let steps: [Step]
    let agent: AgentState?

    var body: some View {
        if let a = agent {
            ForEach(Array(a.lines(steps: steps.count).enumerated()), id: \.offset) { _, line in
                switch line {
                case .step(let i): StepRow(step: steps[i])
                case .summary(let c): summary(c, priced: a.priced == true)
                case .failed: failed
                }
            }
        } else {
            ForEach(Array(steps.enumerated()), id: \.offset) { _, s in StepRow(step: s) }
        }
    }

    private func summary(_ c: CompactionState, priced: Bool) -> some View {
        Label {
            Text(verbatim: L.compaction(c, priced: priced)).monospacedDigit()
        } icon: {
            Image(systemName: "square.stack.3d.up")
        }
        .font(.footnote)
        .foregroundStyle(.secondary)
    }

    private var failed: some View {
        Label {
            Text("Couldn't summarize the earlier steps")
        } icon: {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(Color.automanAmber)
        }
        .font(.callout)
    }
}

/// What follows a running task's steps: the summary being written, or the
/// answer streaming in, its thinking folded above its words.
struct StreamRows: View {
    let agent: AgentState
    @Binding var thinkingOpen: Bool

    var body: some View {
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
