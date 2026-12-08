import Combine
import Foundation

public typealias Gap = Components.Schemas.RunStatusGap
public typealias CatchingUp = Components.Schemas.RunStatusCatchingUp
public typealias CatchUpOutput = Components.Schemas.CatchUpOutput

extension Gap: Identifiable {
    public var id: String { occurrence }
}

extension CLI {
    /// A routine's or hook's gaps, the oldest first (`show`'s gap list).
    public func gaps(_ name: String, kind: TurnOn.Kind) -> Result<[Gap], Failure> {
        kind == .hook ? hook(name).map { $0.gapList ?? [] } : routine(name).map { $0.gapList ?? [] }
    }

    /// Runs a routine's (a hook's) oldest gaps in the background
    /// (`routines catch-up`); with dryRun, only lists what it would take.
    public func catchUp(_ name: String, kind: TurnOn.Kind, dryRun: Bool) -> Result<CatchUpOutput, Failure> {
        call(
            CatchUpOutput.self,
            [kind == .hook ? "hooks" : "routines", "catch-up", name] + (dryRun ? ["--dry-run"] : []))
    }

    /// Counts every gap of a routine (a hook) as done without running it
    /// (`routines dismiss --all`).
    public func dismissAll(_ name: String, kind: TurnOn.Kind) -> Result<Components.Schemas.Dismissed, Failure> {
        call(Components.Schemas.Dismissed.self, [kind == .hook ? "hooks" : "routines", "dismiss", name, "--all"])
    }
}

/// Resolve Missed Occurrences…: one dialog with Catch Up and Dismiss, a
/// short section explaining each, and each one's own step listing what it
/// takes, with its confirm. Nothing can be picked: it's all of them (Catch
/// Up: the oldest the core takes). What's offered is the core's (`catch-up`,
/// `dismiss`); every failure stays in the dialog.
@MainActor
public final class Resolve: ObservableObject {
    public enum Step: Sendable { case choose, catchUp, dismiss }

    public let name: String
    public let kind: TurnOn.Kind
    let cli: CLI
    @Published public var showing = false
    @Published public private(set) var step: Step = .choose
    /// Every gap (`show`'s list), and what Catch Up would take (`catch-up --dry-run`).
    @Published public private(set) var gaps: [Gap]?
    @Published public private(set) var plan: CatchUpOutput?
    @Published public private(set) var loadError: String?
    /// The confirm is waiting for the core, and why it failed.
    @Published public private(set) var working = false
    @Published public private(set) var error: String?
    /// Called once one was confirmed (the window reads it again).
    public var resolved: () -> Void = {}

    public init(name: String, kind: TurnOn.Kind, cli: CLI) {
        self.name = name
        self.kind = kind
        self.cli = cli
    }

    /// Opens it on the choice, its gaps read afresh.
    public func start() {
        step = .choose
        gaps = nil
        plan = nil
        loadError = nil
        error = nil
        showing = true
        Task { await loadGaps() }
    }

    public func loadGaps() async {
        switch await cli.background({ [name, kind] in $0.gaps(name, kind: kind) }) {
        case .success(let list):
            gaps = list
            loadError = nil
        case .failure(let failure): loadError = failure.message
        }
    }

    /// Goes to Catch Up's or Dismiss's step (or back to the choice).
    public func choose(_ next: Step) async {
        step = next
        error = nil
        loadError = nil
        guard next == .catchUp else { return }
        plan = nil
        switch await cli.background({ [name, kind] in $0.catchUp(name, kind: kind, dryRun: true) }) {
        case .success(let plan): self.plan = plan
        case .failure(let failure): loadError = failure.message
        }
    }

    /// The step's confirm: catch up (in the background) or dismiss all. It
    /// closes once the core took it; why it couldn't stays in it.
    public func confirm() async {
        guard step != .choose else { return }
        working = true
        error = nil
        let catchingUp = step == .catchUp
        let failure = await cli.background { [name, kind] cli in
            catchingUp
                ? cli.catchUp(name, kind: kind, dryRun: false).failureMessage
                : cli.dismissAll(name, kind: kind).failureMessage
        }
        working = false
        if let failure {
            error = failure
            return
        }
        showing = false
        resolved()
    }
}

/// Resolving missed occurrences in words, the same in every frontend.
public enum ResolveWords {
    public static let button = "Resolve Missed Occurrences…"
    public static let catchUp =
        "Runs each one as it would have run when it was due, the oldest 20 at a time, in the background, 5 at once. One that fails again stays missed; the rest go on."
    public static let dismiss =
        "Counts them all as done without running them, for good. Their runs stay in Runs as they ended, marked dismissed."

    /// A number of gaps: "1 missed occurrence", "1000+ missed occurrences"
    /// (the core keeps the latest 1000).
    public static func count(_ n: Int) -> String {
        if n >= 1000 { return "1000+ missed occurrences" }
        return n == 1 ? "1 missed occurrence" : "\(n) missed occurrences"
    }

    /// Why it's yellow, beside its Resolve button.
    public static func why(_ n: Int) -> String { "Yellow: \(count(n)) to catch up or dismiss." }

    /// A catch-up under way: "Caught up 1 of 3 · 1 failed again · 1 to go".
    public static func progress(_ c: CatchingUp) -> String {
        let taken = c.done + c.failed + c.left
        let failed = c.failed > 0 ? " · \(c.failed) failed again" : ""
        return "Caught up \(c.done) of \(taken)\(failed) · \(c.left) to go"
    }

    /// How a routine's or hook's runs relate (`each-run`), and what that
    /// means; nil from a core that doesn't say.
    public static func eachRun(_ eachRun: String?, window: String?) -> (words: String, detail: String)? {
        switch eachRun {
        case "stands-alone":
            let span = window.map { $0.isEmpty ? "" : " (for \($0))" } ?? ""
            return (
                "Each run stands on its own",
                "A run that doesn't succeed leaves its occurrence missed until it's caught up or dismissed\(span)."
            )
        case "supersedes-previous":
            return ("Each run replaces the last", "A run that works makes earlier ones that didn't irrelevant.")
        default: return nil
        }
    }
}

extension Components.Schemas.RoutineDetail {
    public var eachRunName: String? { eachRun?.rawValue }
}

extension Components.Schemas.HookDetail {
    public var eachRunName: String? { eachRun?.rawValue }
}
