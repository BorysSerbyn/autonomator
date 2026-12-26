import AutonomatorUICore
import Combine
import SwiftUI

typealias FireOutput = Components.Schemas.RunOutput

@MainActor
final class RoutineModel: ObservableObject {
    enum Tab: String, CaseIterable, Identifiable {
        case overview = "Overview"
        case runs = "Runs"
        case memories = "Memories"
        case settings = "Settings"
        var id: String { rawValue }
    }

    let name: String
    let cli: CLI
    @Published var tab: Tab = .overview
    @Published var detail: HookView?
    @Published var loadError: String?
    private var row: HookView?
    @Published var settings: [SettingState] = []
    @Published var errors: [String: String] = [:]
    @Published var schedule: ScheduleInfo?
    @Published var runs: [RunSummary]?
    @Published var runsError: String?
    @Published var runEntries: [String: RunEntry] = [:]
    @Published var runErrors: [String: String] = [:]
    @Published var openRuns: Set<String> = []
    private var opening: Set<String> = []
    @Published var shownRun: String?
    @Published var memories: [Memory]?
    @Published var memoryError: String?
    @Published var accessOpen = false
    @Published var readingAccess = false
    let turnOn: TurnOn<HookView>
    let bugReport: BugReport
    @Published var signingIn = false
    @Published var signInError: String?
    @Published var actionError: String?
    let pending: PendingAction
    private var pendingChanges: AnyCancellable?
    var working: Bool { pending.busy }
    @Published var sampleEvent = ""
    @Published var extraText = ""
    @Published var firing: Bool?
    @Published var fireResult: FireOutput?
    @Published var fireError: String?
    var onDeleted: () -> Void = {}
    var reviewWhenLoaded = false
    let resolve: Resolve
    var resolveWhenLoaded = false
    private var openedLatestRun = false

    init(name: String, cli: CLI, rows: [HookView]?) {
        self.name = name
        self.cli = cli
        row = rows?.named(name)
        pending = PendingAction()
        turnOn = TurnOn(name: name, cli: cli, pending: pending) { $0.automationsShow(name) }
        resolve = Resolve(name: name, cli: cli)
        bugReport = BugReport(name: name, cli: cli)
        pendingChanges = pending.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        let view = { [weak self] in self?.detail }
        turnOn.view = view
        resolve.view = view
        bugReport.view = view
        turnOn.turnedOn = { [weak self] in
            await self?.read()
        }
        turnOn.afterSignIn = { [weak self] in self?.loadDetail() }
        resolve.resolved = { [weak self] in self?.load() }
        turnOn.granter.openURL = { NSWorkspace.shared.open($0) }
        bugReport.reveal = { NSWorkspace.shared.activateFileViewerSelecting([$0]) }
    }

    var granter: PermissionGranter { turnOn.granter }
    var scheduleSetting: SettingState? { settings.first { $0._type == .cron } }
    var otherSettings: [SettingState] { settings.filter { $0._type != .cron } }
    var tabs: [Tab] { Tab.allCases.filter { $0 != .memories || can("memories") } }

    func can(_ action: String) -> Bool { detail?.can(action) ?? false }
    var resolvable: Bool { can("catch-up") || can("dismiss") }

    func load() { Task { await read() } }

    func read() async {
        async let detail: Void = readDetail(withSettings: true)
        async let runs: Void = readRuns()
        _ = await (detail, runs)
    }

    func update(_ rows: [HookView]?) {
        let row = rows?.named(name)
        let changed = row != self.row
        self.row = row
        if changed {
            loadDetail()
            loadRuns()
            Task { await turnOn.statusChanged() }
        }
    }

    private var blocked: Bool { !(detail?.dependencies ?? []).blocking.isEmpty }

    private func loadDetail() { Task { await readDetail() } }

    private func readDetail(withSettings: Bool = false) async {
        switch await cli.background({ [name] in $0.automationsShow(name) }) {
        case .success(let detail):
            granter.saw(detail.dependencies.permissions)
            if self.detail == nil, sampleEvent.isEmpty, let sample = detail.sampleEvent { sampleEvent = sample }
            self.detail = detail
            loadError = nil
            if blocked {
                granter.watch(
                    every: .seconds(3), while: { [weak self] in self?.blocked == true },
                    read: { [weak self] in await self?.readDetail() })
            }
            if reviewWhenLoaded {
                reviewWhenLoaded = false
                if detail.can("turn-on") { turnOn.open() }
            }
            if resolveWhenLoaded {
                resolveWhenLoaded = false
                if resolvable { resolve.start() }
            }
            async let settings: Void = withSettings && detail.can("edit") ? readSettings() : ()
            async let memories: Void = needsMemories ? readMemories() : ()
            _ = await (settings, memories)
        case .failure(let failure):
            loadError = failure.message
        }
    }

    private func readSettings() async {
        switch await cli.background({ [name] in $0.settingsList(routine: name) }) {
        case .success(let list):
            settings = list
            await describeSchedule()
        case .failure(let failure):
            loadError = failure.message
        }
    }

    private func describeSchedule() async {
        guard let cron = scheduleSetting?.valueText, !cron.isEmpty else {
            schedule = nil
            return
        }
        schedule = try? await cli.background({ $0.scheduleDescribe(cron) }).get()
    }

    func loadRuns() { Task { await readRuns() } }

    private func readRuns() async {
        switch await cli.background({ [name] in $0.runs(name, limit: 50).map(\.runs) }) {
        case .success(let list):
            if !openedLatestRun, let latest = list.first?.id {
                openedLatestRun = true
                await readRun(latest)()
                openRuns.insert(latest)
            }
            runs = list
            runsError = nil
        case .failure(let failure):
            runsError = failure.message
        }
    }

    func toggleRun(_ id: String) {
        if openRuns.contains(id) || opening.contains(id) {
            opening.remove(id)
            unfold { self.openRuns.remove(id) }
        } else {
            Task { await openRun(id) }
        }
    }

    func showRun(_ id: String) async {
        tab = .runs
        await openRun(id)
        shownRun = id
    }

    private func openRun(_ id: String) async {
        guard runEntries[id] == nil else { return unfold { self.openRuns.insert(id) } }
        opening.insert(id)
        let open = { if self.opening.remove(id) != nil { self.unfold { self.openRuns.insert(id) } } }
        await patiently(late: open) {
            let read = await self.readRun(id)
            return {
                read()
                open()
            }
        }
    }

    private func readRun(_ id: String) async -> @MainActor () -> Void {
        let result = await cli.background { $0.runsShow(id) }
        return {
            switch result {
            case .success(let entry):
                self.runEntries[id] = entry
                self.runErrors[id] = nil
            case .failure(let failure):
                self.runErrors[id] = failure.message
            }
        }
    }

    private func unfold(_ change: () -> Void) { withAnimation(.easeInOut(duration: 0.18), change) }

    func openReport(_ id: String) {
        Task {
            if let message = await cli.background({ $0.runsShow(id, open: true).failureMessage }) {
                actionError = message
            }
        }
    }

    func runNow() {
        control("run", "Starting…")
    }

    func dryRun() {
        control("dry-run", "Starting dry run…")
    }

    func runWithExtra(dryRun: Bool) {
        control(
            dryRun ? "dry-run" : "run", dryRun ? "Starting dry run…" : "Starting…",
            arguments: ["--extra", extraText])
    }

    func stop() {
        control("stop", "Stopping…")
    }

    func setPaused(_ paused: Bool) {
        control(paused ? "pause" : "resume", paused ? "Pausing…" : "Resuming…", then: loadRuns)
    }

    func delete() {
        control("delete", "Deleting…", reads: false, then: { self.onDeleted() })
    }

    private func control(
        _ action: String, _ label: String, arguments: [String] = [], reads: Bool = true,
        then: @escaping () -> Void = {}
    ) {
        let (cli, taken) = (cli, detail?.action(action))
        Task {
            let failure = await pending.run(action, label: label, then: { if reads { await readDetail(withSettings: true) } }) {
                await cli.background { $0.take(taken, arguments) }?.message
            }
            actionError = failure
            if failure == nil { then() }
        }
    }

    func fire(dryRun: Bool) {
        firing = dryRun
        fireResult = nil
        fireError = nil
        let fire = detail?.action(dryRun ? "fire-dry-run" : "fire")
        let arguments = ["--event-json", sampleEvent] + (extraGiven ? ["--extra", extraText] : [])
        Task {
            let result = await cli.background {
                $0.take(FireOutput.self, fire, arguments, timeout: .infinity)
            }
            firing = nil
            switch result {
            case .success(let output): fireResult = output
            case .failure(let failure): fireError = failure.message
            }
            if !dryRun { loadRuns() }
        }
    }

    var extraGiven: Bool { !extraText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }

    func set(_ key: String, _ text: String) {
        apply(key) { $0.settingsSet(key, value: text) }
    }

    func reset(_ key: String) {
        apply(key) { $0.settingsReset(key) }
    }

    private func apply(_ key: String, _ change: @escaping @Sendable (CLI) -> Result<SettingState, CLI.Failure>) {
        Task {
            errors[key] = await cli.background(change).failureMessage
            await readDetail(withSettings: true)
        }
    }

    private var needsMemories: Bool { can("memories") && memories == nil && memoryError == nil }

    private func readMemories() async {
        switch await cli.background({ [name] in $0.memoryList(routine: name) }) {
        case .success(let list): memories = list
        case .failure(let failure): memoryError = failure.message
        }
    }

    func addMemory(_ text: String) async -> Bool {
        switch await cli.background({ [name] in $0.memoryAdd(text, routine: name) }) {
        case .success:
            memoryError = nil
            await readMemories()
            return true
        case .failure(let failure):
            memoryError = failure.message
            return false
        }
    }

    func removeMemory(_ id: String) {
        Task {
            memoryError = await cli.background({ $0.memoryRm(id) })?.message
            await readMemories()
        }
    }

    func toggleAccess() {
        guard !accessOpen, turnOn.review == nil, can("turn-on") else { return unfold { self.accessOpen.toggle() } }
        let open = { (reading: Bool) in self.unfold { (self.accessOpen, self.readingAccess) = (true, reading) } }
        Task {
            await patiently(late: { open(true) }) {
                await self.turnOn.load()
                return { open(false) }
            }
        }
    }

    func signIn() {
        signingIn = true
        let signIn = detail?.action("sign-in")
        Task {
            let failure = await cli.background { $0.signIn(signIn) }
            signingIn = false
            signInError = failure?.message
            loadDetail()
            if turnOn.review != nil { await turnOn.load() }
        }
    }

    func startTurnOn() { turnOn.start() }

    var deleteConfirm: Components.Schemas.Confirm? { detail?.action("delete")?.confirm }
}
