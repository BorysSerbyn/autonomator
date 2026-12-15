import Foundation

public typealias Remote = Components.Schemas.RunStatusRemote
public typealias RemoteAdded = Components.Schemas.RemoteAdded
public typealias RemotesCheck = Components.Schemas.RemotesCheck

public protocol RemoteRow {
    var remote: String? { get }
}

extension RemoteRow {
    public var isRemote: Bool { remote?.isEmpty == false }
    public var doneOnRemote: String { "Done on \(remote ?? "")" }
}

public struct MenuRow: Equatable, Sendable {
    public let name: String
    public let summary: String?
    public let health: String?
    public let running: Bool
    public let target: Target

    public static let shown = 10

    public static func list(
        mine: [Components.Schemas.RunStatusEntry], theirs: [HookView]
    ) -> (rows: [MenuRow?], more: Int) {
        let local = mine.map {
            MenuRow(
                name: $0.name, summary: $0.summary, health: $0.health?.rawValue, running: $0.running == true,
                target: $0.target.opens)
        }
        let remote = theirs.filter(\.isRemote).map {
            MenuRow(
                name: $0.name, summary: $0.summary, health: $0.health?.rawValue, running: $0.running == true,
                target: $0.target.opens)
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

extension HookView: Actionable {}

extension StreamView: Actionable {}

public struct RemoteSection<Row: RemoteRow> {
    public let remote: String?
    public var rows: [Row]

    public static func grouped(_ rows: [Row]) -> [RemoteSection] {
        var sections = [RemoteSection(remote: nil, rows: [])]
        for row in rows {
            let remote = row.isRemote ? row.remote : nil
            if let index = sections.firstIndex(where: { $0.remote == remote }) {
                sections[index].rows.append(row)
            } else {
                sections.append(RemoteSection(remote: remote, rows: [row]))
            }
        }
        return sections
    }

    public func stateText(_ status: RunStatus?) -> String {
        guard let remote else { return "" }
        return status?.reasons?.first { $0.action == .show_hyphen_remotes && $0.remote == remote }?.text ?? ""
    }
}

extension RunStatus {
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
    public func remotes() -> Result<[Remote], Failure> {
        call([Remote].self, ["remotes", "list"])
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
