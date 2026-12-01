package secrets

// Default is the platform's secrets store: Windows Credential Manager.
func Default(service string) Store { return CredentialManager{Service: service} }

// StoreName is what Default is called, for messages.
const StoreName = "Windows Credential Manager"
