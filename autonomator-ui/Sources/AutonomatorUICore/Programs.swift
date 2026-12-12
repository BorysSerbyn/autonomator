import Foundation

extension Components.Schemas.ProgramView {
    public var dryRunText: String {
        writes
            ? "Dry Run passes it --dry-run: it's told to change nothing."
            : "It doesn't write: Dry Run runs it as it is."
    }

    public static let dryRunTrust = "Like a real run, a dry run needs it trusted."

    public var needsSignIn: Bool { secrets.contains { !$0.stored } }
}

extension Components.Schemas.ProgramExecution {
    public var truncatedText: String? {
        outputTruncated == true
            ? "It printed more than is kept: this is its start and its end, with what was left out marked between them."
            : nil
    }
}
