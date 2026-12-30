import AutonomatorUICore
import SwiftUI

struct LLMProvidersCard: View {
    @ObservedObject var model: RoutineModel
    let providers: LLMProviders
    let openSettings: () -> Void
    @State private var open: Set<String> = []

    var body: some View {
        SettingsCard {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: "cpu").foregroundStyle(.secondary).frame(width: 16)
                VStack(alignment: .leading, spacing: 3) {
                    Text("Providers").font(.headline)
                    Text(providers.about)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                Spacer(minLength: 8)
                if providers.canReset {
                    Button("Reset") { model.reset(providers.setting) }.buttonStyle(.link).font(.subheadline)
                }
            }
            .padding(.horizontal, SettingsMetrics.rowInset)
            .padding(.vertical, 10)
            if let error = model.errors[providers.setting] {
                RowError(message: error).padding(.horizontal, SettingsMetrics.rowInset).padding(.bottom, 10)
            }
            ForEach(Array(providers.list.enumerated()), id: \.element.name) { index, provider in
                divider
                row(index, provider)
            }
            divider
            HStack(spacing: 10) {
                Menu("Add…") {
                    ForEach(providers.others, id: \.name) { other in
                        Button(other.add.label) { change(other.add) }
                    }
                }
                .fixedSize()
                .disabled(providers.others.isEmpty)
                if let none = providers.noOthers {
                    Text(none).font(.subheadline).foregroundStyle(.secondary)
                }
            }
            .padding(.horizontal, SettingsMetrics.rowInset)
            .padding(.vertical, 10)
        }
    }

    private var divider: some View { Divider().padding(.leading, SettingsMetrics.rowInset) }

    private func change(_ action: Action, _ to: [String] = []) {
        model.changeProviders(providers.setting, action, to)
    }

    @ViewBuilder private func row(_ index: Int, _ provider: LLMProviderRow) -> some View {
        let isOpen = open.contains(provider.name)
        HStack(spacing: 4) {
            DisclosureRow(open: isOpen, prominent: false, help: provider.title) {
                toggle(provider.name)
            } content: {
                Text("\(index + 1)").monospacedDigit().foregroundStyle(.secondary)
                Text(provider.title)
                    .fontWeight(provider.runsOn ? .semibold : .regular)
                    .foregroundStyle(provider.skipped == nil ? Color.primary : Color.secondary)
                    .fixedSize()
                if provider.runsOn {
                    HealthDot(health: provider.health.rawValue, size: 8)
                    Text(provider.runsOnText ?? "").font(.subheadline).fixedSize()
                }
                if let skipped = provider.skipped { Tag(text: skipped).fixedSize() }
                Spacer(minLength: 8)
                Text(provider.uses).foregroundStyle(.secondary).lineLimit(1).truncationMode(.tail)
            }
            changer("arrow.up", provider.action(.move_hyphen_up))
            changer("arrow.down", provider.action(.move_hyphen_down))
            changer("xmark", provider.action(.remove))
        }
        .padding(.trailing, SettingsMetrics.rowInset)
        said(provider)
        if isOpen {
            choices(provider)
                .padding(.leading, 34)
                .padding(.trailing, 10)
                .padding(.bottom, 10)
        }
    }

    private func toggle(_ name: String) {
        withAnimation(.easeInOut(duration: 0.18)) {
            if open.remove(name) == nil { open.insert(name) }
        }
        if open.contains(name) { model.readProviderModels() }
    }

    private func changer(_ image: String, _ action: Action?) -> some View {
        Button {
            if let action { change(action) }
        } label: {
            Image(systemName: image).frame(width: 18, height: 18)
        }
        .buttonStyle(.borderless)
        .disabled(action == nil)
        .help(action?.label ?? "")
        .accessibilityLabel(action?.label ?? "")
    }

    @ViewBuilder private func said(_ provider: LLMProviderRow) -> some View {
        let (problems, cantDo) = (provider.problems ?? [], provider.cantDo ?? [])
        if !(problems + cantDo).isEmpty {
            VStack(alignment: .leading, spacing: 6) {
                if provider.runsOn {
                    ForEach(problems, id: \.text) { problem in
                        HStack {
                            RowError(message: problem.text)
                            Button("Open Settings", action: openSettings)
                        }
                    }
                    ForEach(cantDo, id: \.text) { RowError(message: $0.text) }
                } else {
                    ForEach(problems + cantDo, id: \.text) { note in
                        Text(note.text)
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                            .textSelection(.enabled)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
            .padding(.leading, 34)
            .padding(.trailing, SettingsMetrics.rowInset)
            .padding(.bottom, 8)
        }
    }

    private func choices(_ provider: LLMProviderRow) -> some View {
        let (model, effort) = (provider.model ?? "", provider.effort ?? "")
        let efforts = provider.efforts + (provider.efforts.contains(effort) || effort.isEmpty ? [] : [effort])
        return SettingsCard(nested: true) {
            ControlRow("Model", about: provider.modelHelp) {
                SettingField(
                    label: "Model", value: model, prompt: provider.defaultModel ?? "unset",
                    choices: self.model.providerModels[provider.name] ?? []
                ) { change(provider.change, ["--model", $0.trimmingCharacters(in: .whitespaces)]) }
            }
            divider
            ControlRow("Effort", about: providers.effortHelp) {
                Picker(
                    "Effort",
                    selection: Binding(
                        get: { effort }, set: { change(provider.change, ["--effort", $0]) })
                ) {
                    Text("unset").tag("")
                    ForEach(efforts, id: \.self) { Text($0).tag($0) }
                }
                .labelsHidden()
                .fixedSize()
            }
        }
    }
}

struct LLMProvidersBanner: View {
    @ObservedObject var model: RoutineModel
    let wontRun: String
    let problems: [SetupProblem]
    let openSettings: () -> Void

    var body: some View {
        Banner(
            title: wontRun, message: problems.compactMap(\.fix).joined(separator: "\n"),
            systemImage: "exclamationmark.triangle.fill"
        ) {
            VStack(alignment: .trailing, spacing: 6) {
                ForEach(problems.flatMap(\.actions).filter { $0.setting == nil }, id: \.command) { action in
                    Button(action.label) { model.fixProvider(action) }
                        .disabled(model.fixingProvider)
                        .help(action.help ?? "")
                }
                Button("Open Settings", action: openSettings)
            }
            .fixedSize()
        }
        if let error = model.providerError { RowError(message: error) }
    }
}
