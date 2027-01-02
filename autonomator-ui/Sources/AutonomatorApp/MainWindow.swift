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
    private let drawnPages: [String: AppPage]
    private let changed: () -> Void
    private var window: NSWindow?
    private var mouseMonitor: Any?

    @Published private(set) var nav = NavigationState()
    @Published private(set) var drawn = Drawn.nothing
    private var pages: [Destination: any Page] = [:]
    @Published private(set) var status: RunStatus?
    @Published private(set) var setupBadge: String?
    private var followingSetup: Following?
    private var rows: [HookView]?
    @Published private(set) var words: [Components.Schemas.Section] = []
    @Published private(set) var listedPages: [Components.Schemas.Page] = []
    private var readingWords: Task<Void, Never>?
    private var unheard: [@MainActor () -> Void] = []
    private var settingsOpenGroups: Set<String>?

    init(cli: CLI, updates: Updates, drawnPages: [String: AppPage], changed: @escaping () -> Void) {
        self.cli = cli
        self.updates = updates
        self.drawnPages = drawnPages
        self.changed = changed
        super.init()
        readWords()
    }

    private func readWords() {
        guard words.isEmpty, readingWords == nil else { return }
        readingWords = Task {
            if case .success(let paths) = await cli.background({ $0.paths() }) {
                words = paths.sections
                list(paths.pages ?? [])
                (pages[.notifications] as? NotificationsModel)?.words = words.named(.notifications)
                (pages[.settings] as? SettingsModel)?.providers.words = words.named(.providers)
            }
            readingWords = nil
        }
    }

    private func list(_ pages: [Components.Schemas.Page]) {
        guard pages != listedPages else { return }
        listedPages = pages
        var next = nav
        if drawn != .nothing, next.listed(pages.map(\.id)) { apply(next) }
    }

    var sidebarGroups: [[SidebarSection]] {
        (listedPages.isEmpty ? [] : [listedPages.map { .page($0.id) }]) + SidebarSection.groups
    }

    func symbol(of section: SidebarSection) -> String {
        switch section {
        case .automations: "bolt"
        case .notifications: "bell"
        case .setup: "checklist"
        case .settings: "gearshape"
        case .updates: "arrow.down.circle"
        case .page(let id): iconSymbol(listedPages.first { $0.id == id }?.icon.rawValue ?? "")
        }
    }

    func show(
        _ destination: Destination, run: String? = nil, review: Bool = false, gaps: Bool = false, remotes: Bool = false
    ) {
        let opening = window == nil
        makeWindow()
        go(run: run, review: review, gaps: gaps, remotes: remotes) {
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

    func push(
        _ destination: Destination, run: String? = nil, review: Bool = false, gaps: Bool = false, remotes: Bool = false
    ) {
        go(run: run, review: review, gaps: gaps, remotes: remotes) { $0.push(destination) }
    }

    func open(_ target: Target, pushing: Bool = false) {
        switch target {
        case .url(let url): NSWorkspace.shared.open(url)
        case .show(let destination, let run, let gaps, let review, let remotes):
            if pushing {
                push(destination, run: run, review: review, gaps: gaps, remotes: remotes)
            } else {
                show(destination, run: run, review: review, gaps: gaps, remotes: remotes)
            }
        }
    }

    func select(_ section: SidebarSection) {
        guard section != nav.section || !nav.path.isEmpty else { return }
        go { $0.select(section) }
    }

    private var stepped: (any Stepped)? { drawn == .page(nav.shown) ? pages[nav.shown] as? any Stepped : nil }

    var backTitle: String? { stepped?.title(back: true) ?? nav.previous?.title(among: listedPages) }
    var forwardTitle: String? { stepped?.title(back: false) ?? nav.next?.title(among: listedPages) }

    private func steps(back: Bool) -> Bool {
        guard let stepped, stepped.title(back: back) != nil else { return false }
        stepped.step(back: back)
        return true
    }

    func back() {
        guard !steps(back: true) else { return }
        var next = nav
        next.back()
        apply(next)
    }

    func forward() {
        guard !steps(back: false) else { return }
        var next = nav
        next.forward()
        apply(next)
    }

    private func go(
        run: String? = nil, review: Bool = false, gaps: Bool = false, remotes: Bool = false,
        _ change: (inout NavigationState) -> Void
    ) {
        var next = nav
        change(&next)
        apply(next, run: run, review: review, gaps: gaps, remotes: remotes)
    }

    private func apply(
        _ next: NavigationState, run: String? = nil, review: Bool = false, gaps: Bool = false, remotes: Bool = false
    ) {
        for destination in next.open where pages[destination] == nil {
            pages[destination] = makePage(destination)
        }
        let turned = drawn == .nothing || next.shown != nav.shown
        nav = next
        window?.subtitle = nav.shown.isRoot ? "" : nav.shown.title(among: listedPages)
        leavePages(but: nav.shown)
        guard let shown = pages[nav.shown] else { return }
        let arrive = { [self] in
            load(shown)
            if remotes { (shown as? SettingsModel)?.showRemotes() }
            guard let automation = shown as? RoutineModel else { return }
            if let run { automation.showRun(run) }
            if review { shown.reveal.then(automation.review) }
            if gaps { shown.reveal.then(automation.resolveGaps) }
        }
        guard turned else { return arrive() }
        shown.reveal.visit(
            draw: { [weak self] whole in
                guard let self else { return }
                drawn = whole ? .page(nav.shown) : .reading
                keepPages(nav.open)
            }, load: arrive)
    }

    private func load(_ page: any Page) {
        if page is RowsFollower, !heard { unheard.append(page.reveal.expect()) }
        if let readingWords { page.reveal.need { await readingWords.value } }
        page.reveal.need { await page.load() }
    }

    private var heard: Bool { status != nil && rows != nil }

    private func leavePages(but shown: Destination? = nil) {
        for (destination, page) in pages where destination != shown {
            page.reveal.leave()
            page.left()
        }
    }

    private func keepPages(_ open: [Destination]) {
        if !open.contains(.settings), let settings = pages[.settings] as? SettingsModel {
            settingsOpenGroups = settings.expanded
        }
        pages = pages.filter { open.contains($0.key) }
    }

    private func makePage(_ destination: Destination) -> any Page {
        switch destination {
        case .automations:
            let model = RoutinesModel(cli: cli, status: status, rows: rows)
            model.review = { [weak self] in self?.push($0, review: true) }
            return model
        case .notifications:
            return NotificationsModel(cli: cli, words: words.named(.notifications))
        case .setup:
            let model = SetupViewModel(
                cli: cli, open: { [weak self] in self?.open($0, pushing: true) }, changed: changed)
            model.granted = { [weak self] in bringToFront(self?.window) }
            return model
        case .settings:
            let model = SettingsModel(cli: cli, openGroups: settingsOpenGroups)
            model.providers.words = words.named(.providers)
            return model
        case .updates:
            return updates.model
        case .templateUpdates:
            return TemplateUpdates(cli: cli)
        case .page(let id):
            return DrawnPage(id, of: drawnPages, cli: cli)
        case .graph:
            let model = GraphModel(cli: cli)
            model.mainLoop.appStatus = status
            model.turned = { [weak self] in self?.objectWillChange.send() }
            return model
        case .automation(let name):
            let model = RoutineModel(name: name, cli: cli, rows: rows)
            model.onDeleted = { [weak self] in self?.deleted(destination) }
            frontOnGrant(model.turnOn.granter)
            return model
        case .stream(let name):
            let model = StreamModel(name: name, cli: cli, rows: rows)
            model.onDeleted = { [weak self] in self?.deleted(destination) }
            frontOnGrant(model.turnOn.granter)
            return model
        }
    }

    private func deleted(_ destination: Destination) {
        var next = nav
        next.removed(destination)
        apply(next)
    }

    private func frontOnGrant(_ granters: PermissionGranter...) {
        for granter in granters {
            granter.granted = { [weak self] _ in bringToFront(self?.window) }
        }
    }

    private func followSetup() {
        followingSetup = Following.started(cli: cli, arguments: ["setup"]) {
            [weak self] (pushed: Result<Components.Schemas.SetupOutput, CLI.Failure>) in
            if case .success(let setup) = pushed { self?.setupBadge = setup.badge }
        }
    }

    func update(_ status: RunStatus?, _ rows: [HookView]?) {
        self.status = status
        self.rows = rows
        if let pages = status?.pages { list(pages) }
        for case let page as any RowsFollower in pages.values {
            page.reveal.hold { page.update(status, rows) }
        }
        (pages[.graph] as? GraphModel)?.mainLoop.appStatus = status
        guard heard else { return }
        for come in unheard { come() }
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
        followSetup()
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
            self.followingSetup?.stop()
            self.followingSetup = nil
            if let model = self.pages[.templateUpdates] as? TemplateUpdates { self.leftUndecided(model) }
            self.leavePages()
            self.keepPages([])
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

    var settled: Bool { drawn == .page(nav.shown) }

    @ViewBuilder func content(for destination: Destination) -> some View {
        switch pages[destination] {
        case let model as RoutinesModel:
            list(model)
        case let model as NotificationsModel:
            NotificationsView(model: model) { [weak self] click in self?.open(click.target, pushing: true) }
        case let model as SetupViewModel:
            SetupView(model: model)
        case let model as SettingsModel:
            SettingsView(model: model)
        case let model as ManageUpdatesModel:
            ManageUpdatesView(model: model)
        case let model as TemplateUpdates:
            TemplateUpdatesView(model: model, close: { [weak self] in self?.closeTemplateUpdates() })
        case let model as GraphModel:
            GraphView(model: model) { [weak self] in self?.open($0, pushing: true) }
        case let page as DrawnPage:
            page.view
        case let model as RoutineModel:
            RoutineDetailView(
                model: model,
                openStream: { [weak self] in self?.push(.stream($0)) },
                openSettings: { [weak self] in self?.push(.settings) }
            )
        case let model as StreamModel:
            StreamDetailView(model: model, openHook: { [weak self] in self?.push(.automation($0)) })
        default:
            EmptyView()
        }
    }

    @ViewBuilder var pageBar: some View {
        if drawn == .page(.automations) {
            Button { self.push(.graph) } label: { barIcon("point.3.connected.trianglepath.dotted") }
                .buttonStyle(.borderless)
                .help("Show the graph")
                .accessibilityLabel(Destination.graph.title())
        }
        if drawn == .page(.graph), let model = pages[.graph] as? GraphModel { GraphSwitch(model: model) }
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
        case .page(let destination):
            main.content(for: destination).id(destination).allowsHitTesting(main.settled)
        }
    }

    private var sidebar: some View {
        List(selection: Binding(get: { main.nav.section }, set: { if let section = $0 { main.select(section) } })) {
            ForEach(Array(main.sidebarGroups.enumerated()), id: \.offset) { _, group in
                Section {
                    ForEach(group, id: \.self) { section in
                        Label(section.root.title(among: main.listedPages), systemImage: main.symbol(of: section))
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
            arrow("chevron.left", to: main.backTitle, verb: "Back", key: "[", action: main.back)
            arrow("chevron.right", to: main.forwardTitle, verb: "Forward", key: "]", action: main.forward)
            Spacer()
            HStack(spacing: 4) { main.pageBar }.allowsHitTesting(main.settled)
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
}

private func barIcon(_ symbol: String) -> some View {
    Image(systemName: symbol)
        .font(.system(size: 14, weight: .semibold))
        .frame(width: 28, height: 24)
        .contentShape(Rectangle())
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
    case "database": "cylinder.split.1x2"
    case "loop": "arrow.triangle.2.circlepath"
    case "play": "play.fill"
    case "history": "clock.arrow.circlepath"
    case "bell": "bell"
    case "checklist": "checklist"
    case "get": "arrow.down.circle"
    case "gauge": "gauge.with.needle"
    case "done": "checkmark.circle.fill"
    case "pen": "pencil"
    case "steps": "list.bullet.indent"
    case "layers": "square.3.layers.3d.top.filled"
    case "globe": "globe.americas.fill"
    case "turns": "text.line.last.and.arrowtriangle.forward"
    case "hourglass": "hourglass"
    case "rings": "circlebadge.2"
    case "graph": "point.3.connected.trianglepath.dotted"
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
