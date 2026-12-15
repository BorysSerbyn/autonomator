import Foundation

public struct CLI: Sendable {
    public let executable: URL
    public var timeout: TimeInterval = 120

    public init(executable: URL) { self.executable = executable }

    public static var bundled: CLI? {
        guard let dir = Bundle.main.executableURL?.deletingLastPathComponent() else { return nil }
        let url = dir.appending(path: AppInfo.command)
        return FileManager.default.isExecutableFile(atPath: url.path) ? CLI(executable: url) : nil
    }

    public func background<T: Sendable>(_ work: @escaping @Sendable (CLI) -> T) async -> T {
        await withCheckedContinuation { done in
            DispatchQueue.global(qos: .userInitiated).async { done.resume(returning: work(self)) }
        }
    }

    public struct Failure: Error, Sendable {
        public let message: String

        public init(message: String) { self.message = message }
    }

    public struct Output: Sendable {
        public let stdout: Data
        public let stderr: String
        public let ok: Bool

        public var failure: Failure {
            if let error = try? JSONDecoder().decode(Components.Schemas.ErrorOutput.self, from: stdout) {
                return Failure(message: error.error)
            }
            let text = stderr.trimmingCharacters(in: .whitespacesAndNewlines)
            let message = text.hasPrefix("Error: ") ? String(text.dropFirst(7)) : text
            return Failure(message: message.isEmpty ? "\(AppInfo.command) failed" : message)
        }
    }

    public func exec(_ arguments: [String], timeout: TimeInterval? = nil) -> Output {
        let process = Process()
        process.executableURL = executable
        process.arguments = arguments
        let out = Pipe()
        let err = Pipe()
        process.standardOutput = out
        process.standardError = err
        guard (try? process.run()) != nil else {
            return Output(stdout: Data(), stderr: "couldn't start \(AppInfo.command)", ok: false)
        }
        let errData = LockedData()
        let errRead = DispatchSemaphore(value: 0)
        Thread {
            errData.set(err.fileHandleForReading.readDataToEndOfFile())
            errRead.signal()
        }.start()
        let limit = timeout ?? self.timeout
        let timedOut = LockedFlag()
        var deadline: DispatchWorkItem?
        if limit.isFinite {
            let pid = process.processIdentifier
            let item = DispatchWorkItem {
                timedOut.set()
                kill(pid, SIGTERM)
            }
            DispatchQueue.global().asyncAfter(deadline: .now() + limit, execute: item)
            deadline = item
        }
        let data = out.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()
        deadline?.cancel()
        errRead.wait()
        if timedOut.get() {
            let what = ([AppInfo.command] + arguments).joined(separator: " ")
            return Output(stdout: Data(), stderr: "\(what) didn't answer in \(Self.duration(limit))", ok: false)
        }
        let stderr = String(decoding: errData.get(), as: UTF8.self)
        return Output(stdout: data, stderr: stderr, ok: process.terminationStatus == 0)
    }

    static func duration(_ seconds: TimeInterval) -> String {
        let s = Int(seconds.rounded())
        return s >= 60 && s % 60 == 0 ? "\(s / 60) minute\(s == 60 ? "" : "s")" : "\(s) second\(s == 1 ? "" : "s")"
    }

    public func within(_ timeout: TimeInterval) -> CLI {
        var cli = self
        cli.timeout = timeout
        return cli
    }

    static func command(_ arguments: [String], trailing: [String]) -> [String] {
        trailing.isEmpty ? arguments : arguments + ["--"] + trailing
    }

    func call<T: Decodable>(
        _ type: T.Type, _ arguments: [String], trailing: [String] = [], timeout: TimeInterval? = nil
    ) -> Result<T, Failure> {
        let output = exec(Self.command(arguments + ["--json"], trailing: trailing), timeout: timeout)
        guard output.ok else { return .failure(output.failure) }
        do {
            return .success(try CoreJSON.decoder().decode(T.self, from: output.stdout))
        } catch {
            return .failure(Failure(message: "\(AppInfo.command) answered something unexpected: \(error)"))
        }
    }

    func callEach<T: Decodable>(
        _ type: T.Type, _ arguments: [String], trailing: [String] = []
    ) -> Result<[T], Failure> {
        call([Readable<T>].self, arguments, trailing: trailing).map { $0.compactMap(\.value) }
    }

    func perform(_ arguments: [String], trailing: [String] = [], timeout: TimeInterval? = nil) -> Failure? {
        let output = exec(Self.command(arguments, trailing: trailing), timeout: timeout)
        return output.ok ? nil : output.failure
    }
}

final class LockedFlag: @unchecked Sendable {
    private let lock = NSLock()
    private var value = false

    func set() {
        lock.lock()
        value = true
        lock.unlock()
    }

    func get() -> Bool {
        lock.lock()
        defer { lock.unlock() }
        return value
    }
}

final class LockedData: @unchecked Sendable {
    private let lock = NSLock()
    private var data = Data()

    func set(_ value: Data) {
        lock.lock()
        data = value
        lock.unlock()
    }

    func get() -> Data {
        lock.lock()
        defer { lock.unlock() }
        return data
    }
}

struct Readable<T: Decodable>: Decodable {
    let value: T?

    init(from decoder: Decoder) throws {
        value = try? T(from: decoder)
    }
}
