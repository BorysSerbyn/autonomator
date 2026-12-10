---
name: reviewing
description: The values a change to autonomator is held to. Use when reviewing or planning a change, and before calling one done.
---

# Reviewing

**1. Complexity is the enemy.** Often the same exact functionality can be described with much less. This is almost always true; you just have to be creative.

**2. Tests aren't free.** Fewer is better; weigh each one. Ask for a test only when it's worth the weight it adds to every later change. Test behaviour, never structure.

**3. Decoupling is the guiding light**, from requirements to code, and usually the tool that reduces complexity. Each concept owns its logic and exposes a small surface; no cycles between concepts (`make coupling`), fixed by moving code where it belongs.

**4. Names are coherent with the concepts that are proximate to them in the codebase.** A person should get a good idea of what something is just by reading its name, so be descriptive.

**5. No comments in code.** Reasons go in `docs/Spec/Technical Decisions.md`. Only compiler and tool directives stay, and text that is data (see that file's no-comments decision).
