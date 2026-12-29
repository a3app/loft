import AppKit

extension ProfileStore.Startup {
    var key: String {
        switch self {
        case .off: return "startup.off"
        case .always: return "startup.always"
        case .remember: return "startup.remember"
        }
    }

    var title: String { L10n.t(key) }
    var hint: String { L10n.t(key + ".hint") }
    var space: CGFloat { self == .off ? 0 : 19 }

    // Draw in a 14 pt coordinate system, including on pre-SF Symbols macOS.
    func icon(color: NSColor? = nil) -> NSImage? {
        guard self != .off else { return nil }
        let image = NSImage(size: NSSize(width: 14, height: 14), flipped: false) { _ in
            (color ?? .black).setStroke()
            let path = NSBezierPath()
            path.lineWidth = 1.25
            path.lineJoinStyle = .round
            path.lineCapStyle = .round
            if self == .always {
                path.move(to: NSPoint(x: 8.5, y: 13))
                path.line(to: NSPoint(x: 2.5, y: 6))
                path.line(to: NSPoint(x: 6.5, y: 6))
                path.line(to: NSPoint(x: 5.5, y: 1))
                path.line(to: NSPoint(x: 11.5, y: 8))
                path.line(to: NSPoint(x: 7.5, y: 8))
                path.close()
            } else {
                path.appendArc(withCenter: NSPoint(x: 7.3, y: 7), radius: 5.5, startAngle: 205, endAngle: 166)
                path.line(to: NSPoint(x: 1.4, y: 11))
                path.move(to: NSPoint(x: 2, y: 8.3))
                path.line(to: NSPoint(x: 4.6, y: 9))
                path.move(to: NSPoint(x: 7.3, y: 10))
                path.line(to: NSPoint(x: 7.3, y: 7))
                path.line(to: NSPoint(x: 9.4, y: 5.5))
            }
            path.stroke()
            return true
        }
        image.isTemplate = color == nil
        return image
    }

    func decorate(_ item: NSMenuItem) {
        item.image = icon()
        item.toolTip = self == .off ? nil : hint
    }
}

final class StartupBadge: NSImageView {
    private var mode = ProfileStore.Startup.off
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    func place(_ next: ProfileStore.Startup, after name: NSRect) {
        isHidden = next == .off
        if next != mode {
            mode = next
            image = mode.icon(color: Palette.mute)
        }
        toolTip = isHidden ? nil : mode.hint
        frame = NSRect(x: name.maxX + 4, y: name.midY - 7, width: 14, height: 14)
    }
}

extension AppDelegate {
    func startupMenuItem(_ id: String) -> NSMenuItem {
        let root = NSMenuItem(title: L10n.t("startup"), action: nil, keyEquivalent: "")
        let menu = NSMenu()
        for mode in ProfileStore.Startup.allCases {
            let item = NSMenuItem(title: mode.title, action: #selector(chooseStartup(_:)), keyEquivalent: "")
            item.target = self
            item.tag = mode.rawValue
            item.representedObject = id
            item.state = engine.store.startup(id) == mode ? .on : .off
            mode.decorate(item)
            menu.addItem(item)
        }
        root.submenu = menu
        return root
    }

    @objc private func chooseStartup(_ sender: NSMenuItem) {
        guard let id = sender.representedObject as? String,
              let mode = ProfileStore.Startup(rawValue: sender.tag) else { return }
        engine.changeStartup(mode, id: id)
    }
}
