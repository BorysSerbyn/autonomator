package secrets

func Default(service string) Store { return CredentialManager{Service: service} }

const StoreName = "Windows Credential Manager"
