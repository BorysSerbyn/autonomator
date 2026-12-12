import Combine
import Foundation

public typealias Gap = Components.Schemas.RunStatusGap
public typealias CatchingUp = Components.Schemas.RunStatusCatchingUp
public typealias CatchUpOutput = Components.Schemas.CatchUpOutput

extension Gap: Identifiable {
    public var id: String { occurrence }
}

@MainActor
public final class Resolve: ObservableObject {
    public enum Dialog: Identifiable, Sendable {
        case choose, catchUp, dismiss
        public var id: Self { self }
    }

    public let name: String
    let cli: CLI
    public var view: () -> HookView? = { nil }
    @Published public var dialog: Dialog?
    @Published public private(set) var gaps: [Gap]?
    @Published public private(set) var left = 0
    @Published public private(set) var working = false
    @Published public private(set) var error: String?
    public var resolved: () -> Void = {}

    public init(name: String, cli: CLI) {
        self.name = name
        self.cli = cli
    }

    public func start() { Task { await show(.choose) } }

    public func show(_ dialog: Dialog) async {
        self.dialog = dialog
        gaps = nil
        left = 0
        error = nil
        guard dialog != .choose else { return }
        let catchUp = view()?.action("catch-up")
        let result = await cli.background { [name] cli in
            dialog == .catchUp
                ? cli.take(CatchUpOutput.self, catchUp, ["--dry-run"]).map { ($0.gaps, $0.left) }
                : cli.routine(name).map { ($0.gapList ?? [], 0) }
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
        let view = view()
        let failure = await cli.background { cli in
            dialog == .catchUp
                ? cli.take(CatchUpOutput.self, view?.action("catch-up")).failureMessage
                : cli.take(Components.Schemas.DismissOutput.self, view?.action("dismiss"), ["--all"]).failureMessage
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

extension HookView {
    public var eachRunName: String? { eachRun?.rawValue }
}
