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
- **Plans by the kind of work** — light work goes to the light model and routine work to the daily one. Large and hard work is led by a big model: it plans, splits the work into parts for the smaller models and checks the result. Sensitive work always ends with a check.
- **A big model leads, small models work** — the plan step may name up to 8 parts and give each to the light or the daily model. The parts run one after another in the same folder.
- **One tier up when it goes wrong** — a step that fails is repeated by the next stronger model, and work a check rejects is fixed by it and checked once more.
- **Learns from past tasks** — a class whose tasks keep needing a stronger model moves one tier up; large work whose checks keep approving skips the check.
- **Follows the quota pace** — with plenty of weekly quota the top model checks large and hard work; when it runs short, routine work moves to the light model.
- **Your preferences in one file** — provider order, efforts and each of the behaviours above can be changed with `prefs set`, without touching the program.
- **Agent skill** — `skills/codeagent-router` lets an agent plan or hand out a task with the same rules.
- **Runs the plan** — `run` starts each step in `claude`, `codex` or `agy` with the planned model and effort, read-only unless `--write` is given, and records what was asked for and what the provider reported.
- **Subscription, not API keys** — API key variables are removed from the steps and listed in the record.
- **Fallback and resume** — with `--fallback` a step moves to the next provider when a quota runs out; finished steps never run twice, and an interrupted write step is not repeated without `--retry-uncertain`.
- **Model catalog** — the model behind each tier can be changed through a checked candidate and rolled back; `catalog suggest` prepares the move to a newer model when one is listed.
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
codeagent-router plan "Report check" --skip codex --work hard --sensitive
echo "task text" | codeagent-router plan -                # keeps the text out of shell history

codeagent-router run "Explain the retry logic in api/client.go"    # read-only steps
codeagent-router run "Fix the off-by-one in pager.go" --write       # the implement step may edit files
codeagent-router run "Tidy the filters" --prompt tuned.md --write  # send a prompt you wrote for the planned model
codeagent-router run "Tidy the filters" --write --fallback          # move on when a quota runs out
codeagent-router run --resume 20261221-145935-81486d                # continue a stopped task
codeagent-router tasks                                              # recorded tasks and their steps

codeagent-router catalog show                                       # models per tier
codeagent-router catalog check                                      # compare with what T3 Code lists
codeagent-router catalog suggest                                    # prepare a candidate with the newer models listed
codeagent-router catalog set codex light gpt-6.1-terra              # prepare a candidate by hand
codeagent-router catalog apply                                      # use it if the check passes
codeagent-router catalog rollback                                   # back to the previous catalog

codeagent-router prefs                                              # your preferences
codeagent-router prefs set order codex,claudeAgent                  # plan Codex first
codeagent-router prefs set checkEffort high                         # checks at high
codeagent-router prefs set split false                              # no parts: one model does the work
codeagent-router prefs reset                                        # back to the defaults
```

In an agent session: `$codeagent-router ile bu görevi yalnızca planla` to get a plan, or `$codeagent-router ile bu görevi ajanlara dağıt ve kontrol et` to delegate. The host and its permissions must support delegation.

The first entry of `routes` is the recommendation and the rest are alternatives. Exit code 2 means no plan was found or an argument was invalid.

---

## How It Works

1. Reads the `claudeAgent`, `codex` and `antigravity` JSON files in the local T3 Code cache. For Claude it uses the general window and the session when present. Codex needs both the session and the weekly window.
2. Orders the providers: Claude and Codex at normal capacity first, then the same two in economy mode, then Antigravity. Percentages are never added across providers.
3. Picks the models for the class of work:

   | Work | Claude | Codex |
   |---|---|---|
   | `light`: a typo, a rename, a one-line change | Haiku `low` | Terra `low` |
   | `routine`: a clear fix, a small feature | Sonnet `medium` | Terra `medium` |
   | `large`: a big feature with clear boundaries | Opus `medium` plans and splits, Haiku and Sonnet do the parts, Opus checks at `medium` | Sol `medium` plans and splits, Terra does the parts, Sol checks at `medium` |
   | `hard`: an unknown cause or an open design | Fable `high` designs and splits, Haiku and Sonnet do the parts, Opus checks at `medium` | Astra `high` designs and splits, Terra does the parts, Sol checks at `medium` |

   Each provider fills four tiers: top (Fable, Astra), strong (Opus, Sol), daily (Sonnet, Terra) and light (Haiku, Terra). The caller names the class with `--work`; without it the wording decides and `routine` is the default. Money, live data, permissions, releases and deletion make a task sensitive (`--sensitive`, or detected from the wording): it gains a check by the strong model, by Codex when the work runs on Claude and Codex has quota, and no model changes. With 30% or less of a quota left the work is done at `low`. The strong model designs in place of the top one when quota is that short, when the provider does not offer the top model, or when 10% or less is left in the window Claude keeps for Fable alone. The pairings follow the vendors' guidance and the author's habits; they are not benchmarks.

   Three things adjust that table, and the plan says so when one of them did:

   - **Quota pace.** The daily target is the weekly percentage left, minus 10 points, divided by the days to the reset. At 18 points a day or more the top model checks large and hard work; at 6 or less routine work goes to the light model and the strong model designs.
   - **Past tasks.** Of the last 10 finished tasks of a class, when at least 4 exist and half or more needed a stronger model or were sent back by the check, the class works one tier up. When the last 5 checked `large` tasks were all approved, the check is left out; sensitive work keeps it, and so does `hard` work.
   - **Preferences.** `~/.codeagent-router/preferences.json`, changed with `prefs set`:

     | Name | Default | Meaning |
     |---|---|---|
     | `order` | catalog order | Providers, most preferred first |
     | `workEffort` | `medium` | Effort the work is done at |
     | `checkEffort` | `medium` | Effort of a check, and of splitting large work |
     | `designEffort` | `high` | Effort hard work is designed at |
     | `split` | `true` | The plan step may divide the work into parts |
     | `crossCheck` | `true` | Codex checks sensitive work done on Claude |
     | `escalate` | `true` | A failed or rejected step is repeated one tier up |
     | `learn` | `true` | Past tasks change a class's tier or check |
     | `shift` | `true` | The quota pace moves work between tiers |

   An unknown target or an unsupported effort level is skipped.
4. Prints the plan. `status` and `plan` start nothing.
5. `run` carries the plan out step by step in the provider's own program, handing each step the result of the ones before it. Plan and review steps are always read-only. A run started from inside another run is refused.
6. The program is the conductor: it starts the steps, passes results on and keeps the record. The big model does the thinking at both ends. When its plan ends with lines such as `PART light: …` and `PART daily: …`, each part becomes a step of its own on that tier's model; a plan without them stays one step. A step that fails for a reason other than quota or access is repeated once by the next stronger model. When the check ends with `VERDICT: CHANGES`, the next stronger model fixes what it found and the check runs once more; a second rejection is recorded and left to you.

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
