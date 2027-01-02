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
	wrenchIcon         = svgIcon("wrench", "M22.7 19l-9.1-9.1c.9-2.3.4-5-1.5-6.9-2-2-5-2.4-7.4-1.3L9 6 6 9 1.6 4.7C.4 7.1.9 10.1 2.9 12.1c1.9 1.9 4.6 2.4 6.9 1.5l9.1 9.1c.4.4 1 .4 1.4 0l2.3-2.3c.5-.4.5-1.1.1-1.4z")
	eyeIcon            = svgIcon("eye", "M12 4.5C7 4.5 2.73 7.61 1 12c1.73 4.39 6 7.5 11 7.5s9.27-3.11 11-7.5c-1.73-4.39-6-7.5-11-7.5zM12 17c-2.76 0-5-2.24-5-5s2.24-5 5-5 5 2.24 5 5-2.24 5-5 5zm0-8c-1.66 0-3 1.34-3 3s1.34 3 3 3 3-1.34 3-3-1.34-3-3-3z")
	slidersIcon        = svgIcon("sliders", "M3 17v2h6v-2H3zM3 5v2h10V5H3zm10 16v-2h8v-2h-8v-2h-2v6h2zM7 9v2H3v2h4v2h2V9H7zm14 4v-2H11v2h10zm-6-4h2V7h4V5h-4V3h-2v6z")
	handIcon           = svgIcon("hand", "M9 11.24V7.5C9 6.12 10.12 5 11.5 5S14 6.12 14 7.5v3.74c1.21-.81 2-2.18 2-3.74C16 5.01 13.99 3 11.5 3S7 5.01 7 7.5c0 1.56.79 2.93 2 3.74zm9.84 4.63l-4.54-2.26c-.17-.07-.35-.11-.54-.11H13v-6c0-.83-.67-1.5-1.5-1.5S10 6.67 10 7.5v10.74l-3.43-.72c-.08-.01-.15-.03-.24-.03-.31 0-.59.13-.79.33l-.79.8 4.94 4.94c.27.27.65.44 1.06.44h6.79c.75 0 1.33-.55 1.44-1.28l.75-5.27c.01-.07.02-.14.02-.2 0-.62-.38-1.16-.91-1.38z")
	personIcon         = svgIcon("person", "M12 2a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM12 11.5c-3.6 0-6 1.8-6 4.6V22h12v-5.900c0-2.800-2.400-4.600-6-4.600z")
	arrowIcon          = svgIcon("arrow", "M12 4l-1.410 1.410L16.170 11H4v2h12.170l-5.580 5.590L12 20l8-8z")
	loopIcon           = svgIcon("loop", "M12 4V1L8 5l4 4V6c3.31 0 6 2.69 6 6 0 1.01-.25 1.97-.7 2.8l1.46 1.46C19.54 15.03 20 13.57 20 12c0-4.42-3.58-8-8-8zm0 14c-3.31 0-6-2.69-6-6 0-1.01.25-1.97.7-2.8L5.24 7.74C4.46 8.97 4 10.43 4 12c0 4.42 3.58 8 8 8v3l4-4-4-4v3z")
	playIcon           = svgIcon("play", "M8 5v14l11-7z")
	windowIcon         = svgIcon("window", "M19 4H5c-1.11 0-2 .9-2 2v12c0 1.1.89 2 2 2h14c1.1 0 2-.9 2-2V6c0-1.1-.89-2-2-2zm0 14H5V8h14v10z")
	chipIcon           = svgIcon("chip", "M15 9H9v6h6V9zm-2 4h-2v-2h2v2zm8-2V9h-2V7c0-1.1-.9-2-2-2h-2V3h-2v2h-2V3H9v2H7c-1.1 0-2 .9-2 2v2H3v2h2v2H3v2h2v2c0 1.1.9 2 2 2h2v2h2v-2h2v2h2v-2h2c1.1 0 2-.9 2-2v-2h2v-2h-2v-2h2zm-4 6H7V7h10v10z")
	globeIcon          = svgIcon("globe", "M12 2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.520 2 12 2zm6.930 6h-2.950a15.700 15.700 0 0 0-1.380-3.560A8.030 8.030 0 0 1 18.930 8zM12 4.040c.830 1.200 1.480 2.530 1.910 3.960h-3.820c.430-1.430 1.080-2.760 1.910-3.960zM4.260 14a8.200 8.200 0 0 1 0-4h3.380a16.500 16.500 0 0 0 0 4H4.260zm.820 2h2.950c.320 1.250.780 2.450 1.380 3.560A8 8 0 0 1 5.080 16zm2.950-8H5.080a8 8 0 0 1 4.330-3.560A15.700 15.700 0 0 0 8.030 8zM12 19.960a14 14 0 0 1-1.910-3.960h3.820a14 14 0 0 1-1.910 3.960zM14.340 14H9.660a14.700 14.700 0 0 1 0-4h4.680a14.700 14.700 0 0 1 0 4zm.250 5.560c.600-1.110 1.060-2.310 1.380-3.560h2.950a8 8 0 0 1-4.330 3.560zM16.360 14a16.500 16.500 0 0 0 0-4h3.380a8.200 8.200 0 0 1 0 4h-3.380z")
	upIcon             = svgIcon("up", "M4 12l1.410 1.410L11 7.830V20h2V7.830l5.580 5.590L20 12l-8-8z")
	downIcon           = svgIcon("down", "M20 12l-1.410-1.410L13 16.170V4h-2v12.170l-5.580-5.590L4 12l8 8z")
	databaseIcon       = svgIcon("database", "M12 3C7.58 3 4 4.79 4 7s3.58 4 8 4 8-1.79 8-4-3.58-4-8-4zM4 9v3c0 2.21 3.58 4 8 4s8-1.79 8-4V9c0 2.21-3.58 4-8 4s-8-1.79-8-4zm0 5v3c0 2.21 3.58 4 8 4s8-1.79 8-4v-3c0 2.21-3.58 4-8 4s-8-1.79-8-4z")
	circleIcon         = svgIcon("circle", "M12 2C6.48 2 2 6.48 2 12s4.48 10 10 10 10-4.48 10-10S17.52 2 12 2zm0 18c-4.42 0-8-3.58-8-8s3.58-8 8-8 8 3.58 8 8-3.58 8-8 8z")
	historyIcon        = svgIcon("history", "M13 3c-4.97 0-9 4.03-9 9H1l3.89 3.89.07.14L9 12H6c0-3.87 3.13-7 7-7s7 3.13 7 7-3.13 7-7 7c-1.93 0-3.68-.79-4.94-2.06l-1.42 1.42C8.27 19.99 10.51 21 13 21c4.97 0 9-4.03 9-9s-4.03-9-9-9zm-1 5v5l4.28 2.54.72-1.21-3.5-2.08V8H12z")
	getIcon            = svgIcon("get", "M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18zm0 1.800a7.200 7.200 0 1 1 0 14.400 7.200 7.200 0 0 1 0-14.400zM11.100 7.500v5.800L8.700 11l-1.200 1.300L12 16.700l4.500-4.400-1.200-1.300-2.400 2.300V7.500z")
	gaugeIcon          = svgIcon("gauge", "M12 4a9 9 0 0 0-6.500 15.200l1.400-1.400a7 7 0 1 1 10.200 0l1.400 1.400A9 9 0 0 0 12 4zm4.500 4.800L11.200 12a1.600 1.600 0 1 0 2 2z")
	doneIcon           = svgIcon("done", "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm-1.2 14.6-4.4-4.4 1.5-1.5 2.9 2.9 5.9-5.9 1.5 1.5z")
	penIcon            = svgIcon("pen", "M3 17.25V21h3.75L17.81 9.94l-3.75-3.75zM20.71 7.04a1 1 0 0 0 0-1.41l-2.34-2.34a1 1 0 0 0-1.41 0l-1.83 1.83 3.75 3.75z")
	stepsIcon          = svgIcon("steps", "M4 4.5h8a1 1 0 0 1 1 1V7a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1V5.5a1 1 0 0 1 1-1zm4 6h8a1 1 0 0 1 1 1V13a1 1 0 0 1-1 1H8a1 1 0 0 1-1-1v-1.5a1 1 0 0 1 1-1zm4 6h8a1 1 0 0 1 1 1V19a1 1 0 0 1-1 1h-8a1 1 0 0 1-1-1v-1.5a1 1 0 0 1 1-1z")
	layersIcon         = svgIcon("layers", "M12 18.54l-7.38-5.73L3 14.07l9 7 9-7-1.63-1.27zM12 16l7.36-5.73L21 9l-9-7-9 7 1.63 1.27z")
	worldIcon          = svgIcon("world", "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20zm-1 17.93A8 8 0 0 1 4.21 10.2L9 15v1c0 1.1.9 2 2 2zm6.9-2.54A2 2 0 0 0 16 16h-1v-3a1 1 0 0 0-1-1H8v-2h2a1 1 0 0 0 1-1V7h2a2 2 0 0 0 2-2v-.41a8 8 0 0 1 2.9 12.8z")
	turnsIcon          = svgIcon("turns", "M3 5h16v2.2H3zm0 5h16v2.2H3zm0 5h9v2.2H3zm12-1v7l6-3.5z")
	fishhookIcon       = svgIcon("fishhook", "M16.15 6.5L16.15 15A1.15 1.15 0 0 1 13.85 15L13.85 6.5A1.15 1.15 0 0 1 16.15 6.5zM16.15 15a6.15 6.15 0 0 1-12.3 0h2.3a3.85 3.85 0 0 0 7.7 0zM3.85 15L3.85 11.5A1.15 1.15 0 0 1 6.15 11.5L6.15 15A1.15 1.15 0 0 1 3.85 15zM5.67 10.56L9.17 13.06A1.15 1.15 0 0 1 7.83 14.94L4.33 12.44A1.15 1.15 0 0 1 5.67 10.56zM15 0.85a3.15 3.15 0 1 1 0 6.3a3.15 3.15 0 1 1 0 -6.3zM15 2.75a1.25 1.25 0 1 0 0 2.5a1.25 1.25 0 1 0 0 -2.5z")
	outlinedBellIcon   = svgIcon("outlined-bell", "M12 22a2 2 0 0 0 2-2h-4a2 2 0 0 0 2 2zm6-6v-5c0-3.07-1.63-5.64-4.5-6.32V4a1.5 1.5 0 0 0-3 0v.68C7.64 5.36 6 7.92 6 11v5l-2 2v1h16v-1zm-2 1H8v-6c0-2.48 1.51-4.5 4-4.5s4 2.02 4 4.5z")
	hourglassIcon      = svgIcon("hourglass", "M5 2.8L19 2.8A1.2 1.2 0 0 1 19 5.2L5 5.2A1.2 1.2 0 0 1 5 2.8zM19.9 4.79L5.9 20.79A1.2 1.2 0 0 1 4.1 19.21L18.1 3.21A1.2 1.2 0 0 1 19.9 4.79zM5 18.8L19 18.8A1.2 1.2 0 0 1 19 21.2L5 21.2A1.2 1.2 0 0 1 5 18.8zM18.1 20.79L4.1 4.79A1.2 1.2 0 0 1 5.9 3.21L19.9 19.21A1.2 1.2 0 0 1 18.1 20.79z")
	ringsIcon          = svgIcon("rings", "M8.5 4.4a7.6 7.6 0 1 1 0 15.2a7.6 7.6 0 1 1 0 -15.2zM8.5 6.6a5.4 5.4 0 1 0 0 10.8a5.4 5.4 0 1 0 0 -10.8zM15.5 4.4a7.6 7.6 0 1 1 0 15.2a7.6 7.6 0 1 1 0 -15.2zM15.5 6.6a5.4 5.4 0 1 0 0 10.8a5.4 5.4 0 1 0 0 -10.8z")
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

func NamedIcon(name string) fyne.Resource {
	switch name {
	case "home":
		return theme.HomeIcon()
	case "clock":
		return ClockIcon
	case "bolt":
		return BoltIcon
	case "wave":
		return waveIcon
	case "gear":
		return theme.SettingsIcon()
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
	case "wrench":
		return wrenchIcon
	case "eye":
		return eyeIcon
	case "sliders":
		return slidersIcon
	case "hand":
		return handIcon
	case "person":
		return personIcon
	case "graph":
		return GraphIcon
	case "database":
		return databaseIcon
	case "loop":
		return loopIcon
	case "play":
		return playIcon
	case "arrow":
		return arrowIcon
	case "history":
		return historyIcon
	case "bell":
		return BellIcon
	case "checklist":
		return ChecklistIcon
	case "get":
		return getIcon
	case "gauge":
		return gaugeIcon
	case "done":
		return doneIcon
	case "pen":
		return penIcon
	case "steps":
		return stepsIcon
	case "layers":
		return layersIcon
	case "globe":
		return worldIcon
	case "turns":
		return turnsIcon
	case "hook":
		return fishhookIcon
	case "hourglass":
		return hourglassIcon
	case "rings":
		return ringsIcon
	}
	return circleIcon
}
