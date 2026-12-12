import AutonomatorUICore
import SwiftUI

extension View {
    func offered(_ offered: Bool, on row: (any RemoteRow)?, help: String = "") -> some View {
        let remote = !offered && row?.isRemote == true
        return disabled(!offered).help(remote ? row?.doneOnRemote ?? help : help)
    }
}

struct StateToggle: View {
    let row: any Actionable
    @ObservedObject var pending: PendingAction
    let turnOnHelp: String
    let pauseHelp: String
    let resumeHelp: String
    let turnOn: () -> Void
    let setPaused: (Bool) -> Void

    var body: some View {
        if let action = row.action("turn-on") {
            Button(action: turnOn) {
                PendingLabel(pending: pending, actions: ["turn-on"], title: action.label, systemImage: "power")
            }
            .buttonStyle(.borderedProminent)
            .help(turnOnHelp)
        } else if let action = row.action("resume") {
            Button {
                setPaused(false)
            } label: {
                PendingLabel(pending: pending, actions: ["resume"], title: action.label, systemImage: "play.fill")
            }
            .help(resumeHelp)
        } else {
            Button {
                setPaused(true)
            } label: {
                PendingLabel(
                    pending: pending, actions: ["pause"], title: row.action("pause")?.label ?? "Pause",
                    systemImage: "pause.fill")
            }
            .offered(row.can("pause"), on: row, help: pauseHelp)
        }
    }
}

struct RowsCard<Row, RowView: View>: View {
    let rows: [Row]
    var dividerInset: CGFloat = 38
    @ViewBuilder let row: (Row) -> RowView

    var body: some View {
        SettingsCard {
            ForEach(rows.indices, id: \.self) { index in
                if index > 0 { Divider().padding(.leading, dividerInset) }
                row(rows[index])
            }
        }
    }
}

struct RemoteSectionsView<Row: RemoteRow, RowView: View>: View {
    let sections: [RemoteSection<Row>]
    let status: RunStatus?
    var dividerInset: CGFloat = 38
    @ViewBuilder let row: (Row) -> RowView

    var body: some View {
        ForEach(sections.indices, id: \.self) { index in
            let section = sections[index]
            VStack(alignment: .leading, spacing: 2) {
                Text(section.remote ?? "").font(.headline)
                Text(section.stateText(status)).font(.subheadline).foregroundStyle(.secondary)
            }
            .padding(.top, 6)
            RowsCard(rows: section.rows, dividerInset: dividerInset, row: row)
        }
    }
}
