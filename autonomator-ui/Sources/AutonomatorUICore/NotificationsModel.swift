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
    public let reveal = Reveal()
    @Published public private(set) var notes: [CoreNotification] = []
    @Published public private(set) var more = false
    @Published public private(set) var loaded = false
    @Published public private(set) var loadError: String?
    @Published private var wanted = Listing()
    @Published private var shown = Listing()
    @Published public private(set) var waitingCount = 0
    @Published public private(set) var acknowledging: Set<String> = []
    @Published public private(set) var error: String?
    @Published public var words: Components.Schemas.Section?

    public nonisolated static let page = 50

    public var filter: NotificationFilter? { wanted.filter }
    public var shownFilter: NotificationFilter? { shown.filter }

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

    public func load() async {
        let asked = wanted
        answered(asked, await read(asked))
    }

    private typealias Notes = Result<[CoreNotification], CLI.Failure>

    private func read(_ asked: Listing) async -> (notes: Notes, waiting: Notes) {
        let flags = words?.filters?.first { $0.filter.rawValue == asked.filter?.rawValue }
        let notes = await cli.background {
            $0.notificationsList(limit: asked.count + 1, source: flags?.source, waiting: flags?.waiting == true)
        }
        return (notes, await cli.background { $0.notificationsList(waiting: true) })
    }

    private func answered(_ asked: Listing, _ answer: (notes: Notes, waiting: Notes)) {
        if case .success(let list) = answer.waiting, list.count != waitingCount { waitingCount = list.count }
        guard asked == wanted else { return }
        if shown != asked { shown = asked }
        switch answer.notes {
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
        let asked = Listing(filter: filter == pill ? nil : pill)
        wanted = asked
        await patiently {
            await self.read(asked)
        } late: { [self] in
            guard asked == wanted, asked != shown else { return }
            (shown, notes, more, loaded, loadError) = (asked, [], false, false, nil)
        } then: {
            self.answered(asked, $0)
        }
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
