import Foundation

public enum SidebarSection: String, CaseIterable, Hashable, Sendable {
    case automations, notifications, setup, settings, updates

    public var title: String {
        switch self {
        case .automations: "Automations"
        case .notifications: "Notifications"
        case .setup: "Setup"
        case .settings: "Settings"
        case .updates: "Updates"
        }
    }

    public var root: Destination {
        switch self {
        case .automations: .automations
        case .notifications: .notifications
        case .setup: .setup
        case .settings: .settings
        case .updates: .updates
        }
    }

    public static let groups: [[SidebarSection]] = [
        [.automations, .notifications], [.setup, .settings, .updates],
    ]

    public func badge(for status: RunStatus?) -> String? {
        switch self {
        case .notifications:
            let n = status?.pendingAcknowledgements ?? 0
            return n > 0 ? "\(n)" : nil
        case .setup:
            let n = status?.setup ?? 0
            return n > 0 ? "\(n) to do" : nil
        default: return nil
        }
    }

    public func menuTitle(for status: RunStatus?) -> String {
        guard self == .notifications, let waiting = badge(for: status) else { return title }
        return "\(title) (\(waiting))"
    }
}

public enum Destination: Hashable, Sendable {
    case automations, notifications, setup, settings, updates
    case templateUpdates, graph
    case automation(String)
    case stream(String)

    public var home: SidebarSection {
        switch self {
        case .automations, .automation, .stream, .graph: .automations
        case .notifications: .notifications
        case .setup: .setup
        case .settings: .settings
        case .updates, .templateUpdates: .updates
        }
    }

    public var isRoot: Bool { home.root == self }

    public var title: String {
        switch self {
        case .automation(let name), .stream(let name): name
        case .templateUpdates: "Template Updates"
        case .graph: "Graph"
        default: home.title
        }
    }
}

public struct Place: Equatable, Sendable {
    public var section: SidebarSection
    public var path: [Destination]

    public init(section: SidebarSection, path: [Destination] = []) {
        self.section = section
        self.path = path
    }

    public var shown: Destination { path.last ?? section.root }

    func without(_ destination: Destination) -> Place {
        guard let i = path.firstIndex(of: destination) else { return self }
        return Place(section: section, path: Array(path[..<i]))
    }
}

public struct NavigationState: Equatable, Sendable {
    public private(set) var history: [Place]
    public private(set) var at: Int

    public static let historyLimit = 50

    public init(section: SidebarSection = .automations, path: [Destination] = []) {
        history = [Place(section: section, path: path)]
        at = 0
    }

    public init(showing destination: Destination) {
        self.init(section: destination.home)
        show(destination)
    }

    public var place: Place { history[at] }
    public var section: SidebarSection { place.section }
    public var path: [Destination] { place.path }

    public var shown: Destination { place.shown }

    public var open: [Destination] { [section.root] + path }

    public var canGoBack: Bool { at > 0 }
    public var canGoForward: Bool { at < history.count - 1 }

    public var backTitle: String? { canGoBack ? history[at - 1].shown.title : nil }

    public var forwardTitle: String? { canGoForward ? history[at + 1].shown.title : nil }

    public mutating func show(_ destination: Destination) {
        let place = Place(section: destination.home, path: destination.isRoot ? [] : [destination])
        guard place != self.place else { return }
        if !destination.isRoot { go(to: Place(section: destination.home)) }
        go(to: place)
    }

    public mutating func push(_ destination: Destination) {
        if destination.isRoot {
            select(destination.home)
        } else if let i = path.firstIndex(of: destination) {
            go(to: Place(section: section, path: Array(path[...i])))
        } else {
            go(to: Place(section: section, path: path + [destination]))
        }
    }

    public mutating func select(_ section: SidebarSection) {
        go(to: Place(section: section))
    }

    public mutating func back() {
        if canGoBack { at -= 1 }
    }

    public mutating func forward() {
        if canGoForward { at += 1 }
    }

    public mutating func removed(_ destination: Destination) {
        var kept: [Place] = []
        var keptAt = 0
        for (i, place) in history.enumerated() {
            let place = place.without(destination)
            if kept.last != place { kept.append(place) }
            if i == at { keptAt = kept.count - 1 }
        }
        history = kept
        at = keptAt
    }

    private mutating func go(to place: Place) {
        guard place != self.place else { return }
        history = Array(history[...at].suffix(Self.historyLimit - 1)) + [place]
        at = history.count - 1
    }
}
