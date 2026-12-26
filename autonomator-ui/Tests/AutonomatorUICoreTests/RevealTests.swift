import Testing

@testable import AutonomatorUICore

@MainActor
private final class Visited {
    private var due: [() -> Void] = []
    private(set) var seen: [String] = []
    private(set) lazy var reveal = Reveal(later: { self.due.append($0) })
    private var said = "reading"

    func visit(_ load: () -> Void) {
        reveal.visit(draw: { self.seen.append($0 ? self.said : "spinner") }, load: load)
    }

    func patience() {
        let passed = due
        due = []
        for act in passed { act() }
    }

    func aside(_ come: @escaping () -> Void) {
        reveal.hold {
            self.said = "read"
            if self.seen.last == "reading" { self.seen.append(self.said) }
            come()
        }
    }
}

@MainActor
@Test func aPageIsDrawnOnceWhenAllItsAnswersAreIn() {
    let page = Visited()
    var (met, come) = ({}, {})
    page.visit { (met, come) = (page.reveal.need(), page.reveal.expect()) }
    met()
    #expect(page.seen.isEmpty)
    page.aside(come)
    page.patience()
    #expect(page.seen == ["read"])
}

@MainActor
@Test func aSlowPageIsASpinnerUntilItIsWholeAndNeverForAMoment() {
    let page = Visited()
    var met = {}
    page.visit { met = page.reveal.need() }
    page.patience()
    met()
    #expect(page.seen == ["spinner"])
    page.patience()
    #expect(page.seen == ["spinner", "reading"])
}

@MainActor
@Test func whatIsSlowerThanItsPageSaysItsBeingRead() {
    let page = Visited()
    var (met, come) = ({}, {})
    page.visit { (met, come) = (page.reveal.need(), page.reveal.expect()) }
    met()
    page.patience()
    page.aside(come)
    #expect(page.seen == ["reading"])
    page.patience()
    #expect(page.seen == ["reading", "read"])
}

@MainActor
@Test func aPageLeftBeforeItIsWholeNeverShows() {
    let page = Visited()
    var met = {}
    page.visit { met = page.reveal.need() }
    page.reveal.leave()
    met()
    page.patience()
    #expect(page.seen.isEmpty)
}

@MainActor
@Test func whatOpensOverAPageWaitsForIt() {
    let page = Visited()
    var (met, opened) = ({}, false)
    page.visit {
        met = page.reveal.need()
        page.reveal.then { opened = page.seen == ["reading"] }
    }
    #expect(!opened)
    met()
    #expect(opened)
}
