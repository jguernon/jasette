import Foundation

/// Client-side projection only. The paired server owns deadlines, flags and deletions.
struct AutoCleanState: Equatable {
    let supported: Bool
    let minutes: Int
    let keepFlagged: Bool
    let flags: Set<String>
    let last: Int64
    let next: Int64
    let busy: Bool
    let error: String
    let removed: Set<String>

    static let intervals = [0, 5, 15, 30, 60, 360, 720, 1440, 2880, 10080, 43200]

    init(_ event: [String: Any], prefix: String) {
        func ids(_ field: String) -> Set<String> {
            Set(event.chaines(field).filter { !$0.isEmpty }.map { $0.hasPrefix(prefix) ? $0 : prefix + $0 })
        }
        supported = event.booleen("supported")
        minutes = Int(event.entier("minutes"))
        keepFlagged = (event["keep_flagged"] as? Bool) ?? true
        flags = ids("flags")
        last = event.entier("last")
        next = event.entier("next")
        busy = event.booleen("busy")
        error = event.chaine("error")
        removed = ids("removed")
    }

    func minutesLeft(at date: Date) -> Int {
        max(0, Int(ceil((Double(next) / 1000 - date.timeIntervalSince1970) / 60)))
    }

    static func formatted(_ timestamp: Int64) -> String {
        let formatter = DateFormatter()
        formatter.locale = Locale(identifier: "en_US_POSIX")
        formatter.dateFormat = "dd-MM-yyyy HH:mm"
        return formatter.string(from: Date(timeIntervalSince1970: Double(timestamp) / 1000))
    }

    static func interval(_ minutes: Int, english: Bool) -> String {
        if minutes <= 0 { return english ? "Off" : "Désactivé" }
        if minutes == 1440 { return "24 h" }
        if minutes % 1440 == 0 { return "\(minutes / 1440) " + (english ? "days" : "jours") }
        if minutes % 60 == 0 { return "\(minutes / 60) h" }
        if minutes > 60 { return "\(minutes / 60) h \(minutes % 60) min" }
        return "\(minutes) min"
    }
}

extension Depot {
    func requestAutoClean(_ id: String) {
        autoCleanCommand(id, ["action": "get"])
    }

    func setAutoClean(_ id: String, minutes: Int, keep: Bool) {
        guard autoClean[id]?.supported == true, AutoCleanState.intervals.contains(minutes) else { return }
        autoCleanCommand(id, ["action": "set", "minutes": minutes, "keep_flagged": keep])
    }

    func toggleAutoCleanFlag(_ message: Msg) {
        guard let state = autoClean[message.conv], state.supported, !state.busy,
              !message.id.isEmpty, !message.local, message.systeme != "deleted" else { return }
        autoCleanCommand(message.conv, [
            "action": "flag", "id": message.id, "flagged": !state.flags.contains(message.id)
        ])
    }

    private func autoCleanCommand(_ id: String, _ values: [String: Any]) {
        guard autoCleanPending[id] == nil else { return }
        let service = Service.de(id)
        var command = values
        command["cmd"] = "auto_clean"
        command["conv"] = id
        guard sendAutoClean(service, command: service.deprefixer(command)) else {
            autoCleanErrors[id] = "offline"
            return
        }
        autoCleanErrors[id] = nil
        let nonce = UUID()
        autoCleanPending[id] = nonce
        Task { [weak self] in
            try? await Task.sleep(nanoseconds: 10_000_000_000)
            if self?.autoCleanPending[id] == nonce {
                self?.autoCleanPending[id] = nil
                self?.autoCleanErrors[id] = "timeout"
            }
        }
    }
}
