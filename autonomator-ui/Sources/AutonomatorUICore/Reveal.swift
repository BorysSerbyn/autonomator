import Foundation

@MainActor
public final class Reveal {
    public typealias Later = @MainActor (@escaping @MainActor () -> Void) -> Void

    public static let patience = Duration.milliseconds(250)
    public static let afterPatience: Later = { act in
        Task {
            try? await Task.sleep(for: patience)
            act()
        }
    }

    private enum Stage { case away, waiting, reading, whole }

    private let later: Later
    private var draw: (Bool) -> Void = { _ in }
    private var visit = 0
    private var stage = Stage.away
    private var needs = 0
    private var asides = 0
    private var standing = false
    private var held: [() -> Void] = []
    private var next: [() -> Void] = []

    public init(later: @escaping Later = Reveal.afterPatience) { self.later = later }

    public func visit(draw: @escaping (Bool) -> Void, load: () -> Void) {
        leave()
        (self.draw, needs, asides) = (draw, 0, 0)
        load()
        stage = .waiting
        later(inThisVisit { self.step(late: true) })
        step()
    }

    public func leave() {
        visit += 1
        (stage, next) = (.away, [])
        release()
    }

    public func then(_ act: @escaping () -> Void) {
        next.append(act)
        settle()
    }

    public func hold(_ apply: @escaping () -> Void) {
        if stage == .whole && standing { held.append(apply) } else { apply() }
    }

    public func need() -> @MainActor () -> Void { awaited(\.needs) }

    public func expect() -> @MainActor () -> Void { awaited(\.asides) }

    private func awaited(_ count: ReferenceWritableKeyPath<Reveal, Int>) -> @MainActor () -> Void {
        self[keyPath: count] += 1
        var here = false
        return inThisVisit {
            guard !here else { return }
            here = true
            self[keyPath: count] -= 1
            self.step()
        }
    }

    public func need(_ read: @escaping @MainActor () async -> Void) {
        let met = need()
        Task {
            await read()
            met()
        }
    }

    public func aside<Answer: Sendable>(
        _ read: @escaping @MainActor () async -> Answer, then apply: @escaping (Answer) -> Void
    ) {
        let come = expect()
        Task {
            let answer = await read()
            hold {
                apply(answer)
                come()
            }
        }
    }

    private func step(late: Bool = false) {
        if !standing, stage == .waiting || stage == .reading {
            if needs == 0, asides == 0 || late || stage == .reading {
                show(.whole)
            } else if late {
                show(.reading)
            }
        }
        settle()
    }

    private func show(_ stage: Stage) {
        self.stage = stage
        draw(stage == .whole)
        guard stage == .reading || asides > 0 else { return }
        standing = true
        later(
            inThisVisit {
                self.release()
                self.step()
            })
    }

    private func release() {
        let applies = held
        (standing, held) = (false, [])
        for apply in applies { apply() }
    }

    private func settle() {
        guard stage == .whole, needs == 0 else { return }
        let acts = next
        next = []
        for act in acts { act() }
    }

    private func inThisVisit(_ act: @escaping () -> Void) -> @MainActor () -> Void {
        let visit = visit
        return { if visit == self.visit { act() } }
    }
}

@MainActor
public func patiently<Answer: Sendable>(
    read: @escaping @MainActor () async -> Answer, late: @escaping () -> Void, then apply: @escaping (Answer) -> Void
) async {
    await withCheckedContinuation { done in
        let reveal = Reveal()
        var answer: Answer?
        reveal.visit(
            draw: { whole in
                guard whole else { return late() }
                if let answer { apply(answer) }
                done.resume()
            },
            load: {
                let met = reveal.need()
                Task {
                    answer = await read()
                    met()
                }
            })
    }
}
