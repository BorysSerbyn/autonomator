# Reviewing before merging

Review every change before merging it. The review's first goal is the `reviewing` skill: whether the change keeps the code as simple to explain as it can be (complexity first, then the skill's other values). Correctness comes second, checked by the reviewer itself.

- A reviewer is one agent. It loads only the `reviewing` skill and spawns nothing: Anthropic's `code-review` skill starts a background agent of its own, so a reviewer doesn't call it.
- The reviewer gets only the scope (what changed) and the purpose (why). Don't tell it what to look for, how to format findings, or which kinds count: no "concrete failure scenario" requirements and no word limits that squeeze out design findings.
- Its report leads with the `reviewing` findings: what can be deleted, merged, or explained with fewer concepts, each with what it removes from the explanation. Bugs follow.
- A review with no `reviewing` findings says what it checked and why nothing could be simpler; "no findings" alone isn't a result.
- Fix what it finds and review the fixes the same way.
