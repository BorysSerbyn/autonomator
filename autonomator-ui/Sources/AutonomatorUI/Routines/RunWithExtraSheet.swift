import AutonomatorUICore
import SwiftUI

struct ExtraField: View {
    let extra: Components.Schemas.ExtraView
    @Binding var text: String
    var optional = false

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(optional ? "\(extra.title) (optional)" : extra.title).font(.subheadline.weight(.semibold))
            TextEditor(text: $text)
                .font(.callout)
                .autocorrectionDisabled()
                .frame(minHeight: 90)
                .padding(4)
                .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(Color.primary.opacity(0.15)))
            Text(extra.note)
                .font(.subheadline)
                .foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}

struct RunWithExtraSheet: View {
    @ObservedObject var model: RoutineModel
    let extra: Components.Schemas.ExtraView
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(model.name).font(.headline)
            ExtraField(extra: extra, text: $model.extraText)
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }
                    .keyboardShortcut(.cancelAction)
                Group {
                    Button(model.detail?.action("dry-run")?.label ?? "Dry Run") { start(dryRun: true) }
                        .offered(
                            model.can("dry-run"), on: model.detail,
                            help: "Run it this way with every write intercepted: nothing is posted or changed")
                    Button("Run") { start(dryRun: false) }
                        .keyboardShortcut(.defaultAction)
                        .offered(model.can("run"), on: model.detail, help: "Run it this way now, in the background")
                }
                .disabled(!model.extraGiven)
            }
        }
        .padding(20)
        .frame(width: 520)
    }

    private func start(dryRun: Bool) {
        model.runWithExtra(dryRun: dryRun)
        dismiss()
    }
}
