import SwiftUI

/// The model of the message box: the models of every service with a key
/// saved (and of the one in use), and at its end the context used, the
/// limit a task has and today's use. Before a task starts it chooses the
/// next task's model, as Settings › AI model does; while a task runs, or
/// before it continues, it changes that task's.
struct ModelSheet: View {
    @EnvironmentObject var m: AppModel
    @Environment(\.dismiss) private var dismiss
    /// Whether it changes the task, else the next task.
    let forTask: Bool
    /// After it chose the next task's model.
    let picked: () -> Void
    /// The row whose change the core is taking.
    @State private var busy: String?
    @State private var problem: String?
    /// Changes when it chose the next task's model.
    @State private var rev = 0

    private var agent: AgentState? { forTask ? m.state?.agent : nil }

    /// The service and model in use: the task's, else the next task's.
    private var current: (service: String, model: String) {
        if let a = agent { return (a.service ?? "", a.model) }
        _ = rev
        return (TaskSettings.serviceID, TaskSettings.model)
    }

    var body: some View {
        NavigationStack {
            List {
                if let p = problem {
                    Section { Label(p, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red) }
                }
                let cur = current
                ForEach(services(cur.service)) { s in
                    Section {
                        ForEach(models(s, cur), id: \.self) { model in
                            row(s.modelName(model), id: s.id + "/" + model, chosen: s.id == cur.service && model == cur.model) {
                                setModel(s, model)
                            }
                        }
                    } header: {
                        Text(verbatim: s.label)
                    }
                }
                numbers
            }
            .navigationTitle("Model")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
            }
        }
        .tint(.automanAccent)
        .onChange(of: m.state?.agent == nil) { _, gone in if gone && forTask { dismiss() } }
        #if DEBUG
        .task {
            guard let p = Demo.pick?.split(separator: "/", maxSplits: 1), p.count == 2,
                  let s = ModelService.byID(String(p[0])) else { return }
            setModel(s, String(p[1]))
        }
        #endif
    }

    // MARK: The numbers

    @ViewBuilder private var numbers: some View {
        let today = UsageRow.total(m.usage, since: UsageRow.day(back: 0))
        Section {
            if let c = agent?.context, c.window > 0 || c.tokens > 0 {
                LabeledContent("Context usage") {
                    Text(verbatim: L.contextNumbers(used: c.tokens, window: c.window)).monospacedDigit()
                }
            }
            LabeledContent("Cost per task") { Text(verbatim: limit) }
            if today.tokens > 0 {
                LabeledContent("Today") { Text(verbatim: L.amount(today)).monospacedDigit() }
            }
        }
    }

    /// The task's cost limit, else the next task's.
    private var limit: String {
        if let a = agent, let c = a.max_cost, c > 0 { return L.costLimit(priced: a.priced == true, maxCost: c) }
        return L.costLimit(priced: TaskSettings.isPriced, maxCost: TaskSettings.maxCost)
    }

    // MARK: The models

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

    /// The services offered: those with a key saved, the one in use, and
    /// Settings' when it needs no key.
    private func services(_ inUse: String) -> [ModelService] {
        var keyed = Set(ModelService.all.filter { TaskSettings.key($0) != nil }.map(\.id))
        #if DEBUG
        if m.demo { keyed = Demo.keyed }
        #endif
        return ModelService.all.filter { s in
            keyed.contains(s.id) || s.id == inUse || (s.keyOptional && s.id == TaskSettings.serviceID)
        }
    }

    /// A service's models: those it suggests, else the one Settings keeps
    /// for it, and the one in use when it is not among them.
    private func models(_ s: ModelService, _ cur: (service: String, model: String)) -> [String] {
        var list = s.suggested.map(\.id)
        if list.isEmpty {
            let saved = TaskSettings.model(s)
            if !saved.isEmpty { list.append(saved) }
        }
        if s.id == cur.service, !cur.model.isEmpty, !list.contains(cur.model) { list.append(cur.model) }
        return list
    }

    private func setModel(_ s: ModelService, _ model: String) {
        let cur = current
        guard !(s.id == cur.service && model == cur.model) else { return }
        guard forTask else {
            TaskSettings.setService(s.id)
            TaskSettings.setModel(s, model)
            rev += 1
            picked()
            return
        }
        problem = nil
        busy = s.id + "/" + model
        Task {
            problem = await m.setTaskModel(s, model)
            busy = nil
        }
    }
}
