import AutonomatorUICore
import SwiftUI

struct SetupView: View {
    @ObservedObject var model: SetupViewModel

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                if !model.loaded && model.loadError == nil {
                    Loading()
                }
                if let error = model.loadError {
                    Banner(
                        title: "Couldn't read setup", message: error, systemImage: "xmark.octagon.fill", tint: .red)
                }
                ForEach(groups, id: \.id) { group in
                    SettingsCard {
                        if group.single {
                            SetupStepView(model: model, step: group.steps[0], prominent: true)
                        } else {
                            SetupGroupView(model: model, group: group)
                        }
                    }
                }
            }
            .padding(20)
            .frame(maxWidth: 760)
            .frame(maxWidth: .infinity)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .frame(minWidth: 560, idealWidth: 640, minHeight: 420, idealHeight: 680)
    }

    private var groups: [SetupGroupSteps] {
        model.groups.map { group in
            SetupGroupSteps(group: group, steps: model.steps.filter { $0.group == group.title })
        }
    }

    private var header: some View {
        HStack(alignment: .center, spacing: 12) {
            Image(systemName: model.done ? "checkmark.seal.fill" : "checklist")
                .font(.system(size: 28))
                .foregroundStyle(model.done ? Color.green : Color.accentColor)
                .frame(width: 36)
            VStack(alignment: .leading, spacing: 2) {
                Text("Setup").font(.title2.weight(.semibold))
                if model.loaded {
                    Text(subtitle).font(.subheadline).foregroundStyle(.secondary)
                }
            }
            Spacer()
            Button(action: model.load) {
                Label("Check Again", systemImage: "arrow.clockwise")
            }
            .help("Read where setup stands again")
        }
    }

    private var subtitle: String {
        if model.done { return "Everything is set up." }
        return model.remaining == 1 ? "1 step to go." : "\(model.remaining) steps to go."
    }
}

struct SetupGroupSteps {
    let group: Components.Schemas.SetupGroup
    let steps: [SetupStep]

    var id: String { "group:" + group.title }
    var title: String { group.title }
    var progress: String { group.progress }
    var allDone: Bool { steps.allSatisfy(\.done) }
    var single: Bool { group.single == true && steps.count == 1 }
}

struct SetupGroupView: View {
    @ObservedObject var model: SetupViewModel
    let group: SetupGroupSteps

    private var open: Bool { model.isOpen(group) }

    private func toggle() { model.toggle(group) }

    var body: some View {
        DisclosureRow(open: open, help: group.title, toggle: toggle) {
            Text(group.title).font(.title3.weight(.semibold))
            Spacer(minLength: 8)
            if group.allDone {
                Image(systemName: "checkmark.circle.fill").foregroundStyle(.green)
            }
            Text(group.progress)
                .font(.subheadline)
                .foregroundStyle(group.allDone ? Color.secondary : Color.primary)
        }
        if open {
            ForEach(group.steps, id: \.title) { step in
                Divider().padding(.leading, SettingsMetrics.rowInset)
                if step.step == .turn_hyphen_on {
                    SetupStepView(model: model, step: step, prominent: false)
                } else {
                    SetupStepRow(model: model, step: step)
                }
            }
        }
    }
}

struct SetupStepView: View {
    @ObservedObject var model: SetupViewModel
    let step: SetupStep
    let prominent: Bool

    private var id: String { SetupViewModel.id(step) }
    private var open: Bool { model.isOpen(step) }

    private func toggle() { model.toggle(step) }

    var body: some View {
        DisclosureRow(open: open, prominent: prominent, help: step.title, toggle: toggle) {
            StepMark(done: step.done, optional: step.optional == true)
            StepText(step: step, prominent: prominent, expanded: open)
            StepTags(model: model, step: step)
        }
        if open {
            VStack(alignment: .leading, spacing: 12) {
                if let ask = step.ask, !ask.isEmpty, !step.done {
                    Text(ask).fixedSize(horizontal: false, vertical: true)
                }
                action
                if step.setting != nil, !step.done,
                    let signIn = step.actions?.first(where: { $0.name == .sign_hyphen_in })
                {
                    SignInButton(model: model, step: step, action: signIn)
                }
                if let app = model.appReviews[id] { AppReview(model: model, step: step, app: app) }
                if let error = model.errors[id] { RowError(message: error) }
            }
            .padding(.leading, 56)
            .padding(.trailing, SettingsMetrics.rowInset)
            .padding(.bottom, 14)
        }
    }

    @ViewBuilder private var action: some View {
        if step.step == .templates {
            TemplatePicker(model: model, step: step)
        } else if step.setting != nil {
            BackendPicker(model: model, step: step)
        } else if step.step == .turn_hyphen_on {
            if let turnOn = step.subject.flatMap({ model.turnOns[$0] }) {
                SetupTurnOn(turnOn: turnOn, done: step.done)
            }
        } else if !step.done {
            StepActions(model: model, step: step)
        }
    }
}

struct SetupStepRow: View {
    @ObservedObject var model: SetupViewModel
    let step: SetupStep

    private var id: String { SetupViewModel.id(step) }

    private var prepare: String? {
        guard !step.done, let text = step.prepare, !text.isEmpty else { return nil }
        return text
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                StepMark(done: step.done, optional: step.optional == true)
                StepText(step: step, prominent: false, expanded: true)
                if !step.done, prepare == nil { button }
                StepTags(model: model, step: step)
            }
            if let prepare {
                PreparationView(model: model, step: step, text: prepare)
                    .padding(.leading, 28)
                    .padding(.top, 4)
            }
            if let app = model.appReviews[id] {
                AppReview(model: model, step: step, app: app).padding(.leading, 28)
            }
            if let error = model.errors[id] {
                RowError(message: error).padding(.leading, 28)
            }
        }
        .padding(.leading, SettingsMetrics.rowInset + 20)
        .padding(.trailing, SettingsMetrics.rowInset)
        .padding(.vertical, 8)
    }

    @ViewBuilder private var button: some View {
        if let show = step.actions?.first(where: { $0.name == .show }), let name = step.subject {
            Button(show.label) { model.openRoutine(.automation(name)) }
        } else {
            StepActions(model: model, step: step)
        }
    }
}

struct StepActions: View {
    @ObservedObject var model: SetupViewModel
    let step: SetupStep

    var body: some View {
        let busy = model.working.contains(SetupViewModel.id(step))
        HStack(spacing: 8) {
            if busy, step.actions?.contains(where: { $0.name == .sign_hyphen_in }) == true {
                Text("Finish in your browser.").font(.subheadline).foregroundStyle(.secondary)
            }
            ForEach((step.actions ?? []).filter { $0.name != .review && $0.name != .show }, id: \.name) { action in
                Button(action.label) { model.take(step, action) }
                    .disabled(busy || model.granter.granting != nil)
                    .help(action.help ?? "")
            }
            if let permission = step.subject, let note = model.granter.notes[permission] {
                Text(note).font(.subheadline).fixedSize(horizontal: false, vertical: true)
            }
        }
    }
}

struct AppReview: View {
    @ObservedObject var model: SetupViewModel
    let step: SetupStep
    let app: Components.Schemas.AppView

    var body: some View {
        let busy = model.working.contains(SetupViewModel.id(step))
        VStack(alignment: .leading, spacing: 8) {
            SettingsCard(nested: true) { AppScriptRows(app: app) }
            if let action = step.actions?.first(where: { $0.review == true }) {
                HStack {
                    if busy { ProgressView().controlSize(.small) }
                    Spacer()
                    Button("Cancel") { model.cancelReview(step) }
                    Button(action.confirm?.title ?? action.label) { model.confirmReviewed(step, action) }
                        .buttonStyle(.borderedProminent)
                        .disabled(busy)
                }
            }
        }
    }
}

struct StepText: View {
    let step: SetupStep
    let prominent: Bool
    let expanded: Bool

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(step.title).font(prominent ? .title3.weight(.semibold) : .headline)
            Text(step.status)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .lineLimit(expanded ? nil : 1)
                .fixedSize(horizontal: false, vertical: expanded)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .copyMenu(CopyItem(title: "Copy Status", text: step.status))
    }
}

struct StepTags: View {
    @ObservedObject var model: SetupViewModel
    let step: SetupStep

    var body: some View {
        if model.working.contains(SetupViewModel.id(step)) {
            ProgressView().controlSize(.small)
        } else if step.done {
            Tag(text: "Done", tint: .green)
        } else if step.optional == true {
            Tag(text: "Optional")
        }
    }
}

struct SignInButton: View {
    @ObservedObject var model: SetupViewModel
    let step: SetupStep
    let action: Action

    var body: some View {
        let busy = model.working.contains(SetupViewModel.id(step))
        HStack(spacing: 10) {
            if busy {
                Text("Finish in your browser.").font(.subheadline).foregroundStyle(.secondary)
            }
            Button(action.label) { model.take(step, action) }
                .disabled(busy)
        }
    }
}

struct StepMark: View {
    let done: Bool
    var optional = false

    var body: some View {
        ZStack {
            if done {
                Image(systemName: "checkmark.circle.fill")
                    .font(.system(size: 20))
                    .foregroundStyle(.green)
            } else {
                Circle()
                    .strokeBorder(
                        optional ? Color.secondary : Color.accentColor,
                        style: StrokeStyle(lineWidth: 1.5, dash: optional ? [3, 2.5] : []))
            }
        }
        .frame(width: 20, height: 20)
        .accessibilityLabel(done ? "Done" : optional ? "Optional, not done" : "Not done")
    }
}

struct TemplatePicker: View {
    @ObservedObject var model: SetupViewModel
    let step: SetupStep

    var body: some View {
        if model.templates != nil {
            if !model.allProjects.isEmpty { ProjectPicker(model: model) }
            let offered = model.offered
            if !offered.isEmpty {
                SettingsCard(nested: true) {
                    ForEach(Array(offered.enumerated()), id: \.element.id) { index, template in
                        if index > 0 { Divider().padding(.leading, 12) }
                        TemplateRow(model: model, template: template)
                    }
                }
            }
            if model.templates?.isEmpty == true {
                Text("No templates to install.")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
            } else {
                installButton
            }
        } else if model.errors[SetupViewModel.id(step)] == nil {
            ProgressView().controlSize(.small)
        }
    }

    private var installButton: some View {
        HStack {
            Spacer()
            Button("Install Selected") { model.install(step) }
                .keyboardShortcut(.defaultAction)
                .disabled(
                    model.offered.allSatisfy { !model.chosen.contains($0.id) }
                        || model.working.contains(SetupViewModel.id(step)))
        }
    }
}

struct ProjectPicker: View {
    @ObservedObject var model: SetupViewModel

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            FlowLayout(spacing: 6) {
                ForEach(model.allProjects, id: \.self) { project in
                    let on = model.projects.contains(project)
                    Button {
                        model.pickProject(project, !on)
                    } label: {
                        Label(project, systemImage: on ? "checkmark" : "plus")
                            .font(.callout.weight(.medium))
                            .padding(.horizontal, 10)
                            .padding(.vertical, 4)
                            .foregroundStyle(on ? Color.white : Color.primary)
                            .background(
                                on ? Color.accentColor : Color.primary.opacity(0.07), in: Capsule()
                            )
                            .contentShape(Capsule())
                    }
                    .buttonStyle(.plain)
                    .accessibilityAddTraits(on ? .isSelected : [])
                }
            }
            Text(
                model.projects.isEmpty
                    ? "Templates for any project are below; pick your projects to see theirs too."
                    : "Showing templates for any project and for the projects picked."
            )
            .font(.subheadline)
            .foregroundStyle(.secondary)
        }
    }
}

struct TemplateRow: View {
    @ObservedObject var model: SetupViewModel
    let template: TemplateInfo

    private var chosen: Bool { model.chosen.contains(template.id) }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Toggle(isOn: Binding(get: { chosen }, set: { model.choose(template.id, $0) })) {
                VStack(alignment: .leading, spacing: 2) {
                    HStack(spacing: 6) {
                        Text(template.name).font(.body.weight(.semibold))
                        Text(template.id).font(.caption.monospaced()).foregroundStyle(.tertiary)
                        if template.installed { Tag(text: "Installed") }
                    }
                    if let description = template.description, !description.isEmpty {
                        Text(description)
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                    ForEach((template.with ?? []).compactMap(\.comesWith), id: \.self) { comesWith in
                        Text(comesWith)
                            .font(.subheadline)
                            .foregroundStyle(.secondary)
                    }
                }
            }
            .toggleStyle(.checkbox)
            .disabled(template.installed)
            if chosen, let params = template.params, !params.isEmpty {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(params, id: \.name) { param in
                        ParamField(param: param, text: model.value(template.id, param.name))
                    }
                }
                .padding(.leading, 22)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
    }
}

struct ParamField: View {
    let param: Components.Schemas.Parameter
    @Binding var text: String

    private var placeholder: String { param.defaultText ?? (param.required ? "Required" : "") }

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 10) {
                HStack(spacing: 2) {
                    Text(param.name).font(.callout)
                    if param.required {
                        Text("*").font(.callout.weight(.bold)).foregroundStyle(.red).help("Required")
                    }
                }
                .frame(width: 120, alignment: .leading)
                if let choices = param._enum, !choices.isEmpty {
                    Picker(param.name, selection: $text) {
                        Text(placeholder.isEmpty ? "Default" : "Default (\(placeholder))").tag("")
                        ForEach(choices, id: \.self) { Text($0).tag($0) }
                    }
                    .labelsHidden()
                    .fixedSize()
                } else {
                    TextField(param.name, text: $text, prompt: Text(placeholder))
                        .labelsHidden()
                        .textFieldStyle(.roundedBorder)
                        .frame(maxWidth: 260)
                }
            }
            if let description = param.description, !description.isEmpty {
                Text(description)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.leading, 130)
            }
        }
    }
}

struct BackendPicker: View {
    @ObservedObject var model: SetupViewModel
    let step: SetupStep

    var body: some View {
        if let backend = model.backend {
            let busy = model.working.contains(SetupViewModel.id(step))
            VStack(alignment: .leading, spacing: 8) {
                Picker(
                    "Backend",
                    selection: Binding(get: { backend.valueText }, set: { model.setBackend(step, $0) })
                ) {
                    ForEach(backend._enum ?? [], id: \.self) { Text($0).tag($0) }
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .fixedSize()
                .disabled(busy)
                ForEach(model.backendSettings, id: \.key) { setting in
                    SettingRow(
                        setting: setting, label: setting.key, error: nil,
                        set: { model.setBackendSetting(step, setting.key, $0) },
                        reset: { model.setBackendSetting(step, setting.key, nil) }
                    )
                    .disabled(busy)
                }
            }
        } else if model.errors[SetupViewModel.id(step)] == nil {
            ProgressView().controlSize(.small)
        }
    }
}

struct PreparationView: View {
    @ObservedObject var model: SetupViewModel
    let step: SetupStep
    let text: String

    private var id: String { SetupViewModel.id(step) }
    private var done: Bool { model.prepared.contains(id) }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Label("First, set up \(step.subject ?? "this")", systemImage: "list.number")
                .font(.headline)
            VStack(alignment: .leading, spacing: 6) {
                ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        if let number = line.number {
                            Text(number)
                                .font(.callout.weight(.semibold).monospacedDigit())
                                .foregroundStyle(.secondary)
                                .frame(width: 18, alignment: .trailing)
                        }
                        Text(Self.rich(line.text))
                            .font(.callout)
                            .textSelection(.enabled)
                            .fixedSize(horizontal: false, vertical: true)
                    }
                }
            }
            HStack(spacing: 12) {
                Toggle(
                    "I've done this",
                    isOn: Binding(
                        get: { done },
                        set: { on in
                            if on { model.prepared.insert(id) } else { model.prepared.remove(id) }
                        })
                )
                .toggleStyle(.checkbox)
                Spacer()
                StepActions(model: model, step: step).disabled(!done)
            }
        }
        .padding(12)
        .background(Color.accentColor.opacity(0.07), in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 8, style: .continuous).strokeBorder(Color.accentColor.opacity(0.2)))
    }

    private var lines: [(number: String?, text: String)] {
        text.split(separator: "\n", omittingEmptySubsequences: true).map { raw in
            let line = String(raw)
            if let dot = line.firstIndex(of: "."), line[..<dot].allSatisfy(\.isNumber), !line[..<dot].isEmpty {
                return (String(line[...dot]), line[line.index(after: dot)...].trimmingCharacters(in: .whitespaces))
            }
            return (nil, line)
        }
    }

    private static func rich(_ text: String) -> AttributedString {
        var result =
            (try? AttributedString(
                markdown: text, options: .init(interpretedSyntax: .inlineOnlyPreservingWhitespace)))
            ?? AttributedString(text)
        let plain = String(result.characters)
        guard let detector = try? NSDataDetector(types: NSTextCheckingResult.CheckingType.link.rawValue) else {
            return result
        }
        for match in detector.matches(in: plain, range: NSRange(plain.startIndex..., in: plain)) {
            guard let url = match.url, ["http", "https"].contains(url.scheme?.lowercased() ?? ""),
                let range = Range(match.range, in: plain),
                let start = AttributedString.Index(range.lowerBound, within: result),
                let end = AttributedString.Index(range.upperBound, within: result)
            else { continue }
            result[start..<end].link = url
        }
        return result
    }
}

struct SetupTurnOn: View {
    @ObservedObject var turnOn: TurnOn<HookView>
    let done: Bool

    var body: some View {
        TurnOnReview(summary: nil, turnOn: turnOn)
        if !done, turnOn.review != nil, turnOn.action != nil {
            HStack {
                if turnOn.working { ProgressView().controlSize(.small) }
                Spacer()
                Button(turnOn.confirmTitle) { Task { await turnOn.confirm() } }
                    .buttonStyle(.borderedProminent)
                    .disabled(turnOn.working)
            }
        }
        if let error = turnOn.error { RowError(message: error) }
    }
}
