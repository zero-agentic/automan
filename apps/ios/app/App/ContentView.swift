import SwiftUI

/// Automan's task screen, in the structure the Android app has too
/// (docs/notes/phone-apps-ux.md): one status card (set up, not ready,
/// computer, running or ended), what Automan asks, the task's steps and the
/// latest Activity, with the message box pinned to the bottom; Activity and
/// Settings in the toolbar.
struct ContentView: View {
    @EnvironmentObject var m: AppModel
    // Read here so that the screen follows what Settings changes; the
    // model and address are kept per service, so closing Settings counts
    // as a change too (settingsRev).
    @AppStorage("service") private var service = ""
    @State private var settingsRev = 0
    /// The message box's words and what goes with them: they stay when the
    /// box changes mode, so a message the task ended before goes to
    /// Continue, and Continue's to a new task.
    @State private var text = ""
    /// The box's words while it answers a request (BoxMode.answers): a
    /// denial's reason or what goes with Done. Apart from the task's
    /// message, and emptied when another request comes.
    @State private var answer = ""
    @State private var attachments = Attachments()
    /// What a shortcut passed along with the task (NewTaskIntent).
    @State private var shared = SharedText()
    /// A new task's permission mode; "" follows the default.
    @State private var draftMode = ""
    @State private var boxProblem: String?
    @State private var showSettings = false
    @State private var showActivity = false
    /// Keychain is no observable store: the screen reads it again when
    /// Settings closes, which is where the key is typed.
    @State private var hasKey = false
    @FocusState private var typing: Bool
    @StateObject private var dictation = Dictation()
    @ObservedObject private var drafts = Drafts.shared
    /// A third of the screen: the most the messages waiting take.
    @State private var third: CGFloat = 240
    /// The answer's thinking, folded until tapped.
    @State private var thinkingOpen = false
    #if DEBUG
    @State private var demoPast = false
    #endif

    var body: some View {
        NavigationStack {
            List {
                if let e = Profile.endsSoon() {
                    Section {
                        Label(L.profileEnds(e), systemImage: "clock.badge.exclamationmark").foregroundStyle(Color.automanAmber)
                    }
                }
                if m.state?.old_home == true { oldHomeCard }
                statusCard
                ForEach(m.state?.needs ?? []) { NeedCard(need: $0) }
                if let p = m.problem {
                    Section { Label(p, systemImage: "exclamationmark.triangle.fill").foregroundStyle(.red) }
                }
                if let t = m.state?.task, !(t.steps ?? []).isEmpty || streams {
                    Section("Steps") {
                        StepLines(steps: t.steps ?? [], agent: m.state?.agent)
                        if let a = m.state?.agent { StreamRows(agent: a, thinkingOpen: $thinkingOpen) }
                    }
                }
                if !m.recent.isEmpty { activity }
            }
            .scrollDismissesKeyboard(.interactively)
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if let mode = boxMode { bottom(mode) }
            }
            .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { third = $0 / 3 }
            .navigationTitle(Text(verbatim: "Automan"))
            .modifier(TitleWithMark())
            .toolbar {
                ToolbarItemGroup(placement: .topBarTrailing) {
                    Button { showActivity = true } label: { Label("Activity", systemImage: "clock.arrow.circlepath") }
                    Button { showSettings = true } label: { Label("Settings", systemImage: "gearshape") }
                }
            }
            .navigationDestination(isPresented: $showActivity) { ActivityView() }
            .sheet(isPresented: $showSettings, onDismiss: settingsClosed) { SettingsView().environmentObject(m) }
            .onAppear {
                readKey()
                Task { await m.loadUsage() }
                #if DEBUG
                if Demo.open == "settings" { showSettings = true }
                if Demo.open == "thinking" { thinkingOpen = true }
                #endif
            }
            .onAppear(perform: takeDraft)
            #if DEBUG
            .onAppear(perform: demoDraft)
            #endif
            .onChange(of: drafts.pending) { _, _ in takeDraft() }
            .onChange(of: m.state?.needs.first?.id) { _, _ in answer = "" }
            // What Stop gave back comes into the box.
            .task(id: m.state?.agent?.returned ?? []) {
                if !(m.state?.agent?.returned ?? []).isEmpty { await takeBack(queued: false) }
            }
            .onChange(of: boxMode) { _, mode in
                boxProblem = nil
                if mode == .send || mode?.answers == true { dictation.stop() }
                takeDraft()
            }
            .animation(.default, value: m.state)
            #if DEBUG
            .onChange(of: m.recent.isEmpty) { _, empty in demoPast = !empty && Demo.open == "past" }
            .navigationDestination(isPresented: $demoPast) { if let t = m.recent.first { PastTaskView(task: t) } }
            #endif
        }
        .tint(.automanAccent)
    }

    // MARK: State

    private var running: Bool { m.state?.agent?.running == true }
    private var setUp: Bool { hasKey && !TaskSettings.model.isEmpty }
    private var vpnOn: Bool { m.vpn == .on }

    /// Whether the task shows more than its steps: summaries, or the answer
    /// being written.
    private var streams: Bool {
        guard let a = m.state?.agent else { return false }
        return a.compacting != nil || a.live != nil || a.compact_failed != nil || !(a.compactions ?? []).isEmpty
    }

    private var boxMode: BoxMode? { BoxMode.of(m.state, paired: m.paired, vpnOn: vpnOn, setUp: setUp) }

    private func settingsClosed() {
        readKey()
        settingsRev += 1
    }

    /// Whether the service's key is saved, or the service needs none.
    private func readKey() {
        _ = service
        hasKey = TaskSettings.keyReady
        #if DEBUG
        if m.demo { hasKey = Demo.hasKey }
        #endif
    }

    /// Once after the core's data moved: the old data was not carried over.
    private var oldHomeCard: some View {
        Section {
            VStack(alignment: .leading, spacing: 6) {
                Text("Automan's data moved").font(.headline)
                Text("This version keeps Automan's data in a new place on this iPhone. Your earlier Activity, Memory and default mode were not carried over. Your API keys are kept.")
                    .font(.callout).foregroundStyle(.secondary)
            }
            .padding(.vertical, 4)
            Button("Dismiss") { Task { await m.oldHomeTold() } }
        }
        .listRowBackground(Color.automanAccent.opacity(0.08))
    }

    // MARK: The status card

    /// At most one card, the first state that holds.
    @ViewBuilder private var statusCard: some View {
        if !m.paired || !vpnOn || (!setUp && !running) {
            setupCard
        } else if let st = m.state, !st.device.ready {
            notReadyCard(st.device)
        } else if let c = m.state?.computer, !running {
            computerCard(c)
        } else if let a = m.state?.agent, a.running {
            RunningCard(agent: a)
        } else if let a = m.state?.agent {
            EndedCard(agent: a)
        }
    }

    private var setupCard: some View {
        Section {
            VStack(alignment: .leading, spacing: 6) {
                Text("Set up Automan").font(.title3.bold())
                Text("Automan can do simple tasks on your iPhone by itself, with an AI model you choose.")
                    .font(.callout).foregroundStyle(.secondary)
            }
            .padding(.vertical, 4)
            SetupStep(number: 1, title: "Pair Automan with this iPhone", done: m.paired, now: !m.paired) {
                if PhonePairing.available {
                    PairOnPhone()
                } else {
                    Text("Before iOS 27, Automan pairs with this iPhone from a Mac with Automan, once.")
                        .font(.callout).foregroundStyle(.secondary)
                }
            }
            SetupStep(number: 2, title: m.inApp ? LocalizedStringKey("Turn on LocalDevVPN") : "Turn on Automan's VPN",
                      done: m.paired && vpnOn, now: m.paired && !vpnOn) {
                if m.inApp {
                    LocalDevVPNSteps()
                } else {
                    Text("Automan reaches this iPhone through a VPN that never leaves the phone.")
                        .font(.callout).foregroundStyle(.secondary)
                    Button(m.vpn == .connecting ? LocalizedStringKey("Turning on…") : "Turn on") { Task { await m.connect() } }
                        .buttonStyle(.borderedProminent)
                        .disabled(m.vpn == .connecting)
                }
            }
            SetupStep(number: 3, title: "Choose the AI model and add its API key", done: setUp,
                      now: m.paired && vpnOn && !setUp) {
                Text("Automan thinks with a model you choose and pays for: Claude through Anthropic's API, or another one through a service compatible with OpenAI's.")
                    .font(.callout).foregroundStyle(.secondary)
                Button(hasKey ? LocalizedStringKey("Choose a model") : "Add an API key") { showSettings = true }
                    .buttonStyle(.borderedProminent)
            }
        }
        .listRowBackground(Color.automanAccent.opacity(0.08))
    }

    private func notReadyCard(_ d: DeviceState) -> some View {
        Section {
            if m.reason == nil || m.reason == "connecting" {
                Label { Text("Starting Automan…").font(.headline) } icon: { ProgressView() }
            } else {
                Label { Text("Automan can't reach this iPhone").font(.headline) } icon: {
                    Image(systemName: "iphone.slash").foregroundStyle(Color.automanAmber)
                }
                Text(m.inApp ? LocalDevVPN.reason(m.reason) : L.reason(m.reason)).font(.callout)
                if let detail = d.detail, !detail.isEmpty, m.reason == "failed" {
                    Text(detail).font(.footnote).foregroundStyle(.secondary)
                }
            }
        }
    }

    private func computerCard(_ c: ComputerState) -> some View {
        Section {
            Label { Text("Automan on your computer is using this iPhone").font(.headline) } icon: {
                Image(systemName: "desktopcomputer").foregroundStyle(Color.automanAccent)
            }
            if let t = c.task, !t.isEmpty { Text(t).font(.callout) }
            Text("You can start a task here when it's done, or once you choose Pause connection for this iPhone there.")
                .font(.footnote).foregroundStyle(.secondary)
        }
        .listRowBackground(Color.automanAccent.opacity(0.08))
    }

    // MARK: The message box

    /// The box, and above it the messages waiting and, while an ended task
    /// can go on, the strip that says the box continues it.
    private func bottom(_ mode: BoxMode) -> some View {
        VStack(spacing: 8) {
            if mode == .send, let a = m.state?.agent, !(a.steering ?? []).isEmpty || !(a.follow_up ?? []).isEmpty {
                QueuedCard(agent: a, most: third) { Task { await takeBack(queued: true) } }
            }
            if mode == .continue, let a = m.state?.agent { ContinueStrip(task: a.task) }
            MessageBox(mode: mode, text: mode.answers ? $answer : $text, x: $attachments, shared: $shared, draftMode: $draftMode, problem: $boxProblem,
                       typing: $typing, dictation: dictation, settingsRev: settingsRev)
        }
        .padding(.horizontal, 12)
        .padding(.top, 14)
        .padding(.bottom, 8)
        .background {
            VStack(spacing: 0) {
                LinearGradient(colors: [Color(.systemGroupedBackground).opacity(0), Color(.systemGroupedBackground)],
                               startPoint: .top, endPoint: .bottom)
                    .frame(height: 14)
                Color(.systemGroupedBackground)
            }
            .ignoresSafeArea(edges: .bottom)
        }
    }

    /// Puts the person's messages back into the box, before what it holds:
    /// those queued (Edit queued, which then focuses the field), or those
    /// Stop gave back.
    private func takeBack(queued: Bool) async {
        let r = queued ? await m.takeQueued() : await m.takeReturned()
        let out = Attachments.taking(r.messages, into: text, attachments)
        if !r.messages.isEmpty {
            text = out.text
            attachments = out.x
        }
        if let p = r.problem ?? out.problem { boxProblem = p }
        if queued && !r.messages.isEmpty { typing = true }
    }

    /// Puts a shortcut's task into the box (NewTaskIntent) once the box is
    /// a new task's. A task the person was typing gives way only to a
    /// shortcut's own words.
    private func takeDraft() {
        guard boxMode == .start, let d = drafts.pending else { return }
        drafts.pending = nil
        if !d.task.isEmpty { text = d.task }
        shared = d.shared
        if !d.task.isEmpty || !d.shared.isEmpty { typing = d.task.isEmpty }
    }

    #if DEBUG
    /// The scenario's words and attachments in the box.
    private func demoDraft() {
        if let d = Demo.draft {
            text = d.text
            attachments = d.x
            shared = SharedText(text: d.shared)
        }
        if Demo.open == "keyboard" { typing = true }
    }
    #endif

    // MARK: Activity

    private var activity: some View {
        Section {
            ForEach(m.recent) { t in
                NavigationLink { PastTaskView(task: t) } label: { PastTaskRow(task: t) }
            }
            Button("Show all") { showActivity = true }
        } header: {
            Text("Activity")
        }
    }
}

/// A task while it runs: what it does and what it used. What waits for the
/// person is its own card; Stop is in the message box.
struct RunningCard: View {
    let agent: AgentState

    var body: some View {
        Section {
            Label {
                Text("Automan is working on it").font(.headline)
            } icon: {
                Image(systemName: "circle.fill").font(.system(size: 10)).foregroundStyle(Color.automanGreen)
                    .symbolEffect(.pulse, options: .repeating)
            }
            VStack(alignment: .leading, spacing: 6) {
                Text(agent.task).font(.body)
                Text(verbatim: L.usage(agent)).font(.footnote.monospacedDigit()).foregroundStyle(.secondary)
            }
            .padding(.vertical, 2)
        }
        .listRowBackground(Color.automanAccent.opacity(0.08))
    }
}

/// How the last task ended, until the person dismisses it.
struct EndedCard: View {
    @EnvironmentObject var m: AppModel
    let agent: AgentState

    var body: some View {
        let e = L.end(agent)
        Section {
            HStack {
                Label { Text(verbatim: e.title).font(.headline).foregroundStyle(e.tone.color) } icon: {
                    Image(systemName: e.tone.symbol).foregroundStyle(e.tone.color)
                }
                Spacer()
                Button("Dismiss") { Task { await m.dismiss() } }
                    .buttonStyle(.bordered)
            }
            VStack(alignment: .leading, spacing: 6) {
                if !e.reason.isEmpty {
                    if e.reply { ReplyText(e.reason).font(.body) } else { Text(e.reason).font(.body) }
                }
                Text(agent.task).font(.callout).foregroundStyle(.secondary).lineLimit(3)
                Text(verbatim: L.usage(agent)).font(.footnote.monospacedDigit()).foregroundStyle(.secondary)
            }
            .padding(.vertical, 2)
            if let s = agent.suggested, !s.isEmpty { SuggestionsView(list: s) }
        }
        .listRowBackground(e.tone.color.opacity(0.08))
    }
}

/// Turning on LocalDevVPN, in the build without a VPN of its own: where to
/// get it (no longer the App Store: Apple removed it in December 2026, and
/// only whoever downloaded it before can download it again from their
/// purchases, #383), what to set in it and, when its tunnel is up with
/// another address, which. The step is done once the tunnel is up with
/// Automan's address (AppModel.checkTunnel), which the app looks for every
/// two seconds while it is in front.
struct LocalDevVPNSteps: View {
    @EnvironmentObject var m: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Automan reaches this iPhone through the app LocalDevVPN. Its VPN never leaves the phone.")
                .font(.callout).foregroundStyle(.secondary)
            Text("LocalDevVPN is no longer in the App Store. If you downloaded it before, open the App Store, tap your account, then Purchased, and download it again. Automan on a computer can use this iPhone without it.")
                .font(.callout).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            Text("With a paid Apple Developer account, Automan on a Mac installs the full Automan instead, with its own VPN and no need for LocalDevVPN.")
                .font(.footnote).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
            VStack(alignment: .leading, spacing: 4) {
                Text("In LocalDevVPN, open Settings › Network Configuration and set:")
                Grid(alignment: .leading, horizontalSpacing: 8, verticalSpacing: 4) {
                    setting("Tunnel IP", LocalDevVPN.tunnelIP)
                    setting("Device IP", LocalDevVPN.deviceIP)
                }
                .padding(.leading, 12)
                Text("Save, tap Connect, then come back.")
            }
            .font(.callout)
            .fixedSize(horizontal: false, vertical: true)
            if case .otherAddress(let a) = m.localDevVPN {
                Label {
                    Text("LocalDevVPN is on, but its Tunnel IP is \(a). Set it to \(LocalDevVPN.tunnelIP), save, then connect again.")
                } icon: {
                    Image(systemName: "exclamationmark.triangle.fill")
                }
                .font(.callout).foregroundStyle(Color.automanAmber)
            } else {
                Label { Text("Waiting for LocalDevVPN…") } icon: { ProgressView() }
                    .font(.footnote).foregroundStyle(.secondary)
            }
        }
    }

    /// One of LocalDevVPN's settings, named as LocalDevVPN names it, and
    /// its value, which the person can copy.
    private func setting(_ name: LocalizedStringKey, _ value: String) -> some View {
        GridRow {
            Text(name).foregroundStyle(.secondary)
            Text(verbatim: value).font(.callout.monospaced()).textSelection(.enabled)
        }
    }
}

/// Pairing Automan with this iPhone from the iPhone itself (iOS 27): the
/// steps in Settings and the code to type there.
struct PairOnPhone: View {
    @EnvironmentObject var m: AppModel

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text("Automan needs to pair with this iPhone once. You do it in Settings, with a code Automan shows here.")
                .font(.callout).foregroundStyle(.secondary)
            switch m.pairStep {
            case .idle, .paired:
                Button("Pair") { m.pairOnPhone() }.buttonStyle(.borderedProminent)
            case .failed(let why):
                Text(why).font(.callout).foregroundStyle(.red)
                Button("Try again") { m.pairOnPhone() }.buttonStyle(.borderedProminent)
            case .waiting, .code, .wrongCode, .retry:
                VStack(alignment: .leading, spacing: 6) {
                    Text("1. Open Settings › Privacy & Security › Developer Mode.")
                    Text("2. Choose to pair with “Automan”.")
                    Text("3. Type the code below. It also comes as a notification.")
                }
                .font(.callout)
                switch m.pairStep {
                case .code(let code):
                    Text(verbatim: code)
                        .font(.system(.largeTitle, design: .monospaced).bold())
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity)
                        .accessibilityLabel(Text("Pairing code \(code)"))
                case .wrongCode:
                    Text("The code did not match. Pair again from Settings: Automan shows a new code.").foregroundStyle(.red)
                case .retry(let why):
                    Text("Pairing did not finish. Try again from Settings.").foregroundStyle(.red)
                    Text(verbatim: why).font(.footnote).foregroundStyle(.secondary)
                default:
                    Label("Waiting for Settings…", systemImage: "hourglass")
                        .foregroundStyle(.secondary)
                }
                Button("Cancel", role: .cancel) { m.stopPairing() }
            }
        }
    }
}

/// An approval or a handoff the agent waits for, as desktop Automan's
/// request card (apps/desktop/ui/rightpanel.go, needCard): what it asks
/// and the time it has left, the title, one line of context, then Deny and
/// Allow, or Done. The message box answers it with words too (BoxMode).
struct NeedCard: View {
    @EnvironmentObject var m: AppModel
    let need: Need

    private var handoff: Bool { need.kind == "handoff" }
    /// Amber for an approval, the accent for a handoff.
    private var tone: Color { handoff ? .automanAccent : .automanAmber }

    var body: some View {
        Section {
            VStack(alignment: .leading, spacing: 2) {
                eyebrow
                Text(need.title).font(.headline).padding(.top, 6)
                if let c = context { Text(verbatim: c).font(.footnote).foregroundStyle(.secondary) }
            }
            .padding(.vertical, 2)
            switch need.kind {
            case "approval":
                HStack(spacing: 8) {
                    Button { answer("deny") } label: { face(Text("Deny")) }
                        .foregroundStyle(.primary)
                        .background(Capsule().fill(Color(.tertiarySystemFill)))
                    allow
                }
                .buttonStyle(.borderless)
            case "handoff":
                Button { answer("allow_once") } label: { face(Text("Done")).fontWeight(.semibold) }
                    .buttonStyle(.borderless)
                    .foregroundStyle(.white)
                    .background(Capsule().fill(Color.automanAccentFill))
            default:
                EmptyView()
            }
        }
        .listRowBackground(tone.opacity(0.08))
    }

    /// The first line: what the request asks of the person, and the time
    /// it has left.
    private var eyebrow: some View {
        HStack(spacing: 7) {
            Circle().fill(tone).frame(width: 7, height: 7)
            Text(handoff ? LocalizedStringKey("Automan asks you to use the phone") : "Needs your approval")
                .fontWeight(.semibold).foregroundStyle(tone).lineLimit(1)
            Spacer(minLength: 8)
            if let dl = need.deadline {
                TimelineView(.periodic(from: .now, by: 1)) { t in
                    let left = L.elapsed(Int(max(0, dl.timeIntervalSince(t.date)).rounded(.up)))
                    Text(handoff ? LocalizedStringKey("Ends in \(left)") : "Denies in \(left)")
                        .monospacedDigit().foregroundStyle(.secondary)
                }
            }
        }
        .font(.caption)
    }

    /// The detail, the app (unless the detail names it) and the rule.
    private var context: String? {
        let detail = need.detail ?? ""
        var parts = [detail]
        if let app = need.app, !detail.contains(app) { parts.append(app) }
        parts.append(need.rule ?? "")
        let line = parts.filter { !$0.isEmpty }.joined(separator: " · ")
        return line.isEmpty ? nil : line
    }

    /// Allow, for this time, behind Face ID or the passcode; where the
    /// request takes it, a caret beside it opens the wider answer.
    private var allow: some View {
        HStack(spacing: 0) {
            Button { answer("allow_once") } label: { face(Label("Allow", systemImage: "faceid")) }
            if need.allow_task == true {
                Rectangle().fill(.white.opacity(0.35)).frame(width: 1, height: 20)
                Menu {
                    Button("Allow this time only") { answer("allow_once") }
                    Button("Allow for this task") { answer("allow_task") }
                } label: {
                    Image(systemName: "chevron.down").font(.footnote.weight(.semibold))
                        .padding(.horizontal, 13).frame(maxHeight: .infinity).contentShape(Rectangle())
                }
                .menuOrder(.fixed)
                .accessibilityLabel(Text("More ways to allow"))
            }
        }
        .fixedSize(horizontal: false, vertical: true)
        .fontWeight(.semibold)
        .foregroundStyle(.white)
        .background(Capsule().fill(Color.automanAccentFill))
    }

    private func face(_ content: some View) -> some View {
        content.frame(maxWidth: .infinity).padding(.vertical, 9).contentShape(Rectangle())
    }

    private func answer(_ decision: String) {
        Task { await m.decide(need, decision) }
    }
}

/// One step of a task.
struct StepRow: View {
    let step: Step

    var body: some View {
        Label {
            VStack(alignment: .leading, spacing: 4) {
                Text(step.text).font(.callout)
                MessageTags(images: step.images, screen: step.screen)
            }
        } icon: {
            Image(systemName: icon).foregroundStyle(color)
        }
    }

    /// What the person told Automan (gateway.PersonSaid).
    private var said: Bool { step.text.hasPrefix("You said: ") }

    private var icon: String {
        if said { return "text.bubble" }
        return switch step.status {
        case "approval_pending": "hand.raised"
        case "running", "pending", "": "circle.dotted"
        case "approval_denied", "blocked_by_policy", "failed", "error": "xmark.circle"
        case "user": "person.circle"
        default: "checkmark.circle"
        }
    }

    private var color: Color {
        if said { return .automanAccent }
        return switch step.status {
        case "approval_pending": .automanAmber
        case "approval_denied", "blocked_by_policy", "failed", "error": .red
        case "running", "pending", "", "user": .secondary
        default: .automanGreen
        }
    }
}
