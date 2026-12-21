[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

# codeagent-router

Reads the agent quotas T3 Code has cached on this machine, plans which model should run a task, and can run that plan in the provider's own program.

> 🇹🇷 Türkçe için [README.tr.md](README.tr.md)

---

## Quick Start

```bash
curl -fsSL https://raw.githubusercontent.com/sametbrr/codeagent-router/main/install.sh | sh   # into ~/.local/bin
codeagent-router status
codeagent-router plan "Tidy the dashboard filters"
```

It is a single binary and needs no network, no API key and no running service.

---

## Features

- **Local quota reading** — reads the Claude, Codex and Antigravity records in the T3 Code cache; it never contacts the accounts.
- **Works without T3 Code** — when T3 Code has no record of a provider but its program (`claude`, `codex`, `agy`) is installed, the provider is planned last with its quota shown as unknown. The same goes for a quota measured too long ago, unless it was used up and has not reset since.
- **Stale data is ignored** — a record older than 15 minutes, or one whose reset time has passed, is not used.
- **Economy and reserve levels** — 30% or less left in the narrowest window means economy, 10% or less means reserve.
- **Plans by risk** — one model for small tasks, a specialist plus an implementer for standard ones, and an independent review on top for critical ones.
- **Agent skill** — `skills/codeagent-router` lets an agent plan or hand out a task with the same rules.
- **Runs the plan** — `run` starts each step in `claude`, `codex` or `agy` with the planned model and effort, read-only unless `--write` is given, and records what was asked for and what the provider reported.
- **Subscription, not API keys** — API key variables are removed from the steps and listed in the record.
- **Fallback and resume** — with `--fallback` a step moves to the next provider when a quota runs out; finished steps never run twice, and an interrupted write step is not repeated without `--retry-uncertain`.
- **Model catalog** — the models behind each role can be changed through a checked candidate and rolled back.
- **`status` and `plan` store nothing** — only `run` keeps a record, which includes the task text, under `~/.codeagent-router/tasks`.

---

## Requirements

- macOS or Linux for `install.sh`. On Windows run `irm https://raw.githubusercontent.com/sametbrr/codeagent-router/main/install.ps1 | iex` in PowerShell; it has not been tested on a Windows machine yet
- Go 1.26 or newer only to build from source (standard library only)
- T3 Code for quota figures. Without it the plan still works, with quotas unknown

---

## Installation

```bash
curl -fsSL https://raw.githubusercontent.com/sametbrr/codeagent-router/main/install.sh | sh
codeagent-router install-skill ~/.agents/skills    # writes the built-in skill
```

The script downloads the binary for your system from the latest [release](https://github.com/sametbrr/codeagent-router/releases), checks it against the release checksums and puts it into `~/.local/bin`. Run it again to update. Set `VERSION=0.1.0` for a specific release. Windows binaries are on the releases page.

To build from source instead:

```bash
git clone https://github.com/sametbrr/codeagent-router && cd codeagent-router
make install          # codeagent-router into ~/.local/bin
make install-skill    # links the skill into ~/.agents/skills and ~/.claude/skills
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

codeagent-router run "Explain the retry logic in api/client.go"    # read-only steps
codeagent-router run "Fix the off-by-one in pager.go" --write       # the implement step may edit files
codeagent-router run "Tidy the filters" --prompt tuned.md --write  # send a prompt you wrote for the planned model
codeagent-router run "Tidy the filters" --write --fallback          # move on when a quota runs out
codeagent-router run --resume 20261221-145935-81486d                # continue a stopped task
codeagent-router tasks                                              # recorded tasks and their steps

codeagent-router catalog show                                       # models per role
codeagent-router catalog check                                      # compare with what T3 Code lists
codeagent-router catalog set codex implementer gpt-6.1-terra        # prepare a candidate
codeagent-router catalog apply                                      # use it if the check passes
codeagent-router catalog rollback                                   # back to the previous catalog
```

In an agent session: `$codeagent-router ile bu görevi yalnızca planla` to get a plan, or `$codeagent-router ile bu görevi ajanlara dağıt ve kontrol et` to delegate. The host and its permissions must support delegation.

The first entry of `routes` is the recommendation and the rest are alternatives. Exit code 2 means no plan was found or an argument was invalid.

---

## How It Works

1. Reads the `claudeAgent`, `codex` and `antigravity` JSON files in the local T3 Code cache. For Claude it uses the general window and the session when present. Codex needs both the session and the weekly window.
2. Orders the providers: Claude and Codex at normal capacity first, then the same two in economy mode, then Antigravity. Percentages are never added across providers.
3. Estimates risk with simple word rules. A task detected as critical cannot be lowered. An unknown target or an unsupported effort level is skipped.
4. Prints the plan. `status` and `plan` start nothing.
5. `run` carries the plan out step by step in the provider's own program, handing each step the result of the ones before it. Plan and review steps are always read-only. A run started from inside another run is refused.

The daily target is the remaining weekly percentage minus 10 points, divided by the days left. It is an indicator, not a measured task cost.

---

## Limitations

A step's model is recorded as reported by the provider. Codex does not report it, so the record shows "not reported" there, not the requested model.

**Workaround:** check the model in the Codex session itself when it matters.

Antigravity runs were not verified end to end; its command was built from `agy --help`.

**Workaround:** try a read-only `run --only antigravity` first.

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
