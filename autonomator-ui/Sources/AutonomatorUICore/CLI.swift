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

    func call<T: Decodable>(
        _ type: T.Type, _ arguments: [String], trailing: [String] = [], timeout: TimeInterval? = nil
    ) -> Result<T, Failure> {
        let output = exec(arguments + ["--json"] + (trailing.isEmpty ? [] : ["--"] + trailing), timeout: timeout)
        guard output.ok else { return .failure(output.failure) }
        do {
            return .success(try CoreJSON.decoder().decode(T.self, from: output.stdout))
        } catch {
            return .failure(Failure(message: "\(AppInfo.command) answered something unexpected: \(error)"))
        }
    }

    func perform(_ arguments: [String], timeout: TimeInterval? = nil) -> Failure? {
        let output = exec(arguments, timeout: timeout)
        return output.ok ? nil : output.failure
    }

    public func appSettings() -> Result<[Components.Schemas.State], Failure> {
        call([Components.Schemas.State].self, ["settings", "list", "--scope", "app"])
    }

    public func setSetting(_ key: String, _ text: String) -> Result<Components.Schemas.State, Failure> {
        call(Components.Schemas.State.self, ["settings", "set", key, text])
    }

    public func resetSetting(_ key: String) -> Result<Components.Schemas.State, Failure> {
        call(Components.Schemas.State.self, ["settings", "reset", key])
    }

    public func updateStatus() -> Result<Components.Schemas.UpdateStatus, Failure> {
        call(Components.Schemas.UpdateStatus.self, ["update", "status"])
    }

    public func releaseNotes(_ tag: String? = nil) -> Result<Components.Schemas.NotesOutput, Failure> {
        call(Components.Schemas.NotesOutput.self, ["update", "notes"] + (tag.map { [$0] } ?? []))
    }

    public func updateCheck() -> Result<Components.Schemas.UpdateOutput, Failure> {
        call(Components.Schemas.UpdateOutput.self, ["update", "--check"])
    }

    public func startUpdate() -> Result<Components.Schemas.UpdateOutput, Failure> {
        call(Components.Schemas.UpdateOutput.self, ["update", "--detach"])
    }

    public func updateProgress() -> Result<Components.Schemas.UpdateProgress, Failure> {
        call(Components.Schemas.UpdateProgress.self, ["update", "progress"])
    }

    public func loginItems() -> Result<Components.Schemas.LoginItemsOutput, Failure> {
        call(Components.Schemas.LoginItemsOutput.self, ["login-items", "status"])
    }

    public func setStartAtLogin(_ on: Bool) -> Result<Components.Schemas.LoginItemsOutput, Failure> {
        call(Components.Schemas.LoginItemsOutput.self, ["login-items", on ? "enable" : "disable"])
    }

    public func startScheduler() -> Result<Components.Schemas.RunningOutput, Failure> {
        call(Components.Schemas.RunningOutput.self, ["login-items", "start"])
    }

    public func stopApp() -> Result<Components.Schemas.RunningOutput, Failure> {
        call(Components.Schemas.RunningOutput.self, ["login-items", "stop"])
    }

    public func openRun(_ id: String) -> Failure? {
        perform(["runs", "show", id, "--open"])
    }

    public func routines() -> Result<[Components.Schemas.RoutineInfo], Failure> {
        call([Components.Schemas.RoutineInfo].self, ["routines", "list"])
    }

    public func routine(_ name: String) -> Result<Components.Schemas.RoutineDetail, Failure> {
        call(Components.Schemas.RoutineDetail.self, ["routines", "show", name])
    }

    public func runs(_ routine: String, limit: Int) -> Result<[Components.Schemas.Summary], Failure> {
        call(Components.Schemas.RunsPage.self, ["runs", routine, "--limit", String(limit)]).map(\.runs)
    }

    public func run(_ id: String) -> Result<Components.Schemas.Entry, Failure> {
        call(Components.Schemas.Entry.self, ["runs", "show", id])
    }

    public func routineSettings(_ routine: String) -> Result<[Components.Schemas.State], Failure> {
        call([Components.Schemas.State].self, ["settings", "list", "--routine", routine])
    }

    public func start(_ routine: String, dryRun: Bool) -> Result<Components.Schemas.StartOutput, Failure> {
        call(Components.Schemas.StartOutput.self, ["start", routine] + (dryRun ? ["--dry-run"] : []))
    }

    public func stop(_ routine: String) -> Result<Components.Schemas.StopOutput, Failure> {
        call(Components.Schemas.StopOutput.self, ["stop", routine])
    }

    public func setRoutinePaused(_ routine: String, _ paused: Bool) -> Result<Components.Schemas.RoutineChange, Failure>
    {
        call(Components.Schemas.RoutineChange.self, ["routines", paused ? "pause" : "resume", routine])
    }

    public func deleteRoutine(_ routine: String) -> Result<Components.Schemas.RoutineChange, Failure> {
        call(Components.Schemas.RoutineChange.self, ["routines", "delete", routine])
    }

    public func trustCheck(_ routine: String) -> Result<Components.Schemas.TrustOutput, Failure> {
        call(Components.Schemas.TrustOutput.self, ["routines", "trust", routine, "--check"])
    }

    public func trust(_ routine: String) -> Result<Components.Schemas.TrustOutput, Failure> {
        call(Components.Schemas.TrustOutput.self, ["routines", "trust", routine, "--yes"])
    }

    public func turnOn(_ routine: String) -> Result<Components.Schemas.TrustOutput, Failure> {
        call(Components.Schemas.TrustOutput.self, ["routines", "trust", routine, "--yes", "--resume"])
    }

    public func setup() -> Result<Components.Schemas.SetupOutput, Failure> {
        call(Components.Schemas.SetupOutput.self, ["setup"])
    }

    public func templates() -> Result<[Components.Schemas.TemplateInfo], Failure> {
        call([Components.Schemas.TemplateInfo].self, ["templates", "list"])
    }

    public func installTemplate(_ id: String, values: [(name: String, value: String)])
        -> Result<Components.Schemas.InstallOutput, Failure>
    {
        let sets = values.flatMap { ["--set", "\($0.name)=\($0.value)"] }
        return call(Components.Schemas.InstallOutput.self, ["templates", "install", id] + sets)
    }

    public func signIn(_ server: String, kind: String? = nil) -> Failure? {
        let kindArgs = kind.map { ["--kind", $0] } ?? []
        return perform(["auth", "login", server, "--browser"] + kindArgs, timeout: .infinity)
    }

    public func installStatusLine() -> Result<Components.Schemas.StatusLineOutput, Failure> {
        call(Components.Schemas.StatusLineOutput.self, ["usage", "statusline", "install"])
    }

    public func openApp(plugin: String) -> Result<Components.Schemas.OpenAppOutput, Failure> {
        call(Components.Schemas.OpenAppOutput.self, Self.openAppArguments(plugin))
    }

    public static func openAppArguments(_ plugin: String) -> [String] { ["plugins", "open-app", plugin] }

    public func connectClaudeCode() -> Result<Components.Schemas.MCPConnectOutput, Failure> {
        call(Components.Schemas.MCPConnectOutput.self, ["mcp", "connect"])
    }

    public func usage() -> Result<Components.Schemas.Report, Failure> {
        call(Components.Schemas.Report.self, ["usage"])
    }

    public func describeSchedule(_ cron: String) -> Result<Components.Schemas.Info, Failure> {
        call(Components.Schemas.Info.self, ["schedule", "describe"], trailing: [cron])
    }

    public func buildSchedule(days: [Components.Schemas.Picker.daysPayloadPayload], at: String)
        -> Result<Components.Schemas.Info, Failure>
    {
        let names = days.map(\.rawValue).joined(separator: ",")
        return call(Components.Schemas.Info.self, ["schedule", "build", "--days", names, "--at", at])
    }

    public func memories(_ routine: String) -> Result<[Components.Schemas.Memory], Failure> {
        call([Components.Schemas.Memory].self, ["memory", "list", "--routine", routine])
    }

    public func addMemory(_ text: String, routine: String) -> Result<Components.Schemas.Memory, Failure> {
        call(Components.Schemas.Memory.self, ["memory", "add", "--routine", routine], trailing: [text])
    }

    public func removeMemory(_ id: String) -> Failure? {
        perform(["memory", "rm", id])
    }

    public func pendingNotifications() -> Result<[CoreNotification], Failure> {
        call([CoreNotification].self, ["notifications", "list", "--pending"])
    }

    public func markDelivered(_ ids: [String]) {
        _ = perform(["notifications", "delivered"] + ids)
    }

    public func openNotification(_ id: String) -> Result<Components.Schemas.ClickOutput, Failure> {
        call(Components.Schemas.ClickOutput.self, ["notifications", "open", id])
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
