# Third-party notices

noctiluca uses the [MIT License](LICENSE). The following projects and research informed its implementation.

## OpenClaw

Source: [openclaw/openclaw](https://github.com/openclaw/openclaw), version 2026.10.10. License: MIT.

The Go adapter in `pkg/infrastructure/claude/` reimplements the Claude CLI invocation, stream-json messages, control handshake, and follow-up input protocol.
Comments in that package record the measured CLI behavior.
No OpenClaw source files or implementation code were copied. CLI argument values and JSON field names follow the reference protocol.
The adapter tests, the fake CLI in `cmd/noctiluca/run_test.go`, and the live test in `cmd/noctiluca/run_live_test.go` exercise that protocol.

The reference files are `dist/cli-runtime-args-*.mjs`, `dist/invoke-agent-cli-claude-params-*.mjs`, `dist/cli-transport-*.mjs`, and `dist/extensions/anthropic/cli.runtime.js`.
OpenClaw's notice follows. It covers the reference project, not the separately distributed Claude CLI.

```text
MIT License

Copyright (c) 2026 OpenClaw Foundation

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## OpenAI Codex

Source: [openai/codex](https://github.com/openai/codex), codex-cli 0.180.0. License: Apache-2.0.

The adapter in `pkg/infrastructure/codex/` independently implements the app-server stdio protocol. Its references are `codex-rs/app-server-protocol/`, the app-server thread processor and `codex-rs/core/src/agent/control/completion.rs`. It copies no Codex code or generated schemas.

## OpenCode

Source: [anomalyco/opencode](https://github.com/anomalyco/opencode), version 2.6.7. License: MIT.

The adapter in `pkg/infrastructure/opencode/` implements the HTTP and event protocols from `packages/protocol/openapi.json` and `packages/schema/src/session-event.ts`. It copies no OpenCode source code.

## Microsoft FreeHand

Source: [microsoft/FreeHand](https://github.com/microsoft/FreeHand), version 0.1.0. License: MIT.

The adapter in `pkg/infrastructure/freehand/` follows FreeHand's headless JSON event format and MCP configuration commands. The reference files are `freehand/cli.py`, `freehand/ui.py`, `freehand/runtime/agent.py`, and `freehand/mcp.py`. The adapter uses the CLI protocol without incorporating FreeHand source code.

## Pi

The adapter in `pkg/infrastructure/pi/` follows the [Pi RPC protocol](https://github.com/earendil-works/pi/blob/v1.12.0/packages/coding-agent/docs/rpc.md) (MIT). It copies no Pi source code.

## Agent Client Protocol

Source: [agentclientprotocol/agent-client-protocol](https://github.com/agentclientprotocol/agent-client-protocol), protocol version 1. License: Apache-2.0.

The adapter in `pkg/infrastructure/agy/` is an independent Go implementation of the client side of the Agent Client Protocol (JSON-RPC over stdio), written from the specification at [agentclientprotocol.com](https://agentclientprotocol.com/). It copies no code from the specification repository or its SDKs. The `_meta.antigravity` fields and the `--process-per-session` and `--add-dir` flags follow the Antigravity CLI documentation and help output, measured on agy 1.5.25.

## traPtitech/NeoShowcase

Source: [traPtitech/NeoShowcase](https://github.com/traPtitech/NeoShowcase/tree/06fa2e6c52e74f760f09a84ac36cab12b3f4e947), commit `06fa2e6c52e74f760f09a84ac36cab12b3f4e947`. License: MIT.

- `.golangci.yml` adds the live build tag and the `forbidigo` rules to the upstream file.
- `mise.toml` adapts the task-file style and reuses the `APP_VERSION` and `APP_REVISION` entries.
- The package layout, domain interfaces, constructors, and CLI conventions follow NeoShowcase (`pkg/domain`, `pkg/usecase`, `pkg/infrastructure`, constructors that return domain interfaces).

The full upstream notice follows, with its copyright holder's name unchanged:

```text
MIT License

Copyright (c) 2020 東京工業大学デジタル創作同好会traP

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## traPtitech/traQ

Source: [traPtitech/traQ](https://github.com/traPtitech/traQ). License: MIT.

`pkg/infrastructure/traq/events.go` implements traQ's WebSocket bot envelope and the message and stamp payloads that traQ defines in `service/bot/event/payload/`.
The field names follow the [bot protocol documentation](https://github.com/traPtitech/traQ-bot-console/tree/master/src/docs/bot) in traPtitech/traQ-bot-console.
`pkg/infrastructure/traq/mentions.go` adapts the mention patterns and code boundaries from `utils/message/replacer.go`.

```text
MIT License

Copyright (c) 2017 東京工業大学デジタル創作同好会

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Fraunces

Source: [undercasetype/Fraunces](https://github.com/undercasetype/Fraunces). License: SIL Open Font License 1.1. Copyright 2018 The Fraunces Project Authors.

The wordmark in `assets/lockup.svg` and `assets/lockup-dark.svg` and the tagline in `assets/social/tagline.svg` are outlines of Fraunces glyphs.
This repository contains no font file.

## Research and design

These credits acknowledge ideas, not copied research code or paper text. They do not apply noctiluca's MIT License to the referenced works.
The heartbeat and rest procedure texts in `prompts/` are original and MIT-licensed.

| Source | Influence on noctiluca |
|---|---|
| [ACE](https://arxiv.org/abs/2510.04618) | Small changes to individual memory items instead of whole-document rewrites. |
| [Reflexion](https://arxiv.org/abs/2303.11366) | Corrective feedback distilled into principles for future work. |
| [Letta MemFS](https://docs.letta.com/letta-agent/concepts/memfs) | Memory stored as files in a Git repository. |
| [Letta sleep-time compute](https://arxiv.org/abs/2504.13171) | Scheduled rest saves context and restructures memory. |
| [Voyager](https://arxiv.org/abs/2305.16291) | A library of reusable procedures. |
| [Claude Code memory](https://code.claude.com/docs/en/memory) | A short memory index with documents read on demand. |
| [Anthropic's multi-agent research system](https://www.anthropic.com/engineering/multi-agent-research-system) | Delegation to subagents that keeps the main session's context small. |
| [Mem0](https://arxiv.org/abs/2504.19413) | Each new memory item compared with its existing home and resolved by one of four operations: add, update, delete, or nothing. |
| [Generative Agents](https://arxiv.org/abs/2304.03442) | Memories folded into higher-level principles that guide later behavior. |
| [Richards and Frankland, "The Persistence and Transience of Memory"](https://doi.org/10.1016/j.neuron.2017.04.037) | Forgetting detail that does not change later decisions, so that memory generalizes. |
| [Anthropic, "Effective context engineering for AI agents"](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents) | Prompts kept to the smallest set of high-signal instructions, stated at the right altitude. |

## Go dependencies

Go module dependencies retain their own licenses and notices, which are not vendored here.
