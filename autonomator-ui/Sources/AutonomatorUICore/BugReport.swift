import Combine
import Foundation

public typealias LogsOutput = Components.Schemas.LogsOutput
public typealias ReportOutput = Components.Schemas.ReportOutput

extension CLI {

    public static func logsArguments(_ name: String, kind: TurnOn.Kind) -> [String] {
        [kind.group, "logs", name]
    }

    public static func reportArguments(
        _ name: String, kind: TurnOn.Kind, title: String, description: String, includeLogs: Bool, dryRun: Bool
    ) -> [String] {
        [kind.group, "report", name, "--title=\(title)", "--description=\(description)"]
            + (includeLogs ? ["--include-logs"] : []) + (dryRun ? ["--dry-run"] : [])
    }

    public func exportLogs(_ name: String, kind: TurnOn.Kind) -> Result<LogsOutput, Failure> {
        call(LogsOutput.self, Self.logsArguments(name, kind: kind))
    }

    public func report(
        _ name: String, kind: TurnOn.Kind, title: String, description: String, includeLogs: Bool, dryRun: Bool
    ) -> Result<ReportOutput, Failure> {
        call(
            ReportOutput.self,
            Self.reportArguments(
                name, kind: kind, title: title, description: description, includeLogs: includeLogs, dryRun: dryRun))
    }
}

extension TurnOn.Kind {
    var group: String { self == .hook ? "hooks" : "routines" }
}

@MainActor
public final class BugReport: ObservableObject {
    public let name: String
    public let kind: TurnOn.Kind
    let cli: CLI
    public var reveal: (URL) -> Void = { _ in }

    @Published public private(set) var exporting = false
    @Published public private(set) var exportError: String?

    @Published public var showing = false
    @Published public var title = ""
    @Published public var description = ""
    @Published public var includeLogs = false
    @Published public private(set) var repo: String?
    @Published public private(set) var loadError: String?
    @Published public private(set) var working = false
    @Published public private(set) var error: String?
    @Published public private(set) var logsToDrag: String?
    @Published public private(set) var unopened: URL?

    public init(name: String, kind: TurnOn.Kind, cli: CLI) {
        self.name = name
        self.kind = kind
        self.cli = cli
    }

    public func exportLogs() async {
        exporting = true
        exportError = nil
        let result = await cli.background { [name, kind] in $0.exportLogs(name, kind: kind) }
        exporting = false
        switch result {
        case .success(let logs): reveal(URL(filePath: logs.path))
        case .failure(let failure): exportError = failure.message
        }
    }

    public func start() {
        error = nil
        logsToDrag = nil
        unopened = nil
        showing = true
        Task { await load() }
    }

    public func load() async {
        loadError = nil
        let result = await cli.background { [name, kind] in
            $0.report(name, kind: kind, title: "", description: "", includeLogs: false, dryRun: true)
        }
        switch result {
        case .success(let report): repo = report.repo
        case .failure(let failure): loadError = failure.message
        }
    }

    public func open() async {
        working = true
        error = nil
        let result = await cli.background {
            [name, kind, title, description, includeLogs] in
            $0.report(
                name, kind: kind, title: title, description: description, includeLogs: includeLogs, dryRun: false)
        }
        working = false
        switch result {
        case .success(let report):
            repo = report.repo
            unopened = report.opened ? nil : URL(string: report.url)
            logsToDrag = report.logs.map { URL(filePath: $0.path).lastPathComponent }
            if unopened == nil, logsToDrag == nil { finish() }
        case .failure(let failure):
            error = failure.message
        }
    }

    public func finish() {
        showing = false
        title = ""
        description = ""
        includeLogs = false
        logsToDrag = nil
        unopened = nil
    }

    public var whereText: String? {
        repo.map {
            "It's filed from your own GitHub account on \($0), and it's public if that repository is."
        }
    }

    public static let logsNote =
        "The logs may hold its file's text and what its runs read and wrote (anything that looks like a secret is redacted). Read them before you attach them."

    public var dragText: String? {
        logsToDrag.map { "Drag \($0) from the Finder window onto the issue before you submit it." }
    }
}
