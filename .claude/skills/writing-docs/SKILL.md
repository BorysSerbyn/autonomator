---
name: writing-docs
description: How autonomator's docs are organised and formatted. Use when adding to or editing anything in docs/ (requirements, technical decisions, scope, guides).
---

# Writing docs

The docs are an Obsidian vault in the repo: `docs/`.

## Layout
- `Home.md`: the index; link every new page from it
- `Spec/`: the one current spec of the app
  - `Scope.md`: what the app is and isn't, in a page
  - `Requirements/Functional/`: what it does (`Functional Requirements.md`, `Agentic Functional Requirements.md` for what LLM clients can do through it, `Distribution.md` for installing and updating)
  - `Requirements/Technical/`: what others rely on: files, formats, protocols, limits, platforms and security (`Technical Requirements.md`, `Distribution.md` for packaging, signing and releases)
  - `Technical Decisions.md`: why it's built that way
- `Guides/`: how-tos for users (getting started, writing a routine, adding a plugin)

## Formatting
- Every page starts with `Back to [[Home]].`, plus links to related pages (e.g. `See also: [[Spec/Technical Decisions|Technical Decisions]]`)
- Links are Obsidian wiki links with the vault-relative path: `[[Spec/Technical Decisions|Technical Decisions]]`. Markdown links only from outside the vault (README)
- Requirements are bullets grouped under `##` sections by area of the app, with a **bold lead** for the subject. Tables for lists of fields. Commands, files and keys in backticks
- Decisions are `## Decision: <what was chosen>`, a short paragraph, then `### Rejected` with each alternative as `- **Name**: why not`
- Written as the owner, in the first person ("me", "my routines")

## Rules
- **Requirements state unmoving facts about the app.** Never progress markers: no ✅, "implemented", "done", "not yet", version, release or block tags. The spec describes the app as it is; releases are git tags
- **Requirements say what; decisions say why.** A reason or rejected alternative belongs in Technical Decisions, not inline in requirements
- **What gets written.** A decision is written only if undoing it would change what the app is, how its parts fit together or what it's built with. A requirement is written only if I, or something outside the code, could tell that it had changed. Anything else goes in the commit message
- **Each fact once.** Before adding, find where the subject already lives and extend it; don't add a second description elsewhere
- **The docs are a bird's-eye view.** Only what shapes the app goes in: architecture, design, what a feature is. A small choice, an edge case or a detail of one command isn't written down, even when I state it
- Keep it concise: no examples or history unless they define the rule
- Docs match the app: when a change I asked for changes a documented fact, the doc is updated before the change merges. The main session writes it: a subagent that implements a change doesn't edit `docs/`, it reports what it changed that the docs state, and edits docs only when the docs themselves are its task
- **Only I decide.** A decision is written in Technical Decisions, and what a requirement says is changed, only when I've stated it: in a plan I approved, or in an answer I gave. Claude never writes one from a choice of its own. A choice made while building that nothing I've stated covers is reported to me as a choice (what was chosen, what was rejected and why), and is written as a decision once I've agreed to it
- **When the code and a requirement disagree, the requirement isn't edited to match.** The difference comes to me, and I say which of the two is wrong
