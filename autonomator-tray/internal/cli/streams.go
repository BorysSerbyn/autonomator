package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/autonomator-tray/internal/contract"
)

func DataText(e contract.Event) string {
	if len(e.Data) == 0 {
		return ""
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(e.Data); err != nil {
		return fmt.Sprint(e.Data)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func (c CLI) Streams() ([]contract.StreamView, error) {
	var out []contract.StreamView
	return out, c.call(&out, "streams", "list")
}

func (c CLI) Stream(name string) (contract.StreamView, error) {
	var out contract.StreamView
	return out, c.call(&out, "streams", "show", name)
}
