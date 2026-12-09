import AutonomatorUICore
import Combine
import SwiftUI

@MainActor
final class RoutineModel: ObservableObject, RunHistoryModel, MemoriesModel {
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
    @Published var detail: RoutineDetail?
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
    @Published var trustReview: TrustReview?
    @Published var trustError: String?
    @Published var accessOpen = false
    let turnOn: TurnOn
    let granter: PermissionGranter
    let bugReport: BugReport
    private var watchingPermissions = false
    @Published var signingIn: String?
    @Published var signInError: String?
    @Published var actionError: String?
    let pending: PendingAction
    private var pendingChanges: AnyCancellable?
    var working: Bool { pending.busy }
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
        turnOn = TurnOn(name: name, kind: .routine, cli: cli, pending: pending)
        resolve = Resolve(name: name, kind: .routine, cli: cli)
        granter = PermissionGranter(cli: cli, app: AppInfo.name)
        bugReport = BugReport(name: name, kind: .routine, cli: cli)
        pendingChanges = pending.objectWillChange.sink { [weak self] in self?.objectWillChange.send() }
        turnOn.turnedOn = { [weak self] in self?.load() }
        turnOn.needed = { [weak self] in self?.can("turn-on") == true }
        turnOn.trusted = { [weak self] in self?.detail?.trusted == true }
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
    var isProgram: Bool { detail?.isProgram ?? false }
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

    private func watchPermissions() {
        guard !watchingPermissions else { return }
        watchingPermissions = true
        Task { [weak self] in
            while true {
                try? await Task.sleep(for: .seconds(3))
                guard let self else { return }
                guard !(self.detail?.permissions ?? []).blocking.isEmpty else {
                    self.watchingPermissions = false
                    return
                }
                self.loadDetail()
            }
        }
    }

    private func loadDetail(withSettings: Bool = false) {
        Task {
            switch await cli.background({ [name] in $0.routine(name) }) {
            case .success(let detail):
                defer { pending.settle() }
                if withSettings, detail.can("edit") { loadSettings() }
                granter.saw(detail.permissions ?? [])
                if !(detail.permissions ?? []).blocking.isEmpty { watchPermissions() }
                self.detail = detail
                loadError = nil
                if !detail.isProgram, detail.can("edit"), memories == nil, memoryError == nil { loadMemories() }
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

    func runNow(dryRun: Bool) {
        let before = entry?.lastRun?.startedAt
        let started: (@MainActor () -> Bool)? =
            dryRun
            ? nil
            : { @MainActor [weak self] in self.map { $0.running || $0.entry?.lastRun?.startedAt != before } ?? true }
        control(dryRun ? "dry-run" : "run", dryRun ? "Starting dry run…" : "Starting…", until: started) { [name] in
            $0.start(name, dryRun: dryRun).map { _ in () }
        }
    }

    func stop() {
        let stopped: @MainActor () -> Bool = { [weak self] in !(self?.running ?? false) }
        control("stop", "Stopping…", until: stopped) { [name] in $0.stop(name).map { _ in () } }
    }

    func setPaused(_ paused: Bool) {
        control(
            paused ? "pause" : "resume", paused ? "Pausing…" : "Resuming…",
            until: { [weak self] in self?.detail?.enabled != paused },
            { [name] in $0.setRoutinePaused(name, paused).map { _ in () } }, then: load)
    }

    func delete() {
        control("delete", "Deleting…", { [name] in $0.deleteRoutine(name).map { _ in () } }, then: { self.onDeleted() })
    }

    private func control(
        _ action: String, _ label: String, until: (@MainActor () -> Bool)? = nil,
        _ work: @escaping @Sendable (CLI) -> Result<Void, CLI.Failure>, then: @escaping () -> Void = {}
    ) {
        let cli = cli
        Task {
            let failure = await pending.run(action, label: label, until: until) {
                await cli.background(work).failureMessage
            }
            actionError = failure
            if failure == nil { then() }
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
            let result = await cli.background(change)
            if case .failure(let failure) = result {
                errors[key] = failure.message
            } else {
                errors[key] = nil
            }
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
        let result = await cli.background { [name] in $0.addMemory(text, routine: name) }
        switch result {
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
            if let failure = await cli.background({ $0.removeMemory(id) }) {
                memoryError = failure.message
            } else {
                memoryError = nil
            }
            loadMemories()
        }
    }

    func toggleAccess() {
        withAnimation(.easeInOut(duration: 0.18)) { accessOpen.toggle() }
        if accessOpen, trustReview == nil, can("turn-on") { loadTrust() }
    }

    func loadTrust() {
        Task {
            switch await cli.background({ [name] in $0.trustCheck(name) }) {
            case .success(let review):
                trustReview = review
                trustError = nil
            case .failure(let failure):
                trustError = failure.message
            }
        }
    }

    func signIn(_ signInName: String) {
        signingIn = signInName
        Task {
            let failure = await cli.background { $0.signIn(signInName, kind: "program") }
            signingIn = nil
            signInError = failure?.message
            loadDetail()
            if trustReview != nil { loadTrust() }
        }
    }

    func startTurnOn() { turnOn.start() }
}
