import Foundation

extension Components.Schemas.ToolCall {
    public var output: String? {
        if let error, !error.isEmpty { return error }
        if let result, !result.isEmpty { return result }
        return nil
    }

    public var failed: Bool { error?.isEmpty == false }

    public var truncatedText: String? {
        guard truncated == true else { return nil }
        let kept = (output ?? "").utf8.count
        guard let size = resultSize, size > 0 else { return "Clipped: the run's record keeps only so much." }
        return "Clipped: \(Self.bytes(kept)) of \(Self.bytes(size)) kept."
    }

    private static func bytes(_ n: Int) -> String {
        n < 1024 ? "\(n) bytes" : "\((n + 512) / 1024) KiB"
    }
}
