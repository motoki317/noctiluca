# Rules for working on noctiluca

- Minimalism comes first. Avoiding OpenClaw's unneeded features is why this project exists. Add a feature, option, or abstraction only when a workload below needs it.
- One instance runs one agent (one soul). Owners run multiple agents as separate instances that talk on chat. Do not add support for running several agents in one instance to the core.
- Keep platform names (Slack, Discord) out of the core and the model-adapter interface. Keep model and provider names (Claude, FreeHand) out of the core and the messaging-adapter interface.
- An agent never waits by polling or `sleep`. A waiting task hands control back to the core (`watch`, `wake_at`) and ends its turn.
- Follow the layout and conventions of [traPtitech/NeoShowcase](https://github.com/traPtitech/NeoShowcase).
- Write all repository content (code, comments, docs, commit messages) in English. Keep tracked files publishable: no personal names, internal IDs, or private history. Put plans and working notes in `docs/plans/` (gitignored).
- noctiluca is MIT-licensed. Credit adapted code, protocols, or designs with a short header comment (source and license) and a `THIRD_PARTY_NOTICES.md` entry. Copy third-party code only under a compatible license with its copyright notice.

## Workloads

- DMs and team channels, open to humans and bots, with or without mentions.
- Alert channels where a bot post starts an investigation and a reaction marks it done.
- Hourly heartbeat over open work.
- Daily scheduled posts with file uploads.
- Long PR reviews and delegated coding runs.
- External tools: an issue tracker, wiki, error tracker, and read-only metrics CLI.
- Events pushed by local programs, such as new mail found by a timer script.
- Reading any thread, searching the workspace, and downloading files.
- Nightly rest: saving session context, learning from owner teachings and corrections, and keeping memory short.
- Many tasks in one long session, requiring context compaction.

## Docs

- `docs/running.md` holds the only quick start. README.md says what noctiluca is and links there.
- Write each quick-start step once. Where the binary and Docker setups differ, show both variants side by side. If the two variants differ much, fix the cause (often the image) instead of documenting the difference.
- The Docker variant runs the published image with a host directory mounted as its home and downloads the model CLI and other tools into that directory. Building a custom image belongs in the appendix.
- Put platform-specific details (services, OAuth clients, Docker limits, building from source) in the appendix at the bottom of `docs/running.md`.
- Keep the main part of `docs/running.md` readable in 1 to 3 minutes. Cut anything a reader does not need to get noctiluca running.
- Write `model.command` in examples as a YAML block list, one `- item` per line, so readers see that it is a list.
