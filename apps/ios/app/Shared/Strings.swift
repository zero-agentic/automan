import Foundation

/// Words the app and its extensions build in code, from the string catalog
/// (Localizable.xcstrings). SwiftUI's literal texts come from the same
/// catalog by themselves.
enum L {
    /// "3 steps", with the plural the language needs.
    static func steps(_ n: Int) -> String {
        String(localized: "\(n) steps", comment: "How many steps a task took")
    }

    static var asks: String { String(localized: "Automan asks", comment: "Notification title: an approval waits") }
    static var openToAnswer: String {
        String(localized: "Open Automan to answer.", comment: "Notification body, after the approval's title")
    }

    static var pairingFailed: String {
        String(localized: "Automan could not start pairing. Check that Wi-Fi is on and Automan may use the local network.",
               comment: "Pairing on the phone could not start")
    }
    static var pairingCodeTitle: String {
        String(localized: "Automan's pairing code", comment: "Notification title while pairing on the phone")
    }
    /// The notification with the code to type in Settings.
    static func pairingCodeBody(_ code: String) -> String {
        String(localized: "Type \(code) on the iPhone to pair it with Automan.", comment: "Notification body while pairing on the phone")
    }

    /// The VPN went down and the app turned it on again.
    static func vpnRevived(_ why: String) -> String {
        String(localized: "Automan's VPN stopped (\(why)), so Automan turned it on again.", comment: "The VPN went down by itself; the reason from iOS")
    }
    /// The VPN went down again soon after: the person turns it on.
    static func vpnDown(_ why: String) -> String {
        String(localized: "Automan's VPN stopped again (\(why)). Turn it on when you want Automan to work.", comment: "The VPN went down by itself twice; the reason from iOS")
    }

    static var profileTitle: String {
        String(localized: "Automan stops opening soon", comment: "Notification title: the app's signature runs out in two days")
    }
    /// The app's signature runs out on date.
    static func profileEnds(_ date: Date) -> String {
        let d = date.formatted(date: .abbreviated, time: .shortened)
        return String(localized: "Automan stops opening on this iPhone on \(d), when its signature runs out. Install it again from Automan on your computer before then.",
                      comment: "The app's provisioning profile runs out; the date and time")
    }

    // MARK: Amounts and times, as desktop Automan and the Android app say them

    /// An amount in US dollars: US$0.05.
    static func dollars(_ v: Double) -> String {
        let n = String(format: "%.2f", locale: Locale(identifier: "en_US_POSIX"), v)
        return String(localized: "US$\(n)", comment: "An amount in US dollars; the number has two decimals")
    }

    /// A duration: 42 s, 3 min 05 s, 1 h 02 min.
    static func elapsed(_ seconds: Int) -> String {
        let s = max(0, seconds)
        if s < 60 { return String(localized: "\(s) s", comment: "A duration in seconds") }
        if s < 3600 {
            return String(localized: "\(s / 60) min \(two(s % 60)) s", comment: "A duration in minutes and seconds")
        }
        return String(localized: "\(s / 3600) h \(two(s % 3600 / 60)) min", comment: "A duration in hours and minutes")
    }

    static func minutes(_ n: Int) -> String {
        String(localized: "\(n) minutes", comment: "A number of minutes, as a limit")
    }

    static func tokens(_ n: Int) -> String {
        String(localized: "\(n.formatted()) tokens", comment: "A number of tokens a model read and wrote")
    }

    /// A number of tokens, short: 1M, 1.5M, 272K, 900 (ui.tokenCount).
    static func tokenCount(_ n: Int) -> String {
        if n >= 999_500 {
            let m = (Double(n) / 100_000).rounded() / 10
            return (m == m.rounded() ? String(Int(m)) : String(format: "%.1f", locale: Locale(identifier: "en_US_POSIX"), m)) + "M"
        }
        if n >= 1000 { return "\((n + 500) / 1000)K" }
        return String(n)
    }

    // MARK: Reasoning, context and summaries

    /// A reasoning level as the menus name it.
    static func level(_ l: String) -> String {
        switch l {
        case "off": String(localized: "reasoning.off", defaultValue: "Off", comment: "Reasoning level: the model does not think before it answers")
        case "minimal": String(localized: "reasoning.minimal", defaultValue: "Minimal", comment: "Reasoning level: the model thinks very little")
        case "low": String(localized: "reasoning.low", defaultValue: "Low", comment: "Reasoning level: the model thinks a little")
        case "medium": String(localized: "reasoning.medium", defaultValue: "Medium", comment: "Reasoning level: the model thinks a moderate amount (the default)")
        case "high": String(localized: "reasoning.high", defaultValue: "High", comment: "Reasoning level: the model thinks a lot")
        case "xhigh": String(localized: "reasoning.xhigh", defaultValue: "Extra high", comment: "Reasoning level: more than High")
        case "max": String(localized: "reasoning.max", defaultValue: "Max", comment: "Reasoning level: the model thinks as much as it can")
        default: l
        }
    }

    /// What a reasoning level does, in the reasoning menu (ui.levelAbout).
    static func levelAbout(_ l: String) -> String {
        switch l {
        case "off": String(localized: "Answers without extended thinking", comment: "Reasoning menu: what Off does")
        case "low": String(localized: "Quick answers, minimal reasoning", comment: "Reasoning menu: what Low does")
        case "medium": String(localized: "Balances speed and depth of reasoning", comment: "Reasoning menu: what Medium does")
        case "high": String(localized: "Deep reasoning for complex tasks", comment: "Reasoning menu: what High does")
        case "xhigh": String(localized: "Strongest reasoning for the most complex tasks", comment: "Reasoning menu: what Extra high does")
        case "max": String(localized: "All-out reasoning, slowest and costliest", comment: "Reasoning menu: what Max does")
        default: ""
        }
    }

    /// The context meter's numbers: "182,000 / 1,000,000 tokens", or the
    /// tokens alone while the window is not known.
    static func contextNumbers(used: Int, window: Int) -> String {
        guard window > 0 else { return tokens(used) }
        let u = used.formatted(), w = window.formatted()
        return String(localized: "\(u) / \(w) tokens", comment: "The context meter: tokens used of the model's window")
    }

    /// What the context meter's numbers come from.
    static func contextBasis(estimated: Bool) -> String {
        estimated
            ? String(localized: "Estimated after summarizing", comment: "The context meter: an estimate since the earlier steps were summarized")
            : String(localized: "Based on the last request", comment: "The context meter: the numbers are the last request's")
    }

    /// The line where the model summarized the earlier steps: from how
    /// many tokens, and what it cost (ui.compactionItem).
    static func compaction(_ c: CompactionState, priced: Bool) -> String {
        var parts = [String(localized: "Earlier steps summarized", comment: "A line in a task's steps where the model summarized its earlier steps")]
        if c.tokens_before > 0 {
            parts.append(String(localized: "from \(tokenCount(c.tokens_before)) tokens", comment: "After 'Earlier steps summarized': how long the task was before, such as 182K"))
        }
        if priced {
            parts.append(dollars(c.cost))
        } else if c.tokens > 0 {
            parts.append(tokens(c.tokens))
        }
        return parts.joined(separator: " · ")
    }

    /// A model or reasoning change the core refused, by its code.
    static func modelRefused(_ name: String, _ code: String?, _ error: String?) -> String {
        switch code {
        case "too_long":
            String(localized: "Couldn't switch to \(name): the task is too long for it to read, even to summarize", comment: "The task screen's model sheet: the chosen model's window is too small for the task")
        case "no_key", "no_model": refused(code, error)
        case "cannot_continue": cannotChange
        default:
            String(localized: "Couldn't switch to \(name): \(error ?? String(localized: "Something went wrong.", comment: "Unknown error"))", comment: "The task screen's model sheet: the model could not change; the reason")
        }
    }

    static func thinkingRefused(_ code: String?, _ error: String?) -> String {
        if code == "cannot_continue" { return cannotChange }
        let why = error ?? String(localized: "Something went wrong.", comment: "Unknown error")
        return String(localized: "Couldn't change the reasoning: \(why)", comment: "The task screen's model sheet: the reasoning level could not change; the reason")
    }

    private static var cannotChange: String {
        String(localized: "This task has ended and can't go on.", comment: "The task screen's model sheet: the task can no longer change")
    }

    /// A task's cost limit: in dollars for a model whose prices Automan
    /// knows, else in tokens.
    static func costLimit(priced: Bool, maxCost: Double) -> String {
        priced ? dollars(maxCost) : tokens(Int(maxCost * 1_000_000))
    }

    /// What a task used: 4 steps · US$0.05 · 9 s.
    static func usage(_ a: AgentState) -> String {
        var parts = [steps(a.steps)]
        if a.priced == true {
            parts.append(dollars(a.cost))
        } else if a.tokens > 0 {
            parts.append(tokens(a.tokens))
        }
        parts.append(elapsed(a.seconds))
        return parts.joined(separator: " · ")
    }

    // MARK: Permission modes

    /// A permission mode as the mode menu and Settings name it.
    static func mode(_ m: String) -> String {
        switch m {
        case "read_only": String(localized: "mode.read_only", defaultValue: "Read only", comment: "Permission mode: Automan only browses and searches")
        case "rules": String(localized: "mode.rules", defaultValue: "Rules", comment: "Permission mode: payments and the person's ask rules ask")
        case "auto": String(localized: "mode.auto", defaultValue: "Auto", comment: "Permission mode: payments, installs and settings ask (the default)")
        case "full": String(localized: "mode.full", defaultValue: "Full access", comment: "Permission mode: nothing asks")
        default: m
        }
    }

    /// What asks in a permission mode, in the mode menu and Settings, the
    /// person's ask rules counted in Rules (desktop: modeRulesDesc).
    static func modeAbout(_ m: String, rules: Int) -> String {
        switch m {
        case "read_only": String(localized: "Browse and search only", comment: "Permission mode menu and Settings: what Read only does")
        case "rules" where rules == 0: String(localized: "Payments ask", comment: "Permission mode menu and Settings: what Rules does when the person has no ask rules")
        case "rules": String(localized: "Payments and your \(rules) rules ask", comment: "Permission mode menu and Settings: what Rules does; how many ask rules the person has")
        case "auto": String(localized: "Payments, installs and settings ask", comment: "Permission mode menu and Settings: what Auto does")
        case "full": String(localized: "Nothing asks; blocked apps stay blocked", comment: "Permission mode menu and Settings: what Full access does")
        default: ""
        }
    }

    /// The checked mode's line while the task follows the default.
    static func following(_ about: String) -> String {
        String(localized: "Following · \(about)", comment: "Permission mode menu: the checked mode's line while the task follows the default mode; what the mode does")
    }

    /// The default mode, under Follow the default.
    static func modeDefault(_ m: String) -> String {
        let name = mode(m)
        return String(localized: "Default: \(name) · Settings", comment: "Permission mode menu: the default mode, which Settings sets")
    }

    static func modeRefused(_ code: String?, _ error: String?) -> String {
        if code == "cannot_continue" { return cannotChange }
        let why = error ?? String(localized: "Something went wrong.", comment: "Unknown error")
        return String(localized: "Couldn't change the mode: \(why)", comment: "The task screen: the permission mode could not change; the reason")
    }

    // MARK: How a task ended

    /// How an ended task reads: green, grey or amber.
    enum Tone { case done, stopped, failed }

    /// How a task ended (harness.End): a title, why (which may be empty),
    /// its tone, and whether why is the model's reply, in Markdown (done or
    /// failed) rather than Automan's words or an error.
    static func end(_ a: AgentState) -> (title: String, reason: String, tone: Tone, reply: Bool) {
        let summary = a.summary ?? ""
        switch a.end ?? "" {
        case "done":
            return (outcome("done"), summary, .done, true)
        case "failed":
            return (outcome("failed"), summary, .failed, true)
        case "stopped":
            return (outcome("stopped"), "", .stopped, false)
        case "steps":
            let n = a.max_steps ?? 0
            return (outcome("stopped"), String(localized: "Reached the limit of \(n) steps.", comment: "Why a task stopped"), .stopped, false)
        case "time":
            let n = a.max_minutes ?? 0
            return (outcome("stopped"), String(localized: "Reached the limit of \(n) minutes.", comment: "Why a task stopped"), .stopped, false)
        case "cost":
            let limit = costLimit(priced: a.priced == true, maxCost: a.max_cost ?? 0)
            return (outcome("stopped"), String(localized: "Reached the limit of \(limit).", comment: "Why a task stopped: the cost limit, in dollars or tokens"), .stopped, false)
        case "refused":
            return (outcome("failed"), String(localized: "The model declined this task.", comment: "Why a task did not finish"), .failed, false)
        case "no_key":
            return (outcome("not_started"), String(localized: "No API key is saved. Add one in Settings.", comment: "Why a task did not start"), .failed, false)
        case "bad_key":
            return (outcome("not_started"), String(localized: "The service didn't accept the API key. Check it in Settings.", comment: "Why a task did not start"), .failed, false)
        default:
            return (outcome("failed"), summary, .failed, false)
        }
    }

    /// How a task ended, in one line.
    static func endLine(_ a: AgentState) -> String {
        let e = end(a)
        if e.reason.isEmpty { return e.title }
        return String(localized: "\(e.title). \(e.reason)", comment: "How a task ended, then why")
    }

    /// How a task in Activity ended, in a word (standalone.PastTask's outcome).
    static func outcome(_ o: String) -> String {
        switch o {
        // A key of its own: the button Done has other words in Chinese.
        case "done": String(localized: "end.done", defaultValue: "Done", comment: "A task ended: done")
        case "stopped": String(localized: "Stopped", comment: "A task ended: the person stopped it, or it reached a limit")
        case "not_started": String(localized: "Couldn't start", comment: "A task ended: it never started (the API key)")
        default: String(localized: "Couldn't finish", comment: "A task ended: failed or declined")
        }
    }

    static func tone(outcome o: String) -> Tone {
        switch o {
        case "done": .done
        case "stopped": .stopped
        default: .failed
        }
    }

    /// The day of a time, as Activity heads its days: Today, Yesterday,
    /// else its date, with the weekday this year and with the year before.
    /// short leaves the weekday out, for a row.
    static func day(_ d: Date, short: Bool = false) -> String {
        let cal = Calendar.current
        if cal.isDateInToday(d) { return String(localized: "Today", comment: "A day in Activity") }
        if cal.isDateInYesterday(d) { return String(localized: "Yesterday", comment: "A day in Activity") }
        let thisYear = cal.isDate(d, equalTo: .now, toGranularity: .year)
        switch (short, thisYear) {
        case (true, true): return d.formatted(.dateTime.month(.abbreviated).day())
        case (true, false): return d.formatted(.dateTime.year().month(.abbreviated).day())
        case (false, true): return d.formatted(.dateTime.weekday(.wide).month(.wide).day())
        case (false, false): return d.formatted(.dateTime.year().month(.wide).day())
        }
    }

    private static func two(_ n: Int) -> String { String(format: "%02d", n) }

    /// What the person must do while the phone is not ready, by the core's
    /// reason (onphone.Reason*).
    static func reason(_ r: String?) -> String {
        switch r {
        case "vpn_off": String(localized: "Automan's VPN is off. Turn it on to let Automan reach this iPhone.", comment: "Phone not ready")
        case "not_paired": String(localized: "Automan is not paired with this iPhone yet.", comment: "Phone not ready")
        case "unpaired": String(localized: "This iPhone no longer trusts Automan's pairing. Pair again.", comment: "Phone not ready")
        case "failed": String(localized: "Automan cannot reach this iPhone.", comment: "Phone not ready")
        default: String(localized: "Connecting to this iPhone…", comment: "Phone not ready")
        }
    }

    // MARK: The person's messages to Automan (steer, continue)

    /// A message to Automan the core did not take.
    static func notSent(_ error: String?) -> String {
        let why = error ?? String(localized: "Something went wrong.", comment: "Unknown error")
        return String(localized: "Couldn't send: \(why)", comment: "A message to Automan failed; the reason")
    }

    /// A continue the core refused, by its code: as a start for the codes
    /// they share.
    static func continueRefused(_ code: String?, _ error: String?) -> String {
        switch code {
        case "no_device", "no_key", "no_model", "busy", "computer": refused(code, error)
        default: messageRefused(code, error)
        }
    }

    /// A steer or continue the core refused, by its code.
    static func messageRefused(_ code: String?, _ error: String?) -> String {
        switch code {
        case "empty": String(localized: "Type a message first.", comment: "A message to Automan was refused: it has no words")
        case "shared": badPictures
        default: notSent(error)
        }
    }

    static var badPictures: String {
        String(localized: "Automan takes up to 4 pictures, each a PNG, JPEG, GIF or WebP of 5 MB or less.",
               comment: "A message or task was refused: its pictures are too many, too large or of another type")
    }

    // MARK: Pictures and the screen

    /// The words of a message with pictures and none of the person's.
    static var picturesDefault: String {
        String(localized: "Explain what the pictures show.", comment: "The words sent with pictures when the person typed none")
    }

    /// "2 pictures", with the plural the language needs.
    static func pictures(_ n: Int) -> String {
        String(localized: "\(n) pictures", comment: "How many pictures went with a message")
    }

    static var pictureUnreadable: String {
        String(localized: "Couldn't read a picture.", comment: "A picture chosen in the photo library could not be read")
    }

    static var voiceNotAllowed: String {
        String(localized: "Automan may not use speech recognition or the microphone. You can allow them in Settings › Privacy & Security.",
               comment: "Voice input in the task box: the person declined a permission")
    }
    static var voiceUnavailable: String {
        String(localized: "Speech recognition is not available now.", comment: "Voice input in the task box could not start")
    }

    // MARK: Memory

    /// Where a note came from: the person, or a task in an app.
    static func memorySource(kind: String, app: String?) -> String {
        guard kind == "learned" else { return String(localized: "From you", comment: "Memory: a note the person said or wrote") }
        if let app, !app.isEmpty {
            return String(localized: "Learned in \(app)", comment: "Memory: a note Automan learned on a task; the app's name")
        }
        return String(localized: "Learned on a task", comment: "Memory: a note Automan learned on a task")
    }

    /// Why the core kept no note, by its code (standalone's CodeMemory*).
    static func memoryError(_ code: String?) -> String {
        switch code {
        case "memory_sensitive":
            String(localized: "Memory never keeps passwords, codes, card, account, ID or phone numbers, email or street addresses.", comment: "Memory: a note was not saved")
        case "memory_long":
            String(localized: "A note has at most \(Memory.maxChars) characters.", comment: "Memory: a note was not saved; the most characters")
        case "memory_full":
            String(localized: "Memory keeps at most \(Memory.most) notes. Delete one first.", comment: "Memory: a note was not saved; the most notes")
        default:
            String(localized: "Couldn't save the note.", comment: "Memory: a note was not saved")
        }
    }

    /// A start or decide the core refused, by its code.
    static func refused(_ code: String?, _ error: String?) -> String {
        switch code {
        case "no_device": String(localized: "Automan is not connected to this iPhone yet.", comment: "Start refused")
        case "no_key": String(localized: "Add the model's API key in Settings first.", comment: "Start refused")
        case "no_task": String(localized: "Type a task first.", comment: "Start refused")
        case "no_model": String(localized: "Choose a model in Settings first.", comment: "Start refused")
        case "busy": String(localized: "Automan is already working on a task.", comment: "Start refused")
        case "shared": String(localized: "What came with the task is too long for Automan.", comment: "Start refused: the text a shortcut passed along is too large")
        case "computer": String(localized: "Automan on your computer is using this iPhone. Start the task when it is done, or once you choose Pause connection for this iPhone there.", comment: "Start refused")
        case "gone": String(localized: "This was already answered, or the time to answer ran out.", comment: "Decide refused")
        default: error ?? String(localized: "Something went wrong.", comment: "Unknown error")
        }
    }
}
