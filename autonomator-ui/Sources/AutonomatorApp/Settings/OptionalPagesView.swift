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
                    "Its page and the automations added with it are removed, with their settings and any changes you made to them. What they saved and their run history are kept."
                )
            }
    }

    private func row(_ page: OptionalPage) -> some View {
        HStack(alignment: .center, spacing: 16) {
            VStack(alignment: .leading, spacing: 3) {
                Text(page.title)
                if let description = page.description { secondary(description) }
                if let note = page.note { secondary(note) }
                if let error = model.errors[page.id] { RowError(message: error) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            buttons(page)
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 12)
    }

    @ViewBuilder
    private func buttons(_ page: OptionalPage) -> some View {
        if let doing = model.doing[page.id] {
            Button(doing) {}.disabled(true)
        } else {
            if page.canInstall || !page.installed {
                Button(page.installed ? "Add what's missing" : "Install") { model.install(page) }
                    .disabled(!page.canInstall)
            }
            if page.installed { Button("Uninstall…") { uninstalling = page } }
        }
    }

    private func secondary(_ text: String) -> some View {
        Text(text)
            .font(.subheadline)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }
}
