extension [Components.Schemas.Section] {
    public func named(_ name: Components.Schemas.Section.namePayload) -> Components.Schemas.Section? {
        first { $0.name == name }
    }
}
