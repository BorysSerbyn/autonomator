import AppKit
import AutonomatorUICore
import SwiftUI

enum Drawn: Equatable {
    case nothing
    case reading
    case page(Destination)
}

@MainActor
final class MainWindow: NSObject, NSWindowDelegate, ObservableObject {
    private let cli: CLI
    let updates: Updates
    private let changed: () -> Void
    private var window: NSWindow?
    private var mouseMonitor: Any?

    @Published private(set) var nav = NavigationState()
    @Published private(set) var drawn = Drawn.nothing
    private var turn = Turn.unseen
    @Published private(set) var status: RunStatus?
    @Published private(set) var setupBadge: String?
    private var readingSetupBadge: Task<Void, Never>?
    private var rows: [HookView]?
    @Published private(set) var words: [Components.Schemas.Section] = []
    private var readingWords: Task<Void, Never>?
    private var unheard: [CheckedContinuation<Void, Never>] = []

    private var automationsModel: RoutinesModel?
    private var notificationsModel: NotificationsModel?
    private var setupModel: SetupViewModel?
    private var settingsModel: SettingsModel?
    private var templateUpdatesModel: TemplateUpdates?
    private var graphModel: GraphModel?
    private var settingsOpenGroups: Set<String>?
    private var routineModels: [Destination: RoutineModel] = [:]
    private var streamModels: [String: StreamModel] = [:]

    init(cli: CLI, updates: Updates, changed: @escaping () -> Void) {
        self.cli = cli
        self.updates = updates
        self.changed = changed
        super.init()
        readWords()
    }

    private func readWords() {
        guard words.isEmpty, readingWords == nil else { return }
        readingWords = Task {
            if case .success(let paths) = await cli.background({ $0.paths() }) {
                words = paths.sections
                notificationsModel?.words = words.named(.notifications)
            }
            readingWords = nil
        }
    }

    func show(_ destination: Destination, run: String? = nil, review: Bool = false, gaps: Bool = false) {
        let opening = window == nil
        makeWindow()
        go(run: run, review: review, gaps: gaps) {
            if opening { $0 = NavigationState(showing: destination) } else { $0.show(destination) }
        }
        bringToFront(window)
    }

    func offerTemplateUpdates() {
        Task {
            guard case .success(let updates) = await cli.background({ $0.templatesOutdated() }), !updates.isEmpty
            else { return }
            show(.templateUpdates)
        }
    }

    private func closeTemplateUpdates() {
        var next = nav
        next.removed(.templateUpdates)
        apply(next)
    }

    func push(_ destination: Destination, run: String? = nil, review: Bool = false, gaps: Bool = false) {
        go(run: run, review: review, gaps: gaps) { $0.push(destination) }
    }

    func open(_ target: Target, pushing: Bool = false) {
        switch target {
        case .url(let url): NSWorkspace.shared.open(url)
        case .show(let destination, let run, let gaps, let review):
            if pushing {
                push(destination, run: run, review: review, gaps: gaps)
            } else {
                show(destination, run: run, review: review, gaps: gaps)
            }
        }
    }

    func select(_ section: SidebarSection) {
        guard section != nav.section || !nav.path.isEmpty else { return }
        go { $0.select(section) }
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
        run: String? = nil, review: Bool = false, gaps: Bool = false, _ change: (inout NavigationState) -> Void
    ) {
        var next = nav
        change(&next)
        apply(next, run: run, review: review, gaps: gaps)
    }

    private func apply(_ next: NavigationState, run: String? = nil, review: Bool = false, gaps: Bool = false) {
        for destination in next.open {
            let made = makeModel(destination)
            if made && destination != next.shown { load(destination, in: .unseen) }
        }
        let turned = drawn == .nothing || next.shown != nav.shown
        nav = next
        window?.subtitle = nav.shown.isRoot ? "" : nav.shown.title
        keepModels()
        guard turned else { return load(nav.shown, run: run, review: review, gaps: gaps, in: .unseen) }
        turn.abandon()
        turn = Turn { [weak self] whole in
            guard let self else { return }
            drawn = whole ? .page(nav.shown) : .reading
            if nav.shown != .graph { graphModel?.left() }
            keepModels()
        }
        load(nav.shown, run: run, review: review, gaps: gaps, in: turn)
        turn.begin()
    }

    private func keepModels() {
        var open = Set(nav.open)
        if case .page(let before) = drawn { open.insert(before) }
        keepModels(of: open)
    }

    private func keepModels(of open: Set<Destination>) {
        if !open.contains(.automations) { automationsModel = nil }
        if !open.contains(.notifications) { notificationsModel = nil }
        if !open.contains(.setup) { setupModel = nil }
        if !open.contains(.templateUpdates) { templateUpdatesModel = nil }
        if !open.contains(.graph) { graphModel = nil }
        if !open.contains(.settings), let model = settingsModel {
            settingsOpenGroups = model.expanded
            settingsModel = nil
        }
        routineModels = routineModels.filter { open.contains($0.key) }
        streamModels = streamModels.filter { open.contains(.stream($0.key)) }
    }

    private func makeModel(_ destination: Destination) -> Bool {
        switch destination {
        case .automations:
            guard automationsModel == nil else { return false }
            let model = RoutinesModel(cli: cli, status: status, rows: rows)
            model.review = { [weak self] in self?.push($0, review: true) }
            automationsModel = model
        case .notifications:
            guard notificationsModel == nil else { return false }
            notificationsModel = NotificationsModel(cli: cli, words: words.named(.notifications))
        case .setup:
            guard setupModel == nil else { return false }
            let model = SetupViewModel(
                cli: cli, open: { [weak self] in self?.open($0, pushing: true) }, changed: changed)
            model.granted = { [weak self] in bringToFront(self?.window) }
            setupModel = model
        case .settings:
            guard settingsModel == nil else { return false }
            settingsModel = SettingsModel(cli: cli, openGroups: settingsOpenGroups)
        case .updates:
            return false
        case .templateUpdates:
            guard templateUpdatesModel == nil else { return false }
            templateUpdatesModel = TemplateUpdates(cli: cli)
        case .graph:
            guard graphModel == nil else { return false }
            graphModel = GraphModel(cli: cli)
        case .automation(let name):
            guard routineModels[destination] == nil else { return false }
            let model = RoutineModel(name: name, cli: cli, rows: rows)
            model.onDeleted = { [weak self] in self?.deleted(destination) }
            frontOnGrant(model.turnOn.granter)
            routineModels[destination] = model
        case .stream(let name):
            guard streamModels[name] == nil else { return false }
            let model = StreamModel(name: name, cli: cli, rows: rows)
            model.onDeleted = { [weak self] in self?.deleted(.stream(name)) }
            frontOnGrant(model.turnOn.granter)
            streamModels[name] = model
        }
        return true
    }

    private func load(
        _ destination: Destination, run: String? = nil, review: Bool = false, gaps: Bool = false, in turn: Turn
    ) {
        switch destination {
        case .automations:
            guard let model = automationsModel else { return }
            turn.need(heard)
            turn.aside {
                await self.heard()
                return await model.readStreams()
            }
        case .notifications:
            guard let model = notificationsModel else { return }
            turn.need {
                await self.readingWords?.value
                await model.load()
            }
        case .setup:
            if let model = setupModel { turn.need(model.read) }
        case .settings:
            guard let model = settingsModel else { return }
            turn.need(model.read)
            turn.aside(model.readUsage)
        case .updates:
            turn.need(updates.model.readStatus)
            turn.aside(updates.model.readInstalledNotes)
        case .templateUpdates:
            if let model = templateUpdatesModel { turn.need(model.load) }
        case .graph:
            if let model = graphModel { turn.need(model.read) }
        case .automation:
            guard let model = routineModels[destination] else { return }
            if review { model.reviewWhenLoaded = true }
            if gaps { model.resolveWhenLoaded = true }
            turn.need(model.read)
            if let run { turn.need { await model.showRun(run) } }
        case .stream(let name):
            guard let model = streamModels[name] else { return }
            turn.need(heard)
            turn.need(model.read)
        }
    }

    private func heard() async {
        await readingWords?.value
        guard status == nil || rows == nil else { return }
        await withCheckedContinuation { unheard.append($0) }
    }

    private func deleted(_ destination: Destination) {
        var next = nav
        next.removed(destination)
        apply(next)
        automationsModel?.load()
    }

    private func frontOnGrant(_ granters: PermissionGranter...) {
        for granter in granters {
            granter.granted = { [weak self] _ in bringToFront(self?.window) }
        }
    }

    private func readSetupBadge() {
        readingSetupBadge?.cancel()
        readingSetupBadge = Task {
            guard case .success(let setup) = await cli.background({ $0.setup() }), !Task.isCancelled else { return }
            setupBadge = setup.badge
        }
    }

    func update(_ status: RunStatus?, _ rows: [HookView]?) {
        let changed = self.status?.reaching != status?.reaching || self.status == .missed && status != .missed
        self.status = status
        if changed && window != nil { readSetupBadge() }
        self.rows = rows
        automationsModel?.update(status, rows)
        for model in routineModels.values { model.update(rows) }
        for model in streamModels.values { model.update(rows) }
        if let model = notificationsModel { Task { await model.load() } }
        guard status != nil, rows != nil else { return }
        for waiting in unheard { waiting.resume() }
        unheard = []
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
        readSetupBadge()
        readWords()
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
            if let model = self.templateUpdatesModel { self.leftUndecided(model) }
            self.turn.abandon()
            self.keepModels(of: [])
            self.nav = NavigationState()
            self.drawn = .nothing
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
        case .automations:
            if let model = automationsModel { list(model) }
        case .notifications:
            if let model = notificationsModel {
                NotificationsView(model: model) { [weak self] click in self?.open(click.target, pushing: true) }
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
        case .graph:
            if let model = graphModel { GraphView(model: model) { [weak self] in self?.open($0, pushing: true) } }
        case .automation:
            if let model = routineModels[destination] {
                RoutineDetailView(model: model, openStream: { [weak self] in self?.push(.stream($0)) })
            }
        case .stream(let name):
            if let model = streamModels[name] {
                StreamDetailView(model: model, openHook: { [weak self] in self?.push(.automation($0)) })
            }
        }
    }

    @ViewBuilder var graphSwitch: some View {
        if drawn == .page(.graph), let model = graphModel { GraphSwitch(model: model) }
    }

    private func list(_ model: RoutinesModel) -> some View {
        RoutinesListView(
            model: model, allWords: words, open: { [weak self] in self?.push($0) },
            openStream: { [weak self] in self?.push(.stream($0)) })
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
                page.frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .background(Color(nsColor: .windowBackgroundColor))
    }

    @ViewBuilder private var page: some View {
        switch main.drawn {
        case .nothing: Color.clear
        case .reading: ProgressView()
        case .page(let destination): main.content(for: destination).id(destination)
        }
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
        switch section {
        case .setup: main.setupBadge
        case .updates: updates.status?.badge
        default: nil
        }
    }

    private var bar: some View {
        HStack(spacing: 4) {
            arrow("chevron.left", to: main.nav.backTitle, verb: "Back", key: "[", action: main.back)
            arrow("chevron.right", to: main.nav.forwardTitle, verb: "Forward", key: "]", action: main.forward)
            Spacer()
            if main.drawn == .page(.automations) {
                Button { main.push(.graph) } label: { barIcon("point.3.connected.trianglepath.dotted") }
                    .buttonStyle(.borderless)
                    .help("Show the graph")
                    .accessibilityLabel(Destination.graph.title)
            }
            main.graphSwitch
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
    }

    private func arrow(
        _ symbol: String, to title: String?, verb: String, key: KeyEquivalent, action: @escaping () -> Void
    ) -> some View {
        Button(action: action) { barIcon(symbol) }
        .buttonStyle(.borderless)
        .disabled(title == nil)
        .keyboardShortcut(key, modifiers: .command)
        .help(title.map { "\(verb) to \($0) (⌘\(key.character))" } ?? verb)
        .accessibilityLabel(verb)
    }

    private func barIcon(_ symbol: String) -> some View {
        Image(systemName: symbol)
            .font(.system(size: 14, weight: .semibold))
            .frame(width: 28, height: 24)
            .contentShape(Rectangle())
    }
}

extension SidebarSection {
    var systemImage: String {
        switch self {
        case .automations: "clock"
        case .notifications: "bell"
        case .setup: "checklist"
        case .settings: "gearshape"
        case .updates: "arrow.down.circle"
        }
    }
}

func iconSymbol(_ icon: String) -> String {
    switch icon {
    case "home": "house"
    case "clock": "clock"
    case "bolt": "bolt"
    case "wave": "waveform"
    case "gear": "gearshape"
    case "key": "key"
    case "plug": "powerplug"
    case "lock": "lock"
    case "window": "macwindow"
    case "server": "server.rack"
    case "wrench": "wrench.and.screwdriver"
    case "eye": "eye"
    case "sliders": "slider.horizontal.3"
    case "hand": "hand.tap"
    case "person": "person.fill"
    case "arrow": "arrow.right"
    default: "circle"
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
