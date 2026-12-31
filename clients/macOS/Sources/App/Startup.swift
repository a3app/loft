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
    static let iconSize: CGFloat = 16
    var showsBadge: Bool { self != .off }
    var badgeSpace: CGFloat { showsBadge ? Self.iconSize + 5 : 0 }

    // Shared 24-unit artwork, with the origin at the upper left.
    func icon(color: NSColor? = nil) -> NSImage {
        let side = Self.iconSize
        let image = NSImage(size: NSSize(width: side, height: side), flipped: false) { _ in
            func point(_ x: CGFloat, _ y: CGFloat) -> NSPoint {
                NSPoint(x: x * side / 24, y: (24 - y) * side / 24)
            }
            (color ?? .black).setStroke()
            let path = NSBezierPath()
            path.lineWidth = 1.75 * side / 24
            path.lineJoinStyle = .round
            path.lineCapStyle = .round
            switch self {
            case .off:
                // Leave a clear channel on either side of the slash at 16 pt.
                path.move(to: point(10.5, 6.4))
                path.line(to: point(14.4, 2))
                path.line(to: point(13.1, 9))
                path.move(to: point(15.2, 11))
                path.line(to: point(19.3, 11))
                path.line(to: point(17.5, 13))
                path.move(to: point(13.5, 17.5))
                path.line(to: point(9.5, 22))
                path.line(to: point(10.8, 15))
                path.move(to: point(8.8, 13))
                path.line(to: point(4.7, 13))
                path.line(to: point(6.6, 10.8))
                path.move(to: point(3, 3))
                path.line(to: point(21, 21))
            case .always, .remember:
                let offset: CGFloat = self == .remember ? -2.9 : 0
                path.move(to: point(14.4 + offset, 2))
                path.line(to: point(4.7 + offset, 13))
                path.line(to: point(11.1 + offset, 13))
                path.line(to: point(9.5 + offset, 22))
                path.line(to: point(19.3 + offset, 11))
                path.line(to: point(12.8 + offset, 11))
                path.close()
                if self == .remember {
                    // Draw the A without relying on the system font or locale.
                    path.move(to: point(14.2, 21.3))
                    path.line(to: point(18, 12.5))
                    path.line(to: point(21.8, 21.3))
                    path.move(to: point(15.5, 18.5))
                    path.line(to: point(20.5, 18.5))
                }
            }
            path.stroke()
            return true
        }
        image.cacheMode = .never
        image.isTemplate = color == nil
        return image
    }

    func decorate(_ item: NSMenuItem) {
        item.image = icon()
        item.toolTip = hint
    }
}

extension NSTextField {
    /// In a flipped parent the top inset stays fixed even for taller fields.
    var loftCapCenterY: CGFloat {
        guard let font = font else { return frame.midY }
        return frame.minY + firstBaselineOffsetFromTop - font.capHeight / 2
    }
}

final class StartupBadge: NSView {
    private var icon: NSImage?

    override func draw(_ dirtyRect: NSRect) {
        icon?.draw(in: bounds, from: .zero, operation: .sourceOver, fraction: 1, respectFlipped: true, hints: nil)
    }

    private var mode: ProfileStore.Startup?
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    func place(_ next: ProfileStore.Startup?, after name: NSTextField, centerY: CGFloat? = nil) {
        guard let next = next, next.showsBadge else {
            isHidden = true
            toolTip = nil
            return
        }
        isHidden = false
        toolTip = next.hint
        if next != mode {
            mode = next
            icon = next.icon(color: Palette.mute)
            needsDisplay = true
        }
        let side = ProfileStore.Startup.iconSize
        let scale = name.window?.backingScaleFactor ?? NSScreen.main?.backingScaleFactor ?? 1
        let center = ((centerY ?? name.loftCapCenterY) * scale).rounded() / scale
        frame = NSRect(x: name.frame.maxX + 4, y: center - side / 2, width: side, height: side)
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
