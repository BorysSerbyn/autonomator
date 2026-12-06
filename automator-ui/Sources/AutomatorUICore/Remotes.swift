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
}

public protocol ActionRow: Actionable {
    var healthName: String? { get }
    var summaryText: String? { get }
}

extension ActionRow {
    public func shownHealth(_ entry: Components.Schemas.RunStatusRoutine?) -> String? { entry?.health ?? healthName }
    public func shownSummary(_ entry: Components.Schemas.RunStatusRoutine?) -> String? { entry?.summary ?? summaryText }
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

extension Components.Schemas.WatcherInfo: Actionable {
    public var actionNames: [String] { actions?.map(\.rawValue) ?? [] }
}

extension Components.Schemas.WatcherDetail: Actionable {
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

extension Components.Schemas.WatcherInfo: RemoteRow {
    public var remoteStateName: String? { remoteState?.rawValue }
}

extension Components.Schemas.WatcherDetail: RemoteRow {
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
    public enum ReasonLine: Hashable, Sendable {
        case remote(String)
        case reason(RunStatusReason)
    }

    public var reasonLines: [ReasonLine] {
        var lines: [ReasonLine] = []
        var previous: String?
        for reason in reasons ?? [] {
            if let remote = reason.remote, !remote.isEmpty, remote != previous { lines.append(.remote(remote)) }
            previous = reason.remote
            lines.append(.reason(reason))
        }
        return lines
    }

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
