module github.com/BorysSerbyn/autonomator/relay

go 1.27.4

require (
	github.com/BorysSerbyn/autonomator/core v0.0.0
	go.yaml.in/yaml/v3 v3.0.6
	golang.org/x/crypto v0.60.0
)

require golang.org/x/sys v0.50.0 // indirect

replace github.com/BorysSerbyn/autonomator/core => ../core
