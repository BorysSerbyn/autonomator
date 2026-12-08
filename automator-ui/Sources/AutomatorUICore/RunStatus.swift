import Foundation

/// The core's run status (`status --json`, contracts/run-status.schema.json),
/// generated from the Go core's types. automator-ui follows it through the
/// CLI (StatusStream), never the file.
public typealias RunStatus = Components.Schemas.RunStatus

extension RunStatus {
    public static let supportedSchemaVersion = 2

    public static func decode(_ data: Data) throws -> RunStatus {
        try CoreJSON.decoder().decode(RunStatus.self, from: data)
    }

    /// What the menu bar dot shows.
    public enum Light: Equatable, Sendable { case green, yellow, red, grey }

    /// Whether the dot pulses: the core says a routine is running, and its status
    /// is still valid (an expired status shows red, not activity).
    public static func pulsing(for status: RunStatus?, now: Date = Date()) -> Bool {
        guard let status, responding(status, now: now) else { return false }
        return status.busy
    }

    /// Whether the core is responding: its status is readable and not past
    /// `validUntil`. automator-ui's only judgement; everything else it shows
    /// is the core's (health, reasons).
    public static func responding(_ status: RunStatus?, now: Date = Date()) -> Bool {
        guard let status, let validUntil = status.validUntil else { return false }
        return now <= validUntil
    }

    /// The dot shows the core's verdict as is. The only thing automator-ui
    /// judges is whether the core is responding: no readable status, or one
    /// past its `validUntil`, is red.
    public static func light(for status: RunStatus?, now: Date = Date()) -> Light {
        guard let status, responding(status, now: now) else { return .red }
        switch status.health {
        case .ok: return .green
        case .attention: return .yellow
        case .error: return .red
        case .none: return .grey
        }
    }
}

/// One reason the dot is red, in the core's words.
public typealias RunStatusReason = Components.Schemas.RunStatusReason

extension RunStatusReason {
    /// What choosing a reason opens.
    public enum Target: Equatable, Sendable {
        /// Notifications: those waiting for me among them
        /// ("Needs acknowledgement").
        case notifications
        /// The Setup window: setup's steps still to do, among them turning
        /// on what isn't trusted, one after another.
        case setup
        /// A watcher's window: what's wrong is the watcher's, for every hook on it.
        case watcher(String)
        /// A hook's window, on its run if it names one.
        case hook(String, run: String?)
        /// A routine's window, on its run if it names one (a run that
        /// failed); with none, nothing ran (it isn't trusted, say).
        case routine(String, run: String?)
        /// A routine's or hook's window, on resolving its missed
        /// occurrences (they make it yellow).
        case gaps(String, hook: Bool)
        case remotes
    }

    /// What choosing it opens, from what it's about (nil: nothing).
    public var target: Target? {
        if acknowledge == true { return .notifications }
        if setup == true { return .setup }
        if let watcher, !watcher.isEmpty { return .watcher(watcher) }
        guard let routine, !routine.isEmpty else { return remote?.isEmpty == false ? .remotes : nil }
        if gaps == true { return .gaps(routine, hook: hook == true) }
        let run = run?.isEmpty == false ? run : nil
        return hook == true ? .hook(routine, run: run) : .routine(routine, run: run)
    }

    /// Whether it's about a run that failed (needs a sign-in, was skipped
    /// or missed): the menu marks it with a red dot.
    public var isFailed: Bool { failed == true }

    /// The dot before it in the menu: red for a failed run, yellow for
    /// notifications needing acknowledgement and for missed occurrences
    /// (what makes the status attention, yellow); none for the others.
    public var dot: RunStatus.Light? {
        if isFailed { return .red }
        if acknowledge == true || gaps == true { return .yellow }
        return nil
    }
}
