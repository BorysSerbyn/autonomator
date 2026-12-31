import AutonomatorUICore
import SwiftUI

struct AddProviderSheet: View {
    @ObservedObject var adding: AddProvider
    @Environment(\.dismiss) private var dismiss
    @State private var showingScripts = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Set Up a Provider").font(.title3.weight(.semibold))
            if let offer = adding.offer {
                choice(offer)
                if adding.isInstalledHere { installing(offer) } else { form(offer) }
            } else if adding.doing == .looking {
                ReadingRow(text: "Looking at what's here…")
            }
            if let error = adding.error { RowError(message: error) }
            buttons
        }
        .padding(20)
        .frame(width: 560)
        .interactiveDismissDisabled(adding.doing == .adding || adding.doing == .installing)
        .onDisappear(perform: adding.close)
    }

    private var divider: some View { Divider().padding(.leading, SettingsMetrics.rowInset) }

    @ViewBuilder private func choice(_ offer: ProviderOffer) -> some View {
        Picker(
            "Provider",
            selection: Binding(
                get: { offer.title },
                set: { title in
                    guard let chosen = adding.offers?.first(where: { $0.title == title }) else { return }
                    Task { await adding.ask(chosen) }
                })
        ) {
            ForEach(adding.offers ?? [], id: \.title) { Text($0.choice).tag($0.title) }
        }
        .labelsHidden()
        .disabled(adding.doing != nil)
        VStack(alignment: .leading, spacing: 4) {
            Text(offer.about).foregroundStyle(.secondary)
            if let fits = offer.fits { Text(fits) }
        }
        .fixedSize(horizontal: false, vertical: true)
        if offer.experimental == true { Tag(text: "Experimental") }
    }

    private var buttons: some View {
        HStack(spacing: 8) {
            Spacer()
            Button("Cancel") { dismiss() }
                .keyboardShortcut(.cancelAction)
                .disabled(adding.doing == .adding)
            if adding.isInstalledHere {
                let again = adding.install?.failed == true
                Button(adding.doing == .installing ? "Installing…" : again ? "Try Again" : "Install and Add") {
                    adding.installAndAdd()
                }
                .keyboardShortcut(.defaultAction)
                .disabled(adding.doing != nil)
            } else if adding.offer == nil, adding.error != nil {
                Button("Try Again") { Task { await adding.look() } }
                    .keyboardShortcut(.defaultAction)
            } else if adding.offer != nil {
                Button(adding.doing == .adding ? "Adding…" : "Add") { Task { await adding.add() } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(!adding.ready)
            }
        }
    }

    @ViewBuilder private func form(_ offer: ProviderOffer) -> some View {
        let budgets = adding.isNamed ? adding.asked.filter { $0.ofUsage == true } : []
        let asked = adding.asked.filter { setting in !budgets.contains { $0.key == setting.key } }
        let knowsWhere = adding.isAServer || offer.needsKey != true
        Group {
            if knowsWhere || !asked.isEmpty || offer.noLimit != nil {
                SettingsCard(nested: true) {
                    if adding.isAServer {
                        address
                    } else if knowsWhere {
                        FoundRow(good: offer.ready == true, says: offer.state ?? "", needs: offer.needs ?? "") {
                            if let signIn = offer.signIn {
                                Button(adding.doing == .signingIn ? "Waiting for your browser…" : signIn.label) {
                                    Task { await adding.signIn() }
                                }
                                .disabled(adding.doing != nil)
                            }
                        }
                    }
                    settings(asked, dividerFirst: knowsWhere)
                    if let why = offer.noLimit {
                        divider
                        NoLimitRow(why: why)
                    }
                }
            }
            if adding.isNamed, !adding.isAServer || adding.tried != nil { called }
            if !budgets.isEmpty {
                SettingsCard(nested: true) { settings(budgets, dividerFirst: false) }
            }
        }
        .disabled(adding.doing == .adding)
    }

    @ViewBuilder private var address: some View {
        ControlRow("URL") {
            TextField("URL", text: $adding.url, prompt: Text(verbatim: "https://api.openai.com/v1"))
                .labelsHidden()
                .textFieldStyle(.roundedBorder)
                .autocorrectionDisabled()
                .frame(width: 270)
                .disabled(adding.doing != nil)
            Button(adding.doing == .checking ? "Checking…" : adding.tried == nil ? "Check" : "Check Again") {
                Task { await adding.tryServer() }
            }
            .disabled(adding.doing != nil || adding.url.isEmpty)
        }
        if let tried = adding.tried {
            divider
            FoundRow(good: tried.answers && !tried.needsKey, says: tried.text) {}
        }
    }

    private var called: some View {
        SettingsCard(nested: true) {
            ControlRow("Name", about: adding.offer?.nameHelp ?? "", error: adding.nameProblem) {
                TextField("Name", text: $adding.name)
                    .labelsHidden()
                    .textFieldStyle(.roundedBorder)
                    .autocorrectionDisabled()
                    .frame(width: 200)
            }
            if adding.needsKey {
                divider
                ControlRow("Key", about: adding.offer?.keyHelp ?? "") {}
            }
        }
    }

    private func settings(_ settings: [ProviderSetting], dividerFirst: Bool) -> some View {
        ForEach(Array(settings.enumerated()), id: \.element.key) { index, setting in
            if dividerFirst || index > 0 { divider }
            SettingRow(
                setting: answered(setting), label: setting.label, error: nil, live: true,
                set: { answer in setting.askedAs.map { adding.answers[$0] = answer } }, reset: nil)
        }
    }

    private func answered(_ setting: ProviderSetting) -> ProviderSetting {
        var shown = setting
        shown.valueText = adding.answer(to: setting)
        return shown
    }

    @ViewBuilder private func installing(_ offer: ProviderOffer) -> some View {
        let steps = adding.install?.steps ?? offer.steps ?? []
        SettingsCard(nested: true) {
            CardTitle("What adding it does")
            ForEach(Array(steps.enumerated()), id: \.offset) { index, step in
                InstallStep(number: index + 1, step: step)
            }
            if let scripts = offer.scripts, !scripts.isEmpty {
                Button(showingScripts ? "Hide its scripts" : "Show its scripts") { showingScripts.toggle() }
                    .buttonStyle(.link)
                    .font(.subheadline)
                    .padding(.leading, SettingsMetrics.rowInset + 26)
                    .padding(.vertical, 6)
                if showingScripts {
                    FittingScrollView(maxHeight: 200) { ScriptTexts(scripts: scripts) }
                }
            }
        }
        .padding(.bottom, 4)
    }
}

private struct ScriptTexts: View {
    let scripts: [Components.Schemas.ProviderScript]

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(scripts, id: \.name) { script in
                VStack(alignment: .leading, spacing: 2) {
                    Text(script.name).font(.subheadline.weight(.semibold))
                    Text(script.text)
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                        .textSelection(.enabled)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.leading, SettingsMetrics.rowInset + 26)
        .padding(.trailing, SettingsMetrics.rowInset)
        .padding(.bottom, 10)
    }
}

private struct InstallStep: View {
    let number: Int
    let step: Components.Schemas.ProviderStep

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            mark.frame(width: 16, height: 18)
            VStack(alignment: .leading, spacing: 2) {
                Text(step.title)
                secondary(step.detail)
                if step.state == .failed, let why = step.why {
                    Text(why).textSelection(.enabled).fixedSize(horizontal: false, vertical: true).padding(.top, 6)
                    secondary(step.fix)
                }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            if step.state == .failed, let url = step.url.flatMap(URL.init(string:)) {
                Button("Open \(url.host() ?? url.absoluteString)") { NSWorkspace.shared.open(url) }
            }
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 8)
    }

    @ViewBuilder private var mark: some View {
        switch step.state {
        case .waiting: Text("\(number)").monospacedDigit().foregroundStyle(.secondary)
        case .running: ProgressView().controlSize(.small)
        case .done: Image(systemName: "checkmark").foregroundStyle(.green).accessibilityLabel("Done")
        case .failed: HealthDot(health: "attention")
        }
    }

    @ViewBuilder private func secondary(_ text: String?) -> some View {
        if let text, !text.isEmpty {
            Text(text)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

private struct FoundRow<Control: View>: View {
    let good: Bool
    let says: String
    var needs = ""
    @ViewBuilder var control: Control

    var body: some View {
        ControlRow(about: [needs]) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                if good {
                    Image(systemName: "checkmark").foregroundStyle(.green).accessibilityHidden(true)
                } else {
                    HealthDot(health: "attention")
                }
                Text(says).fixedSize(horizontal: false, vertical: true)
            }
        } control: {
            control
        }
    }
}
