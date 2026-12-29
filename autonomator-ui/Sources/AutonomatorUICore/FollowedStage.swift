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

    public func spots(of drawing: FollowedDrawing) -> [String: CGPoint] {
        drawing.marks.mapValues { viewport.onScreen(x: $0.x, y: y($0.y, $0.stays, in: drawing)) }
    }
}

public struct FollowedSlide: Sendable {
    private let offsets: [String: CGSize]
    private let from: Date
    private let lasts: Double

    public init(from spots: [String: CGPoint], to drawing: FollowedDrawing, on stage: FollowedStage, at date: Date) {
        offsets = drawing.marks.compactMapValues { mark in
            ([mark.key] + (mark.was ?? [])).lazy.compactMap { spots[$0] }.first.map { spot in
                let was = stage.viewport.inDrawing(spot)
                return CGSize(width: was.x - mark.x, height: was.y - stage.y(mark.y, mark.stays, in: drawing))
            }
        }
        from = date
        lasts = Double(drawing.told.pace.slides) / 1000
    }

    public func share(at date: Date) -> Double { min(1, max(0, date.timeIntervalSince(from) / lasts)) }

    public func offset(of key: String?, at date: Date) -> CGSize? {
        let left = pow(1 - share(at: date), 3)
        return key.flatMap { offsets[$0] }.map { CGSize(width: $0.width * left, height: $0.height * left) }
    }
}

public struct FollowedQuestions: Sendable {
    private var told: FollowedAsked?
    private var next: FollowedAsked?
    private var answered = true
    private static let narrowest = 340

    public init() {}

    public mutating func asks(_ question: FollowedAsked, in room: CGSize) -> FollowedAsked? {
        guard room.width > 0, room.height > 0 else { return nil }
        var sized = question
        (sized.width, sized.height) = (max(Self.narrowest, Int(room.width)), Int(room.height))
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
