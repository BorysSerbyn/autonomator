import AutonomatorUICore
import SwiftUI

struct AddRemoteSheet: View {
    @ObservedObject var adding: AddRemote
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if let added = adding.added {
                done(added)
            } else {
                form
            }
        }
        .padding(20)
        .frame(width: 520)
        .interactiveDismissDisabled(adding.connecting)
    }

    @ViewBuilder private var form: some View {
        Text("Add a remote").font(.title3.weight(.semibold))
        SettingsCard(nested: true) {
            field("Name", "What it's called here.", text: $adding.name)
            Divider().padding(.leading, SettingsMetrics.rowInset)
            field("Address", "As you'd give it to `ssh`.", prompt: "user@host", text: $adding.destination)
            Divider().padding(.leading, SettingsMetrics.rowInset)
            field(
                "Command (optional)", "Only if an SSH session doesn't find `\(AppInfo.command)` there by itself.",
                prompt: AppInfo.command, text: $adding.command)
        }
        .disabled(adding.connecting)
        if let error = adding.error { RowError(message: error) }
        HStack {
            if adding.connecting {
                ProgressView().controlSize(.small)
                Text("Connecting…").font(.subheadline).foregroundStyle(.secondary)
            }
            Spacer()
            Button("Cancel") { dismiss() }
                .keyboardShortcut(.cancelAction)
                .disabled(adding.connecting)
            Button("Add") { Task { await adding.add() } }
                .keyboardShortcut(.defaultAction)
                .disabled(!adding.ready)
        }
    }

    private func field(
        _ label: String, _ about: LocalizedStringKey, prompt: String = "", text: Binding<String>
    ) -> some View {
        HStack(alignment: .center, spacing: 16) {
            VStack(alignment: .leading, spacing: 3) {
                Text(label)
                Text(about)
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            TextField(label, text: text, prompt: Text(prompt))
                .labelsHidden()
                .textFieldStyle(.roundedBorder)
                .autocorrectionDisabled()
                .frame(width: 220)
        }
        .padding(.horizontal, SettingsMetrics.rowInset)
        .padding(.vertical, 10)
    }

    @ViewBuilder private func done(_ added: RemoteAdded) -> some View {
        Text("\(added.name) is added").font(.title3.weight(.semibold))
        if let state = added.stateText {
            Label {
                Text(state)
            } icon: {
                Image(systemName: "checkmark.circle.fill").foregroundStyle(.green)
            }
        }
        SettingsCard(nested: true) {
            VStack(alignment: .leading, spacing: 6) {
                Text("Limit what your key can do there")
                Text("On the remote, put this before your key's line in `~/.ssh/authorized_keys`:")
                    .font(.subheadline)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Text(added.authorizedKeys)
                    .font(.callout.monospaced())
                    .textSelection(.enabled)
                    .fixedSize(horizontal: false, vertical: true)
                    .withCopyButton(added.authorizedKeys)
            }
            .padding(.horizontal, SettingsMetrics.rowInset)
            .padding(.vertical, 12)
        }
        HStack {
            Spacer()
            Button("Done") { dismiss() }
                .keyboardShortcut(.defaultAction)
        }
    }
}
