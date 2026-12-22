Back to [[Home]]. What it does is in the [[Spec/Requirements/Functional/Functional Requirements|requirements]], and why it's built this way in the [[Spec/Technical Decisions|decisions]].

## What it is
Autonomator runs my work by itself, on a schedule or when something happens, and asks little of me. Each automation is a prompt for a model or a program of mine, given only the tools I allow, and nothing runs for real until I've approved it. A daemon does all the work on my machine or a server; a CLI, a small app, Claude and my phone show it to me.

It has no chat window, but it doesn't shut out collaboration: a routine can draft something and leave it for my approval, as a notification waiting for me.

## What it isn't
- Not a chat assistant or an open-ended agent: a run is unattended, with no one answering questions
- Not tied to any service: it comes with no integrations
- Not a way to manage another machine: I can run what's on it, and change it only there
- Not a network: how my machines reach each other is mine to set up

## Not in scope
- **Streams from plugins**: events from an MCP server, beside streams that are programs
- **Programs compiled into a build**, beside the executables I add
- **A program's result starting a prompt**
- **Install links**: one-click links that pre-fill a template or a plugin
- **A Windows core as a remote**
- **More from the relay**: acting from it, and more users who each see some cores
- **Code that checks a routine's output** against rules in its file
