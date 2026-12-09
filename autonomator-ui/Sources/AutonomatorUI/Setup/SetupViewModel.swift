import AutonomatorUICore
import SwiftUI

typealias SetupStep = Components.Schemas.SetupStep
typealias TemplateInfo = Components.Schemas.TemplateInfo

@MainActor
final class SetupViewModel: ObservableObject {
    let cli: CLI
    @Published var steps: [SetupStep] = []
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
    @Published var reviews: [String: TrustReview] = [:]
    @Published var reviewErrors: [String: String] = [:]
    @Published var signingIn: String?
    @Published var signInError: String?
    lazy var granter: PermissionGranter = {
        let granter = PermissionGranter(cli: cli, app: AppInfo.name)
        granter.openURL = { NSWorkspace.shared.open($0) }
        granter.asked = { [weak self] in self?.load() }
        return granter
    }()
    private var autoStarted: Set<String> = []

    let openRoutine: (String) -> Void
    let changed: () -> Void
    private var generation = 0

    init(cli: CLI, openRoutine: @escaping (String) -> Void = { _ in }, changed: @escaping () -> Void = {}) {
        self.cli = cli
        self.openRoutine = openRoutine
        self.changed = changed
    }

    static func id(_ step: SetupStep) -> String { step.step.rawValue + ":" + (step.subject ?? "") }

    func isOpen(_ step: SetupStep) -> Bool { toggled[Self.id(step)] ?? (!step.done && step.optional != true) }

    func isOpen(_ group: SetupGroup) -> Bool { toggled[group.id] ?? !group.allDone }

    func toggle(_ group: SetupGroup) {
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
                done = output.done
                remaining = output.remaining
                loadError = nil
                for step in output.steps where isOpen(step) { prepare(step) }
                for step in output.steps where step.auto == true && !step.done && !autoStarted.contains(Self.id(step)) {
                    autoStarted.insert(Self.id(step))
                    act(step)
                }
            case .failure(let failure):
                loadError = failure.message
            }
            loaded = true
        }
    }

    private func prepare(_ step: SetupStep) {
        switch step.step {
        case .templates: if templates == nil { loadTemplates(step) }
        case .backend: loadBackend(step)
        case .turn_hyphen_on: if let routine = step.subject { review(routine, step) }
        case .routine, .sign_hyphen_in, .usage, .mcp, .app: break
        }
    }

    private func act(_ step: SetupStep) {
        switch step.step {
        case .mcp: connectClaudeCode(step)
        case .usage: setUpUsage(step)
        case .templates, .backend, .routine, .sign_hyphen_in, .turn_hyphen_on, .app: break
        }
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

    func signIn(_ step: SetupStep) {
        guard let server = step.signIn else { return }
        run(step) { $0.signIn(server) }
    }

    func review(_ routine: String, _ step: SetupStep) {
        reviewErrors[routine] = nil
        Task {
            switch await cli.background({ $0.trustCheck(routine) }) {
            case .success(let review):
                reviews[routine] = review
                granter.saw(review.permissions ?? [])
            case .failure(let failure): reviewErrors[routine] = failure.message
            }
        }
    }

    func signIn(named name: String, kind: String? = nil) {
        signingIn = name
        Task {
            let failure = await cli.background { $0.signIn(name, kind: kind) }
            signingIn = nil
            signInError = failure?.message
            if failure == nil { changed() }
            load()
        }
    }

    func turnOn(_ step: SetupStep) {
        guard let routine = step.subject else { return }
        run(step) { cli in
            if case .failure(let failure) = cli.turnOn(routine) { return failure }
            return nil
        }
    }

    func connectClaudeCode(_ step: SetupStep) {
        run(step) { cli in
            if case .failure(let failure) = cli.connectClaudeCode() { return failure }
            return nil
        }
    }

    func setUpUsage(_ step: SetupStep) {
        run(step) { cli in
            if case .failure(let failure) = cli.installStatusLine() { return failure }
            return nil
        }
    }

    func openApp(_ step: SetupStep) {
        guard let plugin = step.subject else { return }
        run(step) { cli in
            if case .failure(let failure) = cli.openApp(plugin: plugin) { return failure }
            return nil
        }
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
