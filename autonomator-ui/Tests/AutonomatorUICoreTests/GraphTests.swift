import CoreGraphics
import Foundation
import Testing

@testable import AutonomatorUICore

private func drawing(_ width: Double, _ height: Double) throws -> GraphDrawing {
    try JSONDecoder().decode(
        GraphDrawing.self, from: Data(#"{"width":\#(width),"height":\#(height),"iconSize":32,"views":[],"legend":[]}"#.utf8))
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
    let first = GraphViewport.opening(.graph, small, in: area.size)
    #expect(showsAll(first, small) && first.zoom == 1 && centred(first, small))

    let big = try drawing(2000, 2000)
    let readable = GraphViewport.opening(.graph, big, in: area.size)
    #expect(readable.zoom == 0.5 && !showsAll(readable, big) && centred(readable, big))

    let fit = GraphViewport.fitting(big, in: area.size)
    #expect(showsAll(fit, big) && centred(fit, big))

    let loops = GraphViewport.opening(.loops, big, in: area.size)
    #expect(loops.zoom > readable.zoom && loops.onScreen(x: 0, y: 0) == .zero)
    #expect(centred(GraphViewport.opening(.loops, small, in: area.size), small))

    let nothing = GraphViewport.opening(.loops, try drawing(0, 0), in: area.size)
    #expect(nothing.zoom == 1 && nothing.origin.x.isFinite && nothing.origin.y.isFinite)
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

@Test func pressingAGroupInTheLegendTurnsItFromWhatItShowsAndAsksForThat() throws {
    func group(_ json: String) throws -> GraphLegendGroup {
        try JSONDecoder().decode(GraphLegendGroup.self, from: Data(json.utf8))
    }
    let remotes = try group(#"{"icon":"server","title":"Remote","word":"remote","shown":true}"#)
    let internalGroup = try group(#"{"icon":"gear","title":"Internal","word":"internal","shown":false}"#)
    var groups = GraphGroups(of: .graph)
    #expect(GraphGroups(of: .loops).arguments == ["--detail", "loops"])
    #expect(groups.arguments == ["--detail", "graph"])
    groups.toggle(remotes)
    groups.toggle(internalGroup)
    #expect(groups.arguments == ["--detail", "graph", "--show", "internal", "--hide", "remote"])
    groups.toggle(remotes)
    #expect(groups.arguments == ["--detail", "graph", "--show", "internal", "--show", "remote"])
}

@Test func aNodeOfNoKindIsReadAndDrawnInTheInternalGroup() throws {
    let node = try JSONDecoder().decode(
        StatusNode.self,
        from: Data(
            #"{"key":"backend","name":"backend","status":{"health":"ok","idling":true},"target":{"action":"show-app"},"drawn":{"key":"backend","icon":"circle","title":"Internal","x":1,"y":2,"label":"Internal · backend","summary":"All good","group":"internal"}}"#
                .utf8))
    #expect(node.key == "backend" && node.drawn?.label == "Internal · backend" && node.drawn?.group == "internal")
}

@Test func anElementAndWhoClosesTheLoopArePointedAtAsAThingIs() throws {
    let status = try RunStatus.decode(
        Data(
            #"""
            {"schemaVersion": 5, "updatedAt": "2026-12-24T02:00:00Z",
             "nodes": [{"key": "config", "name": "config", "status": {"health": "error", "idling": true}, "target": {"action": "show-app"},
               "drawn": {"key": "config", "icon": "circle", "title": "Internal", "x": 80, "y": 50, "label": "Internal · config", "summary": "It can't be read",
                 "group": "internal", "name": {"lines": ["config"], "x": 80, "y": 83}}}],
             "graph": {"width": 200, "height": 180, "iconSize": 44, "views": [], "legend": [],
               "loops": {"elementSize": 22, "textSize": 11, "lineHeight": 13.5, "nameSize": 12, "key": [], "outside": [],
                 "each": [{"things": ["config"],
                   "elements": [{"key": "take it in", "icon": "sliders", "title": "Controller", "x": 80, "y": 10, "label": "Controller · take it in", "summary": "Woken when it changes"}],
                   "you": {"key": "you, of config", "icon": "person", "title": "You", "x": 150, "y": 150, "label": "You, told by the status", "summary": "What's wrong is in the status"}}]}}}
            """#.utf8))
    let viewport = GraphViewport(zoom: 2, origin: CGPoint(x: 10, y: 20))
    func pointed(_ x: Double, _ y: Double) -> GraphTarget? {
        status.graphTarget(at: viewport.onScreen(x: x, y: y), in: viewport)
    }
    #expect(pointed(80, 65)?.drawn.label == "Internal · config" && pointed(80, 65)?.health == "error")
    #expect(pointed(88, 10)?.drawn.summary == "Woken when it changes" && pointed(88, 10)?.health == nil)
    #expect(pointed(150, 150)?.drawn.label == "You, told by the status")
    #expect(pointed(95, 10) == nil)
}
