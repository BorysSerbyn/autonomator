import AutonomatorApp
import SwiftUI

struct TodayPage: View {
    let core: Core
    @State private var count = "Counting your automations…"

    var body: some View {
        VStack(alignment: .leading) {
            Text("Today").font(.title2)
            Text(count)
        }
        .padding()
        .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .task {
            for await line in core.follow("automations", "list", "--watch") {
                do {
                    let automations = try JSONSerialization.jsonObject(with: line.get()) as? [Any]
                    count = "\(automations?.count ?? 0) automations"
                } catch {
                    count = error.localizedDescription
                }
            }
        }
    }
}

struct AboutPage: View {
    let core: Core
    @State private var version = ""

    var body: some View {
        Text(version).padding().frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading).task {
            do {
                version = String(decoding: try await core.ask("version"), as: UTF8.self)
            } catch {
                version = error.localizedDescription
            }
        }
    }
}
