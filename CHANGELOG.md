## [0.21.33] - 2026-12-17

### Fixed
- Swap sizing tolerates the few MiB lost to per-swapfile metadata, so a 4G target made of two 2G files is not repeatedly recreated.

## [0.21.32] - 2026-12-17

### Added
- `mf harden swap` accepts `--swap-size` and `hardening.swap_size` in `mainframe.yml`, and adds swap idempotently instead of only creating a 2G file when missing.

## [0.21.31] - 2026-12-14

### Added
- `mf secrets set KEY --file PATH` / `--stdin` reads secret values without putting them in argv; refuses files wider than 0600.
- `mf doctor --parity` compares MCP sets, CLI versions, service units and secret files against a reachable fleet peer, read-only.

## [0.21.30] - 2026-12-14

### Changed
- mf secrets no longer exposes vendor-named commands; provision/publish are the only agent-store commands.
- The internal publish call no longer spawns a vendor-named subprocess.

### Added
- Test asserting no user-facing command names the secret-store vendor.

## [0.21.29] - 2026-12-14

### Fixed
- Asset cache is isolated per uid; a root-owned stale cache can no longer make `mf harden` run missing scripts.
- Extraction errors are reported instead of ignored, and a `.complete` marker prevents a partial cache from being reused.

## [0.21.28] - 2026-12-14

### Fixed
- earlyoom now avoids fail2ban, systemd-logind, systemd-timesyncd and caddy, so a memory spike cannot leave the host without security or time sync.
- fail2ban gets an OOMScoreAdjust=-1000 and Restart=on-failure drop-in to recover if killed.

## [0.21.27] - 2026-12-14

### Added
- mf git setup: one-command per-machine GitHub SSH onboarding - per-machine key generation, known_hosts, public-key registration, and SSH/HTTPS verification.

### Fixed
- Shared git config uses a PATH-resolved gh credential helper; mf apply no longer writes absolute helper paths via gh auth setup-git.
- mf doctor checks credential-helper portability and GitHub SSH setup.
- Managed SSH block is placed first so the per-machine key takes precedence over legacy shared keys.
- GitHub ssh -T verification accepts the success greeting despite exit status 1.

## [0.21.26] - 2026-12-13

### Fixed
- Agent-store token is never published from the canonical store; each machine keeps its own credential.

## [0.21.25] - 2026-12-13

### Fixed
- Agent store bootstrap parses the org id from the bootstrap token when no organization object is returned.

## [0.21.24] - 2026-12-13

### Fixed
- Agent store bootstrap now reads JSON from stdout and parses the org id from the bootstrap token.

## [0.21.23] - 2026-12-13

### Fixed
- Agent secret store project ID is written to a local file and referenced with {file:...}; no literal IDs in agent config.

## [0.21.22] - 2026-12-13

### Fixed
- Generated agent-store compose file binds 127.0.0.1:8090 only.

## [0.21.21] - 2026-12-13

### Fixed
- Local agent secret store now binds to 127.0.0.1 only, not all interfaces.

## [0.21.20] - 2026-12-13

### Added
- Vendor-neutral agent secret store: secrets.agent_store: managed in config and mf secrets provision / mf secrets publish. The current driver is hidden behind the generic API; no vendor names are needed in user config or commands.
- mf apply secrets provisions and publishes secrets to the local agent store when configured.
- Agent configs receive secret references as {file:...} paths, never literal tokens.
- mf new and mf capture templates use generic secret-store settings.

## [0.21.19] - 2026-12-08

### Added
- Generic DNS resolver config: dns.yml declares interfaces, servers, domains and default-route policy; mf dns apply / mf apply dns apply it and install mainframe-dns.service on Linux so public DNS survives a reboot. macOS uses networksetup. No resolver addresses are built into the framework.
- Services can declare after: and wants: unit dependencies so they start after DNS is restored at boot.
- mf dns status, a dns: pointer in the mf new template and a commented dns.yml scaffold.

## [0.21.18] - 2026-12-07

### Added
- Generic service autostart: config repos declare `services/<name>.yml` files and
  `mf apply services` renders native units — systemd user/system units on Linux
  and LaunchAgents on macOS — then enables and starts them idempotently. The
  framework defines no services itself; commands, paths, scope, type, restart
  policy, per-OS overrides and enable flags all come from the config repo.
- Fleet entries accept `services.enabled` (allowlist) and `services.disabled`
  (subtract from global defaults), matching the MCP selection model.
- `mf services list`, `mf services enabled` and `mf services status` for
  inspecting declarations and native unit state.
- New config repos scaffold a `services/` directory and declare `services:` in
  the `mainframe.yml` template.
## [0.21.16] - 2026-12-05

### Fixed
- The VXLAN peer reconciliation now runs as a boot unit (`mainframe-k3s-network.service`)
  with a persistent copy of `k3s-network.sh` in `/usr/local/sbin`. The first fix
  installed only the FORWARD unit, so FDB entries could still be lost on the next reboot.

## [0.21.15] - 2026-12-05

### Fixed
- Added `mainframe-forward.service`, installed by the firewall and `mf doctor --fix`, so
  `FORWARD` stays `ACCEPT` after ufw or docker runs at boot. A reboot exposed the policy
  reverting to `DROP`, which breaks flannel pod-to-pod traffic.
- Added `lib/k3s-network.sh` and the `k3s-network` hardening section. It reads each node's
  flannel `public-ip` and `VtepMAC` annotations and repairs missing VXLAN FDB entries.
  Existing peers did not learn a replacement node's route, so the new node's pods could
  not reach CoreDNS or pods on app-mf/data-mf.
- `mf harden firewall` now also reconciles the k3s forwarding/VXLAN state.

## [0.21.14] - 2026-12-05

### Fixed
- `mf doctor` only treats `k3s-agent.service` as a duplicate when it is still enabled.
  A disabled leftover unit from a server conversion no longer fails the check.

## [0.21.13] - 2026-12-05

### Fixed
- `mf harden firewall` now detects k3s and applies a `k3s` firewall profile instead of
  `tailscale-only`. The old profile dropped 6443, 2380 and 8472 and took the cluster
  down on app-mf and data-mf.
- `firewall.sh` no longer treats an inactive ufw with stale rules as an "existing"
  firewall; it applies the requested profile and enables protection.
- The k3s profile keeps SSH over Tailscale and public break-glass, public 80/443, and
  peer-restricted 6443, 2380, 10250, plus 8472/udp for flannel.
- Tailscale DNS is disabled by default and `/etc/resolv.conf` is repaired when it
  points at `100.100.100.100` without a working tailnet resolver.
- `mf recover` no longer writes invalid `AuthenticationMethods any`, and it disables a
  duplicate `k3s-agent.service` that would fight the k3s server for 127.0.0.1:6444.
- `mf doctor` now checks for duplicate k3s units and missing cluster firewall ports.

## [0.21.12] - 2026-12-05

### Fixed
- fail2ban hardening now restarts the service after writing its jail. `enable --now` does
  not reload an already-running fail2ban, so the admin IP and Tailscale `ignoreip` range
  previously stayed inactive until a manual restart.

## [0.21.11] - 2026-12-05

### Fixed
- fail2ban hardening now derives the admin IP from `mainframe-deadman client-ip` or
  `SSH_CONNECTION` when `SSH_CLIENT` is stripped by sudo, instead of whitelisting only
  `127.0.0.1`.
- The fail2ban template always ignores the Tailscale CGNAT range `100.64.0.0/10`, so a
  legitimate Tailscale admin can never be banned by failed-key noise.

## [0.21.10] - 2026-12-05

### Fixed
- `mf harden ssh` is now guarded by the selected sections, so `mf harden firewall` no longer
  reruns SSH hardening.
- Added the missing `firewall` hardening section. It runs the repo's `firewall.sh` in
  `prod tailscale-only` mode after SSH is verified, restoring ufw and its Tailscale SSH rule.

## [0.21.9] - 2026-12-05

### Fixed
- Embedded assets are re-extracted when the running `mf` version changes, instead of reusing
  `/tmp/mainframe-assets` from an older release. This made `mf update` install a new binary but
  keep executing the previous release's hardening scripts.

## [0.21.8] - 2026-12-05

### Fixed
- `mf harden ssh` now removes `00-recovery.conf` even when only the `ssh` section is selected.
  The audit block had swallowed the recovery cleanup and console check, so a host recovered with
  `mf recover` restarted sshd with invalid `AuthenticationMethods any`, which made hardening fail
  and left root password login enabled.

## [0.21.7] - 2026-12-05

### Fixed
- `mf harden ssh` now repairs an existing admin user instead of only configuring one it creates.
  - Reconciles mainframe-owned SSH keys (comments ending in `@mainframe`) into the admin
    user's `authorized_keys`, falling back to all root keys when no mainframe-owned key exists.
  - Ensures the admin user remains in `sudo` and `sshusers` and keeps passwordless sudo.
- SSH verification can use `SSH_TEST_KEY` (defaulting to `/root/.ssh/breakglass`) so a
  recovery break-glass key can prove admin access before root login is disabled.

### Why
A recovered VPS can have an existing admin user whose key or group membership was lost.
The previous code skipped that user entirely and then skipped SSH hardening, leaving root
password login enabled. This release makes the admin access repair idempotent.

## [0.21.6] - 2026-12-04

### Added
- `mf skills` command group to manage agent skills
  - `list` shows configured, managed, local-only and stale skills
  - `add <path>` copies a skill into the config repo and stages it
  - `remove <name...>` shows an exact plan, removes config and managed installs, and protects unmanaged skills
  - `sync` copies skills from config and prunes stale managed skills
  - Managed-skill manifest keeps installs in sync across machines; `mf apply` and `mf diff` report drift
- Local-first secrets: age-encrypted, peer-synced, standalone (no hub)
  - `mf secrets init` — generate age keypair for this machine
  - `mf secrets set/get/list/delete` — operate on local encrypted store
  - `mf secrets sync` — push encrypted secrets to all peers via SSH
  - `mf secrets sync --from <peer>` — pull secrets from a peer
  - `mf secrets peers add/list/remove` — manage peer machines
  - `mf secrets pubkey` — show this machine's public key
  - Each machine is standalone: no external dependency, works offline
  - If any machine dies, others continue working
  - `mf apply` reads from local store (no network needed)
- `mf secrets push-infisical` — sync local secrets to Infisical (optional broker)
- `mf secrets --mode=personal` — Bitwarden wrapper for personal secrets
- `--env=dev/prod` flag for `mf apply` (Rails-style, replaces --mode for environments)
- Machine identity credentials file (`~/.config/mainframe/infisical.env`)
- `mf secrets identity-create` — interactive setup for machine identity

### Changed
- Secrets backend switched from Infisical-hub to local-first (age-encrypted)
- `mf apply --mode=prod/dev` deprecated in favor of `mf apply --env=prod/dev`
- Infisical is now optional broker (for agent secret brokering), not primary storage

### Removed
- Bitwarden as machine secrets backend (kept for personal mode only)
- Infisical as primary secrets storage (kept as optional broker)

## [0.20.0] - 2026-11-27

### Added
- `mf chats` command group for peer-to-peer agent chat sync
  - `mf chats pull [fleet]` — idempotent pull from all reachable fleet machines
  - `mf chats push [fleet]` — push local chats to all reachable fleet machines
  - `mf chats status [fleet]` — per-machine sync status
  - `mf chats list` — list all chat sessions across agents (ZCode, OpenCode)
  - `mf chats daemon start/stop/status` — manage sync daemon
- Chat sync storage backend (MinIO + Litestream)
  - `storage/backend.conf` — MinIO endpoint, bucket, credentials
  - `storage/s3-adapter.sh` — generic S3/MinIO operations
  - `storage/litestream-adapter.sh` — SQLite replication via Litestream
  - `storage/sync-daemon.sh` — continuous sync daemon (MinIO + Litestream + file watcher)
  - `storage/launchd/` and `storage/systemd/` — daemon configs for macOS/Linux
- Per-agent chat adapters (ZCode, OpenCode) with capture/restore/watch
- GPG key sync from password manager (fetch, import, configure git signing)
- OpenCode agent support (install, config sync, chat sync)
- `mf apply` step 19: chat sync infrastructure (MinIO, Litestream, mc, sqlite3)
- `mf fleet sync` and `mf fleet apply` now trigger `mf chats pull` on each machine
- SQLite database merge on pull (INSERT OR IGNORE) instead of skipping existing files
- `mf chats list` handles missing sessions/tasks tables gracefully
- Embedded secrets backends in binary (fixes SSH/GPG key fetch)
- Chat sync under `agents/<name>/chats/` namespace for extensibility

### Fixed
- Shell scripts: `return 0` → `exit 0` (scripts run via `bash -c`)
- `.gitignore`: `secrets/` → `/secrets/` (was ignoring `lib/secrets/`)
- OpenCode install command (was using wrong npm package name)
- OpenCode data directory config (now uses global `~/.opencode/`)
- Fleet sync SSH command (removed `mf chats pull` from remote machines)
- known_hosts: added dev-mf host key for fleet connectivity
- Dotfiles migration: all `~/.dotfiles` references → mainframe paths
- Default git branch changed to `master`

### Changed
- `mf apply` step count: 18 → 19 (added chats step)
- `mf apply ssh-keys` and `gpg-keys` now work gracefully when vault is locked

# Changelog

## [0.16.0] - 2026-11-26

### Added
- macOS support: `lib/os/darwin.sh` with Homebrew, mise, MAS apps, Xcode CLI
- `mf apply` command — 16-step idempotent config application
  - Single/multi-step execution: `mf apply packages`, `mf apply shell git`
  - `--skip`, `--only`, `--list`, `--dry-run`, `--resume`, `--verbose` flags
- `mf init <url>` — clone config repos
- `mf capture` — scan machine and generate config files
- `mf diff` — compare machine state vs config
- `mf sync` — sync config between machines
- `mf secrets` command group (unlock, status, lock)
- Generic secrets backend interface (Bitwarden, env, extensible)
- SSH key management via password manager
- Agent config sync (ZCode, OpenCode, Claude)
- Custom install scripts (`install/*.sh`)
- Logging with timing, summary report, resume capability
- Embedded lib extraction (self-contained binary)
- Ghostty macOS config path support
- Package availability checks before brew install
- Git config sync with backup-and-replace
- `mf new` template updated with new structure

### Changed
- Refactored `apply.go` (506 lines) into 5 focused files
- `mf provision` defaults to dev mode
- OS detection now recognizes macOS (Darwin)
- `mf mcp install/test` support `--all` flag and multiple servers
- `mf mcp apply` preserves existing BW_SESSION

### Fixed
- Git identity now properly configured from mainframe config
- Zshrc autoload ordering (prepend_path before use)
- Ghostty theme name (Catppuccin Mocha)
- Terminfo references guarded
- Removed legacy references (reattach-to-user-namespace, oh-my-zsh, hub)

## [0.15.0] - 2026-11-18

### Added
- macOS support and `mf apply` command
- Embedded lib extraction

## [0.14.22] - 2026-11-17

### Fixed
- Doctor: drop psql from required tools
- Doctor: skip dev-tool checks on prod/k3s nodes