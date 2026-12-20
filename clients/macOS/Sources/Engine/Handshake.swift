import Foundation

/// Keep HTTP replies separate from terminal STATUS errors. A later transport
/// may still succeed, so an individual failed dial must not end the handshake.
struct Handshake {
    private(set) var reply = ""
    private var inHTML = false

    static func httpReply(_ line: String) -> String? {
        let lower = line.lowercased()
        let marker: String
        let transport: String
        if lower.contains("get handshake") {
            marker = "status "
            transport = "GET"
        } else if lower.contains("websocket") || lower.contains("wss dial") {
            marker = "but got "
            transport = "WebSocket"
        } else {
            return nil
        }
        guard let range = lower.range(of: marker),
              let token = lower[range.upperBound...].split(whereSeparator: { !$0.isNumber }).first,
              lower[range.upperBound...].hasPrefix(token),
              token.count == 3, let status = Int(token), (200...599).contains(status) else { return nil }
        return "\(transport) HTTP \(status)"
    }

    /// The helper can truncate the response before </html>. Resume on the
    /// next ordinary log line, even when the closing tag never arrived.
    mutating func consume(_ line: String) -> String? {
        let low = line.lowercased()
        if inHTML && low.hasPrefix("<") { return nil }
        inHTML = false
        if let status = Self.httpReply(line) {
            reply = status
            inHTML = true
            if let tag = line.firstIndex(of: "<") {
                return String(line[..<tag]).trimmingCharacters(in: .whitespaces)
            }
        }
        return line
    }

    func failure(error: String, running: Bool, expired: Bool) -> String? {
        if !error.isEmpty { return error }
        if !reply.isEmpty { return reply }
        if !running { return "front" }
        return expired ? "front timeout" : nil
    }
}

/// Only wait() may run off the session queue during an interactive start.
struct PendingHandshake {
    let signal: DispatchSemaphore
    let deadline: DispatchTime
    let finish: (Bool) throws -> Void

    func wait() -> Bool { signal.wait(timeout: deadline) == .timedOut }

    func waitAsync(on queue: DispatchQueue, completion: @escaping (Bool) -> Void) {
        DispatchQueue.global(qos: .userInitiated).async {
            let expired = self.wait()
            queue.async { completion(expired) }
        }
    }
}
