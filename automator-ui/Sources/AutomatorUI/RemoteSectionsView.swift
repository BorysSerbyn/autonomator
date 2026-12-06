import AutomatorUICore
import SwiftUI

extension View {
    func offered(_ offered: Bool, on row: (any RemoteRow)?, help: String = "") -> some View {
        let remote = !offered && row?.isRemote == true
        return disabled(!offered).help(remote ? row?.doneOnRemote ?? help : help)
    }
}

struct StateToggle: View {
    let row: any Actionable
    let enabled: Bool
    @ObservedObject var pending: PendingAction
    let turnOnHelp: String
    let pauseHelp: String
    let resumeHelp: String
    let turnOn: () -> Void
    let setPaused: (Bool) -> Void

    var body: some View {
        if row.can("turn-on") {
            Button(action: turnOn) { Label("Turn On…", systemImage: "power") }
                .buttonStyle(.borderedProminent)
                .help(turnOnHelp)
        } else if row.can("pause") || (enabled && !row.can("resume")) {
            Button {
                setPaused(true)
            } label: {
                PendingLabel(pending: pending, actions: ["pause"], title: "Pause", systemImage: "pause.fill")
            }
            .offered(row.can("pause"), on: row, help: pauseHelp)
        } else {
            Button {
                setPaused(false)
            } label: {
                PendingLabel(pending: pending, actions: ["resume"], title: "Resume", systemImage: "play.fill")
            }
            .offered(row.can("resume"), on: row, help: resumeHelp)
        }
    }
}

struct DoneOnRemote: View {
    let row: (any RemoteRow)?

    var body: some View {
        if let row {
            SettingsCard {
                Text(row.doneOnRemote).foregroundStyle(.secondary).frame(maxWidth: .infinity).padding(24)
            }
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
                Text(section.stateText(status, when: Formats.when)).font(.subheadline).foregroundStyle(.secondary)
            }
            .padding(.top, 6)
            RowsCard(rows: section.rows, dividerInset: dividerInset, row: row)
        }
    }
}
