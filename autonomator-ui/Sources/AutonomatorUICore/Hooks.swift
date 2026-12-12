import Foundation
import OpenAPIRuntime

public typealias HookView = Components.Schemas.HookView
public typealias StreamView = Components.Schemas.StreamView

extension Components.Schemas.On {
    public var phrase: String {
        guard let type = _type, !type.isEmpty else { return "any event (from \(stream))" }
        guard let label, !label.isEmpty else { return "a \(type) event (from \(stream))" }
        return "\(label) (from \(stream))"
    }

    public var text: String { "When \(phrase)" }
}

extension Components.Schemas.StreamEvent {
    public var hooksText: String {
        hooks.isEmpty ? "No hook acts on it" : "Heard by \(hooks.joined(separator: ", "))"
    }
}

extension HookView {
    public var appsTrustedToo: [Components.Schemas.AppView] { (apps ?? []).filter { $0.trustedToo == true } }
    public var confirmTitle: String { trusted ? "Turn On" : "Trust and Turn On" }
}

public enum HookWords {
    public static func staleness(_ staleness: String) -> String {
        "Events older than \(staleness) are dropped."
    }

    public static func rate(_ rate: Int) -> String {
        "At most \(rate == 1 ? "1 run" : "\(rate) runs") an hour; far past it, it's paused."
    }

    public static func batch(_ batch: Bool) -> String {
        batch ? "One run gets every event that waited for it." : "One run per event."
    }

    public static func dryRun(program: Bool) -> String {
        program
            ? "A program hook needs trusting even for a dry run."
            : "A dry run intercepts its writes, and needs no trust."
    }

    public static func sampleEvent(_ on: Components.Schemas.On) -> String {
        let type = (on._type?.isEmpty == false ? on._type : nil) ?? "example"
        return """
            {
              "id": "sample-1",
              "type": "\(type)",
              "data": {}
            }
            """
    }

    public static let deleteStream =
        "Its copy, settings, trust, secrets and state are deleted. The hooks listening to it stay, and hear nothing."
}

extension StreamView {
    public var modeText: String { StreamWords.mode(mode?.rawValue ?? "", interval: interval) }

    public var hintText: String? {
        guard let hint, let first = hint.first else { return nil }
        return first.uppercased() + hint.dropFirst() + (hint.hasSuffix(".") ? "" : ".")
    }
}

public enum StreamWords {
    static func mode(_ mode: String, interval: String?) -> String {
        guard mode == "poll" else { return "Live" }
        return interval.map { "Polled every \($0)" } ?? "Polled"
    }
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
