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

    public static func list(_ entries: [Components.Schemas.RunStatusEntry]) -> (rows: [MenuRow], more: Int) {
        let rows = entries.prefix(shown).map {
            MenuRow(
                name: $0.name, summary: $0.summary, health: $0.health?.rawValue, running: $0.running == true,
                target: $0.target.opens)
        }
        return (rows, entries.count - rows.count)
    }
}

extension Components.Schemas.RunStatusEntry: RemoteRow {}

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

    public func text(_ status: RunStatus?) -> String {
        guard let remote else { return "" }
        return status?.remotes?.first { $0.name == remote }?.text ?? ""
    }
}

extension CoreNotification {
    public var displayTitle: String {
        guard let remote, !remote.isEmpty else { return title }
        return "\(remote): \(title)"
    }
}
