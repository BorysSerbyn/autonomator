import Foundation
import OpenAPIRuntime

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

extension Components.Schemas.HookInfo {
    public var isProgram: Bool { kind == .program }
}

extension Components.Schemas.HookDetail {
    public var isProgram: Bool { kind == .program }
    public var trustedWithStream: Bool { trusted && stream?.trusted == true }
}

public enum HookWords {
    public static func kind(program: Bool) -> String { program ? "Program" : "Prompt" }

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

    public static let deleteHook = "Its copy, settings, trust and secrets are deleted. Its run history is kept."
}

extension Components.Schemas.StreamInfo {
    public var modeText: String { StreamWords.mode(mode.rawValue, interval: interval) }
}

extension Components.Schemas.StreamDetail {
    public var modeText: String { StreamWords.mode(mode.rawValue, interval: interval) }

    public var program: Components.Schemas.ProgramInfo {
        .init(args: args, checksum: checksum, executable: executable, secrets: secrets, writes: false)
    }

    public var hintText: String? {
        guard let hint, let first = hint.first else { return nil }
        return first.uppercased() + hint.dropFirst() + (hint.hasSuffix(".") ? "" : ".")
    }

    public var needsSignIn: Bool { secrets.contains { !$0.stored } }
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

extension RunStatus {
    public func hook(_ name: String) -> Components.Schemas.RunStatusRoutine? {
        hooks?.first { $0.name == name }
    }
}

extension CLI {

    public func hooks() -> Result<[Components.Schemas.HookInfo], Failure> {
        call([Components.Schemas.HookInfo].self, ["hooks", "list"])
    }

    public func hook(_ name: String) -> Result<Components.Schemas.HookDetail, Failure> {
        call(Components.Schemas.HookDetail.self, ["hooks", "show", name])
    }

    public func hookTrustCheck(_ name: String) -> Result<Components.Schemas.TrustOutput, Failure> {
        call(Components.Schemas.TrustOutput.self, ["hooks", "trust", name, "--check"])
    }

    public func trustHook(_ name: String, turnOn: Bool) -> Result<Components.Schemas.TrustOutput, Failure> {
        call(Components.Schemas.TrustOutput.self, ["hooks", "trust", name, "--yes"] + (turnOn ? ["--resume"] : []))
    }

    public func setHookPaused(_ name: String, _ paused: Bool) -> Result<Components.Schemas.HookChange, Failure> {
        call(Components.Schemas.HookChange.self, ["hooks", paused ? "pause" : "resume", name])
    }

    public func deleteHook(_ name: String) -> Result<Components.Schemas.HookChange, Failure> {
        call(Components.Schemas.HookChange.self, ["hooks", "delete", name])
    }

    public func fireHook(_ name: String, event: String, dryRun: Bool) -> Result<Components.Schemas.RunOutput, Failure> {
        let output = exec(
            ["hooks", "fire", name, "--event-json", event] + (dryRun ? ["--dry-run"] : []) + ["--json"],
            timeout: .infinity)
        guard output.ok else { return .failure(output.failure) }
        do {
            return .success(try CoreJSON.decoder().decode(Components.Schemas.RunOutput.self, from: output.stdout))
        } catch {
            return .failure(Failure(message: "\(AppInfo.command) answered something unexpected: \(error)"))
        }
    }

    public func streams() -> Result<[Components.Schemas.StreamInfo], Failure> {
        call([Components.Schemas.StreamInfo].self, ["streams", "list"])
    }

    public func stream(_ name: String) -> Result<Components.Schemas.StreamDetail, Failure> {
        call(Components.Schemas.StreamDetail.self, ["streams", "show", name])
    }

    public func streamTrustCheck(_ name: String) -> Result<Components.Schemas.StreamTrustOutput, Failure> {
        call(Components.Schemas.StreamTrustOutput.self, ["streams", "trust", name, "--check"])
    }

    public func trustStream(_ name: String) -> Result<Components.Schemas.StreamTrustOutput, Failure> {
        call(Components.Schemas.StreamTrustOutput.self, ["streams", "trust", name, "--yes"])
    }

    public func setStreamPaused(_ name: String, _ paused: Bool) -> Result<Components.Schemas.StreamChange, Failure> {
        call(Components.Schemas.StreamChange.self, ["streams", paused ? "pause" : "resume", name])
    }

    public func deleteStream(_ name: String) -> Result<Components.Schemas.StreamChange, Failure> {
        call(Components.Schemas.StreamChange.self, ["streams", "delete", name])
    }
}

extension Components.Schemas.TrustOutput {
    public var needsTrust: Bool { !trusted || streamToTrust != nil }

    public var streamToTrust: Components.Schemas.StreamTrust? {
        guard let stream, !stream.trusted, stream.program != nil else { return nil }
        return stream
    }

    public var missingStream: Components.Schemas.StreamTrust? {
        guard let stream, !stream.trusted, stream.program == nil else { return nil }
        return stream
    }

    public var confirmTitle: String { needsTrust ? "Trust and Turn On" : "Turn On" }
}
