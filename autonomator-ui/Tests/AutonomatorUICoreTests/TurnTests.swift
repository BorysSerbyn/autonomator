import Testing

@testable import AutonomatorUICore

@MainActor
private final class Later {
    private var waiting: [CheckedContinuation<Void, Never>] = []

    func wait() async { await withCheckedContinuation { waiting.append($0) } }

    func come() async {
        await settle()
        let due = waiting
        waiting = []
        for one in due { one.resume() }
        await settle()
    }
}

@MainActor
private func settle() async { for _ in 0..<50 { await Task.yield() } }

@MainActor
private final class Page {
    let patience = Later()
    let answer = Later()
    let asideAnswer = Later()
    var seen: [String] = []
    var said = "reading"

    func turned(aside: Bool = false) async -> Turn {
        let turn = Turn(wait: patience.wait) { whole in self.seen.append(whole ? self.said : "spinner") }
        turn.need(answer.wait)
        if aside {
            turn.aside {
                await self.asideAnswer.wait()
                return {
                    self.said = "read"
                    if self.seen.last == "reading" { self.seen.append(self.said) }
                }
            }
        }
        turn.begin()
        await settle()
        return turn
    }
}

@MainActor
@Test func aPageIsDrawnOnceWhenAllItsAnswersAreIn() async {
    let page = Page()
    _ = await page.turned(aside: true)
    await page.answer.come()
    #expect(page.seen.isEmpty)
    await page.asideAnswer.come()
    await page.patience.come()
    #expect(page.seen == ["read"])
}

@MainActor
@Test func aSlowPageIsASpinnerUntilItIsWholeAndNeverForAMoment() async {
    let page = Page()
    _ = await page.turned()
    await page.patience.come()
    await page.answer.come()
    #expect(page.seen == ["spinner"])
    await page.patience.come()
    #expect(page.seen == ["spinner", "reading"])
}

@MainActor
@Test func whatIsSlowerThanItsPageSaysItsBeingRead() async {
    let page = Page()
    _ = await page.turned(aside: true)
    await page.answer.come()
    await page.patience.come()
    await page.asideAnswer.come()
    #expect(page.seen == ["reading"])
    await page.patience.come()
    #expect(page.seen == ["reading", "read"])
}

@MainActor
@Test func aPageLeftBeforeItIsWholeNeverShows() async {
    let page = Page()
    let turn = await page.turned()
    turn.abandon()
    await page.patience.come()
    await page.answer.come()
    await page.patience.come()
    #expect(page.seen.isEmpty)
}

@MainActor
@Test func whoeverAsksGetsTheNewestAnswer() async {
    let newest = Newest<Int>()
    let first = Later()
    async let old = newest.read {
        await first.wait()
        return 1
    }
    await settle()
    async let new = newest.read { 2 }
    await settle()
    await first.come()
    #expect(await (old, new) == (2, 2))
}
