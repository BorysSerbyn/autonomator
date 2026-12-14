package wire

import "github.com/BorysSerbyn/autonomator/core/serve"

type (
	Message   = serve.Message[RunStatus, Notification]
	Client    = serve.Client[RunStatus, Notification]
	LinkState = serve.LinkState[RunStatus, Notification]
)
