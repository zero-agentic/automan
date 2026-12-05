/// What the message box at the bottom of the task screen does: start a
/// task, send the running one a message, or continue the one that ended
/// (docs/notes/phone-apps-ux.md, "The message box").
enum BoxMode: Equatable {
    case start, send, `continue`

    /// The box's mode for the core's state; nil while it shows none:
    /// before setup, while the phone can't be reached, or while a task
    /// runs on a phone that can't be reached.
    static func of(_ st: CoreState?, paired: Bool, vpnOn: Bool, setUp: Bool) -> BoxMode? {
        guard paired, vpnOn, let st, st.device.ready else { return nil }
        if let a = st.agent {
            if a.running { return .send }
            if setUp && st.computer == nil && a.continuable == true { return .continue }
        }
        return setUp ? .start : nil
    }

    /// Whether the box can send: words or pictures, none still loading;
    /// Continue also with the messages left unread; a start not while
    /// Automan on a computer holds the phone.
    func canSend(text: String, _ x: Attachments, pending: Int, computer: Bool) -> Bool {
        guard x.loading == 0 else { return false }
        let some = !text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || !x.isEmpty
        switch self {
        case .start: return some && !computer
        case .send: return some
        case .continue: return some || pending > 0
        }
    }
}
