# vpnway

**Per-app split tunneling for Linux.** Choose which applications use your
NetworkManager VPN and which use your normal connection — no more all-or-nothing VPN.

[🇪🇸 Español](README.es.md)

![Go 1.26](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![Platform Linux](https://img.shields.io/badge/platform-Linux-FCC624?logo=linux&logoColor=black)
![License MIT](https://img.shields.io/badge/license-MIT-green)
![GUI Fyne](https://img.shields.io/badge/GUI-Fyne-5B4B8A)
![Version 1.0.0](https://img.shields.io/badge/version-1.0.0-blue)

> **Status:** version 1.0.0. Developed and tested on Ubuntu 26.04 (amd64).

---

## Contents

- [Why vpnway?](#why-vpnway)
- [Screenshots](#screenshots)
- [Features](#features)
- [The two modes](#the-two-modes)
- [How it works](#how-it-works)
- [Install](#install)
- [Quick start](#quick-start)
- [CLI reference](#cli-reference)
- [VPN compatibility](#vpn-compatibility)
- [Configuration](#configuration)
- [Security](#security)
- [Project layout](#project-layout)
- [Build from source](#build-from-source)
- [Testing](#testing)
- [Troubleshooting](#troubleshooting)
- [Limitations](#limitations)
- [Contributing](#contributing)
- [License](#license)

---

## Why vpnway?

A VPN is usually all or nothing: either your whole computer goes through the
tunnel, or nothing does. That is a problem when you only want the VPN for some
things:

- Watch content from another country **in your browser over the VPN**, while
  Spotify and games stay on your **fast local connection**.
- Protect everything with the VPN **except your banking app**, which blocks
  foreign IPs.
- Send only a single CLI tool (`curl`, `git`, a downloader) through the tunnel
  without slowing down the rest of the desktop.

vpnway puts each application behind the network exit you choose. It works on top
of a NetworkManager VPN (OpenVPN, WireGuard, …) without changing how
NetworkManager is configured.

## Screenshots

| VPN-only mode | Direct-except mode |
|---|---|
| ![vpnway in VPN-only mode](screenshots/vpn.png) | ![vpnway in direct-except mode](screenshots/direct.png) |

| Kill switch active | Service stopped |
|---|---|
| ![Selected apps blocked because the VPN is down](screenshots/blocked.png) | ![vpnway with the service stopped](screenshots/off.png) |

| Add an application |
|---|
| ![Add application window](screenshots/add.png) |

## Features

- **Two modes** — `vpn-only` (only the chosen apps use the VPN) and
  `direct-except` (everything uses the VPN except the chosen apps).
- **Per-app, inherited by children** — the selection is a network namespace, so
  every process an app spawns stays on the same path.
- **Works with snap and flatpak** — including the Firefox snap.
- **Real kill switch** — if the selected exit goes down, those apps lose network
  access instead of silently using the other route.
- **Isolated browser profiles** — run your normal browser and a VPN browser side
  by side.
- **CLI and GUI** — full command-line interface plus a Fyne desktop window.
- **Leaves NetworkManager untouched** — no NM plugins, no profile edits.
  Uninstalling restores the network exactly as it was.
- **No IPv6 leaks** — IPv6 is disabled inside the namespace.
- **DNS that follows the app** — a small DNS proxy inside the namespace keeps
  name resolution working for apps that ignore systemd-resolved (e.g. snap
  Firefox).
- **No gaps while reloading** — routing rules are swapped atomically between two
  alternating rule sets.
- **Built-in diagnostics** — `vpnway doctor` and `vpnway check` show what is
  wrong and whether traffic is really taking the expected path.

## The two modes

| Mode | Rest of the system | vpnway apps | Typical use |
|---|---|---|---|
| `vpn-only` | Direct (LAN) | **VPN** | Use the VPN for one or two apps without slowing everything else down. |
| `direct-except` | VPN | **Direct (LAN)** | Stay protected by default, with exceptions (banking, games, streaming). |

Defaults: `vpn-only`, kill switch **on**, LAN access **on**. You can switch modes
at any time; changing settings asks for administrator authentication.

## How it works

vpnway runs selected applications inside a dedicated **network namespace**. The
namespace has a single virtual link to the host, and policy routing on the host
decides whether that link goes out through the VPN or through the normal
connection.

```
┌──────────────── user session ────────────────┐      ┌──────────────── root (systemd) ────────────────┐
│ vpnway CLI / GUI                             │      │ vpnway daemon                                  │
│  ├─ writes environment in $XDG_RUNTIME_DIR   │      │  ├─ netinfo: ip / nmcli                        │
│  └─ pkexec vpnway-exec ──────────────────────┼─────▶│  ├─ netns: namespace + veth                    │
│                                              │      │  ├─ rules: ip rule/route + nftables            │
│ vpnway-exec (root → setns → setuid)          │      │  ├─ DNS proxy 127.0.0.53 (inside the namespace)│
│  └─ execve(app) inside the namespace         │      │  └─ /run/vpnway/status.json                    │
└──────────────────────────────────────────────┘      └────────────────────────────────────────────────┘
```

Inside the namespace there are only `lo`, `vw-ns` (`10.153.0.2`) and a default
route via `10.153.0.1`. On the host side, `vw-host` (`10.153.0.1`) is where the
traffic comes out, and `ip rule` sends it to the VPN interface or to the LAN
interface depending on the mode.

`10.153.0.1` and `10.153.0.2` are private point-to-point addresses
(`10.153.0.0/30`) for the virtual link between the host and the namespace. They
are not your public IP: they never leave the machine, and the address a remote
server sees is always the VPN's or your ISP's.

### Why a network namespace?

The first approach considered was marking packets by **cgroup v2** with nftables.
It was rejected after measuring it on a real machine:

- **Snaps** (Firefox on Ubuntu) move themselves into their own transient scope.
- Chromium, Brave and Spotify create their own scope but leave helper processes
  (for example the *NetworkService*) in the launcher's scope.
- A socket's cgroup is fixed **when the socket is created**, so moving processes
  afterwards is not enough.

A network namespace has none of those problems: every descendant inherits it, and
neither `snap-confine`, nor `bwrap` (flatpak with `--share=network`), nor cgroup
changes can move a process out of it.

### Processes

| Process | Started by | Privileges | Job |
|---|---|---|---|
| `vpnway daemon` | systemd (`vpnway.service`) | root, with a narrow capability set | Keeps the namespace, routing, NAT and DNS up to date. |
| `vpnway-exec` | `pkexec`, from the CLI or the GUI | root at first, then drops to your user | Enters the namespace and executes the app. |
| `vpnway` (CLI/GUI) | You | Your user | Configures, launches apps and shows status. It never writes to `/etc` directly: it asks for permission with `pkexec`. |

### Routing and kill switch

- The daemon detects the active VPN and the direct (LAN) exit from `ip route` and
  `nmcli` on every tick (every 2 seconds).
- Two alternating sets of rule priorities and routing tables are used. `Apply`
  fills the **inactive** set, activates it, and only then deletes the old one. If
  any step fails, the new set is rolled back and the previous one stays intact —
  so there is never an instant without rules.
- The namespace default route is `unreachable` when the selected exit is
  unavailable and the kill switch is on. Selected apps simply lose connectivity;
  they do not fall back to the other path.
- Outbound traffic from the namespace is masqueraded with nftables. If Docker or
  ufw left the `FORWARD` chain in `DROP`, vpnway inserts the minimal idempotent
  accept rules and removes them on shutdown.

### DNS

- Apps using glibc + `nss-resolve` reach systemd-resolved over its socket.
- Apps that read `/etc/resolv.conf` directly (notably the Firefox snap, which
  ships its own `nsswitch`) find vpnway's DNS proxy at `127.0.0.53` inside the
  namespace, which forwards to the real system resolver.
- In `vpn-only`, queries for the VPN's DNS servers are pinned to the tunnel. See
  [Limitations](#limitations) for the `direct-except` caveat.

## Install

### Requirements

- **Ubuntu 26.04 (amd64)** — the `.deb` is built and tested for this target.
- **NetworkManager** with an active VPN connection (OpenVPN, WireGuard, …).
- `systemd`, `iproute2`, `nftables`, `polkit`/`pkexec` (declared as package
  dependencies).
- A desktop session for the GUI (the CLI and the service work without one).

### Install the package

Download the `.deb` from [GitHub Releases](https://github.com/Cue2g/vpnway/releases/latest):

```sh
sudo apt install ./vpnway_1.0.0_amd64.deb
```

If you built it locally, the file is under `build/`:

```sh
sudo apt install ./build/vpnway_1.0.0_amd64.deb
```

The service is enabled and started automatically, including after a reboot. Open
**vpnway** from the application menu or run `vpnway gui`.

Verify the installation with:

```sh
vpnway doctor
vpnway status
```

### Uninstall

```sh
sudo apt remove vpnway
```

Removing the package stops the service, removes routing rules, NAT, the veth pair
and the namespace, and leaves NetworkManager exactly as it was. `apt purge`
also removes `/etc/vpnway`, `/var/lib/vpnway` and `/run/vpnway`.

## Quick start

### GUI

1. Connect your VPN as usual (for example from NetworkManager).
2. Open **vpnway**.
3. Read the status badge at the top:
   - 🟢 **Protected apps** — your chosen apps go through the VPN.
   - 🟠 **Direct apps** — your chosen apps bypass the VPN (`direct-except`).
   - 🔴 **Blocked apps** — the VPN is down and those apps have no Internet
     (kill switch working).
   - ⚪ **Service off** — press **Start service**.
4. Pick a mode by clicking one of the two large cards.
5. Press **Add app** and choose from the list (Brave, Firefox, Spotify, …).
6. Press **Open** on the app row in the connection map, or use its
   **"(via vpnway)"** menu entry. The map also shows the two exit lanes (VPN and
   direct), the rest of the machine, and which apps are active; hover a row to
   highlight its link and click the VPN or Internet node for details.
7. Press **Check IP** to compare your normal IP with the one seen from vpnway.

Some apps are single-instance (Spotify, Discord, VS Code, …): close them before
opening them through vpnway, otherwise the existing window is reused. Known
browsers are the exception — vpnway gives them a separate profile, so both can run
at once.

### CLI

```sh
vpnway status                     # service and app status
vpnway add --desktop brave-browser
vpnway run --app brave-browser    # or: vpnway run -- curl ifconfig.me
vpnway mode direct-except         # switch mode (asks for authentication)
vpnway check                      # compare your normal IP and the vpnway IP
vpnway doctor                     # installation diagnostics
```

## CLI reference

| Command | What it does | Privileges |
|---|---|---|
| `vpnway gui` | Opens the window. | User |
| `vpnway status [--json]` | Service status, VPN info and running apps. `--json` prints everything as JSON. | User |
| `vpnway run [--no-isolate] -- CMD` | Runs `CMD` inside the namespace. | User (asks with `pkexec`) |
| `vpnway run [--no-isolate] [--detach] --app ID [-- extra]` | Runs a saved app. | User (asks with `pkexec`) |
| `vpnway apps` (alias `list`) | Lists your saved apps. | User |
| `vpnway installed` | Lists installed `.desktop` apps you can add. | User |
| `vpnway add --desktop ID` | Adds an installed app and creates its menu launcher. | User |
| `vpnway add [--name N] [--no-isolate] [--no-launcher] -- CMD` | Adds a custom command. | User |
| `vpnway remove ID` (alias `rm`) | Removes an app and its launcher. | User |
| `vpnway mode [vpn-only\|direct-except]` | Shows or changes the mode. | Changing: `pkexec` |
| `vpnway set kill-switch\|lan on\|off` | Changes the kill switch or LAN access. | Changing: `pkexec` |
| `vpnway vpn [NAME\|auto]` | Shows or fixes which VPN connection to use. | Changing: `pkexec` |
| `vpnway ip` | Public IP as seen from outside the namespace. | User |
| `vpnway check` | Compares the direct IP with the IP inside the namespace. | User |
| `vpnway doctor` | Checks tools, helper, polkit, service and rules. | User |
| `vpnway apply` / `vpnway off` | Restarts / stops the service. | `pkexec` if not root |
| `vpnway version` | Prints the version. | User |
| `vpnway daemon` | Service mode, used by systemd. | root |
| `vpnway teardown` | Removes rules, NAT, veth and namespace (used by `prerm`). | root |

Exit codes:

| Code | Meaning |
|---|---|
| `0` | Success. |
| `1` | Error (configuration, service not ready, launch failed, …). |
| `2` | Bad arguments (reported by the `flag` package). |
| `3` | `status`: the service is stopped. |
| other | `run`: exit code of the launched application. |

Notes:

- `run` first checks that the service is alive (status published less than 15 s
  ago and rules applied). If not, it fails without launching anything.
- `run` warns if the program is already running outside the namespace.
- `mode`, `set` and `vpn` ask for permission with `pkexec`, save
  `/etc/vpnway/config.json` and send `systemctl reload` to the service.

## VPN compatibility

Detection reads the IPv4/IPv6 routes of the `main` table and the active
NetworkManager connections. If `vpn` is set in the configuration, only that
connection is considered; otherwise the first active `vpn` or `wireguard`
connection is used.

| VPN type | How it is detected | Status |
|---|---|---|
| OpenVPN managed by NetworkManager (e.g. TunnelBear, `tun0`) | Type `vpn` in NM + `tun*` interface | **Verified live.** |
| WireGuard managed by NetworkManager | Type `wireguard` in NM | **Verified live.** |
| OpenVPN or `wg-quick` started manually, outside NM | Default route on `tun*`/`wg*` | **Verified live.** |
| Any NM VPN whose device starts with `tun`, `tap`, `wg`, `ppp`, `ipsec`, `vti`, `proton`, `nordlynx` or `mullvad` | As above | Depends on the prefix and on how NetworkManager exposes the connection. |
| VPN with an unusual interface name (`tailscale0`, `cscotun0`, `CloudflareWARP`, `gpd0`, …) | Does not match the tunnel pattern | **Not detected** unless NM reports it as `vpn`/`wireguard`; even then, interface resolution by routes may fail. |
| VPN using its own routing tables or policy routing (e.g. Tailscale exit node) | Default route is not in `main` | **Not detected** (routes are read from `main` by design). |
| VPN with its own firewall that blocks `vw-host` | External nftables/iptables | May block traffic; not evaluated. |
| Several VPNs at once | Only one is used | The first one, or the one set in `vpn`. The rest are ignored. |
| Browser or extension "VPN" (HTTP/SOCKS proxy) | Not a network VPN | **Not applicable**: vpnway works at the system network layer. |
| Servers without NetworkManager (pure netplan/networkd) | No NM active connections | **Not supported** by NM detection; only the manual `tun*` path can work. |

**Short version:** OpenVPN and WireGuard managed by NetworkManager are the
intended cases. Other VPNs work if they create a `tun*`/`wg*`/… interface and put
their default route in the `main` table. Anything else needs testing.

## Configuration

### `/etc/vpnway/config.json` (global, conffile)

```json
{
  "mode": "vpn-only",
  "kill_switch": true,
  "allow_lan": true
}
```

| Field | Type | Default | Meaning |
|---|---|---|---|
| `mode` | `"vpn-only"` or `"direct-except"` | `vpn-only` | Routing mode. Any other value is a validation error. |
| `vpn` | text, optional | empty (auto) | NetworkManager connection name or UUID. Empty = the active VPN. |
| `kill_switch` | boolean | `true` | If the selected exit goes down, apps lose network access. |
| `allow_lan` | boolean | `true` | vpnway apps can reach the local network (printer, NAS, …). |

Missing file → defaults are used. Corrupt file → the service reports the error
and falls back to defaults. Writes are atomic (temporary file + `rename`, `0644`).

### `~/.config/vpnway/apps.json` (per user)

```json
{
  "apps": [
    {
      "id": "brave-browser",
      "name": "Brave",
      "exec": "/usr/bin/brave-browser-stable %U",
      "icon": "brave-browser",
      "desktop": "brave-browser",
      "isolate": true
    }
  ]
}
```

| Field | Meaning |
|---|---|
| `id` | Unique identifier (slug of the name or the `.desktop` ID). |
| `name` | Visible name. |
| `exec` | Command line, without `%u`, `%f`, … field codes. |
| `icon` | Icon name, if any. |
| `desktop` | Source `.desktop` ID, if added from the menu. |
| `isolate` | Use a separate profile (browsers only). |

## Security

vpnway needs root to create namespaces and change routing, but it keeps the
privileged surface as small as possible.

| polkit action | Executable | Policy |
|---|---|---|
| `org.vpnway.exec` | `/usr/libexec/vpnway/vpnway-exec` | `allow_active=yes`, everything else `no` |
| `org.vpnway.admin` | `/usr/bin/vpnway` | `auth_admin_keep` (active), `auth_admin` (rest) |

What the launcher helper guarantees:

- **User fixed by the system** — it takes the UID from `PKEXEC_UID` or
  `SUDO_UID`; it never accepts a UID as an argument.
- **Safe environment file** — opened with `O_NOFOLLOW`; must be a regular file
  owned by the target user, with no permissions for others, at most 1 MiB. It is
  deleted after reading, so the helper cannot be used to read someone else's files
  (for example a symlink to `/etc/shadow`).
- **No secrets on the command line** — the environment travels in a file, not in
  `argv`, which would be visible in `ps`.
- **Privilege drop** — `setns` on a locked thread, then `setgroups`, `setgid` and
  `setuid` to the user. It then verifies that it cannot return to root and calls
  `execve`.
- **Not setuid** — `vpnway-exec` has no SUID bit; only `pkexec` runs it.

The service itself uses `NoNewPrivileges=yes` and a restricted
`CapabilityBoundingSet` (`CAP_NET_ADMIN`, `CAP_NET_RAW`, `CAP_NET_BIND_SERVICE`,
`CAP_SYS_ADMIN`, `CAP_SYS_PTRACE`, `CAP_DAC_OVERRIDE`, `CAP_KILL`). It deliberately
does not use `ProtectSystem`, `PrivateTmp` or similar options, because they create
a private mount namespace that would hide `/run/netns/vpnway` from the rest of the
system.

## Project layout

```
cmd/vpnway/          CLI, GUI and daemon entry point
cmd/vpnway-exec/     privileged helper (static build, not setuid)
internal/cli/        subcommands and usage
internal/config/     modes, /etc/vpnway/config.json, apps.json
internal/daemon/     detect → apply → publish loop
internal/netinfo/    VPN, gateway, DNS and direct-exit detection
internal/netns/      namespace and veth setup
internal/rules/      ip rule/route and nftables plans (pure builder + applier)
internal/nsenter/    the only setns(2) calls and the final exec
internal/dnsproxy/   DNS proxy inside the namespace
internal/gui/        Fyne window; the logic lives in gui/vm (no Fyne)
packaging/           .deb tree, systemd unit, polkit policy, NM dispatcher
scripts/             package verification
itest/               real integration tests (build tag `integration`)
```

The dependency rule is simple: low-level packages do not know about high-level
ones, and `wiring` is the only package that connects everything to the real
system. `execx.Runner` is the seam used to fake commands in tests.

## Build from source

Requirements: Go ≥ 1.26, `gcc`, `libgl1-mesa-dev` and `libxxf86vm-dev`.

```sh
sudo apt install golang gcc libgl1-mesa-dev libxxf86vm-dev
make test
make deb
sudo apt install ./build/vpnway_1.0.0_amd64.deb
```

`make deb` runs the full test suite first: if anything fails, the package is not
built. It then builds `bin/vpnway` (CLI/GUI/daemon, cgo + Fyne) and
`bin/vpnway-exec` (static helper, `CGO_ENABLED=0`), packages the `.deb` and runs
`scripts/check-deb.sh` on it.

| Target | What it does |
|---|---|
| `make test` | Format check, `go vet` and all tests. Required before building. |
| `make build` | `test` + binaries in `bin/`. |
| `make deb` | `test` + `build` + `.deb` + package check. |
| `make install` | Installs the `.deb` with `apt` (asks for sudo). |
| `make itest` | Real integration tests (requires root, an active VPN and the installed package). |
| `make cover` | Coverage report in `build/cover.html`. |
| `make icon` | Regenerates the SVG icon. |
| `make clean` | Removes `bin/` and `build/`. |

## Testing

The project rule is: **nothing is built or packaged without passing all tests.**

| Level | Coverage | How |
|---|---|---|
| Unit | Every package. All system interaction goes through `execx.Runner` or injectable paths. Real fixtures (`ip -j route`, `nmcli`, Brave and Firefox snap `.desktop` files). Golden routing plans under `internal/rules/testdata`. A/B rule swapping, rollback and idempotency. Environment-file security (symlink, owner, permissions, size). DNS proxy UDP/TCP end to end. GUI via the Fyne test driver (headless). | `make test` |
| Packaging | `control` fields, polkit XML, systemd unit (`systemd-analyze`), `.desktop`, script syntax (`sh -n`) and permissions, real dispatcher behaviour with a fake `systemctl`, icon matches `gui.AppIconSVG`. | `make test` (`./packaging`) |
| Package | `.deb` contents and permissions, static helper, every linked library provided by a package listed in `Depends`. | `scripts/check-deb.sh` (inside `make deb`) |
| Integration | Live service with a VPN, real public IP in both modes, DNS UDP/TCP inside the namespace, helper runs as the user inside the namespace, kill-switch route installed, no rules or nft table left behind after stopping. Optional live kill-switch test (`VPNWAY_ITEST_KILLSWITCH=1`). | `make itest` |

Coverage of `internal/` is between 93 % and 100 % in almost every package. The
exceptions are `nsenter` and `wiring`, whose root-only paths are exercised by the
integration tests.

## Troubleshooting

| Symptom | Check |
|---|---|
| "service is off" | `systemctl status vpnway`, `journalctl -u vpnway -e` |
| `vpnway status` says OFF but the service is running | Status is older than 15 s. Check `journalctl -u vpnway -e`. |
| An app takes the wrong route | Was it already running outside the namespace? Close it. Check that it appears under "Apps in vpnway" in `vpnway status`. |
| No DNS inside | `sudo ip netns exec vpnway getent hosts example.com`; check the query counter in `vpnway status`. |
| No network inside with the VPN connected | `ip rule`, `ip route show table 5151`, `sudo nft list table ip vpnway`, `sudo iptables -S FORWARD`. |
| No network inside with the VPN down | The kill switch is doing its job. |
| VPN not detected | `vpnway doctor`; `nmcli -t -f NAME,UUID,TYPE,DEVICE con show --active`; `ip -j route show table main`. Compare with [VPN compatibility](#vpn-compatibility). |
| `pkexec` asks for a password when opening apps | No polkit agent in the session, or the session is not "active" (e.g. over SSH). |
| `doctor` reports a missing helper | Reinstall the package: `/usr/libexec/vpnway/vpnway-exec` is missing. |
| General diagnostics | `vpnway doctor` |

## Closing the window

If anything is running inside vpnway when you close the window, it lists those
programs and asks for confirmation. On accept it closes them all (SIGTERM, then
SIGKILL after 5 seconds) and exits; on cancel nothing changes. This includes
programs started with `vpnway run`. The system service keeps running.

## Limitations

- **VPN detection** only sees NetworkManager VPNs, or tunnel interfaces with a
  known name, and only the default route of the `main` table.
- **One VPN at a time.**
- **Single-instance apps** (Spotify, Discord, VS Code, …) reuse an already-open
  instance. Close it before launching it through vpnway; the GUI and CLI warn you.
  Known browsers are isolated with their own profile.
- From the namespace you cannot reach system services that listen only on
  `127.0.0.1`, because the namespace has its own loopback.
- In `direct-except`, DNS for direct apps still goes through the system resolver
  (the VPN's DNS). The connection leaves directly, but some CDNs may return
  servers in the VPN's country.
- IPv6 is disabled inside the namespace (by design). vpnway apps do not use IPv6.
- Opening an app from the normal menu does not put it in vpnway: use the
  "(via vpnway)" launcher, the GUI or `vpnway run`.
- **NetworkManager is required.** Without it, VPN detection does not work.
- Sandboxed apps (flatpak, snap) work, but depending on their network
  configuration they may not honour the namespace. Firefox snap and Brave have
  been tested.
- The package is only built for **Ubuntu 26.04 amd64**.

## Contributing

Issues and pull requests are welcome. Before sending a change:

```sh
make test
```

Keep the existing style (standard library where possible, system interaction
behind `execx.Runner`, routing logic in pure functions, GUI logic in `gui/vm`).
If you touch packaging, run `make deb` as well: it validates the `.deb` contents
and dependencies.

By contributing you agree that your changes are released under the project
license.

## License

[MIT](LICENSE) © 2026 Gustavo Blanco
