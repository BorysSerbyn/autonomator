import CoreGraphics
import Foundation
import Testing

@testable import AutonomatorUICore

private let start = Date(timeIntervalSinceReferenceDate: 0)

private func after(_ milliseconds: Double) -> Date { start.addingTimeInterval(milliseconds / 1000) }

private func change(_ key: String, quiet: Bool = false) -> String {
    """
    {"key": "\(key)", "quiet": \(quiet), "at": "14:01:36", "name": "backup", "what": "its runs", "changed": "its runs", "took": "1 ran",
     "play": {"took": 3000, "turns": [500, 800, 1500], "steps": [0, 800, 900, 1500], "state": ["its runs"],
       "lights": [{"line": 0, "from": 0, "to": 500}, {"line": 1, "from": 900, "to": 1500, "health": "error"}],
       "fills": [{"evaluator": "verdict", "from": 500, "to": 800, "new": true}], "statuses": [{"key": "core", "at": 1500}]}}
    """
}

private func drawing(_ health: String, _ changes: [String]) throws -> EvaluatorsDrawing {
    let colour = health == "ok" ? "" : #", "health": "\#(health)""#
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion": 5,
             "nodes": [{"key": "core", "name": "", "status": {"health": "\(health)", "idling": true}, "target": {"action": "show-app"},
               "drawn": {"key": "core", "icon": "home", "title": "App", "x": 900, "y": 60, "size": 54, "joined": [0, 1], "label": "Autonomator", "summary": "\(health)"}}],
             "graph": {"width": 1000, "height": 400, "iconSize": 32, "views": [], "legend": [],
               "evaluators": {"wordsFrom": 0.5, "columns": [], "joints": [], "ends": [],
                 "head": {"words": [{"text": "\(health)", "x": 940, "y": 60, "size": 12}]},
                 "ran": {"new": "new", "same": "same", "not": "not"},
                 "rows": [{"key": "backup", "group": "automation", "x": 0, "y": 40, "width": 660, "height": 24, "title": {}, "press": {"flag": "open", "word": "backup"}}],
                 "state": [{"key": "its runs", "x": 230, "y": 52, "width": 4, "height": 12, "label": "State", "joined": [0, 1]}],
                 "each": [{"key": "verdict", "x": 500, "y": 52, "width": 16, "height": 8, "label": "Verdict", "joined": [0, 1]}],
                 "lines": [{"from": "its runs", "to": "verdict", "points": [{"x": 230, "y": 52}, {"x": 492, "y": 52}]},
                           {"from": "verdict", "to": "core", "points": [{"x": 508, "y": 52}, {"x": 873, "y": 60}]\(colour)}],
                 "changes": [\(changes.joined(separator: ","))]}}}
            """.utf8))
    return try #require(EvaluatorsDrawing(status))
}

@Test func whatAChangeReachesKeepsItsLookUntilItsLightArrives() throws {
    var player = EvaluatorsPlayer()
    player.comes(try drawing("ok", [change("first")]), at: start)
    player.advance(to: after(3100))
    player.comes(try drawing("error", [change("second"), change("first")]), at: after(4000))
    func look(_ milliseconds: Double) throws -> (circle: String?, line: String?, head: String?) {
        let look = try #require(player.look(at: after(4000 + milliseconds), moving: true))
        let core = try #require(look.now.mark("core"))
        return (look.health(of: core), look.health(ofLine: 1), look.head.words?.first?.text)
    }
    #expect(try look(1400) == ("ok", nil, "ok"))
    #expect(try look(1600) == ("error", "error", "error"))
    player.advance(to: after(7100))
    #expect(player.playing == nil && player.shown == "second")
}

@Test func whileOnePlaysWhatsPointedAtTellsOfTheLastThatPlayedToItsEnd() throws {
    var player = EvaluatorsPlayer()
    player.comes(try drawing("ok", [change("first")]), at: start)
    func pointed(at milliseconds: Double) throws -> (ran: String?, paths: EvaluatorsPaths?) {
        let look = try #require(player.look(at: after(milliseconds), moving: false, pointingAt: "verdict"))
        return (look.now.ran(try #require(look.now.mark("verdict")), in: player.marked), look.paths)
    }
    #expect(try pointed(at: 100) == (nil, nil))
    player.advance(to: after(3100))
    let paths = EvaluatorsPaths(keys: ["its runs", "verdict", "core"], lines: [0, 1])
    #expect(try pointed(at: 3200) == ("new", paths))
    player.comes(try drawing("ok", [change("second"), change("first")]), at: after(4000))
    #expect(player.shown == "second" && player.marked == "first")
    #expect(try pointed(at: 4100) == ("new", nil))
}

@Test func openingPlaysTheNewestThatIsntQuietInTheColoursOfNow() throws {
    var player = EvaluatorsPlayer()
    player.comes(try drawing("error", [change("tick", quiet: true), change("run")]), at: start)
    #expect(player.playing?.change.key == "run")
    let look = try #require(player.look(at: after(100), moving: true))
    #expect(look.health(of: try #require(look.now.mark("core"))) == "error")
}

@Test func changesFasterThanTheyPlayLeaveOnlyTheNewest() throws {
    var player = EvaluatorsPlayer()
    player.comes(try drawing("ok", []), at: start)
    player.comes(try drawing("ok", [change("a")]), at: start)
    player.comes(try drawing("ok", ["d", "c", "tick", "b", "a"].map { change($0, quiet: $0 == "tick") }), at: after(100))
    var order = [player.playing?.change.key]
    for turn in 1...4 {
        player.advance(to: after(Double(turn) * 3100))
        order.append(player.playing?.change.key)
    }
    #expect(order == ["a", "d", nil, nil, nil])
}

@Test func withReducedMotionAChangeIsShownInStepsAndNothingRuns() throws {
    var player = EvaluatorsPlayer()
    player.still = true
    player.comes(try drawing("ok", [change("run")]), at: start)
    let look = try #require(player.look(at: after(400), moving: true))
    #expect(look.running.isEmpty && !look.lines.isEmpty && !look.now.marks.contains(where: look.moves))
    player.advance(to: after(1000))
    #expect(player.playing == nil && player.shown == "run")
}

@Test func theEvaluatorsWordsCanBeReadInTheNarrowestWindow() throws {
    let drawing = try drawing("ok", [])
    for width in [520.0, 560, 760, 1240] {
        let viewport = GraphViewport.fitting(drawing, in: CGSize(width: width, height: 700), opening: true)
        #expect(drawing.worded(at: viewport.zoom) && viewport.onScreen(x: drawing.width, y: 0).x <= width)
    }
}

@Test func pressingARowAsksForItOpenAndAStatusIsntTheRow() throws {
    let drawing = try drawing("ok", [])
    let viewport = GraphViewport(zoom: 1, origin: .zero)
    func pressed(_ x: Double, _ y: Double) -> EvaluatorsPress? {
        let on = drawing.pointed(at: CGPoint(x: x, y: y), in: viewport) { _ in 0 }
        return drawing.press(on: on.mark, on.row)
    }
    #expect(pressed(900, 60) == nil && pressed(100, 200) == nil)
    var groups = GraphGroups(of: .evaluators)
    groups.press(try #require(pressed(100, 50)))
    groups.press(EvaluatorsPress(flag: .hide, word: "remote"))
    #expect(groups.arguments == ["--detail", "evaluators", "--hide", "remote", "--open", "backup"])
    groups.press(EvaluatorsPress(flag: .open))
    #expect(groups.arguments == ["--detail", "evaluators", "--hide", "remote"])
}
