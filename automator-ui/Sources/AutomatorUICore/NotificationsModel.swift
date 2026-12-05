import Foundation

/// Which notifications Notifications shows: one pill at a time, or none
/// (every one). Each is a filter of the core's (`notifications list`).
public enum NotificationFilter: String, CaseIterable, Hashable, Sendable {
    /// Those waiting for me to acknowledge them (`--waiting`).
    case waiting
    /// The system's: what the app itself tells me (`--source system`).
    case system
    /// What routines and hooks asked for in their runs (`--source run`).
    case run

    /// Its pill's text.
    public var title: String {
        switch self {
        case .waiting: "Needs acknowledgement"
        case .system: "System"
        case .run: "Routines & hooks"
        }
    }

    /// Its flags to `notifications list`.
    public var arguments: [String] {
        switch self {
        case .waiting: ["--waiting"]
        case .system: ["--source", "system"]
        case .run: ["--source", "run"]
        }
    }
}

extension CoreNotification {
    /// How many lines of its text its row in Notifications shows: four
    /// while it waits to be acknowledged (its row is taller, Acknowledge
    /// under the text), else two.
    public var textLines: Int { waiting ? 4 : 2 }
}

extension CLI {
    /// The app's notifications as the core orders them (those waiting
    /// first, then the rest, each newest first), filtered, at most limit
    /// (`notifications list [--waiting | --source …] --limit N`).
    public func notifications(_ filter: NotificationFilter?, limit: Int) -> Result<[CoreNotification], Failure> {
        call(
            [CoreNotification].self,
            ["notifications", "list", "--local"] + (filter?.arguments ?? []) + ["--limit", String(limit)])
    }

    /// Acknowledges notifications (`notifications ack <id>...`).
    public func acknowledge(_ ids: [String]) -> Result<Components.Schemas.AckOutput, Failure> {
        call(Components.Schemas.AckOutput.self, ["notifications", "ack"] + ids)
    }

    /// Acknowledges every notification waiting (`notifications ack --all`).
    public func acknowledgeAll() -> Result<Components.Schemas.AckOutput, Failure> {
        call(Components.Schemas.AckOutput.self, ["notifications", "ack", "--all"])
    }
}

/// The Notifications screen's list: every one of the app's notifications,
/// in the core's order, a page at a time (Show More adds a page), filtered
/// by one pill or none; read again on each run status (a run's end adds
/// one), published only when it changed. Acknowledge on each waiting and
/// Acknowledge All; a click asks the core what it opens.
@MainActor
public final class NotificationsModel: ObservableObject {
    let cli: CLI
    @Published public private(set) var notes: [CoreNotification] = []
    /// Whether more than the shown ones match (Show More).
    @Published public private(set) var more = false
    @Published public private(set) var loaded = false
    @Published public private(set) var loadError: String?
    /// The pill chosen (nil: every notification).
    @Published public private(set) var filter: NotificationFilter?
    /// How many show: a page, and a page more for each Show More.
    @Published public private(set) var shown = NotificationsModel.page
    /// How many wait to be acknowledged, from run status.
    @Published public private(set) var waitingCount = 0
    /// The notifications being acknowledged ("*": all of them), and why
    /// the last acknowledging, or opening, failed.
    @Published public private(set) var acknowledging: Set<String> = []
    @Published public private(set) var error: String?

    /// How many show at first, and how many more each Show More adds.
    public static let page = 50

    public init(cli: CLI) { self.cli = cli }

    /// Reads the shown page (and one more, to know if there's more).
    public func load() async {
        let filter = filter
        let limit = shown + 1
        let result = await cli.background { $0.notifications(filter, limit: limit) }
        guard filter == self.filter, limit == shown + 1 else { return }  // changed meanwhile: read again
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

    /// A pill chosen: only those; the chosen one again: every one.
    public func choose(_ pill: NotificationFilter) async {
        filter = filter == pill ? nil : pill
        shown = Self.page
        await load()
    }

    /// Shows a page more.
    public func showMore() async {
        shown += Self.page
        await load()
    }

    /// A new run status: how many wait, and the list read again.
    public func update(_ status: RunStatus?) async {
        let waiting = status?.waiting?.count ?? 0
        if waiting != waitingCount { waitingCount = waiting }
        await load()
    }

    public func acknowledge(_ id: String) async {
        await ack(id) { $0.acknowledge([id]).map { _ in () } }
    }

    public func acknowledgeAll() async {
        await ack("*") { $0.acknowledgeAll().map { _ in () } }
    }

    /// What clicking one opens, as the core says (`notifications open`);
    /// nil when it couldn't say (error says why).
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
