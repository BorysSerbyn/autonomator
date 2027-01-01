import AutonomatorUICore
import Foundation

@MainActor
final class MainLoopModel: ObservableObject, DrawnForARoom {
    @Published private(set) var drawing: MainLoop?
    @Published private(set) var turning = MainLoopTurning()
    @Published private(set) var shown = 1.0
    @Published var appStatus: RunStatus?
    private var questions = FollowedQuestions(narrowest: 300)
    private var tells: (Data) -> Void = { _ in }
    private var room = CGSize.zero
    private var last = Date()
    private(set) var still = false
    var turned: () -> Void = {}

    static let foot: CGFloat = 50

    func watched(_ tells: @escaping (Data) -> Void) {
        self.tells = tells
        questions.startsAgain()
        ask()
    }

    func resized(to room: CGSize) {
        self.room = CGSize(width: room.width, height: room.height - Self.foot)
        ask()
    }

    private func ask() { tell(questions.asks(FollowedAsked(), in: room)) }

    private func tell(_ question: FollowedAsked?) {
        if let question, let line = try? JSONEncoder().encode(question) { tells(line) }
    }

    func hears(_ status: RunStatus?, _ drawing: FollowedDrawing?) {
        let heard = status?.graph?.mainLoop
        if heard?.asked != self.drawing?.asked { self.drawing = heard }
        guard let heard else { return }
        tell(questions.hears(answerTo: heard.asked).tells)
    }

    func keepStill(_ still: Bool) { self.still = still }

    func turnOver() {
        turning.turnOver(from: !turning.moves)
        last = Date()
        if still {
            turning.lands()
            shown = 0
        }
    }

    func tick(_ date: Date) {
        guard let pace = drawing?.pace else { return }
        let took = max(0, date.timeIntervalSince(last) * 1000)
        last = date
        if turning.moves { turning.step(took, pace) }
        if shown < 1 { shown = min(1, shown + took / Double(pace.fades)) }
    }

    var moves: Bool { turning.moves || shown < 1 }

    func title(back: Bool) -> String? { nil }

    func step(back: Bool) {}
}
