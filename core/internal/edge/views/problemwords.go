package views

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/edge"
	"github.com/BorysSerbyn/autonomator/core/internal/edge/store"
	"github.com/BorysSerbyn/autonomator/core/internal/memory"
	"github.com/BorysSerbyn/autonomator/core/internal/product"
	"github.com/BorysSerbyn/autonomator/core/internal/said"
	"github.com/BorysSerbyn/autonomator/core/internal/words"
)

var storeNouns = map[string]string{edge.Tree: edge.Noun, edge.ClockNouns: edge.ClockNoun, edge.EventNouns: edge.EventNoun, "streams": "stream", "apps": "app"}

func Noun(store string) string {
	if n, ok := storeNouns[store]; ok {
		return n
	}
	return store
}

func cmd(args ...string) string { return product.Command + " " + strings.Join(args, " ") }

func trustCommand(name string) string { return cmd(edge.Tree, "trust", name, "--resume") }

func init() {
	says("it", func(said.Text) string { return "it" })
	format("its", "its %s %s")
	format("subject", "%s %s")
	says("spoken", func(t said.Text) string {
		predicate, who := Say(t.Inner(0)), SayAll(t.Of[1:])
		if len(who) > 1 {
			predicate = strings.Replace(predicate, "needs ", "need ", 1)
		}
		return strings.Join(who, " and ") + " " + predicate
	})
	format("problem-fix", "%s: `%s`")
	says("error", func(t said.Text) string {
		text := t.Arg(0)
		for _, o := range t.Of {
			text = strings.Replace(text, o.String(), Say(o), 1)
		}
		return text
	})

	says("cmd-add", func(t said.Text) string {
		return cmd(t.Arg(0), "add", t.Arg(1), "--from", "<folder>/"+store.StreamFile)
	})
	says("cmd-create", func(t said.Text) string {
		return cmd(edge.Tree, "create", t.Arg(0), "--from", "<folder>/"+store.ProgramFile)
	})
	says("cmd-templates-install", func(t said.Text) string { return cmd("templates", "install", t.Arg(0)) })
	says("cmd-apps-add", func(t said.Text) string { return cmd("apps", "add", t.Arg(0), "--from", "<folder>/"+store.AppFile) })
	says("cmd-apps-open", func(t said.Text) string { return cmd("apps", "open", t.Arg(0)) })
	says("cmd-auth-login", func(t said.Text) string { return cmd("auth", "login", t.Arg(0)) })
	format("cmd-chmod", "chmod %s '%s'")
	says("cmd-permissions-request", func(t said.Text) string { return cmd("permissions", "request", t.Arg(0)) })
	says("cmd-settings-set", func(t said.Text) string { return cmd("settings", "set", t.Arg(0), "<"+t.Arg(1)+">") })
	says("cmd-streams-resume", func(t said.Text) string { return cmd("streams", "resume", t.Arg(0)) })
	says("cmd-trust", func(t said.Text) string { return cmd(Tree(t.Arg(0)), "trust", t.Arg(1)) })

	says("installed", func(t said.Text) string {
		id, name, path := t.Arg(1), t.Arg(2), t.Arg(3)
		switch t.Arg(0) {
		case "apps":
			return fmt.Sprintf("Installed %s as the app %q (%s), not trusted.\nTrust it: %s", id, name, path, cmd("apps", "trust", name))
		case "streams":
			return fmt.Sprintf("Installed %s as the stream %q (%s), not trusted: it runs once trusted, while a %s that's on listens to it.\n"+
				"Trusting a %s that listens to it trusts it too (%s)", id, name, path, edge.ClockNoun, edge.EventNoun, trustCommand("<"+edge.EventNoun+">"))
		}
		return fmt.Sprintf("Installed %s as the %s %q (%s), paused and not trusted.\nTurn it on (trust it, and what it depends on): %s",
			id, Noun(t.Arg(0)), name, path, trustCommand(name))
	})
	format("installed-needed", "Installed the %s %s (%s), which it needs, not trusted.")
	says("added-on-events", func(t said.Text) string {
		return fmt.Sprintf("Added the %s %s (%s), off and not trusted. It runs when %s.\nTurn it on (trust it, and listen): %s",
			Noun(t.Arg(0)), t.Arg(1), t.Arg(2), t.Arg(3), trustCommand(t.Arg(1)))
	})
	says("added-program", func(t said.Text) string {
		return fmt.Sprintf("Added the program %s (%s), paused and not trusted: it runs only once you trust it, dry runs too.\n"+
			"Turn it on (trust it and run it on its schedule): %s", t.Arg(0), t.Arg(1), trustCommand(t.Arg(0)))
	})
	says("added-prompt", func(t said.Text) string {
		return fmt.Sprintf("Added %s (%s), paused and not trusted.\nTry it: %s run %s --dry-run\nTurn it on (trust it, and what it depends on): %s",
			t.Arg(0), t.Arg(1), product.Command, t.Arg(0), trustCommand(t.Arg(0)))
	})
	says("deleted", func(t said.Text) string {
		if t.Arg(0) == edge.EventNouns {
			return fmt.Sprintf("Deleted the %s %s and its settings.", Noun(t.Arg(0)), t.Arg(1))
		}
		return fmt.Sprintf("Deleted the %s %s.", Noun(t.Arg(0)), t.Arg(1))
	})
	format("deleted-program", "Deleted the program %s and its settings (its data folder %s is kept).")
	format("deleted-prompt", "Deleted %s (%s) and its settings.")

	format("agent-then", "%s; %s")
	format("api-url-unusable", "llm.api.url can't be used: %s")
	format("app-conflict", "%s and %s: an app can't be both running and closed for one run")
	says("before-it-runs", func(t said.Text) string {
		if fix := t.Inner(1); !fix.IsZero() {
			return "Before it runs, " + Say(t.Inner(0)) + " (fix: " + Say(fix) + ")"
		}
		return "Before it runs, " + Say(t.Inner(0))
	})
	format("cant-be-checked", "can't be checked: %s")
	says("changed-since-trusted", func(t said.Text) string {
		return "changed since you trusted it (" + strings.Join(t.Args, "; ") + ")"
	})
	format("couldnt-be-reopened", "%s couldn't be reopened")
	format("delete-one", "%s: delete one (neither runs until then)")
	format("doesnt-load", "doesn't load: %s")
	says("done", func(t said.Text) string { return strings.Join(SayAll(t.Of), ". ") + "." })
	says("down-because", func(t said.Text) string {
		if t.Arg(0) == "" {
			return Say(t.Inner(0))
		}
		return Say(t.Inner(0)) + ": " + t.Arg(0)
	})
	format("executable-not-trusted", "its executable isn't the one you trusted: review it with `%s`")
	says("fix-builtin-tools", func(t said.Text) string {
		return "`" + cmd("settings", "set", t.Arg(0), "<tools>") + "`, or another llm.backend"
	})
	says("fix-create-folder", func(t said.Text) string {
		return "create it, or `" + cmd("settings", "set", t.Arg(0), "<folder>") + "`"
	})
	says("fix-edit-on-type", func(t said.Text) string {
		return "edit on.type in its file to one of them and `" + cmd(edge.Tree, "update", t.Arg(0), "--from", "<file>") + "`"
	})
	format("folder-missing", "its folder %s doesn't exist")
	says("held-by", func(t said.Text) string { return t.Arg(0) + " held closed by " + strings.Join(t.Args[1:], ", ") })
	fixed("holds-it-closed", "holds it closed")
	format("needs", "needs %s")
	format("holds-the-app-closed-which", "holds the app %s closed, which %s")
	format("needs-the-app-which", "needs the app %s, which %s")
	says("is-a-program", func(t said.Text) string {
		return fmt.Sprintf("%s is a program: it's changed from its file's path, in a terminal (`%s`)", t.Arg(0), cmd(edge.Tree, "update", t.Arg(0), "--from", "<path>"))
	})
	format("is-failing", "is failing: %s")
	fixed("is-paused", "is paused")
	says("is-not-an-automation", func(t said.Text) string {
		return fmt.Sprintf("%s is a %s, not an %s (`%s`)", t.Arg(0), Noun(t.Arg(1)), edge.Noun, cmd(Tree(t.Arg(1)), "show", t.Arg(0)))
	})
	fixed("isnt-installed", "isn't installed")
	format("isnt-trusted", "isn't trusted (%s)")
	format("it-holds-the-app-closed", "it holds the app %s closed")
	format("it-needs-the-app", "it needs the app %s")
	says("listeners", func(t said.Text) string { return words.And(t.Args) })
	format("listens-for-undeclared", "it listens for %s, which its stream %s doesn't print (it declares %s)")
	says("name-taken", func(t said.Text) string { return fmt.Sprintf("a %s named %q already exists", Noun(t.Arg(0)), t.Arg(1)) })
	says("needs-permission", func(t said.Text) string {
		return fmt.Sprintf("needs the %s permission, which isn't allowed for %s", t.Arg(0), product.Name)
	})
	format("needs-running", "needs %s running")
	format("needs-sign-in", "needs the %s sign-in")
	fixed("no-api-key", "no API key is stored for Anthropic's API")
	says("no-automation", func(t said.Text) string {
		if len(t.Args) < 2 {
			return fmt.Sprintf("no %s %q: there are no %s installed", edge.Noun, t.Arg(0), edge.Tree)
		}
		return fmt.Sprintf("no %s %q (have: %s)", edge.Noun, t.Arg(0), strings.Join(t.Args[1:], ", "))
	})
	fixed("no-backend-status", "No model backend: only programs and streams run")
	says("no-bug-reports", func(t said.Text) string {
		return fmt.Sprintf("%s takes no bug reports (its build names nowhere to send them): export the logs with `%s` "+
			"and send them to whoever maintains it", product.Name, cmd(edge.ClockNouns, "logs", t.Arg(0)))
	})
	says("no-events", func(t said.Text) string {
		return fmt.Sprintf("%s runs on events, and this run has none (give it one: `%s`)", t.Arg(0), cmd(edge.Tree, "fire", t.Arg(0), "--event", "<file>"))
	})
	format("no-model-backend", "this install has no model backend (llm.backend is %s)")
	says("no-such", func(t said.Text) string { return fmt.Sprintf("no %s %q", Noun(t.Arg(0)), t.Arg(1)) })
	format("not-a-write-tool", "%s.outcome.writes: %s isn't a write tool (%s marks it read-only)")
	fixed("not-trusted-yet", "not trusted yet")
	format("on-backend", "on the %s backend, %s")
	says("on-events-from-a-file", func(said.Text) string {
		return "one on a stream's events acts on outside data: it's added and changed from its file's path, in a terminal (`" +
			cmd(edge.Tree, "create", "<name>", "--from", "<path>") + "`)"
	})
	says("on-remote-fix", func(t said.Text) string {
		if t.Arg(1) == "" {
			return "on " + t.Arg(0)
		}
		return "on " + t.Arg(0) + ": " + t.Arg(1)
	})
	format("open-to-others", "%s is open to others (mode %s; it should be %s)")
	says("plugin-takes-no-settings", func(t said.Text) string {
		return fmt.Sprintf("autonomator.plugins.%s: the %s plugin takes no settings from %s", t.Arg(0), t.Arg(0), edge.ClockNouns)
	})
	says("program-from-a-file", func(said.Text) string {
		return "a program is added from its file's path, in a terminal (`" + cmd(edge.Tree, "create", "<name>", "--from", "<path>") + "`)"
	})
	says("reopen-body", func(t said.Text) string {
		body := words.Capitalize(Say(t.Inner(0))) + "."
		if fix := t.Inner(1); !fix.IsZero() {
			body += " Fix: " + Say(fix)
		}
		return body
	})
	format("resume-events", "turn it on (it runs when %s)")
	format("resumed-events", "Turned %s on: it runs when %s")
	format("resumed-schedule", "Resumed %s: it runs on its schedule")
	format("review-it-with", "%s: review it with `%s`")
	format("runs-on-but", "it runs on %s, but %s")
	says("runs-with", func(t said.Text) string { return runsWith(t.Arg(0), t.Inner(0)) })
	says("runs-with-experimental", func(t said.Text) string { return runsWith(t.Arg(0)+" (experimental, untested)", t.Inner(0)) })
	says("stopped-on-request", func(said.Text) string { return "stopped on request (" + product.Command + " stop)" })
	says("tools-not-checked", func(t said.Text) string {
		why := t.Arg(1)
		if why == "" {
			why = Say(t.Inner(0))
		}
		return fmt.Sprintf("%s's tools weren't checked (%s); `%s` checks them once that's fixed", t.Arg(0), why, cmd(edge.Tree, "check", t.Arg(0)))
	})
	format("trusted", "Trusted %s")
	format("trusted-its", "Trusted its %s")
	says("trusts-too", func(t said.Text) string { return Say(t.Inner(0)) + " (it trusts " + t.Arg(0) + " too)" })
	says("turn-it-on-for", func(t said.Text) string {
		return "turn it on for " + product.Name + strings.TrimRight(" "+t.Arg(0), " ")
	})
	format("untrusted-dry-run", "%s isn't trusted to run, even as a dry run: %s")
	format("untrusted-for-real", "%s isn't trusted to run for real: %s (a dry run needs no trust)")
	format("uses-missing-plugin", "uses %s, which no installed plugin or server provides")
	says("uses-unknown-server", func(t said.Text) string {
		return fmt.Sprintf("%s uses %s, which no installed plugin or server provides (`%s`)", t.Arg(0), t.Arg(1), cmd("plugins", "list"))
	})
	says("was-running-before-holds", func(t said.Text) string {
		return "was running before its holds and couldn't be reopened: " + strings.TrimPrefix(Say(t.Inner(0)), "it ")
	})
	format("which-isnt-installed", "%s, which isn't installed")
}

func runsWith(name string, problem said.Text) string {
	if problem.IsZero() {
		return "Runs with " + name + ", ready"
	}
	return "Runs with " + name + ", but " + Say(problem)
}

func init() {
	says("paused-loop", func(t said.Text) string {
		loop := ""
		if t.Arg(3) == "true" {
			loop = "; its action may be setting it off again (a loop)"
		}
		return fmt.Sprintf("paused: it was due to run %s times in the last hour, more than %s times its rate (%s an hour)%s. Resume it with `%s`",
			t.Arg(0), t.Arg(1), t.Arg(2), loop, cmd(edge.Tree, "resume", t.Arg(4)))
	})
	says("stopped-on-request-waiting", func(said.Text) string {
		return "stopped on request (" + product.Command + " stop) while waiting for its turn"
	})
	says("catching-up-already", func(t said.Text) string {
		return fmt.Sprintf("%s is catching up already (`%s` ends it)", t.Arg(0), cmd("stop", t.Arg(0)))
	})
	says("parameter-needs-value", func(t said.Text) string {
		return fmt.Sprintf("parameter %q needs a value: %s", t.Arg(0), cmd("settings", "set", t.Arg(1), "<value>"))
	})
	says("scheduler-not-running-to-ask", func(said.Text) string {
		return "the scheduler isn't running, and only it asks as " + product.Name + ": `" + cmd("login-items", "start") + "` (opening " + product.Name + " runs it too)"
	})
	says("request-not-taken", func(said.Text) string {
		return "the scheduler didn't take the request: `" + cmd("doctor") + "` says why"
	})
	says("sign-in-name-taken", func(t said.Text) string {
		return fmt.Sprintf("%s is already a sign-in's name (`%s`): give a %s with secrets another name", t.Arg(0), cmd("auth", "login", t.Arg(0)), Noun(t.Arg(1)))
	})
	says("stream-executable-not-trusted", func(t said.Text) string {
		return "its executable isn't the one you trusted: review it with `" + cmd("streams", "trust", t.Arg(0)) + "`"
	})
	says("cli-not-installed", func(t said.Text) string {
		text := fmt.Sprintf("%s isn't installed (no %s command found): install it from %s and sign in to it", t.Arg(0), t.Arg(1), t.Arg(2))
		if login := t.Arg(3); login != "" {
			text += " with `" + login + "`"
		}
		return text
	})
	format("cli-unusable", "%s can't be used: %s")
	format("codex-not-signed-in", "Codex isn't signed in (%s): run `%s` in a terminal")
	says("remote-not-added", func(t said.Text) string {
		why := t.Arg(0) + ": " + Say(t.Inner(0))
		if t.Arg(2) == "true" {
			why += fmt.Sprintf(". If %s isn't on the PATH an SSH session gets there, give its path: --command ~/.local/bin/%s", t.Arg(1), product.Command)
		}
		return why
	})
	says("not-on-events", func(t said.Text) string {
		return fmt.Sprintf("%s doesn't run on events: run it without one (`%s`)", t.Arg(0), cmd("run", t.Arg(0)))
	})
	says("no-source-checkout", func(said.Text) string {
		return "no source checkout is known to build from: set one with `" + cmd("settings", "set", "update.source-dir", "<path>") + "`"
	})
	says("no-download", func(t said.Text) string {
		return t.Arg(0) + " has no download for this computer, and automatic updates install only downloads (`" + cmd("update") + "` builds it from the source checkout)"
	})
	says("template-backend", func(t said.Text) string {
		return fmt.Sprintf("%s works only with the %s backend, and llm.backend is %s: switch with `%s` first",
			t.Arg(0), t.Arg(1), t.Arg(2), cmd("settings", "set", "llm.backend", t.Arg(3)))
	})
}

func ScopeName(scope string) string {
	if scope == memory.Global {
		return "every " + edge.ClockNoun
	}
	return scope
}

func init() {
	says("memories-too-big", func(t said.Text) string {
		scope, arg := t.Arg(1), ""
		if scope != memory.Global {
			arg = " --" + edge.ClockNoun + " " + scope
		}
		return fmt.Sprintf("that would make %s characters of memories for %s, past memories.max-chars (%s): "+
			"compact them (`%s memory compact%s`) or remove some first", t.Arg(0), ScopeName(scope), t.Arg(2), product.Command, arg)
	})
}

func init() {
	says("no-automation-named", func(t said.Text) string { return fmt.Sprintf("no %s is named %q", edge.Noun, t.Arg(0)) })
	says("bad-run-id", func(t said.Text) string {
		return fmt.Sprintf("run id %q: want <%s>/<started>, e.g. standup/2026-11-19T092022", t.Arg(0), edge.ClockNoun)
	})
	says("two-description-files", func(t said.Text) string {
		return fmt.Sprintf("it has both %s and %s: a template is one %s, %s, stream or app", t.Arg(0), t.Arg(1), edge.ClockNoun, edge.EventNoun)
	})
	says("no-prompt", func(t said.Text) string {
		return fmt.Sprintf("no %s %q (have: %s)", edge.ClockNoun, t.Arg(0), strings.Join(t.Args[1:], ", "))
	})
	says("prompt-name-invalid", func(said.Text) string {
		return edge.ClockNoun + " names are lowercase letters, digits and dashes (variants like name.variant.prompt aren't supported)"
	})
	says("cant-name-prompt", func(t said.Text) string {
		return fmt.Sprintf("%q can't name a %s: lowercase letters, digits and dashes", t.Arg(0), edge.ClockNoun)
	})
	says("no-output", func(t said.Text) string {
		return "the " + runNoun(t.Arg(0)) + " declares an output schema, but the result came back without one"
	})
	says("output-mismatch", func(t said.Text) string {
		return "the result doesn't match the " + runNoun(t.Arg(0)) + "'s output schema"
	})
	says("ended-without-outcome", func(t said.Text) string { return "the " + runNoun(t.Arg(0)) + " ended without reporting an outcome" })
	says("reported-failed", func(t said.Text) string { return "the " + runNoun(t.Arg(1)) + " reported it failed: " + t.Arg(0) })
	says("nothing-to-do-undeclared", func(t said.Text) string {
		return "the " + runNoun(t.Arg(1)) + " reported nothing to do, but declares no nothing-to-do cases: " + t.Arg(0)
	})
	says("nothing-to-do-uncited", func(t said.Text) string {
		return "the " + runNoun(t.Arg(1)) + " reported nothing to do without citing one of its cases: " + t.Arg(0)
	})
	says("done-but-missing", func(t said.Text) string {
		return fmt.Sprintf("the %s reported done, but %s never succeeded (its outcome contract needs it): %s", runNoun(t.Arg(2)), t.Arg(0), t.Arg(1))
	})
	says("run-folder-missing", func(t said.Text) string {
		return fmt.Sprintf("folder %s doesn't exist (%s.%s.folder)", t.Arg(0), cmp.Or(t.Arg(2), edge.ClockNouns), t.Arg(1))
	})
	says("codex-not-schema-json", func(said.Text) string {
		return "codex: the result isn't the JSON the " + edge.ClockNoun + "'s output schema asks for"
	})
	says("codex-tools-unreachable", func(said.Text) string { return "codex: the " + edge.ClockNoun + "'s tools couldn't be reached" })
	says("names-no-model", func(said.Text) string {
		return "the " + edge.ClockNoun + " names no model, and llm.api.model isn't set: `" + cmd("settings", "set", "llm.api.model", "<model>") + "`"
	})
}

func runNoun(section string) string { return Noun(cmp.Or(section, edge.ClockNouns)) }
