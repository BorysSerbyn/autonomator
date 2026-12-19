import CoreGraphics

public typealias GraphNode = Components.Schemas.RunStatusNode
public typealias GraphDrawing = Components.Schemas.RunStatusGraph

extension GraphNode {
    public var opens: Target? { target.action.rawValue == "show-app" ? nil : target.opens }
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

    public static func fitting(
        _ drawing: GraphDrawing, head: CGPoint, in size: CGSize, atLeast smallest: CGFloat
    ) -> GraphViewport {
        let across = (size.width - 2 * margin) / drawing.width
        let down = (size.height - 2 * margin) / drawing.height
        let zoom = clamped(min(max(min(across, down), smallest), 1))
        let x = zoom > across ? size.width / 2 - head.x * zoom : (size.width - drawing.width * zoom) / 2
        let y = zoom > down ? margin : (size.height - drawing.height * zoom) / 2
        return GraphViewport(zoom: zoom, origin: CGPoint(x: x, y: y))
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
