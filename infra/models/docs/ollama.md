# Ollama: the single-machine recipe

Ollama serves `chat`, `vision` and `embed` on one machine, an Apple Silicon Mac included (it uses Metal there). It has no rerank route, so SFM reranks through the chat model ("rerank via chat"). Its OpenAI-compatible API documents `/v1/audio/transcriptions` for models that accept audio input, and SFM's Ollama preset offers `asr`, so the capability test tells whether the loaded model transcribes; this recipe, like SFM's single-machine recipe, takes transcription from a separate server, see [whisper.md](whisper.md). Written for Ollama 0.40.17; row 4 of [reference-topology.md](reference-topology.md) checks it on a real Mac.

## Install

- macOS: `brew install ollama`. Do not also run `brew services start ollama`: the Start section runs the server with the settings SFM needs, and two servers cannot share port 11434 (if the service already runs, `brew services stop ollama` first). The app from https://ollama.com/download works too; it starts its own server, so give it the settings with `launchctl setenv` and restart it instead of running `ollama serve`.
- Linux with an NVIDIA GPU: `docker run -d --name ollama --gpus all -p 11434:11434 -v ollama:/root/.ollama ollama/ollama:0.40.17`.
- Linux with an AMD GPU: the same with `ollama/ollama:0.40.17-rocm` and `--device /dev/kfd --device /dev/dri` instead of `--gpus all`.

`ollama --version` prints `0.40.17` or later.

## Models

| Function | Model | Download |
|---|---|---|
| `chat` and `vision` | `qwen3.5:9b` | 6.6 GB, vision included |
| `embed` | `qwen3-embedding:8b` | 4.7 GB, 4096 dimensions |
| `rerank` | the chat model, through SFM's rerank via chat | — |
| `asr` | a separate server: see [whisper.md](whisper.md) | — |

On a 16 GB machine use `qwen3.5:4b` (3.3 GB) and `qwen3-embedding:4b` (2.5 GB, 2560 dimensions).

```bash
ollama pull qwen3.5:9b
ollama pull qwen3-embedding:8b
```

## Start

Ollama listens on `127.0.0.1:11434` and loads a model on its first request. Three settings matter for SFM:

- `OLLAMA_HOST=0.0.0.0:11434` when the SFM server runs on another machine. In the macOS app: `launchctl setenv OLLAMA_HOST "0.0.0.0:11434"` and restart the app; with Homebrew, set it in the shell that runs `ollama serve`.
- `OLLAMA_CONTEXT_LENGTH=32768`: the default of 4096 tokens is too short for file analysis.
- `OLLAMA_KEEP_ALIVE=24h` keeps both models loaded between ingestion jobs.

```bash
OLLAMA_HOST=0.0.0.0:11434 OLLAMA_CONTEXT_LENGTH=32768 OLLAMA_KEEP_ALIVE=24h ollama serve
```

## Check

From the repository root, on the same machine:

```bash
infra/models/scripts/check.sh chat --url http://127.0.0.1:11434/v1 --model qwen3.5:9b
infra/models/scripts/check.sh vision --url http://127.0.0.1:11434/v1 --model qwen3.5:9b
infra/models/scripts/check.sh embed --url http://127.0.0.1:11434/v1 --model qwen3-embedding:8b --dimension 4096
```

Each prints one `PASS` line. Ollama has no `/v1/rerank`, so `check.sh rerank` does not apply.

## Connect SFM

In SFM's AI setup, add a connection with the **Ollama** preset (`ollama`) and the URL `http://<this machine>:11434/v1`, then bind `chat` and `vision` to `qwen3.5:9b`, `embed` to `qwen3-embedding:8b`, `rerank` to `qwen3.5:9b` through rerank via chat, and `asr` to the transcription server of [whisper.md](whisper.md). This is the recipe of `docs/ai/examples/single-machine.yaml`, for an unattended install.
