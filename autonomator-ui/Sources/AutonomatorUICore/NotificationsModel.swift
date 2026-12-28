import Foundation

public enum NotificationFilter: String, CaseIterable, Hashable, Sendable {
    case waiting
    case system
    case run
}

extension CoreNotification {
    public var textLines: Int { waiting ? 4 : 2 }
}

@MainActor
public final class NotificationsModel: ObservableObject {
    let cli: CLI
    public let reveal = Reveal()
    @Published private var all: [CoreNotification] = []
    @Published private var count = page
    @Published public private(set) var filter: NotificationFilter?
    @Published public private(set) var loaded = false
    @Published public private(set) var loadError: String?
    @Published public private(set) var acknowledging: Set<String> = []
    @Published public private(set) var error: String?
    @Published public var words: Components.Schemas.Section?

    private var following: Following?

    public nonisolated static let page = 50

    public var notes: [CoreNotification] { Array(passing.prefix(count)) }
    public var more: Bool { passing.count > count }
    public var waitingCount: Int { all.filter(\.waiting).count }

    private var passing: [CoreNotification] {
        guard let flags = words?.filters?.first(where: { $0.filter.rawValue == filter?.rawValue }) else { return all }
        return all.filter {
            (flags.waiting != true || $0.waiting) && (flags.source == nil || $0.source.rawValue == flags.source)
        }
    }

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

    public func load() {
        guard following == nil else { return }
        let heard = reveal.need()
        following = Following.list(cli: cli, arguments: ["notifications", "list"]) { [weak self] (list: Result<[CoreNotification], CLI.Failure>) in
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    self?.followed(list)
                    heard()
                }
            }
        }
        following?.start()
    }

    public func left() {
        following?.stop()
        following = nil
    }

    deinit { following?.stop() }

    private func followed(_ list: Result<[CoreNotification], CLI.Failure>) {
        switch list {
        case .success(let list): (all, loadError) = (list, nil)
        case .failure(let failure): loadError = failure.message
        }
        loaded = true
    }

    public func choose(_ pill: NotificationFilter) {
        (filter, count) = (filter == pill ? nil : pill, Self.page)
    }

    public func showMore() { count += Self.page }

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
    }
}
