# A transcription server for runtimes without one

LM Studio has no transcription route, and Ollama transcribes only with a model that takes audio, so the `asr` function of a single-machine setup needs a separate server that speaks OpenAI's `/v1/audio/transcriptions`. The kit has two: whisper.cpp's server (any machine, CPU or GPU) and, on a Mac, `llama-server` with Qwen3-ASR (see [llamacpp-metal.md](llamacpp-metal.md)). vLLM and llama.cpp stacks already have the route: the `asr` recipes in [../vllm](../vllm) and [../llamacpp](../llamacpp).

## Install

Nothing to install on a GPU host: [../whisper/asr.yml](../whisper/asr.yml) runs `ghcr.io/ggml-org/whisper.cpp` (commit `5eaee0cc`) with the variants `cpu`, `cuda` and `vulkan` (AMD and Intel GPUs). On a Mac, Docker Desktop runs the `cpu` variant with the arm64 image; Homebrew's `whisper.cpp` has no server.

## Models

Whisper models in whisper.cpp's format, from `ggerganov/whisper.cpp` (MIT): `ggml-large-v3-turbo.bin` (1.6 GB) on a GPU, `ggml-large-v3-turbo-q8_0.bin` (0.9 GB) or `ggml-small.bin` (0.5 GB) on a CPU.

## Start

On a GPU host, add to its host file (see [../hosts/example.env](../hosts/example.env)):

```
SFM_ASR_RUNTIME=whisper
SFM_ASR_VARIANT=vulkan
SFM_ASR_PORT=8003
SFM_ASR_REPO=ggerganov/whisper.cpp
SFM_ASR_REVISION=5359861c739e955e79d9a303bcbc70fb988958b1
SFM_ASR_INCLUDE=ggml-large-v3-turbo.bin
SFM_ASR_MODEL=whisper.cpp/ggml-large-v3-turbo.bin
SFM_ASR_NAME=whisper-large-v3-turbo
SFM_ASR_LANGUAGE=auto
```

```bash
infra/models/sfm-models pull asr <host>
infra/models/sfm-models up asr <host>
infra/models/sfm-models status asr <host>
```

On a Mac with Docker Desktop, without SSH: copy `hosts/example.env` to `hosts/mac.env`, keep only `SFM_MODELS_DIR` (a directory of yours, such as `/Users/<you>/sfm-models`) and the block above with `SFM_ASR_VARIANT=cpu`, `SFM_ASR_INCLUDE=ggml-large-v3-turbo-q8_0.bin`, `SFM_ASR_MODEL=whisper.cpp/ggml-large-v3-turbo-q8_0.bin`, and add `SFM_WHISPER_IMAGE_CPU=ghcr.io/ggml-org/whisper.cpp:main-arm64-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec`. Then:

```bash
infra/models/scripts/fetch.sh --revision 5359861c739e955e79d9a303bcbc70fb988958b1 \
  --include ggml-large-v3-turbo-q8_0.bin ggerganov/whisper.cpp "$HOME/sfm-models/whisper.cpp"
docker compose -f infra/models/whisper/asr.yml --env-file infra/models/hosts/mac.env --profile cpu up -d
```

## Check

whisper.cpp's server ignores the model name but has no `/v1/models`, so pass `--model`. `curl -fsS http://<host>:8003/health` prints `{"status":"ok"}` once the model is loaded.

```bash
say -o /tmp/sfm-asr.wav --file-format=WAVE --data-format=LEI16@16000 --channels=1 "The quick brown fox jumps over the lazy dog."
infra/models/scripts/check.sh asr --url http://<host>:8003/v1 --model whisper-large-v3-turbo --audio /tmp/sfm-asr.wav --expect "the quick brown fox jumps over the lazy dog"
```

## Connect SFM

Add a connection with the **whisper.cpp server** preset (`whispercpp`) and the URL `http://<host>:8003`, without `/v1`: the preset sends audio to `/v1/audio/transcriptions` and checks the connection's health at `/health`, since the server lists no models. Register the model name by hand (any name works, for example `whisper-large-v3-turbo`) and bind `asr` to it; the capability test then transcribes a short clip. A `llama-server` with Qwen3-ASR ([llamacpp-metal.md](llamacpp-metal.md) on a Mac, the `asr` recipe in [../llamacpp](../llamacpp) on a GPU host) connects with the **OpenAI-compatible** preset (`openai-compatible`) instead, at `http://<host>:8003/v1`.
