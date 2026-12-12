import Combine
import Foundation

public typealias PermissionDependency = Components.Schemas.PermissionDependency

extension PermissionDependency {
    public var blocking: Bool { state == .missing || state == .not_hyphen_checked }

    public var shown: Bool { state != .unknown && state != .unsupported }

    public var reason: String {
        let parts = by.map { source -> String in
            switch source.kind {
            case .stream: "its stream \(source.name)"
            case .plugin: "the \(source.name) plugin"
            case .program, .hook: "its program"
            }
        }
        return parts.isEmpty ? "" : "for " + parts.joined(separator: " and ")
    }

    public var stateText: String {
        switch state {
        case .granted: "Allowed"
        case .missing: "Not allowed"
        case .not_hyphen_checked: "Not checked yet"
        case .unknown: "Can't be checked"
        case .unsupported: "Not on this computer"
        }
    }
}

extension [PermissionDependency] {
    public var blocking: [PermissionDependency] { filter(\.blocking) }

    public var wontRunText: String? {
        let labels = blocking.map(\.label)
        guard let last = labels.last else { return nil }
        let names = labels.count == 1 ? last : labels.dropLast().joined(separator: ", ") + " and " + last
        return "It won't run until \(names) \(labels.count == 1 ? "is" : "are") allowed."
    }
}

extension Components.Schemas.PermissionRequest {
    public var granted: Bool { state == .granted }

    public func instructions(app: String) -> String? {
        guard !granted else { return nil }
        let place = _where.map { " \($0)" } ?? ""
        let asked = asked ? "Answer the prompt, or switch" : "Switch"
        return "\(asked) on \(app)\(place)."
    }
}

extension CLI {
    public func requestPermission(_ permission: String) -> Result<Components.Schemas.PermissionRequest, Failure> {
        call(Components.Schemas.PermissionRequest.self, ["permissions", "request", permission])
    }
}

@MainActor
public final class PermissionGranter: ObservableObject {
    let cli: CLI
    let app: String
    @Published public private(set) var granting: String?
    @Published public private(set) var notes: [String: String] = [:]
    @Published public private(set) var errors: [String: String] = [:]
    public var openURL: (URL) -> Void = { _ in }
    public var asked: () -> Void = {}
    public var granted: (String) -> Void = { _ in }
    private var waiting: Set<String> = []

    public init(cli: CLI, app: String) {
        self.cli = cli
        self.app = app
    }

    public func grant(_ permission: String) async {
        granting = permission
        errors[permission] = nil
        let result = await cli.background { $0.requestPermission(permission) }
        granting = nil
        switch result {
        case .success(let request):
            notes[permission] = request.instructions(app: app)
            if request.granted {
                waiting.remove(permission)
                granted(permission)
            } else {
                waiting.insert(permission)
            }
            if !request.granted, !request.asked, let address = request.settingsUrl, let url = URL(string: address) {
                openURL(url)
            }
        case .failure(let failure):
            errors[permission] = failure.message
        }
        asked()
    }

    public func saw(_ permissions: [PermissionDependency]) {
        for need in permissions where need.state == .granted && waiting.contains(need.permission) {
            waiting.remove(need.permission)
            notes[need.permission] = nil
            granted(need.permission)
        }
    }
}
