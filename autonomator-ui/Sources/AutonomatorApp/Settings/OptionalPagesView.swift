import AutonomatorUICore
import SwiftUI

typealias OptionalPage = Components.Schemas.OptionalPage

extension OptionalPage {
    fileprivate var uninstall: Components.Schemas.Action? { actions?.first { $0.name == .uninstall } }
}

@MainActor
final class OptionalPagesModel: ObservableObject {
    @Published var list: [OptionalPage] = []
    @Published var doing: [String: String] = [:]
    @Published var errors: [String: String] = [:]
    let cli: CLI
    private var installs: [String: TurnOn<PageReview>] = [:]
    private static let installWait: TimeInterval = 600

    init(cli: CLI) { self.cli = cli.within(Self.installWait) }

    func load() async {
        if case .success(let pages) = await cli.background({ $0.pagesList() }) { list = pages }
    }

    func install(_ page: OptionalPage) -> TurnOn<PageReview> {
        if let install = installs[page.id] { return install }
        let install = TurnOn<PageReview>(name: page.title, cli: cli, verb: "install") { [id = page.id] in
            $0.pagesReview(id)
        }
        install.turnedOn = { [weak self] in await self?.load() }
        installs[page.id] = install
        return install
    }

    func uninstall(_ page: OptionalPage) {
        let uninstall = page.uninstall
        change(page.id, "Uninstalling…") { $0.take(uninstall)?.message }
    }

    private func change(_ id: String, _ what: String, _ change: @escaping @Sendable (CLI) -> String?) {
        doing[id] = what
        errors[id] = nil
        Task {
            errors[id] = await cli.background(change)
            doing[id] = nil
            await load()
        }
    }
}

struct OptionalPagesCards: View {
    @ObservedObject var model: OptionalPagesModel
    @State private var uninstalling: OptionalPage?

    var body: some View {
        ForEach(model.list, id: \.id) { page in
            SettingsCard {
                OptionalPageRow(page: page, model: model, install: model.install(page)) { uninstalling = page }
            }
        }
        .alert(
            uninstalling?.uninstall?.confirm?.title ?? "",
            isPresented: Binding(get: { uninstalling != nil }, set: { if !$0 { uninstalling = nil } }),
            presenting: uninstalling
        ) { page in
            Button("Uninstall", role: .destructive) { model.uninstall(page) }
            Button("Cancel", role: .cancel) {}
        } message: { page in
            Text(page.uninstall?.confirm?.text ?? "")
        }
    }
}

struct OptionalPageRow: View {
    let page: OptionalPage
    @ObservedObject var model: OptionalPagesModel
    @ObservedObject var install: TurnOn<PageReview>
    let uninstall: () -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 16) {
            VStack(alignment: .leading, spacing: 3) {
                Text(page.title)
                if let description = page.description { secondary(description) }
                if let note = page.note { secondary(note) }
                if let error = model.errors[page.id] { RowError(message: error) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            buttons
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 12)
        .modifier(TurnOnPresenter(turnOn: install, summary: summary))
    }

    private var summary: String { [page.description, install.review?.note].compactMap { $0 }.joined(separator: "\n") }

    @ViewBuilder private var buttons: some View {
        if let doing = install.working ? "Installing…" : model.doing[page.id] {
            Button(doing) {}.disabled(true)
        } else {
            let action = page.actions?.first { $0.name == .install }
            if action != nil || !page.installed {
                Button(action?.label ?? "Install…") { install.open() }.disabled(action == nil)
            }
            if let action = page.uninstall { Button(action.label, action: uninstall) }
        }
    }

    private func secondary(_ text: String) -> some View {
        Text(text)
            .font(.subheadline)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
    }
}
