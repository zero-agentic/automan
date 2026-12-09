/// What the message box at the bottom of the task screen does: start a
/// task, send the running one a message, continue the one that ended, or
/// answer the request that waits: deny an approval with a reason, or answer
/// a handoff with Done and a note (docs/notes/phone-apps-ux.md, "The
/// message box"; desktop: modeAnswer and modeDone).
enum BoxMode: Equatable {
    case start, send, `continue`, deny, done

    /// The box's mode for the core's state; nil while it shows none:
    /// before setup, while the phone can't be reached, or while a task
    /// runs on a phone that can't be reached.
    static func of(_ st: CoreState?, paired: Bool, vpnOn: Bool, setUp: Bool) -> BoxMode? {
        guard paired, vpnOn, let st, st.device.ready else { return nil }
        if let a = st.agent {
            if a.running {
                switch st.needs.first?.kind {
                case "approval": return .deny
                case "handoff": return .done
                default: return .send
                }
            }
            if setUp && st.computer == nil && a.continuable == true { return .continue }
        }
        return setUp ? .start : nil
    }

    /// Whether the box answers a request rather than sending a message.
    var answers: Bool { self == .deny || self == .done }

    /// Whether the box can send: words or pictures, none still loading;
    /// a start not while Automan on a computer holds the phone. An answer
    /// takes words only.
    func canSend(text: String, _ x: Attachments, computer: Bool) -> Bool {
        let words = !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
        if answers { return words }
        guard x.loading == 0 else { return false }
        return (words || !x.isEmpty) && !(self == .start && computer)
    }
}
