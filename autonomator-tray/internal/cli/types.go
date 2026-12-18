package cli

import "github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"

const SupportedSchemaVersion = 4

func DisplayTitle(n contract.ListedNotification) string {
	if n.Remote == "" {
		return n.Title
	}
	return n.Remote + ": " + n.Title
}
