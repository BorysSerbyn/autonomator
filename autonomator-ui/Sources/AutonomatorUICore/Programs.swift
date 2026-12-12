import Foundation

extension Components.Schemas.ProgramExecution {
    public var truncatedText: String? {
        outputTruncated == true
            ? "It printed more than is kept: this is its start and its end, with what was left out marked between them."
            : nil
    }
}
