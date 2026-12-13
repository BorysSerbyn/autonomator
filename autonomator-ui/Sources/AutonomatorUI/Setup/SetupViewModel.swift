import AutonomatorUICore
import SwiftUI

typealias SetupStep = Components.Schemas.SetupStep
typealias TemplateInfo = Components.Schemas.TemplateInfo

@MainActor
final class SetupViewModel: ObservableObject {
    let cli: CLI
    @Published var steps: [SetupStep] = []
    @Published var groups: [Components.Schemas.SetupGroup] = []
    @Published var done = false
    @Published var remaining = 0
    @Published var loaded = false
    @Published var loadError: String?
    @Published var errors: [String: String] = [:]
    @Published var working: Set<String> = []
    @Published var toggled: [String: Bool] = [:]

    @Published var templates: [TemplateInfo]?
    @Published var chosen: Set<String> = []
    @Published var projects: Set<String> = []
    @Published var prepared: Set<String> = []
    @Published var values: [String: [String: String]] = [:]
    @Published var backend: SettingState?
    @Published var backendSettings: [SettingState] = []
    @Published private(set) var turnOns: [String: TurnOn<HookView>] = [:]
    @Published private(set) var appReviews: [String: Components.Schemas.AppView] = [:]
    let granter: PermissionGranter
    var granted: () -> Void = {}
    private var autoStarted: Set<String> = []

    let openRoutine: (Destination) -> Void
    let changed: () -> Void
    private var generation = 0

    init(cli: CLI, openRoutine: @escaping (Destination) -> Void = { _ in }, changed: @escaping () -> Void = {}) {
        self.cli = cli
        self.openRoutine = openRoutine
        self.changed = changed
        granter = PermissionGranter(cli: cli)
        granter.openURL = { NSWorkspace.shared.open($0) }
        granter.granted = { [weak self] _ in
            self?.granted()
            self?.load()
        }
    }

    static func id(_ step: SetupStep) -> String { step.step.rawValue + ":" + (step.subject ?? "") }

    func isOpen(_ step: SetupStep) -> Bool { toggled[Self.id(step)] ?? (!step.done && step.optional != true) }

    func isOpen(_ group: SetupGroupSteps) -> Bool { toggled[group.id] ?? !group.allDone }

    func toggle(_ group: SetupGroupSteps) {
        let open = !isOpen(group)
        withAnimation(.easeInOut(duration: 0.18)) { toggled[group.id] = open }
    }

    func toggle(_ step: SetupStep) {
        let open = !isOpen(step)
        withAnimation(.easeInOut(duration: 0.18)) { toggled[Self.id(step)] = open }
        if open { prepare(step) }
    }

    func load() {
        generation += 1
        let mine = generation
        Task {
            let result = await cli.background { $0.setup() }
            guard mine == generation else { return }
            switch result {
            case .success(let output):
                steps = output.steps
                groups = output.groups
                done = output.done
                remaining = output.remaining
                loadError = nil
                for step in output.steps where isOpen(step) { prepare(step) }
                for step in output.steps where step.auto == true && !step.done && !autoStarted.contains(Self.id(step)) {
                    autoStarted.insert(Self.id(step))
                    for action in step.actions ?? [] { take(step, action) }
                }
            case .failure(let failure):
                loadError = failure.message
            }
            loaded = true
        }
    }

    private func prepare(_ step: SetupStep) {
        if step.step == .templates, templates == nil { loadTemplates(step) }
        if step.setting != nil { loadBackend(step) }
        if step.step == .turn_hyphen_on, let name = step.subject { review(name, step.section?.rawValue) }
    }

    func take(_ step: SetupStep, _ action: Action) {
        if action.review == true { return showReview(step) }
        if action.name == .allow, let permission = step.subject {
            Task { await granter.grant(permission) }
            return
        }
        run(step) { cli in action.name == .sign_hyphen_in ? cli.signIn(action) : cli.take(action) }
    }

    func loadTemplates(_ step: SetupStep) {
        Task {
            switch await cli.background({ $0.templates() }) {
            case .success(let list): templates = list
            case .failure(let failure): errors[Self.id(step)] = failure.message
            }
        }
    }

    var allProjects: [String] {
        var seen: [String] = []
        for project in (templates ?? []).compactMap(\.project) where !project.isEmpty && !seen.contains(project) {
            seen.append(project)
        }
        return seen
    }

    var offered: [TemplateInfo] {
        (templates ?? []).filter { ($0.project ?? "").isEmpty || projects.contains($0.project ?? "") }
    }

    func pickProject(_ project: String, _ on: Bool) {
        if on { projects.insert(project) } else { projects.remove(project) }
    }

    func choose(_ id: String, _ on: Bool) {
        if on { chosen.insert(id) } else { chosen.remove(id) }
    }

    func value(_ template: String, _ param: String) -> Binding<String> {
        Binding(
            get: { self.values[template]?[param] ?? "" },
            set: { self.values[template, default: [:]][param] = $0 })
    }

    func install(_ step: SetupStep) {
        let picked = offered.map(\.id).filter(chosen.contains)
        let typed = picked.map { id in
            (id, (values[id] ?? [:]).filter { !$0.value.isEmpty }.sorted { $0.key < $1.key }.map { ($0.key, $0.value) })
        }
        run(step) { cli in
            var failures: [String] = []
            for (id, values) in typed {
                if case .failure(let failure) = cli.installTemplate(id, values: values) {
                    failures.append("\(id): \(failure.message)")
                }
            }
            return failures.isEmpty ? nil : CLI.Failure(message: failures.joined(separator: "\n"))
        } then: {
            self.chosen = []
            self.loadTemplates(step)
        }
    }

    func loadBackend(_ step: SetupStep) {
        Task {
            switch await cli.background({ $0.appSettings() }) {
            case .success(let list):
                backend = list.first { $0.key == step.setting }
                backendSettings = (step.settings ?? []).compactMap { key in list.first { $0.key == key } }
                if backend == nil { errors[Self.id(step)] = "The core lists no setting for this step." }
            case .failure(let failure):
                errors[Self.id(step)] = failure.message
            }
        }
    }

    func setBackend(_ step: SetupStep, _ value: String) {
        guard let key = backend?.key else { return }
        backend?.valueText = value
        run(step) { cli in
            if case .failure(let failure) = cli.setSetting(key, value) { return failure }
            return nil
        }
    }

    func setBackendSetting(_ step: SetupStep, _ key: String, _ value: String?) {
        if let value, let index = backendSettings.firstIndex(where: { $0.key == key }) {
            backendSettings[index].valueText = value
        }
        run(step) { cli in
            let result = value.map { cli.setSetting(key, $0) } ?? cli.resetSetting(key)
            if case .failure(let failure) = result { return failure }
            return nil
        }
    }

    func confirmReviewed(_ step: SetupStep, _ action: Action) {
        let id = Self.id(step)
        guard appReviews[id] != nil else { return showReview(step) }
        run(step, { cli in cli.take(action) }, then: { [weak self] in self?.appReviews[id] = nil })
    }

    func cancelReview(_ step: SetupStep) { appReviews[Self.id(step)] = nil }

    private func showReview(_ step: SetupStep) {
        let id = Self.id(step)
        errors[id] = nil
        guard let review = step.actions?.first(where: { $0.name == .review }) else {
            errors[id] = CLI.notOffered.message
            return
        }
        Task {
            switch await cli.background({ $0.take(Components.Schemas.AppView.self, review) }) {
            case .success(let app): appReviews[id] = app
            case .failure(let failure): errors[id] = failure.message
            }
        }
    }

    private func review(_ name: String, _ section: String?) {
        let turnOn = turnOns[name] ?? makeTurnOn(name, section: SidebarSection(rawValue: section ?? "") ?? .routines)
        Task { await turnOn.load() }
    }

    private func makeTurnOn(_ name: String, section: SidebarSection) -> TurnOn<HookView> {
        let turnOn = TurnOn(name: name, cli: cli) { $0.runnable(name, in: section) }
        turnOn.granter.openURL = { NSWorkspace.shared.open($0) }
        turnOn.granter.granted = { [weak self] _ in self?.granted() }
        turnOn.turnedOn = { [weak self] in
            self?.changed()
            self?.load()
        }
        turnOns[name] = turnOn
        return turnOn
    }

    private func run(
        _ step: SetupStep, _ work: @escaping @Sendable (CLI) -> CLI.Failure?, then: @escaping () -> Void = {}
    ) {
        let id = Self.id(step)
        working.insert(id)
        Task {
            let failure = await cli.background(work)
            working.remove(id)
            errors[id] = failure?.message
            if failure == nil { changed() }
            then()
            load()
        }
    }
}
