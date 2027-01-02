package mainlooplayout

import "github.com/BorysSerbyn/autonomator/core/internal/runstatus"

const (
	toneWriter     = "writer"
	toneState      = "state"
	toneDispatcher = "dispatcher"
	toneOutside    = "outside"
	toneMiddle     = "middle"
	tonePage       = "page"
	tonePaper      = "paper"
	toneLine       = "line"
	toneText       = "text"
	toneSecond     = "second"
	toneOnMiddle   = "onMiddle"
	toneSoft       = "onMiddleSoft"
)

func pale(tone string) string { return tone + "Pale" }
func veil(tone string) string { return tone + "Veil" }

var tones = map[string]runstatus.MainLoopTone{
	toneState:            {Light: "#0a8fc0", Dark: "#3cc4f0"},
	toneDispatcher:       {Light: "#1f7cf2", Dark: "#55a2ff"},
	toneOutside:          {Light: "#4f5cf0", Dark: "#868fff"},
	toneWriter:           {Light: "#7c4df0", Dark: "#ab8bff"},
	toneMiddle:           {Light: "#4b52e0", Dark: "#7d83ff"},
	pale(toneState):      {Light: "#c9ecf8", Dark: "#173e4d"},
	pale(toneDispatcher): {Light: "#cfe3fd", Dark: "#1a3458"},
	pale(toneOutside):    {Light: "#d9dcfd", Dark: "#2a2d5c"},
	pale(toneWriter):     {Light: "#e4dafd", Dark: "#3a2d5e"},
	pale(toneMiddle):     {Light: "#e8e9fd", Dark: "#2b2d52"},
	veil(toneState):      {Light: "#9de3f9", Dark: "#0f5d79"},
	veil(toneDispatcher): {Light: "#a9d1ff", Dark: "#15498f"},
	veil(toneOutside):    {Light: "#bdc3ff", Dark: "#353b97"},
	veil(toneWriter):     {Light: "#d3bfff", Dark: "#553b9b"},
	veil(toneMiddle):     {Light: "#dbddff", Dark: "#373b83"},
	tonePage:             {Light: "#f5f5f7", Dark: "#1f1f21"},
	tonePaper:            {Light: "#ffffff", Dark: "#2a2a2d"},
	toneLine:             {Light: "#c4c4ca", Dark: "#515157"},
	toneText:             {Light: "#1d1d1f", Dark: "#ececf0"},
	toneSecond:           {Light: "#6e6e73", Dark: "#a1a1a6"},
	toneOnMiddle:         {Light: "#ffffff", Dark: "#ffffff"},
	toneSoft:             {Light: "#ffffff33", Dark: "#ffffff33"},
	"button":             {Light: "#0000000f", Dark: "#ffffff17"},
	"green":              {Light: "#c4ecce", Dark: "#22502f"},
	"yellow":             {Light: "#f7e6a1", Dark: "#57491a"},
	"red":                {Light: "#f9cdca", Dark: "#612d2d"},
	"grey":               {Light: "#d9d9de", Dark: "#46464b"},
}

var tip = runstatus.MainLoopTip{
	Corners: []runstatus.Point{{X: -6.5, Y: -5.2}, {X: 3.25, Y: 0}, {X: -6.5, Y: 5.2}, {X: -4.29, Y: 0}},
	Outline: 1.3,
}
