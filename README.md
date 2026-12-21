[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

# codeagent-router

Reads the agent quotas T3 Code has cached on this machine and plans which model should run a task.

> 🇹🇷 Türkçe için [README.tr.md](README.tr.md)

---

## Quick Start

```bash
git clone https://github.com/sametbrr/codeagent-router && cd codeagent-router
make install        # builds into ~/.local/bin
codeagent-router status
codeagent-router plan "Tidy the dashboard filters"
```

It is a single binary and needs no network, no API key and no running service.

---

## Features

- **Local quota reading** — reads the Claude, Codex and Antigravity records in the T3 Code cache; it never contacts the accounts.
- **Works without T3 Code** — when T3 Code has no record of a provider but its program (`claude`, `codex`, `agy`) is installed, the provider is planned last with its quota shown as unknown.
- **Stale data is ignored** — a record older than 15 minutes, or one whose reset time has passed, is not used.
- **Economy and reserve levels** — 30% or less left in the narrowest window means economy, 10% or less means reserve.
- **Plans by risk** — one model for small tasks, a specialist plus an implementer for standard ones, and an independent review on top for critical ones.
- **Agent skill** — `skills/codeagent-router` lets an agent plan or hand out a task with the same rules.
- **Nothing is stored** — the CLI does not save the task text.

---

## Requirements

- Go 1.26 or newer to build (standard library only)
- T3 Code for quota figures. Without it the plan still works, with quotas unknown

---

## Installation

```bash
git clone https://github.com/sametbrr/codeagent-router && cd codeagent-router
make install          # codeagent-router into ~/.local/bin
make install-skill    # links the skill into ~/.agents/skills and ~/.claude/skills
```

Without the clone, the binary can write its built-in copy of the skill:

```bash
codeagent-router install-skill ~/.agents/skills
```

Set `INSTALL_DIR` to install the binary elsewhere. The skill links point at the clone, so `git pull` updates the skill; run `make install` again to update the binary.

### Uninstall

```bash
rm ~/.local/bin/codeagent-router ~/.agents/skills/codeagent-router ~/.claude/skills/codeagent-router
```

---

## Usage

```bash
codeagent-router status                                   # quota per provider
codeagent-router plan "Tidy the dashboard filters"
codeagent-router plan "Check the payment callback" --json
codeagent-router plan "Logo label" --only claudeAgent
codeagent-router plan "Report check" --skip codex --risk critical
echo "task text" | codeagent-router plan -                # keeps the text out of shell history
```

In an agent session: `$codeagent-router ile bu görevi yalnızca planla` to get a plan, or `$codeagent-router ile bu görevi ajanlara dağıt ve kontrol et` to delegate. The host and its permissions must support delegation.

The first entry of `routes` is the recommendation and the rest are alternatives. Exit code 2 means no plan was found or an argument was invalid.

---

## How It Works

1. Reads the `claudeAgent`, `codex` and `antigravity` JSON files in the local T3 Code cache. For Claude it uses the general window and the session when present. Codex needs both the session and the weekly window.
2. Orders the providers: Claude and Codex at normal capacity first, then the same two in economy mode, then Antigravity. Percentages are never added across providers.
3. Estimates risk with simple word rules. A task detected as critical cannot be lowered. An unknown target or an unsupported effort level is skipped.
4. Prints the plan. The CLI does not start tasks, change the active model or resume unfinished work.

The daily target is the remaining weekly percentage minus 10 points, divided by the days left. It is an indicator, not a measured task cost.

---

## Limitations

The T3 Code cache format is internal and may change.

**Workaround:** run `codeagent-router status` after a T3 Code update to confirm the quotas are still read.

Remaining quota does not prove that API billing is off.

**Workaround:** confirm separately that the chosen account is signed in with a subscription.

---

## Contributing

```bash
git clone https://github.com/sametbrr/codeagent-router
cd codeagent-router
make test
make build          # bin/codeagent-router
```

---

## License

MIT — see [LICENSE](LICENSE).
