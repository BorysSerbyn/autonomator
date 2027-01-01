import AutonomatorUICore
import Foundation

@MainActor
final class FollowedModel: ObservableObject, DrawnForARoom {
    private struct Place {
        let asked: FollowedAsked
        let scrolled: CGFloat
    }

    @Published private(set) var player = FollowedPlayer()
    @Published private(set) var stage = FollowedStage()
    @Published private(set) var slide: FollowedSlide?
    @Published private(set) var drawnAt = Date()
    @Published private(set) var pointed: FollowedPointed?
    @Published private(set) var pointer: CGPoint?
    @Published var opensList = false
    @Published var listsOthers = false
    private var questions = FollowedQuestions()
    private var room = CGSize.zero
    private var past: [Place] = []
    private var ahead: [Place] = []
    private var landing: CGFloat?
    private var tells: (Data) -> Void = { _ in }
    var turned: () -> Void = {}

    func watched(_ tells: @escaping (Data) -> Void) {
        self.tells = tells
        questions.startsAgain()
        ask()
    }

    func resized(to room: CGSize) {
        self.room = room
        ask()
    }

    private func ask() { tell(questions.asks(player.question, in: room)) }

    private func tell(_ question: FollowedAsked?) {
        if let question, let line = try? JSONEncoder().encode(question) { tells(line) }
    }

    func hears(_ status: RunStatus?, _ drawing: FollowedDrawing?) {
        guard let drawing else {
            player.forgets()
            slide = nil
            return
        }
        let answer = questions.hears(answerTo: drawing.told.asked)
        tell(answer.tells)
        if answer.draws { draw(drawing) }
    }

    private func draw(_ drawing: FollowedDrawing) {
        let (now, was) = (Date(), player.now)
        let spots = was.map(stage.spots) ?? [:]
        player.comes(drawing, at: now)
        let elsewhere = was?.isElsewhere(than: drawing) != false
        if let landing { stage = FollowedStage(scrolled: elsewhere ? landing : stage.scrolled) }
        landing = nil
        stage.settle(on: drawing)
        if let was {
            let redrawn = elsewhere || !drawing.hasRows(of: was)
            if redrawn, let row = drawing.told.reveal { stage.reveal(row, on: drawing) }
            let (asked, before) = (drawing.told.asked, was.told.asked)
            if !player.still, redrawn || (asked.width, asked.height) == (before.width, before.height) {
                slide = FollowedSlide(from: spots, to: drawing, on: stage, redrawn: redrawn, at: now) ?? slide
            }
        }
        drawnAt = now
        pointed = nil
        point(at: pointer)
        ask()
        if was?.title != drawing.title { turned() }
    }

    var moves: Bool { player.busy || slide != nil }

    func tick(_ date: Date) {
        let (slides, over) = (slide != nil, player.isOver(at: date))
        let lands = player.isLanding(at: date) || player.isLanding(at: drawnAt)
        guard slides || lands || over || player.turned(at: date) != player.turned(at: drawnAt) else { return }
        if slide?.share(at: date) == 1 { slide = nil }
        if over {
            player.advance(to: date)
            ask()
        }
        drawnAt = date
    }

    func keepStill(_ still: Bool) { player.still = still }

    func go(to asked: FollowedAsked) {
        if asked.graph != player.question.graph {
            past.append(place)
            ahead = []
        }
        land(on: Place(asked: asked, scrolled: 0))
    }

    private var place: Place { Place(asked: player.question, scrolled: stage.scrolled) }

    private func land(on place: Place) {
        opensList = false
        landing = place.scrolled
        player.asks(place.asked)
        ask()
        turned()
    }

    func title(back: Bool) -> String? {
        (back ? past : ahead).last.flatMap { player.now?.title(of: $0.asked) }
    }

    func step(back: Bool) {
        guard let place = back ? past.popLast() : ahead.popLast() else { return }
        if back { ahead.append(self.place) } else { past.append(self.place) }
        land(on: place)
    }

    func again(_ key: String) {
        opensList = false
        player.again(key, at: Date())
        drawnAt = Date()
        ask()
    }

    func point(at point: CGPoint?) {
        pointer = point
        let on = point.flatMap { point in player.now?.pointed(at: point, in: stage) }
        if on?.key != pointed?.key { pointed = on }
    }

    func pan(by offset: CGSize) { move { $0.pan(by: offset, on: $1) } }

    func zoom(by factor: CGFloat, around point: CGPoint? = nil) {
        move { stage, drawing in
            let page = drawing.told.page.drawing
            stage.zoom(by: factor, around: point ?? CGPoint(x: page.width / 2, y: page.height / 2))
        }
    }

    func showWhole() { move { $0.showWhole($1) } }

    private func move(_ change: (inout FollowedStage, FollowedDrawing) -> Void) {
        guard let now = player.now else { return }
        change(&stage, now)
        point(at: pointer)
    }
}
