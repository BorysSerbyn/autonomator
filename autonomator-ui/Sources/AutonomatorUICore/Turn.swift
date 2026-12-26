import Foundation

public typealias Reading = @MainActor () async -> @MainActor () -> Void

@MainActor
public final class Turn {
    public static let patience = Duration.milliseconds(250)
    public static let pause: @MainActor () async -> Void = { try? await Task.sleep(for: patience) }

    private enum Drawn { case before, reading, whole }

    private let wait: @MainActor () async -> Void
    private var draw: (Bool) -> Void
    private var needs = 0
    private var asides = 0
    private var begun = false
    private var late = false
    private var drawn = Drawn.before
    private var standing = false
    private var held: [() -> Void] = []

    public init(wait: @escaping @MainActor () async -> Void = Turn.pause, draw: @escaping (Bool) -> Void) {
        self.wait = wait
        self.draw = draw
    }

    public static var unseen: Turn { Turn { _ in } }

    public func need(_ read: @escaping @MainActor () async -> Void) {
        needs += 1
        Task {
            await read()
            needs -= 1
            step()
        }
    }

    public func aside(_ read: @escaping Reading) {
        asides += 1
        Task {
            let apply = await read()
            let answered = {
                apply()
                self.asides -= 1
                self.step()
            }
            if drawn == .whole && standing { held.append(answered) } else { answered() }
        }
    }

    public func begin() {
        begun = true
        step()
        guard drawn == .before else { return }
        Task {
            await wait()
            late = true
            step()
        }
    }

    public func abandon() { draw = { _ in } }

    private func step() {
        guard begun, !standing, drawn != .whole else { return }
        if needs == 0, asides == 0 || late {
            drawn = .whole
            draw(true)
            if asides > 0 { stand() }
        } else if late, drawn == .before {
            drawn = .reading
            draw(false)
            stand()
        }
    }

    private func stand() {
        standing = true
        Task {
            await wait()
            standing = false
            let answers = held
            held = []
            for answer in answers { answer() }
            step()
        }
    }
}

@MainActor
public func patiently(late: @escaping () -> Void, _ read: @escaping Reading) async {
    await withCheckedContinuation { done in
        let answer = Answer()
        let turn = Turn { whole in
            guard whole else { return late() }
            answer.apply()
            done.resume()
        }
        turn.need { answer.apply = await read() }
        turn.begin()
    }
}

@MainActor
private final class Answer {
    var apply: @MainActor () -> Void = {}
}

@MainActor
public final class Newest<Answer: Sendable> {
    private var asked: Task<Answer, Never>?

    public init() {}

    public func read(_ work: @escaping @MainActor () async -> Answer) async -> Answer {
        var waited = Task { await work() }
        asked = waited
        var answer = await waited.value
        while let asked, asked != waited {
            waited = asked
            answer = await waited.value
        }
        return answer
    }
}
