import Foundation

extension Components.Schemas.ToolCall {
    public var failed: Bool { error?.isEmpty == false }
}
