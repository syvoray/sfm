# LM Studio: the single-machine recipe

LM Studio serves `chat`, `vision` and `embed` through an OpenAI-compatible server, on macOS (Apple Silicon, with MLX or GGUF models), Windows and Linux. Like Ollama it has no rerank route, and it has no transcription route either: SFM reranks through the chat model, and transcription comes from [whisper.md](whisper.md). LM Studio is free but not open source; SFM only connects to it. Written for LM Studio 0.4.28; row 4 of [reference-topology.md](reference-topology.md) checks it on a real Mac.

## Install

- macOS: `brew install --cask lm-studio`, or the installer from https://lmstudio.ai.
- Windows and Linux: the installer or AppImage from https://lmstudio.ai.

Open LM Studio once: its command line, `lms`, ships with the app and works after the first launch. `lms --help` lists `get`, `load`, `server`, `ps` and `ls`.

## Models

| Function | Model | Download |
|---|---|---|
| `chat` and `vision` | `lmstudio-community/Qwen3.5-9B-GGUF`, `Q4_K_M` (on Apple Silicon `lmstudio-community/Qwen3.5-9B-MLX-4bit` is faster) | 5.6 GB plus a 0.9 GB vision projector |
| `embed` | `Qwen/Qwen3-Embedding-8B-GGUF`, `Q4_K_M` | 4.7 GB, 4096 dimensions |
| `rerank` | the chat model, through SFM's rerank via chat | — |
| `asr` | none in LM Studio: see [whisper.md](whisper.md) | — |

Download them in the app (Discover, search the repository name, pick the quantization), or with `lms get <name>@q4_k_m` and pick the match it offers.

## Start

`lms ls` prints the key of each downloaded model; the commands below assume the keys `qwen3.5-9b` and `qwen3-embedding-8b`, so use the ones it prints if they differ.

```bash
lms load qwen3.5-9b --context-length 32768 --identifier qwen3.5-9b
lms load qwen3-embedding-8b --identifier qwen3-embedding-8b
lms server start --port 1234
```

`lms ps` lists both models. If the SFM server runs on another machine, start the server with `--bind 0.0.0.0`; the default, `127.0.0.1`, only answers this machine.

## Check

```bash
infra/models/scripts/check.sh chat --url http://127.0.0.1:1234/v1 --model qwen3.5-9b
infra/models/scripts/check.sh vision --url http://127.0.0.1:1234/v1 --model qwen3.5-9b
infra/models/scripts/check.sh embed --url http://127.0.0.1:1234/v1 --model qwen3-embedding-8b --dimension 4096
```

## Connect SFM

In SFM's AI setup, add a connection with the **LM Studio** preset (`lmstudio`) and the URL `http://<this machine>:1234/v1`, then bind `chat` and `vision` to `qwen3.5-9b`, `embed` to `qwen3-embedding-8b`, `rerank` to `qwen3.5-9b` through rerank via chat, and `asr` to the transcription server of [whisper.md](whisper.md).
