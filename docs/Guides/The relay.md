Back to [[Home]]. See also [[Guides/Remotes|Remotes]], [[Guides/Installing a server|Installing a server]]. Spec: [[Spec/Requirements/Functional/Functional Requirements#The relay|The relay]].

The **relay** (`autono-relay`) shows every core's status, routines, hooks and runs on your phone, read-only, as a web app. It's an app of its own: it runs nothing, holds no core's secrets, and reaches each core over SSH with a key the core limits to `serve --read-only`. Run it on a Linux machine that's always on (x86-64 or ARM64), with `ssh` installed.

## Install
```sh
curl -fsSL https://github.com/BorysSerbyn/autonomator/releases/latest/download/install.sh | bash -s -- --relay
```
No root needed. It puts `autono-relay` in `~/.local/bin` and its examples in `~/.local/share/autono-relay/examples`, and installs nothing of a core. It sets up no service: pick one of the ways below.

## Run it
The pages show times in the relay's time zone: set `TZ` (`Europe/Paris`, say) where it runs; each example has it. Give it the same `TZ` as your cores: the summaries a core writes (`1 run to catch up, Tue 8 Dec 13:00`) carry times in the core's own zone.

**As yourself**, to try it: `autono-relay setup`, then `autono-relay serve`. Its config is `~/.config/autono-relay`, its state (its SSH key included) `~/.local/state/autono-relay`.

**Docker or Podman**, from a copy of the examples (an update replaces the originals): a non-root user, a read-only root, the config mounted read-only, one state volume:
```sh
cp -R ~/.local/share/autono-relay/examples ~/relay && cd ~/relay
cp ~/.local/bin/autono-relay .
mkdir -p config && sudo chown 10001 config   # rootless Podman: podman unshare chown 10001 config
docker compose run --rm setup                # answer 0.0.0.0:8470 for the address, inside the container
docker compose up -d
```
Other commands run the same way: `docker compose run --rm setup remotes check`. Set `TZ` in `compose.yaml`. The port is published on `127.0.0.1` only, so `setup`'s warning about `0.0.0.0` is expected here.

**systemd** (a user made for it on each start, able to write only its state):
```sh
sudo install -m 755 ~/.local/bin/autono-relay /usr/local/bin/
sudo autono-relay setup --config /etc/autono-relay --state /var/lib/autono-relay
sudo cp ~/.local/share/autono-relay/examples/autono-relay.service /etc/systemd/system/
sudo systemctl enable --now autono-relay
```
Set `TZ` in the unit first. Its log: `journalctl -u autono-relay`.

**Restarting**: after `remotes add|remove`, restart the relay however it runs (`docker compose restart relay`, or restart `serve`). Under systemd, restart it after `setup` and `password` too (`sudo systemctl restart autono-relay`): the service reads a copy of `/etc/autono-relay`, made when it starts. Elsewhere a new password applies at once.

## Set it up
`setup` makes the relay's SSH key, then asks:
- **The address to serve on**: `127.0.0.1:8470` keeps it to this machine, with HTTPS in front ([[#The network and HTTPS]]). Any other address warns that without HTTPS the password crosses the network readable
- **The admin**: a name, and a password of at least 12 characters. `autono-relay password` changes it later, signing out every device
- **Your cores**: each added as below; skip them and add them later

## Add a core
1. **Give the relay's key read-only access.** `autono-relay key --command /home/me/.local/bin/autono` prints the relay's public key and the line for the core. `install.sh` puts `autono` in `~/.local/bin`, which the shell a forced command runs in doesn't have on its `PATH`, so give its absolute path on the core (as `which autono` says there). Don't write `~`: the shell where you type the command expands it to your home on the relay's machine, not the core's.
   ```
   restrict,command="/home/me/.local/bin/autono serve --read-only" ssh-ed25519 AAAA… autono-relay
   ```
   On the core, add that line to `~/.ssh/authorized_keys` of the user the core runs as. The relay only ever asks for a command that does nothing, so only this forced command serves it: a key without it is refused, with the line it needs.
2. **Accept the core's host key**, into the relay's own `known_hosts` (it never accepts one by itself). Check the fingerprint and answer yes. Only keys are tried, so it never asks for a password: it stops there, or logs you in if one of your own keys opens the core (then `exit`):
   ```sh
   ssh -o UserKnownHostsFile=~/.local/state/autono-relay/known_hosts -o PreferredAuthentications=publickey me@homelab
   ```
   With systemd, `sudo ssh -o UserKnownHostsFile=/var/lib/autono-relay/known_hosts -o PreferredAuthentications=publickey …`; with compose, `docker compose run --rm --entrypoint ssh setup -o UserKnownHostsFile=/var/lib/autono-relay/known_hosts -o PreferredAuthentications=publickey …`. `remotes add` says this command when the key is unknown.
3. **Add it**: `autono-relay remotes add homelab me@homelab --command /home/me/.local/bin/autono` (the same absolute path) connects first and saves it only if its key is restricted to `serve --read-only`. Then restart the relay.

`autono-relay remotes check` connects to each core and says how it went; `remotes list` shows each as last seen; `remotes remove <name>` forgets one.

## The network and HTTPS
Keep the relay off the open internet: leave it on `127.0.0.1` and put HTTPS in front, from a tailnet or a reverse proxy. Phones install the web app only over HTTPS.

**Tailscale**, on the relay's machine (only your tailnet can reach it):
```sh
sudo tailscale serve --bg 8470
```
It's then at `https://<machine>.<tailnet>.ts.net`.

**Caddy**, with a domain pointing at the machine (Caddy gets the certificate); limit who can reach it with a firewall or VPN:
```
relay.example.com {
	reverse_proxy 127.0.0.1:8470
}
```

**Behind Docker**, requests come from Docker's gateway, not loopback, so the relay ignores what the proxy says (HTTPS, the client's address) until you trust it, in `relay.yaml`:
```yaml
proxies: ["172.16.0.0/12"]
```
That's Docker's usual range; check the network the relay is on with `docker network inspect <network>` (its `Subnet`), as Docker and OrbStack may use `192.168.x` networks instead.
Then the cookie is `Secure` over HTTPS, and failed sign-ins slow only the address they came from, rather than everyone behind the proxy. `proxies` takes addresses or CIDRs; without it, only loopback is trusted.

The cores need no open port for the relay: it connects out to them over SSH.

## On your phone
Open the relay's HTTPS address and sign in. To add it to the home screen:
- **iPhone, Safari**: Share › Add to Home Screen
- **Android, Chrome**: ⋮ › Add to Home screen (or Install app)

It opens on its own, without the browser's bars. A page updates by itself within seconds while it's open. You stay signed in for 30 days from your last visit, until you sign out or the password changes.

## A core's graph
On a core's page, the graph button beside its name draws that core's tree, as the desktop app's graph does: the core in the middle, what it runs and needs on rings around it, each with its status dot.
- **Move around** by dragging and pinching; double-tap to zoom in, and use + and −. The corner button shows it all. Names show once you've zoomed to full size
- **Tap a thing** to light up what it's joined to and see its state in a card; **Open** goes to its runs when it's a routine or a hook. Tap elsewhere, or ×, to close it
- **Main loop**, at the top, switches to another view: how the app works, in one picture. Its button turns the picture into an hourglass, with the core's status as a large dot behind it: tap the dot to read the status, and again to go back to **Relies on**. It needs the relay and the core on the same version
- **Automations**, beside it: which streams feed your automations, and what's running and waiting its turn, live. Tap an automation to see its hooks. It needs the same version on both sides too
- **Evaluators** and **Control loops** are beside it when that core has `app.dev-mode` on. The first shows how the core works out each thing it shows, its status among them, and plays each change as it happens; it needs the same version on both sides too. The second shows how each thing is checked and kept as you asked, with its sensors coming up from the line marked outside and its actuators going back down
- **Relies on** goes back. It and **Control loops** each remember which kinds you hid
- **The chips along the bottom** say what each icon is. Tap one to hide that kind (it turns grey and dashed), and again to bring it back; swipe the row for the rest. It opens with the app's own machinery hidden

It follows the core while it's open. A core that says "serve doesn't run status" is older than the graph: it shows once that core updates. One without the switch is older than those views.

## Notifications
The relay pushes what turns red on your cores (a run that failed or was missed, a stream failing, an update) to your phone, and says when it hasn't reached a core for 2 minutes, then when it's back. What a routine sends you in its run stays on your desktops. Nothing from before the relay first reached a core is sent. After the relay has been off a while, it sends the newest 10 it missed, and one "<N> more notifications" for the rest.

On the cores page, open **Notifications**:
- **Notify Me** subscribes this browser (Web Push). On an iPhone, add the relay to the home screen first and open it from there. It needs the relay over HTTPS
- **ntfy**: paste a topic's URL (`https://ntfy.sh/your-topic`, or your own server's) and subscribe to that topic in the ntfy app. On a phone without Google Play services (GrapheneOS without sandboxed Play, say), ntfy is the one that gets through. A server on your network works; one on the relay's own machine (`localhost`) doesn't
- **Send Test Notification** sends one to every target. Each target is listed, and **Remove** removes it; a browser that unsubscribed is dropped by itself

Opening a notification opens the relay on the run, routine or core it's about.

Two settings in `relay.yaml`:
```yaml
push: false                                  # this relay follows notifications but sends none
heartbeat-url: https://hc-ping.com/<uuid>    # fetched after a test you send that reached every target
```
The heartbeat is fetched only when you send a test notification by hand, never on its own: a monitor hears from the relay only as often as you send one. If two relays watch the same cores, set `push: false` on all but one: nothing else stops both from sending every notification. Restart the relay after changing them.

## Update
The relay updates itself: when a newer release comes out, it downloads it into its state folder (`~/.local/state/autono-relay/update`, or the state volume), checks it against the release's `SHA256SUMS`, and restarts into it between notifications, whether it runs as yourself, in Docker or Podman, or under systemd. Its program and image stay as installed: each time it starts, it checks the update against the release again and starts it from the state folder, and until it reaches GitHub it runs the version it was installed with, trying again within the hour. An update that dies within its first minute isn't started again (stopping or restarting it yourself doesn't count): the relay stays on its installed version until a newer release, and says so. To try that one again, delete `update/bad` in its state folder and restart it. The cores page says when a newer relay is out, and why when it can't install it itself (its log says so too). An image built from an earlier example's Dockerfile has no CA certificates to reach GitHub with: copy the new Dockerfile from the examples and rebuild it once.

To update by hand instead, put `auto-update: false` in `relay.yaml` and restart it; the cores page then only says when a newer relay is out. Run the installer again:
```sh
curl -fsSL https://github.com/BorysSerbyn/autonomator/releases/latest/download/install.sh | bash -s -- --relay
```
Then put the new binary where it runs, and restart it:
- **Run as yourself**: restart `autono-relay serve`
- **Docker or Podman**: in `~/relay`, `cp ~/.local/bin/autono-relay .`, then `docker compose build && docker compose up -d`
- **systemd**: `sudo install -m 755 ~/.local/bin/autono-relay /usr/local/bin/ && sudo systemctl restart autono-relay`

The relay works with any core on the same serve protocol; a core on another shows as incompatible, saying which, until the older of the two updates.
