Back to [[Home]]. See also [[Spec/Requirements/Technical/Distribution|Technical: Distribution]], [[Guides/Getting started|Getting started]].

## Audience
- **Public**: anyone can install and update it, with no GitHub account
- **An app built on it chooses**: its releases can be public too, or private, for people it invites, who sign in to GitHub

## Install, update, uninstall
- **One command each**, without building from source, on macOS, Linux and Windows (experimental: unsigned, amd64)
- **Two kinds of install**: a desktop, or a server (`--server`, Linux only), which has no tray or window and starts with the machine once I let my user session keep running. An update keeps the kind
- **Verified**: only a release verified as the one published is installed, and nothing from it runs before that check
- **Never leaves the daemon stopped**: over a plain `ssh host command` too, it restarts the daemon, or changes nothing and says why
- **Starts at login**, the daemon and the UI, and is found where the OS keeps its apps
- **Updates keep everything**: automations, settings, sign-ins, trust and whether it starts at login. What an earlier version left is converted once, so nothing has to be set again; what can't be converted is shown until it is
- **An older version leaves a newer one's data alone**: it runs nothing, changes nothing, and is red, saying why
- **Uninstalling keeps my data** unless I ask for it to go too
- **Reinstalling a local build** is one quick command, with nothing to grant, enter or sign in to again
- **Homebrew**: a private tap, for invited people

## Updates
- **Automatic, unless I turn them off**: the daemon looks every hour and installs a newer release as soon as nothing is running. Nothing else holds it back. A notification says so afterwards, and opens what's new
- **Only published releases** with a download for this machine: never a pre-release or an unreleased commit. A development build, a build from the checkout and a Homebrew formula are never updated by themselves
- **A failed one says so**, and the version I had keeps working. The same release is tried again a day later, a newer one as soon as it's found, and the status is yellow until one succeeds
- **When releases can't be read**, it says why and changes nothing
- **It shows what it's doing** while it installs, and how it ended
- **Release notes**, the installed version's and a newer one's, are shown in the app

## Versions
- **Every install is a known version** (major.minor.patch), shown in the menu and by the CLI; development builds are marked as such
- **Cutting a release is one command**

## First-run setup
- **The installer asks for the model backend**, `none` included, with setup's own question, and says what the choice still needs. It then offers the templates, when there are any. With no terminal, or on an update, it asks nothing
- **Setup is what only I can do**: choose a backend that works, sign in, grant permissions, and trust what's new. Each is a problem of the status, so it shows until it's done, and each asks before it changes anything. One I paused after turning it on isn't setup
- **Usable with nothing installed**: the status is grey, not a problem

## Installing through an LLM
- **I can tell an LLM** to find the repository and install the app, and it follows the instructions the repository keeps for it
- **It asks rather than chooses**, one question at a time
