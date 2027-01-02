import AppIntents
import AppKit
import SwiftUI
import WidgetKit

private struct StatusProvider: ControlValueProvider {
    var previewValue: LoftStatus { .connected }

    func currentValue() async throws -> LoftStatus {
        let file = URL(fileURLWithPath: NSHomeDirectory()).appendingPathComponent("Library/Caches/LoftStatus.json")
        guard let data = try? Data(contentsOf: file),
              let snapshot = try? JSONDecoder().decode(LoftSnapshot.self, from: data),
              snapshot.status != .disabled else { return .disabled }
        let host = Bundle.main.bundleIdentifier?.components(separatedBy: ".LoftControl").first
        guard NSRunningApplication(processIdentifier: snapshot.pid)?.bundleIdentifier == host else { return .disconnected }
        return snapshot.status
    }
}

// ControlWidgetButton requires an intent even for an inert status indicator.
struct ReadStatus: AppIntent {
    static var title: LocalizedStringResource = "Loft"
    static var isDiscoverable: Bool { false }
    func perform() async throws -> some IntentResult { .result() }
}

@main
struct LoftControls: WidgetBundle {
    var body: some Widget { LoftControl() }
}

struct LoftControl: ControlWidget {
    var body: some ControlWidgetConfiguration {
        StaticControlConfiguration(kind: LoftSnapshot.kind, provider: StatusProvider()) { status in
            ControlWidgetButton(action: ReadStatus()) {
                Label("Loft", systemImage: status.symbol)
                    .controlWidgetStatus(Text(status.caption))
            } actionLabel: { _ in
                Text(status.caption)
            }
            .disabled(true)
        }
        .displayName("Loft")
        .description("Connection status")
    }
}
