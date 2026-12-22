# Planning, merging and reviewing work

Work takes one of two shapes, and how it's reviewed follows from its shape. A review is always the `review` skill, with what changed (the scope) and why (the purpose) as its arguments, and nothing about what to look for or how to report; it runs as a reviewer agent of its own, and what it finds gets fixed. Every pull request into `main` gets exactly one review, before it merges. The reviewer isn't told my decisions, so its look stays impartial; the check happens on the way back. Before a finding is fixed, it's weighed against what I've recorded (Technical Decisions, the requirements, and a plan's decided sections). A finding that would undo or contradict one comes to me with the reviewer's argument, and is fixed only once I've decided; the rest are fixed as usual.

- **A simple change** is done on its own branch and merged straight into `main`, after its one review. That includes large work that could be split into chunks, as long as one go can finish it.
- **A multi-phase plan** is for work that isn't feasible in one go: too big for one context to hold and finish, not merely divisible. Splitting work into phases costs more tokens (a branch, a merge and a checkpoint per phase), so it's the shape only when the task requires it. Such a plan gets a feature branch. One subagent does every phase, in turns: each phase on a branch of its own, merged into the feature branch, then a checkpoint where it reports. Checkpoints exist to keep me informed, not to stop the work: the agent goes straight on to the next phase unless the orchestrator needs it to wait (a decision that's mine, its context nearly full, or usage running out). It already knows the code from the phases before, which a new agent would have to read again. A fresh subagent is the exception, used only when I ask for it or the work needs it:
  - phases that should run concurrently;
  - a phase that benefits from a fresh look, frontend design above all;
  - the agent's context nearly full, in which case the new one gets a handover note.

  Between phases, the orchestrator (the main session) judges whether the next phase fits in the agent's context. If it fears the agent would compact partway through, cutting the work in half, it has the agent compact at the checkpoint first, so the phase starts with room to finish. If the agent can't be compacted, a fresh one takes the next phase, with a handover note from the old one. Every handover tells the new agent to read the `coding-standards` and `writing-docs` skills before it starts.

  A correction for an agent that's busy writing waits for its next checkpoint, not sent mid-work, unless it would make the agent throw work away.

  The macOS jobs in CI wait a long time for a runner, so a phase never waits on them. Once the other jobs are green, the phase is done, while a watcher reruns the macOS jobs if no runner picks them up. If one fails, the fix goes in the phase it's working on, and that phase's report says so.

  The feature branch merges into `main` after its one review, which covers the whole plan. Phases aren't reviewed by default; each is reviewed before it merges into the feature branch only when I ask for it.
