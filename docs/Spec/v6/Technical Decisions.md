Back to [[Home]]. See also [[Spec/v6/Scope|Relay Scope]]. The app's: [[Spec/Technical Decisions|Technical Decisions]].

## Decision: the relay is an app of its own, sharing nothing with a core but the wire
The relay is the one part reachable from my phone, so it's the likeliest to be attacked, and a server may run it beside a core. Kept apart (its own binary, module and process, no core files, user or code), taken over it can reach a core only through what SSH and the core's forced command allow: `serve --read-only`. serve's protocol and its contracts are the whole interface, so the relay and the core change apart, tied only by the protocol number. A relay machine runs nothing that could run a model or a program.

### Rejected
- **The relay as a kind of core install** (`--relay`): the whole core on a machine that needs a web server, and the relay's process able to do what the core's code can
- **A second binary from the core's module**: the core's packages a build tag away, and the two drifting together instead of through a contract
- **Reading a core's files on the same machine**: a compromised relay with a core's state in reach, and two ways of reading a core instead of one
- **The relay connecting through a desktop**: a desktop that sleeps or roams would take every core with it

## Decision: the relay shows each core apart, offline instead of red
On my phone I want to see which machine is in what state. A desktop that's asleep is offline, not broken, and pooling every core into one status would hide which one needs me.

### Rejected
- **The desktop's rolled-up health on the relay**: one colour for everything, and an asleep laptop red all night

## Decision: the relay has its own sign-in, one admin with a password, and no TLS of its own
Each layer protects itself: the network decides who can reach the relay, and the relay decides who can read it, so a mistake in one (a port left open, a tailnet shared with someone) doesn't hand over the other. A password with a session cookie is the least that does it and works in a PWA. Users are a list with roles from the start, holding one admin for now, so more users who each see some cores add rows, not a redesign. HTTPS stays with what's in front of the relay: everyone running one already has a way to reach their machines (a tailnet, a VPN, a reverse proxy) that brings certificates.

### Rejected
- **No sign-in, the network alone**: one layer, and one mistake in it exposes every core's runs
- **HTTP basic auth**: the password on every request, no signing out, and browsers' prompts handle a home-screen app badly
- **Passkeys**: the better sign-in, but more to build, and they need HTTPS and a stable origin before the first sign-in; they can come with more users
- **Signing in through another provider** (OAuth, the tailnet's identity): ties the relay to one provider or network
- **TLS in the relay** (certificates from files, or ACME): certificates to manage, when Tailscale, Caddy or nginx already do it

## Decision: the relay ships as a binary, and how it's confined is mine, with examples
Containers, systemd and plain users are each how someone already runs services; building one in (an image to publish, an installer that makes a system user) would choose for everyone and be one more thing to secure and release. The binary needs no root and writes only its state folder, so any of them can confine it; the examples (a non-root container with a read-only root, a systemd unit with a dynamic user and sandboxing) show the confinement I'd want. What it may ask of a core is decided on the core, by the forced command on its key, which the relay can't change; the relay checks the session is read-only before using it, so a key left unrestricted is caught at `remotes add`, not after a compromise.

### Rejected
- **A container image as the way to install it**: an image to build, publish and patch, for what a Dockerfile example lets me build myself
- **An installer that also makes a system user and a hardened unit**: root to install, and one way of running it chosen for everyone (the install script only puts the binary in place)
- **Read-only decided by the relay** (`serve --read-only` only because the relay asks): a compromised relay would ask for more
- **A restricted key as advice only**: a relay with an unrestricted key would work, and nothing would say so until it mattered

## Decision: the relay guards what's within its reach
What the relay controls it keeps closed by default: it listens only on this machine until I give it another address, and warns when I do, since without HTTPS in front the password crosses the network readable; its connections can only read. The warning is advice; the read-only key is the one block, since the relay's whole safety rests on it (see above).

### Rejected
- **Refusing a relay address beyond this machine**: the app can't know what's in front of it; a warning says what's at stake
- **Getting certificates for it**: what's in front of it (Tailscale, Caddy, nginx) already does

## Decision: relays on Linux only
Like a server, a relay is a service on a machine that's always on, which is almost always Linux; its binaries are built for Linux (amd64, arm64) only, and the examples are a container and a systemd unit.

## Decision: server-rendered pages, nearly no JS
The relay is a Go server that already holds what the pages show, so it renders them: one layer, tested in Go with the rest of the relay, and pages that work with scripts off. A phone is the client, so pages that are plain HTML load fast and keep nothing in the browser. What only a script can do stays in two small files: reloading the page when a core changes, and the service worker a home-screen app needs. Sign-in is a plain form, guarded against other sites by the `SameSite=Strict` cookie and an origin check, with no tokens to manage.

### Rejected
- **A JS app on a JSON API**: two layers to keep in step, the API and the app that draws it, the app untested in Go
- **Reloading on a timer instead of the change stream**: pages either stale or reloaded for nothing
- **CSRF tokens**: machinery for what the cookie's `SameSite=Strict` and the origin check already refuse

## Decision: times in the relay's time zone
The pages are rendered on the relay, which can't know the browser's zone without a script or a setting; the relay's `TZ`, set in each example, is the zone of the person who runs it, which is almost always the zone they read it in.

### Rejected
- **Converting times in the browser**: a script on every page, for what `TZ` already says
- **A time zone setting in `relay.yaml`**: a second way to say what `TZ` says
