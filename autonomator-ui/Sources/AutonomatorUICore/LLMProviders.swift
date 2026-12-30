public typealias LLMProviders = Components.Schemas.LLMProvidersView
public typealias LLMProviderRow = Components.Schemas.LLMProviderRow

extension LLMProviders {
    private func saved(_ change: (inout [String]) -> Void) -> String {
        var texts = list.map(\.text)
        change(&texts)
        return texts.joined(separator: ", ")
    }

    public func adding(_ name: String) -> String { saved { $0.append(name) } }

    public func removing(_ index: Int) -> String { saved { $0.remove(at: index) } }

    public func swapping(_ index: Int, _ other: Int) -> String { saved { $0.swapAt(index, other) } }

    public func changing(_ index: Int, model: String?, effort: String?) -> String {
        let choices = [("model", model), ("effort", effort)].compactMap { key, value in
            value.flatMap { $0.isEmpty ? nil : "\(key)=\($0)" }
        }
        return saved { $0[index] = ([list[index].name] + choices).joined(separator: " ") }
    }

    public var saidOnItsRow: Bool {
        list.contains { $0.runsOn && !(($0.problems ?? []) + ($0.cantDo ?? [])).isEmpty }
    }
}
