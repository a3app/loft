import Foundation

enum LoftStatus: String, Codable {
    case disabled, disconnected, connecting, connected, error

    var symbol: String {
        switch self {
        case .disabled: return "eye.slash"
        case .disconnected: return "circle"
        case .connecting: return "arrow.triangle.2.circlepath"
        case .connected: return "checkmark.circle.fill"
        case .error: return "exclamationmark.triangle.fill"
        }
    }

    var caption: String {
        let ru = Locale.preferredLanguages.first?.hasPrefix("ru") == true
        switch self {
        case .disabled: return ru ? "Индикация выключена" : "Status disabled"
        case .disconnected: return ru ? "Отключено" : "Disconnected"
        case .connecting: return ru ? "Подключение…" : "Connecting…"
        case .connected: return ru ? "Подключено" : "Connected"
        case .error: return ru ? "Ошибка" : "Error"
        }
    }
}

struct LoftSnapshot: Codable {
    static let kind = "LoftConnectionStatus"
    let pid: Int32
    let status: LoftStatus
}
