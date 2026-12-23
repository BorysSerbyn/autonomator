Back to [[Home]]. See also: [[Spec/Technical Decisions|Technical Decisions]] · [[Plans/Future|Future plans]].

# Lessons from control theory and the design's other ancestors

The app's design (a graph of nodes, one loop that writes, sensors, controllers, actuators and reporters) wasn't taken from a framework, but it has ancestors: Kubernetes' reconcile loop, Elm and Bubble Tea, Redis and Datomic's single writer, mgmt, systemd, Terraform, incremental build systems, and control theory. A research pass read those projects' docs for lessons beyond the finalizer. This page keeps what it found, so each lesson can be taken, parked or dropped when its time comes. Nothing here is planned.

## First: what control theory has to teach, more broadly

Of all the ancestors, control theory is the closest: sensor, controller and actuator are its own words, used here in their original meaning, and the rule that an actuator never reports its own deeds is standard there while unusual in software. The research pass below only touched it (open and closed loops, and estimating what isn't measured). So the first thing to do is a proper look at the field, before going through the seven lessons.

The usual picture of a control loop is a thermostat:

```
                 what you want (20°C)
                        │
                        ▼
  sensor ───────► controller ───────► actuator
(thermometer)    (compares,          (heater)
     ▲            decides)               │
     │                                   ▼
     └──────────── the room ◄────────────┘
```

| Control theory | Here |
|---|---|
| The plant: the thing controlled, which can only be measured and pushed on | The outside: files, apps, the keychain, the OS |
| Sensor: measures the plant | Sensor: reads the outside, writes the state |
| Controller: decides from measurements | Controller: reads the state, writes the state |
| Actuator: pushes on the plant | Actuator: reads the state, changes the outside |
| The signal wires between them | The state |

The actuator doesn't report that it acted: whether it worked is learned by measuring again, which is the feedback loop. A reporter has no place in the loop. Whether it's a kind of its own outside it (as a plant has an alarm panel that watches and tells, and controls nothing) or one of the other three in disguise is an open question, shelved for now.

A way of seeing it to pick up from: some gaps no actuator can close. The app can't grant itself a permission or fix a person's file, so it tells the person, and the loop closes through them. In that loop the person is what's acted on, the frontend that puts a notice on screen does the acting, an acknowledgement is the measurement that it arrived, and the reporter is what decides what to tell. My reading is that this makes a reporter an actuator whose effect is indirect; the other reading is that it makes it the controller of the loop that runs through the person, set apart from other controllers only by reading the status. Not settled.

Ideas to look into, each with the question it raises here. These are candidates, not findings:

- **Open and closed loops.** Which actuators act without anything measuring the result? The keychain cleanup is one (lesson 2). Are there others?
- **Stability and oscillation.** When can a sensor and an actuator on the same thing chase each other? The cures in use are skipping a write that changes nothing and limiting the rate. Is there a rule that says when a loop is safe, in place of checking each pair?
- **Hysteresis and dead bands.** A thermostat doesn't flip at exactly 20°C. Where does the app flip back and forth at a threshold (a problem that appears and recovers repeatedly, a notice told again and again)?
- **Observability.** Can everything the app acts on be measured? A fact the app decided with no sensor to check it is an estimate, and it drifts. Which facts are those?
- **Controllability.** Is there anything the state says should be so that no actuator can make so?
- **Setpoint and measurement.** The field keeps "what I want" and "what I measured" as separate signals; here both live in the state. Does naming the two kinds of fact make anything shorter to explain?
  - **Worth understanding first what this means here, before weighing it.** It isn't understood yet, and nothing is decided. The question to start from: what is this app's desired state?
  - **A later thought, still being worked out:** the control loop exists mostly because of installed things, automations above all, and for any other dealings the app has with the outside. It isn't useful for state the app manages itself, such as a setting: there, what's wanted and what is are one and the same.
  - **One distinction that sharpens it,** and the one I found insightful. "The loop makes a person's files reflected in the app's state" is two steps, and only the second is the loop:
    1. Reading a file into the state is how the want comes in. That's reading the dial. A sensor does it, and nothing is being corrected.
    2. The loop is what makes the outside match that want. The automation needs an app open, a permission granted, a backend reachable, a run started at 9. The loop makes those so, or shows a problem where it can't.

    So the app's state isn't what gets controlled. The world is, and the state is where the want and the measurement meet.
  - A first attempt at an answer, as a starting point only: what's wanted is in a person's files (an automation, a stream, the config), in their decisions through commands (trusted, paused, closed), and in what controllers work out from those ("this app should be open"); what's measured is what a sensor read from the outside; and runs, gaps, notices and seen IDs are neither, they're records of what happened.
- **Delay and lag.** A loop that acts on old measurements overshoots. Where does the app act on a reading that may be stale (a poll every few minutes, a status with a time it's valid until)?
- **Feedforward.** Acting on a known cause before its effect is measured. Is that what a command through the socket is?
- **Disturbance.** What changes the outside that isn't the app: a person editing files, another program, the OS. The standard says a sensor never reads what only the app writes; is "who else can change it" the general form of that rule?

What to bring back: for each idea, whether the field has a name and a known answer for something already hit or likely to be hit, and whether adopting its word makes the standards shorter.

## Then: the lessons from the other ancestors

Below is a summary of the report. Nothing in it is decided or started. Claims about other projects were checked against their docs unless marked as inference; claims about this app's code come from reading `graph-components`, not from running it.

## The seven lessons, each a yes or no

### 1. Forgetting follows from what the files name
Kubernetes' garbage collector deletes what no owner references any more; Terraform's state is a list of what it made. Both act on how things are now ("level-triggered"), not on the event of a deletion.

Here, deleting through the app runs seven forgetters; removing a folder by hand runs none. One rule would replace them: anything kept for a thing that no file names any more is forgotten. Deleting by hand and by command become the same event. Settings in the config file would stay a deliberate step, because that file is a person's.

Found on the way, from reading: a thing deleted by hand probably leaves its secrets in the keychain for good, and a new folder with an old name inherits the old one's saved facts (its pause, its clock marks, its gaps).

*Looked at since, and left as it is.* The broader rule would let a folder that's briefly absent (a disk not mounted yet, a checkout in progress) lose everything kept for it, and deleting by hand is rare enough that the leftovers cost little. Items 2 and 3 of the open questions in issue #262 carry the full reasoning.

### 2. The keychain cleanup runs blind
In control-theory terms it's open-loop: the actuator deletes and never learns whether it worked, which is why its list can't shrink. Two ways out:
- **Close the loop:** a sensor confirms the keys are gone. It rubs against "a sensor never reads what only the app writes".
- **Keep no list:** the secrets store lists its keys, and the actuator deletes what exists but isn't wanted. A fact, a mutation and a special case go, and hand deletion is covered. Not checked: that all three operating systems' keychains can list.

The report prefers the second.

*Looked at since: neither, and there's no list.* No secrets store here can list its keys (on macOS the keychain is reached through `/usr/bin/security`), and the keychain is keyed by the product, not by the config folder, so a second daemon on another config would delete every real secret as "not wanted". So a thing's secrets are deleted before the thing is, and a delete is refused while the keychain won't let them go: nothing is ever left to forget.

### 3. Judge only what a change named
Incremental build systems (Salsa, Shake, Bazel's Skyframe) recompute only what depends on what changed, and stop early when a result comes out the same. They have to track what each computation read. This app doesn't: a node judges only from itself, so what a judgement depends on is known in advance.

> **This could win back a measured regression.** CPU under load has risen across releases: with the regression harness's fixed load (1,200 events, 960 runs), v6.6.0 used 9.7 CPU-seconds, v7.2.0 11.5, v8.4.1 18.5, and the graph branch 17 to 20. A profile of v7.2.0 against the branch puts the difference in what happens around each run: at its start and at its end the whole graph is judged, the status is written as a line the app's own stream reads back, and the plan is made again. Judging only what a change named is aimed at that cost, and `make perf` can show whether it worked.

So: keep each node's last problems, re-judge only the nodes the loop says changed and those directly above them, and stop when the result is the same. The hand-set "bookkeeping" mark goes. The price is that the rule "a node judges only from itself" becomes a correctness rule: a judgement that reads the time, another node or the disk directly would give a stale answer. Time becomes an input: a node says when its answer next changes.

### 4. An actuator's memory is three things, none of them state
- When it last tried belongs to the dispatcher, as client-go's work queue owns retries and backoff.
- Whether it failed is already its run's outcome.
- The bytes it last wrote are a cache: losing them changes cost, never behaviour.

*Overlaps issue #262, item 9.*

### 5. How durable a fact must be depends on who made it
Redis is the closest ancestor: one thread applies commands to memory, with a snapshot that can lose recent changes. Losing a sensor's reading costs nothing, since it's read again. Losing a person's decision (trust, pause, acknowledge) means the command said "done" and wasn't. Three proposals:
- A change that came through the socket is written to `state.json` before the command answers. This amends "at most once a second".
- A fact that summarizes a log is rebuilt from the log at start, so the two can't disagree after a hard kill.
- Runs carry the daemon's start ID (an "epoch"), so "running, from an earlier start" reads as interrupted without a step at startup. *Overlaps issue #262, item 1.*

### 6. "Inbox full" is an admission check, not a dependency
Kubernetes enforces a quota when a request comes in, not as an edge in the object graph. The usage budget already works this way here.

*Largely overtaken:* in the notification reshape an automation's cap reads its own fact, so the read across nodes is gone.

A broader point from systemd, to keep in mind: it keeps "my status depends on it", "it stays loaded because I reach it" and ordering as separate relations, where the graph's one edge carries all three. Each time an edge is wanted for one and not the others, it will feel like a dependency pointing the wrong way.

### 7. A second small app shows its health by a lease
It publishes a status with a time it's valid until, and the main app reads it with a sensor, as it reads a remote. Silence then reads as red, where push-only reporting can't tell "fine" from "dead".

*Not needed now:* the notifier became a node inside the app, not a second program.

## Where the design is unusual
The choices no ancestor makes the same way: the ones to defend, or to doubt on purpose.

1. **An actuator never writes the state, and nothing reports its own deeds.** Kubernetes controllers write status and remove their finalizers; Elm and Bubble Tea commands return a message; mgmt's `CheckApply` reports; Terraform updates its state. The rule here is cleaner. Its price is lessons 2 and 4: a sensor is needed wherever an outcome must be known, which hurts where the outside can't be read back. Keep it knowingly.
2. **A problem has no kind, and nothing stores a verdict.** Past Kubernetes in the direction it moved (it deprecated `phase`). The cost: nothing can say "red since 09:12" unless something stores it.
3. **A node judges only itself.** Stricter than Kubernetes or Salsa, and what makes lesson 3 sound. A strong reason to keep it.
4. **Writes are checked against the component's kind.** Nothing else known sorts its own hooks into four kinds and enforces it.
5. **Files are parsed on every ask, never held.** The purer choice; its cost is idle CPU.
6. **One writer, and submitting waits.** The least unusual choice: Redis, Datomic and Elm all do it.

## Vocabulary worth borrowing
| Here | Standard word | From |
|---|---|---|
| an actuator makes the outside match the state | reconcile; desired vs actual state | Kubernetes |
| an event is only a wake-up; a missed one loses nothing | level-triggered | Kubernetes |
| try again after a wait | requeue; backoff | client-go |
| what a thing keeps after its file is gone | orphan; garbage collection | Kubernetes |
| the actuator never learns if it worked | open-loop control | control theory |
| only the loop writes | single writer | Redis, Datomic, Elm |
| `state.json` | snapshot | Redis |
| seen IDs | idempotency keys | messaging |
| a run left running by a crash | stale lease; epoch | distributed systems |
| `validUntil` on the status | lease | Kubernetes |
| heard but not judged | early cutoff | build systems |
| a problem above hides those below | inhibition | Alertmanager |
| told once per open problem | alert deduplication | Alertmanager |

One clash: a Kubernetes "controller" is all four of this app's components in one loop. Control theory's "controller" is closer to the one here.

## Not worth chasing
Dependency-injection graphs (`fx`, `wire`), using controller-runtime itself, the actor model, event-sourcing everything, CRDTs, and Terraform's plan-then-apply in general.

## What the report couldn't check
kreconciler and gontroller, owner-reference UIDs in Kubernetes, OTP behaviours, and whether the three keychains can list keys by prefix.

## To decide
For each lesson: take it, park it, or drop it. Lessons 1 and 3 each remove a mechanism and bear on the most open questions, so they're the ones to read first.
