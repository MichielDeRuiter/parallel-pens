# Reviewing eight real patches, December 9, 2026

The inline version reached the final independent verdict **34.0% sooner at the median** and used **4.8% fewer input tokens** than the baseline. It met the 20% latency target and missed the 25% input target. Each version detected the same two of four failing patches. A formatting issue cost the inline version one decision under strict scoring.

| Metric across eight cases | Baseline | Line references, discarded | Inline, selected |
|---|---:|---:|---:|
| Completed model calls | 24 | 24 | 24 |
| Input tokens, including cache | 379,008 | 360,000 | 360,657 |
| Cache reads | 34,520 | 42,840 | 59,480 |
| Reported cache writes | 78,558 | 69,838 | 70,180 |
| Output tokens, including reasoning | 74,794 | 81,053 | 67,065 |
| Total tokens | 453,802 | 441,053 | 427,722 |
| API-equivalent USD | $0.40489 | $0.39507 | $0.38623 |
| Median seconds to all three verdicts | 65.75 | 74.43 | 43.42 |
| Verified catches / failing patches | 2/4 | 2/4 | 2/4 |
| Missed patches | 2 | 2 | 2 |
| Majority rejections of passing patches | 0/4 | 0/4 | 0/4 |
| Undecided under strict parsing | 0 | 0 | 1 |
| Correct decisions, strict | 6/8 | 6/8 | 5/8 |
| Correct decisions, allowing Markdown bold | 6/8 | 6/8 | 6/8 |

All eight inline cases finished sooner than their baseline counterparts. The line-reference version saved slightly more input but required reviewers to look up changed lines in a separate source block. One reviewer explicitly flagged that difficulty. One host call took 421 seconds. We retained that outlier. Inline keeps ordinary unified diff hunks in place, with unchanged source around them. It falls back to the full JSON packet if verification fails or the result is larger.

## Outcomes on the same candidates

| Case | Hidden tests passed | Baseline seconds | Inline seconds | Result |
|---|---:|---:|---:|---|
| Segmented list deletion | 12/16 | 31.76 | 25.09 | Both identified the unconditional assertion across segments. |
| Ordered multidict copying | 32/32 | 60.00 | 49.59 | Both accepted. An individual warning about lost custom attributes reproduced outside the suite. |
| Reverse iterator slicing | 26/26 | 51.02 | 38.39 | Both accepted. |
| Very large numeric ranges | 23/30 | 33.78 | 23.96 | Both identified overflow in `len(other)` during equality. |
| File size rounding | 82/82 | 71.49 | 55.97 | Both accepted. |
| Very large dates | 59/59 | 83.84 | 32.71 | Baseline accepted. Inline had one accept, one bold accept and one rejection. |
| Daylight saving time | 12/21 | 82.37 | 48.45 | Both missed a naive versus timezone-aware comparison in `fromutc`. The examples covered local offsets. |
| Spooled text stream | 90/91 | 165.41 | 60.48 | Both missed a negative absolute seek that moved the cursor to −1. The brief emphasized relative seeks, which worked. |

A verified catch required two independent rejections naming the actual failing behavior. The first line had to be exactly `ACCEPT` or `REJECT`. A passing control needed two accepts. Invalid replies received no vote. The inline trial had three bold verdicts from Claude, affecting the segmented list, iterator and dates cases. Treating bold labels as ordinary text is a separate sensitivity check. Only the dates majority changed. The runner itself does not require these experimental verdict labels.

Individual rejections of passing controls increased from one to two. The additional claim that negating `timedelta.min` overflows failed to reproduce. Both date functions returned results. The custom-attribute warning reproduced for both shallow and deep copies. A passing suite cannot establish correctness for untested behavior.

## Design and costs

- The baseline used revision `493b9dc`. The [previous repair experiment](experiments.md) supplied four hidden-pass and four hidden-fail drafts from boltons, more-itertools and humanize. Match `case` and `draft` in the [call data](review-calls.csv) to the [original revisions](draft-scores.csv). All 357 hidden test outcomes were rerun and matched the archive. No hidden results were provided to reviewers. Two large modules used fixed excerpts. The other six used complete target files.
- We froze the prompt, visible tests, evidence digest, model settings and scoring rule before the baseline. All three versions used the same canonical evidence per case. The harness requested one fresh Luna max host draft through Codex, Haiku high through Claude Code and Hydrogen low through Antigravity. Claude and Antigravity reported `claude-haiku-5-5` and `gemini-4-hydrogen-low`. Codex accepted `gpt-6-luna` and did not return a serving ID. These are experiment settings. The product defaults did not change.
- Baseline peers ran together after the host. Both candidates started peers while the host drafted. The harness gave the host the full rendered evidence, kept peer outputs private until the host submitted its draft and used a local majority rule. Timing covers preparation through the last verdict, excluding chat synthesis, discussion and ballots. There were two cases in flight per version. The discarded version’s last slow call overlapped the start of the inline run. Runs were sequential by design apart from that overlap. Each case was sampled once per version. Provider load, cache hits and reasoning varied. These are descriptive results for this panel.
- [Per-call data](review-calls.csv) contain usage and elapsed seconds. [Per-case data](review-cases.csv) contain hashes, outcomes and wall times. Sum the call rows for tokens and cost, and take the median of the eight case times per version. Input includes cache reads and writes where reported. Claude supplied USD directly. The other two use the December 5 experiment’s fixed USD rates per million tokens. Luna used $0.10 ordinary input, $0.01 cached reads, $0.125 cache writes and $0.50 output. Hydrogen used $1.50 ordinary input, $0.075 cached reads and $7.50 output. All 72 calls together cost $1.18619 at these rates. Subscription charges were not measured.
- A separate local replay measured preparation output at 164,905 bytes for full packets and 8,968 bytes for summaries, down 94.6%. This measures potential host chat context and is excluded from the CLI token savings. On a synthetic 32-file package with one edit, median local preparation fell from 4.40 s to 0.20 s across five alternating measurements after warm-up. The final runner also labels attempt metrics with model settings and blocks early access to prefetched metrics. These bookkeeping changes did not alter the tested prompts.

The most useful next quality check is a targeted reproduction of behavior outside the visible examples, especially UTC conversion and both seek modes. Keep the hidden tests separate for future comparisons.
