import AutonomatorUICore
import Foundation

@MainActor
final class MainLoopModel: ObservableObject {
    @Published private(set) var drawing: MainLoop?
    @Published private(set) var turning = MainLoopTurning()
    @Published private(set) var shown = 1.0
    @Published var appStatus: RunStatus?
    private var questions = FollowedQuestions()
    private var tells: (Data) -> Void = { _ in }
    private var room = CGSize.zero
    private var last = Date()
    var still = false

    func watched(_ tells: @escaping (Data) -> Void) {
        self.tells = tells
        questions.startsAgain()
        ask()
    }

    func resized(to room: CGSize) {
        self.room = room
        ask()
    }

    private func ask() { tell(questions.asks(FollowedAsked(), in: room)) }

    private func tell(_ question: FollowedAsked?) {
        if let question, let line = try? JSONEncoder().encode(question) { tells(line) }
    }

    func hears(_ drawing: MainLoop?) {
        self.drawing = drawing
        if let drawing { tell(questions.hears(answerTo: drawing.asked).tells) }
    }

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
}
