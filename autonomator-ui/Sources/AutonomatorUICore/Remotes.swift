import Foundation

public typealias RemoteInfo = Components.Schemas.RemoteInfo
public typealias RemoteAdded = Components.Schemas.RemoteAdded
public typealias RemotesCheck = Components.Schemas.RemotesCheck

public protocol RemoteRow {
    var remote: String? { get }
    var remoteStateName: String? { get }
}

extension RemoteRow {
    public var isRemote: Bool { remote?.isEmpty == false }
    public var doneOnRemote: String { "Done on \(remote ?? "")" }
}

public protocol Actionable: RemoteRow {
    var actionNames: [String] { get }
}

extension Actionable {
    public func can(_ action: String) -> Bool { actionNames.contains(action) }
    public func offers(tab: String) -> Bool { !["Memories", "Settings"].contains(tab) || can("edit") }
}

public protocol ActionRow: Actionable {
    var name: String { get }
    var healthName: String? { get }
    var summaryText: String? { get }
    var running: Bool? { get }
}

extension ActionRow {
    public func shownHealth(_ entry: Components.Schemas.RunStatusRoutine?) -> String? { entry?.health ?? healthName }
    public func shownSummary(_ entry: Components.Schemas.RunStatusRoutine?) -> String? { entry?.summary ?? summaryText }
    public func shownRunning(_ entry: Components.Schemas.RunStatusRoutine?) -> Bool {
        (entry?.running ?? running) == true
    }
}

public struct MenuRow: Equatable, Sendable {
    public let name: String
    public let summary: String?
    public let health: String?
    public let running: Bool

    public static let shown = 10

    public static func list(
        mine: [Components.Schemas.RunStatusRoutine], theirs: [some ActionRow]
    ) -> (rows: [MenuRow?], more: Int) {
        let local = mine.map {
            MenuRow(name: $0.name, summary: $0.summary, health: $0.health, running: $0.running == true)
        }
        let remote = theirs.filter(\.isRemote).map {
            MenuRow(name: $0.name, summary: $0.summaryText, health: $0.healthName, running: $0.shownRunning(nil))
        }
        let all = local + remote
        let kept = Set(all.indices.sorted { (all[$0].rank, $0) < (all[$1].rank, $1) }.prefix(shown))
        let localKept = local.indices.filter(kept.contains).map { local[$0] }
        let remoteKept = remote.indices.filter { kept.contains(local.count + $0) }.map { remote[$0] }
        let divider: [MenuRow?] = localKept.isEmpty || remoteKept.isEmpty ? [] : [nil]
        return (localKept + divider + remoteKept, all.count - kept.count)
    }

    private var rank: Int {
        if running { return 0 }
        return ["error", "attention"].contains(health) ? 1 : 2
    }
}

extension Components.Schemas.RoutineInfo: ActionRow {
    public var actionNames: [String] { actions?.map(\.rawValue) ?? [] }
    public var healthName: String? { health?.rawValue }
    public var summaryText: String? { summary }
}

extension Components.Schemas.RoutineDetail: ActionRow {
    public var actionNames: [String] { actions?.map(\.rawValue) ?? [] }
    public var healthName: String? { health?.rawValue }
    public var summaryText: String? { summary }
}

extension Components.Schemas.HookInfo: ActionRow {
    public var actionNames: [String] { actions?.map(\.rawValue) ?? [] }
    public var healthName: String? { health?.rawValue }
    public var summaryText: String? { summary }
}

extension Components.Schemas.HookDetail: ActionRow {
    public var actionNames: [String] { actions?.map(\.rawValue) ?? [] }
    public var healthName: String? { health?.rawValue }
    public var summaryText: String? { summary }
}

extension Components.Schemas.StreamInfo: Actionable {
    public var actionNames: [String] { actions?.map(\.rawValue) ?? [] }
}

extension Components.Schemas.StreamDetail: Actionable {
    public var actionNames: [String] { actions?.map(\.rawValue) ?? [] }
}

extension Components.Schemas.RoutineInfo: RemoteRow {
    public var remoteStateName: String? { remoteState?.rawValue }
}

extension Components.Schemas.RoutineDetail: RemoteRow {
    public var remoteStateName: String? { remoteState?.rawValue }
}

extension Components.Schemas.HookInfo: RemoteRow {
    public var remoteStateName: String? { remoteState?.rawValue }
}

extension Components.Schemas.HookDetail: RemoteRow {
    public var remoteStateName: String? { remoteState?.rawValue }
}

extension Components.Schemas.StreamInfo: RemoteRow {
    public var remoteStateName: String? { remoteState?.rawValue }
}

extension Components.Schemas.StreamDetail: RemoteRow {
    public var remoteStateName: String? { remoteState?.rawValue }
}

public struct RemoteSection<Row: RemoteRow> {
    public let remote: String?
    public let state: String?
    public var rows: [Row]

    public static func grouped(_ rows: [Row]) -> [RemoteSection] {
        var sections = [RemoteSection(remote: nil, state: nil, rows: [])]
        for row in rows {
            let remote = row.isRemote ? row.remote : nil
            if let index = sections.firstIndex(where: { $0.remote == remote }) {
                sections[index].rows.append(row)
            } else {
                sections.append(RemoteSection(remote: remote, state: row.remoteStateName, rows: [row]))
            }
        }
        return sections
    }

    public func stateText(_ status: RunStatus?, when: (Date) -> String) -> String {
        let lastSeen = remote.flatMap { status?.remote($0)?.lastSeen }.map { "last seen \(when($0))" }
        return [state, lastSeen].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
    }
}

extension RunStatus {
    public func remote(_ name: String) -> Components.Schemas.RunStatusRemote? {
        remotes?.first { $0.name == name }
    }

    public var rowsRevisions: [String: Int] {
        Dictionary((remotes ?? []).map { ($0.name, $0.rowsRevision) }, uniquingKeysWith: { $1 })
    }
}

extension CoreNotification {
    public var displayTitle: String {
        guard let remote, !remote.isEmpty else { return title }
        return "\(remote): \(title)"
    }
}

extension CLI {
    public func remotes() -> Result<[RemoteInfo], Failure> {
        call([RemoteInfo].self, ["remotes", "list"])
    }

    public func addRemote(_ name: String, destination: String, command: String) -> Result<RemoteAdded, Failure> {
        call(
            RemoteAdded.self,
            ["remotes", "add", name, destination] + (command.isEmpty ? [] : ["--command", command]))
    }

    public func checkRemotes() -> Result<RemotesCheck, Failure> {
        call(RemotesCheck.self, ["remotes", "check"])
    }

    public func removeRemote(_ name: String) -> Failure? {
        perform(["remotes", "remove", name])
    }
}
