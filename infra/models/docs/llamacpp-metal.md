# llama.cpp on a Mac with Metal

Docker on macOS cannot reach the GPU, so on an Apple Silicon Mac the llama.cpp recipes run natively, with the same flags as the Compose files in [../llamacpp](../llamacpp). Each function is one `llama-server` on its kit port. This is also the Mac's fastest transcription server: `llama-server` answers `/v1/audio/transcriptions` with Qwen3-ASR. Written for Homebrew's `llama.cpp` 1.0.0.

## Install

```bash
brew install llama.cpp
llama-server --version
```

## Models

[fetch.sh](../scripts/fetch.sh) downloads them without any token. A Mac with 24 GB runs two or three of these at once; pick what you test.

```bash
infra/models/scripts/fetch.sh --revision 3885219b6810b007914f3a7950a8d1b469d598a5 \
  --include Qwen3.5-9B-Q4_K_M.gguf --include mmproj-F16.gguf unsloth/Qwen3.5-9B-GGUF "$HOME/sfm-models/Qwen3.5-9B-GGUF"
infra/models/scripts/fetch.sh --revision 69d0e58a13e463cd99a9b83e3f5fee7c10265fab \
  --include Qwen3-Embedding-8B-Q4_K_M.gguf Qwen/Qwen3-Embedding-8B-GGUF "$HOME/sfm-models/Qwen3-Embedding-8B-GGUF"
infra/models/scripts/fetch.sh --revision 646e3a1fc04936cab940ad02e18ee6b14af46263 \
  --include Qwen3-Reranker-8B-Q4_K_M.gguf Voodisss/Qwen3-Reranker-8B-GGUF-llama_cpp "$HOME/sfm-models/Qwen3-Reranker-8B-GGUF"
infra/models/scripts/fetch.sh --revision 3b2c29585c2180452ccb14d3b6b58127f352400d \
  --include Qwen3-ASR-1.7B-Q8_0.gguf --include mmproj-Qwen3-ASR-1.7B-Q8_0.gguf ggml-org/Qwen3-ASR-1.7B-GGUF "$HOME/sfm-models/Qwen3-ASR-1.7B-GGUF"
```

## Start

One terminal per function, from the repository root (`m=$HOME/sfm-models`):

```bash
llama-server --model $m/Qwen3.5-9B-GGUF/Qwen3.5-9B-Q4_K_M.gguf --mmproj $m/Qwen3.5-9B-GGUF/mmproj-F16.gguf \
  --alias qwen3.5-9b --ctx-size 32768 --n-gpu-layers all --jinja --reasoning-format deepseek --no-webui --port 8000
llama-server --model $m/Qwen3-Embedding-8B-GGUF/Qwen3-Embedding-8B-Q4_K_M.gguf --alias Qwen/Qwen3-Embedding-8B \
  --embedding --pooling last --ctx-size 8192 --batch-size 8192 --ubatch-size 8192 --n-gpu-layers all --no-webui --port 8001
llama-server --model $m/Qwen3-Reranker-8B-GGUF/Qwen3-Reranker-8B-Q4_K_M.gguf --alias Qwen/Qwen3-Reranker-8B \
  --rerank --pooling rank --ctx-size 8192 --batch-size 8192 --ubatch-size 8192 --n-gpu-layers all --no-webui --port 8002
llama-server --model $m/Qwen3-ASR-1.7B-GGUF/Qwen3-ASR-1.7B-Q8_0.gguf --mmproj $m/Qwen3-ASR-1.7B-GGUF/mmproj-Qwen3-ASR-1.7B-Q8_0.gguf \
  --alias Qwen/Qwen3-ASR-1.7B --ctx-size 8192 --n-gpu-layers all --no-webui --port 8003
```

They listen on `127.0.0.1`; add `--host 0.0.0.0` when the SFM server runs on another machine.

## Check

```bash
infra/models/scripts/check.sh chat --url http://127.0.0.1:8000/v1 --model qwen3.5-9b --extra-body '{"chat_template_kwargs":{"enable_thinking":false}}'
infra/models/scripts/check.sh vision --url http://127.0.0.1:8000/v1 --model qwen3.5-9b
infra/models/scripts/check.sh embed --url http://127.0.0.1:8001/v1 --model Qwen/Qwen3-Embedding-8B --dimension 4096
infra/models/scripts/check.sh rerank --url http://127.0.0.1:8002/v1 --model Qwen/Qwen3-Reranker-8B
say -o /tmp/sfm-asr.wav --file-format=WAVE --data-format=LEI16@16000 --channels=1 "The quick brown fox jumps over the lazy dog."
infra/models/scripts/check.sh asr --url http://127.0.0.1:8003/v1 --model Qwen/Qwen3-ASR-1.7B --audio /tmp/sfm-asr.wav --expect "the quick brown fox jumps over the lazy dog"
```

## Connect SFM

Add one connection with the **llama.cpp** preset (`llamacpp`) per port (`http://<this machine>:8000/v1` and so on) and bind each function to the model its server lists. The llama.cpp preset does not offer `asr`; for the transcription server on port 8003 use the **OpenAI-compatible** preset (`openai-compatible`) instead, with `http://<this machine>:8003/v1`.
