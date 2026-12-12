import Foundation
import OpenAPIRuntime

public typealias Action = Components.Schemas.Action

public protocol Actionable: RemoteRow {
    var actions: Components.Schemas.Actions? { get }
}

extension Actionable {
    public func action(_ name: String) -> Action? { actions?.first { $0.name.rawValue == name } }
    public func can(_ name: String) -> Bool { action(name) != nil }
    public func offers(tab: String) -> Bool { !["Memories", "Settings"].contains(tab) || can("edit") }
}

extension CLI {
    public static let notOffered = Failure(message: "It can't be done now.")

    public func take<T: Decodable>(
        _ type: T.Type, _ action: Action?, _ arguments: [String] = [], timeout: TimeInterval? = nil
    ) -> Result<T, Failure> {
        guard let action else { return .failure(Self.notOffered) }
        return call(type, action.command + arguments, timeout: timeout)
    }

    public func take(_ action: Action?, _ arguments: [String] = [], timeout: TimeInterval? = nil) -> Failure? {
        take(OpenAPIObjectContainer.self, action, arguments, timeout: timeout).failureMessage.map(Failure.init)
    }

    public func signIn(_ action: Action?) -> Failure? {
        guard let action else { return Self.notOffered }
        return perform(action.command + ["--browser"], timeout: .infinity)
    }
}
