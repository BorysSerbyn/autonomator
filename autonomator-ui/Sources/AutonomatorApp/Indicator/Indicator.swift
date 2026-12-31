import AppKit
import AutonomatorUICore
import QuartzCore

extension RunStatus.Light {
    var colour: NSColor {
        switch self {
        case .green: .systemGreen
        case .yellow: .systemYellow
        case .red: .systemRed
        case .grey: .systemGray
        }
    }
}

@MainActor
final class Indicator: NSObject, NSMenuDelegate {
    private let statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
    private let dotView = NSImageView()
    private let updates: Updates
    private let quit: () -> Void
    private let openSettings: () -> Void
    private let openAutomations: () -> Void
    private let openNotifications: () -> Void
    private let open: (Target) -> Void
    private let pages: () -> [Components.Schemas.Page]
    private var status: RunStatus?
    private var rows: [HookView]?

    private static let iconSize = NSSize(width: 18, height: 18)
    private static let pulseKey = "pulse"

    init(
        updates: Updates, quit: @escaping () -> Void, openSettings: @escaping () -> Void,
        openAutomations: @escaping () -> Void,
        openNotifications: @escaping () -> Void,
        open: @escaping (Target) -> Void,
        pages: @escaping () -> [Components.Schemas.Page]
    ) {
        self.openNotifications = openNotifications
        self.open = open
        self.pages = pages
        self.updates = updates
        self.quit = quit
        self.openSettings = openSettings
        self.openAutomations = openAutomations
        super.init()
        statusItem.autosaveName = "indicator"
        statusItem.isVisible = true  // macOS keeps under that name that quitting hid it
        configureIcon()
        let menu = NSMenu()
        menu.delegate = self
        menu.minimumWidth = MenuTextView.menuWidth
        statusItem.menu = menu
    }

    func show(_ status: RunStatus?, _ rows: [HookView]?) {
        self.status = status
        self.rows = rows
        setLight(RunStatus.light(for: status))
        setPulsing(RunStatus.pulsing(for: status))
    }

    func menuNeedsUpdate(_ menu: NSMenu) {
        guard menu === statusItem.menu else { return }
        menu.removeAllItems()
        menu.addItem(textItem(MenuTextView(text: "\(AppInfo.name) \(AppInfo.version)", lines: 1, dimmed: true)))
        for item in statusItems() { menu.addItem(item) }
        menu.addItem(.separator())
        menu.addItem(updates.makeMenuItem())
        menu.addItem(.separator())
        for page in pages() where page.menu == true { menu.addItem(pageItem(page)) }
        menu.addItem(automationsItem())
        let notifications = NSMenuItem(
            title: Destination.notifications.title(), action: #selector(notificationsChosen),
            keyEquivalent: "")
        notifications.target = self
        menu.addItem(notifications)
        let settings = NSMenuItem(title: "Settings", action: #selector(settingsChosen), keyEquivalent: ",")
        settings.target = self
        menu.addItem(settings)
        menu.addItem(.separator())
        let quit = NSMenuItem(title: "Quit", action: #selector(quitChosen), keyEquivalent: "q")
        quit.target = self
        menu.addItem(quit)
    }

    private func pageItem(_ page: Components.Schemas.Page) -> NSMenuItem {
        let item = NSMenuItem(title: page.title, action: #selector(targetChosen(_:)), keyEquivalent: "")
        item.target = self
        item.representedObject = Target.show(.page(page.id))
        return item
    }

    @objc private func settingsChosen() { openSettings() }

    @objc private func notificationsChosen() { openNotifications() }

    @objc private func quitChosen() { quit() }

    func hide() { statusItem.isVisible = false }

    private func automationsItem() -> NSMenuItem {
        let title = Destination.automations.title()
        let submenu = NSMenu(title: title)
        submenu.minimumWidth = MenuTextView.menuWidth
        submenu.delegate = self
        submenu.addItem(automationsPageItem("All \(title)…"))
        submenu.addItem(.separator())
        let listed = MenuRow.list(rows ?? [])
        if listed.rows.isEmpty {
            let none = rows == nil ? "Not responding" : "No automations"
            submenu.addItem(textItem(MenuTextView(text: none, lines: 1, dimmed: true)))
        }
        for row in listed.rows { submenu.addItem(automationItem(row)) }
        if listed.more > 0 {
            submenu.addItem(.separator())
            submenu.addItem(automationsPageItem("And \(listed.more) more…"))
        }
        return automationsPageItem(title, submenu: submenu)
    }

    private func automationsPageItem(_ title: String, submenu: NSMenu? = nil) -> NSMenuItem {
        let item = NSMenuItem(title: title, action: nil, keyEquivalent: "")
        item.submenu = submenu
        item.action = #selector(automationsChosen)
        item.target = self
        return item
    }

    private func automationItem(_ row: MenuRow) -> NSMenuItem {
        let item = NSMenuItem(title: row.name, action: #selector(targetChosen(_:)), keyEquivalent: "")
        item.target = self
        item.representedObject = row.target
        item.view = RoutineMenuView(
            name: row.name, summary: row.summary, health: row.health, running: row.running
        ) { [weak self] in self?.open(row.target) }
        return item
    }

    @objc private func automationsChosen() { openAutomations() }

    @objc private func targetChosen(_ item: NSMenuItem) {
        if let target = item.representedObject as? Target { open(target) }
    }

    func menu(_ menu: NSMenu, willHighlight item: NSMenuItem?) {
        for row in menu.items { row.view?.needsDisplay = true }
    }

    private func statusItems() -> [NSMenuItem] {
        guard RunStatus.responding(status), let status else {
            return [NSMenuItem(title: "Not responding", action: nil, keyEquivalent: "")]
        }
        let reaching = status.reaching
        if !reaching.isEmpty { return reaching.map(reasonItem) }
        return [NSMenuItem(title: status.head?.summary ?? "", action: nil, keyEquivalent: "")]
    }

    private func reasonItem(_ reason: RunStatusReason) -> NSMenuItem {
        let target = reason.target
        return textItem(
            MenuTextView(
                text: reason.text, detail: reason.fix, lines: 2, dimmed: false, dot: reason.dot.colour,
                onClick: { [weak self] in self?.open(target) }))
    }

    private func textItem(_ view: MenuTextView) -> NSMenuItem { view.menuItem() }

    private func configureIcon() {
        guard let button = statusItem.button else { return }
        let glyph = Self.loadSVG("glyph")
        glyph?.isTemplate = true
        button.image = glyph
        button.imageScaling = .scaleNone
        button.setAccessibilityLabel("\(AppInfo.name) status")

        dotView.image = Self.loadSVG("dot") ?? Self.fallbackDot()
        dotView.imageScaling = .scaleNone
        dotView.translatesAutoresizingMaskIntoConstraints = false
        button.addSubview(dotView)
        NSLayoutConstraint.activate([
            dotView.centerXAnchor.constraint(equalTo: button.centerXAnchor),
            dotView.centerYAnchor.constraint(equalTo: button.centerYAnchor),
            dotView.widthAnchor.constraint(equalToConstant: Self.iconSize.width),
            dotView.heightAnchor.constraint(equalToConstant: Self.iconSize.height),
        ])
    }

    private func setLight(_ light: RunStatus.Light) {
        dotView.contentTintColor = light.colour
    }

    private func setPulsing(_ on: Bool) {
        dotView.wantsLayer = true
        guard let layer = dotView.layer else { return }
        let active = layer.animation(forKey: Self.pulseKey) != nil
        if on, !active {
            layer.add(Pulse.animation(), forKey: Self.pulseKey)
        } else if !on, active {
            layer.removeAnimation(forKey: Self.pulseKey)
        }
    }

    private static func loadSVG(_ name: String) -> NSImage? {
        guard let url = Bundle.main.url(forResource: name, withExtension: "svg"),
            let image = NSImage(contentsOf: url)
        else { return nil }
        image.size = iconSize
        image.isTemplate = true
        return image
    }

    private static func fallbackDot() -> NSImage? {
        NSImage(systemSymbolName: "circle.fill", accessibilityDescription: nil)
    }
}
