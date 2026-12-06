Back to [[Home]]. The relay's pages: [[Spec/v6/Functional Requirements|Functional Requirements]] · [[Spec/v6/Technical Requirements|Technical Requirements]] · [[Spec/v6/Technical Decisions|Technical Decisions]]. The app: [[Spec/Scope|Scope]].

The **relay** shows every core's status read-only on my phone, as a web app. It builds on the core's servers and remotes ([[Spec/Requirements/Functional/Functional Requirements#Remotes|Remotes]]) and ships after them; until it does, its requirements live in these pages, and then move into the main spec pages.

## What the relay is
- **An app of its own** (`autono-relay`): it runs no routines and shares nothing with a core. It connects to cores over SSH, read-only, and serves their status to a browser (a PWA) on my phone
- **Shipped as a binary** for me to run as I like (examples for a container and for systemd), installed by the same install script with `--relay`
- **Able only to read from cores**: each core's `authorized_keys` line limits the relay's key to `serve --read-only`
- **Behind a sign-in**: one admin user with a password
- **One page per core**, each with its own status (offline, rather than red, when it can't be reached), its routines and hooks and their latest runs

## Not in the relay
- **Notifications** (Web Push to my phone) and **acting from the relay** (run, stop, acknowledge)
- **A Windows core** on the relay, as it can't be a remote
- **Relays on macOS or Windows**: its binaries are for Linux
- **More than one user**: one admin; users who each see some cores come later
- **Securing the network**: how the relay and my cores reach each other, and HTTPS in front of the relay, are mine to set up

## Pages to write when it ships
- **The relay's guide**: installing and running it (the examples), its `setup`, adding cores with the restricted read-only key, the network and HTTPS in front of it
