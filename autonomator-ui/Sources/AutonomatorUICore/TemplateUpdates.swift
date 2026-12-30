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

@MainActor
public final class TemplateUpdates: ObservableObject {
    static let overrideTimeout: TimeInterval = 30 * 60

    public enum Phase: Equatable, Sendable {
        case choosing
        case overriding
        case skipping
        case done
    }

    let cli: CLI
    public let reveal = Reveal()
    @Published public private(set) var updates: [TemplateUpdate] = []
    @Published public private(set) var ticked: Set<String> = []
    @Published public private(set) var phase = Phase.choosing
    @Published public private(set) var overridden: [Components.Schemas.Overridden] = []
    @Published public private(set) var error: String?

    public init(cli: CLI) { self.cli = cli }

    public var busy: Bool { phase == .overriding || phase == .skipping }

    public var undecided: Bool { phase == .choosing && !updates.isEmpty }

    public func load() async {
        let result = await cli.background { $0.templatesOutdated() }
        switch result {
        case .success(let list):
            updates = list
            let ids = Set(selectable.map(\.id))
            ticked.formIntersection(ids)
        case .failure(let failure):
            error = failure.message
        }
    }

    public var selectable: [TemplateUpdate] { updates.filter { $0.blockedReason == nil } }

    public func isTicked(_ id: String) -> Bool { ticked.contains(id) }

    public func setTicked(_ id: String, _ on: Bool) {
        guard !busy, selectable.contains(where: { $0.id == id }) else { return }
        if on { ticked.insert(id) } else { ticked.remove(id) }
    }

    public func selectAll() {
        guard !busy else { return }
        ticked = Set(selectable.map(\.id))
    }

    public var canOverride: Bool { phase == .choosing && !toOverride.isEmpty }

    public var toOverride: [String] { selectable.map(\.id).filter(ticked.contains) }

    public func override() async {
        guard canOverride else { return }
        let (ids, limit) = (toOverride, Self.overrideTimeout)
        phase = .overriding
        error = nil
        switch await cli.background({ $0.within(limit).templatesOverride(ids, skipRest: true) }) {
        case .success(let output):
            overridden = output.overridden
        case .failure(let failure):
            await load()
            error = failure.message
            phase = .choosing
            return
        }
        phase = .done
    }

    @discardableResult
    public func notNow() async -> Bool {
        guard undecided else { return true }
        phase = .skipping
        error = nil
        if case .failure(let failure) = await cli.background({ $0.templatesSkip(all: true) }) {
            error = failure.message
            phase = .choosing
            return false
        }
        phase = .done
        return true
    }
}
