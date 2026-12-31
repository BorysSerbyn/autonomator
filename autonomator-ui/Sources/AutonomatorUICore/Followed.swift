import CoreGraphics
import Foundation

public typealias FollowedAsked = Components.Schemas.RunStatusFollowedAsked
public typealias FollowedMark = Components.Schemas.RunStatusFollowedMark
public typealias FollowedRow = Components.Schemas.RunStatusFollowedRow
public typealias FollowedListed = Components.Schemas.RunStatusFollowedChange
public typealias FollowedGraph = Components.Schemas.RunStatusFollowedGraph
public typealias FollowedArrival = Components.Schemas.RunStatusFollowedArrival

public struct FollowedChange: Sendable {
    public let told: Components.Schemas.RunStatusFollowedShown
    let state: Set<String>
    let fills: [String: Components.Schemas.RunStatusFollowedFill]
    let reach: [String: Int]
    let arrives: [Int: Int]
    let graphs: [String: FollowedArrival]

    public var key: String { told.key }

    init(_ shown: Components.Schemas.RunStatusFollowedShown) {
        let play = shown.play
        told = shown
        state = Set(play.state ?? [])
        fills = Dictionary((play.fills ?? []).map { ($0.mark, $0) }, uniquingKeysWith: { $1 })
        reach = Dictionary((play.reach ?? []).map { ($0.key, $0.at) }, uniquingKeysWith: { $1 })
        arrives = Dictionary((play.lights ?? []).map { ($0.line, $0.to) }, uniquingKeysWith: { $1 })
        graphs = Self.cameInto(play.graphs)
    }

    static func cameInto(_ graphs: [FollowedArrival]?) -> [String: FollowedArrival] {
        Dictionary((graphs ?? []).map { ($0.key, $0) }, uniquingKeysWith: { $1 })
    }
}

public struct FollowedDrawing: Sendable {
    public let told: Components.Schemas.RunStatusFollowed
    public let shown: FollowedChange?
    let quiet: FollowedChange?
    let marks: [String: FollowedMark]
    let written: [String: String]
    let brought: [[String]: String]
    let legend: [String: FollowedGraph]

    public init?(_ status: RunStatus) {
        guard let told = status.graph?.followed else { return nil }
        self.init(told)
    }

    init(_ told: Components.Schemas.RunStatusFollowed) {
        self.told = told
        shown = told.shown.map(FollowedChange.init)
        quiet = told.quiet.map(FollowedChange.init)
        marks = Dictionary(told.marks.map { ($0.key, $0) }, uniquingKeysWith: { $1 })
        written = Dictionary(
            (told.texts ?? []).compactMap { text in text.key.map { ($0, text.text) } }, uniquingKeysWith: { $1 })
        brought = Dictionary(
            told.lines.compactMap { line in line.health.map { ([line.from, line.to], $0.rawValue) } },
            uniquingKeysWith: { $1 })
        legend = Dictionary(told.graphs.map { ($0.word, $0) }, uniquingKeysWith: { $1 })
    }

    public var title: String? { told.graphs.first { $0.here == true }?.title }

    public func title(of asked: FollowedAsked) -> String? {
        legend[asked.graph ?? ""]?.title ?? asked.graph ?? told.title
    }

    func lists(_ key: String) -> Bool { told.changes.each.contains { $0.key == key } }

    public func isElsewhere(than other: FollowedDrawing) -> Bool { told.asked.graph != other.told.asked.graph }

    public func hasRows(of other: FollowedDrawing) -> Bool {
        told.asked.open == other.told.asked.open
            && (told.rows ?? []).map(\.key) == (other.told.rows ?? []).map(\.key)
    }
}

public struct FollowedLit: Sendable {
    public let lines: Set<Int>
    let things: Set<String>

    public func has(_ key: String?) -> Bool { key.map(things.contains) ?? true }
}

public struct FollowedPointed: Sendable {
    public let key: String
    public var label: String?
    public var says: [String] = []
    public var ran: String?
    public var does: String?
    public var press: FollowedAsked?
    public var opens: Target?
    public var row: FollowedRow?
    public var lit: FollowedLit?
    var leads: [String]?
}

extension FollowedDrawing {
    private static let slack: CGFloat = 4
    private static let headingReach: CGFloat = 40

    public func pointed(at point: CGPoint, in stage: FollowedStage) -> FollowedPointed? {
        if point.y < told.page.headings {
            let heading = (told.headings ?? []).first {
                $0.press != nil && abs(stage.viewport.onScreen(x: $0.x, y: 0).x - point.x) < Self.headingReach
            }
            return heading.map { FollowedPointed(key: "heading \($0.title)", press: $0.press) }
        }
        let at = stage.viewport.inDrawing(point)
        let slack = Self.slack / stage.viewport.zoom
        let near = told.marks.filter { mark in
            let y = stage.y(mark.y, mark.stays, in: self)
            return mark.label != nil && abs(at.x - mark.x) < max(Self.slack, mark.width / 2) + slack
                && abs(at.y - y) < max(Self.slack, mark.height / 2) + slack / 2
        }
        if let mark = near.min(by: { Self.area($0) < Self.area($1) }) {
            return FollowedPointed(
                key: mark.key, label: mark.label, says: mark.says ?? [], ran: mark.ran, does: mark.does,
                press: mark.press, opens: mark.opens?.opens,
                lit: lit(by: mark.joined, [mark.key] + (mark.with ?? [])), leads: mark.leads)
        }
        let row = (told.rows ?? []).first {
            CGRect(x: $0.x, y: $0.y, width: $0.width, height: $0.height).contains(at)
        }
        return row.map { row in
            let inside = told.marks.filter { $0.row == row.key }.map(\.key)
            return FollowedPointed(
                key: "row \(row.key)", label: row.label, says: row.says ?? [], ran: row.ran, does: row.does,
                press: row.press, row: row, lit: row.joined == nil ? nil : lit(by: row.joined, inside, in: row.key),
                leads: row.leads)
        }
    }

    private static func area(_ mark: FollowedMark) -> CGFloat { max(8, mark.width) * max(8, mark.height) }

    private func lit(by joined: [Int]?, _ pointed: [String], in row: String? = nil) -> FollowedLit {
        let lines = joined ?? []
        let ends = pointed + lines.flatMap { [told.lines[$0].from, told.lines[$0].to] }
        return FollowedLit(
            lines: Set(lines), things: Set(ends + ends.compactMap { marks[$0]?.row } + [row].compactMap { $0 }))
    }
}
