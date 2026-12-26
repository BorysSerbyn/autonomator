import AppKit
import AutonomatorUICore
import SwiftUI

typealias SettingState = Components.Schemas.SettingState
typealias LoginItems = Components.Schemas.LoginItemsOutput

@MainActor
final class SettingsModel: ObservableObject {
    @Published var settings: [SettingState] = []
    @Published var errors: [String: String] = [:]
    @Published var loadError: String?
    @Published var loginItems: LoginItems?
    @Published var loginError: String?
    @Published var usage: Components.Schemas.UsageReport?
    @Published var usageError: String?
    @Published var expanded: Set<String> = []
    let cli: CLI
    let remotes: RemotesModel
    private let newest = Newest<(Result<[SettingState], CLI.Failure>, Result<LoginItems, CLI.Failure>)>()
    private let newestUsage = Newest<Result<Components.Schemas.UsageReport, CLI.Failure>>()
    private var openedDefaults = false

    init(cli: CLI, openGroups: Set<String>? = nil) {
        self.cli = cli
        remotes = RemotesModel(cli: cli)
        if let openGroups {
            expanded = openGroups
            openedDefaults = true
        }
    }

    func load() {
        Task { await readSettings() }
        loadUsage()
    }

    func read() async {
        async let own: Void = readSettings()
        async let connected: Void = remotes.read()
        _ = await (own, connected)
    }

    private func readSettings() async {
        let (settings, items) = await newest.read { [cli] in
            async let list = cli.background { $0.settingsList(scope: "app") }
            async let login = cli.background { $0.loginItemsStatus() }
            return await (list, login)
        }
        switch settings {
        case .success(let list):
            self.settings = list
            loadError = nil
            openDefaults()
        case .failure(let failure):
            loadError = "Couldn't read the settings: \(failure.message)"
        }
        loginItems = try? items.get()
    }

    func loadUsage() { Task { await readUsage()() } }

    func readUsage() async -> @MainActor () -> Void {
        let result = await newestUsage.read { [cli] in await cli.background { $0.usage() } }
        return {
            switch result {
            case .success(let report):
                self.usage = report
                self.usageError = nil
            case .failure(let failure):
                self.usageError = failure.message
            }
        }
    }

    private func openDefaults() {
        guard !openedDefaults, !settings.isEmpty else { return }
        openedDefaults = true
        if expanded.isEmpty { expanded = Set(KeyTree.build(settings) { $0.key }.map(\.id)) }
    }

    func isOpen(_ id: String) -> Bool { expanded.contains(id) }

    func toggle(_ id: String) {
        withAnimation(.easeInOut(duration: 0.18)) {
            if expanded.remove(id) == nil { expanded.insert(id) }
        }
    }

    func set(_ key: String, _ text: String) {
        apply(key) { $0.settingsSet(key, value: text) }
    }

    func reset(_ key: String) {
        apply(key) { $0.settingsReset(key) }
    }

    private func apply(_ key: String, _ change: @escaping @Sendable (CLI) -> Result<SettingState, CLI.Failure>) {
        Task {
            let result = await cli.background(change)
            if case .failure(let failure) = result {
                errors[key] = failure.message
            } else {
                errors[key] = nil
            }
            load()
        }
    }

    func setStartAtLogin(_ on: Bool) {
        Task {
            switch await cli.background({ on ? $0.loginItemsEnable() : $0.loginItemsDisable() }) {
            case .success(let items):
                loginItems = items
                loginError = nil
            case .failure(let failure):
                loginError = failure.message
            }
        }
    }
}

struct SettingsView: View {
    @ObservedObject var model: SettingsModel

    var body: some View {
        Group {
            if let error = model.loadError {
                ContentUnavailableView {
                    Label("No settings", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(error)
                }
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 14) {
                        SettingsCard { startAtLogin }
                        SettingsCard { UsageView(report: model.usage, error: model.usageError) }
                            .task {
                                while !Task.isCancelled {
                                    try? await Task.sleep(for: .seconds(15 * 60))
                                    if !Task.isCancelled { model.loadUsage() }
                                }
                            }
                        RemotesCard(model: model.remotes)
                        ForEach(KeyTree.build(model.settings) { $0.key }) { group in
                            SettingsGroupView(group: group, model: model)
                        }
                    }
                    .padding(20)
                    .frame(maxWidth: 760)
                    .frame(maxWidth: .infinity)
                }
            }
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .frame(minWidth: 580, idealWidth: 640, minHeight: 420, idealHeight: 680)
    }

    private var startAtLogin: some View {
        let installed = model.loginItems?.installed == true
        return HStack(alignment: .center, spacing: 16) {
            VStack(alignment: .leading, spacing: 3) {
                Text("Start at login")
                Text(
                    installed
                        ? "\(AppInfo.name) starts when you log in."
                        : "Available once the app is installed."
                )
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
                if let error = model.loginError { RowError(message: error) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Toggle(
                "Start at login",
                isOn: Binding(
                    get: { model.loginItems?.enabled == true },
                    set: { model.setStartAtLogin($0) }
                )
            )
            .labelsHidden()
            .toggleStyle(.switch)
            .controlSize(.small)
            .disabled(!installed)
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 12)
    }
}
