import AutonomatorUICore
import SwiftUI

typealias SetupProblem = Components.Schemas.SetupProblem

extension SetupProblem {
    var target: Target {
        Target(
            action: action.rawValue, url: url, routine: routine, run: run, gaps: gaps, review: review, stream: stream)
    }
}

@MainActor
final class SetupViewModel: ObservableObject {
    let cli: CLI
    @Published var problems: [SetupProblem] = []
    @Published var settings: [SettingState] = []
    @Published var loadError: String?
    @Published var errors: [String: String] = [:]
    @Published var working: Set<String> = []
    let granter: PermissionGranter
    var granted: () -> Void = {}

    let open: (Target) -> Void
    let changed: () -> Void
    private let newest = Newest<
        (setup: Result<Components.Schemas.SetupOutput, CLI.Failure>, settings: [SettingState]?)
    >()

    init(cli: CLI, open: @escaping (Target) -> Void = { _ in }, changed: @escaping () -> Void = {}) {
        self.cli = cli
        self.open = open
        self.changed = changed
        granter = PermissionGranter(cli: cli)
        granter.openURL = { NSWorkspace.shared.open($0) }
        granter.granted = { [weak self] _ in
            self?.granted()
            self?.load()
        }
    }

    func load() { Task { await read() } }

    func read() async {
        let result = await newest.read { [cli] in
            let setup = await cli.background { $0.setup() }
            guard case .success(let output) = setup,
                output.problems.contains(where: { $0.actions.contains { $0.setting != nil } })
            else { return (setup, nil) }
            return (setup, try? await cli.background { $0.settingsList(scope: "app") }.get())
        }
        if let list = result.settings { settings = list }
        switch result.setup {
        case .success(let output):
            problems = output.problems
            loadError = nil
        case .failure(let failure):
            loadError = failure.message
        }
    }

    func take(_ problem: SetupProblem, _ action: Action) {
        if action.review == true { return open(problem.target) }
        if action.name == .allow, let permission = action.command.last {
            Task { await granter.grant(permission) }
            return
        }
        run(problem) { cli in action.name == .sign_hyphen_in ? cli.signIn(action) : cli.take(action) }
    }

    func set(_ problem: SetupProblem, _ key: String, _ value: String?) {
        run(problem) { cli in
            let result = value.map { cli.settingsSet(key, value: $0) } ?? cli.settingsReset(key)
            if case .failure(let failure) = result { return failure }
            return nil
        }
    }

    private func run(_ problem: SetupProblem, _ work: @escaping @Sendable (CLI) -> CLI.Failure?) {
        let id = problem.text
        working.insert(id)
        Task {
            let failure = await cli.background(work)
            working.remove(id)
            errors[id] = failure?.message
            if failure == nil { changed() }
            load()
        }
    }
}
