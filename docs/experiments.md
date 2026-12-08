# Selecting a repair on eight public bugs

On December 5, 2026, five independent drafts were generated for each bug. Each saw the same source excerpt, incident report and two visible tests. The selected draft was locked before running the separate hidden suite. Every maintainer fix passed and every original checkout failed at least one visible and one hidden check. The eight cases had 357 hidden checks in total.

| Workflow | Verified fixes | Calls used with early stopping | API-equivalent cost |
| --- | ---: | ---: | ---: |
| One GPT-6 Luna max draft | 5/8 | 8 | $0.02893 |
| Luna max, then up to two independent Luna retries | 7/8 | 10 | $0.03225 |
| Luna max, then Claude Haiku high, then Gemini Hydrogen low | 7/8 | 10 | $0.04190 |

Both workflows kept the first visibly passing draft. Both missed the same daylight-saving bug. The two visible checks covered local offsets. A UTC-to-local conversion in the hidden suite raised a type error in the selected patch. The alternatives all passed. For spooled streams the opposite happened. The first draft passed all 91 hidden checks and each alternative lost a working behavior.

The [per-draft CSV](draft-scores.csv) gives the upstream revision, costs and test counts for each candidate. The source repositories are [boltons](https://github.com/mahmoud/boltons), [more-itertools](https://github.com/more-itertools/more-itertools) and [humanize](https://github.com/python-humanize/humanize). Each case is one historical bug evaluated once. The experiment measured patch selection under tests. The chat skill independently reviews plans and work.

All 40 calls actually ran. Counting shared drafts once gave $0.49432 at API-equivalent prices. The early-stopping totals use receipts for just the calls each workflow would have needed. Subscription charges were unverified. Codex accepted the requested model and effort and omitted a serving model ID in its receipts. Claude and Antigravity reported model IDs.
