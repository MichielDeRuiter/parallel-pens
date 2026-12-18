# Parallel Pens

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/brand/parallel-pens-dark.png">
  <img src="docs/brand/parallel-pens.png" width="128" height="128" alt="Two fountain pens drawing parallel lines">
</picture>

Parallel Pens combines independent perspectives from Google, OpenAI, and Anthropic into one plan or code review.

Type `*plan` or `*review` in Antigravity, Codex, or Claude Code. All three draft independently. Your assistant combines the strongest ideas and explains what changed and why.

![Antigravity, Codex, and Claude Code each draw a separate line that weaves into one shared checklist.](docs/brand/three-perspectives-equal-type.webp)

The Go executable includes the shared [Agent Skill](skills/cross-model/SKILL.md), the model preferences and the installer. Use the signed-in CLIs for the hosts and reviewers you choose. Code reviews also need Git. See the [verification record](docs/go-verification.md) for tested platforms and known limits.

## Install

Use a trusted build for your OS and processor. For a local build from this checkout use Go 1.25 or later. Once built, the executable runs independently of the checkout and compiler.

```sh
go build -trimpath -o parallel-pens .
./parallel-pens doctor
./parallel-pens install codex claude antigravity --codex-plan --codex-review
```

Select only the hosts you use. For example, `./parallel-pens install claude` installs just the Claude Code workflow. On macOS and Linux, add `--link` to put the command in `~/.local/bin`. Restart hosts to load their new instructions. The two optional Codex flags configure prompted planning and review services.

**Switching from the Python beta?** Finish open jobs there first. Add `--migrate` to the install command for a recognized installation. Keep the old checkout and server directories for rollback. Follow the [installation and recovery guide](docs/go-guide.md) for signature checks, upgrades and conflicts.

## Try one review

Use Claude Code as your host and Codex as the reviewer. Sign in to both clients (`claude` and `codex`). Antigravity uses `agy`. Each account needs access to the requested model.

Start a **fresh Claude Code chat**, in any project. Send this first:

> My proposed archive policy is to delete each local file as soon as its upload starts. Review the policy for data loss. What happens if the upload fails?

Then send the following as a message on its own:

```text
*review codex
```

Look for an actual Codex response and the host's explanation of what changed. A useful finding for this example is that deletion should follow confirmation of a successful, complete upload. The host reports unavailable reviewers and any partial result. One named reviewer costs one external model call for a successful plain review.

## Compare proposed fixes

With all three tools available, send `*review table` for the upload policy above. Reviewers score the current policy separately. In the final round, they score the three proposed fixes and the combined plan using the same weights, without seeing who wrote each one.

![Illustrative upload safety scores out of 100. Antigravity scores 82, Codex 84, Claude Code 80 and the combined plan 96.](docs/brand/review-table.svg)

In this example, Codex proposes retrying uploads without creating duplicates. The combined plan adds Antigravity’s checksum verification and Claude Code’s tests for interrupted uploads. The extra check adds complexity, but it keeps the local file safe if the uploaded copy is incomplete.

## Review from Codex

After installing both optional services, restart Codex. Describe the change and send `*review max discuss` on its own or include the scope in the same request. Check the selected scope before approving any transfer. The Go service shows the recipients, evidence and possible charges. Look for two independent answers and check which models the clients confirmed.

In prompted mode the native Codex services handle the exact max discussion shortcuts. Other commands use the executable directly. With a restricted agent on macOS, `--desktop` shows an approval window for a file selection or transfer. A user-operated terminal supports the same workflow.

### Full access

On macOS, run `parallel-pens doctor` inside Antigravity Desktop to check the current chat. A Turbo preset can come from the conversation, project or global settings. The `antigravity_preset` field shows which setting applied. No environment override is needed.

The default for Full access is display-only. To trust the agent on this machine with scoped file reads and potentially billed plan and review calls, run `parallel-pens update --trust-full-access` using your installed executable. Check `parallel-pens doctor` for `active_mode` equal to `trusted-full-access` in a Full access shell. This mode uses the Go CLI without separate Parallel Pens prompts. Use `parallel-pens update --disable-full-access` to revoke trust. Restricted sessions keep their normal approvals. Read the [trust and billing details](docs/go-guide.md#full-access) before opting in.

## Commands

You can put `*plan max discuss` or `*review max discuss` at the beginning, middle or end of one direct request. For example, try any of these messages.

- `*review max discuss for the changes in this branch`
- `Please run *plan max discuss on the upload retry design.`
- `For all unreviewed changes in this chat *review max discuss`
- `Run it with *plan max discuss`

The host uses your words to select the scope locally. The same reviewers and approvals apply as for the standalone shortcut. Both commands also work in a single fenced block.

```text
*plan max discuss
```

Use three backticks with no label, `text`, or `plaintext`. An escaped asterisk works too. Keep the request to one sentence. Quoted examples, inline code, negations, questions about the command and conflicting instructions stay inactive. Other shortcuts still require a standalone command.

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

Before cleanup, `metrics --run RUN` returns elapsed seconds and a row per external attempt with the tool, model family, effort, prompt bytes and available CLI usage. Cache counts are included in input, reasoning in output. Missing fields are unknown. Cached replies add no model calls. A stage can overlap other work, so adding its duration to each model’s time double counts. The host chat and its billing are outside this runner. `finish` deletes this run’s metrics along with the drafts.

## What goes to the reviewers

For prose, the host sends the question and scoped artifact. For code, it prepares the chosen diff and relevant source, including unchanged files selected to explain behavior. Each client receives only the scoped prompt via standard input in a disposable working directory. Review the scope before using a private project. The runner screens for common credential patterns and excluded paths. It checks test summaries for sensitive fields and screens saved evidence again before retries. Keep sensitive data out of summaries. Each selected CLI uses your account and its provider's data and billing settings. A private directory under `~/.parallel-pens/runs` holds drafts and receipts until the host finishes the run. A minimal receipt remains for uncertain deliveries.

## Evidence and contributions

All three tools have hosted independent reviews on macOS. In a separate eight-bug experiment, Luna retries and a mixed-model workflow each fixed seven bugs under hidden tests. The [results and costs](docs/experiments.md) explain the shared failure and the limits of that experiment.

See the [eight-patch performance comparison](docs/review-performance.md) for measured token use, cost, latency, verified findings and misses.

Bug reports, adapters, portability fixes and reproducible experiments are welcome. See [Contributing](CONTRIBUTING.md) and the [MIT license](LICENSE).

## Uninstall

Run `./parallel-pens uninstall` to restore the previous rules, settings and links, then reopen the hosts. For a single update use `./parallel-pens rollback`. Keep any old installation needed for restoration. The [guide](docs/go-guide.md) explains how the installer handles intervening edits.
