import CoreGraphics
import Foundation
import Testing

@testable import AutonomatorUICore

@Test func aNodeOpensItsTargetUnlessItIsTheApp() throws {
    let json = """
        {"schemaVersion":4,"updatedAt":"2026-12-19T11:23:54Z","health":"ok","busy":false,"open":{"action":"show-app"},"routines":[],
         "graph":{"width":120,"height":128,"iconSize":32,"legend":[{"icon":"home","title":"Autonomator"},{"icon":"clock","title":"Routine"}]},
         "nodes":[
           {"key":"core","kind":"core","name":"","health":"ok","target":{"action":"show-app"},"below":["automation:standup"],
            "drawn":{"icon":"home","title":"Autonomator","x":60,"y":16,"label":"Autonomator","summary":"All good",
                     "edges":[{"to":"automation:standup","points":[{"x":60,"y":32},{"x":60,"y":96}]}]}},
           {"key":"automation:standup","kind":"automation","name":"standup","health":"error","target":{"action":"show-run","routine":"standup"},
            "drawn":{"icon":"clock","title":"Routine","x":60,"y":112,"label":"Routine · standup","summary":"Failed"}}]}
        """
    let status = try RunStatus.decode(Data(json.utf8))
    let nodes = try #require(status.nodes)
    #expect(status.graph?.legend.map(\.title) == ["Autonomator", "Routine"])
    #expect(nodes[0].drawn?.edges?.first?.points.count == 2)
    #expect(nodes[0].opens == nil)
    #expect(nodes[1].opens == .show(.automation("standup")))
}

@Test func theFirstViewFitsTheDrawingOrStartsAtHalfSizeOnTheApp() throws {
    func drawing(_ width: Double, _ height: Double) throws -> GraphDrawing {
        try JSONDecoder().decode(
            GraphDrawing.self, from: Data(#"{"width":\#(width),"height":\#(height),"iconSize":32,"legend":[]}"#.utf8))
    }
    let area = CGSize(width: 800, height: 600)

    let small = GraphViewport.fitting(
        try drawing(200, 100), head: CGPoint(x: 100, y: 16), in: area, atLeast: GraphViewport.readable)
    #expect(small == GraphViewport(zoom: 1, origin: CGPoint(x: 300, y: 250)))

    let strip = try drawing(2200, 300)
    let first = GraphViewport.fitting(strip, head: CGPoint(x: 1000, y: 16), in: area, atLeast: GraphViewport.readable)
    #expect(first == GraphViewport(zoom: 0.5, origin: CGPoint(x: -100, y: 225)))
    #expect(first.onScreen(x: 1000, y: 16).x == 400)

    let whole = GraphViewport.fitting(
        strip, head: CGPoint(x: 1000, y: 16), in: area, atLeast: GraphViewport.zooms.lowerBound)
    #expect(abs(whole.onScreen(x: 0, y: 0).x - 24) < 1e-9 && abs(whole.onScreen(x: 2200, y: 0).x - 776) < 1e-9)

    let zoomed = first.zoomed(by: 2, around: CGPoint(x: 300, y: 200))
    #expect(zoomed.zoom == 1 && zoomed.onScreen(x: 800, y: -50) == CGPoint(x: 300, y: 200))
}
