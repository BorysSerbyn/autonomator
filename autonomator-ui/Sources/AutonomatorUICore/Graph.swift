import CoreGraphics
import Foundation

public typealias GraphDrawing = Components.Schemas.RunStatusGraph
public typealias GraphLegendGroup = Components.Schemas.RunStatusLegendGroup

public enum GraphSide: String, CaseIterable, Sendable {
    case graph, loops, evaluators

    var opensAtLeast: CGFloat { self == .graph ? 0.5 : 0.7 }
    var opensAtTheCorner: Bool { self == .loops }
}

public struct GraphTarget: Equatable {
    public let drawn: Components.Schemas.RunStatusDrawn
    public let radius: Double
    public let health: String?

    init(_ drawn: Components.Schemas.RunStatusDrawn, size: Double, health: String? = nil) {
        self.drawn = drawn
        self.health = health
        radius = size / 2
    }
}

extension RunStatus {
    public var graphTargets: [GraphTarget] {
        guard let graph else { return [] }
        let things = nodes.compactMap { node in
            node.drawn.map { GraphTarget($0, size: graph.iconSize, health: node.status.health.rawValue) }
        }
        guard let loops = graph.loops else { return things }
        return things
            + loops.each.flatMap { loop in
                ((loop.elements ?? []) + [loop.you].compactMap { $0 }).map { GraphTarget($0, size: loops.elementSize) }
            }
    }

    public func graphTarget(at point: CGPoint, in viewport: GraphViewport) -> GraphTarget? {
        graphTargets.first { target in
            let centre = viewport.onScreen(x: target.drawn.x, y: target.drawn.y)
            return hypot(centre.x - point.x, centre.y - point.y) <= target.radius * viewport.zoom
        }
    }
}

public struct GraphGroups: Equatable, Sendable {
    public let side: GraphSide
    private var shown: [String: Bool] = [:]
    private var opened: String?

    public init(of side: GraphSide) { self.side = side }

    public var arguments: [String] {
        ["--detail", side.rawValue] + shown.sorted { $0.key < $1.key }.flatMap { [$0.value ? "--show" : "--hide", $0.key] }
            + (opened.map { ["--open", $0] } ?? [])
    }

    public mutating func toggle(_ group: GraphLegendGroup) {
        shown[group.word] = !(shown[group.word] ?? group.shown)
    }

    public mutating func press(_ press: EvaluatorsPress) {
        switch press.flag {
        case .open: opened = press.word
        case .hide, .show: press.word.map { shown[$0] = press.flag == .show }
        }
    }
}

public struct GraphViewport: Equatable {
    public var zoom: CGFloat
    public var origin: CGPoint

    public static let zooms: ClosedRange<CGFloat> = 0.1...4
    public static let step: CGFloat = 1.25
    public static let worded: CGFloat = 0.5
    static let margin: CGFloat = 24

    public init(zoom: CGFloat, origin: CGPoint) {
        self.zoom = zoom
        self.origin = origin
    }

    public static func opening(_ side: GraphSide, _ drawing: GraphDrawing, in size: CGSize) -> GraphViewport {
        var viewport = fitting(drawing, in: size, atLeast: side.opensAtLeast)
        if side.opensAtTheCorner {
            viewport.origin = CGPoint(x: max(viewport.origin.x, 0), y: max(viewport.origin.y, 0))
        }
        return viewport
    }

    public static func fitting(
        _ drawing: GraphDrawing, in size: CGSize, atLeast smallest: CGFloat = zooms.lowerBound
    ) -> GraphViewport {
        let across = (size.width - 2 * margin) / drawing.width
        let down = (size.height - 2 * margin) / drawing.height
        let zoom = clamped(min(max(min(across, down), smallest), 1))
        return GraphViewport(
            zoom: zoom,
            origin: CGPoint(x: (size.width - drawing.width * zoom) / 2, y: (size.height - drawing.height * zoom) / 2))
    }

    public static let columns: CGFloat = 40

    public static func fitting(
        _ evaluators: EvaluatorsDrawing, in size: CGSize, opening: Bool = false
    ) -> GraphViewport {
        let readable = evaluators.width * evaluators.evaluators.wordsFrom
        let side = min(20, max(8, (size.width - readable - 1) / 2))
        let top = columns + 4
        let across = (size.width - 2 * side) / max(evaluators.width, 1)
        let whole = min(across, (size.height - top - 14) / max(evaluators.height, 1))
        let zoom = clamped(min(opening ? max(whole, min(0.74, across)) : whole, 1.15))
        return GraphViewport(
            zoom: zoom, origin: CGPoint(x: max((size.width - evaluators.width * zoom) / 2, side), y: top))
    }

    public func inDrawing(_ point: CGPoint) -> CGPoint {
        CGPoint(x: (point.x - origin.x) / zoom, y: (point.y - origin.y) / zoom)
    }

    public func onScreen(x: Double, y: Double) -> CGPoint {
        CGPoint(x: origin.x + x * zoom, y: origin.y + y * zoom)
    }

    public func zoomed(by factor: CGFloat, around point: CGPoint) -> GraphViewport {
        let zoom = Self.clamped(self.zoom * factor)
        let scale = zoom / self.zoom
        return GraphViewport(
            zoom: zoom,
            origin: CGPoint(x: point.x - (point.x - origin.x) * scale, y: point.y - (point.y - origin.y) * scale))
    }

    public func panned(by offset: CGSize) -> GraphViewport {
        GraphViewport(zoom: zoom, origin: CGPoint(x: origin.x + offset.width, y: origin.y + offset.height))
    }

    static func clamped(_ zoom: CGFloat) -> CGFloat { min(max(zoom, zooms.lowerBound), zooms.upperBound) }
}
