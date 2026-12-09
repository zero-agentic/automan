/// When Automan asks the person first (policy.Mode): the default in
/// Settings and each task's own, as desktop Automan's mode menu has them
/// (apps/desktop/ui/composermode.go).
enum PermissionMode {
    /// policy.Mode's values, from the strictest.
    static let all = ["read_only", "rules", "auto", "full"]
    /// The phone cores' default (P12).
    static let standard = "auto"
    static let full = "full"

    /// A task's mode, and whether the person chose it; else it follows
    /// the default.
    struct Choice: Equatable {
        var mode: String
        var chosen: Bool
    }

    /// The default the core's state says; nil until it says one.
    static func standard(of st: CoreState?) -> String? {
        st?.mode.flatMap { all.contains($0) ? $0 : nil }
    }

    /// The task's mode, or a new task's: its draft's, "" following the
    /// default.
    static func choice(_ agent: AgentState?, draft: String, standard d: String) -> Choice {
        if let a = agent {
            guard let m = a.mode, all.contains(m) else { return Choice(mode: d, chosen: false) }
            return Choice(mode: m, chosen: a.mode_set == true)
        }
        return draft.isEmpty ? Choice(mode: d, chosen: false) : Choice(mode: draft, chosen: true)
    }

    /// The mode's SF Symbol: an eye, a shield with a check, a bolt, a
    /// shield with a warning.
    static func symbol(_ m: String) -> String {
        switch m {
        case "read_only": "eye"
        case "rules": "checkmark.shield"
        case "full": "exclamationmark.shield"
        default: "bolt"
        }
    }
}
