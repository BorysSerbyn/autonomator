package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

func svgIcon(name, path string) fyne.Resource {
	return theme.NewThemedResource(svg(name, path))
}

func svg(name, path string) fyne.Resource {
	return fyne.NewStaticResource(name+".svg", []byte(
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#000000" d="`+path+`"/></svg>`))
}

var (
	ClockIcon          = svgIcon("clock", "M11.99 2C6.47 2 2 6.48 2 12s4.47 10 9.99 10C17.52 22 22 17.52 22 12S17.52 2 11.99 2zM12 20c-4.42 0-8-3.58-8-8s3.58-8 8-8 8 3.58 8 8-3.58 8-8 8zm.5-13H11v6l5.25 3.15.75-1.23-4.5-2.67z")
	BoltIcon           = svgIcon("bolt", "M7 2v11h3v9l7-12h-4l4-8z")
	BellIcon           = svgIcon("bell", "M12 22c1.1 0 2-.9 2-2h-4c0 1.1.89 2 2 2zm6-6v-5c0-3.07-1.64-5.64-4.5-6.32V4c0-.83-.67-1.5-1.5-1.5s-1.5.67-1.5 1.5v.68C7.63 5.36 6 7.92 6 11v5l-2 2v1h16v-1l-2-2z")
	ChecklistIcon      = svgIcon("checklist", "M22 7h-9v2h9V7zm0 8h-9v2h9v-2zM5.54 11L2 7.46l1.41-1.41 2.12 2.12 4.24-4.24 1.41 1.41L5.54 11zm0 8L2 15.46l1.41-1.41 2.12 2.12 4.24-4.24 1.41 1.41L5.54 19z")
	DownloadCircleIcon = svgIcon("download-circle", "M12 4c4.41 0 8 3.59 8 8s-3.59 8-8 8-8-3.59-8-8 3.59-8 8-8m0-2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zm1 10V8h-2v4H8l4 4 4-4h-3z")
	ChevronLeftIcon    = svgIcon("chevron-left", "M14.71 6.71a1 1 0 0 0-1.41 0L8.71 11.3a1 1 0 0 0 0 1.41l4.59 4.59a1 1 0 1 0 1.41-1.41L10.83 12l3.88-3.88a1 1 0 0 0 0-1.41z")
	ChevronRightIcon   = theme.NewThemedResource(chevronRight)
	chevronRight       = svg("chevron-right", "M9.29 6.71a1 1 0 0 0 0 1.41L13.17 12l-3.88 3.88a1 1 0 1 0 1.41 1.41l4.59-4.59a1 1 0 0 0 0-1.41L10.7 6.7a1 1 0 0 0-1.41.01z")
	GraphIcon          = svgIcon("graph", "M22 11V3h-7v3H9V3H2v8h7V8h2v10h4v3h7v-8h-7v3h-2V8h2v3z")
	waveIcon           = svgIcon("wave", "M7 18h2V6H7v12zm4 4h2V2h-2v20zm-8-8h2v-4H3v4zm12 4h2V6h-2v12zm4-8v4h2v-4h-2z")
	keyIcon            = svgIcon("key", "M12.65 10C11.83 7.67 9.61 6 7 6c-3.31 0-6 2.69-6 6s2.69 6 6 6c2.61 0 4.83-1.67 5.65-4H17v4h4v-4h2v-4H12.65zM7 14c-1.1 0-2-.9-2-2s.9-2 2-2 2 .9 2 2-.9 2-2 2z")
	plugIcon           = svgIcon("plug", "M16.01 7L16 3h-2v4h-4V3H8v4h-.01C7 6.99 6 7.99 6 8.99v5.49L9.5 18v3h5v-3l3.5-3.51v-5.5c0-1-1-2-1.99-1.99z")
	lockIcon           = svgIcon("lock", "M18 8h-1V6c0-2.76-2.24-5-5-5S7 3.24 7 6v2H6c-1.1 0-2 .9-2 2v10c0 1.1.9 2 2 2h12c1.1 0 2-.9 2-2V10c0-1.1-.9-2-2-2zm-6 9c-1.1 0-2-.9-2-2s.9-2 2-2 2 .9 2 2-.9 2-2 2zm3.1-9H8.9V6c0-1.71 1.39-3.1 3.1-3.1 1.71 0 3.1 1.39 3.1 3.1v2z")
	windowIcon         = svgIcon("window", "M19 4H5c-1.11 0-2 .9-2 2v12c0 1.1.89 2 2 2h14c1.1 0 2-.9 2-2V6c0-1.1-.89-2-2-2zm0 14H5V8h14v10z")
	linkIcon           = svgIcon("link", "M3.9 12c0-1.71 1.39-3.1 3.1-3.1h4V7H7c-2.76 0-5 2.24-5 5s2.24 5 5 5h4v-1.9H7c-1.71 0-3.1-1.39-3.1-3.1zM8 13h8v-2H8v2zm9-6h-4v1.9h4c1.71 0 3.1 1.39 3.1 3.1s-1.39 3.1-3.1 3.1h-4V17h4c2.76 0 5-2.24 5-5s-2.24-5-5-5z")
	circleIcon         = svgIcon("circle", "M12 2C6.47 2 2 6.47 2 12s4.47 10 10 10 10-4.47 10-10S17.53 2 12 2z")
	chevronDown        = svg("chevron-down", "M6.71 9.29a1 1 0 0 1 1.41 0L12 13.17l3.88-3.88a1 1 0 1 1 1.41 1.41l-4.59 4.59a1 1 0 0 1-1.41 0L6.7 10.7a1 1 0 0 1 .01-1.41z")
)

func chevron(open bool) fyne.CanvasObject {
	res := chevronRight
	if open {
		res = chevronDown
	}
	return sized(16, widget.NewIcon(theme.NewColoredResource(res, theme.ColorNamePlaceHolder)))
}

var hookIcons = map[string]fyne.Resource{"clock": ClockIcon, "bolt": BoltIcon}

func hookIcon(icon string) fyne.Resource { return hookIcons[icon] }

func graphIcon(name string) fyne.Resource {
	switch name {
	case "home":
		return theme.HomeIcon()
	case "clock":
		return ClockIcon
	case "bolt":
		return BoltIcon
	case "wave":
		return waveIcon
	case "search":
		return theme.SearchIcon()
	case "gear":
		return theme.SettingsIcon()
	case "eye":
		return theme.VisibilityIcon()
	case "key":
		return keyIcon
	case "plug":
		return plugIcon
	case "lock":
		return lockIcon
	case "window":
		return windowIcon
	case "server":
		return theme.ComputerIcon()
	case "link":
		return linkIcon
	case "history":
		return theme.HistoryIcon()
	}
	return circleIcon
}
