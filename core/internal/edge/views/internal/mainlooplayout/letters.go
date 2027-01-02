package mainlooplayout

import "strings"

const letters = " ACDHJMRSTWabcdefghijklmnopqrstuvwy"

type font [len(letters)]float64

var (
	regular = font{260, 639, 632, 730, 741, 273, 907, 622, 549, 556, 930, 561, 615, 480, 615, 564, 344, 615, 618, 258, 258, 534, 258, 935, 618, 605, 615, 615, 413, 479, 361, 618, 508, 786, 510}
	bold    = font{260, 672, 638, 732, 756, 309, 929, 643, 550, 569, 953, 585, 626, 502, 626, 585, 371, 626, 638, 283, 283, 588, 283, 960, 638, 617, 626, 626, 434, 493, 406, 638, 547, 830, 548}
)

func (f *font) width(text string, size float64) (width float64) {
	for _, letter := range text {
		width += f[strings.IndexRune(letters, letter)] / 1000
	}
	return width * size
}
