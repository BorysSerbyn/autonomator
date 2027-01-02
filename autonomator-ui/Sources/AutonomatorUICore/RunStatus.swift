import Foundation

public typealias RunStatus = Components.Schemas.RunStatus
public typealias StatusNode = Components.Schemas.RunStatusNode
public typealias RunStatusReason = Components.Schemas.RunStatusReason
public typealias ClickOutput = Components.Schemas.ClickOutput

extension RunStatus {
    public static let supportedSchemaVersion = 5
    public static let missed = RunStatus(nodes: [], schemaVersion: supportedSchemaVersion)

    public static func decode(_ data: Data) throws -> RunStatus {
        try CoreJSON.decoder().decode(RunStatus.self, from: data)
    }

    public static func read(_ line: Data) -> RunStatus? {
        guard let status = try? decode(line), status.schemaVersion == supportedSchemaVersion,
            !status.nodes.isEmpty || status.graph?.mainLoop != nil
        else { return nil }
        return status
    }

    public var head: StatusNode? { nodes.first }

    public var remotes: [String] {
        (head?.below ?? []).filter { $0.hasPrefix("remote:") }.map { String($0.dropFirst("remote:".count)) }
    }
    public var reaching: [RunStatusReason] { (head?.problems ?? []) + (head?.problemsBelow ?? []) }

    public func node(_ key: String) -> StatusNode? { nodes.first { $0.key == key } }

    public func summary(of key: String) -> String? { node(key)?.summary }

    public enum Light: Equatable, Sendable {
        case green, yellow, red, grey

        public init(health: String?) {
            switch health {
            case "ok": self = .green
            case "attention": self = .yellow
            case "error": self = .red
            default: self = .grey
            }
        }
    }

    public static func pulsing(for status: RunStatus?, now: Date = Date()) -> Bool {
        guard let status, responding(status, now: now) else { return false }
        return status.head?.status.idling == false
    }

    public static func responding(_ status: RunStatus?, now: Date = Date()) -> Bool {
        guard let status, let validUntil = status.validUntil else { return false }
        return now <= validUntil
    }

    public static func says(_ status: RunStatus?, now: Date = Date()) -> [String] {
        guard let status, responding(status, now: now) else { return ["Not responding"] }
        return status.reaching.isEmpty ? [status.head?.summary ?? ""] : status.reaching.map(\.text)
    }

    public static func light(for status: RunStatus?, now: Date = Date()) -> Light {
        guard let status, responding(status, now: now) else { return .red }
        return Light(health: status.head?.status.health.rawValue)
    }
}

public enum Target: Equatable, Sendable {
    case url(URL)
    case show(Destination, run: String? = nil, gaps: Bool = false, review: Bool = false, remotes: Bool = false)

    public init(
        action: String, url: String?, routine: String?, run: String?, gaps: Bool?, review: Bool?, stream: String?,
        page: String?
    ) {
        switch action {
        case "open-url":
            self = url.flatMap(URL.init(string:)).map(Target.url) ?? .show(.automations)
        case "show-run":
            guard let routine, !routine.isEmpty else {
                self = .show(.automations)
                return
            }
            self = .show(
                .automation(routine), run: run?.isEmpty == false ? run : nil, gaps: gaps == true, review: review == true)
        case "show-stream":
            self = stream.map { .show(.stream($0)) } ?? .show(.automations)
        case "show-updates": self = .show(.updates)
        case "show-setup": self = .show(.setup)
        case "show-notifications": self = .show(.notifications)
        case "show-remotes": self = .show(.settings, remotes: true)
        case "show-page": self = page.map { .show(.page($0)) } ?? .show(.automations)
        default: self = .show(.automations)
        }
    }
}

extension Components.Schemas.RunStatusTarget {
    public var opens: Target {
        Target(
            action: action.rawValue, url: url, routine: routine, run: run, gaps: gaps, review: review, stream: stream,
            page: page)
    }
}

extension RunStatusReason {
    public var target: Target {
        Target(
            action: action.rawValue, url: url, routine: routine, run: run, gaps: gaps, review: review, stream: stream,
            page: page)
    }

    public var dot: RunStatus.Light { RunStatus.Light(health: health.rawValue) }
}

extension ClickOutput {
    public var target: Target {
        Target(
            action: action.rawValue, url: url, routine: routine, run: run, gaps: gaps, review: review, stream: stream,
            page: page)
    }
}
