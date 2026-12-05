import SwiftUI

/// The task's model and reasoning level, under the field for messages:
/// tapping it opens TaskModelSheet. The context ring sits at its end.
struct TaskModelChip: View {
    let agent: AgentState
    @State private var open = false

    var body: some View {
        HStack(spacing: 10) {
            Button { open = true } label: {
                HStack(spacing: 5) {
                    Text(verbatim: label).lineLimit(1)
                    Image(systemName: "chevron.down").font(.caption2.weight(.semibold))
                }
                .font(.footnote.weight(.medium))
                .foregroundStyle(Color.secondary)
                .padding(.horizontal, 10)
                .padding(.vertical, 5)
                .background(Capsule().fill(Color.secondary.opacity(0.12)))
            }
            .buttonStyle(.borderless)
            Spacer(minLength: 0)
            ContextRing(context: agent.context)
        }
        .sheet(isPresented: $open) { TaskModelSheet() }
        #if DEBUG
        .onAppear { if Demo.open == "model" { open = true } }
        #endif
    }

    /// The model as the person reads it, and the level its requests go at
    /// when it reasons.
    private var label: String {
        let name = agent.service.flatMap(ModelService.byID)?.modelName(agent.model) ?? agent.model
        guard !(agent.levels ?? []).isEmpty, let l = agent.thinking_used else { return name }
        return name + " · " + L.level(l)
    }
}

/// Changes the model and the reasoning level of the task that runs, or
/// of the one that ended, before it continues. The models are those of
/// every service with a key saved (and of the task's own); the levels are
/// the task's model's, as the core says.
struct TaskModelSheet: View {
    @EnvironmentObject var m: AppModel
    @Environment(\.dismiss) private var dismiss
    /// The row whose change the core is taking.
    @State private var busy: String?
    @State private var problem: String?

    var body: some View {
        NavigationStack {
            List {
                if let p = problem {
                    Section { Label(p, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red) }
                }
                if let a = m.state?.agent {
                    let lv = Reasoning.choices(a.levels ?? [])
                    if !lv.isEmpty {
                        Section("Reasoning") {
                            ForEach(lv, id: \.self) { l in
                                row(L.level(l), id: "level/" + l, chosen: l == a.thinking_used) { setLevel(l) }
                            }
                        }
                    }
                    ForEach(services(a)) { s in
                        Section {
                            ForEach(models(s, a), id: \.self) { model in
                                row(s.modelName(model), id: s.id + "/" + model, chosen: s.id == a.service && model == a.model) {
                                    setModel(s, model)
                                }
                            }
                        } header: {
                            Text(verbatim: s.label)
                        }
                    }
                }
            }
            .navigationTitle("Model")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
            }
        }
        .tint(.automanAccent)
        .onChange(of: m.state?.agent == nil) { _, gone in if gone { dismiss() } }
        #if DEBUG
        .task {
            guard let p = Demo.pick?.split(separator: "/", maxSplits: 1), p.count == 2,
                  let s = ModelService.byID(String(p[0])) else { return }
            setModel(s, String(p[1]))
        }
        #endif
    }

    private func row(_ name: String, id: String, chosen: Bool, action: @escaping () -> Void) -> some View {
        Button(action: action) {
            HStack {
                Text(verbatim: name).foregroundStyle(Color.primary)
                Spacer()
                if busy == id {
                    ProgressView()
                } else if chosen {
                    Image(systemName: "checkmark").fontWeight(.semibold).foregroundStyle(Color.automanAccent)
                }
            }
        }
        .disabled(busy != nil)
        .accessibilityAddTraits(chosen ? .isSelected : [])
    }

    /// The services the task may switch to: those with a key saved, the
    /// ones that need none when Settings or the task uses them, and the
    /// task's own.
    private func services(_ a: AgentState) -> [ModelService] {
        var keyed = Set(ModelService.all.filter { TaskSettings.key($0) != nil }.map(\.id))
        #if DEBUG
        if m.demo { keyed = Demo.keyed }
        #endif
        return ModelService.all.filter { s in
            keyed.contains(s.id) || s.id == a.service || (s.keyOptional && s.id == TaskSettings.serviceID)
        }
    }

    /// A service's models: those it suggests, else the one Settings keeps
    /// for it, and the task's own when it is not among them.
    private func models(_ s: ModelService, _ a: AgentState) -> [String] {
        var list = s.suggested.map(\.id)
        if list.isEmpty {
            let saved = TaskSettings.model(s)
            if !saved.isEmpty { list.append(saved) }
        }
        if s.id == a.service, !a.model.isEmpty, !list.contains(a.model) { list.append(a.model) }
        return list
    }

    private func setModel(_ s: ModelService, _ model: String) {
        guard let a = m.state?.agent, !(s.id == a.service && model == a.model) else { return }
        change(s.id + "/" + model) { await m.setTaskModel(s, model) }
    }

    private func setLevel(_ l: String) {
        guard m.state?.agent?.thinking_used != l else { return }
        change("level/" + l) { await m.setTaskThinking(l) }
    }

    private func change(_ id: String, _ run: @escaping () async -> String?) {
        problem = nil
        busy = id
        Task {
            problem = await run()
            busy = nil
        }
    }
}
