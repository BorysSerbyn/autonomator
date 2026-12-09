import Foundation

public typealias TemplateUpdate = Components.Schemas.TemplateUpdate

extension TemplateUpdate {
    public var blockedReason: String? {
        guard let blocked, !blocked.isEmpty else { return nil }
        return blocked
    }

    public var versions: String? {
        let from = installedVersion?.isEmpty == false ? installedVersion : nil
        let to = version?.isEmpty == false ? version : nil
        switch (from, to) {
        case (nil, nil): return nil
        case (let from?, nil): return "\(from) →"
        case (nil, let to?): return "→ \(to)"
        case (let from?, let to?): return "\(from) → \(to)"
        }
    }
}

extension CLI {
    static let overrideTimeout: TimeInterval = 30 * 60

    public func outdatedTemplates() -> Result<[TemplateUpdate], Failure> {
        call([TemplateUpdate].self, ["templates", "outdated"])
    }

    public func overrideTemplates(_ names: [String]) -> Result<Components.Schemas.OverrideOutput, Failure> {
        call(Components.Schemas.OverrideOutput.self, ["templates", "override"] + names, timeout: Self.overrideTimeout)
    }

    public func skipTemplates(_ names: [String]) -> Result<Components.Schemas.SkipOutput, Failure> {
        call(Components.Schemas.SkipOutput.self, ["templates", "skip"] + names)
    }
}

@MainActor
public final class TemplateUpdates: ObservableObject {
    public enum Phase: Equatable, Sendable {
        case choosing
        case overriding
        case skipping
        case done
    }

    let cli: CLI
    @Published public private(set) var updates: [TemplateUpdate] = []
    @Published public private(set) var loaded = false
    @Published public private(set) var ticked: Set<String> = []
    @Published public private(set) var phase = Phase.choosing
    @Published public private(set) var overridden: [Components.Schemas.Overridden] = []
    @Published public private(set) var error: String?

    public init(cli: CLI) { self.cli = cli }

    public var busy: Bool { phase == .overriding || phase == .skipping }

    public var undecided: Bool { phase == .choosing && !updates.isEmpty }

    public func load() async {
        let result = await cli.background { $0.outdatedTemplates() }
        switch result {
        case .success(let list):
            updates = list
            let names = Set(selectable.map(\.name))
            ticked.formIntersection(names)
        case .failure(let failure):
            error = failure.message
        }
        loaded = true
    }

    public var selectable: [TemplateUpdate] { updates.filter { $0.blockedReason == nil } }

    public func isTicked(_ name: String) -> Bool { ticked.contains(name) }

    public func setTicked(_ name: String, _ on: Bool) {
        guard !busy, selectable.contains(where: { $0.name == name }) else { return }
        if on { ticked.insert(name) } else { ticked.remove(name) }
    }

    public func selectAll() {
        guard !busy else { return }
        ticked = Set(selectable.map(\.name))
    }

    public var canOverride: Bool { phase == .choosing && !toOverride.isEmpty }

    public var toOverride: [String] { selectable.map(\.name).filter(ticked.contains) }

    public var toSkip: [String] {
        let with = Set(updates.filter { ticked.contains($0.name) }.flatMap { $0.with ?? [] })
        return selectable.map(\.name).filter { !ticked.contains($0) && !with.contains($0) }
    }

    public func override() async {
        guard canOverride else { return }
        let names = toOverride
        let skip = toSkip
        phase = .overriding
        error = nil
        switch await cli.background({ $0.overrideTemplates(names) }) {
        case .success(let output):
            overridden = output.overridden
        case .failure(let failure):
            await load()
            error = failure.message
            phase = .choosing
            return
        }
        if !skip.isEmpty, case .failure(let failure) = await cli.background({ $0.skipTemplates(skip) }) {
            error = failure.message
        }
        phase = .done
    }

    @discardableResult
    public func notNow() async -> Bool {
        guard undecided else { return true }
        let names = updates.map(\.name)
        phase = .skipping
        error = nil
        if case .failure(let failure) = await cli.background({ $0.skipTemplates(names) }) {
            error = failure.message
            phase = .choosing
            return false
        }
        phase = .done
        return true
    }
}
