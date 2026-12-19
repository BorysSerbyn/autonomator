import CoreGraphics

public typealias GraphNode = Components.Schemas.RunStatusNode
public typealias GraphDrawing = Components.Schemas.RunStatusGraph
public typealias GraphLegendKind = Components.Schemas.RunStatusLegendKind

public struct GraphKinds: Equatable, Sendable {
    private var shown: [String: Bool] = [:]

    public init() {}

    public var arguments: [String] {
        ["--detail", "graph"] + shown.sorted { $0.key < $1.key }.flatMap { [$0.value ? "--show" : "--hide", $0.key] }
    }

    public mutating func toggle(_ kind: GraphLegendKind) {
        guard let word = kind.word else { return }
        shown[word] = !(shown[word] ?? kind.shown)
    }
}

public struct GraphViewport: Equatable {
    public var zoom: CGFloat
    public var origin: CGPoint

    public static let zooms: ClosedRange<CGFloat> = 0.1...4
    public static let step: CGFloat = 1.25
    public static let readable: CGFloat = 0.5
    static let margin: CGFloat = 24

    public init(zoom: CGFloat, origin: CGPoint) {
        self.zoom = zoom
        self.origin = origin
    }

    public static func fitting(_ drawing: GraphDrawing, in size: CGSize, atLeast smallest: CGFloat) -> GraphViewport {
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
