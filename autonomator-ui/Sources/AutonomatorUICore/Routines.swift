import Foundation
import OpenAPIRuntime

public typealias HookView = Components.Schemas.HookView
public typealias StreamView = Components.Schemas.StreamView
public typealias DependencyRow = Components.Schemas.DependencyRow

extension HookView {
    public var destination: Destination { .automation(name) }
}

extension Components.Schemas.RunStatusEntry {
    public var destination: Destination { .automation(name) }
}

extension DependencyRow {
    public var identity: String { called + "\u{0}" + name }
}

extension [DependencyRow] {
    public var permissions: [PermissionView] { compactMap(\.permission) }
    public var blocking: [PermissionView] { permissions.filter(\.blocks) }
    public var trustedToo: [DependencyRow] { filter { $0.trustedToo == true } }
    public var notSignedIn: [Components.Schemas.SignInView] { compactMap(\.signIn).filter { !$0.signedIn } }
}

extension Components.Schemas.Event {
    public var dataText: String {
        guard let data,
            let encoded = try? JSONEncoder().encode(data),
            let object = try? JSONSerialization.jsonObject(with: encoded),
            let pretty = try? JSONSerialization.data(
                withJSONObject: object, options: [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes])
        else { return "" }
        let text = String(decoding: pretty, as: UTF8.self)
        return text == "{\n\n}" || text == "{}" ? "" : text
    }
}

extension CLI {
    public func streams() -> Result<[StreamView], Failure> {
        call([StreamView].self, ["streams", "list"])
    }

    public func stream(_ name: String) -> Result<StreamView, Failure> {
        call(StreamView.self, ["streams", "show", name])
    }
}
