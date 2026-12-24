import CoreGraphics
import Foundation

public typealias GraphDrawing = Components.Schemas.RunStatusGraph
public typealias GraphLegendGroup = Components.Schemas.RunStatusLegendGroup

public enum GraphSide: String, CaseIterable, Sendable {
    case graph, loops

    public var title: String {
        switch self {
        case .graph: "Relies on"
        case .loops: "Control loops"
        }
    }

    var opensAtLeast: CGFloat { self == .graph ? 0.5 : 0.7 }
    var opensAtTheCorner: Bool { self == .loops }
}

public struct GraphTarget: Equatable {
    public let key, label, summary: String
    public let health: String?
    public let opens: Target?
    public let x, y, radius: Double

    init(_ node: StatusNode, _ drawn: Components.Schemas.RunStatusDrawn, size: Double) {
        key = node.key
        label = drawn.label
        summary = drawn.summary
        health = node.status.health.rawValue
        opens = drawn.opens?.opens
        x = drawn.x
        y = drawn.y
        radius = size / 2
    }

    init(_ mark: Components.Schemas.RunStatusMark, in loop: Components.Schemas.RunStatusLoop, size: Double) {
        key = loop.key(of: mark)
        label = mark.label
        summary = mark.summary
        health = nil
        opens = nil
        x = mark.x
        y = mark.y
        radius = size / 2
    }
}

extension Components.Schemas.RunStatusLoop {
    public func key(of mark: Components.Schemas.RunStatusMark) -> String {
        (things.first ?? "") + " " + mark.label
    }

    public var marks: [Components.Schemas.RunStatusMark] { (elements ?? []) + [you].compactMap { $0 } }
}

extension RunStatus {
    public var graphTargets: [GraphTarget] {
        guard let graph else { return [] }
        let things = nodes.compactMap { node in node.drawn.map { GraphTarget(node, $0, size: graph.iconSize) } }
        guard let loops = graph.loops else { return things }
        return things
            + loops.each.flatMap { loop in
                loop.marks.map { GraphTarget($0, in: loop, size: loops.elementSize) }
            }
    }

    public func graphTarget(at point: CGPoint, in viewport: GraphViewport) -> GraphTarget? {
        graphTargets.first { target in
            let centre = viewport.onScreen(x: target.x, y: target.y)
            return hypot(centre.x - point.x, centre.y - point.y) <= target.radius * viewport.zoom
        }
    }
}

public struct GraphGroups: Equatable, Sendable {
    public let side: GraphSide
    private var shown: [String: Bool] = [:]

    public init(of side: GraphSide) { self.side = side }

    public var arguments: [String] {
        ["--detail", side.rawValue] + shown.sorted { $0.key < $1.key }.flatMap { [$0.value ? "--show" : "--hide", $0.key] }
    }

    public mutating func toggle(_ group: GraphLegendGroup) {
        shown[group.word] = !(shown[group.word] ?? group.shown)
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
