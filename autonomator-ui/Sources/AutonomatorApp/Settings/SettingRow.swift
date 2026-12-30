import AppKit
import AutonomatorUICore
import SwiftUI

protocol Settable {
    var key: String { get }
    var kind: String { get }
    var about: String { get }
    var valueText: String { get }
    var defaultText: String { get }
    var isDefault: Bool { get }
    var placeholder: String? { get }
    var unit: String? { get }
    var choices: [String]? { get }
    var options: [String] { get }
    var optionHelp: String? { get }
    var notImplemented: Bool? { get }
}

extension SettingState: Settable {
    var kind: String { _type.rawValue }
    var about: String { description }
    var placeholder: String? { nil }
    var choices: [String]? { nil }
    var options: [String] { _enum ?? [] }
    var optionHelp: String? { enumHelp?.additionalProperties[valueText] }
}

extension ProviderSetting: Settable {
    var kind: String { _type.rawValue }
    var about: String { help }
    var options: [String] { _enum ?? [] }
    var optionHelp: String? { enumHelp?.additionalProperties[valueText] }
}

struct SettingRow<Setting: Settable>: View {
    let setting: Setting
    let label: String
    let error: String?
    var live = false
    let set: (String) -> Void
    let reset: (() -> Void)?

    private var notImplemented: Bool { setting.notImplemented == true }

    var body: some View {
        ControlRow(about: [setting.about, setting.optionHelp ?? ""], error: error) {
            HStack(spacing: 6) {
                Text(label).help(setting.key)
                if notImplemented { NotImplementedTag() }
            }
        } control: {
            Group {
                if !setting.isDefault, let reset {
                    Button("Reset", action: reset)
                        .buttonStyle(.link)
                        .font(.subheadline)
                        .help("Back to the default: \(setting.defaultText.isEmpty ? "unset" : setting.defaultText)")
                }
                control
                if let unit = setting.unit, !unit.isEmpty {
                    Text(unit).foregroundStyle(.secondary)
                }
            }
            .disabled(notImplemented)
        }
    }

    @ViewBuilder private var control: some View {
        switch setting.kind {
        case "bool":
            Toggle(label, isOn: Binding(get: { setting.valueText == "true" }, set: { set($0 ? "true" : "false") }))
                .labelsHidden()
                .toggleStyle(.switch)
                .controlSize(.small)
        case "enum":
            Picker(label, selection: Binding(get: { setting.valueText }, set: { set($0) })) {
                ForEach(setting.options, id: \.self) { Text($0).tag($0) }
            }
            .labelsHidden()
            .fixedSize()
        default:
            SettingField(
                label: label, value: setting.valueText, prompt: prompt, choices: setting.choices ?? [],
                width: fieldWidth, numeric: numeric, live: live, set: set)
            if setting.kind == "path" {
                Button("Choose…") {
                    let panel = NSOpenPanel()
                    panel.canChooseDirectories = true
                    panel.canChooseFiles = true
                    if panel.runModal() == .OK, let url = panel.url { set(url.path) }
                }
            }
        }
    }

    private var prompt: String {
        [setting.placeholder ?? "", setting.defaultText].first { !$0.isEmpty } ?? "unset"
    }

    private var numeric: Bool { ["int", "number", "percent"].contains(setting.kind) }

    private var fieldWidth: CGFloat {
        switch setting.kind {
        case "int", "number", "percent", "duration": 72
        case "cron": 140
        default: 200
        }
    }
}

struct SettingField: View {
    let label: String
    let value: String
    let prompt: String
    var choices: [String] = []
    var width: CGFloat = 200
    var numeric = false
    var live = false
    let set: (String) -> Void
    @State private var draft = ""
    @FocusState private var editing: Bool

    var body: some View {
        HStack(spacing: 4) {
            TextField(label, text: $draft, prompt: Text(prompt))
                .labelsHidden()
                .textFieldStyle(.roundedBorder)
                .multilineTextAlignment(numeric ? .trailing : .leading)
                .frame(width: width)
                .focused($editing)
                .onSubmit { set(draft) }
            if !choices.isEmpty {
                Menu {
                    ForEach(choices, id: \.self) { choice in Button(choice) { set(choice) } }
                } label: {
                    Image(systemName: "chevron.down")
                }
                .menuStyle(.borderlessButton)
                .menuIndicator(.hidden)
                .fixedSize()
                .help("Choose one of those it has")
            }
        }
        .onAppear { draft = value }
        .onChange(of: value) { _, new in draft = new }
        .onChange(of: draft) { _, new in
            if live, new != value { set(new) }
        }
        .onChange(of: editing) { _, now in
            if !now, draft != value { set(draft) }
        }
    }
}

struct ControlRow<Title: View, Control: View>: View {
    var about: [String] = []
    var error: String?
    @ViewBuilder var title: Title
    @ViewBuilder var control: Control

    var body: some View {
        HStack(alignment: .center, spacing: 16) {
            VStack(alignment: .leading, spacing: 3) {
                title
                ForEach(about.filter { !$0.isEmpty }, id: \.self) { line in
                    Text(line)
                        .font(.subheadline)
                        .foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
                if let error { RowError(message: error) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            HStack(spacing: 8) { control }.fixedSize()
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 10)
    }
}

extension ControlRow where Title == Text {
    init(_ label: String, about: String = "", error: String? = nil, @ViewBuilder control: () -> Control) {
        self.init(about: [about], error: error, title: { Text(label) }, control: control)
    }
}

struct NotImplementedTag: View {
    var body: some View {
        Text("Not implemented")
            .font(.caption.weight(.medium))
            .foregroundStyle(.orange)
            .padding(.horizontal, 6)
            .padding(.vertical, 1)
            .background(Color.orange.opacity(0.14), in: Capsule())
            .help("It can be set, but has no effect yet.")
    }
}

struct RowError: View {
    let message: String

    var body: some View {
        Label(message, systemImage: "exclamationmark.circle.fill")
            .font(.subheadline)
            .foregroundStyle(.red)
            .textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
            .withCopyButton(message)
    }
}
