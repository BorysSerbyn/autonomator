package ui

import "github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"

func wordsOf(sections []contract.Section, name string) contract.Section {
	for _, s := range sections {
		if s.Name == name {
			return s
		}
	}
	return contract.Section{}
}
