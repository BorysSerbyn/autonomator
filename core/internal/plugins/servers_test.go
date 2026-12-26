package plugins

import (
	"errors"
	"strings"
	"testing"

	"github.com/BorysSerbyn/autonomator/core/internal/mcp"
)

func TestValidateServer(t *testing.T) {
	ok := map[string]mcp.ServerSpec{
		"local":                 {Command: "srv"},
		"local with secret env": {Command: "srv", Env: map[string]string{"TOKEN": "{srv-token}", "MODE": "fast"}, Pairing: "approve it"},
		"oauth client":          {URL: "https://x", OAuthClient: &mcp.OAuthClient{ClientIDKey: "id", RedirectPort: 8976}},
		"api key header":        {URL: "https://x", Auth: mcp.AuthHeaders, Headers: map[string]string{"Authorization": "Bearer {x-key}"}},
		"sse with key":          {URL: "https://x/sse", Transport: mcp.TransportSSE, Auth: mcp.AuthHeaders, Headers: map[string]string{"X-Key": "{k}"}},
	}
	for what, s := range ok {
		if err := ValidateServer("s", s); err != nil {
			t.Errorf("%s rejected: %v", what, err)
		}
	}
	bad := map[string]mcp.ServerSpec{
		"both":                   {Command: "srv", URL: "https://x"},
		"pairing without secret": {Command: "srv", Pairing: "approve"},
		"oauth over sse":         {URL: "https://x", Transport: mcp.TransportSSE},
		"headers auth, no ref":   {URL: "https://x", Auth: mcp.AuthHeaders, Headers: map[string]string{"A": "plain"}},
		"none auth with secret":  {URL: "https://x", Auth: mcp.AuthNone, Headers: map[string]string{"A": "{k}"}},
	}
	for what, s := range bad {
		if ValidateServer("s", s) == nil {
			t.Errorf("%s accepted", what)
		}
	}
}

func TestSecretKeysAndExpansion(t *testing.T) {
	s := mcp.ServerSpec{URL: "https://x", Auth: mcp.AuthHeaders, Headers: map[string]string{
		"X-Org":         "{org-id}",
		"Authorization": "Bearer {api-key}",
		"X-Also":        "{api-key}-{org-id}",
	}}
	if got := strings.Join(SecretKeys(s), ","); got != "api-key,org-id" {
		t.Fatalf("SecretKeys = %s", got)
	}
	vals := map[string]string{"api-key": "sk-1"}
	get := func(k string) (string, error) {
		if v, ok := vals[k]; ok {
			return v, nil
		}
		return "", errors.New("missing " + k)
	}
	if v, err := ExpandSecrets("Bearer {api-key}", get); err != nil || v != "Bearer sk-1" {
		t.Fatalf("expand = %q, %v", v, err)
	}
	if _, err := ExpandSecrets("{org-id}", get); err == nil {
		t.Fatal("missing secret not reported")
	}
	if AuthMode(s) != mcp.AuthHeaders || !OAuth(mcp.ServerSpec{URL: "https://x"}) || AuthMode(mcp.ServerSpec{Command: "c"}) != "" {
		t.Fatal("AuthMode defaults wrong")
	}
}

func TestAccountSpecReadsOnlyItsOwnSecrets(t *testing.T) {
	base := mcp.ServerSpec{Command: "srv", Args: []string{"-v"}, Env: map[string]string{"TOKEN": "{srv-token}", "MODE": "fast", "BOTH": "{a}:{b}"}}
	got := AccountSpec("srv-two", base)
	if got.Env["TOKEN"] != "{account/srv-two/srv-token}" || got.Env["MODE"] != "fast" || got.Env["BOTH"] != "{account/srv-two/a}:{account/srv-two/b}" {
		t.Fatalf("env: %v", got.Env)
	}
	if base.Env["TOKEN"] != "{srv-token}" {
		t.Fatal("the plugin's own spec changed")
	}
	for _, k := range SecretKeys(got) {
		if AccountKeyLabel("srv-two", k) == k {
			t.Errorf("%s isn't the account's", k)
		}
	}
	oauth := AccountSpec("x-two", mcp.ServerSpec{URL: "https://x", OAuthClient: &mcp.OAuthClient{ClientIDKey: "id", RedirectPort: 1}})
	if oauth.OAuthClient.ClientIDKey != "account/x-two/id" || oauth.OAuthClient.ClientSecretKey != "" {
		t.Fatalf("oauth client: %+v", oauth.OAuthClient)
	}
	if err := ValidateServer("x-two", oauth); err != nil {
		t.Fatal(err)
	}
}
