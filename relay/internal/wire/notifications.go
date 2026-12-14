package wire

import "time"

const WindowCommand = "notifications window"

type Window struct {
	Notifications []Notification `json:"notifications"`
	Count         int            `json:"count"`
	Waiting       int            `json:"waiting"`
}

type Notification struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	Source string    `json:"source"`
	Title  string    `json:"title"`
	Body   string    `json:"body,omitempty"`
	Action string    `json:"action"`
	Hook   string    `json:"routine,omitempty"`
	Run    string    `json:"run,omitempty"`
	Urgent bool      `json:"urgent,omitempty"`
}
