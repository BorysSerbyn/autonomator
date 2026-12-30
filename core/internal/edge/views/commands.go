package views

import (
	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/engine"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

func Tree(of string) string {
	if of == edge.ClockNouns || of == edge.EventNouns {
		return edge.Tree
	}
	return of
}

func Command(a engine.Offer) []string {
	t, n := Tree(a.Of), a.Subject
	var out []string
	switch a.Name {
	case "run":
		out = []string{"start", n}
	case "dry-run":
		out = []string{"start", n, "--dry-run"}
	case "stop":
		out = []string{"stop", n}
	case "review":
		out = []string{t, "trust", n, "--check"}
	case "turn-on", "turn-on-all", "trust":
		out = []string{t, "trust", n, "--yes"}
	case "fire-dry-run":
		out = []string{t, "fire", n, "--dry-run"}
	case "edit":
		out = []string{t, "update", n}
	case "memories":
		out = []string{"memory", "list", "--" + edge.ClockNoun, n}
	case "sign-in":
		out = []string{"auth", "login", n}
		if a.Line && !product.Server() {
			out = append(out, "--browser")
		}
	case "install":
		if a.Of == "usage" {
			out = []string{"usage", "statusline", "install"}
		} else {
			out = []string{t, "install", n}
		}
	case "connect":
		out = []string{"mcp", "connect"}
	case "allow":
		out = []string{"permissions", "request", n}
	default:
		out = []string{t, a.Name, n}
	}
	return append(out, a.Flags...)
}
