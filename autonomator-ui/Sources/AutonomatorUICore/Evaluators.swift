import CoreGraphics
import Foundation

public typealias EvaluatorsRow = Components.Schemas.RunStatusRow
public typealias EvaluatorsPress = Components.Schemas.RunStatusPress

public struct EvaluatorsRoute: Sendable {
    public let points: [CGPoint]
    private let far: [Double]
    private static let curvePieces = 16

    init(_ line: [Components.Schemas.RunStatusLinePoint]) {
        var points: [CGPoint] = []
        for stretch in line {
            let end = CGPoint(x: stretch.x, y: stretch.y)
            if let from = points.last, let bend = stretch.bend, bend.count == 2 {
                for piece in 1..<Self.curvePieces {
                    let t = Double(piece) / Double(Self.curvePieces)
                    let u = 1 - t
                    func on(_ a: Double, _ b: Double, _ c: Double, _ d: Double) -> Double {
                        let near = u * u * u * a + 3 * u * u * t * b
                        return near + 3 * u * t * t * c + t * t * t * d
                    }
                    points.append(
                        CGPoint(x: on(from.x, bend[0].x, bend[1].x, end.x), y: on(from.y, bend[0].y, bend[1].y, end.y)))
                }
            }
            points.append(end)
        }
        var far = [0.0]
        for (a, b) in zip(points, points.dropFirst()) { far.append(far[far.count - 1] + hypot(b.x - a.x, b.y - a.y)) }
        self.points = points
        self.far = far
    }

    public var length: Double { far[far.count - 1] }

    public func along(_ distance: Double) -> CGPoint {
        guard points.count > 1 else { return points.first ?? .zero }
        let i = min(max(far.firstIndex { $0 >= distance } ?? points.count - 1, 1), points.count - 1)
        let (a, b) = (points[i - 1], points[i])
        let t = (distance - far[i - 1]) / max(far[i] - far[i - 1], 0.001)
        return CGPoint(x: a.x + (b.x - a.x) * t, y: a.y + (b.y - a.y) * t)
    }

    public func between(_ from: Double, _ to: Double) -> [CGPoint] {
        [along(from)] + points.indices.filter { far[$0] > from && far[$0] < to }.map { points[$0] } + [along(to)]
    }
}

public struct EvaluatorsMark: Sendable {
    public enum Kind: Sendable { case status, state, evaluator, end }

    public let kind: Kind
    public let key: String
    public let group: String?
    public let frame: CGRect
    public let words: Components.Schemas.RunStatusText?
    public let label: String
    public let says: [String]
    public let node: StatusNode?

    public var centre: CGPoint { CGPoint(x: frame.midX, y: frame.midY) }

    init(_ kind: Kind, _ mark: Components.Schemas.RunStatusMark) {
        self.kind = kind
        key = mark.key
        group = mark.group
        frame = CGRect(
            x: mark.x - mark.width / 2, y: mark.y - mark.height / 2, width: mark.width, height: mark.height)
        words = mark.words
        label = mark.label
        says = mark.says ?? []
        node = nil
    }

    init?(_ node: StatusNode) {
        guard let drawn = node.drawn else { return nil }
        let size = drawn.size ?? 0
        kind = .status
        key = node.key
        group = drawn.group
        frame = CGRect(x: drawn.x - size / 2, y: drawn.y - size / 2, width: size, height: size)
        words = nil
        label = drawn.label
        says = drawn.says ?? []
        self.node = node
    }
}

public struct EvaluatorsChange: Sendable {
    static let faintFor = 1200

    public let told: Components.Schemas.RunStatusChange
    let state: Set<String>
    let fills: [String: Components.Schemas.RunStatusFill]
    let lit: [Int: Int]
    let arrivals: [String: Int]
    let turns: [Int]
    let steps: [Int]

    public var key: String { told.key }
    public var quiet: Bool { told.quiet == true }

    init(_ change: Components.Schemas.RunStatusChange) {
        let play = change.play
        let (lights, filled) = (play.lights ?? [], play.fills ?? [])
        let arrived = (play.statuses ?? []) + (play.ends ?? [])
        told = change
        state = Set(play.state ?? [])
        fills = Dictionary(filled.map { ($0.evaluator, $0) }, uniquingKeysWith: { $1 })
        lit = Dictionary(lights.map { ($0.line, $0.to) }, uniquingKeysWith: { $1 })
        arrivals = Dictionary(arrived.map { ($0.key, $0.at) }, uniquingKeysWith: { $1 })
        turns =
            lights.flatMap { [$0.to, $0.to + Self.faintFor] } + filled.flatMap { [$0.from, $0.to] } + arrived.map(\.at)
        steps = Set(lights.map(\.from) + filled.map(\.to) + arrived.map(\.at)).sorted()
    }
}

public struct EvaluatorsDrawing: Sendable {
    public let evaluators: Components.Schemas.RunStatusEvaluators
    public let width: Double
    public let height: Double
    public let marks: [EvaluatorsMark]
    public let routes: [EvaluatorsRoute]
    public let changes: [EvaluatorsChange]
    public let home: String?
    private let places: [String: Int]
    private let brought: [[String]: String]

    public init?(_ status: RunStatus) {
        guard let graph = status.graph, let evaluators = graph.evaluators else { return nil }
        self.evaluators = evaluators
        width = graph.width
        height = graph.height
        marks =
            status.nodes.compactMap(EvaluatorsMark.init) + evaluators.state.map { EvaluatorsMark(.state, $0) }
            + evaluators.each.map { EvaluatorsMark(.evaluator, $0) } + evaluators.ends.map { EvaluatorsMark(.end, $0) }
        routes = evaluators.lines.map { EvaluatorsRoute($0.points) }
        changes = evaluators.changes.map(EvaluatorsChange.init)
        home = status.nodes.first?.key
        places = Dictionary(marks.enumerated().map { ($1.key, $0) }, uniquingKeysWith: { $1 })
        brought = Dictionary(
            evaluators.lines.compactMap { line in line.health.map { ([line.from ?? "", line.to ?? ""], $0.rawValue) } },
            uniquingKeysWith: { $1 })
    }

    public func mark(_ key: String?) -> EvaluatorsMark? { key.flatMap { places[$0] }.map { marks[$0] } }

    public func row(_ key: String?) -> EvaluatorsRow? { evaluators.rows.first { $0.key == key } }

    func change(_ key: String?) -> EvaluatorsChange? { changes.first { $0.key == key } }

    func brought(from: String?, to: String?) -> String? { brought[[from ?? "", to ?? ""]] }

    public func worded(at zoom: CGFloat) -> Bool { zoom >= evaluators.wordsFrom }

    public func ran(_ mark: EvaluatorsMark, in change: String?) -> String? {
        guard mark.kind == .evaluator, let change = self.change(change) else { return nil }
        guard let fill = change.fills[mark.key] else { return evaluators.ran.not }
        return fill.new == true ? evaluators.ran.new : evaluators.ran.same
    }

    public func pointed(
        at point: CGPoint, in viewport: GraphViewport, wide: (Components.Schemas.RunStatusText) -> CGFloat
    ) -> (mark: EvaluatorsMark?, row: EvaluatorsRow?) {
        let slack = 3 / viewport.zoom
        let at = viewport.inDrawing(point)
        func distance(to mark: EvaluatorsMark) -> CGFloat {
            var box = mark.frame
            if let words = mark.words, words.align != .center, worded(at: viewport.zoom) {
                let width = wide(words)
                box = box.union(
                    CGRect(x: words.align == .right ? words.x - width : words.x, y: box.minY, width: width, height: box.height))
            }
            return hypot(max(0, box.minX - at.x, at.x - box.maxX), max(0, box.minY - at.y, at.y - box.maxY))
        }
        let nearest = marks.map { (mark: $0, away: distance(to: $0)) }.filter { $0.away <= slack }
            .min { $0.away < $1.away }
        let row = evaluators.rows.last {
            CGRect(x: $0.x, y: $0.y, width: $0.width, height: $0.height).contains(at)
        }
        return (nearest?.mark, row)
    }

    public func press(on mark: EvaluatorsMark?, _ row: EvaluatorsRow?) -> EvaluatorsPress? {
        if let mark, mark.kind == .status || mark.words != nil || row?.frame != nil { return nil }
        return row?.press
    }

    public func connected(to key: String) -> EvaluatorsPaths {
        var paths = EvaluatorsPaths(keys: [key], lines: [])
        for forward in [true, false] {
            var (follow, been) = ([key], Set([key]))
            while let from = follow.popLast() {
                for (i, line) in evaluators.lines.enumerated() where (forward ? line.from : line.to) == from {
                    paths.lines.insert(i)
                    guard let far = forward ? line.to : line.from, been.insert(far).inserted else { continue }
                    paths.keys.insert(far)
                    follow.append(far)
                }
            }
        }
        return paths
    }
}

public struct EvaluatorsPaths: Sendable, Equatable {
    public var keys: Set<String>
    public var lines: Set<Int>
}

public struct EvaluatorsPlayer: Sendable {
    public struct Playing: Sendable {
        public fileprivate(set) var change: EvaluatorsChange
        fileprivate let again: Bool
        fileprivate let from: Date
    }

    private static let mostWaiting = 2
    private static let step = 170.0

    public var still = false
    public private(set) var message = 0
    public private(set) var now: EvaluatorsDrawing?
    public private(set) var before: EvaluatorsDrawing?
    public private(set) var playing: Playing?
    private var waiting: [String] = []
    private var played: [String] = []
    private var marked: String?

    public init() {}

    public var shown: String? {
        if let playing, !playing.change.quiet { return playing.change.key }
        return marked
    }

    public mutating func comes(_ drawing: EvaluatorsDrawing?, at date: Date) {
        message += 1
        guard let drawing else { return (now, before, playing, waiting, played) = (nil, nil, nil, [], []) }
        let last = now
        now = drawing
        if drawing.change(marked) == nil { marked = nil }
        guard let last else {
            before = drawing
            if let newest = drawing.changes.first(where: { !$0.quiet }) { play(newest, again: true, at: date) }
            return
        }
        waiting.removeAll { drawing.change($0) == nil }
        if let key = playing?.change.key {
            if let change = drawing.change(key) { playing?.change = change } else { playing = nil }
        }
        waiting += drawing.changes.reversed().map(\.key).filter { last.change($0) == nil }
        if let playing {
            if !waiting.isEmpty, playing.again || playing.change.quiet { over(at: date) }
        } else {
            next(at: date)
        }
    }

    public mutating func replay(_ key: String, at date: Date) {
        guard let change = now?.change(key) else { return }
        (waiting, played, before) = ([], [], now)
        play(change, again: true, at: date)
    }

    public mutating func advance(to date: Date) {
        if isOver(at: date) { over(at: date) }
    }

    public func isOver(at date: Date) -> Bool {
        guard let playing else { return false }
        let since = milliseconds(of: playing, at: date)
        return still ? Int(since / Self.step) >= playing.change.steps.count : since > Double(playing.change.told.play.took)
    }

    func elapsed(at date: Date) -> Double {
        guard let playing else { return .infinity }
        let since = milliseconds(of: playing, at: date)
        guard still else { return since }
        let steps = playing.change.steps
        return steps.isEmpty ? 0 : Double(steps[min(Int(since / Self.step), steps.count - 1)])
    }

    public func turned(at date: Date) -> Int {
        guard let playing else { return -1 }
        let elapsed = elapsed(at: date)
        return playing.change.turns.count { Double($0) <= elapsed }
    }

    public func look(
        at date: Date, moving: Bool, pointingAt key: String? = nil, group: String? = nil
    ) -> EvaluatorsLook? {
        guard let now, let before else { return nil }
        let marked = now.change(marked)
        return EvaluatorsLook(
            now: now, before: before, at: elapsed(at: date), moving: moving && !still, still: still,
            shown: playing?.change ?? marked, under: playing?.change.quiet == true ? marked : nil,
            paths: playing == nil ? key.map(now.connected) : nil, group: playing == nil && key == nil ? group : nil,
            coming: playing.map { !$0.again } == true ? playing?.change : nil,
            waiting: playing?.again == false ? waiting.compactMap(now.change) : [],
            played: played.compactMap(now.change))
    }

    private func milliseconds(of playing: Playing, at date: Date) -> Double {
        max(0, date.timeIntervalSince(playing.from) * 1000)
    }

    private mutating func play(_ change: EvaluatorsChange, again: Bool, at date: Date) {
        playing = Playing(change: change, again: again, from: date)
    }

    private mutating func over(at date: Date) {
        if let playing {
            if !playing.change.quiet { marked = playing.change.key }
            if !playing.again { played.append(playing.change.key) }
        }
        playing = nil
        next(at: date)
    }

    private mutating func next(at date: Date) {
        let quiet = Set(waiting.filter { now?.change($0)?.quiet == true })
        if quiet.count < waiting.count { waiting.removeAll(where: quiet.contains) }
        if waiting.count > Self.mostWaiting { waiting = waiting.suffix(1) }
        guard !waiting.isEmpty, let change = now?.change(waiting.removeFirst()) else {
            (before, played) = (now, [])
            return
        }
        play(change, again: false, at: date)
    }
}

public struct EvaluatorsLook: Sendable {
    public struct Filled: Equatable, Sendable {
        public var part = 0.0
        public var strength = 0.0
        public var ran = false
        public var same = false
    }

    public struct Marked: Sendable {
        public let line: Int
        public let health: String?
        public let quiet: Bool
    }

    public static let kept = 0.22
    private static let flashFor = 620.0
    private static let emptyFor = 420.0
    private static let settleFor = 900.0
    private static let ringFor = 520.0

    public let now: EvaluatorsDrawing
    let before: EvaluatorsDrawing
    public let at: Double
    let moving: Bool
    let still: Bool
    public let shown: EvaluatorsChange?
    let under: EvaluatorsChange?
    public let paths: EvaluatorsPaths?
    public let group: String?
    let coming: EvaluatorsChange?
    let waiting: [EvaluatorsChange]
    let played: [EvaluatorsChange]

    private var changes: [EvaluatorsChange] { [shown, under].compactMap { $0 } + waiting + played }

    public func reaches(_ mark: EvaluatorsMark) -> Bool {
        changes.contains {
            $0.state.contains(mark.key) || $0.fills[mark.key] != nil || $0.arrivals[mark.key] != nil
        }
    }

    public func reaches(line: Int) -> Bool { changes.contains { $0.lit[line] != nil } }

    private func yetToReach(_ when: (EvaluatorsChange) -> Int?) -> Bool {
        guard let coming, !played.contains(where: { when($0) != nil }) else { return false }
        if let arrives = when(coming) { return at < Double(arrives) }
        return waiting.contains { when($0) != nil }
    }

    public var head: Components.Schemas.RunStatusTitle {
        let waits = now.home.map { home in yetToReach { $0.arrivals[home] } } ?? false
        return waits ? before.evaluators.head : now.evaluators.head
    }

    public func health(of mark: EvaluatorsMark) -> String? {
        let was = yetToReach { $0.arrivals[mark.key] } ? before.mark(mark.key) : nil
        return (was ?? mark).node?.status.health.rawValue
    }

    public func health(ofLine line: Int) -> String? {
        let flow = now.evaluators.lines[line]
        return yetToReach { $0.lit[line] } ? before.brought(from: flow.from, to: flow.to) : flow.health?.rawValue
    }

    public func opacity(of key: String, in group: String?) -> Double {
        if let paths { return paths.keys.contains(key) ? 1 : 0.28 }
        return self.group == nil || group == self.group ? 1 : 0.28
    }

    public func lights(_ mark: EvaluatorsMark) -> Bool {
        if let paths { return paths.keys.contains(mark.key) }
        return shown?.state.contains(mark.key) == true || under?.state.contains(mark.key) == true || told(mark)
    }

    public func told(_ mark: EvaluatorsMark) -> Bool {
        guard paths == nil, mark.kind == .end, let arrives = shown?.arrivals[mark.key] else { return false }
        return at >= Double(arrives)
    }

    public func filled(_ mark: EvaluatorsMark) -> Filled {
        guard paths == nil else { return Filled() }
        if let fill = shown?.fills[mark.key] {
            let since = at - Double(fill.to)
            if since < 0 {
                guard moving, at >= Double(fill.from) else { return Filled() }
                let part = (at - Double(fill.from)) / Double(max(fill.to - fill.from, 1))
                return Filled(part: max(0.08, part), strength: 1, ran: true)
            }
            if fill.new == true {
                return Filled(part: 1, strength: moving ? max(Self.kept, 1 - since / Self.settleFor) : Self.kept, ran: true)
            }
            if moving, since < Self.emptyFor {
                return Filled(part: 1 - since / Self.emptyFor, strength: 0.9, ran: true, same: true)
            }
            return Filled(ran: true, same: shown?.quiet != true || since < Double(EvaluatorsChange.faintFor))
        }
        guard let fill = under?.fills[mark.key] else { return Filled() }
        return fill.new == true ? Filled(part: 1, strength: Self.kept, ran: true) : Filled(ran: true, same: true)
    }

    public var lines: [Marked] {
        [under, shown].compactMap { $0 }.flatMap { change in
            (change.told.play.lights ?? []).filter { light in
                guard change.key == shown?.key else { return true }
                return at >= Double(still ? light.from : light.to)
                    && (!change.quiet || at <= Double(light.to + EvaluatorsChange.faintFor))
            }.map { Marked(line: $0.line, health: $0.health?.rawValue, quiet: change.quiet) }
        }
    }

    public var running: [EvaluatorsComet] {
        guard moving, at.isFinite, let shown else { return [] }
        return (shown.told.play.lights ?? []).compactMap {
            EvaluatorsComet($0, along: now.routes[$0.line], quiet: shown.quiet, at: at)
        }
    }

    public func beats(_ mark: EvaluatorsMark) -> Bool { !still && mark.node?.status.idling == false }

    public func flash(of mark: EvaluatorsMark) -> Double? {
        guard moving, mark.kind == .state, shown?.state.contains(mark.key) == true, at < Self.flashFor else { return nil }
        return at / Self.flashFor
    }

    public func ring(of mark: EvaluatorsMark) -> Double? { since(told: mark, for: Self.ringFor) }

    public func pop(of mark: EvaluatorsMark) -> Double {
        since(told: mark, for: Self.emptyFor).map { sin(.pi * $0) } ?? 0
    }

    private func since(told mark: EvaluatorsMark, for long: Double) -> Double? {
        guard moving, at.isFinite, mark.kind == .status, let arrives = shown?.arrivals[mark.key] else { return nil }
        let since = at - Double(arrives)
        return since >= 0 && since < long ? since / long : nil
    }

    public func moves(_ mark: EvaluatorsMark) -> Bool {
        switch mark.kind {
        case .status: return beats(mark) || ring(of: mark) != nil
        case .state: return flash(of: mark) != nil
        case .evaluator:
            guard moving, at.isFinite, let fill = shown?.fills[mark.key] else { return false }
            return at >= Double(fill.from) && at < Double(fill.to) + Self.settleFor
        case .end: return false
        }
    }
}

public struct EvaluatorsComet: Sendable {
    public struct Piece: Sendable {
        public let points: [CGPoint]
        public let width: Double
        public let opacity: Double
    }

    private static let pieces = 9
    private static let longest = 70.0
    private static let fades = 160.0

    public let health: String?
    public let tail: [Piece]
    public let head: (at: CGPoint, radius: Double)?

    init?(_ light: Components.Schemas.RunStatusLight, along route: EvaluatorsRoute, quiet: Bool, at: Double) {
        let since = at - Double(light.from)
        let gone = max(0, (at - Double(light.to)) / Self.fades)
        guard since >= 0, gone < 1 else { return nil }
        let p = min(1, since / Double(max(light.to - light.from, 1)))
        let front = (p < 0.5 ? 2 * p * p : 1 - (2 - 2 * p) * (2 - 2 * p) / 2) * route.length
        let long = min(Self.longest, route.length * 0.8) * (1 - gone)
        health = light.health?.rawValue
        tail = (0..<Self.pieces).compactMap { piece in
            let share = Double(piece) / Double(Self.pieces)
            let next = Double(piece + 1) / Double(Self.pieces)
            let (from, to) = (max(0, front - long * (1 - share)), max(0, front - long * (1 - next)))
            guard to > from else { return nil }
            return Piece(
                points: route.between(from, to), width: (quiet ? 1.2 : 1.6) + 1.3 * share,
                opacity: pow(next, 1.7) * (quiet ? 0.55 : 1) * (1 - gone))
        }
        head = gone == 0 ? (route.along(front), quiet ? 1.9 : 3) : nil
    }
}
