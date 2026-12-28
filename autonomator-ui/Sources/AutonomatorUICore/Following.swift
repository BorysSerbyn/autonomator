import Foundation

public final class Following: @unchecked Sendable {
    private let cli: CLI
    private let arguments: [String]
    private let onLine: @Sendable (Data?) -> Void
    private let queue = DispatchQueue(label: "following")
    private var process: Process?
    private var buffer = Data()
    private var stopped = false

    public init(cli: CLI, arguments: [String], onLine: @escaping @Sendable (Data?) -> Void) {
        self.cli = cli
        self.arguments = arguments
        self.onLine = onLine
    }

    public static func status(
        cli: CLI, arguments: [String] = [], onStatus: @escaping @Sendable (RunStatus?) -> Void
    ) -> Following {
        Following(cli: cli, arguments: ["status", "--watch"] + arguments) { onStatus($0.flatMap(RunStatus.read)) }
    }

    public static func rows(cli: CLI, onRows: @escaping @Sendable ([HookView]?) -> Void) -> Following {
        Following(cli: cli, arguments: ["automations", "list", "--watch"]) { line in
            guard let line else { return onRows(nil) }
            if let rows = HookView.rows(line) { onRows(rows) }
        }
    }

    public static func notifications(
        cli: CLI, arguments: [String] = [],
        onList: @escaping @Sendable (Result<[CoreNotification], CLI.Failure>) -> Void
    ) -> Following {
        Following(cli: cli, arguments: ["notifications", "list", "--watch"] + arguments) { line in
            guard let line else { return onList(.failure(CLI.Failure(message: "couldn't start \(AppInfo.command)"))) }
            if let list = try? CoreJSON.decoder().decode([Readable<CoreNotification>].self, from: line) {
                onList(.success(list.compactMap(\.value)))
            } else {
                onList(.failure(CLI.Output(stdout: line, stderr: "", ok: false).failure))
            }
        }
    }

    public func start() { queue.async { self.launch() } }

    public func stop() {
        queue.async {
            self.stopped = true
            self.process?.terminate()
        }
    }

    private func launch() {
        guard !stopped else { return }
        buffer = Data()
        let process = Process()
        process.executableURL = cli.executable
        process.arguments = arguments
        let out = Pipe()
        process.standardOutput = out
        process.standardError = FileHandle.nullDevice
        out.fileHandleForReading.readabilityHandler = { [weak self] handle in
            let data = handle.availableData
            guard let self else { return }
            self.queue.async { self.consume(data) }
        }
        process.terminationHandler = { [weak self] _ in
            out.fileHandleForReading.readabilityHandler = nil
            guard let self else { return }
            self.queue.asyncAfter(deadline: .now() + 5) { self.launch() }
        }
        do {
            try process.run()
            self.process = process
        } catch {
            out.fileHandleForReading.readabilityHandler = nil
            onLine(nil)
            queue.asyncAfter(deadline: .now() + 5) { [weak self] in self?.launch() }
        }
    }

    private func consume(_ data: Data) {
        guard !data.isEmpty else { return }
        buffer.append(data)
        for line in Self.lines(from: &buffer) {
            onLine(line)
        }
    }

    public static func lines(from buffer: inout Data) -> [Data] {
        var out: [Data] = []
        while let newline = buffer.firstIndex(of: 0x0A) {
            let line = buffer[buffer.startIndex..<newline]
            if !line.isEmpty { out.append(Data(line)) }
            buffer.removeSubrange(buffer.startIndex...newline)
        }
        return out
    }
}
