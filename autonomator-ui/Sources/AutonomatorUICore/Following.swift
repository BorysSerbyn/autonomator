import Foundation

public final class Following: @unchecked Sendable {
    private let cli: CLI
    private let arguments: [String]
    private let again: Bool
    private let onLine: @Sendable (Data?) -> Void
    private let queue = DispatchQueue(label: "following")
    private var process: Process?
    private var asked = Data()
    private var hears: FileHandle?
    private var buffer = Data()
    private var stopped = false

    public init(cli: CLI, arguments: [String], again: Bool = true, onLine: @escaping @Sendable (Data?) -> Void) {
        self.cli = cli
        self.arguments = arguments
        self.again = again
        self.onLine = onLine
    }

    public static func status(
        cli: CLI, arguments: [String] = [], onStatus: @escaping @Sendable (RunStatus?) -> Void
    ) -> Following {
        Following(cli: cli, arguments: ["status", "--watch"] + arguments) { onStatus($0.flatMap(RunStatus.read)) }
    }

    public static func list<Row: Decodable & Sendable>(
        cli: CLI, arguments: [String], onList: @escaping @Sendable (Result<[Row], CLI.Failure>) -> Void
    ) -> Following {
        output(cli: cli, arguments: arguments) { (list: Result<[Readable<Row>], CLI.Failure>) in
            onList(list.map { $0.compactMap(\.value) })
        }
    }

    public static func output<Output: Decodable>(
        cli: CLI, arguments: [String], again: Bool = true,
        onOutput: @escaping @Sendable (Result<Output, CLI.Failure>) -> Void
    ) -> Following {
        Following(cli: cli, arguments: arguments + ["--watch"], again: again) { line in
            guard let line else { return onOutput(.failure(CLI.Failure(message: "\(AppInfo.command) isn't running"))) }
            if let output = try? CoreJSON.decoder().decode(Output.self, from: line) {
                onOutput(.success(output))
            } else {
                onOutput(.failure(CLI.Output(stdout: line, stderr: "", ok: false).failure))
            }
        }
    }

    @MainActor public static func started<Output: Decodable & Sendable>(
        cli: CLI, arguments: [String], again: Bool = true,
        each: @escaping @MainActor (Result<Output, CLI.Failure>) -> Void
    ) -> Following {
        let following = output(cli: cli, arguments: arguments, again: again) { (pushed: Result<Output, CLI.Failure>) in
            DispatchQueue.main.async {
                MainActor.assumeIsolated { each(pushed) }
            }
        }
        following.start()
        return following
    }

    public func ask(_ question: Data) {
        queue.async {
            self.asked = question + Data([0x0A])
            self.tell()
        }
    }

    private func tell() { try? hears?.write(contentsOf: asked) }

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
        let (questions, out) = (Pipe(), Pipe())
        process.standardInput = questions
        process.standardOutput = out
        process.standardError = FileHandle.nullDevice
        out.fileHandleForReading.readabilityHandler = { [weak self] handle in
            let data = handle.availableData
            if data.isEmpty { handle.readabilityHandler = nil }
            guard let self else { return }
            self.queue.async { data.isEmpty ? self.ended() : self.consume(data) }
        }
        do {
            try process.run()
            self.process = process
            hears = questions.fileHandleForWriting
            _ = fcntl(questions.fileHandleForWriting.fileDescriptor, F_SETNOSIGPIPE, 1)
            tell()
        } catch {
            out.fileHandleForReading.readabilityHandler = nil
            onLine(nil)
            if again { launchLater() }
        }
    }

    private func ended() {
        if again { launchLater() } else { onLine(nil) }
    }

    private func launchLater() {
        queue.asyncAfter(deadline: .now() + 5) { [weak self] in self?.launch() }
    }

    private func consume(_ data: Data) {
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
