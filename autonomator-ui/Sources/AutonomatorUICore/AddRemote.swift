import Combine
import Foundation

@MainActor
public final class AddRemote: ObservableObject, Identifiable {
    @Published public var name = ""
    @Published public var destination = ""
    @Published public var command = ""
    @Published public private(set) var connecting = false
    @Published public private(set) var error: String?
    @Published public private(set) var added: RemoteAdded?
    let cli: CLI

    public init(cli: CLI) { self.cli = cli }

    public var ready: Bool { !connecting && !trimmed(name).isEmpty && !trimmed(destination).isEmpty }

    public func add() async {
        guard ready else { return }
        connecting = true
        error = nil
        let (name, destination, command) = (trimmed(name), trimmed(destination), trimmed(command))
        let result = await cli.background {
            $0.remotesAdd(name, destination: destination, command: command.isEmpty ? nil : command)
        }
        connecting = false
        switch result {
        case .success(let added): self.added = added
        case .failure(let failure): error = failure.message
        }
    }

    private func trimmed(_ text: String) -> String { text.trimmingCharacters(in: .whitespaces) }
}
