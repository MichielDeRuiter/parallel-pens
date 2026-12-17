# Go verification record

Release candidate 0.2.0-rc.2 · 16 December 2026 · Python reference at `624f6b1`

## Results

| Check | Result |
|---|---|
| Python reference | 68 offline tests passed on macOS with Python 3.12. |
| Go | The offline suite includes the frozen comparison and race checks on macOS arm64. Module verification and vet passed. |
| Differential fixtures | All 120 host/shortcut cases and 12 seeded weighted scores agreed. The synthetic Git packet matched byte for byte, including changes, a deletion, an addition, a tracked caller, CRLF, non-ASCII text and no final newline. |
| Installation | Installed all three host rules and both server modes in a disposable home. Repetition changed zero paths. The installed executable completed a plan with two fixture clients, then blocked a replay. Uninstall restored the previous bytes. |
| Interruption | A real subprocess consumed a synthetic prompt and stalled. The timeout killed it. The other reply survived, the interrupted delivery remained unknown and resuming the same stage did not resend. A separate test resumed only the never-sent recipient. |
| Linux | Ran the standalone application and compiled tests in network-disabled ARM64 Alpine and emulated x86-64 Debian containers. Git scope ran on ARM64 with Git. The clean images exercise standalone binaries. |
| Additional targets | Exercised macOS x86-64 under Rosetta. Cross-compiled Windows x86-64 and ARM64. Native checks are pending for those targets. |
| Signing | Ed25519 fixture signatures worked. A changed artifact and a different public key failed verification. No publisher-signed download was tested. |

## Opt-in client trials

Separate synthetic kitchen-timer planning and review trials exercised the Go adapters against real signed-in clients. One call per cell per trial, twelve answers in total. All six reviewers flagged the original deadline incorrectly counting time while paused. All requested high effort. No source files were shared. No timer answers are needed to repeat the offline suite.

| Host selection | Codex as peer | Claude Code as peer | Antigravity as peer |
|---|---|---|---|
| Codex | — | `claude-opus-5-5` | `gemini-4-neon-high` |
| Claude Code | `gpt-6.3-astra` requested | — | `gemini-4-neon-high` |
| Antigravity | `gpt-6.3-astra` requested | `claude-opus-5-5` | — |

Claude and Antigravity confirmed the requested IDs. Codex returned a completed turn without an effective model ID. Host selection here refers to the runner's routing logic. These trials used the CLI adapters during development. They did not automate desktop chats or a private code review.

## Release decision

The Go runner is the sole implementation on this branch. Keep the previous release available for rollback. The fixtures cover representative behavior. They cannot establish complete equivalence for every project or client. In particular the Go runner has a separate journal, a more conservative retry policy, a two-step approval protocol and different display formatting. Require the [remaining release checks](go-guide.md#verification-for-contributors) before general distribution. Full access defaults to display-only. An explicit local [trust setting](go-guide.md#full-access) delegates authorization for plans and reviews to the agent. Offline tests exercised both CLI routes in an isolated installation with no interactive approval, including scoped Git evidence on macOS. The earlier live trials did not test this setting.
