import Combine
import Foundation

public typealias LogsOutput = Components.Schemas.LogsOutput
public typealias ReportOutput = Components.Schemas.ReportOutput

@MainActor
public final class BugReport: ObservableObject {
    public let name: String
    let cli: CLI
    public var view: () -> RoutineView? = { nil }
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

    public init(name: String, cli: CLI) {
        self.name = name
        self.cli = cli
    }

    public func exportLogs() async {
        exporting = true
        exportError = nil
        let logs = view()?.action("logs")
        let result = await cli.background { $0.take(LogsOutput.self, logs) }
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
        let result = await report(title: "", description: "", includeLogs: false, dryRun: true)
        switch result {
        case .success(let report): repo = report.repo
        case .failure(let failure): loadError = failure.message
        }
    }

    public func open() async {
        working = true
        error = nil
        let result = await report(title: title, description: description, includeLogs: includeLogs, dryRun: false)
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

    private func report(title: String, description: String, includeLogs: Bool, dryRun: Bool) async -> Result<
        ReportOutput, CLI.Failure
    > {
        let report = view()?.action("report")
        let arguments =
            ["--title=\(title)", "--description=\(description)"] + (includeLogs ? ["--include-logs"] : [])
            + (dryRun ? ["--dry-run"] : [])
        return await cli.background { $0.take(ReportOutput.self, report, arguments) }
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
