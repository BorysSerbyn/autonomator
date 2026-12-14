package wire

const WindowCommand = "notifications window"

type Window struct {
	Notifications []Notification `json:"notifications"`
	Count         int            `json:"count"`
	Waiting       int            `json:"waiting"`
}
