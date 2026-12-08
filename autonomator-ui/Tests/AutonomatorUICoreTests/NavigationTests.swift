import Foundation
import Testing

@testable import AutonomatorUICore

// Opened from outside the window (the menu, a notification, opening the
// app): the section it belongs to, with only it opened there.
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

// A window opened on something (the menu, a notification) has Back to its
// section's own screen, and nothing before it; opened on a section's own
// screen, nothing to go back to.
@Test func aWindowOpenedOnSomethingGoesBackToItsSection() {
    var nav = NavigationState(showing: .watcher("cal"))
    #expect(nav.section == .hooks && nav.shown == .watcher("cal") && nav.backTitle == "Hooks")
    nav.back()
    #expect(nav.shown == .hooks && !nav.canGoBack && nav.forwardTitle == "cal")
    #expect(!NavigationState(showing: .settings).canGoBack)
}

// Back goes through everywhere the window has been, across sections, and
// Forward returns; a move after going back drops what was ahead.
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
    nav.forward()  // nothing ahead
    #expect(nav.shown == .settings)
}

// Showing what already shows, or choosing the section shown, adds nothing
// to go back through.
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

// It keeps the last places it's been, not all of them.
@Test func theHistoryIsLimited() {
    var nav = NavigationState()
    for i in 0..<100 { nav.push(.routine("r\(i)")) }
    #expect(nav.history.count == NavigationState.historyLimit && nav.shown == .routine("r99"))
}

// Back from what was opened from a list is the list.
@Test func backGoesToWhatItWasOpenedFrom() {
    var nav = NavigationState()
    nav.show(.routine("standup"))
    #expect(nav.backTitle == "Routines")
    nav.push(.routine("digest"))
    #expect(nav.backTitle == "standup")
    nav.back()
    nav.back()
    #expect(nav.section == .routines && nav.shown == .routines)
    nav.back()  // nothing to go back to
    #expect(nav.shown == .routines && nav.backTitle == nil)
}

// Opened from inside the window: on top of what shows, in the same
// section; one already open is gone back to, so a hook and its watcher
// opening each other don't pile up.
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

    // A section's own screen (Settings, say) switches to it.
    nav.push(.settings)
    #expect(nav.section == .settings && nav.path.isEmpty)
}

@Test func choosingASectionShowsItsOwnScreen() {
    var nav = NavigationState()
    nav.show(.routine("standup"))
    nav.select(.notifications)
    #expect(nav.section == .notifications && nav.path.isEmpty && nav.open == [.notifications])
}

// Deleted: it closes, and what was opened from it.
@Test func whatsDeletedCloses() {
    var nav = NavigationState()
    nav.show(.hook("open-meet"))
    nav.push(.watcher("cal"))
    nav.removed(.hook("open-meet"))
    #expect(nav.section == .hooks && nav.path.isEmpty)
    nav.removed(.routine("gone"))  // not open: nothing changes
    #expect(nav.shown == .hooks)
}

// Deleted, it's gone from where the window has been too: Back doesn't
// return to it, and a place it leaves the same as the one before is one.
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

// The sidebar says how many notifications wait and how many setup steps are left.
@Test func theSidebarCountsWhatWaits() throws {
    let status = try RunStatus.decode(
        Data(
            """
            {"schemaVersion":2,"updatedAt":"2026-11-18T09:30:00Z","health":"error","busy":false,"routines":[],
             "setupLeft":["backend","turn-on"],
             "waiting":[{"id":"a","title":"Hi"}]}
            """.utf8))
    #expect(SidebarSection.notifications.badge(for: status) == "1")
    // The menu's Notifications says it too; with none waiting, just its name.
    #expect(SidebarSection.notifications.menuTitle(for: status) == "Notifications (1)")
    #expect(SidebarSection.notifications.menuTitle(for: nil) == "Notifications")
    #expect(SidebarSection.settings.menuTitle(for: status) == "Settings")
    #expect(SidebarSection.setup.badge(for: status) == "2 to do")
    #expect(SidebarSection.routines.badge(for: status) == nil)
    #expect(SidebarSection.setup.badge(for: nil) == nil)
}
