import AutonomatorUICore
import SwiftUI

struct SetupView: View {
    @ObservedObject var model: SetupViewModel

    var body: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 14) {
                header
                if let error = model.loadError {
                    Banner(
                        title: "Couldn't read setup", message: error, systemImage: "xmark.octagon.fill", tint: .red)
                }
                if !model.problems.isEmpty {
                    SettingsCard {
                        ForEach(Array(model.problems.enumerated()), id: \.element.text) { index, problem in
                            if index > 0 { Divider().padding(.leading, SettingsMetrics.rowInset) }
                            SetupRow(model: model, granter: model.granter, problem: problem)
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
        .sheet(item: $model.adding) { AddProviderSheet(adding: $0) }
    }

    private var done: Bool { model.loadError == nil && model.problems.isEmpty }

    private var header: some View {
        HStack(alignment: .center, spacing: 12) {
            Image(systemName: done ? "checkmark.seal.fill" : "checklist")
                .font(.system(size: 28))
                .foregroundStyle(done ? Color.green : Color.accentColor)
                .frame(width: 36)
            VStack(alignment: .leading, spacing: 2) {
                Text("Setup").font(.title2.weight(.semibold))
                if model.loadError == nil {
                    Text(subtitle).font(.subheadline).foregroundStyle(.secondary)
                }
            }
            Spacer()
            Button(action: model.checkAgain) {
                Label("Check Again", systemImage: "arrow.clockwise")
            }
            .help("Read where setup stands again")
        }
    }

    private var subtitle: String {
        if done { return "Everything is set up." }
        return model.problems.count == 1 ? "1 thing to set up." : "\(model.problems.count) things to set up."
    }
}

struct SetupRow: View {
    @ObservedObject var model: SetupViewModel
    @ObservedObject var granter: PermissionGranter
    let problem: SetupStep

    private var busy: Bool { model.working.contains(problem.work) }

    private var permission: String? { problem.button.flatMap { $0.name == .allow ? $0.command.last : nil } }

    var body: some View {
        ControlRow(
            about: [problem.detail ?? "", permission.flatMap { granter.notes[$0] } ?? ""],
            error: model.errors[problem.work] ?? permission.flatMap { granter.errors[$0] }
        ) {
            Text(problem.title)
                .font(.headline)
                .fixedSize(horizontal: false, vertical: true)
                .copyMenu(CopyItem(title: "Copy Problem", text: problem.text))
        } control: {
            if busy { ProgressView().controlSize(.small) }
            if let button = problem.button {
                Button(button.label) { model.take(problem, button) }
                    .disabled(busy || permission != nil && granter.granting != nil)
                    .help(button.help ?? "")
                    .accessibilityLabel("\(button.label) \(problem.title)")
            }
        }
        ForEach(problem.actions.compactMap(\.setting), id: \.self) { key in
            if let setting = model.settings.first(where: { $0.key == key }) {
                SettingsCard(nested: true) {
                    SettingRow(
                        setting: setting, label: setting.key, error: nil,
                        set: { model.set(problem, key, $0) }, reset: { model.set(problem, key, nil) }
                    )
                    .disabled(busy)
                }
                .padding([.horizontal, .bottom], 10)
            }
        }
    }
}
