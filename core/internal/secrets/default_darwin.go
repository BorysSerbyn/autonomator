package secrets

func Default(service string) Store { return Keychain{Service: service} }

const StoreName = "the macOS Keychain"
