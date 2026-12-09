/// Reasoning levels (harness/ai.ThinkingLevel), as desktop Automan's
/// reasoning menu offers them (apps/desktop/ui/composerreason.go).
enum Reasoning {
    /// From none to the most (ai.ThinkingLevels).
    static let all = ["off", "minimal", "low", "medium", "high", "xhigh", "max"]
    static let standard = "medium"

    /// The levels a menu offers of a model's: the desktop's menu leaves
    /// out minimal.
    static func choices(_ levels: [String]) -> [String] {
        all.filter { $0 != "minimal" && levels.contains($0) }
    }

    /// The level requests go at when the person chose level and the model
    /// has these (ai.ClampThinkingLevel): the level, else the next above
    /// it the model has, else the next below; off for none.
    static func clamp(_ level: String, to have: [String]) -> String {
        if have.contains(level) { return level }
        guard let i = all.firstIndex(of: level) else { return have.first ?? "off" }
        if let up = all[i...].first(where: have.contains) { return up }
        if let down = all[..<i].last(where: have.contains) { return down }
        return have.first ?? "off"
    }

    /// A level on the corner of the reasoning button (ui.levelTag); off
    /// has none.
    static func tag(_ level: String) -> String {
        switch level {
        case "minimal": "MN"
        case "low": "L"
        case "medium": "M"
        case "high": "H"
        case "xhigh": "XH"
        case "max": "MX"
        default: ""
        }
    }
}
