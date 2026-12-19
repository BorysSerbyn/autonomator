Back to [[Home]]. See also [[Guides/Getting started|Getting started]], [[Guides/Remotes|Remotes]].

A **server** is Autonomator with no menu bar app, tray or window: the CLI and the daemon, on a Linux machine that's always on (a home server, a VPS). Its routines and hooks run whether or not anyone is logged in, and you see them from your desktop by adding the server as a remote ([[Guides/Remotes|Remotes]]).

## Requirements
- Linux, x86-64 or ARM64, with a systemd user session (servers are Linux only)
- What your model backend needs, as on a desktop ([[Guides/Getting started#Requirements|Requirements]]). `secret-tool` isn't needed: a server keeps its secrets in a file

## Install
In an SSH session with a terminal (`ssh -t`, so the installer can ask you things):

```sh
curl -fsSL https://github.com/BorysSerbyn/autonomator/releases/latest/download/install.sh | bash -s -- --server
```

From a checkout, `./install.sh --server`. It installs the CLI and the daemon (the systemd user unit `autono-daemon.service`), with no tray and no app menu entry, asks which model backend routines run on, then offers to run setup. Without a terminal it asks nothing: run `autono setup` afterwards.

Updates keep it a server (automatic ones too). Without a terminal (`ssh host command`) they still restart the daemon, as long as lingering keeps your session running; when your session can't be reached at all, the installer changes nothing and says why. Running `install.sh` without `--server` turns it into a desktop, and `--server` over a desktop removes the tray.

## Keep it running
A systemd user session ends when you log out, and the daemon with it. To keep it running, and started when the machine boots, turn on lingering once (the installer says so while it's off):

```sh
sudo loginctl enable-linger $USER
```

`autono status` says whether the daemon is running; its log is in the journal (`journalctl --user -u autono-daemon`).

## Set it up
`autono setup` runs in the terminal, as on a desktop ([[Guides/Getting started#Set it up|Set it up]]). Everything else is done in the server's own terminal, over SSH, with the same commands: adding routines and plugins, trusting and turning them on, settings. Your desktop can see, run, stop, pause and resume them, but not add or trust them.

## Signing in without a browser
A server has no browser, so `autono auth login <server>` prints the address to open instead:

1. Open the address in a browser on any machine (your laptop) and sign in
2. The browser ends on a `localhost` address that doesn't load: copy that address from the address bar (or the code the page shows, if it shows one)
3. Paste it into the terminal and press Enter

Keys and tokens are pasted into the terminal as on a desktop. `--no-browser` does the same on a desktop, when its browser isn't the one you want to use. A sign-in on a server reads the address back from the terminal, so it's yours to run there: Claude tells you the command.

## The secrets file
A server keeps sign-ins and keys in `secrets.json` in its config folder (`~/.config/autonomator/`), readable only by you: the file is `0600` and the folder `0700`. `autono doctor` reports either one open to others, with the `chmod` that fixes it. Secrets are never printed and never in exported logs; back the file up as you would an SSH key.

## Notifications
A server shows none itself. The desktops that add it as a remote show its notifications, and acknowledging one there acknowledges it on the server ([[Guides/Remotes#Notifications from a remote|Notifications from a remote]]). On the server, `autono notifications list` lists them.
