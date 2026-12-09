#if DEBUG
import UIKit

/// Canned states for looking at the screens in the Simulator, which runs
/// no packet tunnel and so never gets a core of its own: a debug build
/// launched with -automanDemo <scenario> shows that scenario and talks to no
/// core (apps/ios/README.md). Scenarios: setup (unpaired), vpn (paired, the VPN
/// off: in the lite build, LocalDevVPN; -automanDemoTunnelIP 10.7.1.1 shows
/// it on with another Tunnel IP), model (the last setup step), ready,
/// running, asks (an approval waits), handoff (Automan waits for the person
/// to use the phone), ended, computer, steer (running, with a message the model
/// read, one sent now and one when done that it has not, and one being
/// typed), continue (stopped at a limit, so it can go on), returned
/// (stopped, with two messages Stop gave back for the box), live (the answer being
/// written, its thinking folded), summarizing, summarized and summaryfailed
/// (the summaries of the earlier steps), pictures (running, with pictures
/// on a message read, on one waiting and in the box), continuepictures
/// (continue, with a picture in the box), startpictures (ready, with
/// pictures and a shortcut's link in the box) and fullaccess (running in
/// Full access, the default too).
enum Demo {
    static let scenario = UserDefaults.standard.string(forKey: "automanDemo")
    /// For screenshots without taps: -automanDemoOpen settings, model,
    /// meter, keyboard, thinking, past or photos opens Settings, the model
    /// sheet, the context meter's numbers, the keyboard, the answer's
    /// thinking, the latest past task or the photo library at launch;
    /// -automanDemoPick <service>/<model> picks a model in the model sheet.
    static let open = UserDefaults.standard.string(forKey: "automanDemoOpen")
    static let pick = UserDefaults.standard.string(forKey: "automanDemoPick")
    @MainActor static var photosShown = false

    /// Whether the scenario has the model's key: all but the setup ones.
    static var hasKey: Bool { !["setup", "vpn", "model"].contains(scenario ?? "") }
    static var paired: Bool { scenario != "setup" }
    /// Whether the VPN is on: in all but the setup ones.
    static var vpnOn: Bool { !["setup", "vpn"].contains(scenario ?? "") }
    /// LocalDevVPN as the vpn scenario shows it in the lite build.
    static var localDevVPN: LocalDevVPN.Status {
        if vpnOn { return .on }
        return UserDefaults.standard.string(forKey: "automanDemoTunnelIP").map { .otherAddress($0) } ?? .off
    }

    private static let zh = Locale.preferredLanguages.first?.hasPrefix("zh") == true
    private static func w(_ en: String, _ zh: String) -> String { Demo.zh ? zh : en }

    private static let now = Int64(Date.now.timeIntervalSince1970 * 1000)
    private static let minute: Int64 = 60_000

    static var state: CoreState? {
        guard let s = scenario, vpnOn else { return nil }
        let mode = s == "fullaccess" ? PermissionMode.full : PermissionMode.standard
        var st = CoreState(device: DeviceState(ready: true, name: "iPhone"), mode: mode, computer: nil, agent: nil,
                           task: nil, needs: [])
        let task = w("Work out 128 × 46 in Calculator and tell me the result",
                     "用计算器算一下 128 × 46，告诉我结果")
        let steps = [
            Step(text: w("Open Calculator", "打开计算器"), status: "settled", ms: 900),
            Step(text: w("Tap “1”, “2”, “8”", "点按“1”“2”“8”"), status: "settled", ms: 1400),
            Step(text: w("Tap “×”", "点按“×”"), status: "settled", ms: 500),
            Step(text: w("Tap “4”, “6”", "点按“4”“6”"), status: "settled", ms: 800),
            Step(text: w("Tap “=”", "点按“=”"), status: s == "ended" ? "settled" : "running", ms: 0),
        ]
        var agent = AgentState(task: task, model: "claude-opus-5-5", service: "anthropic", key_name: "anthropic",
                               running: true, end: nil, summary: nil,
                               steps: 5, cost: 0.06, tokens: 41_000, seconds: 23, priced: true,
                               max_steps: 100, max_minutes: 20, max_cost: 2, token_limit: 0,
                               thinking: "medium", thinking_used: "medium",
                               levels: ["low", "medium", "high", "xhigh", "max"],
                               context: ContextState(tokens: 182_000, window: 1_000_000, estimated: false),
                               mode: mode, mode_set: false)
        let said = Step(text: w("You said: “Use the calculator's history too”", "You said: “也看看计算器的历史记录”"),
                        status: "settled", ms: 0)
        let unread = QueuedMessage(id: "m2", text: w("Then copy the result", "然后把结果复制下来"), ms: now - 5000)
        let later = QueuedMessage(id: "m4", text: w("Then send me a summary", "然后给我发个总结"), ms: now - 4000)
        var saidWith = said
        saidWith.images = 2
        let asked = QueuedMessage(id: "m3", text: w("Which of these is the history?", "哪一个是历史记录？"), ms: now - 3000,
                                   images: 1)
        switch s {
        case "running":
            st.agent = agent
            st.task = TaskState(title: task, state: "working", steps: steps)
        case "fullaccess":
            agent.mode_set = true
            st.agent = agent
            st.task = TaskState(title: task, state: "working", steps: steps)
        case "live":
            agent.live = LiveState(
                text: w("“=” is next. Then I read the result on the display.", "接下来点按“=”，然后读出显示的结果。"),
                thinking: w("The display shows 46 after ×, so the second number is in. Tapping = gives the product; I should check it reads 5,888.",
                            "按 × 之后显示 46，说明第二个数已输入。点按 = 得到乘积，应确认显示 5888。"))
            st.agent = agent
            st.task = TaskState(title: task, state: "working", steps: Array(steps.prefix(4)))
        case "summarizing":
            agent.compacting = CompactingState(reason: "threshold", started_ms: now - 4000)
            agent.context = ContextState(tokens: 860_000, window: 1_000_000, estimated: false)
            st.agent = agent
            st.task = TaskState(title: task, state: "working", steps: Array(steps.prefix(4)))
        case "summarized":
            agent.compactions = [CompactionState(ms: now - 60_000, step: 2, reason: "threshold", tokens_before: 182_000, cost: 0.02, tokens: 21_000)]
            agent.context = ContextState(tokens: 210_000, window: 1_000_000, estimated: true)
            st.agent = agent
            st.task = TaskState(title: task, state: "working", steps: Array(steps.prefix(4)))
        case "summaryfailed":
            agent.compact_failed = CompactFailedState(ms: now - 20_000, step: 3)
            agent.context = ContextState(tokens: 920_000, window: 1_000_000, estimated: false)
            st.agent = agent
            st.task = TaskState(title: task, state: "working", steps: Array(steps.prefix(4)))
        case "steer":
            agent.steering = [unread]
            agent.follow_up = [later]
            st.agent = agent
            st.task = TaskState(title: task, state: "working", steps: Array(steps.prefix(2)) + [said] + steps.dropFirst(2))
        case "pictures":
            agent.steering = [asked]
            st.agent = agent
            st.task = TaskState(title: task, state: "working", steps: Array(steps.prefix(2)) + [saidWith] + steps.dropFirst(2))
        case "continuepictures":
            agent.running = false
            agent.end = "steps"
            agent.max_steps = 5
            agent.continuable = true
            st.agent = agent
            st.task = TaskState(title: task, state: "stopped", steps: Array(steps.prefix(2)) + [saidWith] + steps.dropFirst(2))
        case "continue":
            agent.running = false
            agent.end = "steps"
            agent.max_steps = 5
            agent.continuable = true
            st.agent = agent
            st.task = TaskState(title: task, state: "stopped", steps: Array(steps.prefix(2)) + [said] + steps.dropFirst(2))
        case "returned":
            agent.running = false
            agent.end = "stopped"
            agent.returned = [unread, asked]
            agent.continuable = true
            st.agent = agent
            st.task = TaskState(title: task, state: "stopped", steps: Array(steps.prefix(4)))
        case "asks":
            let pay = w("Send the message to Mom", "给妈妈发送这条消息")
            agent.task = w("Tell Mom I'll be home by seven", "告诉妈妈我七点前到家")
            agent.steps = 7
            st.agent = agent
            st.task = TaskState(title: agent.task, state: "working", steps: [
                Step(text: w("Open Messages", "打开信息"), status: "settled", ms: 900),
                Step(text: w("Open the chat with Mom", "打开和妈妈的对话"), status: "settled", ms: 1100),
                Step(text: w("Type “I'll be home by seven”", "输入“我七点前到家”"), status: "settled", ms: 1300),
                Step(text: w("Waiting for you: tap “Send”", "等你处理：点按“发送”"), status: "approval_pending", ms: 0),
            ])
            st.needs = [Need(id: "demo", kind: "approval", title: pay,
                             detail: w("“I'll be home by seven”", "“我七点前到家”"),
                             app: w("Messages", "信息"), rule: w("Sending messages", "发送消息"),
                             deadline_ms: now + 5 * minute, allow_task: true)]
        case "handoff":
            agent.task = w("Renew my library books", "续借我在图书馆借的书")
            agent.steps = 4
            st.agent = agent
            st.task = TaskState(title: agent.task, state: "working", steps: [
                Step(text: w("Open Library", "打开图书馆"), status: "settled", ms: 900),
                Step(text: w("Tap “Sign in”", "点按“登录”"), status: "settled", ms: 1100),
                Step(text: w("Asked you to take over: Type your library card PIN", "请你接手：输入借书证密码"), status: "approval_pending", ms: 0),
            ])
            st.needs = [Need(id: "demo", kind: "handoff", title: w("Type your library card PIN", "输入借书证密码"),
                             app: w("Library", "图书馆"), deadline_ms: now + 15 * minute)]
        case "ended":
            agent.running = false
            agent.end = "done"
            agent.steps = 6
            agent.seconds = 31
            agent.summary = w("**128 × 46 = 5,888.** Calculator shows the result.\n\n- Typed `128 × 46`, then tapped **=**\n- Checked: 128 × 40 + 128 × 6 = 5,120 + 768",
                              "**128 × 46 = 5888**，计算器上显示了结果。\n\n- 输入 `128 × 46`，再点按 **=**\n- 验算：128 × 40 + 128 × 6 = 5120 + 768")
            agent.suggested = [
                Suggestion(kind: "learned", text: w("Clear with AC before a new sum", "新算式前先按 AC 清零"), app: w("Calculator", "计算器")),
            ]
            st.agent = agent
            st.task = TaskState(title: task, state: "done", steps: steps)
        case "computer":
            st.computer = ComputerState(task: w("Check the weather for tomorrow", "查一下明天的天气"), stoppable: false)
        default:
            break
        }
        return st
    }

    /// The words, attachments and shortcut's text a scenario puts in the
    /// message box.
    @MainActor static var draft: (text: String, x: Attachments, shared: String)? {
        switch scenario {
        case "steer":
            return (w("Also copy the result", "也把结果复制下来"), Attachments(), "")
        case "pictures":
            return ("", Attachments(pictures: pictures(2)), "")
        case "continuepictures":
            return (w("Is the result in this one too?", "这张图里也是这个结果吗？"), Attachments(pictures: pictures(1)), "")
        case "startpictures":
            return (w("Find this receipt in Photos", "在照片里找到这张收据"), Attachments(pictures: pictures(3)),
                    "https://www.apple.com/shop/receipts/W123456789")
        default:
            return nil
        }
    }

    /// n pictures of soft gradients, as a photo library would give them.
    private static func pictures(_ n: Int) -> [Picture] {
        let colors: [(UIColor, UIColor)] = [(.systemOrange, .systemPink), (.systemTeal, .systemBlue), (.systemMint, .systemGreen), (.systemPurple, .systemIndigo)]
        return colors.prefix(n).compactMap { a, b in
            let img = UIGraphicsImageRenderer(size: CGSize(width: 600, height: 800)).image { ctx in
                let g = CGGradient(colorsSpace: nil, colors: [a.cgColor, b.cgColor] as CFArray, locations: nil)!
                ctx.cgContext.drawLinearGradient(g, start: .zero, end: CGPoint(x: 600, y: 800), options: [])
            }
            return img.jpegData(compressionQuality: 0.9).flatMap(Picture.init)
        }
    }

    /// The core's answer to a request, from the canned Activity.
    static func reply(_ req: [String: Any]) -> CoreReply {
        switch req["cmd"] as? String {
        case "history":
            if let id = req["id"] as? String {
                guard var t = history.first(where: { $0.id == id }) else { return CoreReply(ok: false, code: "gone") }
                t.steps = [
                    Step(text: w("Open Calculator", "打开计算器"), status: "settled", ms: 900),
                    Step(text: w("Tap “=”", "点按“=”"), status: "settled", ms: 500),
                ]
                if scenario?.hasSuffix("pictures") == true {
                    t.steps?.append(Step(text: w("You said: “Is this the same sum?”", "You said: “这是同一个算式吗？”"),
                                         status: "settled", ms: 0, images: 1))
                }
                t.agent?.compactions = [CompactionState(ms: t.started_ms + 30_000, step: 1, reason: "threshold",
                                                        tokens_before: 182_000, cost: 0.02, tokens: 21_000)]
                return CoreReply(ok: true, history: [t])
            }
            let before = req["before_ms"] as? Int64 ?? 0
            let limit = req["limit"] as? Int ?? 20
            let list = history.filter { before == 0 || $0.started_ms < before }
            return CoreReply(ok: true, history: Array(list.prefix(limit)), more: list.count > limit)
        case "steer":
            // The canned state does not change: the message shows nowhere.
            return CoreReply(ok: true, id: "demo-m")
        case "clear_queue":
            return CoreReply(ok: true, messages: taken((state?.agent?.steering ?? []) + (state?.agent?.follow_up ?? [])))
        case "take_returned":
            return CoreReply(ok: true, messages: taken(state?.agent?.returned ?? []))
        case "model":
            // A model whose window the task outgrew, as the core refuses it.
            let svc = ModelService.byID(req["service"] as? String ?? "")
            let window = svc?.suggested.first { $0.id == req["model"] as? String }?.context_window ?? 0
            if window > 0, window < state?.agent?.context?.tokens ?? 0 {
                return CoreReply(ok: false, error: "harness: the task is too long for this model", code: "too_long")
            }
            return CoreReply(ok: true)
        case "memories":
            return CoreReply(ok: true, memories: [
                Memory(id: "1", kind: "said", text: w("Prefers window seats", "喜欢靠窗的座位")),
                Memory(id: "2", kind: "learned", text: w("Orders are under 「我的」, then 「全部订单」", "订单在「我的」›「全部订单」"), app: w("Meituan", "美团")),
            ])
        default:
            return CoreReply(ok: true)
        }
    }

    /// Messages as the core gives them back, with canned pictures.
    private static func taken(_ ms: [QueuedMessage]) -> [Taken] {
        ms.map { m in
            Taken(text: m.text, screen: m.screen,
                  images: pictures(m.images ?? 0).map { TakenImage(mime: $0.mime, data: $0.data.base64EncodedString()) })
        }
    }

    /// The services whose keys the demo has: the task's model may switch
    /// to theirs.
    static let keyed: Set<String> = ["anthropic", "openai", "deepseek"]

    /// The state after a model, thinking or mode command the canned core
    /// took, as the core would show it.
    static func applied(_ req: [String: Any], to st: CoreState) -> CoreState {
        if req["cmd"] as? String == "mode" {
            var out = st
            out.mode = req["mode"] as? String
            if var a = out.agent, a.mode_set != true {
                a.mode = out.mode
                out.agent = a
            }
            return out
        }
        guard var a = st.agent else { return st }
        switch req["cmd"] as? String {
        case "clear_queue":
            a.steering = nil
            a.follow_up = nil
        case "take_returned":
            a.returned = nil
        case "task_mode":
            let m = req["mode"] as? String ?? ""
            a.mode = m.isEmpty ? st.mode : m
            a.mode_set = !m.isEmpty
        case "thinking":
            a.thinking = req["level"] as? String
        case "model":
            guard let svc = ModelService.byID(req["service"] as? String ?? ""), let model = req["model"] as? String else { return st }
            a.service = svc.id
            a.base_url = (req["base_url"] as? String).flatMap { $0.isEmpty ? nil : $0 }
            a.key_name = svc.keyName
            a.model = model
            let lv = svc.levels(model)
            a.levels = lv.isEmpty ? nil : lv
            a.context?.window = svc.suggested.first { $0.id == model }?.context_window ?? 0
        default:
            return st
        }
        a.thinking_used = Reasoning.clamp(a.thinking ?? Reasoning.standard, to: a.levels ?? [])
        var out = st
        out.agent = a
        return out
    }

    /// What the model used: today, yesterday and five days ago.
    static var usage: [UsageRow] {
        guard hasKey else { return [] }
        return [
            UsageRow(day: UsageRow.day(back: 0), service: "anthropic", model: "claude-opus-5-5", requests: 9,
                     input: 36_500, output: 1_900, cache_read: 2_600, cost: 0.2153),
            UsageRow(day: UsageRow.day(back: 1), service: "anthropic", model: "claude-opus-5-5", requests: 14,
                     input: 58_200, output: 3_100, cost: 0.3685),
            UsageRow(day: UsageRow.day(back: 1), service: "deepseek", model: "deepseek-flash", requests: 6,
                     input: 22_400, output: 900, cost: 0.0068),
            UsageRow(day: UsageRow.day(back: 5), service: "ollama", model: "qwen3-vl", requests: 3,
                     input: 9_800, output: 400, unpriced: 10_200),
        ]
    }

    /// The latest past task's reply, with most of what Markdown has.
    private static var pastReply: String {
        w("""
        ### 12 × 34 = 408

        1. Opened **Calculator**
        2. Typed `12 × 34`, then tapped *=*
           - Cleared an old ~~56~~ first
        3. Read *the result*

        > The display shows 408.

        ```
        12 × 34 = 408
        ```

        | Key | Shows |
        | --- | --- |
        | 12 × 34 | 34 |
        | = | 408 |

        ---
        More in [Calculator's guide](https://support.apple.com/guide/iphone/iph1ac0b5cc/ios). <b>HTML</b> stays text.
        """, """
        ### 12 × 34 = 408

        1. 打开了**计算器**
        2. 输入 `12 × 34`，再点按 *=*
           - 先清掉了旧的 ~~56~~
        3. 读出*结果*

        > 屏幕上显示 408。

        ```
        12 × 34 = 408
        ```

        | 按键 | 显示 |
        | --- | --- |
        | 12 × 34 | 34 |
        | = | 408 |

        ---
        详见[计算器使用手册](https://support.apple.com/zh-cn/guide/iphone/iph1ac0b5cc/ios)。<b>HTML</b> 显示为文字。
        """)
    }

    private static var history: [PastTask] {
        let rows: [(String, String, String, Int64, Int, Double, Int)] = [
            (w("Work out 12 × 34 in Calculator", "用计算器算 12 × 34"), "done", "done", 12, 6, 0.05, 19),
            (w("Set a timer for 25 minutes", "设一个 25 分钟的计时器"), "done", "done", 95, 5, 0.04, 14),
            (w("Turn on Do Not Disturb until tomorrow morning", "开启勿扰模式到明天早上"), "stopped", "stopped", 240, 3, 0.02, 9),
            (w("Add an alarm for 7:30 on weekdays", "添加工作日 7:30 的闹钟"), "done", "done", 1500, 8, 0.07, 27),
            (w("Find the photo of the receipt from Friday", "找到周五那张收据的照片"), "failed", "failed", 1600, 12, 0.11, 48),
            (w("Check how much storage is left", "看看手机还剩多少存储空间"), "done", "done", 4400, 4, 0.03, 11),
            (w("Convert 250 US dollars to euros", "把 250 美元换算成欧元"), "done", "done", 4500, 5, 0.04, 16),
        ]
        return rows.enumerated().map { i, r in
            let start = now - r.3 * minute
            let a = AgentState(task: r.0, model: "claude-opus-5-5", running: false, end: r.2,
                               summary: i == 0 ? pastReply : nil, steps: r.4, cost: r.5, tokens: 0, seconds: r.6, priced: true,
                               max_steps: 100, max_minutes: 20, max_cost: 2, token_limit: 0)
            return PastTask(id: "demo-\(i)", title: r.0, state: r.1, outcome: r.2, started_ms: start,
                            ended_ms: start + Int64(r.6) * 1000, agent: a)
        }
    }
}
#endif
