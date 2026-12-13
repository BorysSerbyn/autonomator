<p align="center">
  <img src="autonomator-ui/Resources/Logo/AppIcon-1024.png" alt="Autonomator logo: an hourglass drawn as one stroke running into a green status dot" width="160">
</p>

# autonomator

Hand off the chores that eat your day, and let them run themselves. Write down what you want done, pick when it should happen, and it gets done in the background while you work. There's no chat window to sit in and little it needs from you, but it doesn't shut you out: a routine can draft what it made and queue it for your approval.

A routine can run every morning, or the moment something happens: a meeting starts, an email lands, someone reviews your PR. Let a model handle the fuzzy work with the tools you trust it with. When a plain script will do, skip the model entirely. Either way, you get a quiet notification when it matters and a full history of what ran.

## Install

```sh
curl -fsSL https://github.com/BorysSerbyn/autonomator/releases/latest/download/install.sh | bash
```

or `./install.sh` from a checkout. No GitHub account needed. Or ask Claude Code (or another coding agent) to "find the autonomator repo and install it": it follows [`AGENTS.md`](AGENTS.md) and walks you through setup. See [Getting started](docs/Guides/Getting%20started.md) for requirements, building from source, updating and uninstalling.

## License

Free to use, change and share under the [PolyForm Shield License 1.0.0](LICENSE.md), for any purpose but one: you can't sell it, or offer anything built with it, as a product that competes with it. Each copy keeps the license and its `Required Notice` line.

## Documentation

[`docs/`](docs/Home.md) (an Obsidian vault): guides for using it, writing routines, hooks, streams and plugins, and the spec. Working on the code: [Developing](docs/Guides/Developing.md).
