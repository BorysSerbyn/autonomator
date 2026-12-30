import AutonomatorUICore
import SwiftUI

typealias OptionalPage = Components.Schemas.OptionalPage

@MainActor
final class OptionalPagesModel: ObservableObject {
    @Published var list: [OptionalPage] = []
    @Published var doing: [String: String] = [:]
    @Published var errors: [String: String] = [:]
    let cli: CLI
    private static let installWait: TimeInterval = 600

    init(cli: CLI) { self.cli = cli }

    func load() async {
        if case .success(let pages) = await cli.background({ $0.pagesList() }) { list = pages }
    }

    func install(_ page: OptionalPage) {
        change(page.id, "Installing…") { $0.pagesInstall(page.id).failureMessage }
    }

    func uninstall(_ page: OptionalPage) {
        change(page.id, "Uninstalling…") { $0.pagesUninstall(page.id).failureMessage }
    }

    private func change(_ id: String, _ what: String, _ change: @escaping @Sendable (CLI) -> String?) {
        doing[id] = what
        errors[id] = nil
        Task {
            errors[id] = await cli.within(Self.installWait).background(change)
            doing[id] = nil
            await load()
        }
    }
}

struct OptionalPagesCards: View {
    @ObservedObject var model: OptionalPagesModel
    @State private var uninstalling: OptionalPage?

    var body: some View {
        ForEach(model.list, id: \.id) { page in SettingsCard { row(page) } }
            .alert(
                "Uninstall \(uninstalling?.title ?? "")?",
                isPresented: Binding(get: { uninstalling != nil }, set: { if !$0 { uninstalling = nil } }),
                presenting: uninstalling
            ) { page in
                Button("Uninstall", role: .destructive) { model.uninstall(page) }
                Button("Cancel", role: .cancel) {}
            } message: { _ in
                Text(
                    "Its page and its automations are removed, with their settings. What they saved and their run history are kept."
                )
            }
    }

    private func row(_ page: OptionalPage) -> some View {
        HStack(alignment: .center, spacing: 16) {
            VStack(alignment: .leading, spacing: 3) {
                Text(page.title)
                if let description = page.description {
                    Text(description)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let error = model.errors[page.id] { RowError(message: error) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button(model.doing[page.id] ?? (page.installed ? "Uninstall…" : "Install")) {
                if page.installed { uninstalling = page } else { model.install(page) }
            }
            .disabled(model.doing[page.id] != nil)
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 12)
    }
}
