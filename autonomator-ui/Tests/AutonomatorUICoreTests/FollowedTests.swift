import CoreGraphics
import Foundation
import Testing

@testable import AutonomatorUICore

private let start = Date(timeIntervalSinceReferenceDate: 0)

private func after(_ milliseconds: Double) -> Date { start.addingTimeInterval(milliseconds / 1000) }

private func drawing(
    _ health: String, shows: String? = nil, _ changes: [String] = [], unheard: [String] = [], height: Int = 400
) throws -> FollowedDrawing {
    let brings = health == "ok" ? "" : #", "health": "\#(health)""#
    let shown = shows.map { key in
        """
        "shown": {"key": "\(key)", "at": "14:01:36", "name": "backup", "what": "its runs", "changed": "its runs", "took": "1 ran",
          "reached": "It changed", "play": {"took": 3000, "turns": [500, 800, 1500], "steps": [0, 800, 1500], "state": ["its runs"],
          "lights": [{"line": 0, "from": 0, "to": 500}, {"line": 1, "from": 900, "to": 1500, "health": "error"}],
          "fills": [{"mark": "verdict", "from": 500, "to": 800, "new": true}], "reach": [{"key": "app", "at": 1500}]}},
        """
    }
    let each = changes.map { key in
        let here = unheard.contains(key) ? "" : #""here": "reached", "#
        return
            #"{"key": "\#(key)", "at": "14:01:36", "name": "backup", "what": "its runs", \#(here)"press": {"change": "\#(key)"}}"#
    }
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion": 5,
             "nodes": [{"key": "core", "name": "", "status": {"health": "\(health)", "idling": true}, "target": {"action": "show-app"}}],
             "graph": {"width": 0, "height": 0, "iconSize": 32, "views": [], "legend": [],
               "followed": {"asked": {}, "title": "Followed", "width": 700, "height": \(height),
                 "page": {"as": "names", "headings": 20, "drawing": {"x": 0, "y": 36, "width": 760, "height": 420, "radius": 0},
                   "legend": {"x": 0, "y": 0, "width": 760, "height": 36, "radius": 0},
                   "changes": {"x": 0, "y": 456, "width": 760, "height": 38, "radius": 0}},
                 "graphs": [{"icon": "home", "title": "Everything", "word": "", "says": "\(health)", "here": true, "press": {}}],
                 "rows": [{"key": "backup", "x": 0, "y": 40, "width": 660, "height": 24, "label": "backup", "press": {"open": ["backup"]}}],
                 "lines": [{"from": "its runs", "to": "verdict", "width": 1, "points": [{"x": 230, "y": 52}, {"x": 492, "y": 52}]},
                           {"from": "verdict", "to": "app", "width": 1, "points": [{"x": 508, "y": 52}, {"x": 600, "y": 52}]\(brings)}],
                 "marks": [{"key": "its runs", "kind": "state", "row": "backup", "x": 230, "y": 52, "width": 4, "height": 12},
                           {"key": "verdict", "kind": "evaluator", "row": "backup", "x": 500, "y": 52, "width": 16, "height": 8},
                           {"key": "app", "kind": "app", "x": 620, "y": 52, "width": 40, "height": 40, "health": "\(health)", "label": "Autonomator", "opens": {"action": "show-setup"}}],
                 \(shown ?? "")
                 "pace": {"slides": 460, "settles": 380, "steps": 190, "passes": 1500, "rings": 500, "turns": 420, "glows": 700, "waiting": 3},
                 "changes": {"title": "Latest changes", "latest": "Latest", "each": [\(each.joined(separator: ","))]}}}}
            """.utf8))
    return try #require(FollowedDrawing(status))
}

@Test func whatAChangeReachesKeepsItsLookUntilItsLightArrives() throws {
    var player = FollowedPlayer()
    player.comes(try drawing("ok", shows: "first", ["first"]), at: start)
    player.advance(to: after(3100))
    player.comes(try drawing("error", shows: "second", ["second", "first"]), at: after(4000))
    func look(_ milliseconds: Double) throws -> [String?] {
        let look = try #require(FollowedLook(player, at: after(4000 + milliseconds), moving: true, pointed: nil))
        return [look.health(of: try #require(look.now.marks["app"])), look.health(ofLine: 1)]
    }
    #expect(try look(1400) == ["ok", nil])
    #expect(try look(1600) == ["error", "error"])
    player.advance(to: after(7100))
    let played = try #require(FollowedLook(player, at: after(7200), moving: false, pointed: nil))
    #expect(!player.busy && played.lights.allSatisfy(played.isMarked))
}

@Test func whatAChangeBringsComesWithItsLight() throws {
    var player = FollowedPlayer()
    var empty = try drawing("ok").told
    empty.marks.removeAll { $0.key == "app" }
    player.comes(FollowedDrawing(empty), at: start)
    player.comes(try drawing("ok", shows: "brings", ["brings"]), at: start)
    func landed(_ milliseconds: Double) -> Double? {
        FollowedLook(player, at: after(milliseconds), moving: false, pointed: nil)?.landed("app")
    }
    #expect(landed(1400) == 0 && landed(1590) == 0.5 && landed(1700) == 1)
    #expect(player.isLanding(at: after(1590)) && !player.isLanding(at: after(1700)))
}

@Test func changesFasterThanTheyPlayLeaveOnlyTheNewest() throws {
    var player = FollowedPlayer()
    player.comes(try drawing("ok"), at: start)
    player.comes(try drawing("ok", shows: "a", ["a"]), at: start)
    player.comes(try drawing("ok", shows: "a", ["f", "e", "d", "c", "b", "a"], unheard: ["b"]), at: after(100))
    #expect(player.playing?.change.key == "a")
    player.advance(to: after(3100))
    #expect(!player.busy && player.question.change == "f")
    player.comes(try drawing("ok", shows: "f", ["f", "e", "d", "c", "b", "a"], unheard: ["b"]), at: after(3200))
    #expect(player.playing?.change.key == "f")
    player.advance(to: after(6300))
    #expect(!player.busy)
}

@Test func withReducedMotionAChangeIsShownInSteps() throws {
    var player = FollowedPlayer()
    player.still = true
    player.comes(try drawing("ok", shows: "run", ["run"]), at: start)
    let look = try #require(FollowedLook(player, at: after(400), moving: false, pointed: nil))
    #expect(look.lights.allSatisfy(look.isMarked) && look.fill("verdict") != nil && look.since("app") >= 0)
    player.advance(to: after(600))
    #expect(!player.busy)
}

@Test func pressingARowAsksForItOpenAndAMarkOnItOpensItsOwn() throws {
    let drawing = try drawing("ok", height: 900)
    var stage = FollowedStage()
    stage.settle(on: drawing)
    func pointed(_ x: Double, _ y: Double) -> FollowedPointed? {
        drawing.pointed(at: stage.viewport.onScreen(x: x, y: y), in: stage)
    }
    #expect(pointed(100, 50)?.press?.open == ["backup"] && pointed(100, 200) == nil)
    #expect(pointed(620, 52)?.opens == .show(.setup) && pointed(620, 52)?.press == nil)
    stage.pan(by: CGSize(width: 0, height: -2000), on: drawing)
    #expect(stage.scrolled == 500)
}

@Test func whileOneQuestionIsOpenOnlyTheLastOfTheRestIsAskedNext() throws {
    var questions = FollowedQuestions()
    func asks(_ question: FollowedAsked, _ room: CGSize) -> FollowedAsked? { questions.asks(question, in: room) }
    #expect(asks(FollowedAsked(), .zero) == nil)
    let asked = asks(FollowedAsked(), CGSize(width: 760, height: 700))
    let first = try #require(asked)
    #expect(first.width == 760 && first.height == 700)
    #expect(asks(FollowedAsked(), CGSize(width: 800, height: 700)) == nil)
    #expect(asks(FollowedAsked(), CGSize(width: 900, height: 700)) == nil)
    let resized = questions.hears(answerTo: first)
    #expect(resized.draws && resized.tells?.width == 900)
    #expect(asks(FollowedAsked(graph: "status"), CGSize(width: 900, height: 700)) == nil)
    let turned = questions.hears(answerTo: try #require(resized.tells))
    #expect(!turned.draws && turned.tells?.graph == "status")
    let late = questions.hears(answerTo: first)
    #expect(!late.draws)
}

@Test func aCommandThatStartsAgainIsAskedTheLastQuestionAgain() async throws {
    let script = FileManager.default.temporaryDirectory.appending(path: "autonomator-ui-test-\(UUID().uuidString)")
    try "#!/bin/sh\nread question\necho \"$question\"\n".write(to: script, atomically: true, encoding: .utf8)
    try FileManager.default.setAttributes([.posixPermissions: 0o755], ofItemAtPath: script.path)
    let (lines, heard) = AsyncStream.makeStream(of: Data?.self)
    let following = Following(cli: CLI(executable: script), arguments: []) { heard.yield($0) }
    following.ask(Data("which?".utf8))
    following.start()
    let givenUp = Task {
        try await Task.sleep(for: .seconds(20))
        heard.finish()
    }
    var each = lines.makeAsyncIterator()
    for _ in 1...2 { #expect(await each.next() == Data("which?".utf8)) }
    givenUp.cancel()
    following.stop()
}
