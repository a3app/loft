// Journal window: front and session log lines, copy/export/clear, rotating diag file path.
// The journal is the in-app event log kept by Engine/LoftLog.swift. With the
// diagnostics option on, the same lines also go to a log file on disk.

import AppKit

/// Outlines in a 24 × 24 grid, with the origin at the upper left.
private enum JournalGlyph {
    case copy, export, clear, back, done

    var path: NSBezierPath {
        let p = NSBezierPath()
        p.lineWidth = 1.75
        p.lineJoinStyle = .round
        p.lineCapStyle = .round
        func line(_ points: (CGFloat, CGFloat)...) {
            for (i, xy) in points.enumerated() {
                let v = NSPoint(x: xy.0, y: xy.1)
                if i == 0 { p.move(to: v) } else { p.line(to: v) }
            }
        }
        switch self {
        case .copy:
            p.appendRoundedRect(NSRect(x: 8, y: 8, width: 13, height: 13), xRadius: 2.5, yRadius: 2.5)
            p.move(to: NSPoint(x: 5, y: 16))
            p.curve(to: NSPoint(x: 3, y: 13.5), controlPoint1: NSPoint(x: 4, y: 16), controlPoint2: NSPoint(x: 3, y: 15))
            p.line(to: NSPoint(x: 3, y: 5.5))
            p.curve(to: NSPoint(x: 5.5, y: 3), controlPoint1: NSPoint(x: 3, y: 4), controlPoint2: NSPoint(x: 4, y: 3))
            p.line(to: NSPoint(x: 13.5, y: 3))
            p.curve(to: NSPoint(x: 16, y: 5), controlPoint1: NSPoint(x: 15, y: 3), controlPoint2: NSPoint(x: 16, y: 4))
        case .export:
            line((8, 9.5), (4, 9.5), (4, 21.5), (20, 21.5), (20, 9.5), (16, 9.5))
            line((12, 14), (12, 2.5))
            line((7.5, 7), (12, 2.5), (16.5, 7))
        case .clear:
            line((3, 6), (21, 6))
            line((9, 6), (9, 2.5), (15, 2.5), (15, 6))
            line((5.5, 6), (6.5, 21.5), (17.5, 21.5), (18.5, 6))
            line((10, 10), (10, 17.5))
            line((14, 10), (14, 17.5))
        case .back:
            line((20.5, 12), (3.5, 12))
            line((10.5, 5), (3.5, 12), (10.5, 19))
        case .done:
            line((3.5, 12.5), (9, 18), (20.5, 6))
        }
        return p
    }
}

/// Copy selection, or the whole log when nothing is selected.
final class JournalText: NSTextView {
    /// Copies the selection, or the whole log when the selection is empty.
    override func copy(_ sender: Any?) {
        if selectedRange().length == 0 {
            let s = string
            let pb = NSPasteboard.general
            pb.clearContents()
            pb.setString(s, forType: .string)
            return
        }
        super.copy(sender)
    }

    /// Glyphs for 0..<storage.length. DrawRect still fills holes if this is skipped.
    private func fillGlyphs() {
        guard let lm = layoutManager, let st = textStorage else { return }
        let n = st.length
        if n > 0 {
            lm.ensureLayout(forCharacterRange: NSRange(location: 0, length: n))
        }
    }

    /// Layout before CA display. NSException from hole-fill is caught; Swift cannot.
    override func viewWillDraw() {
        _ = LoftCatch { [unowned self] in self.fillGlyphs() }
        super.viewWillDraw()
    }

    /// NSTextView.drawRect uses okToFillHoles:YES. Inconsistent glyphs →
    /// _replaceElements NSException → AppKit _crashOnException SIGILL.
    override func draw(_ dirtyRect: NSRect) {
        let r = dirtyRect
        _ = LoftCatch { [unowned self] in self.drawBody(r) }
    }

    /// Super draw; called only from LoftCatch so NSException stays in ObjC.
    private func drawBody(_ dirtyRect: NSRect) {
        super.draw(dirtyRect)
    }
}

/// Journal window: front and session log lines, copy/export/clear, rotating diag file path.
final class JournalWindowController: NSWindowController, NSWindowDelegate, NSTextViewDelegate {
    private let titleLab = NSTextField(labelWithString: "")
    private let sub = NSTextField(wrappingLabelWithString: "")
    private let scroll = NSScrollView(frame: .zero)
    private let text = JournalText(frame: .zero)
    private let copyBtn = GhostButton(frame: .zero)
    private let exportBtn = GhostButton(frame: .zero)
    private let clearBtn = GhostButton(frame: .zero)
    private let back = GhostButton(frame: .zero)
    private var copyReset: DispatchWorkItem?
    private var painted = ""
    /// True while reload() mutates NSTextStorage. textViewDidChangeSelection
    /// would otherwise recurse into reload during the replace.
    private var painting = false

    /// Builds the journal window and subscribes to log/state notifications.
    init() {
        let w = makeLoftWindow(size: NSSize(width: 520, height: 480))
        super.init(window: w)
        w.level = .normal
        w.delegate = self
        build()
        w.center()
        NotificationCenter.default.addObserver(self, selector: #selector(reload), name: .loftLog, object: nil)
        reload()
    }

    /// Storyboard path is unused.
    required init?(coder: NSCoder) { fatalError() }

    /// Puts the log view first so copy/select works as soon as the window is key.
    func windowDidBecomeKey(_ notification: Notification) {
        window?.makeFirstResponder(text)
    }

    /// Reloads when a selection is cleared so a held update can land.
    func textViewDidChangeSelection(_ notification: Notification) {
        guard !painting, text.selectedRange().length == 0 else { return }
        let body = LoftLog.shared.dump()
        let shown = body.isEmpty ? L10n.t("journal_empty") : body
        if shown != painted { reload() }
    }

    /// Lays out title, Copy/Export above the log, Clear/Back below.
    private func build() {
        let c = loftBody(window!)
        titleLab.font = Palette.font(20)
        titleLab.textColor = Palette.snow
        titleLab.alignment = .center
        sub.font = Palette.body(12)
        sub.textColor = Palette.mute
        sub.alignment = .center

        // Rounded log area.
        scroll.drawsBackground = true
        scroll.backgroundColor = Palette.field
        scroll.hasVerticalScroller = true
        scroll.hasHorizontalScroller = false
        scroll.autohidesScrollers = true
        scroll.borderType = .noBorder
        scroll.wantsLayer = true
        scroll.layer?.backgroundColor = Palette.field.cgColor
        scroll.layer?.cornerRadius = 12
        scroll.layer?.masksToBounds = true
        scroll.contentView.drawsBackground = true
        scroll.contentView.backgroundColor = Palette.field

        // Read-only, selectable monospace text with no automatic "smart" replacements.
        text.isEditable = false
        text.isSelectable = true
        text.drawsBackground = false
        text.backgroundColor = .clear
        text.textColor = Palette.snow
        text.font = Palette.mono(11)
        text.isRichText = false
        text.isVerticallyResizable = true
        text.isHorizontallyResizable = false
        text.textContainerInset = NSSize(width: 10, height: 10)
        text.textContainer?.widthTracksTextView = true
        text.textContainer?.containerSize = NSSize(width: 460, height: CGFloat.greatestFiniteMagnitude)
        text.isAutomaticQuoteSubstitutionEnabled = false
        text.isAutomaticDashSubstitutionEnabled = false
        text.isAutomaticTextReplacementEnabled = false
        text.enabledTextCheckingTypes = 0
        text.delegate = self
        // Layer-backed NSTextView drawRect fills holes (okToFillHoles) on CA
        // commit. Dist 1.0.46 died SIGILL there during GET hold/reset spam.
        text.wantsLayer = false
        // Holes from a longer previous string survive text.string=; ensureLayout
        // then walks them and NSString _getBlockStart: raises → SIGSEGV (Clear).
        text.layoutManager?.allowsNonContiguousLayout = false
        applyLogStyle()
        scroll.documentView = text

        // Copy · Export above the log; Clear · Back below. Space-between in 520.
        copyBtn.leadingGlyph = JournalGlyph.copy.path
        copyBtn.font = Palette.body(12.5)
        copyBtn.tone = Palette.mute
        copyBtn.alignment = .left
        copyBtn.refusesFirstResponder = true
        copyBtn.target = self
        copyBtn.action = #selector(copyTap)

        exportBtn.leadingGlyph = JournalGlyph.export.path
        exportBtn.font = Palette.body(12.5)
        exportBtn.tone = Palette.mute
        exportBtn.alignment = .left
        exportBtn.refusesFirstResponder = true
        exportBtn.target = self
        exportBtn.action = #selector(exportTap)

        clearBtn.leadingGlyph = JournalGlyph.clear.path
        clearBtn.font = Palette.body(12.5)
        clearBtn.hoverTone = Palette.err.blended(withFraction: 0.3, of: Palette.snow)
        clearBtn.alignment = .left
        clearBtn.refusesFirstResponder = true
        clearBtn.target = self
        clearBtn.action = #selector(clearTap)

        back.leadingGlyph = JournalGlyph.back.path
        back.font = Palette.body(12.5)
        back.tone = Palette.mute
        back.alignment = .left
        back.refusesFirstResponder = true
        back.target = self
        back.action = #selector(backTap)

        for v in [titleLab, sub, scroll, copyBtn, exportBtn, clearBtn, back] as [NSView] {
            c.addSubview(v)
        }
        layout()
    }

    /// Tab stops for time, source, and wrapping message columns.
    private func logStyle() -> NSParagraphStyle {
        let font = Palette.mono(11)
        let gap: CGFloat = 12
        let t0 = Palette.textWidth("00:00:00", font: font) + gap
        let t1 = t0 + Palette.textWidth("front", font: font) + gap
        let p = NSMutableParagraphStyle()
        p.tabStops = [
            NSTextTab(textAlignment: .left, location: t0, options: [:]),
            NSTextTab(textAlignment: .left, location: t1, options: [:])
        ]
        p.firstLineHeadIndent = 0
        p.headIndent = t1
        p.lineBreakMode = .byCharWrapping
        p.lineSpacing = 1
        return p
    }

    /// Applies mono font and column tabs to the text view.
    private func applyLogStyle() {
        let p = logStyle()
        text.defaultParagraphStyle = p
        var attrs = text.typingAttributes
        attrs[.font] = Palette.mono(11)
        attrs[.paragraphStyle] = p
        text.typingAttributes = attrs
    }

    private func rightColumnWidth() -> CGFloat {
        let font = Palette.body(12.5)
        return 24 + max(loftInkSize(L10n.t("export"), font: font).width,
                        loftInkSize(L10n.t("back"), font: font).width)
    }

    /// Positions title, Copy/Export, scroll, Clear/Back; resizes the window.
    private func layout() {
        let w: CGFloat = 520
        let bodyH: CGFloat = 452
        let btnH: CGFloat = 22
        let bottom: CGFloat = 18
        let gap: CGFloat = 14
        titleLab.frame = NSRect(x: 20, y: 8, width: w - 40, height: 26)
        sub.frame = NSRect(x: 28, y: 36, width: w - 56, height: 32)
        let topY: CGFloat = 76
        let botY = bodyH - bottom - btnH
        let scrollY = topY + btnH + gap
        let scrollH = botY - gap - scrollY
        scroll.frame = NSRect(x: 20, y: scrollY, width: w - 40, height: scrollH)
        let inner = w - 40 - 20
        text.frame = NSRect(x: 0, y: 0, width: inner, height: scrollH)
        text.textContainer?.containerSize = NSSize(width: inner, height: CGFloat.greatestFiniteMagnitude)
        let btnW: CGFloat = 144
        // The two right-hand glyphs start in the same column in every language.
        let rightW = rightColumnWidth()
        let rightX = w - 20 - rightW
        copyBtn.frame = NSRect(x: 20, y: topY, width: btnW, height: btnH)
        exportBtn.frame = NSRect(x: rightX, y: topY, width: rightW, height: btnH)
        clearBtn.frame = NSRect(x: 20, y: botY, width: btnW, height: btnH)
        back.frame = NSRect(x: rightX, y: botY, width: rightW, height: btnH)
        if let win = window {
            loftResize(win, bodyHeight: bodyH)
        }
    }

    /// Refreshes captions and the log body; skips redraw while the user has a selection.
    @objc func reload() {
        titleLab.stringValue = L10n.t("journal")
        if LoftLog.shared.diag {
            sub.stringValue = L10n.t("journal_diag") + "\n" + LoftLog.shared.fileURL.path
        } else {
            sub.stringValue = L10n.t("journal_d")
        }
        // Log lines also trigger reload. Avoid changing button cells mid-click.
        let copyTitle = L10n.t(copyReset == nil ? "copy" : "journal_copied")
        if copyBtn.title != copyTitle { copyBtn.title = copyTitle }
        if exportBtn.title != L10n.t("export") || back.title != L10n.t("back") {
            exportBtn.title = L10n.t("export")
            back.title = L10n.t("back")
            layout()
        }
        if clearBtn.title != L10n.t("clear_log") { clearBtn.title = L10n.t("clear_log") }
        // Skip the redraw when hidden, unchanged, or while the user has a selection
        // (replacing the text would lose it).
        guard window?.isVisible == true else { return }
        let body = LoftLog.shared.dump()
        let shown = body.isEmpty ? L10n.t("journal_empty") : body
        if shown == painted { return }
        if text.selectedRange().length > 0 { return }
        guard !painting else { return }
        guard let storage = text.textStorage else { return }
        painting = true
        defer { painting = false }
        let old = painted
        painted = shown
        applyLogStyle()
        let inner = scroll.bounds.width > 1 ? scroll.bounds.width : 480
        let width = max(40, inner - 20)
        text.textContainer?.containerSize = NSSize(width: width, height: CGFloat.greatestFiniteMagnitude)
        let empty = L10n.t("journal_empty")
        let style = logStyle()
        let font = Palette.mono(11)
        let color: NSColor = body.isEmpty ? Palette.mute : Palette.snow
        let attrs: [NSAttributedString.Key: Any] = [
            .font: font,
            .foregroundColor: color,
            .paragraphStyle: style,
        ]
        // New lines only appended: add just the tail. Anything else: replace all
        // in one processEditing so leftover glyph holes are dropped.
        let mutated = LoftCatch {
            storage.beginEditing()
            if shown.hasPrefix(old), !old.isEmpty, old != empty, !body.isEmpty {
                let extra = String(shown.dropFirst(old.count))
                if !extra.isEmpty {
                    storage.append(NSAttributedString(string: extra, attributes: attrs))
                }
            } else {
                storage.setAttributedString(NSAttributedString(string: shown, attributes: attrs))
            }
            storage.endEditing()
        }
        if !mutated {
            painted = old
            return
        }
        text.defaultParagraphStyle = style
        text.font = font
        text.textColor = color
        fitLog(inner)
        if !body.isEmpty {
            let n = storage.length
            text.scrollRangeToVisible(NSRange(location: max(0, n - 1), length: 0))
        }
    }

    /// Sizes the text view from glyphs of the live character range.
    /// ensureLayout(for: container) fills holes past storage.length after a
    /// long→short replace (Clear); NSString _getBlockStart: raises, Swift
    /// does not catch NSException, loft dies SIGSEGV on the main thread.
    private func fitLog(_ inner: CGFloat) {
        guard let storage = text.textStorage, let lm = text.layoutManager, let tc = text.textContainer else { return }
        let n = storage.length
        if n > 0 {
            var used = NSRect.zero
            let laid = LoftCatch {
                lm.ensureLayout(forCharacterRange: NSRange(location: 0, length: n))
                used = lm.usedRect(for: tc)
            }
            let h = laid ? max(scroll.bounds.height, used.height + 24) : max(scroll.bounds.height, 1)
            text.frame = NSRect(x: 0, y: 0, width: inner, height: h)
        } else {
            text.frame = NSRect(x: 0, y: 0, width: inner, height: max(scroll.bounds.height, 1))
        }
    }

    /// Window copy action: dumps the journal to the pasteboard.
    @objc func copy(_ sender: Any?) { copyTap() }

    /// Copies the journal (or the empty placeholder) to the pasteboard.
    @objc private func copyTap() {
        let s = LoftLog.shared.dump()
        let pb = NSPasteboard.general
        pb.clearContents()
        guard pb.setString(s.isEmpty ? L10n.t("journal_empty") : s, forType: .string) else { return }
        copyReset?.cancel()
        copyBtn.leadingGlyph = JournalGlyph.done.path
        copyBtn.title = L10n.t("journal_copied")
        copyBtn.tone = Palette.lamp
        let reset = DispatchWorkItem { [weak self] in
            self?.copyReset = nil
            self?.copyBtn.leadingGlyph = JournalGlyph.copy.path
            self?.copyBtn.title = L10n.t("copy")
            self?.copyBtn.tone = Palette.mute
        }
        copyReset = reset
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.5, execute: reset)
    }

    /// NSSavePanel of dump() as UTF-8 .txt. LoftLog.redact already ran on each line.
    @objc private func exportTap() {
        let p = NSSavePanel()
        p.allowedFileTypes = ["txt"]
        p.canCreateDirectories = true
        p.isExtensionHidden = false
        p.nameFieldStringValue = "loft-journal.txt"
        let go: (NSApplication.ModalResponse) -> Void = { r in
            guard r == .OK, let u = p.url else { return }
            var s = LoftLog.shared.dump()
            if !s.isEmpty, !s.hasSuffix("\n") { s.append("\n") }
            try? s.write(to: u, atomically: true, encoding: .utf8)
        }
        if let w = window {
            p.beginSheetModal(for: w, completionHandler: go)
        } else {
            p.begin(completionHandler: go)
        }
    }

    /// Clears the in-memory journal and the diag file if diag is on.
    @objc private func clearTap() { LoftLog.shared.clear() }
    /// Closes the journal window.
    @objc private func backTap() { window?.close() }
}
