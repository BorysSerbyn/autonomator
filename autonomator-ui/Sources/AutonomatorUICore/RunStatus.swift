import Foundation

public typealias RunStatus = Components.Schemas.RunStatus

extension RunStatus {
    public static let supportedSchemaVersion = 2

    public static func decode(_ data: Data) throws -> RunStatus {
        try CoreJSON.decoder().decode(RunStatus.self, from: data)
    }

    public enum Light: Equatable, Sendable { case green, yellow, red, grey }

    public static func pulsing(for status: RunStatus?, now: Date = Date()) -> Bool {
        guard let status, responding(status, now: now) else { return false }
        return status.busy
    }

    public static func responding(_ status: RunStatus?, now: Date = Date()) -> Bool {
        guard let status, let validUntil = status.validUntil else { return false }
        return now <= validUntil
    }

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

public typealias RunStatusReason = Components.Schemas.RunStatusReason

extension RunStatusReason {
    public enum Target: Equatable, Sendable {
        case notifications
        case setup
        case watcher(String)
        case hook(String, run: String?)
        case routine(String, run: String?)
        case gaps(String, hook: Bool)
        case remotes
    }

    public var target: Target? {
        if acknowledge == true { return .notifications }
        if setup == true { return .setup }
        if let watcher, !watcher.isEmpty { return .watcher(watcher) }
        guard let routine, !routine.isEmpty else { return remote?.isEmpty == false ? .remotes : nil }
        if gaps == true { return .gaps(routine, hook: hook == true) }
        let run = run?.isEmpty == false ? run : nil
        return hook == true ? .hook(routine, run: run) : .routine(routine, run: run)
    }

    public var isFailed: Bool { failed == true }

    public var dot: RunStatus.Light? {
        if isFailed { return .red }
        if acknowledge == true || gaps == true { return .yellow }
        return nil
    }
}
