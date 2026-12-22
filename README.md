# Keryx — Voice Harness

Local voice assistant: **mic → STT → LLM (+ MCP tools) → TTS → speaker**, with a
browser orb UI. Runs fully on-device except for the LLM API call.

```
browser mic (16kHz PCM) ──websocket──▶ Go server ──▶ Swift STT (SpeechAnalyzer)
                                                        │ transcript
                                                        ▼
                                              LLM (OpenAI-compatible API)
                                               │ ▲ tool loop (max 5 rounds)
                                               ▼ │ MCP servers (stdio)
                                              Kokoro TTS (Python/ONNX)
                                                        │ PCM audio
                                                        ▼
browser ◀──websocket── Go server ◀── TTS bridge ◀──┘ + orb UI state events
```

## Requirements

| Dep | Version | Notes |
| --- | ------- | ----- |
| macOS | 15 Sequoia+ (26 SDK for SpeechAnalyzer) | STT uses Apple `Speech` + `AVFoundation` |
| Xcode CLT / Swift | Swift 6.x (`swift --version`) | Builds `internal/stt/swift` helper |
| Go | 1.22+ | `go version` |
| Python | 3.10+ | Only for the Kokoro TTS worker |
| Node/npx | any recent | Only if you enable MCP servers |
| Mic permission | — | Browser + Terminal/IDE need mic access |

## Setup

```bash
# 1. Clone and enter the repo
git clone <repo-url> keryx && cd keryx

# 2. Create your local config (gitignored — never commit keys)
cp config.example.yaml config.yaml
# then edit config.yaml: set llm.endpoint, llm.model, llm.api_key

# 3. Download models, build STT helper, install TTS deps, build Go binary
make all

# 4. Run
source .venv/bin/activate
./keryx
# open http://localhost:8080
```

`make all` runs these steps (each also works standalone):

| Target | What it does |
| ------ | ------------ |
| `make models` | Downloads Kokoro `kokoro-v1.0.onnx` + `voices-v1.0.bin` into `models/` |
| `make stt` | `swift build -c release` in `internal/stt/swift` |
| `make tts` | Creates `.venv`, `pip install -r requirements.txt`, patches the kokoro-onnx speed-dtype bug |
| `make build` | Builds the `keryx` Go binary (also rebuilds STT first) |
| `make clean` | Removes `keryx`, `bin/`, `.venv`, `models`, Swift `.build` |

Flags: `./keryx -config path/to/config.yaml` (default `config.yaml`).

## Config (`config.yaml`)

Created from `config.example.yaml`. All sections have defaults except the LLM key.

```yaml
llm:
  endpoint: "https://opencode.ai/zen/v1/chat/completions"  # any OpenAI-compatible API
  model: "your-model-name"
  api_key: "sk-your-api-key-here"                          # required
  context_window: 128000
  max_tokens: 4000
stt:
  language: "en"
tts:
  voice: "af_heart"   # Kokoro voice id
  speed: 1.0
server:
  port: 8080
mcp:              # optional; failures are non-fatal, bad servers are skipped
  - name: browser-mcp
    command: npx
    args: ["@browsermcp/mcp"]
```

## Project layout

```
cmd/keryx/main.go          entrypoint: wires STT → LLM → TTS → MCP → server
internal/config/           YAML config loading
internal/server/           HTTP static files (web/) + /ws WebSocket endpoint
internal/pipeline/         orchestration: transcripts → LLM → sentence-chunked TTS
internal/llm/              OpenAI-compatible streaming client (+ function tools)
internal/mcp/              MCP stdio servers, exposed as server__tool functions
internal/stt/              Go bridge ↔ Swift SpeechAnalyzer helper (stdin/stdout frames)
internal/stt/swift/        Swift Package (Speech + AVFoundation, macOS 15+)
internal/tts/              Go bridge ↔ Python Kokoro worker (stdin/stdout frames)
internal/audio/            PCM format helpers
web/                       orb UI (index.html, orb.js, style.css)
models/                    downloaded weights (gitignored, via `make models`)
```

## Troubleshooting

- **"failed to build STT helper"** — install Xcode CLT (`xcode-select --install`), need Swift 6 + macOS SDK with SpeechAnalyzer.
- **"Model not found: models/..."** — run `make models`.
- **TTS `speed` dtype error** — `make tts` auto-patches `kokoro_onnx/__init__.py` (`int32` → `float32`); re-run it after reinstalling deps.
- **No transcript / mic silent** — grant mic permission to the browser and the terminal running `./keryx`; check the `[pipeline] transcript:` log lines.
- **LLM 4xx/401** — verify `llm.endpoint`, `llm.model`, `llm.api_key` in `config.yaml`.
- **MCP tool missing** — startup logs show `[mcp] <name>: N tools`; failing servers are skipped by design, check `command`/`args` resolve (e.g. `npx` on PATH).

## License

New license grants for original, owner-controlled material are under **MITNC Strict (Zenith Source-Available No-Claude License, v1.0)**. See [LICENSE](LICENSE). This is source-available, not open source. Prior grants and third-party licenses remain unaffected.
