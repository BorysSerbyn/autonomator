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
    @Published var status: RunStatus?
    @Published var settings: [SettingState] = []
    @Published var errors: [String: String] = [:]
    @Published var schedule: ScheduleInfo?
    @Published var runs: [RunSummary]?
    @Published var runsError: String?
    @Published var runEntries: [String: RunEntry] = [:]
    @Published var runErrors: [String: String] = [:]
    @Published var openRuns: Set<String> = []
    @Published var shownRun: String?
    @Published var memories: [Memory]?
    @Published var memoryError: String?
    @Published var trustReview: HookView?
    @Published var trustError: String?
    @Published var accessOpen = false
    let turnOn: TurnOn
    let granter: PermissionGranter
    let bugReport: BugReport
    @Published var signingIn = false
    @Published var signInError: String?
    @Published var actionError: String?
    let pending: PendingAction
    private var pendingChanges: AnyCancellable?
    var working: Bool { pending.busy }
    @Published var sampleEvent = ""
    @Published var firing: Bool?
    @Published var fireResult: FireOutput?
    @Published var fireError: String?
    var onDeleted: () -> Void = {}
    var reviewWhenLoaded = false
    let resolve: Resolve
    var resolveWhenLoaded = false
    private var openedLatestRun = false

    init(name: String, cli: CLI, status: RunStatus?) {
        self.name = name
        self.cli = cli
        self.status = status
        pending = PendingAction()
        turnOn = TurnOn(name: name, cli: cli, pending: pending)
        resolve = Resolve(name: name, cli: cli)
        granter = PermissionGranter(cli: cli, app: AppInfo.name)
        bugReport = BugReport(name: name, cli: cli)
        pendingChanges = pending.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        let view = { [weak self] in self?.detail }
        turnOn.view = view
        resolve.view = view
        bugReport.view = view
        turnOn.turnedOn = { [weak self] in self?.load() }
        resolve.resolved = { [weak self] in self?.load() }
        turnOn.granter.openURL = { NSWorkspace.shared.open($0) }
        granter.openURL = { NSWorkspace.shared.open($0) }
        bugReport.reveal = { NSWorkspace.shared.activateFileViewerSelecting([$0]) }
        granter.asked = { [weak self] in self?.loadDetail() }
    }

    var entry: RoutineStatus? { status?.routine(name) }
    var scheduleSetting: SettingState? { settings.first { $0._type == .cron } }
    var otherSettings: [SettingState] { settings.filter { $0._type != .cron } }
    var running: Bool {
        catchingUp != nil || [.running, .queued].contains((entry?.lastRun ?? detail?.lastRun)?.outcome)
    }
    var isProgram: Bool { detail?.program != nil }
    var tabs: [Tab] { Tab.allCases.filter { $0 != .memories || !isProgram } }

    func can(_ action: String) -> Bool { detail?.can(action) ?? false }
    var resolvable: Bool { can("catch-up") || can("dismiss") }
    var gaps: Int { entry?.gaps ?? detail?.gaps ?? 0 }
    var catchingUp: CatchingUp? { entry != nil ? entry?.catchingUp : detail?.catchingUp }
    var health: String? { detail?.shownHealth(entry) ?? entry?.health }
    var summary: String? { detail?.shownSummary(entry) ?? entry?.summary }
    var pulsing: Bool { detail?.shownRunning(entry) ?? (entry?.running == true) }

    func load() {
        loadDetail(withSettings: true)
        loadRuns()
    }

    func update(_ status: RunStatus?) {
        defer { pending.settle() }
        let before = entry
        let revisions = self.status?.rowsRevisions
        self.status = status
        if entry != before || status?.rowsRevisions != revisions {
            loadDetail()
            loadRuns()
            Task { await turnOn.statusChanged() }
        }
    }

    private var blocked: Bool { !(detail?.permissions ?? []).blocking.isEmpty }

    private func loadDetail(withSettings: Bool = false) {
        Task { await readDetail(withSettings: withSettings) }
    }

    private func readDetail(withSettings: Bool = false) async {
        switch await cli.background({ [name] in $0.routine(name) }) {
        case .success(let detail):
            defer { pending.settle() }
            if withSettings, detail.can("edit") { loadSettings() }
            granter.saw(detail.permissions ?? [])
            if self.detail == nil, sampleEvent.isEmpty, let on = detail.on { sampleEvent = HookWords.sampleEvent(on) }
            self.detail = detail
            loadError = nil
            if blocked {
                granter.watch(
                    every: .seconds(3), while: { [weak self] in self?.blocked == true },
                    read: { [weak self] in await self?.readDetail() })
            }
            if detail.program == nil, detail.can("edit"), memories == nil, memoryError == nil { loadMemories() }
            if reviewWhenLoaded {
                reviewWhenLoaded = false
                if detail.can("turn-on") { turnOn.startReview() }
            }
            if resolveWhenLoaded {
                resolveWhenLoaded = false
                if resolvable { resolve.start() }
            }
        case .failure(let failure):
            loadError = failure.message
        }
    }

    private func loadSettings() {
        Task {
            switch await cli.background({ [name] in $0.routineSettings(name) }) {
            case .success(let list):
                settings = list
                describeSchedule()
            case .failure(let failure):
                loadError = failure.message
            }
        }
    }

    private func describeSchedule() {
        guard let cron = scheduleSetting?.valueText, !cron.isEmpty else {
            schedule = nil
            return
        }
        Task {
            schedule = try? await cli.background({ $0.describeSchedule(cron) }).get()
        }
    }

    func loadRuns() {
        Task {
            switch await cli.background({ [name] in $0.runs(name, limit: 50) }) {
            case .success(let list):
                runs = list
                runsError = nil
                if !openedLatestRun, let latest = list.first {
                    openedLatestRun = true
                    openRun(latest.id)
                }
            case .failure(let failure):
                runsError = failure.message
            }
        }
    }

    func toggleRun(_ id: String) {
        withAnimation(.easeInOut(duration: 0.18)) {
            if openRuns.remove(id) == nil { openRun(id) }
        }
    }

    func showRun(_ id: String) {
        tab = .runs
        openRun(id)
        shownRun = id
    }

    private func openRun(_ id: String) {
        openRuns.insert(id)
        guard runEntries[id] == nil else { return }
        Task {
            switch await cli.background({ $0.run(id) }) {
            case .success(let entry):
                runEntries[id] = entry
                runErrors[id] = nil
            case .failure(let failure):
                runErrors[id] = failure.message
            }
        }
    }

    func openReport(_ id: String) {
        Task {
            if let failure = await cli.background({ $0.openRun(id) }) { actionError = failure.message }
        }
    }

    func runNow() {
        let before = entry?.lastRun?.startedAt
        control(
            "run", "Starting…",
            until: { [weak self] in self.map { $0.running || $0.entry?.lastRun?.startedAt != before } ?? true })
    }

    func dryRun() {
        control("dry-run", "Starting dry run…")
    }

    func stop() {
        control("stop", "Stopping…", until: { [weak self] in !(self?.running ?? false) })
    }

    func setPaused(_ paused: Bool) {
        control(
            paused ? "pause" : "resume", paused ? "Pausing…" : "Resuming…",
            until: { [weak self] in self?.detail?.enabled != paused }, then: load)
    }

    func delete() {
        control("delete", "Deleting…", then: { self.onDeleted() })
    }

    private func control(
        _ action: String, _ label: String, until: (@MainActor () -> Bool)? = nil,
        then: @escaping () -> Void = {}
    ) {
        let (cli, taken) = (cli, detail?.action(action))
        Task {
            let failure = await pending.run(action, label: label, until: until) {
                await cli.background { $0.take(taken) }?.message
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
        let event = sampleEvent
        Task {
            let result = await cli.background {
                $0.take(FireOutput.self, fire, ["--event-json", event], timeout: .infinity)
            }
            firing = nil
            switch result {
            case .success(let output): fireResult = output
            case .failure(let failure): fireError = failure.message
            }
            if !dryRun { loadRuns() }
        }
    }

    func set(_ key: String, _ text: String) {
        apply(key) { $0.setSetting(key, text) }
    }

    func reset(_ key: String) {
        apply(key) { $0.resetSetting(key) }
    }

    private func apply(_ key: String, _ change: @escaping @Sendable (CLI) -> Result<SettingState, CLI.Failure>) {
        Task {
            errors[key] = await cli.background(change).failureMessage
            loadSettings()
            loadDetail()
        }
    }

    func loadMemories() {
        Task {
            switch await cli.background({ [name] in $0.memories(name) }) {
            case .success(let list): memories = list
            case .failure(let failure): memoryError = failure.message
            }
        }
    }

    func addMemory(_ text: String) async -> Bool {
        switch await cli.background({ [name] in $0.addMemory(text, routine: name) }) {
        case .success:
            memoryError = nil
            loadMemories()
            return true
        case .failure(let failure):
            memoryError = failure.message
            return false
        }
    }

    func removeMemory(_ id: String) {
        Task {
            memoryError = await cli.background({ $0.removeMemory(id) })?.message
            loadMemories()
        }
    }

    func toggleAccess() {
        withAnimation(.easeInOut(duration: 0.18)) { accessOpen.toggle() }
        if accessOpen, trustReview == nil, can("turn-on") { loadTrust() }
    }

    func loadTrust() {
        let review = detail?.action("review")
        Task {
            switch await cli.background({ $0.take(HookView.self, review) }) {
            case .success(let review):
                trustReview = review
                trustError = nil
            case .failure(let failure):
                trustError = failure.message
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
            if trustReview != nil { loadTrust() }
        }
    }

    func startTurnOn() { turnOn.start() }
}
