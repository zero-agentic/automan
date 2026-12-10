import Foundation

/// A reply of the core (apps/ios/onphone's package comment has the commands).
struct CoreReply: Decodable {
    var ok: Bool
    var error: String?
    var code: String?
    var rev: Int?
    var state: CoreState?
    var reason: String?
    var history: [PastTask]?
    var more: Bool?
    /// steer: the new message's id.
    var id: String?
    /// The notes' commands answer with the notes as they are now.
    var memories: [Memory]?
    /// clear_queue and take_returned: the person's messages, for the box.
    var messages: [Taken]?
}

/// What Automan's screens show (internal/standalone.State).
struct CoreState: Decodable, Equatable {
    var device: DeviceState
    /// The default permission mode (policy.Mode), and how many ask rules
    /// the person has, which Rules asks about.
    var mode: String?
    var ask_rules: Int?
    var computer: ComputerState?
    var agent: AgentState?
    var task: TaskState?
    var needs: [Need]
    /// The core's data moved and the old data was not carried over, until
    /// the person dismisses the notice (old_home_told).
    var old_home: Bool?
}

/// Automan on a computer while it holds the phone: no task starts meanwhile
/// (apps/ios/onphone, claims.go).
struct ComputerState: Decodable, Equatable {
    var task: String?
    var stoppable: Bool
}

struct DeviceState: Decodable, Equatable {
    var ready: Bool
    var name: String?
    var status: String?
    var line: String?
    var detail: String?
}

struct AgentState: Decodable, Equatable {
    var task: String
    var model: String
    /// The task's model service, the address its requests go to (nil
    /// for the service's own), the name its key is saved under
    /// (llm.KeyName) and whether it needs one: the key continue sends.
    var service: String?
    var base_url: String?
    var key_name: String?
    var key_optional: Bool?
    var running: Bool
    var end: String?
    var summary: String?
    var steps: Int
    var cost: Double
    var tokens: Int
    var seconds: Int
    /// Cost is in US dollars; without it the model's prices are unknown
    /// and the cost limit is token_limit tokens.
    var priced: Bool?
    /// The task's limits, so that the screens can say which one ended it.
    var max_steps: Int?
    var max_minutes: Int?
    var max_cost: Double?
    var token_limit: Int?
    /// The person's messages the model has not read yet, oldest first:
    /// steering goes with the next request, follow-ups when the agent
    /// would stop. Returned are those Stop gave back, for the box
    /// (take_returned). A task that ended keeps none queued.
    var steering: [QueuedMessage]?
    var follow_up: [QueuedMessage]?
    var returned: [QueuedMessage]?
    /// The task that ended can go on (continue), and how often it did.
    var continuable: Bool?
    var continues: Int?
    /// Notes the task suggested, for the person to keep or drop.
    var suggested: [Suggestion]?
    /// The reasoning level the person chose, the one requests go at (the
    /// choice clamped to the model), and the levels the model offers,
    /// absent when it does not reason.
    var thinking: String?
    var thinking_used: String?
    var levels: [String]?
    var context: ContextState?
    /// While the model summarizes the earlier steps.
    var compacting: CompactingState?
    /// The summaries written so far, oldest first, and the last one when
    /// it failed.
    var compactions: [CompactionState]?
    var compact_failed: CompactFailedState?
    /// The answer being written, while it streams in.
    var live: LiveState?
    /// The task's permission mode (policy.Mode), and whether the person
    /// chose it; else it follows the default.
    var mode: String?
    var mode_set: Bool?

    /// A line among the task's steps.
    enum Line: Hashable {
        case step(Int)
        case summary(CompactionState)
        case failed
    }

    /// The task's n steps with the summaries and the failed one before
    /// the step each names, oldest first; past the last step, after them.
    func lines(steps n: Int) -> [Line] {
        var extra = (compactions ?? []).map { (step: $0.step, ms: $0.ms, line: Line.summary($0)) }
        if let f = compact_failed { extra.append((step: f.step, ms: f.ms, line: .failed)) }
        let placed = extra.enumerated()
            .map { (step: min(max($0.element.step, 0), n), ms: $0.element.ms, i: $0.offset, line: $0.element.line) }
            .sorted { ($0.step, $0.ms, $0.i) < ($1.step, $1.ms, $1.i) }
        var out: [Line] = []
        var j = 0
        for i in 0...n {
            while j < placed.count, placed[j].step == i {
                out.append(placed[j].line)
                j += 1
            }
            if i < n { out.append(.step(i)) }
        }
        return out
    }
}

/// How much of the model's window the task fills; window 0 is unknown,
/// estimated is true after a summary until the next answer.
struct ContextState: Decodable, Equatable {
    var tokens: Int
    var window: Int
    var estimated: Bool
}

struct CompactingState: Decodable, Equatable {
    /// threshold, overflow or manual.
    var reason: String
    var started_ms: Int64
}

/// A summary written, and the index of the first step that started once
/// it was (the number of steps when none did).
struct CompactionState: Decodable, Equatable, Hashable {
    var ms: Int64
    var step: Int
    var reason: String
    var tokens_before: Int
    /// US dollars when the agent is priced, else 0.
    var cost: Double
    var tokens: Int
}

/// The last summary, which failed: when, and where among the steps.
struct CompactFailedState: Decodable, Equatable {
    var ms: Int64
    var step: Int
}

struct LiveState: Decodable, Equatable {
    var text: String?
    var thinking: String?
}

/// A message of the person's to Automan that the model has not read yet
/// (standalone.Message).
struct QueuedMessage: Decodable, Equatable, Identifiable {
    var id: String
    var text: String
    var ms: Int64
    /// How many pictures go with it, and whether it asks about the screen.
    var images: Int?
    var screen: Bool?
}

/// A message given back to the box (standalone.Taken): its words, whether
/// it asks about the screen, and its pictures as steer takes them.
struct Taken: Decodable, Equatable {
    var text: String
    var screen: Bool?
    var images: [TakenImage]?
}

struct TakenImage: Decodable, Equatable {
    var mime: String
    /// The picture's bytes in base64.
    var data: String
}

/// A note Automan keeps on this iPhone, never shared with a computer or
/// another phone (standalone.MemoryState).
struct Memory: Decodable, Equatable, Identifiable {
    var id: String
    /// said: the person's own; learned: how to do something in an app.
    var kind: String
    var text: String
    var app: String?

    // harness.MaxMemories and harness.MaxMemoryChars.
    static let most = 50
    static let maxChars = 200
}

/// A note a task suggested, until the person decides (standalone.SuggestionState).
struct Suggestion: Decodable, Equatable, Hashable {
    var kind: String
    var text: String
    var app: String?
    var kept: Bool?
    var dropped: Bool?
}

struct TaskState: Decodable, Equatable {
    var title: String
    var state: String
    var steps: [Step]?
}

struct Step: Decodable, Equatable, Hashable {
    var text: String
    var status: String
    var ms: Int
    /// A message of the person's the model read: how many pictures went
    /// with it, and whether it asked about the screen.
    var images: Int?
    var screen: Bool?
}

/// An approval or a handoff the agent waits for.
struct Need: Decodable, Equatable, Identifiable {
    var id: String
    var kind: String
    var title: String
    var detail: String?
    var app: String?
    var rule: String?
    var deadline_ms: Int64?
    var allow_task: Bool?

    var deadline: Date? { deadline_ms.map { Date(timeIntervalSince1970: Double($0) / 1000) } }
}

/// A task that ended, as Activity shows it (standalone.PastTask).
struct PastTask: Decodable, Equatable, Identifiable {
    var id: String
    var title: String
    var state: String
    /// done, stopped, failed or not_started.
    var outcome: String
    var started_ms: Int64
    var ended_ms: Int64?
    /// How the agent ended it, when the core kept a record.
    var agent: AgentState?
    /// Only in the answer for one task.
    var steps: [Step]?

    var started: Date { Date(timeIntervalSince1970: Double(started_ms) / 1000) }
}
