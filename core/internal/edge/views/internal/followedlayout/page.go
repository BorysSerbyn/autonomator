package followedlayout

import "github.com/BorysSerbyn/autonomator/core/internal/runstatus"

const (
	columnFrom, columnWide, columnHead, columnRow = 1060.0, 236.0, 31.0, 40.0
	legendHigh, changesHigh, iconsBelow           = 36.0, 38.0, 715.0

	tallBelow                                  = 728.0
	headingsHigh, tallHeadingsHigh, noHeadings = 42.0, 26.0, 6.0
)

func pageOf(width, height float64) runstatus.FollowedPage {
	if width >= columnFrom {
		legend := columnHead + columnRow*float64(len(graphs)) + 6
		return runstatus.FollowedPage{As: "column", Listed: true,
			Legend:  runstatus.Frame{Width: columnWide, Height: legend},
			Changes: runstatus.Frame{Y: legend, Width: columnWide, Height: max(0, height-legend)},
			Drawing: runstatus.Frame{X: columnWide, Width: width - columnWide, Height: height}}
	}
	page := runstatus.FollowedPage{As: "names",
		Legend:  runstatus.Frame{Width: width, Height: legendHigh},
		Changes: runstatus.Frame{Y: height - changesHigh, Width: width, Height: changesHigh},
		Drawing: runstatus.Frame{Y: legendHigh, Width: width, Height: max(0, height-legendHigh-changesHigh)}}
	if width < iconsBelow {
		page.As = "icons"
	}
	return page
}
