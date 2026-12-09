package secrets

func Default(service string) Store { return SecretService{Service: service} }

const StoreName = "the Secret Service keyring"
