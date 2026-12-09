import Foundation
import Testing

@testable import AutonomatorUICore

@Test func openingFromOutsideShowsItInItsSection() {
    var nav = NavigationState(section: .settings)
    nav.show(.routine("standup"))
    #expect(nav.section == .routines && nav.path == [.routine("standup")])
    #expect(nav.shown == .routine("standup") && nav.canGoBack)

    nav.show(.watcher("cal"))
    #expect(nav.section == .hooks && nav.path == [.watcher("cal")])
    nav.show(.hook("open-meet"))
    #expect(nav.section == .hooks && nav.path == [.hook("open-meet")])

    for section in SidebarSection.allCases {
        nav.show(section.root)
        #expect(nav.section == section && nav.path.isEmpty)
    }
}

@Test func aWindowOpenedOnSomethingGoesBackToItsSection() {
    var nav = NavigationState(showing: .watcher("cal"))
    #expect(nav.section == .hooks && nav.shown == .watcher("cal") && nav.backTitle == "Hooks")
    nav.back()
    #expect(nav.shown == .hooks && !nav.canGoBack && nav.forwardTitle == "cal")
    #expect(!NavigationState(showing: .settings).canGoBack)
}

@Test func backAndForwardGoThroughWhereItsBeen() {
    var nav = NavigationState()
    nav.push(.routine("standup"))
    nav.select(.hooks)
    nav.push(.hook("open-meet"))
    nav.push(.watcher("cal"))
    #expect(nav.backTitle == "open-meet" && nav.forwardTitle == nil)

    var titles: [String] = []
    while let back = nav.backTitle {
        titles.append(back)
        nav.back()
    }
    #expect(titles == ["open-meet", "Hooks", "standup", "Routines"])
    #expect(nav.shown == .routines && !nav.canGoBack)

    nav.forward()
    nav.forward()
    #expect(nav.section == .hooks && nav.shown == .hooks && nav.forwardTitle == "open-meet")
    nav.select(.settings)
    #expect(!nav.canGoForward && nav.backTitle == "Hooks")
    nav.forward()
    #expect(nav.shown == .settings)
}

@Test func goingWhereItIsAddsNothing() {
    var nav = NavigationState()
    nav.show(.routine("standup"))
    nav.show(.routine("standup"))
    nav.push(.routine("standup"))
    #expect(nav.history.count == 2)
    nav.select(.routines)
    nav.select(.routines)
    #expect(nav.history.count == 3)
}

@Test func theHistoryIsLimited() {
    var nav = NavigationState()
    for i in 0..<100 { nav.push(.routine("r\(i)")) }
    #expect(nav.history.count == NavigationState.historyLimit && nav.shown == .routine("r99"))
}

@Test func backGoesToWhatItWasOpenedFrom() {
    var nav = NavigationState()
    nav.show(.routine("standup"))
    #expect(nav.backTitle == "Routines")
    nav.push(.routine("digest"))
    #expect(nav.backTitle == "standup")
    nav.back()
    nav.back()
    #expect(nav.section == .routines && nav.shown == .routines)
    nav.back()
    #expect(nav.shown == .routines && nav.backTitle == nil)
}

@Test func openingFromInsideStaysInTheSection() {
    var nav = NavigationState(section: .setup)
    nav.push(.routine("standup"))
    #expect(nav.section == .setup && nav.path == [.routine("standup")])

    nav.show(.hook("open-meet"))
    nav.push(.watcher("cal"))
    nav.push(.hook("other"))
    #expect(nav.path == [.hook("open-meet"), .watcher("cal"), .hook("other")])
    nav.push(.watcher("cal"))
    #expect(nav.path == [.hook("open-meet"), .watcher("cal")])
    nav.push(.hook("open-meet"))
    #expect(nav.path == [.hook("open-meet")])

    nav.push(.settings)
    #expect(nav.section == .settings && nav.path.isEmpty)
}

@Test func choosingASectionShowsItsOwnScreen() {
    var nav = NavigationState()
    nav.show(.routine("standup"))
    nav.select(.notifications)
    #expect(nav.section == .notifications && nav.path.isEmpty && nav.open == [.notifications])
}

@Test func whatsDeletedCloses() {
    var nav = NavigationState()
    nav.show(.hook("open-meet"))
    nav.push(.watcher("cal"))
    nav.removed(.hook("open-meet"))
    #expect(nav.section == .hooks && nav.path.isEmpty)
    nav.removed(.routine("gone"))
    #expect(nav.shown == .hooks)
}

@Test func whatsDeletedLeavesTheHistory() {
    var nav = NavigationState()
    nav.push(.routine("standup"))
    nav.select(.settings)
    nav.show(.routine("standup"))
    nav.push(.routine("digest"))
    nav.back()
    nav.removed(.routine("standup"))
    #expect(nav.history.map(\.shown) == [.routines, .settings, .routines])
    #expect(nav.shown == .routines && nav.backTitle == "Settings" && !nav.canGoForward)
}

@Test func destinationsAreNamedAsTheSidebarAndTheirItems() {
    #expect(
        SidebarSection.allCases.map(\.title) == [
            "Routines", "Hooks", "Notifications", "Setup", "Settings", "Updates",
        ])
    #expect(SidebarSection.groups.flatMap { $0 } == SidebarSection.allCases)
    #expect(Destination.routine("standup").title == "standup")
    #expect(Destination.updates.title == "Updates" && Destination.updates.isRoot)
    #expect(!Destination.watcher("cal").isRoot)
}

@Test func theSidebarCountsWhatWaits() throws {
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion":2,"updatedAt":"2026-11-18T09:30:00Z","health":"error","busy":false,"routines":[],
             "setupLeft":["backend","turn-on"],
             "waiting":[{"id":"a","title":"Hi"}]}
            """.utf8))
    #expect(SidebarSection.notifications.badge(for: status) == "1")
    #expect(SidebarSection.notifications.menuTitle(for: status) == "Notifications (1)")
    #expect(SidebarSection.notifications.menuTitle(for: nil) == "Notifications")
    #expect(SidebarSection.settings.menuTitle(for: status) == "Settings")
    #expect(SidebarSection.setup.badge(for: status) == "2 to do")
    #expect(SidebarSection.routines.badge(for: status) == nil)
    #expect(SidebarSection.setup.badge(for: nil) == nil)
}
