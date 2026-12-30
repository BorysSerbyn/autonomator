import AutonomatorUICore
import SwiftUI

let busyLabels = ["sign-in": "Waiting for your browser…", "check": "Checking…"]

@MainActor
final class ProvidersModel: ObservableObject {
    @Published var list: [ProviderView]?
    @Published var unlisted: String?
    @Published var offers: [ProviderOffer]?
    @Published var open: Set<String> = []
    @Published var working: [String: String] = [:]
    @Published var errors: [String: String] = [:]
    @Published var adding: AddProvider?
    let cli: CLI
    static let all = ""
    private var following: Following?

    init(cli: CLI) { self.cli = cli }

    func follow(from reveal: Reveal) {
        guard following == nil else { return }
        let heard = reveal.need()
        following = Following.started(cli: cli, arguments: ["providers", "list"]) {
            [weak self] (pushed: Result<[ProviderView], CLI.Failure>) in
            self?.listed(pushed, from: reveal)
            heard()
        }
    }

    private func listed(_ pushed: Result<[ProviderView], CLI.Failure>, from reveal: Reveal) {
        switch pushed {
        case .success(let list):
            (self.list, unlisted) = (list, nil)
            if list.isEmpty { readOffers(from: reveal) }
        case .failure(let failure): unlisted = failure.message
        }
    }

    private func readOffers(from reveal: Reveal) {
        reveal.aside {
            await self.cli.background { $0.providersOffers() }
        } then: { offers in
            self.unlisted = offers.failureMessage
            if case .success(let offers) = offers { self.offers = offers }
        }
    }

    func left() {
        following?.stop()
        following = nil
    }

    deinit { following?.stop() }

    func toggle(_ name: String) {
        withAnimation(.easeInOut(duration: 0.18)) {
            if open.remove(name) == nil { open.insert(name) }
        }
    }

    func check() {
        run(Self.all, doing: "check") { cli in
            if case .failure(let failure) = cli.providersCheck() { return failure }
            return nil
        }
    }

    func take(_ name: String, _ action: Action) {
        run(name, doing: action.name.rawValue) { cli in
            action.name == .sign_hyphen_in ? cli.signIn(action) : cli.take(action)
        }
    }

    func set(_ key: String, _ text: String) {
        run(key) { cli in cli.settingsSet(key, value: text).failureMessage.map(CLI.Failure.init) }
    }

    func reset(_ key: String) {
        run(key) { cli in cli.settingsReset(key).failureMessage.map(CLI.Failure.init) }
    }

    private func run(_ of: String, doing: String? = nil, _ work: @escaping @Sendable (CLI) -> CLI.Failure?) {
        working[of] = doing
        Task {
            let failure = await cli.background(work)
            working[of] = nil
            errors[of] = failure?.message
        }
    }

    func add(_ offer: ProviderOffer? = nil) {
        let adding = AddProvider(cli: cli) { [weak self] name, signIn in
            self?.adding = nil
            if let signIn { self?.take(name, signIn) }
        }
        self.adding = adding
        Task {
            if let offer { await adding.ask(offer) } else { await adding.look() }
        }
    }
}

struct ProvidersCard: View {
    @ObservedObject var model: ProvidersModel
    @State private var asking: Asked?

    private struct Asked {
        let provider: ProviderView
        let action: Action

        var instead: Action? { action.name == .remove ? provider.actions.first { $0.name == .disable } : nil }
    }

    var body: some View {
        SettingsCard {
            CardTitle(title: "Providers", systemImage: "cpu") {
                if model.list?.isEmpty == false {
                    let checking = model.working[ProvidersModel.all] != nil
                    Button(checking ? "Checking…" : "Check", action: model.check)
                        .disabled(checking)
                        .help("Ask each provider now")
                    Button("Add…") { model.add() }
                }
            }
            ForEach([model.unlisted, model.errors[ProvidersModel.all]].compactMap { $0 }, id: \.self) { message in
                RowError(message: message).padding(.horizontal, SettingsMetrics.rowInset).padding(.bottom, 10)
            }
            if let list = model.list {
                if list.isEmpty { noneSetUp } else { rows(list) }
            } else if model.unlisted == nil {
                divider
                ReadingRow(text: "Reading providers…")
            }
        }
        .sheet(item: $model.adding) { AddProviderSheet(adding: $0) }
        .alert(
            asking?.action.confirm?.title ?? "",
            isPresented: Binding(get: { asking != nil }, set: { if !$0 { asking = nil } }), presenting: asking
        ) { asked in
            let label = asked.action.label.trimmingCharacters(in: ["…"])
            Button(label, role: asked.action.name == .remove ? .destructive : nil) {
                model.take(asked.provider.name, asked.action)
            }
            if let instead = asked.instead {
                Button("\(instead.label) Instead") { model.take(asked.provider.name, instead) }
            }
            Button("Cancel", role: .cancel) {}
        } message: { asked in
            Text(asked.action.confirm?.text ?? "")
        }
    }

    private var divider: some View { Divider().padding(.leading, SettingsMetrics.rowInset) }

    private func footnote(_ text: String) -> some View {
        Text(text)
            .font(.subheadline)
            .foregroundStyle(.secondary)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.horizontal, SettingsMetrics.rowInset)
            .padding(.vertical, 10)
    }

    @ViewBuilder private var noneSetUp: some View {
        divider
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            HealthDot(health: "attention")
            VStack(alignment: .leading, spacing: 2) {
                Text("Add what your prompts run on").font(.headline)
                Text("Prompts need a provider. Programs run without one.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            }
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 10)
        if let offers = model.offers {
            divider
            OfferRows(offers: offers) { model.add($0) }
            divider
            footnote("You can add several. Each automation runs on the first one in its own list that's set up here.")
        } else if model.unlisted == nil {
            divider
            ReadingRow(text: "Looking at what's here…")
        }
    }

    @ViewBuilder private func rows(_ list: [ProviderView]) -> some View {
        ForEach(list, id: \.name) { provider in
            divider
            row(provider)
        }
        divider
        footnote(
            "Each automation runs on the first provider in its own list that's enabled here. "
                + "A problem doesn't move it to the next one; disabling the provider does.")
    }

    @ViewBuilder private func row(_ provider: ProviderView) -> some View {
        let open = model.open.contains(provider.name)
        HStack(spacing: 8) {
            DisclosureRow(open: open, help: provider.title) {
                model.toggle(provider.name)
            } content: {
                HealthDot(health: provider.health.rawValue).help(provider.healthText)
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(provider.title)
                            .font(.headline)
                            .foregroundStyle(provider.enabled ? Color.primary : Color.secondary)
                        if !provider.enabled { Tag(text: "Disabled") }
                    }
                    Text(provider.subtitle)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .truncationMode(.tail)
                        .help(provider.subtitle)
                }
                Spacer(minLength: 8)
                if let usage = provider.usage { UsageInBrief(usage: usage) }
            }
            toggle(provider)
        }
        .padding(.trailing, SettingsMetrics.rowInset)
        let problems = provider.problems ?? []
        let error = model.errors[provider.name]
        if !problems.isEmpty || error != nil {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(problems, id: \.text) { said(provider, $0) }
                if let error { RowError(message: error) }
            }
            .padding(.leading, 51)
            .padding(.trailing, SettingsMetrics.rowInset)
            .padding(.bottom, 10)
        }
        if open {
            inside(provider)
                .padding(.leading, 34)
                .padding(.trailing, 10)
                .padding(.bottom, 10)
        }
    }

    private func toggle(_ provider: ProviderView) -> some View {
        let action = provider.actions.first { $0.name == (provider.enabled ? .disable : .enable) }
        return Toggle(
            "Enabled", isOn: Binding(get: { provider.enabled }, set: { _ in action.map { ask(provider, $0) } })
        )
        .labelsHidden()
        .toggleStyle(.switch)
        .controlSize(.small)
        .disabled(action == nil || model.working[provider.name] != nil)
    }

    private func ask(_ provider: ProviderView, _ action: Action) {
        if action.confirm == nil {
            model.take(provider.name, action)
        } else {
            asking = Asked(provider: provider, action: action)
        }
    }

    private func said(_ provider: ProviderView, _ problem: SetupProblem) -> some View {
        HStack(alignment: .center, spacing: 8) {
            VStack(alignment: .leading, spacing: 2) {
                Text(problem.text).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
                if let fix = problem.fix, !fix.isEmpty {
                    Text(fix)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            .withCopyButton(problem.text)
            ForEach(problem.actions.filter { $0.setting == nil }, id: \.command) { button(provider, $0) }
        }
    }

    private func button(_ provider: ProviderView, _ action: Action) -> some View {
        let doing = model.working[provider.name]
        return Button(doing == action.name.rawValue ? busyLabels[action.name.rawValue] ?? action.label : action.label) {
            model.take(provider.name, action)
        }
        .disabled(doing != nil)
        .help(action.help ?? "")
        .fixedSize()
    }

    private func inside(_ provider: ProviderView) -> some View {
        let ofUsage = provider.settings.filter { $0.ofUsage == true }
        let needed = provider.settings.filter { $0.needed == true }
        let rest = provider.settings.filter { $0.ofUsage != true && $0.needed != true }
        let unlimited = provider.usage?.report.titleInBody == true
        return VStack(alignment: .leading, spacing: 10) {
            if !unlimited, provider.usage != nil || !ofUsage.isEmpty {
                SettingsCard(nested: true) {
                    if let usage = provider.usage { UsageRows(report: usage.report) }
                    settings(ofUsage, dividerFirst: provider.usage?.report.windows.isEmpty == false)
                }
            }
            SettingsCard(nested: true) {
                settings(needed, dividerFirst: false)
                if !needed.isEmpty { divider }
                ControlRow(provider.signIn.title, about: provider.signIn.note) {
                    Text(provider.signIn.state).foregroundStyle(.secondary)
                    ForEach(provider.signIn.actions, id: \.name) { button(provider, $0) }
                }
                settings(rest, dividerFirst: true)
                if unlimited, let usage = provider.usage {
                    divider
                    NoLimitRow(why: usage.text)
                }
            }
            if let remove = provider.actions.first(where: { $0.name == .remove }) {
                Button(remove.label) { ask(provider, remove) }
                    .disabled(model.working[provider.name] != nil)
                    .frame(maxWidth: .infinity, alignment: .trailing)
            }
        }
    }

    private func settings(_ settings: [ProviderSetting], dividerFirst: Bool) -> some View {
        ForEach(Array(settings.enumerated()), id: \.element.key) { index, setting in
            if dividerFirst || index > 0 { divider }
            SettingRow(
                setting: setting, label: setting.label, error: model.errors[setting.key],
                set: { model.set(setting.key, $0) },
                reset: setting.needed == true ? nil : { model.reset(setting.key) })
        }
    }
}

struct NoLimitRow: View {
    let why: String

    var body: some View {
        ControlRow("Usage limit", about: why) { Text("None").foregroundStyle(.secondary) }
    }
}

struct ReadingRow: View {
    let text: String

    var body: some View {
        HStack(spacing: 8) {
            ProgressView().controlSize(.small)
            Text(text).foregroundStyle(.secondary)
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 12)
    }
}
