public typealias LLMProviders = Components.Schemas.LLMProvidersView
public typealias LLMProviderRow = Components.Schemas.LLMProviderRow

extension LLMProviderRow {
    public func action(_ name: Action.namePayload) -> Action? { actions.first { $0.name == name } }
}
