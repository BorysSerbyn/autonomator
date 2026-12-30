package providers

import (
	"cmp"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/llm/api"
)

const noName = "custom"

var (
	notInAName  = regexp.MustCompile(`[^a-z0-9]+`)
	sayNothing  = []string{"api", "www", "com", "net", "org", "io", "ai", "dev", "local"}
	ollamasPort = "11434"
)

func NameFor(server string) string {
	u, err := url.Parse(server)
	switch {
	case err != nil || u.Hostname() == "":
		return noName
	case api.Protocol(server) == api.AnthropicProtocol:
		return api.Anthropic
	case u.Port() == ollamasPort:
		return api.Ollama
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) == nil {
		host = strings.Join(slices.DeleteFunc(strings.Split(host, "."), func(part string) bool { return slices.Contains(sayNothing, part) }), "-")
	}
	name := cmp.Or(strings.Trim(notInAName.ReplaceAllString(host, "-"), "-"), noName)
	if !TakesAURL(name) || Nameable(name) != nil {
		return name + "-api"
	}
	return name
}

func Free(name string, taken func(name string) bool) string {
	for is, i := name, 2; ; i++ {
		if !taken(is) {
			return is
		}
		is = name + "-" + strconv.Itoa(i)
	}
}
