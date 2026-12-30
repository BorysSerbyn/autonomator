import AppKit

@MainActor
final class MenuTextView: NSView {
    static let menuWidth: CGFloat = 240
    private static let inset = NSSize(width: 14, height: 3)
    private static let dotSize: CGFloat = 8

    private let onClick: (() -> Void)?
    private let label: NSTextField
    private let dimmed: Bool

    init(
        text: String, detail: String? = nil, lines: Int, dimmed: Bool = false, dot: NSColor? = nil,
        onClick: (() -> Void)? = nil
    ) {
        self.onClick = onClick
        let font = NSFont.menuFont(ofSize: 0)
        let indent: CGFloat = dot == nil ? 0 : Self.dotSize + 8
        let width = Self.menuWidth - 2 * Self.inset.width - indent
        self.dimmed = dimmed
        let label = NSTextField(wrappingLabelWithString: text)
        label.font = font
        label.textColor = dimmed ? .secondaryLabelColor : .labelColor
        label.maximumNumberOfLines = lines
        label.lineBreakMode = .byTruncatingTail
        label.cell?.truncatesLastVisibleLine = true
        label.preferredMaxLayoutWidth = width
        let lineHeight = NSLayoutManager().defaultLineHeight(for: font)
        let height = min(ceil(label.intrinsicContentSize.height), ceil(lineHeight * CGFloat(lines)))
        label.frame = NSRect(x: Self.inset.width + indent, y: Self.inset.height, width: width, height: height)
        self.label = label
        super.init(frame: NSRect(x: 0, y: 0, width: Self.menuWidth, height: height + 2 * Self.inset.height))
        autoresizingMask = [.width]
        if let dot {
            let view = NSView()
            view.wantsLayer = true
            view.layer?.cornerRadius = Self.dotSize / 2
            view.layer?.backgroundColor = dot.cgColor
            let firstLine = ceil(NSLayoutManager().defaultLineHeight(for: font))
            view.frame = NSRect(
                x: Self.inset.width, y: Self.inset.height + height - (firstLine + Self.dotSize) / 2,
                width: Self.dotSize, height: Self.dotSize)
            addSubview(view)
        }
        addSubview(label)
        toolTip = [text, detail].compactMap { $0 }.joined(separator: "\n\n")
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { fatalError("not used") }

    func menuItem() -> NSMenuItem {
        let item = NSMenuItem()
        item.view = self
        if let onClick {
            let action = MenuAction(onClick)
            item.target = action
            item.action = #selector(MenuAction.invoke)
            item.representedObject = action
        }
        return item
    }

    private var highlighted: Bool { onClick != nil && enclosingMenuItem?.isHighlighted == true }

    override func hitTest(_ point: NSPoint) -> NSView? {
        onClick != nil && frame.contains(point) ? self : super.hitTest(point)
    }

    override func viewWillDraw() {
        super.viewWillDraw()
        label.textColor =
            highlighted ? .selectedMenuItemTextColor : (dimmed ? .secondaryLabelColor : .labelColor)
    }

    override func draw(_ dirtyRect: NSRect) {
        guard highlighted else { return }
        NSColor.selectedContentBackgroundColor.setFill()
        NSBezierPath(roundedRect: bounds.insetBy(dx: 5, dy: 1), xRadius: 4, yRadius: 4).fill()
    }

    override func mouseUp(with event: NSEvent) {
        guard let onClick else { return }
        enclosingMenuItem?.menu?.cancelTracking()
        onClick()
    }
}

@MainActor
final class MenuAction: NSObject {
    private let run: () -> Void

    init(_ run: @escaping () -> Void) { self.run = run }

    @objc func invoke() { run() }
}
