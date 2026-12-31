import AutonomatorUICore
import SwiftUI

typealias SetupProblem = Components.Schemas.SetupProblem
typealias SetupStep = Components.Schemas.SetupStep

extension Action {
    var work: String { command.joined(separator: " ") }
}

extension SetupStep {
    var work: String { button?.work ?? text }
    var permission: String? { button.flatMap { $0.name == .allow ? $0.command.last : nil } }

    var target: Target {
        Target(
            action: action.rawValue, url: url, routine: routine, run: run, gaps: gaps, review: review, stream: stream,
            page: page)
    }
}

@MainActor
final class SetupViewModel: ObservableObject, Page {
    let cli: CLI
    let reveal = Reveal()
    @Published var problems: [SetupStep] = []
    @Published var settings: [SettingState] = []
    @Published var loadError: String?
    @Published var errors: [String: String] = [:]
    @Published var working: Set<String> = []
    @Published var adding: AddProvider?
    let granter: PermissionGranter
    var granted: () -> Void = {}

    let open: (Target) -> Void
    let changed: () -> Void
    private var following: Following?

    init(cli: CLI, open: @escaping (Target) -> Void = { _ in }, changed: @escaping () -> Void = {}) {
        self.cli = cli
        self.open = open
        self.changed = changed
        granter = PermissionGranter(cli: cli)
        granter.openURL = { NSWorkspace.shared.open($0) }
        granter.granted = { [weak self] _ in self?.granted() }
    }

    func load() {
        guard following == nil else { return }
        let heard = reveal.need()
        following = Following.started(cli: cli, arguments: ["setup"]) {
            [weak self] (pushed: Result<Components.Schemas.SetupOutput, CLI.Failure>) in
            self?.followed(pushed)
            heard()
        }
    }

    func left() {
        following?.stop()
        following = nil
    }

    deinit { following?.stop() }

    private func followed(_ pushed: Result<Components.Schemas.SetupOutput, CLI.Failure>) {
        switch pushed {
        case .success(let setup):
            forgetGone(setup.problems)
            (problems, loadError) = (setup.problems, nil)
            loadSettings()
        case .failure(let failure): loadError = failure.message
        }
    }

    private func forgetGone(_ left: [SetupStep]) {
        for gone in problems where !left.contains(where: { $0.work == gone.work }) {
            errors[gone.work] = nil
            if let permission = gone.permission { granter.forget(permission) }
        }
    }

    func checkAgain() {
        Task { followed(await cli.background { $0.setup() }) }
    }

    private func loadSettings() {
        guard problems.contains(where: { $0.actions.contains { $0.setting != nil } }) else { return }
        reveal.need { [self] in
            let listed = await cli.background { $0.settingsList(scope: "providers") }
            if case .success(let list) = listed { settings = list }
        }
    }

    func take(_ problem: SetupStep, _ action: Action) {
        if action.review == true { return open(problem.target) }
        if action.name == .allow, let permission = action.command.last {
            Task { await granter.grant(permission) }
            return
        }
        if action.name == .add { return add() }
        run(action.work) { cli in action.name == .sign_hyphen_in ? cli.signIn(action) : cli.take(action) }
    }

    private func add() {
        let adding = AddProvider(cli: cli) { [weak self] _, signIn in
            self?.adding = nil
            self?.changed()
            if let signIn { self?.run(signIn.work) { $0.signIn(signIn) } }
        }
        self.adding = adding
        Task { await adding.look() }
    }

    func set(_ problem: SetupStep, _ key: String, _ value: String?) {
        run(problem.work) { cli in
            let result = value.map { cli.settingsSet(key, value: $0) } ?? cli.settingsReset(key)
            if case .failure(let failure) = result { return failure }
            return nil
        }
    }

    private func run(_ id: String, _ work: @escaping @Sendable (CLI) -> CLI.Failure?) {
        working.insert(id)
        Task {
            let failure = await cli.background(work)
            working.remove(id)
            errors[id] = failure?.message
            loadSettings()
            if failure == nil { changed() }
        }
    }
}
