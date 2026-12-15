---
name: review
description: Review a change to autonomator before it's merged, in a reviewer agent of its own. Pass what changed (the scope) and why (the purpose) as its arguments.
context: fork
agent: general-purpose
---

# Review

You're reviewing a change to autonomator, as a collaborator on it: the person who made it wants to know where it falls short, not to hear that it's fine.

The change: $ARGUMENTS

Read `.claude/skills/coding-standards/SKILL.md` first: the change is held to it, simplicity above all. Apart from those code-quality standards, you obviously review correctness too: whether the change does what its purpose says, what it breaks, and what it misses. Read whatever else you need (the diff, the code around it, `docs/`, the tests) and run what helps you check a claim. Don't edit files, and spawn no agents: you are the review.

## Report

### Standards
Where the change falls short of the coding standards, simplicity first: what can be deleted, merged, or explained with fewer concepts, each with what it removes from the explanation.

### Correctness
Each bug or risk: where it is, and what goes wrong when.
