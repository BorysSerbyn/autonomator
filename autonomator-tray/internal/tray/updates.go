package tray

import "github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"

func updatesItem(s *contract.UpdateStatus) MenuItem {
	text := "Manage Updates…"
	if s != nil && s.Note != "" {
		text += " (" + s.Note + ")"
	}
	return MenuItem{Text: text, Action: Action{Kind: ShowWindow, Window: Window{Kind: UpdatesWindow}}}
}
