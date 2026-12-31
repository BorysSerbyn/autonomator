import Combine
import Foundation

public typealias ProviderView = Components.Schemas.ProviderView
public typealias ProviderOffer = Components.Schemas.ProviderOfferView
public typealias ProviderSetting = Components.Schemas.ProviderSetting
public typealias ProviderInstall = Components.Schemas.ProviderInstall
public typealias ServerTried = Components.Schemas.ServerTriedView

@MainActor
public final class AddProvider: ObservableObject, Identifiable {
    public enum Doing: Sendable { case looking, checking, signingIn, adding, installing }

    @Published public private(set) var offers: [ProviderOffer]?
    @Published public private(set) var offer: ProviderOffer?
    @Published public private(set) var tried: ServerTried?
    @Published public private(set) var install: ProviderInstall?
    @Published public private(set) var doing: Doing?
    @Published public private(set) var error: String?
    @Published public var name = ""
    @Published public var url = "" { didSet { if url != oldValue { tried = nil } } }
    @Published public var answers: [String: String] = [:]
    let cli: CLI
    private let added: (_ name: String, _ signIn: Action?) -> Void
    private var suggestedName = ""
    private var installing: Following?

    public init(cli: CLI, added: @escaping (_ name: String, _ signIn: Action?) -> Void) {
        self.cli = cli
        self.added = added
    }

    deinit { installing?.stop() }

    public func look() async {
        (doing, error) = (.looking, nil)
        let looked = await cli.background { $0.providersOffers() }
        doing = nil
        switch looked {
        case .success(let found):
            let offers = found.filter { $0.canAdd || $0.nameTaken == true }
            self.offers = offers
            if let asked = offer {
                offer = offers.first { $0.title == asked.title } ?? asked
            } else if let first = offers.first(where: { $0.suggested == true }) {
                await ask(first)
            }
        case .failure(let failure): error = failure.message
        }
    }

    public func ask(_ offer: ProviderOffer) async {
        (self.offer, tried, install, error, answers) = (offer, nil, nil, nil, [:])
        suggestedName = offer.name ?? ""
        (name, url) = (suggestedName, offer.url ?? "")
        if isAServer, !isInstalledHere, !url.isEmpty { await tryServer() }
    }

    public var isAServer: Bool {
        guard let offer else { return false }
        return offer.asksURL == true || offer.settings.contains { $0.needed == true }
    }

    public var isNamed: Bool { offer?.asksURL == true || offer?.url?.isEmpty == false }
    public var isInstalledHere: Bool { offer?.steps?.isEmpty == false }
    public var needsKey: Bool { offer?.needsKey == true || tried?.needsKey == true }

    public var asked: [ProviderSetting] {
        ((isAServer ? tried?.settings : offer?.settings) ?? []).filter { $0.askedAs != nil }
    }

    public func answer(to setting: ProviderSetting) -> String {
        setting.askedAs.flatMap { answers[$0] } ?? setting.valueText
    }

    public var ready: Bool {
        doing == nil && offer?.canAdd == true && (!isNamed || !trimmed(name).isEmpty) && (!isAServer || tried != nil)
    }

    public var nameProblem: String? { name == tried?.name ? tried?.nameProblem : nil }

    public func tryServer() async {
        let (url, name) = (trimmed(url), trimmed(name))
        guard doing == nil, !url.isEmpty else { return }
        let named = name != suggestedName || offer?.name != nil
        (doing, error) = (.checking, nil)
        let answered = await cli.background { $0.providersTry(url, name: named && !name.isEmpty ? name : nil) }
        doing = nil
        switch answered {
        case .success(let tried):
            if !named { (self.name, suggestedName) = (tried.name, tried.name) }
            self.tried = tried
        case .failure(let failure): error = failure.message
        }
    }

    public func signIn() async {
        guard doing == nil, let signIn = offer?.signIn else { return }
        (doing, error) = (.signingIn, nil)
        let failure = await cli.background { $0.signIn(signIn) }
        await look()
        error = failure?.message ?? error
    }

    public func add() async {
        guard ready, let offer else { return }
        let named = isNamed ? ["--name", trimmed(name)] : []
        let given = asked.flatMap { setting -> [String] in
            guard let flag = setting.askedAs, let answer = answers[flag] else { return [] }
            return [flag, answer]
        }
        let command = (tried?.add ?? offer.add ?? []) + named + given
        (doing, error) = (.adding, nil)
        let result = await cli.background { $0.call(ProviderView.self, command) }
        doing = nil
        switch result {
        case .success(let provider):
            added(provider.name, needsKey ? provider.signIn.actions.first { $0.name == .sign_hyphen_in } : nil)
        case .failure(let failure): error = failure.message
        }
    }

    public func installAndAdd() {
        guard doing == nil, let command = offer?.add else { return }
        (doing, error) = (.installing, nil)
        installing = Following.started(
            cli: cli, arguments: command, again: false
        ) { [weak self] (pushed: Result<ProviderInstall, CLI.Failure>) in
            self?.installed(pushed)
        }
    }

    private func installed(_ pushed: Result<ProviderInstall, CLI.Failure>) {
        guard doing == .installing else { return }
        switch pushed {
        case .success(let install):
            self.install = install
            if install.done { added(install.name, nil) }
            if install.done || install.failed { doing = nil }
        case .failure(let failure): (doing, error) = (nil, failure.message)
        }
    }

    public func close() { installing?.stop() }

    private func trimmed(_ text: String) -> String { text.trimmingCharacters(in: .whitespaces) }
}
