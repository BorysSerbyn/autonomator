import Foundation

public final class StatusStream: @unchecked Sendable {
    private let cli: CLI
    private let detail: String?
    private let onStatus: @Sendable (RunStatus?) -> Void
    private let queue = DispatchQueue(label: "status-stream")
    private var process: Process?
    private var buffer = Data()
    private var stopped = false

    public init(cli: CLI, detail: String? = nil, onStatus: @escaping @Sendable (RunStatus?) -> Void) {
        self.cli = cli
        self.detail = detail
        self.onStatus = onStatus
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
        process.arguments = ["status", "--watch"] + (detail.map { ["--detail", $0] } ?? [])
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
            onStatus(nil)
            queue.asyncAfter(deadline: .now() + 5) { [weak self] in self?.launch() }
        }
    }

    private func consume(_ data: Data) {
        guard !data.isEmpty else { return }
        buffer.append(data)
        for line in Self.lines(from: &buffer) {
            onStatus(Self.status(from: line))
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

    public static func status(from line: Data) -> RunStatus? {
        guard let status = try? RunStatus.decode(line), status.schemaVersion == RunStatus.supportedSchemaVersion
        else { return nil }
        return status
    }
}
