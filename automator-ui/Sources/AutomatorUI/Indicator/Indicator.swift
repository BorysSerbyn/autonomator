import AppKit
import AutomatorUICore
import QuartzCore

/// The indicator: the app's glyph in the menu bar with a status dot (pulsing
/// while a routine runs), and its menu: the version, the status in the core's
/// words (while setup isn't done, its reason "Finish Setup (N to do)…",
/// opening Setup); Manage Updates… (saying when an update is available or
/// installing); Routines › (each routine with its status), Hooks › (each
/// hook with its status, while there are any), Notifications (with how many
/// wait to be acknowledged), Settings; Quit.
@MainActor
final class Indicator: NSObject, NSMenuDelegate {
    private let statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
    private let dotView = NSImageView()
    private let updates: Updates
    private let quit: () -> Void
    private let openSettings: () -> Void
    private let openRoutines: () -> Void
    private let openRoutine: (String, String?) -> Void
    private let openHooks: () -> Void
    private let openNotifications: () -> Void
    private let openHook: (String, String?) -> Void
    private let openWatcher: (String) -> Void
    /// A routine's (hook: true, a hook's) window, on resolving its missed occurrences.
    private let openGaps: (String, Bool) -> Void
    private let openSetup: () -> Void
    /// The latest run status, shown as the core wrote it.
    private var status: RunStatus?

    /// Icon frame in points; matches the 18×18 viewBox of the SVG assets.
    private static let iconSize = NSSize(width: 18, height: 18)
    private static let pulseKey = "pulse"

    init(
        updates: Updates, quit: @escaping () -> Void, openSettings: @escaping () -> Void,
        openRoutines: @escaping () -> Void,
        openRoutine: @escaping (String, String?) -> Void,
        openHooks: @escaping () -> Void, openHook: @escaping (String, String?) -> Void,
        openNotifications: @escaping () -> Void,
        openWatcher: @escaping (String) -> Void, openGaps: @escaping (String, Bool) -> Void,
        openSetup: @escaping () -> Void
    ) {
        self.openGaps = openGaps
        self.openSetup = openSetup
        self.openWatcher = openWatcher
        self.openHooks = openHooks
        self.openNotifications = openNotifications
        self.openHook = openHook
        self.updates = updates
        self.quit = quit
        self.openSettings = openSettings
        self.openRoutines = openRoutines
        self.openRoutine = openRoutine
        super.init()
        // Where it sits is the user's (⌘-drag); macOS remembers it under this
        // name, so it stays put across updates and restarts.
        statusItem.autosaveName = "indicator"
        configureIcon()
        let menu = NSMenu()
        menu.delegate = self  // rebuilt each time it opens
        menu.minimumWidth = MenuTextView.menuWidth
        statusItem.menu = menu
    }

    /// Shows a run status (nil: the core's status couldn't be read).
    func show(_ status: RunStatus?) {
        self.status = status
        setLight(RunStatus.light(for: status))
        setPulsing(RunStatus.pulsing(for: status))
    }

    // MARK: Menu

    func menuNeedsUpdate(_ menu: NSMenu) {
        guard menu === statusItem.menu else { return }  // the Routines submenu is built with it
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

    /// Quit stops the scheduler too, then quits (the app's quit).
    @objc private func quitChosen() { quit() }

    /// Takes the icon out of the menu bar (quitting).
    func hide() { statusItem.isVisible = false }

    /// Routines ›: All Routines… (a menu item with a submenu can't be chosen
    /// itself), then every routine with its health and summary as the core
    /// gives them; choosing one opens its window.
    private func routinesItem() -> NSMenuItem {
        let submenu = NSMenu(title: "Routines")
        submenu.minimumWidth = MenuTextView.menuWidth
        submenu.delegate = self  // highlights its routine rows
        let all = NSMenuItem(title: "All Routines…", action: #selector(routinesChosen), keyEquivalent: "")
        all.target = self
        submenu.addItem(all)
        submenu.addItem(.separator())
        if let status, !status.routines.isEmpty {
            for routine in status.routines {
                let item = NSMenuItem(title: routine.name, action: #selector(routineChosen(_:)), keyEquivalent: "")
                item.target = self
                item.representedObject = routine.name
                item.view = RoutineMenuView(name: routine.name, summary: routine.summary, health: routine.health) {
                    [weak self] in self?.openRoutine(routine.name, nil)
                }
                submenu.addItem(item)
            }
        } else {
            let none = status == nil ? "Not responding" : "No routines"
            submenu.addItem(textItem(MenuTextView(text: none, lines: 1, dimmed: true)))
        }
        let item = NSMenuItem(title: "Routines", action: nil, keyEquivalent: "")
        item.submenu = submenu
        return item
    }

    @objc private func routinesChosen() { openRoutines() }

    /// Hooks ›, while run status has hooks: All Hooks…, then every hook with
    /// its health and summary as the core gives them; choosing one opens its
    /// window. Hooks aren't routines: they never show under Routines ›.
    private func hooksItem() -> NSMenuItem? {
        guard let hooks = status?.hooks, !hooks.isEmpty else { return nil }
        let submenu = NSMenu(title: "Hooks")
        submenu.minimumWidth = MenuTextView.menuWidth
        submenu.delegate = self
        let all = NSMenuItem(title: "All Hooks…", action: #selector(hooksChosen), keyEquivalent: "")
        all.target = self
        submenu.addItem(all)
        submenu.addItem(.separator())
        for hook in hooks {
            let item = NSMenuItem(title: hook.name, action: #selector(hookChosen(_:)), keyEquivalent: "")
            item.target = self
            item.representedObject = hook.name
            item.view = RoutineMenuView(name: hook.name, summary: hook.summary, health: hook.health) {
                [weak self] in self?.openHook(hook.name, nil)
            }
            submenu.addItem(item)
        }
        let item = NSMenuItem(title: "Hooks", action: nil, keyEquivalent: "")
        item.submenu = submenu
        return item
    }

    @objc private func hooksChosen() { openHooks() }

    @objc private func hookChosen(_ item: NSMenuItem) {
        if let name = item.representedObject as? String { openHook(name, nil) }
    }

    /// A routine chosen from the keyboard (a click goes through its view).
    @objc private func routineChosen(_ item: NSMenuItem) {
        if let name = item.representedObject as? String { openRoutine(name, nil) }
    }

    /// Routine rows draw their own highlight: redraw them as it moves.
    func menu(_ menu: NSMenu, willHighlight item: NSMenuItem?) {
        for row in menu.items { row.view?.needsDisplay = true }
    }

    /// What the status is, in the core's words: why it's red (each reason
    /// opens what it's about, `RunStatusReason.target`: Notifications for
    /// "Needs acknowledgement"; a routine's or hook's window, on its
    /// run if it names one, else on its Turn On review if it needs one; a
    /// watcher's; one about a routine's or hook's missed occurrences, its
    /// window on resolving them; one about a failed run has a red dot before
    /// it, and one about missed occurrences a yellow one), or its summary.
    private func statusItems() -> [NSMenuItem] {
        guard RunStatus.responding(status), let status else {
            return [NSMenuItem(title: "Not responding", action: nil, keyEquivalent: "")]
        }
        if let reasons = status.reasons, !reasons.isEmpty { return reasons.map(reasonItem) }
        return [NSMenuItem(title: status.summary ?? "", action: nil, keyEquivalent: "")]
    }

    private func reasonItem(_ reason: RunStatusReason) -> NSMenuItem {
        var click: (() -> Void)?
        switch reason.target {
        case .notifications: click = { [weak self] in self?.openNotifications() }
        case .setup: click = { [weak self] in self?.openSetup() }
        case .watcher(let watcher): click = { [weak self] in self?.openWatcher(watcher) }
        case .hook(let hook, let run): click = { [weak self] in self?.openHook(hook, run) }
        case .routine(let routine, let run): click = { [weak self] in self?.openRoutine(routine, run) }
        case .gaps(let name, let hook): click = { [weak self] in self?.openGaps(name, hook) }
        case .remotes: click = { [weak self] in self?.openSettings() }
        case nil: break
        }
        return textItem(
            MenuTextView(
                text: reason.text, detail: reason.detail, lines: 2, dimmed: click == nil,
                dot: reason.dot.map(Self.colour), onClick: click))
    }

    private func textItem(_ view: MenuTextView) -> NSMenuItem { view.menuItem() }

    // MARK: Icon

    /// The glyph is a template image (macOS tints it for light/dark menu bars, and its
    /// knockout ring keeps the dot legible); the dot is a separate, coloured layer on top.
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
        dotView.contentTintColor = Self.colour(light)
    }

    /// A light's colour: the status dot's, and a reason's dot.
    static func colour(_ light: RunStatus.Light) -> NSColor {
        switch light {
        case .green: .systemGreen
        case .yellow: .systemYellow
        case .red: .systemRed
        case .grey: .systemGray
        }
    }

    /// Fades the dot in and out while a routine runs.
    private func setPulsing(_ on: Bool) {
        dotView.wantsLayer = true
        guard let layer = dotView.layer else { return }
        let active = layer.animation(forKey: Self.pulseKey) != nil
        if on, !active {
            let pulse = CABasicAnimation(keyPath: "opacity")
            pulse.fromValue = 1.0
            pulse.toValue = 0.25
            pulse.duration = 0.8
            pulse.autoreverses = true
            pulse.repeatCount = .infinity
            pulse.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
            layer.add(pulse, forKey: Self.pulseKey)
        } else if !on, active {
            layer.removeAnimation(forKey: Self.pulseKey)
        }
    }

    /// Loads an SVG from the app bundle's Resources at icon size, or nil when running
    /// outside the bundle (e.g. `swift run`).
    private static func loadSVG(_ name: String) -> NSImage? {
        guard let url = Bundle.main.url(forResource: name, withExtension: "svg"),
            let image = NSImage(contentsOf: url)
        else { return nil }
        image.size = iconSize
        image.isTemplate = true  // tinted via contentTintColor / the menu bar appearance
        return image
    }

    private static func fallbackDot() -> NSImage? {
        NSImage(systemSymbolName: "circle.fill", accessibilityDescription: nil)
    }
}
