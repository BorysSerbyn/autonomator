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
    @Published var accessOpen = false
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

    init(name: String, cli: CLI, status: RunStatus?) {
        self.name = name
        self.cli = cli
        self.status = status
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
            await self?.readDetail(withSettings: true)
            self?.loadRuns()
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

    func load() {
        loadDetail(withSettings: true)
        loadRuns()
    }

    func update(_ status: RunStatus?) {
        let changed = status?.routine(name) != self.status?.routine(name)
        self.status = status
        if changed {
            loadDetail()
            loadRuns()
            Task { await turnOn.statusChanged() }
        }
    }

    private var blocked: Bool { !(detail?.dependencies ?? []).blocking.isEmpty }

    private func loadDetail(withSettings: Bool = false) {
        Task { await readDetail(withSettings: withSettings) }
    }

    private func readDetail(withSettings: Bool = false) async {
        switch await cli.background({ [name] in $0.automationsShow(name) }) {
        case .success(let detail):
            if withSettings, detail.can("edit") { loadSettings() }
            granter.saw(detail.dependencies.permissions)
            if self.detail == nil, sampleEvent.isEmpty, let sample = detail.sampleEvent { sampleEvent = sample }
            self.detail = detail
            loadError = nil
            if blocked {
                granter.watch(
                    every: .seconds(3), while: { [weak self] in self?.blocked == true },
                    read: { [weak self] in await self?.readDetail() })
            }
            if detail.can("memories"), memories == nil, memoryError == nil { loadMemories() }
            if reviewWhenLoaded {
                reviewWhenLoaded = false
                if detail.can("turn-on") { turnOn.open() }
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
            switch await cli.background({ [name] in $0.settingsList(routine: name) }) {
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
            schedule = try? await cli.background({ $0.scheduleDescribe(cron) }).get()
        }
    }

    func loadRuns() {
        Task {
            switch await cli.background({ [name] in $0.runs(name, limit: 50).map(\.runs) }) {
            case .success(let list):
                runs = list
                runsError = nil
                if !openedLatestRun, let latest = list.first?.id {
                    openedLatestRun = true
                    openRun(latest)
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
            switch await cli.background({ $0.runsShow(id) }) {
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
            loadSettings()
            loadDetail()
        }
    }

    func loadMemories() {
        Task {
            switch await cli.background({ [name] in $0.memoryList(routine: name) }) {
            case .success(let list): memories = list
            case .failure(let failure): memoryError = failure.message
            }
        }
    }

    func addMemory(_ text: String) async -> Bool {
        switch await cli.background({ [name] in $0.memoryAdd(text, routine: name) }) {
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
            memoryError = await cli.background({ $0.memoryRm(id) })?.message
            loadMemories()
        }
    }

    func toggleAccess() {
        withAnimation(.easeInOut(duration: 0.18)) { accessOpen.toggle() }
        if accessOpen, turnOn.review == nil, can("turn-on") { Task { await turnOn.load() } }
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
