import SwiftUI

/// The message box at the bottom of the task screen, as desktop Automan's
/// (apps/desktop/ui/composer.go): what goes with the message, the field, and the
/// toolbar with Attach, Reasoning, the permission mode, the model, the
/// context meter and Send (or the mic; while the task runs, Stop). One box
/// for a new task, a message while the task runs, Continue, and the answer
/// to a request that waits, which has only the field, Stop and Send
/// (BoxMode).
struct MessageBox: View {
    @EnvironmentObject var m: AppModel
    let mode: BoxMode
    @Binding var text: String
    @Binding var x: Attachments
    /// What a shortcut passed along with a new task (NewTaskIntent).
    @Binding var shared: SharedText
    /// A new task's permission mode; "" follows the default.
    @Binding var draftMode: String
    @Binding var problem: String?
    var typing: FocusState<Bool>.Binding
    @ObservedObject var dictation: Dictation
    /// Changes when Settings closes, which may change the next task's model.
    let settingsRev: Int
    @AppStorage("service") private var service = ""
    @AppStorage("thinking") private var thinking = Reasoning.standard
    /// Changes when the model sheet picks the next task's model.
    @State private var picked = 0
    @State private var sending = false
    @State private var hold = BoxHold()
    /// The box's text when the mic started: what is heard goes after it.
    @State private var beforeVoice = ""

    private var agent: AgentState? { mode == .start ? nil : m.state?.agent }
    private var role: BoxRole { BoxRole(mode: mode, need: mode.answers ? m.state?.needs.first?.id : nil) }
    private var can: Bool {
        !sending && mode.canSend(text: text, x, computer: m.state?.computer != nil)
    }

    /// Nothing to send: the mic takes Send's place.
    private var empty: Bool {
        text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && x.isEmpty && x.loading == 0
    }

    var body: some View {
        let focused = typing.wrappedValue
        VStack(alignment: .leading, spacing: 0) {
            if !mode.answers && (!x.isEmpty || x.loading > 0 || (mode == .start && !shared.isEmpty)) {
                HStack(spacing: 6) {
                    AttachmentChips(x: $x)
                    if mode == .start && !shared.isEmpty { sharedChip }
                }
                .padding(EdgeInsets(top: 4, leading: 4, bottom: 8, trailing: 4))
                if mode == .start && shared.cut {
                    Text("Only the first \(NewTaskIntent.maxShared) characters go with the task.")
                        .font(.system(size: 12)).foregroundStyle(Color.boxInk2)
                        .padding(EdgeInsets(top: 0, leading: 4, bottom: 8, trailing: 4))
                }
            }
            // The placeholder wraps, which a field's own does not.
            ZStack(alignment: .topLeading) {
                if text.isEmpty {
                    Text(placeholder).foregroundStyle(Color.boxHint).accessibilityHidden(true)
                }
                TextField(text: $text, axis: .vertical) { EmptyView() }
                    .lineLimit(1...6)
                    .focused(typing)
                    .accessibilityLabel(label)
            }
            .font(.system(size: 14))
            .lineSpacing(4)
            .padding(4)
            .contentShape(Rectangle())
            .onTapGesture { typing.wrappedValue = true }
            if let p = problem ?? dictation.problem {
                Label(p, systemImage: "exclamationmark.triangle.fill")
                    .font(.system(size: 12)).foregroundStyle(.red)
                    .padding(EdgeInsets(top: 4, leading: 4, bottom: 0, trailing: 4))
            }
            toolbar.padding(.top, 6)
        }
        .padding(8)
        .background(RoundedRectangle(cornerRadius: 16, style: .continuous).fill(Color.boxCard))
        .overlay {
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .strokeBorder(focused ? Color.automanAccent : Color.boxLine2, lineWidth: 1)
        }
        .background {
            if focused {
                RoundedRectangle(cornerRadius: 19, style: .continuous)
                    .fill(Color.automanAccent.opacity(0.15))
                    .padding(-3)
            }
        }
        .onChange(of: role) { old, new in hold.turned(from: old, to: new) }
    }

    private var placeholder: LocalizedStringKey {
        switch mode {
        case .start: "What should Automan do on this iPhone?"
        case .send: "Add or change instructions…"
        case .continue: "Tell Automan what to do next…"
        case .deny: "Tell Automan what to do instead…"
        case .done: "Reply to Automan…"
        }
    }

    private var label: Text {
        switch mode {
        case .start: Text("What should Automan do on this iPhone?")
        case .send: Text("Message for Automan")
        case .continue: Text("Next message for Automan")
        case .deny, .done: Text("Note for Automan")
        }
    }

    /// What a shortcut passed along, as the desktop's chips on the box
    /// (apps/desktop/ui/composermenus.go, draftChip).
    private var sharedChip: some View {
        HStack(spacing: 4) {
            Image(systemName: "link").font(.system(size: 10, weight: .medium))
            Text(verbatim: shared.text).font(.system(size: 12)).lineLimit(1).truncationMode(.middle)
            Button { shared = SharedText() } label: {
                Image(systemName: "xmark").font(.system(size: 9, weight: .semibold)).foregroundStyle(Color.boxInk3)
                    .frame(width: 18, height: 18)
                    .contentShape(Rectangle().inset(by: -10))
            }
            .buttonStyle(.plain)
            .accessibilityLabel(Text("Remove"))
        }
        .foregroundStyle(Color.boxInk2)
        .padding(.leading, 8)
        .padding(.trailing, 2)
        .frame(height: 24)
        .background(RoundedRectangle(cornerRadius: 6, style: .continuous).fill(Color.boxFill))
    }

    // MARK: The toolbar

    @ViewBuilder private var toolbar: some View {
        if mode.answers {
            // As the desktop's: the card answers without words, the box
            // with them; Stop while it holds none.
            HStack(spacing: 6) {
                Spacer(minLength: 0)
                if text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                    StopButton { Task { await m.stop() } }
                } else {
                    SendButton(mode: mode, can: can) { send() }
                }
            }
        } else {
            tools
        }
    }

    private var tools: some View {
        HStack(spacing: 0) {
            AttachButton(x: $x, problem: $problem).fixedSize()
            ReasoningButton(levels: levels, current: level) { setLevel($0) }.fixedSize()
            ModeButton(choice: modeChoice, standard: standardMode, rules: m.state?.ask_rules ?? 0) { setMode($0) }.fixedSize()
            Rectangle().fill(Color.boxLine).frame(width: 1, height: 16).padding(.horizontal, 6)
            ModelChip(name: modelName, forTask: agent != nil) { picked += 1 }
            ContextMeter(used: context.used, window: context.window, estimated: context.estimated).fixedSize()
            Spacer(minLength: 4)
            if mode == .send {
                // As pi's composer: Stop in Send's place while the box is
                // empty, Send beside it once it holds something.
                HStack(spacing: 6) {
                    StopButton { Task { await m.stop() } }
                    if !empty {
                        SendButton(mode: mode, can: can, action: { send() }, whenDone: { send(whenDone: true) })
                    }
                }
                .fixedSize()
            } else if dictation.listening || (empty && !sending && Dictation.available) {
                micButton.fixedSize()
            } else {
                SendButton(mode: mode, can: can) { send() }.fixedSize()
            }
        }
    }

    /// The model as the person reads it: the task's, else the next task's.
    private var modelName: String {
        if let a = agent { return a.service.flatMap(ModelService.byID)?.modelName(a.model) ?? a.model }
        _ = (service, settingsRev, picked)
        return TaskSettings.service.modelName(TaskSettings.model)
    }

    private var levels: [String] {
        if let a = agent { return Reasoning.choices(a.levels ?? []) }
        _ = (service, settingsRev, picked)
        return TaskSettings.levels
    }

    /// The level requests go at.
    private var level: String? {
        let lv = levels
        guard !lv.isEmpty else { return nil }
        if let a = agent { return a.thinking_used ?? Reasoning.clamp(a.thinking ?? Reasoning.standard, to: lv) }
        return Reasoning.clamp(thinking, to: lv)
    }

    private func setLevel(_ l: String) {
        guard agent != nil else {
            thinking = l
            return
        }
        guard l != level else { return }
        problem = nil
        Task { problem = await m.setTaskThinking(l) }
    }

    /// The default permission mode, as the core says it.
    private var standardMode: String { PermissionMode.standard(of: m.state) ?? PermissionMode.standard }

    private var modeChoice: PermissionMode.Choice {
        PermissionMode.choice(agent, draft: draftMode, standard: standardMode)
    }

    /// A new task's mode goes with its draft; a task's to the core.
    private func setMode(_ mode: String) {
        guard agent != nil else {
            draftMode = mode
            return
        }
        problem = nil
        Task { problem = await m.setTaskMode(mode) }
    }

    /// How much of its model's window the task fills; before a task,
    /// none of the chosen model's.
    private var context: (used: Int, window: Int, estimated: Bool) {
        if let a = agent {
            let c = a.context
            let window = c?.window ?? 0
            return (c?.tokens ?? 0, window > 0 ? window : Self.window(a.service.flatMap(ModelService.byID), a.model), c?.estimated ?? false)
        }
        _ = (service, settingsRev, picked)
        return (0, Self.window(TaskSettings.service, TaskSettings.model), false)
    }

    private static func window(_ s: ModelService?, _ model: String) -> Int {
        s?.suggested.first { $0.id == model }?.context_window ?? 0
    }

    private var micButton: some View {
        Button {
            if dictation.listening {
                dictation.stop()
            } else {
                typing.wrappedValue = false
                beforeVoice = text.trimmingCharacters(in: .whitespacesAndNewlines)
                Task {
                    await dictation.start { heard in
                        text = beforeVoice.isEmpty ? heard : beforeVoice + " " + heard
                    }
                }
            }
        } label: {
            Image(systemName: dictation.listening ? "stop.circle.fill" : "mic")
                .foregroundStyle(dictation.listening ? Color.automanAccent : Color.boxInk2)
                .symbolEffect(.pulse, isActive: dictation.listening)
        }
        .buttonStyle(ToolStyle())
        .accessibilityLabel(dictation.listening ? Text("Stop listening") : Text("Speak"))
    }

    // MARK: Sending

    /// Sends what the box holds; while the task runs, now or when done.
    private func send(whenDone: Bool = false) {
        guard can, !hold.holds() else { return }
        dictation.stop()
        let t = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if mode.answers {
            answer(t)
            return
        }
        let x = x
        let s = mode == .start ? shared : SharedText()
        let dm = mode == .start ? draftMode : ""
        let mode = mode
        problem = nil
        sending = true
        text = ""
        self.x = Attachments()
        if mode == .start {
            shared = SharedText()
            draftMode = ""
        }
        if mode != .send { typing.wrappedValue = false }
        Task {
            defer { sending = false }
            switch mode {
            case .start:
                if let why = await m.startTask(t, shared: s, x, mode: dm) {
                    restore(t, x, s)
                    if draftMode.isEmpty { draftMode = dm }
                    problem = why
                }
            case .send:
                switch await m.steer(t, x, whenDone: whenDone) {
                case .ok:
                    break
                case .ended:
                    // The task ended meanwhile: the text waits for Continue.
                    restore(t, x, s)
                case .failed(let why):
                    restore(t, x, s)
                    problem = why
                }
            case .continue:
                if let why = await m.continueTask(t, x) {
                    restore(t, x, s)
                    problem = why
                }
            case .deny, .done:
                break // answer
            }
        }
    }

    /// Answers the request that waits with the box's words: Deny with them
    /// as the reason, or Done with them as the note. They come back when
    /// the answer did not go (Face ID cancelled, the core refused).
    private func answer(_ t: String) {
        guard let need = m.state?.needs.first else { return }
        let decision = mode == .deny ? "deny" : "allow_once"
        sending = true
        text = ""
        typing.wrappedValue = false
        Task {
            defer { sending = false }
            if !(await m.decide(need, decision, note: t)), text.isEmpty { text = t }
        }
    }

    /// Puts an unsent message back, unless the person typed or attached
    /// anew.
    private func restore(_ t: String, _ x: Attachments, _ s: SharedText) {
        if text.isEmpty { text = t }
        if self.x.isEmpty && self.x.loading == 0 { self.x = x }
        if shared.isEmpty { shared = s }
    }
}

/// Desktop Automan's palette for the box (apps/desktop/ui/style.go).
extension Color {
    static let boxInk = Color(light: 0x1D1D22, dark: 0xEDEDF2)
    static let boxInk2 = Color(light: 0x5B5B64, dark: 0xB3B3BC)
    static let boxInk3 = Color(light: 0x6C6C75, dark: 0xA3A3AD)
    static let boxHint = Color(light: 0xA6A6AE, dark: 0x6E6E77)
    /// What sits on the box, and its buttons while pressed or open.
    static let boxFill = Color(light: 0xEFEFF2, dark: 0x323238)
    static let boxLine = Color(light: 0xEBEBEF, dark: 0x2E2E34)
    static let boxLine2 = Color(light: 0xD9D9E0, dark: 0x404047)
    static let boxCard = Color(light: 0xFFFFFF, dark: 0x29292E)
}

/// The look of a button on the box's toolbar (apps/desktop/ui/composer.go,
/// toolButton): no fill at rest, boxFill with a radius of 8 while pressed
/// or open; it takes taps a little beyond what it shows.
struct BoxButtonLook: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        content
            .foregroundStyle(on ? Color.boxInk : Color.boxInk2)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(on ? Color.boxFill : .clear))
            .contentShape(Rectangle().inset(by: -7))
    }
}

/// An icon button of the box's toolbar, 28 by 30. Its symbol is 14 pt: an SF
/// Symbol fills more of its size than the desktop's 16 pt icons.
struct ToolStyle: ButtonStyle {
    var width: CGFloat = 28
    @Environment(\.isEnabled) private var enabled

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.system(size: 14))
            .frame(width: width, height: 30)
            .modifier(BoxButtonLook(on: enabled && configuration.isPressed))
            .opacity(enabled ? 1 : 0.4)
    }
}

/// A button of the toolbar with words: the model chip and the context
/// meter (apps/desktop/ui/composermenus.go, chipButton).
struct ChipStyle: ButtonStyle {
    var open = false
    var padding: CGFloat = 6

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .padding(.horizontal, padding)
            .frame(height: 30)
            .modifier(BoxButtonLook(on: open || configuration.isPressed))
    }
}

/// Send: 32 by 32 with a radius of 8, the accent with a white arrow up,
/// boxFill while there is nothing to send (apps/desktop/ui/composer.go, sendButton).
/// It says what it does: Start, Send now or Continue. While the task runs
/// a long press offers Send now and Send when done (pi's composer).
struct SendButton: View {
    let mode: BoxMode
    let can: Bool
    let action: () -> Void
    var whenDone: (() -> Void)?

    var body: some View {
        if let whenDone, can {
            Menu {
                Button(action: action) { Label("Send now", systemImage: "arrow.up") }
                Button(action: whenDone) { Label("Send when done", systemImage: "clock") }
            } label: {
                face
            } primaryAction: {
                action()
            }
            .menuStyle(.button)
            .menuOrder(.fixed)
            .buttonStyle(.plain)
            .accessibilityLabel(name)
        } else {
            Button(action: action) { face }
                .buttonStyle(.plain)
                .disabled(!can)
                .accessibilityLabel(name)
        }
    }

    private var face: some View {
        Image(systemName: "arrow.up")
            .font(.system(size: 15, weight: .medium))
            .foregroundStyle(can ? Color.white : Color.boxInk3)
            .frame(width: 32, height: 32)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous)
                .fill(can ? Color.automanAccentFill : Color.boxFill))
            .contentShape(Rectangle().inset(by: -6))
    }

    private var name: Text {
        switch mode {
        case .start: Text("Start")
        case .send: Text("Send now")
        case .continue: Text("Continue")
        case .deny: Text("Deny")
        case .done: Text("Done")
        }
    }
}

/// Stop while the task runs, in Send's place (pi's composer): a round
/// button, 32 across, in the box's ink with a square.
struct StopButton: View {
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            RoundedRectangle(cornerRadius: 2.5, style: .continuous)
                .fill(Color.boxCard)
                .frame(width: 11, height: 11)
                .frame(width: 32, height: 32)
                .background(Circle().fill(Color.boxInk))
                .contentShape(Rectangle().inset(by: -6))
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text("Stop"))
    }
}

/// How much the model thinks: a bulb with the level's tag on its corner,
/// which opens the model's levels, each with what it does
/// (apps/desktop/ui/composerreason.go). Disabled for a model that does not reason.
struct ReasoningButton: View {
    let levels: [String]
    let current: String?
    let choose: (String) -> Void

    var body: some View {
        Menu {
            Section("Reasoning") {
                ForEach(levels, id: \.self) { l in
                    Toggle(isOn: Binding(get: { l == current }, set: { if $0 { choose(l) } })) {
                        Text(verbatim: L.level(l))
                        Text(verbatim: L.levelAbout(l))
                    }
                }
            }
        } label: {
            Image(systemName: "lightbulb")
        }
        .menuStyle(.button)
        .menuOrder(.fixed)
        .buttonStyle(ToolStyle())
        .overlay(alignment: .topTrailing) {
            if let tag = current.map(Reasoning.tag), !tag.isEmpty, !levels.isEmpty {
                Text(verbatim: tag)
                    .font(.system(size: 7.5, weight: .semibold))
                    .foregroundStyle(.white)
                    .padding(.horizontal, 3)
                    .padding(.vertical, 0.5)
                    .background(RoundedRectangle(cornerRadius: 6, style: .continuous).fill(Color.automanAccentFill))
                    .overlay(RoundedRectangle(cornerRadius: 6, style: .continuous).strokeBorder(Color.boxCard, lineWidth: 1))
                    .fixedSize()
                    .alignmentGuide(.top) { _ in 1 }
                    .alignmentGuide(.trailing) { d in d.width - 5 }
                    .allowsHitTesting(false)
            }
        }
        .disabled(levels.isEmpty)
        .accessibilityLabel(current.map { Text("Reasoning: \(L.level($0))") } ?? Text("Reasoning"))
    }
}

/// The permission mode: its icon, Full access in amber, which opens the
/// four modes, each with what asks in it, the one the task goes at checked
/// and marked Following while nobody chose it; once one is chosen, Follow
/// the default with the default (apps/desktop/ui/composermode.go).
struct ModeButton: View {
    let choice: PermissionMode.Choice
    /// The default mode.
    let standard: String
    /// The person's ask rules, which Rules asks about.
    let rules: Int
    /// A mode, or "" to follow the default.
    let choose: (String) -> Void

    var body: some View {
        Menu {
            Section("Permission mode") {
                ForEach(PermissionMode.all, id: \.self) { m in
                    let on = m == choice.mode
                    Toggle(isOn: Binding(get: { on }, set: { _ in if !(on && choice.chosen) { choose(m) } })) {
                        Text(verbatim: L.mode(m))
                        Text(verbatim: on && !choice.chosen ? L.following(L.modeAbout(m, rules: rules)) : L.modeAbout(m, rules: rules))
                    }
                }
            }
            if choice.chosen {
                Section {
                    Button { choose("") } label: {
                        Text("Follow the default")
                        Text(verbatim: L.modeDefault(standard))
                    }
                }
            }
        } label: {
            if choice.mode == PermissionMode.full {
                Image(systemName: PermissionMode.symbol(choice.mode)).foregroundStyle(Color.automanAmber)
            } else {
                Image(systemName: PermissionMode.symbol(choice.mode))
            }
        }
        .menuStyle(.button)
        .menuOrder(.fixed)
        .buttonStyle(ToolStyle())
        .accessibilityLabel(Text("Permission mode: \(L.mode(choice.mode))"))
    }
}

/// The model's name and a chevron; it opens the model sheet.
struct ModelChip: View {
    let name: String
    /// Whether it changes the task, else the next task.
    let forTask: Bool
    let picked: () -> Void
    @State private var open = false

    var body: some View {
        Button { open = true } label: {
            HStack(spacing: 6) {
                Text(verbatim: name).font(.system(size: 13)).lineLimit(1)
                Image(systemName: "chevron.down").font(.system(size: 9, weight: .semibold)).foregroundStyle(Color.boxInk3)
            }
        }
        .buttonStyle(ChipStyle(open: open))
        .accessibilityLabel(Text("Model"))
        .accessibilityValue(Text(verbatim: name))
        .sheet(isPresented: $open) { ModelSheet(forTask: forTask, picked: picked) }
        #if DEBUG
        .onAppear { if Demo.open == "model" { open = true } }
        #endif
    }
}

/// How much of the model's window the task fills: a ring, amber from 80%,
/// and the share; the tokens when the window is not known. A tap shows
/// the numbers and what they come from (apps/desktop/ui/contextmeter.go).
struct ContextMeter: View {
    let used: Int
    let window: Int
    let estimated: Bool
    @State private var showing = false

    var body: some View {
        if window > 0 || used > 0 {
            let pct = window > 0 ? min(100, used * 100 / window) : 0
            let warn = pct >= 80
            Button { showing = true } label: {
                HStack(spacing: 4) {
                    ZStack {
                        Circle().stroke(Color.boxLine2, lineWidth: 2)
                        Circle().trim(from: 0, to: CGFloat(pct) / 100)
                            .stroke(warn ? Color.automanAmber : Color.boxInk2, style: StrokeStyle(lineWidth: 2, lineCap: .round))
                            .rotationEffect(.degrees(-90))
                    }
                    .frame(width: 13, height: 13)
                    .frame(width: 16, height: 16)
                    Text(verbatim: window > 0 ? "\(pct)%" : L.tokenCount(used))
                        .font(.system(size: 12).monospacedDigit())
                        .foregroundStyle(warn ? Color.automanAmber : Color.boxInk2)
                }
            }
            .buttonStyle(ChipStyle(open: showing, padding: 5))
            .accessibilityLabel(Text("Context usage"))
            .accessibilityValue(Text(verbatim: L.contextNumbers(used: used, window: window)))
            .popover(isPresented: $showing) {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Context usage").fontWeight(.semibold)
                    Text(verbatim: L.contextNumbers(used: used, window: window)).monospacedDigit()
                    if used > 0 {
                        Text(verbatim: L.contextBasis(estimated: estimated)).foregroundStyle(.secondary)
                    }
                }
                .font(.footnote)
                .padding(.horizontal, 14)
                .padding(.vertical, 10)
                .presentationCompactAdaptation(.popover)
            }
            #if DEBUG
            .onAppear { if Demo.open == "meter" { showing = true } }
            #endif
        }
    }
}

/// Above the box while an ended task can go on: the box continues it, and
/// New task dismisses it, as the ended card's Dismiss does.
struct ContinueStrip: View {
    @EnvironmentObject var m: AppModel
    let task: String

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: "arrow.turn.down.right")
            Text("Continue: \(task)").lineLimit(1)
            Spacer(minLength: 8)
            Button("New task") { Task { await m.dismiss() } }
                .fontWeight(.semibold)
                .foregroundStyle(Color.automanAccent)
                .buttonStyle(.borderless)
        }
        .font(.footnote)
        .foregroundStyle(.secondary)
        .padding(.horizontal, 14)
    }
}
