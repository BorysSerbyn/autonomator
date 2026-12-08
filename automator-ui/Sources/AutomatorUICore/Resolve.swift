import Combine
import Foundation

public typealias Gap = Components.Schemas.RunStatusGap
public typealias CatchingUp = Components.Schemas.RunStatusCatchingUp
public typealias CatchUpOutput = Components.Schemas.CatchUpOutput

extension Gap: Identifiable {
    public var id: String { occurrence }
}

extension CLI {
    public func gaps(_ name: String, kind: TurnOn.Kind) -> Result<[Gap], Failure> {
        kind == .hook ? hook(name).map { $0.gapList ?? [] } : routine(name).map { $0.gapList ?? [] }
    }

    public func catchUp(_ name: String, kind: TurnOn.Kind, dryRun: Bool) -> Result<CatchUpOutput, Failure> {
        call(
            CatchUpOutput.self,
            [kind == .hook ? "hooks" : "routines", "catch-up", name] + (dryRun ? ["--dry-run"] : []))
    }

    public func dismissAll(_ name: String, kind: TurnOn.Kind) -> Result<Components.Schemas.Dismissed, Failure> {
        call(Components.Schemas.Dismissed.self, [kind == .hook ? "hooks" : "routines", "dismiss", name, "--all"])
    }
}

@MainActor
public final class Resolve: ObservableObject {
    public enum Dialog: Identifiable, Sendable {
        case choose, catchUp, dismiss
        public var id: Self { self }
    }

    public let name: String
    public let kind: TurnOn.Kind
    let cli: CLI
    @Published public var dialog: Dialog?
    @Published public private(set) var gaps: [Gap]?
    @Published public private(set) var left = 0
    @Published public private(set) var working = false
    @Published public private(set) var error: String?
    public var resolved: () -> Void = {}

    public init(name: String, kind: TurnOn.Kind, cli: CLI) {
        self.name = name
        self.kind = kind
        self.cli = cli
    }

    public func start() { Task { await show(.choose) } }

    public func show(_ dialog: Dialog) async {
        self.dialog = dialog
        gaps = nil
        left = 0
        error = nil
        guard dialog != .choose else { return }
        let result = await cli.background { [name, kind] cli in
            dialog == .catchUp
                ? cli.catchUp(name, kind: kind, dryRun: true).map { ($0.gaps, $0.left) }
                : cli.gaps(name, kind: kind).map { ($0, 0) }
        }
        guard self.dialog == dialog else { return }
        switch result {
        case .success(let (gaps, left)):
            self.gaps = gaps
            self.left = left
        case .failure(let failure): error = failure.message
        }
    }

    public func confirm() async {
        guard let dialog, dialog != .choose else { return }
        working = true
        error = nil
        let failure = await cli.background { [name, kind] cli in
            dialog == .catchUp
                ? cli.catchUp(name, kind: kind, dryRun: false).failureMessage
                : cli.dismissAll(name, kind: kind).failureMessage
        }
        working = false
        if let failure {
            error = failure
            return
        }
        self.dialog = nil
        resolved()
    }
}

public enum ResolveWords {
    public static let button = "Resolve Missed Occurrences…"
    public static let catchUp =
        "Runs each one as it would have run when it was due, the oldest 20 at a time, one after another in the background. One that fails stays missed; the rest go on."
    public static let dismiss =
        "Counts them all as done without running them, for good. Their runs stay in Runs as they ended, marked dismissed."

    public static func count(_ n: Int) -> String {
        if n >= 1000 { return "1000+ missed occurrences" }
        return n == 1 ? "1 missed occurrence" : "\(n) missed occurrences"
    }

    public static func why(_ n: Int) -> String { "Yellow: \(count(n)) to catch up or dismiss." }

    public static func progress(_ c: CatchingUp) -> String {
        let taken = c.done + c.failed + c.left
        let failed = c.failed > 0 ? " · \(c.failed) failed" : ""
        return "Caught up \(c.done) of \(taken)\(failed) · \(c.left) to go"
    }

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
