# Rules for working on noctiluca

- Decide the main message first, then build down from it (Barbara Minto's pyramid principle). In docs and prompts, it is the one idea that the reader must get, and each level answers the questions that the level above raises. In code, it is the one job of the system, package, or function, and each level holds only what its parent needs.
- Write only what the message needs, as briefly as is clear. Show settings with a real config, code with code, and a flow with the type of diagram that fits it.
- Minimalism comes first. Avoiding OpenClaw's unneeded features is why this project exists. Add a feature, option, or abstraction only when a workload below needs it.
- Do not add support for running several agents in one instance to the core. Agents in separate instances talk on chat.
- Keep platform names (Slack, Discord) out of the core and the model-adapter interface. Keep model and provider names (Claude, FreeHand) out of the core and the messaging-adapter interface. Keep each platform's code in its own adapter. Move code from adapters into the core only if noctiluca needs it on any platform or CLI. Adapters that look alike often do so by coincidence: platforms use threads differently, so their thread code stays apart. noctiluca favors no platform or model CLI, so nothing chooses one by default.
- Keep platform adapters thin. Wrap only what is awkward to call directly in the platform API and add no behavior of your own.
- When you improve one messaging or model adapter, find the root cause of the problem, and check every other adapter of that kind for it. Fix it there too, in the way that platform or CLI works. In the pull request, say what you found in each adapter.
- An agent never waits by polling or `sleep`. A waiting task hands control back to the core (`watch_create`, `alarm_create`) and ends its turn.

## Model instructions

- Keep text that instructs the model, input templates, and built-in tool definitions in `prompts/` for both the executable and the reference. Keep plain error values in Go.
- In model-facing text (system prompt, built-in procedures, input headers, tool descriptions), state the owner's intents and only the mechanism facts the model cannot infer: where memory lives, how inputs arrive, and required paths, formats, and tool contracts. Write for the strongest current model. Prescribe methods only when it fails without them. Remove them when models outgrow them. State what to do without emphasis.
- Name built-in tools `namespace_verb[_object]`. Use `create`, `list`, `update`, and `delete` consistently. State the purpose and tool facts in the tool description. Describe every property in its own schema: what value it takes, where that value comes from, and what leaving it out does. Reserve the input schema description for a validation hint.
- Write text that the model reads in plain English, close to ASD-STE100: short sentences, one instruction per sentence, active voice, no idioms, and one word for each concept. Say who does what and when.
- Keep facts that depend on one instance's config or one chat platform out of shared text. If the model needs such a fact, put it in that platform's notes or tool descriptions. `prompts/` groups text by how it reaches the model.

## Repository

- Follow the layout and conventions of [traPtitech/NeoShowcase](https://github.com/traPtitech/NeoShowcase).
- Write all repository content (code, comments, docs, commit messages) in English. Keep tracked files publishable: no personal names, internal IDs, or private history. Put plans and working notes in `docs/plans/` (gitignored).
- Code, error messages, and docs describe only the current version. Put what changed and how to migrate in the pull request, because the tag's workflow writes the release notes from merged pull requests. A removed config key needs no error of its own, because strict decoding already rejects it.
- noctiluca is MIT-licensed. Credit adapted code, protocols, or designs with a short header comment (source and license) and a `THIRD_PARTY_NOTICES.md` entry. Copy third-party code only under a compatible license with its copyright notice.

## Workloads

- DMs and team channels, open to humans and bots, with or without mentions.
- Alert channels where a bot post starts an investigation and a reaction marks it done.
- Hourly heartbeat: a light upkeep pass over the owner's steps and memory.
- Daily scheduled posts with file uploads.
- Long PR reviews and delegated coding runs.
- External tools: an issue tracker, wiki, error tracker, and read-only metrics CLI.
- Events pushed by local programs, such as new mail found by a timer script.
- Reading any thread, searching the workspace, and downloading files.
- Nightly rest: pausing running work and resuming it in a new session, learning from owner teachings and corrections, and keeping facts where they belong.
- Many tasks in one long session, requiring context compaction.

## Docs

- `docs/` holds only the pages of the site at https://noctiluca.toki317.dev (VitePress, sidebar in `docs/.vitepress/config.mts`). Notes for contributors sit beside the files they describe, such as `assets/README.md`. README.md says what noctiluca is and links to the site.
- Each page answers the question that one reader brings. The sidebar starts with the pages that get noctiluca running (Quickstart, Configuration, Run as a service), then Concepts (Design, How noctiluca works) for why and how it behaves, then Reference (Prompts, Tools). Siblings at each level are of one kind and named in the reader's words.
- `docs/quickstart.md` is the only quick start: one worked example (Slack, Claude Code, every other setting at its default), commands first, readable in 3 minutes. Its config is `config.example.yaml`, which `TestExampleConfig` checks.
- One topic, one page. In `docs/platforms/` and `docs/models/`, the index only names the choices, and each adapter's page explains its whole configuration. Similar text on two adapter pages is not a duplicate, because it describes two implementations. Leave what a CLI does by itself to its official docs.
- Each fact has one home page, and other pages link to it instead of restating it. A config key's home gives its type, default, and effect, and the key table in `docs/configuration.md` links every top-level key to its home.
- Link to vendor docs for facts they own, such as how to use the Slack app settings, and leave out tool behavior that the model learns from tool descriptions.
- Write each quick-start step once. Where the binary and Docker setups differ, show both variants side by side in a code group. If the two variants differ much, fix the cause (often the image) instead of documenting the difference.
- The Docker variant runs the published image with a host directory mounted as its home and downloads the model CLI and other tools into that directory. Building a custom image belongs in `docs/service/docker.md`.
- Write YAML in docs and examples in block style, one key or `- item` per line, never `{k: v}` or `[a, b]`. The one exception is `trust: {}`: YAML has no block form for an empty mapping, and omitting `trust` lets anyone start turns. For any other empty map or list, omit the key.
- After a docs change, run `npm ci && npm run build` in `docs/`. The build fails on dead links. `docs/Dockerfile` pins the Node version and builds the deployed image from the repository root: `docker run --rm -p 8080:80 $(docker build -q -f docs/Dockerfile .)` serves the site at http://localhost:8080.

## Development

Run `mise run test` and `mise run lint` as CI does. Test a change in a separate chat app before it reaches the instance that you rely on. A second instance with its own chat app can run alongside the first without interference:

1. Copy the config. In the copy, give the second instance its own `database.path`, `memory.dir`, and `model.workdir`.
2. If you copy a memory directory, remove its Git remote, or the second agent pushes over the original ([Move or copy memory](docs/memory.md#move-or-copy-memory)).
3. Run the build under the service manager with the same `PATH` as the service ([PATH](docs/service/systemd.md#path)), for example in a `systemd-run --user` unit.

Reuse the database across runs to avoid [replaying old test messages](docs/overview.md#startup).

## Tests

- Test essential specs and behaviour from the outside. Write a white-box test only for a complex function, and leave the wording of prompts and descriptions untested.
- Tests and specs do not only grow. When you change an area, remove the tests and specs that are unneeded, low in importance against noctiluca's core intents, or about what the model decides by itself.
- List each test or spec that you add or remove in the pull request, one line each with its reason.

## Live test

`mise run test-live` runs the real `claude` CLI with the latest Opus model (`opus`) against a fake Slack. It checks the mechanisms that noctiluca owns, such as tool calls through the CLI, resume, queued inputs, routing, background and `watch_create` results, subagent reads, and shutdown. Run it before a release, and on `main` after you change a test.

- Keep the `^TestLiveRun$` filter. The subtests run in order and share the session that the first one starts, so a subtest filter breaks them.
- Assert what noctiluca does. Leave whether the model answers, and which valid answer it picks, to the model.
- Before you report a flake rate or a fix for a flake, run the test at least six times on the same commit.
- The fake Slack (`cmd/noctiluca/run_slack_test.go`) fails the test on any API path that it does not handle, even when every subtest passes. When the Slack tool notes start telling the model to call another Slack method, add its path to the fake.
- Accept a [mid-turn input](docs/overview.md#from-a-message-to-a-reply) in the same turn or the next.
- Never ask the model for something that the system prompt forbids. Name the channel for each reply, because the fake Slack gives the owner several DMs.

## Release

On an up-to-date `main`, run `git tag -a vX.Y.Z -m vX.Y.Z && git push origin vX.Y.Z`. The tag's workflow builds the release and writes the notes from the merged pull requests. A release with a new feature bumps the minor version, and a release with only fixes bumps the patch version.

Release merged changes soon, so that `main` does not stay unreleased for long. When several related pull requests land in a row, release them together after the last one, because many small releases make upgrades harder for users to follow.
