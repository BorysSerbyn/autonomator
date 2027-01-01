import CoreGraphics
import Foundation

public struct FollowedStage: Equatable, Sendable {
    public private(set) var viewport = GraphViewport(zoom: 1, origin: .zero)
    public private(set) var scrolled: CGFloat = 0
    public private(set) var moved = false

    public init(scrolled: CGFloat = 0) { self.scrolled = scrolled }

    private static func room(in drawing: FollowedDrawing) -> CGFloat {
        drawing.told.page.drawing.height - drawing.told.page.headings
    }

    private static func furthest(in drawing: FollowedDrawing) -> CGFloat {
        max(0, drawing.told.height - room(in: drawing))
    }

    public func y(_ y: Double, _ stays: Bool?, in drawing: FollowedDrawing) -> Double {
        stays == true ? y + min(drawing.told.stays ?? 0, scrolled) : y
    }

    public mutating func settle(on drawing: FollowedDrawing) {
        scrolled = min(max(scrolled, 0), Self.furthest(in: drawing))
        guard !moved else { return }
        let page = drawing.told.page
        viewport = GraphViewport(
            zoom: 1,
            origin: CGPoint(x: max(0, (page.drawing.width - drawing.told.width) / 2), y: page.headings - scrolled))
    }

    public mutating func reveal(_ span: Components.Schemas.RunStatusFollowedSpan, on drawing: FollowedDrawing) {
        guard span.y < scrolled || span.y + span.height > scrolled + Self.room(in: drawing) else { return }
        scrolled = span.y - 6
        settle(on: drawing)
    }

    public mutating func pan(by offset: CGSize, on drawing: FollowedDrawing) {
        if moved {
            viewport = viewport.panned(by: offset)
        } else {
            scrolled -= offset.height
            settle(on: drawing)
        }
    }

    public mutating func zoom(by factor: CGFloat, around point: CGPoint) {
        moved = true
        viewport = viewport.zoomed(by: factor, around: point)
    }

    public mutating func showWhole(_ drawing: FollowedDrawing) {
        moved = !moved && Self.furthest(in: drawing) > 0
        if moved {
            let page = drawing.told.page
            let zoom = min(1, Self.room(in: drawing) / drawing.told.height)
            let x = max(0, (page.drawing.width - drawing.told.width * zoom) / 2)
            viewport = GraphViewport(zoom: zoom, origin: CGPoint(x: x, y: page.headings))
        }
        settle(on: drawing)
    }

    public func bar(in drawing: FollowedDrawing) -> CGRect? {
        let furthest = Self.furthest(in: drawing)
        guard !moved, furthest > 1 else { return nil }
        let room = Self.room(in: drawing)
        let height = max(24, room * room / drawing.told.height)
        return CGRect(
            x: drawing.told.page.drawing.width - 6,
            y: drawing.told.page.headings + 2 + (room - height - 4) * scrolled / furthest, width: 4, height: height)
    }

    public func spots(of drawing: FollowedDrawing) -> [String: FollowedSpot] {
        drawing.marks.mapValues { mark in
            let at = viewport.onScreen(x: mark.x, y: y(mark.y, mark.stays, in: drawing))
            return FollowedSpot(
                x: at.x, y: at.y, width: mark.width * viewport.zoom, height: mark.height * viewport.zoom)
        }
    }
}

public struct FollowedSpot: Sendable {
    public var x, y, width, height: Double

    static let zero = FollowedSpot(x: 0, y: 0, width: 0, height: 0)

    fileprivate func scaled(by share: Double) -> FollowedSpot {
        FollowedSpot(x: x * share, y: y * share, width: width * share, height: height * share)
    }

    fileprivate var isSeen: Bool { [x, y, width, height].contains { abs($0) > 0.5 } }
}

public struct FollowedSlide: Sendable {
    private let offsets: [String: FollowedSpot]
    private let from: Date
    private let lasts: Double
    private let redrawn: Bool
    private let marks: Set<String>

    public init?(
        from spots: [String: FollowedSpot], to drawing: FollowedDrawing, on stage: FollowedStage, redrawn: Bool,
        at date: Date
    ) {
        offsets = drawing.marks.compactMapValues { mark in
            ([mark.key] + (mark.was ?? [])).lazy.compactMap { spots[$0] }.first.map { spot in
                let was = stage.viewport.inDrawing(CGPoint(x: spot.x, y: spot.y))
                let zoom = stage.viewport.zoom
                return FollowedSpot(
                    x: was.x - mark.x, y: was.y - stage.y(mark.y, mark.stays, in: drawing),
                    width: spot.width / zoom - mark.width, height: spot.height / zoom - mark.height)
            }
        }
        guard redrawn || offsets.values.contains(where: \.isSeen) else { return nil }
        from = date
        lasts = Double(drawing.told.pace.slides) / 1000
        self.redrawn = redrawn
        marks = Set(drawing.marks.keys)
    }

    public func share(at date: Date) -> Double { min(1, max(0, date.timeIntervalSince(from) / lasts)) }

    public func offset(of key: String?, at date: Date) -> FollowedSpot {
        key.flatMap { offsets[$0] }?.scaled(by: pow(1 - share(at: date), 3)) ?? .zero
    }

    public func comesIn(at date: Date) -> Double { redrawn ? max(0, share(at: date) * 2 - 1) : 1 }

    public func isNew(_ key: String?) -> Bool {
        key.flatMap { offsets[$0] } == nil && (redrawn || key.map(marks.contains) == true)
    }
}

public struct FollowedQuestions: Sendable {
    private var told: FollowedAsked?
    private var next: FollowedAsked?
    private var answered = true
    private let narrowest: Int

    public init(narrowest: Int = 340) { self.narrowest = narrowest }

    public mutating func asks(_ question: FollowedAsked, in room: CGSize) -> FollowedAsked? {
        guard room.width > 0, room.height > 0 else { return nil }
        var sized = question
        (sized.width, sized.height) = (max(narrowest, Int(room.width)), Int(room.height))
        next = sized
        return tells()
    }

    public mutating func startsAgain() { (told, answered) = (nil, true) }

    public mutating func hears(answerTo asked: FollowedAsked) -> (draws: Bool, tells: FollowedAsked?) {
        guard let told, Self.same(asked, told) else { return (false, nil) }
        answered = true
        let stands = next.map { Self.same($0, told) } ?? true
        return (stands, tells())
    }

    private mutating func tells() -> FollowedAsked? {
        guard answered, let next else { return nil }
        self.next = nil
        guard next != told else { return nil }
        (told, answered) = (next, false)
        return next
    }

    private static func same(_ a: FollowedAsked, _ b: FollowedAsked) -> Bool {
        a.graph == b.graph && a.change == b.change && a.open == b.open
    }
}
