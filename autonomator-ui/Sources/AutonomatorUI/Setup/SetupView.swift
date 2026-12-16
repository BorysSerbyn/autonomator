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
                ForEach(model.problems, id: \.text) { problem in
                    SettingsCard { SetupProblemView(model: model, problem: problem) }
                }
            }
            .padding(20)
            .frame(maxWidth: 760)
            .frame(maxWidth: .infinity)
        }
        .background(Color(nsColor: .windowBackgroundColor))
        .frame(minWidth: 560, idealWidth: 640, minHeight: 420, idealHeight: 680)
    }

    private var done: Bool { model.loaded && model.loadError == nil && model.problems.isEmpty }

    private var header: some View {
        HStack(alignment: .center, spacing: 12) {
            Image(systemName: done ? "checkmark.seal.fill" : "checklist")
                .font(.system(size: 28))
                .foregroundStyle(done ? Color.green : Color.accentColor)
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
        if done { return "Everything is set up." }
        return model.problems.count == 1 ? "1 thing to set up." : "\(model.problems.count) things to set up."
    }
}

struct SetupProblemView: View {
    @ObservedObject var model: SetupViewModel
    let problem: SetupProblem

    private var busy: Bool { model.working.contains(problem.text) }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(problem.text)
                .font(.headline)
                .fixedSize(horizontal: false, vertical: true)
                .copyMenu(CopyItem(title: "Copy Problem", text: problem.text))
            if let fix = problem.fix, !fix.isEmpty {
                Text(fix)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
            }
            ForEach(problem.actions.compactMap(\.setting), id: \.self) { key in
                if let setting = model.settings.first(where: { $0.key == key }) {
                    SettingRow(
                        setting: setting, label: setting.key, error: nil,
                        set: { model.set(problem, key, $0) }, reset: { model.set(problem, key, nil) }
                    )
                    .disabled(busy)
                }
            }
            HStack(spacing: 8) {
                ForEach(problem.actions.filter { $0.setting == nil }, id: \.command) { action in
                    Button(action.label) { model.take(problem, action) }
                        .disabled(busy || model.granter.granting != nil)
                        .help(action.help ?? "")
                }
                if busy { ProgressView().controlSize(.small) }
                if let permission = problem.actions.first(where: { $0.name == .allow })?.command.last,
                    let note = model.granter.notes[permission]
                {
                    Text(note).font(.subheadline).fixedSize(horizontal: false, vertical: true)
                }
            }
            if let error = model.errors[problem.text] { RowError(message: error) }
        }
        .padding(SettingsMetrics.rowInset)
    }
}
