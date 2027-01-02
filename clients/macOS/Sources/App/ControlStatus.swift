import Foundation
#if LOFT_CONTROL
import WidgetKit
#endif

enum ControlStatus {
    private static let key = "LoftControlEnabled"
    static var available: Bool {
        #if LOFT_CONTROL
        if #available(macOS 26, *) {
            return Bundle.main.builtInPlugInsURL.map {
                FileManager.default.fileExists(atPath: $0.appendingPathComponent("LoftControl.appex").path)
            } ?? false
        }
        #endif
        return false
    }

    static var enabled: Bool {
        get { UserDefaults.standard.bool(forKey: key) }
        set {
            UserDefaults.standard.set(newValue, forKey: key)
            if !newValue { publish(.disabled) }
        }
    }

    private static var last: LoftStatus?
    private static var retryAt: Date?
    static var needsRetry: Bool {
        guard let date = retryAt, date <= Date() else { return false }
        retryAt = nil
        if !enabled { publish(.disabled); return false }
        return true
    }
    static func publish(_ value: LoftStatus) {
        #if LOFT_CONTROL
        guard #available(macOS 26, *), last != value, available,
              value == .disabled || enabled, let id = Bundle.main.bundleIdentifier else { return }
        let container = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/Containers/\(id).LoftControl/Data")
        // The system creates the sandbox on first registration. Don't create a fake container.
        last = nil
        retryAt = Date().addingTimeInterval(15)
        if FileManager.default.fileExists(atPath: container.path) {
            do {
                let cache = container.appendingPathComponent("Library/Caches")
                try FileManager.default.createDirectory(at: cache, withIntermediateDirectories: true)
                let file = cache.appendingPathComponent("LoftStatus.json")
                let data = try JSONEncoder().encode(LoftSnapshot(pid: getpid(), status: value))
                try data.write(to: file, options: .atomic)
                last = value
                retryAt = nil
            } catch {
                NSLog("Loft Control: %@", error.localizedDescription)
            }
        }
        ControlCenter.shared.reloadControls(ofKind: LoftSnapshot.kind)
        #endif
    }
}
