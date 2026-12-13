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
    private let openRoutines: () -> Void
    private let openHooks: () -> Void
    private let openNotifications: () -> Void
    private let open: (Target) -> Void
    private var status: RunStatus?
    var remote: [HookView] = []

    private static let iconSize = NSSize(width: 18, height: 18)
    private static let pulseKey = "pulse"

    init(
        updates: Updates, quit: @escaping () -> Void, openSettings: @escaping () -> Void,
        openRoutines: @escaping () -> Void, openHooks: @escaping () -> Void,
        openNotifications: @escaping () -> Void,
        open: @escaping (Target) -> Void
    ) {
        self.openNotifications = openNotifications
        self.openHooks = openHooks
        self.open = open
        self.updates = updates
        self.quit = quit
        self.openSettings = openSettings
        self.openRoutines = openRoutines
        super.init()
        statusItem.autosaveName = "indicator"
        configureIcon()
        let menu = NSMenu()
        menu.delegate = self
        menu.minimumWidth = MenuTextView.menuWidth
        statusItem.menu = menu
    }

    func show(_ status: RunStatus?) {
        self.status = status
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
        menu.addItem(routinesItem())
        if let hooks = hooksItem() { menu.addItem(hooks) }
        let notifications = NSMenuItem(
            title: SidebarSection.notifications.menuTitle(for: status), action: #selector(notificationsChosen),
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

    @objc private func settingsChosen() { openSettings() }

    @objc private func notificationsChosen() { openNotifications() }

    @objc private func quitChosen() { quit() }

    func hide() { statusItem.isVisible = false }

    private func routinesItem() -> NSMenuItem {
        let submenu = rowsMenu("Routines", all: #selector(routinesChosen))
        let rows = MenuRow.list(
            mine: status?.entries(in: .routines) ?? [], theirs: remote.filter { $0.shownIn == .routines })
        if rows.rows.isEmpty {
            let none = status == nil ? "Not responding" : "No routines"
            submenu.addItem(textItem(MenuTextView(text: none, lines: 1, dimmed: true)))
        }
        addRows(rows, to: submenu, action: #selector(routineChosen(_:)), all: #selector(routinesChosen)) {
            [weak self] in self?.open(.show(.routine($0)))
        }
        return item(submenu)
    }

    @objc private func routinesChosen() { openRoutines() }

    private func hooksItem() -> NSMenuItem? {
        let rows = MenuRow.list(
            mine: status?.entries(in: .hooks) ?? [], theirs: remote.filter { $0.shownIn == .hooks })
        guard !rows.rows.isEmpty else { return nil }
        let submenu = rowsMenu("Hooks", all: #selector(hooksChosen))
        addRows(rows, to: submenu, action: #selector(hookChosen(_:)), all: #selector(hooksChosen)) {
            [weak self] in self?.open(.show(.hook($0)))
        }
        return item(submenu)
    }

    @objc private func hooksChosen() { openHooks() }

    @objc private func hookChosen(_ item: NSMenuItem) {
        if let name = item.representedObject as? String { open(.show(.hook(name))) }
    }

    @objc private func routineChosen(_ item: NSMenuItem) {
        if let name = item.representedObject as? String { open(.show(.routine(name))) }
    }

    private func rowsMenu(_ title: String, all action: Selector) -> NSMenu {
        let submenu = NSMenu(title: title)
        submenu.minimumWidth = MenuTextView.menuWidth
        submenu.delegate = self
        let all = NSMenuItem(title: "All \(title)…", action: action, keyEquivalent: "")
        all.target = self
        submenu.addItem(all)
        submenu.addItem(.separator())
        return submenu
    }

    private func addRows(
        _ rows: (rows: [MenuRow?], more: Int), to menu: NSMenu, action: Selector, all: Selector,
        open: @escaping (String) -> Void
    ) {
        for row in rows.rows {
            guard let row else {
                menu.addItem(.separator())
                continue
            }
            let item = NSMenuItem(title: row.name, action: action, keyEquivalent: "")
            item.target = self
            item.representedObject = row.name
            item.view = RoutineMenuView(
                name: row.name, summary: row.summary, health: row.health, running: row.running
            ) { open(row.name) }
            menu.addItem(item)
        }
        guard rows.more > 0 else { return }
        menu.addItem(.separator())
        let more = NSMenuItem(title: "And \(rows.more) more…", action: all, keyEquivalent: "")
        more.target = self
        menu.addItem(more)
    }

    private func item(_ submenu: NSMenu) -> NSMenuItem {
        let item = NSMenuItem(title: submenu.title, action: nil, keyEquivalent: "")
        item.submenu = submenu
        return item
    }

    func menu(_ menu: NSMenu, willHighlight item: NSMenuItem?) {
        for row in menu.items { row.view?.needsDisplay = true }
    }

    private func statusItems() -> [NSMenuItem] {
        guard RunStatus.responding(status), let status else {
            return [NSMenuItem(title: "Not responding", action: nil, keyEquivalent: "")]
        }
        if let reasons = status.reasons, !reasons.isEmpty { return reasons.map(reasonItem) }
        return [NSMenuItem(title: status.summary ?? "", action: nil, keyEquivalent: "")]
    }

    private func reasonItem(_ reason: RunStatusReason) -> NSMenuItem {
        let target = reason.target
        return textItem(
            MenuTextView(
                text: reason.text, detail: reason.detail, lines: 2, dimmed: false, dot: reason.dot.colour,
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
