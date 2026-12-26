import Foundation

public enum NotificationFilter: String, CaseIterable, Hashable, Sendable {
    case waiting
    case system
    case run
}

extension CoreNotification {
    public var textLines: Int { waiting ? 4 : 2 }
}

private struct Listing: Equatable {
    var filter: NotificationFilter?
    var count = NotificationsModel.page
}

@MainActor
public final class NotificationsModel: ObservableObject {
    let cli: CLI
    @Published public private(set) var notes: [CoreNotification] = []
    @Published public private(set) var more = false
    @Published public private(set) var loaded = false
    @Published public private(set) var loadError: String?
    @Published private var shown = Listing()
    private var wanted = Listing()
    @Published public private(set) var waitingCount = 0
    @Published public private(set) var acknowledging: Set<String> = []
    @Published public private(set) var error: String?
    @Published public var words: Components.Schemas.Section?

    public nonisolated static let page = 50

    public var filter: NotificationFilter? { shown.filter }

    public init(cli: CLI, words: Components.Schemas.Section?) {
        self.cli = cli
        self.words = words
    }

    public func words(_ filter: NotificationFilter?) -> (title: String, text: String?) {
        guard let filter else { return (words?.emptyTitle ?? "", words?.empty) }
        let shown = words?.filters?.first { $0.filter.rawValue == filter.rawValue }
        return (shown?.emptyTitle ?? "", shown?.empty)
    }

    public func title(_ filter: NotificationFilter) -> String {
        words?.filters?.first { $0.filter.rawValue == filter.rawValue }?.title ?? ""
    }

    public func load() async { await read()() }

    private func read() async -> @MainActor () -> Void {
        let asked = wanted
        let flags = words?.filters?.first { $0.filter.rawValue == asked.filter?.rawValue }
        let result = await cli.background {
            $0.notificationsList(limit: asked.count + 1, source: flags?.source, waiting: flags?.waiting == true)
        }
        let waiting = await cli.background { $0.notificationsList(waiting: true) }
        return {
            if case .success(let list) = waiting, list.count != self.waitingCount { self.waitingCount = list.count }
            if asked == self.wanted { self.answered(asked, result) }
        }
    }

    private func answered(_ asked: Listing, _ result: Result<[CoreNotification], CLI.Failure>) {
        if shown != asked { shown = asked }
        switch result {
        case .success(let list):
            let page = Array(list.prefix(asked.count))
            if page != notes { notes = page }
            if more != (list.count > asked.count) { more = list.count > asked.count }
            if loadError != nil { loadError = nil }
        case .failure(let failure):
            loadError = failure.message
        }
        if !loaded { loaded = true }
    }

    public func choose(_ pill: NotificationFilter) async {
        let asked = Listing(filter: wanted.filter == pill ? nil : pill)
        wanted = asked
        await patiently(
            late: {
                guard asked == self.wanted, asked != self.shown else { return }
                (self.shown, self.notes, self.more, self.loaded, self.loadError) = (asked, [], false, false, nil)
            }, read)
    }

    public func showMore() async {
        wanted.count += Self.page
        await load()
    }

    public func acknowledge(_ id: String) async {
        await ack(id) { $0.notificationsAck([id]).map { _ in () } }
    }

    public func acknowledgeAll() async {
        await ack("*") { $0.notificationsAck(all: true).map { _ in () } }
    }

    public func click(_ id: String) async -> Components.Schemas.ClickOutput? {
        error = nil
        switch await cli.background({ $0.notificationsOpen(id) }) {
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
