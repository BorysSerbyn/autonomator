import AppKit
import AutonomatorUICore
import SwiftUI

@MainActor
final class MainWindow: NSObject, NSWindowDelegate, ObservableObject {
    private let cli: CLI
    let updates: Updates
    private let changed: () -> Void
    private var window: NSWindow?
    private var mouseMonitor: Any?

    @Published private(set) var nav = NavigationState()
    @Published private(set) var status: RunStatus?

    private var routinesModel: RoutinesModel?
    private var hooksModel: HooksModel?
    private var notificationsModel: NotificationsModel?
    private var setupModel: SetupViewModel?
    private var settingsModel: SettingsModel?
    private var templateUpdatesModel: TemplateUpdates?
    private var settingsOpenGroups: Set<String>?
    private var routineModels: [String: RoutineModel] = [:]
    private var hookModels: [String: HookModel] = [:]
    private var watcherModels: [String: WatcherModel] = [:]

    init(cli: CLI, updates: Updates, changed: @escaping () -> Void) {
        self.cli = cli
        self.updates = updates
        self.changed = changed
    }

    func show(_ destination: Destination, run: String? = nil, review: Bool = false, gaps: Bool = false) {
        let opening = window == nil
        makeWindow()
        go(to: destination, run: run, review: review, gaps: gaps) {
            if opening { $0 = NavigationState(showing: destination) } else { $0.show(destination) }
        }
        bringToFront(window)
    }

    func offerTemplateUpdates() {
        Task {
            guard case .success(let updates) = await cli.background({ $0.outdatedTemplates() }), !updates.isEmpty
            else { return }
            show(.templateUpdates)
        }
    }

    private func closeTemplateUpdates() {
        var next = nav
        next.removed(.templateUpdates)
        apply(next)
    }

    func push(_ destination: Destination, run: String? = nil, review: Bool = false) {
        go(to: destination, run: run, review: review) { $0.push(destination) }
    }

    func select(_ section: SidebarSection) {
        guard section != nav.section || !nav.path.isEmpty else { return }
        go(to: section.root) { $0.select(section) }
    }

    func back() {
        var next = nav
        next.back()
        apply(next)
    }

    func forward() {
        var next = nav
        next.forward()
        apply(next)
    }

    private func go(
        to destination: Destination, run: String? = nil, review: Bool = false, gaps: Bool = false,
        _ change: (inout NavigationState) -> Void
    ) {
        var next = nav
        change(&next)
        apply(next, except: destination)
        load(destination, run: run, review: review, gaps: gaps)
    }

    private func apply(_ next: NavigationState, except: Destination? = nil) {
        for destination in next.open {
            let made = makeModel(destination)
            if destination != except && (made || destination == next.shown) {
                load(destination, run: nil, review: false)
            }
        }
        let open = Set(next.open)
        if !open.contains(.routines) { routinesModel = nil }
        if !open.contains(.hooks) { hooksModel = nil }
        if !open.contains(.notifications) { notificationsModel = nil }
        if !open.contains(.setup) { setupModel = nil }
        if !open.contains(.templateUpdates) { templateUpdatesModel = nil }
        if !open.contains(.settings), let model = settingsModel {
            settingsOpenGroups = model.expanded
            settingsModel = nil
        }
        routineModels = routineModels.filter { open.contains(.routine($0.key)) }
        hookModels = hookModels.filter { open.contains(.hook($0.key)) }
        watcherModels = watcherModels.filter { open.contains(.watcher($0.key)) }
        nav = next
        window?.subtitle = nav.shown.isRoot ? "" : nav.shown.title
    }

    private func makeModel(_ destination: Destination) -> Bool {
        switch destination {
        case .routines:
            guard routinesModel == nil else { return false }
            routinesModel = RoutinesModel(cli: cli, status: status)
        case .hooks:
            guard hooksModel == nil else { return false }
            hooksModel = HooksModel(cli: cli, status: status)
        case .notifications:
            guard notificationsModel == nil else { return false }
            notificationsModel = NotificationsModel(cli: cli)
        case .setup:
            guard setupModel == nil else { return false }
            let model = SetupViewModel(
                cli: cli, openRoutine: { [weak self] in self?.push(.routine($0)) }, changed: changed)
            frontOnGrant(model.granter)
            setupModel = model
        case .settings:
            guard settingsModel == nil else { return false }
            settingsModel = SettingsModel(cli: cli, openGroups: settingsOpenGroups)
        case .updates:
            return false
        case .templateUpdates:
            guard templateUpdatesModel == nil else { return false }
            templateUpdatesModel = TemplateUpdates(cli: cli)
        case .routine(let name):
            guard routineModels[name] == nil else { return false }
            let model = RoutineModel(name: name, cli: cli, status: status)
            model.onDeleted = { [weak self] in self?.deleted(.routine(name)) }
            frontOnGrant(model.granter, model.turnOn.granter)
            routineModels[name] = model
        case .hook(let name):
            guard hookModels[name] == nil else { return false }
            let model = HookModel(name: name, cli: cli, status: status)
            model.onDeleted = { [weak self] in self?.deleted(.hook(name)) }
            frontOnGrant(model.granter, model.turnOn.granter)
            hookModels[name] = model
        case .watcher(let name):
            guard watcherModels[name] == nil else { return false }
            let model = WatcherModel(name: name, cli: cli, status: status)
            model.onDeleted = { [weak self] in self?.deleted(.watcher(name)) }
            frontOnGrant(model.granter)
            watcherModels[name] = model
        }
        return true
    }

    private func load(_ destination: Destination, run: String?, review: Bool, gaps: Bool = false) {
        switch destination {
        case .routines: routinesModel?.load()
        case .hooks: hooksModel?.load()
        case .notifications:
            if let model = notificationsModel { Task { await model.update(status) } }
        case .setup: setupModel?.load()
        case .settings: settingsModel?.load()
        case .updates: updates.opened()
        case .templateUpdates:
            if let model = templateUpdatesModel { Task { await model.load() } }
        case .routine(let name):
            guard let model = routineModels[name] else { return }
            if review { model.reviewWhenLoaded = true }
            if gaps { model.resolveWhenLoaded = true }
            model.load()
            if let run { model.showRun(run) }
        case .hook(let name):
            guard let model = hookModels[name] else { return }
            if review { model.reviewWhenLoaded = true }
            if gaps { model.resolveWhenLoaded = true }
            model.load()
            if let run { model.showRun(run) }
        case .watcher(let name): watcherModels[name]?.load()
        }
    }

    private func deleted(_ destination: Destination) {
        var next = nav
        next.removed(destination)
        apply(next)
        routinesModel?.load()
        hooksModel?.load()
    }

    private func frontOnGrant(_ granters: PermissionGranter...) {
        for granter in granters {
            granter.granted = { [weak self] _ in bringToFront(self?.window) }
        }
    }

    private func open(_ click: Components.Schemas.ClickOutput) {
        switch click.action {
        case .open_hyphen_url:
            if let link = click.url, let url = URL(string: link) { NSWorkspace.shared.open(url) }
        case .show_hyphen_run:
            guard let routine = click.routine else { return }
            push(click.hook == true ? .hook(routine) : .routine(routine), run: click.run)
        case .show_hyphen_watcher:
            guard let watcher = click.watcher else { return }
            push(.watcher(watcher))
        case .show_hyphen_updates: push(.updates)
        case .show_hyphen_setup: push(.setup)
        case .show_hyphen_app: push(.routines)
        }
    }

    func update(_ status: RunStatus?) {
        self.status = status
        routinesModel?.update(status)
        hooksModel?.update(status)
        for model in routineModels.values { model.update(status) }
        for model in hookModels.values { model.update(status) }
        for model in watcherModels.values { model.update(status) }
        if let model = notificationsModel { Task { await model.update(status) } }
    }

    private func makeWindow() {
        guard window == nil else { return }
        let controller = NSHostingController(rootView: MainView(main: self, updates: updates.model))
        controller.sizingOptions = [.minSize]
        let window = NSWindow(contentViewController: controller)
        window.title = AppInfo.name
        window.isReleasedWhenClosed = false
        window.setContentSize(NSSize(width: 960, height: 760))
        window.center()
        window.delegate = self
        self.window = window
        watchMouse()
    }

    private func watchMouse() {
        mouseMonitor = NSEvent.addLocalMonitorForEvents(matching: [.otherMouseDown, .swipe]) { [weak self] event in
            guard let self, let window = self.window, event.window === window else { return event }
            let back: Bool
            switch event.type {
            case .otherMouseDown where event.buttonNumber == 3: back = true
            case .otherMouseDown where event.buttonNumber == 4: back = false
            case .swipe where event.deltaX != 0: back = event.deltaX > 0
            default: return event
            }
            if back { self.back() } else { self.forward() }
            return nil
        }
    }

    func windowWillClose(_ notification: Notification) {
        DispatchQueue.main.async {
            guard self.window?.isVisible == false else { return }
            self.window = nil
            if let monitor = self.mouseMonitor { NSEvent.removeMonitor(monitor) }
            self.mouseMonitor = nil
            self.settingsOpenGroups = self.settingsModel?.expanded ?? self.settingsOpenGroups
            self.routinesModel = nil
            self.hooksModel = nil
            self.notificationsModel = nil
            self.setupModel = nil
            self.settingsModel = nil
            if let model = self.templateUpdatesModel { self.leftUndecided(model) }
            self.templateUpdatesModel = nil
            self.routineModels = [:]
            self.hookModels = [:]
            self.watcherModels = [:]
            self.nav = NavigationState()
        }
    }

    private func leftUndecided(_ model: TemplateUpdates) {
        guard model.undecided else { return }
        Task {
            if !(await model.notNow()) { NSLog("Couldn't skip the template updates: %@", model.error ?? "") }
        }
    }

    @ViewBuilder func content(for destination: Destination) -> some View {
        switch destination {
        case .routines:
            if let model = routinesModel {
                RoutinesListView(
                    model: model,
                    openRoutine: { [weak self] in self?.push(.routine($0)) },
                    turnOn: { [weak self] in self?.push(.routine($0), review: true) })
            }
        case .hooks:
            if let model = hooksModel {
                HooksListView(
                    model: model, openHook: { [weak self] in self?.push(.hook($0)) },
                    turnOn: { [weak self] in self?.push(.hook($0), review: true) },
                    openWatcher: { [weak self] in self?.push(.watcher($0)) })
            }
        case .notifications:
            if let model = notificationsModel {
                NotificationsView(model: model) { [weak self] click in self?.open(click) }
            }
        case .setup:
            if let model = setupModel { SetupView(model: model) }
        case .settings:
            if let model = settingsModel { SettingsView(model: model) }
        case .updates:
            ManageUpdatesView(model: updates.model)
        case .templateUpdates:
            if let model = templateUpdatesModel {
                TemplateUpdatesView(model: model, close: { [weak self] in self?.closeTemplateUpdates() })
            }
        case .routine(let name):
            if let model = routineModels[name] { RoutineDetailView(model: model) }
        case .hook(let name):
            if let model = hookModels[name] {
                HookDetailView(model: model, openWatcher: { [weak self] in self?.push(.watcher($0)) })
            }
        case .watcher(let name):
            if let model = watcherModels[name] {
                WatcherView(model: model, openHook: { [weak self] in self?.push(.hook($0)) })
            }
        }
    }
}

struct MainView: View {
    @ObservedObject var main: MainWindow
    @ObservedObject var updates: ManageUpdatesModel

    var body: some View {
        HStack(spacing: 0) {
            sidebar.frame(width: 200)
            Divider()
            VStack(spacing: 0) {
                bar
                Divider()
                main.content(for: main.nav.shown)
                    .id(main.nav.shown)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .background(Color(nsColor: .windowBackgroundColor))
    }

    private var sidebar: some View {
        List(selection: Binding(get: { main.nav.section }, set: { if let section = $0 { main.select(section) } })) {
            ForEach(Array(SidebarSection.groups.enumerated()), id: \.offset) { _, group in
                Section {
                    ForEach(group, id: \.self) { section in
                        Label(section.title, systemImage: section.systemImage)
                            .badge(badge(section).map { Text($0) })
                            .tag(section)
                    }
                }
            }
        }
        .listStyle(.sidebar)
    }

    private func badge(_ section: SidebarSection) -> String? {
        guard section == .updates else { return section.badge(for: main.status) }
        if updates.installing { return "Updating" }
        return updates.status?.updateAvailable == true ? "New" : nil
    }

    private var bar: some View {
        HStack(spacing: 4) {
            arrow("chevron.left", to: main.nav.backTitle, verb: "Back", key: "[", action: main.back)
            arrow("chevron.right", to: main.nav.forwardTitle, verb: "Forward", key: "]", action: main.forward)
            Spacer()
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
    }

    private func arrow(
        _ symbol: String, to title: String?, verb: String, key: KeyEquivalent, action: @escaping () -> Void
    ) -> some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(.system(size: 14, weight: .semibold))
                .frame(width: 28, height: 24)
                .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .disabled(title == nil)
        .keyboardShortcut(key, modifiers: .command)
        .help(title.map { "\(verb) to \($0) (⌘\(key.character))" } ?? verb)
        .accessibilityLabel(verb)
    }
}

extension SidebarSection {
    var systemImage: String {
        switch self {
        case .routines: "clock"
        case .hooks: "bolt"
        case .notifications: "bell"
        case .setup: "checklist"
        case .settings: "gearshape"
        case .updates: "arrow.down.circle"
        }
    }
}

@MainActor
func bringToFront(_ window: NSWindow?) {
    DispatchQueue.main.async {
        NSApp.activate()
        window?.makeKeyAndOrderFront(nil)
        window?.orderFrontRegardless()
    }
}
