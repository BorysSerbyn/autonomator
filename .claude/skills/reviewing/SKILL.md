---
name: reviewing
description: The values a change to autonomator is held to. Use when reviewing or planning a change, and before calling one done.
---

# Reviewing

**1. Complexity is the enemy.** Complexity is the length of the explanation: everything a reader must hold to predict what the code does — every type, case, condition, flag and exception. It is not how hard the ideas are. A clever design that captures the problem whole is complicated but not complex, and welcome when it makes that explanation shorter. A pile of simple types, flags and special cases is easy line by line and complex as a whole. The same behaviour can almost always be explained with much less; you just have to be creative. Lines and type counts are symptoms, not the measure.

**2. Tests aren't free.** Fewer is better; weigh each one. Ask for a test only when it's worth the weight it adds to every later change. Test behaviour, never structure.

**3. Decoupling is the guiding light**, from requirements to code, and usually the tool that reduces complexity. Each concept owns its logic and exposes a small surface; no cycles between concepts (`make coupling`), fixed by moving code where it belongs.

**4. Names are coherent with the concepts that are proximate to them in the codebase.** A person should get a good idea of what something is just by reading its name, so be descriptive.

**5. No comments in code.** Reasons go in `docs/Spec/Technical Decisions.md`. Only compiler and tool directives stay, and text that is data (see that file's no-comments decision).

## Terms

- **Complex**: measured by Kolmogorov complexity, the length of the shortest explanation that lets a reader predict what the code does, counting every type, case, condition, flag and exception they must hold.
- **Complicated**: hard to grasp. Not the same as complex: a clever design that captures the problem whole may be complicated and still short to explain. Whether it's the good or the bad kind depends on whether it's complected.
- **Complected** (Rich Hickey's word): braided together so that none of the parts can be understood apart from the others. It's what makes complicated code bad, and how code becomes complex.
