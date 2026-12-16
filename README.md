# Parallel Pens

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/brand/parallel-pens-dark.png">
  <img src="docs/brand/parallel-pens.png" width="128" height="128" alt="Two fountain pens drawing parallel lines">
</picture>

Parallel Pens combines independent perspectives from Google, OpenAI, and Anthropic into one plan or code review.

Type `*plan` or `*review` in Antigravity, Codex, or Claude Code. All three draft independently. Your assistant combines the strongest ideas and explains what changed and why.

![Antigravity, Codex, and Claude Code each draw a separate line that weaves into one shared checklist.](docs/brand/three-perspectives-equal-type.webp)

Public beta, tested on macOS. The workflow and model preferences live in this repository. Each host uses the same [Agent Skill](skills/cross-model/SKILL.md). You can change providers, review with just one peer, or use the instructions independently of a plugin marketplace.

## Try one review

For a first run, use Claude Code as your host and Codex as the reviewer. You'll need Git, Python 3.10+ and signed-in installations of both CLIs (`claude` and `codex`). For Antigravity, use its signed-in `agy` CLI. The account must have access to the requested reviewer model. With both CLIs ready, installation needs no Python packages.

```sh
git clone https://github.com/ParallelPens/parallel-pens.git
cd parallel-pens
python3 install.py claude
```

Start a **fresh Claude Code chat**, in any project. Send this first:

> My proposed archive policy is to delete each local file as soon as its upload starts. Review the policy for data loss. What happens if the upload fails?

Then send the following as a message on its own:

```text
*review codex
```

Look for an actual Codex response and the host's explanation of what changed. A useful finding for this example is that deletion should follow confirmation of a successful, complete upload. The host reports unavailable reviewers and any partial result. One named reviewer costs one external model call for a successful plain review.

To activate the same shortcuts in all three hosts, run `python3 install.py codex claude antigravity`. The installer links the skill into the selected hosts and appends a small marked dispatch rule to their personal instructions. It also creates the shared path `~/.agents/skills/cross-model`. Keep this checkout in place. To update, run `git pull --ff-only` in the checkout and start a new chat.

## Compare proposed fixes

With all three tools available, send `*review table` for the upload policy above. Reviewers score the current policy separately. In the final round, they score the three proposed fixes and the combined plan using the same weights, without seeing who wrote each one.

![Illustrative upload safety scores out of 100. Antigravity scores 82, Codex 84, Claude Code 80 and the combined plan 96.](docs/brand/review-table.svg)

In this example, Codex proposes retrying uploads without creating duplicates. The combined plan adds Antigravity’s checksum verification and Claude Code’s tests for interrupted uploads. The extra check adds complexity, but it keeps the local file safe if the uploaded copy is incomplete.

## Review from Codex

Run `python3 install.py codex` and answer **yes** when asked to enable the review server. Restart Codex once. In a project, describe the change and send `*review max discuss` on its own. Review the selected scope before approving a transfer. Check the result for two actual replies and the model IDs reported by the clients.

The server needs Python 3.11+ and signed-in `claude` and `agy` clients in `~/.local/bin`, Homebrew, or a standard system binary directory. If the default Python is older, setup looks for a newer installed interpreter. It verifies the local server handshake and warns about missing clients. It makes no paid calls. DNS, local port permissions, account access and current model availability are checked during a live review.

For an explicit opt-in, including a noninteractive install, run

```sh
python3 install.py codex --codex-review
```

With no terminal, setup leaves review server settings alone unless you pass this flag. Use `--no-codex-review` to skip the prompt. The installer registers `cross_model_reviewer` in a marked block in `config.toml` in your Codex home, with approval set to prompt. It preserves existing servers and stops if the managed block has been customized. Rerun setup after updates to refresh the versioned copy. To disable it, remove the marked Parallel Pens reviewer block and restart Codex.

Only the standalone Codex `*review max discuss` shortcut uses this integration. If Codex cannot find it, restart the app and check that `review_max_discuss`, `discuss` and `finish` appear under `cross_model_reviewer`. Other hosts and shortcuts continue using their existing routes.

The server runs as your local user, outside the project shell. Install only from a trusted checkout. Check the scope and approve each transfer in Codex. The server accepts a fresh local review ID, packet digest and byte count, and an independent draft. The draft stays local. Claude and Antigravity receive the frozen material using your accounts and may bill usage. They have no project tools. One optional discussion resends the packet with a neutral question. A failed local port or DNS check stops the request before dispatch. Each client has up to 15 minutes to respond to a Codex review or discussion. Other shortcuts keep the eight-minute limit. A timeout can still incur charges. Check usage before starting another review. The server and shell must share a user and temporary directory. Close the session after review. Unclosed tickets expire after 30 minutes and are cleaned up on the next call or normal shutdown.

## Commands

For `*plan max discuss`, you can also send “Run it with *plan max discuss” or “Now actually *plan max discuss it”. A single fenced block also works.

```text
*plan max discuss
```

Use three backticks with no label, `text`, or `plaintext`. An escaped asterisk works too. Send the request by itself. Quoted examples, inline code, negations and messages with extra instructions stay inactive. These forms use the same reviewers and approval flow as the plain command. Other shortcuts still require a standalone command.

For an existing installation, rerun `python3 install.py codex` after updating, choosing the hosts you use, then start a fresh chat. The installer upgrades its original rule and preserves custom instructions.

| Whole message | What you get |
| --- | --- |
| `*plan` | Independent plans from the host and the other two tools, followed by the host's combined plan. |
| `*review` | Independent findings on the work under discussion and the evidence behind the host's conclusions. |
| `*plan max` or `*review max` | The other two flagship families at `xhigh`. Your current chat supplies the host draft. |
| `*review codex` | One external reviewer. Choose a tool other than the current host. |
| `*plan table` | A rubric frozen before drafting. Reviewers rank anonymous plans, then score the originals and the synthesis together. |
| `*review table` | Scores for the current work, followed by a separate blind comparison of proposed fixes. |
| `*review discuss` | One additional discussion round when a disagreement could change the decision. |
| `*plan auto` | Public benchmark evidence informs the choice of available models. |

Send `*plan max discuss table` as the whole message. Each reviewer drafts independently. If a disagreement could change the plan, the reviewers discuss it before blind ranking and scoring. The final table includes the combined plan. The same flags work with `*review max`.

| Current chat | External reviewers for `max` |
|---|---|
| Codex | Fable xhigh and Neon xhigh |
| Claude Code | Astra xhigh and Neon xhigh |
| Antigravity | Astra xhigh and Fable xhigh |

The [model preferences](skills/cross-model/models.json) define the flagship families. Use `max` with `discuss` and/or `table`. Use a separate shortcut for an explicit reviewer or for benchmark-based selection with `auto`.

**When models refresh.** The first shortcut that calls a reviewer after its 24-hour cache expires refreshes that provider’s catalog. Ordinary chat messages do not trigger a lookup. Codex and Antigravity use their signed-in CLI catalogs. Claude uses the current API IDs from Anthropic, requests an exact release and checks Claude Code’s response for that ID. Fable 5.2 is the configured minimum. A newer listed Fable is picked up on refresh. If a lookup fails or Claude Code cannot confirm the release, the other reviewer can still finish. Discussion and scoring keep the same judges within a run. Only `auto` consults benchmark rankings. [Anthropic model catalog](https://platform.claude.com/docs/en/models/overview)

**Verified December 10, 2026.** Both shortcuts prepared the expected external pair through each of the three installed hosts’ skill paths. A live Codex-hosted `*plan max discuss table` fixture completed drafting, discussion, blind ranking and final scoring. Claude Code 2.1.341 reported `claude-fable-5-2` and Antigravity reported `gemini-4-neon-xhigh` in all four rounds. The final comparison included all three originals and the combined plan.

You can combine selectors and flags, for example `*review codex xhigh table` from Claude Code. The [skill](skills/cross-model/SKILL.md) lists valid forms and the [model preferences](skills/cross-model/models.json) define default families. With two available peers, a plain run requests two external calls. A completed table requests six before retries or optional discussion.

## How the review uses evidence

Every author checks the same assumptions, clarity, fit with the project and feasibility. The runner saves the first-round questions at preparation so a retry after an update uses the original questions. A plan includes an acceptance case. A review ties consequential findings to a requirement or source location, describes severity and flags hypotheses. Each reviewer considers what the tests actually exercise, even when only one reviewer is available.

For code reviews the host can share up to five short test summaries with the initial question. Each names a check, its observed pass or fail result and the behavior it covers. The host keeps commands and raw logs local. For example, a passing local-offset test leaves UTC conversion open. The host can check that path locally, report what happened and identify any remaining uncertainty. The review stays read-only through discussion, synthesis and any final scoring. If you also request a fix, the host then applies it and reruns the focused check and the original tests.

These checks use the existing calls. A material disagreement with `discuss` adds one call per participating peer. Later local results inform the final recommendation outside the frozen ballots.

## Time and token usage

When the host supports background work, it can start the selected reviewers while writing its own draft. The runner returns their answers only after it saves the host draft. A host without background execution drafts first. The number of reviewers and the blind scoring rounds stay the same.

The shared skill uses `prepare --summary` to return the scope, check summaries and evidence hash. The host can still retrieve the full snapshot with `material --run RUN`. Git reads are batched. For text-based reviews the runner places unified diff hunks between unchanged source sections when the result is smaller and the current lines match. It keeps the original snapshot, privacy checks and size limit.

Before cleanup, `metrics --run RUN` returns stage durations and a row per external attempt with the tool, model family, effort, prompt bytes and available CLI usage. Cache counts are included in input, reasoning in output. Missing fields are unknown. Cached replies add no model calls. A stage can overlap other work, so adding its duration to each model’s time double counts. The host chat and its billing are outside this runner. `finish` deletes this run’s metrics along with the drafts.

## What goes to the reviewers

For prose, the host sends the question and scoped artifact. For code, it prepares the chosen diff and relevant source, including unchanged files selected to explain behavior. Codex reads a disposable copy. The other peers receive the scoped text. Review the scope before using a private project. The runner screens for common credential patterns and excluded paths. It checks test summaries for sensitive fields and screens saved evidence again before retries. Keep sensitive data out of summaries. Each selected CLI uses your account and its provider's data and billing settings. A private temporary directory holds drafts and receipts until the host finishes the run.

## Evidence and contributions

All three tools have hosted independent reviews on macOS. In a separate eight-bug experiment, Luna retries and a mixed-model workflow each fixed seven bugs under hidden tests. The [results and costs](docs/experiments.md) explain the shared failure and the limits of that experiment.

See the [eight-patch performance comparison](docs/review-performance.md) for measured token use, cost, latency, verified findings and misses.

Bug reports, adapters, portability fixes and reproducible experiments are welcome. See [Contributing](CONTRIBUTING.md) and the [MIT license](LICENSE).

## Uninstall

In the selected hosts' rule files, remove the block between `<!-- cross-model-review -->` and `<!-- /cross-model-review -->`. For the optional Codex review server, also remove its marked configuration block as described above. The standard files are `~/.codex/AGENTS.md`, `~/.claude/CLAUDE.md` and `~/.gemini/config/AGENTS.md`. Remove only this checkout's `cross-model` symlinks in the matching skills directories. Keep the shared `~/.agents/skills/cross-model` link while any host still uses the skill. Start fresh chats after removal.
