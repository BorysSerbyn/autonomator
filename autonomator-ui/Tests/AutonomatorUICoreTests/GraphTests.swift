import CoreGraphics
import Foundation
import Testing

@testable import AutonomatorUICore

private func drawing(_ width: Double, _ height: Double) throws -> GraphDrawing {
    try JSONDecoder().decode(
        GraphDrawing.self, from: Data(#"{"width":\#(width),"height":\#(height),"iconSize":32,"legend":[]}"#.utf8))
}

private func near(_ a: CGPoint, _ b: CGPoint) -> Bool { abs(a.x - b.x) < 1e-9 && abs(a.y - b.y) < 1e-9 }

@Test func fittingCentresTheDrawingAndTheFirstViewStopsAtHalfSize() throws {
    let area = CGRect(x: 0, y: 0, width: 800, height: 600)
    func showsAll(_ viewport: GraphViewport, _ drawing: GraphDrawing) -> Bool {
        area.contains(viewport.onScreen(x: 0, y: 0))
            && area.contains(viewport.onScreen(x: drawing.width, y: drawing.height))
    }
    func centred(_ viewport: GraphViewport, _ drawing: GraphDrawing) -> Bool {
        near(viewport.onScreen(x: drawing.width / 2, y: drawing.height / 2), CGPoint(x: area.midX, y: area.midY))
    }

    let small = try drawing(200, 200)
    let first = GraphViewport.fitting(small, in: area.size, atLeast: GraphViewport.readable)
    #expect(showsAll(first, small) && first.zoom == 1 && centred(first, small))

    let big = try drawing(2000, 2000)
    let readable = GraphViewport.fitting(big, in: area.size, atLeast: GraphViewport.readable)
    #expect(readable.zoom == GraphViewport.readable && !showsAll(readable, big) && centred(readable, big))

    let fit = GraphViewport.fitting(big, in: area.size, atLeast: GraphViewport.zooms.lowerBound)
    #expect(showsAll(fit, big) && centred(fit, big))
}

@Test func zoomingKeepsWhatsUnderThePointerStill() {
    let viewport = GraphViewport(zoom: 0.5, origin: CGPoint(x: -100, y: 225))
    let pointer = CGPoint(x: 300, y: 200)
    let under = (x: (pointer.x - viewport.origin.x) / viewport.zoom, y: (pointer.y - viewport.origin.y) / viewport.zoom)
    for factor: CGFloat in [2, 0.8, 100] {
        let zoomed = viewport.zoomed(by: factor, around: pointer)
        #expect(GraphViewport.zooms.contains(zoomed.zoom))
        #expect(near(zoomed.onScreen(x: under.x, y: under.y), pointer))
    }
}

@Test func pressingAKindInTheLegendTurnsItFromWhatItShowsAndAsksForThat() throws {
    func kind(_ json: String) throws -> GraphLegendKind {
        try JSONDecoder().decode(GraphLegendKind.self, from: Data(json.utf8))
    }
    let gatherer = try kind(#"{"icon":"search","title":"Gatherer","word":"gatherer","shown":true}"#)
    let reactor = try kind(#"{"icon":"eye","title":"Status reactor","word":"reactor","shown":false}"#)
    let app = try kind(#"{"icon":"home","title":"Autonomator","shown":true}"#)
    var kinds = GraphKinds()
    #expect(kinds.arguments == ["--detail", "graph"])
    kinds.toggle(gatherer)
    kinds.toggle(reactor)
    kinds.toggle(app)
    #expect(kinds.arguments == ["--detail", "graph", "--hide", "gatherer", "--show", "reactor"])
    kinds.toggle(gatherer)
    #expect(kinds.arguments == ["--detail", "graph", "--show", "gatherer", "--show", "reactor"])
}

@Test func aNodeOfNoKindIsReadAndDrawnUnderTheKindlessEntry() throws {
    let node = try JSONDecoder().decode(
        GraphNode.self,
        from: Data(
            #"{"key":"backend","name":"backend","health":"ok","target":{"action":"show-app"},"drawn":{"icon":"circle","title":"Kindless","x":1,"y":2,"label":"Kindless · backend","summary":"All good"}}"#
                .utf8))
    #expect(node.kind == nil && node.key == "backend" && node.drawn?.label == "Kindless · backend")
}
