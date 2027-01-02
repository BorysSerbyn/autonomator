package occurrence

import "time"

type ListensTo struct {
	Schedule Schedule `json:"schedule,omitempty"`
	Stream   string   `json:"stream,omitempty"`
	Type     string   `json:"type,omitempty"`
	Expect   Schedule `json:"expect,omitempty"`
}

type OnSince struct {
	ListensTo
	Since time.Time `json:"since"`
}
