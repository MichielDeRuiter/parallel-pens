# Contributing

Open an issue with a small reproduction, expected behavior, host and peer CLI versions, and what you observed. For a larger change, describe the use case first so others can discuss the approach. Use synthetic examples for source packets and model receipts.

Fork this repository, make a branch and open a pull request against `main`. Include the code, documentation and any regression test for the behavior you changed. From the repository root run:

```sh
python3 -B -m unittest discover -s tests
```

The suite uses local fixtures. Open a draft PR for early CI. Each new revision replaces any unfinished run for that PR. Merging into `main` does not repeat the suite. Pushing a release tag matching `v*` still runs it.

Merging into `main` requires an up-to-date PR and a passing `tests` check. No human approval is required.

For changes to a CLI adapter, also report which live host → reviewer route you exercised, which model you requested, and which ID the CLI returned. Live reviews use the contributor's own account.

Keep shared behavior in `skills/cross-model/` and host-specific invocation in the runner's adapters. Preserve independent first drafts and keep runnable verification evidence distinct from model scores. Contributions are distributed under the repository's MIT license.
