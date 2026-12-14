import Foundation

public enum NotificationFilter: String, CaseIterable, Hashable, Sendable {
    case waiting
    case system
    case run

    public var arguments: [String] {
        switch self {
        case .waiting: ["--waiting"]
        case .system: ["--source", "system"]
        case .run: ["--source", "run"]
        }
    }
}

extension CoreNotification {
    public var textLines: Int { waiting ? 4 : 2 }
}

extension CLI {
    public func notifications(_ filter: NotificationFilter?, limit: Int) -> Result<[CoreNotification], Failure> {
        callEach(
            CoreNotification.self,
            ["notifications", "list"] + (filter?.arguments ?? []) + ["--limit", String(limit)])
    }

    public func acknowledge(_ ids: [String]) -> Result<Components.Schemas.AckOutput, Failure> {
        call(Components.Schemas.AckOutput.self, ["notifications", "ack"] + ids)
    }

    public func acknowledgeAll() -> Result<Components.Schemas.AckOutput, Failure> {
        call(Components.Schemas.AckOutput.self, ["notifications", "ack", "--all"])
    }
}

@MainActor
public final class NotificationsModel: ObservableObject {
    let cli: CLI
    @Published public private(set) var notes: [CoreNotification] = []
    @Published public private(set) var more = false
    @Published public private(set) var loaded = false
    @Published public private(set) var loadError: String?
    @Published public private(set) var filter: NotificationFilter?
    @Published public private(set) var shown = NotificationsModel.page
    @Published public private(set) var waitingCount = 0
    @Published public private(set) var acknowledging: Set<String> = []
    @Published public private(set) var error: String?
    @Published public private(set) var words: Components.Schemas.Section?

    public static let page = 50

    public init(cli: CLI) { self.cli = cli }

    public func words(_ filter: NotificationFilter?) -> (title: String, text: String?) {
        guard let filter else { return (words?.emptyTitle ?? "", words?.empty) }
        let shown = words?.filters?.first { $0.filter.rawValue == filter.rawValue }
        return (shown?.emptyTitle ?? "", shown?.empty)
    }

    public func title(_ filter: NotificationFilter) -> String {
        words?.filters?.first { $0.filter.rawValue == filter.rawValue }?.title ?? ""
    }

    public func load() async {
        if words == nil, case .success(let sections) = await cli.background({ $0.sections() }) {
            words = sections.first { $0.name == .notifications }
        }
        let filter = filter
        let limit = shown + 1
        let result = await cli.background { $0.notifications(filter, limit: limit) }
        guard filter == self.filter, limit == shown + 1 else { return }
        switch result {
        case .success(let list):
            let page = Array(list.prefix(shown))
            if page != notes { notes = page }
            if more != (list.count > shown) { more = list.count > shown }
            if loadError != nil { loadError = nil }
        case .failure(let failure):
            loadError = failure.message
        }
        if !loaded { loaded = true }
    }

    public func choose(_ pill: NotificationFilter) async {
        filter = filter == pill ? nil : pill
        shown = Self.page
        await load()
    }

    public func showMore() async {
        shown += Self.page
        await load()
    }

    public func update(_ status: RunStatus?) async {
        let waiting = status?.pendingAcknowledgements ?? 0
        if waiting != waitingCount { waitingCount = waiting }
        await load()
    }

    public func acknowledge(_ id: String) async {
        await ack(id) { $0.acknowledge([id]).map { _ in () } }
    }

    public func acknowledgeAll() async {
        await ack("*") { $0.acknowledgeAll().map { _ in () } }
    }

    public func click(_ id: String) async -> Components.Schemas.ClickOutput? {
        error = nil
        switch await cli.background({ $0.openNotification(id) }) {
        case .success(let click): return click
        case .failure(let failure):
            error = failure.message
            return nil
        }
    }

    private func ack(_ key: String, _ work: @escaping @Sendable (CLI) -> Result<Void, CLI.Failure>) async {
        acknowledging.insert(key)
        error = nil
        let result = await cli.background(work)
        acknowledging.remove(key)
        if case .failure(let failure) = result { error = failure.message }
        await load()
    }
}
