# Reference topology: validation procedure

This procedure validates the reference recipe on hardware you configure. Try path A first, then path B when path A misses a criterion. Copy [../validation/results-template.md](../validation/results-template.md) to `validation/reference-results.md` and fill one section per row. The row headings use the profile labels from the results template.

| Row | Example host | GPU capacity | Functions | Path A | Path B |
|---|---|---|---|---|---|
| 1 | `ai-host-a` | Two ROCm-capable GPUs with enough combined memory for the model, context and vision projector | `chat` and `vision`: Qwen3.8-27B | vLLM ROCm, FP8 checkpoint, tensor parallel 2 | llama.cpp ROCm, 6-bit GGUF and vision projector, split over both |
| 2 | `ai-host-a` | Separate ROCm-capable GPU with room for reranking and optional transcription | `rerank`: Qwen3-Reranker-8B; `asr` in path B | vLLM ROCm, 16-bit; `asr` goes to row 3 | llama.cpp ROCm, 8-bit GGUF, and `asr` (Qwen3-ASR-1.7B GGUF) on the same GPU |
| 3 | `ai-host-b` | XPU-capable GPU with room for embeddings and optional transcription | `embed`: Qwen3-Embedding-8B; `asr` when row 2 used path A | vLLM XPU, 16-bit, plus Qwen3-ASR-1.7B | llama.cpp Vulkan, 8-bit GGUF, plus Qwen3-ASR-1.7B GGUF |
| 4 | A Mac | Apple Silicon with enough unified memory for the selected models | the single-machine recipe | Ollama ([ollama.md](ollama.md)) | LM Studio ([lm-studio.md](lm-studio.md)) |

## Before you start

1. Both host files exist (`hosts/ai-host-a.env`, `hosts/ai-host-b.env`) and both inventories (`hosts/ai-host-a.inventory`, `hosts/ai-host-b.inventory`) show `docker.user_can_run=yes`, `tools.curl=yes`, `tools.sha256sum=yes` and `disk.models_writable=yes`, with `disk.models_free_gib` at least 120 on `gpu-amd` and 40 on `gpu-intel`, the profile labels for `ai-host-a` and `ai-host-b` respectively. `sfm-models pull` also wants room in Docker's directory (`disk.docker_free_gib`): 40 GiB for a vLLM image, 15 for llama.cpp, 5 for whisper.cpp; it refuses below that (exit 5), before anything lands on the host. When the models directory and Docker's directory share a disk, both needs add up.
2. Use the GPU indices from the container inventory. Set `SFM_CHAT_GPUS` to the two indices selected for row 1. Set `SFM_RERANK_GPUS` and, for row 2 path B, `SFM_ASR_GPUS` to the index of the GPU selected for row 2.
3. Make the speech clip on the Mac, once:
   `say -o /tmp/sfm-asr.wav --file-format=WAVE --data-format=LEI16@16000 --channels=1 "The quick brown fox jumps over the lazy dog."`
4. Choose free ports. The kit's defaults are 8000 to 8003. Set `SFM_<FUNCTION>_PORT` in the host files to ports the inventory reports free. `sfm-models up` refuses a taken port (exit 3).
5. In each host file, set `SFM_SSH_TARGET` to the account and address used to collect its inventory, and `SFM_ENDPOINT_HOST` to the address reachable by SFM. The specification uses `192.0.2.10` for `ai-host-a` and `192.0.2.20` for `ai-host-b` as documentation examples. Use the addresses of your installation when running this procedure. Set `CHAT`, `RERANK`, `EMBED` and `ASR` to the full URLs printed by `sfm-models up`, including `/v1`.
6. Leave existing services running. If they use the memory a row needs, choose a suitable validation host or record the resource constraint.

## Pass criteria

A path passes a row when all of these hold. Run each `check.sh` three times; a check passes when all three runs print `PASS`.

1. **Loads.** `sfm-models status <function> <host>` shows the container healthy and the endpoint answering within 30 minutes of `sfm-models up` (10 minutes for `embed`, `rerank` and `asr`), and `sfm-models logs <function> <host> --tail 400` has none of `out of memory`, `OutOfMemory`, `HIP error` and `Traceback`, and no error line that says `not supported` (a warning that an optional feature is not supported does not count).
2. **Structured output** (row 1): `check.sh chat` passes.
3. **Vision** (row 1): `check.sh vision` passes.
4. **Speed** (row 1): the median `tokens/s` of the three `check.sh chat` runs, thinking off, is at least 15; read it from the three `PASS` lines. The runs leave `--min-tps` out: `--min-tps 15` fails a single slow run, which the median allows.
5. **Function** (rows 2 and 3): `check.sh rerank`, `check.sh embed --dimension 4096` and `check.sh asr` pass.
6. **Memory headroom.** After the checks, every GPU the row uses has at least 1024 MiB free: run `infra/models/scripts/inventory.sh <ssh target>` and read `gpu.N.vram_used_mib` and `gpu.N.vram_total_mib`. When the driver omits the sysfs counter, repeat the `torch.xpu.mem_get_info` check recorded in the inventory.

Path A stays when it passes. Otherwise run `sfm-models down` for it, switch the host file to path B, and run the row again. Record both attempts. If neither path passes, leave the function unassigned in the host file (`SFM_<FUNCTION>_RUNTIME=`), record why, and tell the owner.

## Row 1 — chat and vision on gpu-amd

### Path A

Use [../hosts/example.env](../hosts/example.env) as the template for `hosts/ai-host-a.env`. Set `SFM_CHAT_GPUS` to the two GPU indices from the inventory. Then:

```bash
infra/models/sfm-models pull chat ai-host-a
infra/models/sfm-models up chat ai-host-a
infra/models/sfm-models status chat ai-host-a
infra/models/sfm-models logs chat ai-host-a --tail 400
for i in 1 2 3; do infra/models/scripts/check.sh chat --url "$CHAT" --model Qwen/Qwen3.8-27B-FP8 \
  --extra-body '{"chat_template_kwargs":{"enable_thinking":false}}'; done
for i in 1 2 3; do infra/models/scripts/check.sh vision --url "$CHAT" --model Qwen/Qwen3.8-27B-FP8 \
  --extra-body '{"chat_template_kwargs":{"enable_thinking":false}}'; done
```

### Switch to path B when

Any criterion fails. The likely ones: the FP8 checkpoint does not load on RDNA3 (`not supported` or a missing kernel in the logs), out of memory at 65536 tokens of context (first retry path A with `SFM_CHAT_CTX=32768`), vision errors, or less than 15 tokens/s.

### Path B

Replace the chat block of `hosts/ai-host-a.env` with the commented path B lines of the example (`SFM_CHAT_RUNTIME=llamacpp`, `SFM_CHAT_VARIANT=rocm`, the `unsloth/Qwen3.8-27B-GGUF` 6-bit file, `mmproj-F16.gguf`, `SFM_CHAT_SPLIT=1,1`), keep `SFM_CHAT_NAME`, and repeat the commands of path A. If the 6-bit file fails only on quality (the vision answer), try `Qwen3.8-27B-Q8_0.gguf` (29 GB) before giving up.

## Row 2 — rerank on gpu-amd, and asr in path B

### Path A

Use the rerank block of the example and set `SFM_RERANK_GPUS` to the GPU index reserved for row 2. Row 3 handles `asr` in path A.

```bash
infra/models/sfm-models pull rerank ai-host-a
infra/models/sfm-models up rerank ai-host-a
infra/models/sfm-models status rerank ai-host-a
for i in 1 2 3; do infra/models/scripts/check.sh rerank --url "$RERANK" --model Qwen/Qwen3-Reranker-8B; done
```

### Switch to path B when

A criterion fails, or row 3 cannot hold `asr` next to `embed`.

### Path B

Rerank on llama.cpp with the commented path B lines of the example (`Voodisss/Qwen3-Reranker-8B-GGUF-llama_cpp`, `Qwen3-Reranker-8B.Q8_0.gguf`), and `asr` on the same GPU:

```
SFM_ASR_RUNTIME=llamacpp
SFM_ASR_VARIANT=rocm
SFM_ASR_PORT=<a free port>
SFM_ASR_REPO=ggml-org/Qwen3-ASR-1.7B-GGUF
SFM_ASR_REVISION=3b2c29585c2180452ccb14d3b6b58127f352400d
SFM_ASR_INCLUDE=Qwen3-ASR-1.7B-Q8_0.gguf mmproj-Qwen3-ASR-1.7B-Q8_0.gguf
SFM_ASR_MODEL=Qwen3-ASR-1.7B-GGUF/Qwen3-ASR-1.7B-Q8_0.gguf
SFM_ASR_MMPROJ=Qwen3-ASR-1.7B-GGUF/mmproj-Qwen3-ASR-1.7B-Q8_0.gguf
SFM_ASR_NAME=Qwen/Qwen3-ASR-1.7B
SFM_ASR_GPUS=<GPU index used by rerank>
```

Pull and start `rerank`, then `asr`, and check both:

```bash
for i in 1 2 3; do infra/models/scripts/check.sh rerank --url "$RERANK" --model Qwen/Qwen3-Reranker-8B; done
for i in 1 2 3; do infra/models/scripts/check.sh asr --url "$ASR" --model Qwen/Qwen3-ASR-1.7B \
  --audio /tmp/sfm-asr.wav --expect "the quick brown fox jumps over the lazy dog"; done
```

If the community GGUF gives every document the same score, the conversion lacks the reranking head: report it and keep path A.

## Row 3 — embed on gpu-intel, and asr when row 2 used path A

### Path A

`hosts/ai-host-b.env`, with the access block filled from its inventory:

```
SFM_SSH_TARGET=<account-and-address used for the inventory>
SFM_ENDPOINT_HOST=<host address reachable by SFM>
SFM_MODELS_DIR=<a directory the inventory reports writable>
SFM_BIND=0.0.0.0
SFM_VIDEO_GID=<group.video_gid>
SFM_RENDER_GID=<group.render_gid>
SFM_CHAT_RUNTIME=
SFM_RERANK_RUNTIME=
SFM_EMBED_RUNTIME=vllm
SFM_EMBED_VARIANT=intel
SFM_EMBED_PORT=<a free port>
SFM_EMBED_REPO=Qwen/Qwen3-Embedding-8B
SFM_EMBED_REVISION=1d8ad4ca9b3dd8059ad90a75d4983776a23d44af
SFM_EMBED_MODEL=Qwen3-Embedding-8B
SFM_EMBED_NAME=Qwen/Qwen3-Embedding-8B
SFM_EMBED_GPUS=0
SFM_EMBED_GPU_MEMORY=0.70
SFM_EMBED_CTX=32768
SFM_EMBED_EXTRA_ARGS=--enforce-eager
SFM_ASR_RUNTIME=vllm
SFM_ASR_VARIANT=intel
SFM_ASR_PORT=<a free port>
SFM_ASR_REPO=Qwen/Qwen3-ASR-1.7B
SFM_ASR_REVISION=7278e1e70fe206f11671096ffdd38061171dd6e5
SFM_ASR_MODEL=Qwen3-ASR-1.7B
SFM_ASR_NAME=Qwen/Qwen3-ASR-1.7B
SFM_ASR_GPUS=0
SFM_ASR_GPU_MEMORY=0.20
SFM_ASR_EXTRA_ARGS=--enforce-eager
```

Use the inventory's GPU index for both functions. The memory fractions add up to 0.90 of the GPU. Before `up`, the XPU check of the inventory must show at least 22000 MiB free. If the headroom is unavailable, use row 2 path B for `asr` or record why the configuration could not be validated. Start `embed` first, then `asr`:

```bash
infra/models/sfm-models pull embed ai-host-b
infra/models/sfm-models up embed ai-host-b
for i in 1 2 3; do infra/models/scripts/check.sh embed --url "$EMBED" --model Qwen/Qwen3-Embedding-8B --dimension 4096; done
infra/models/sfm-models pull asr ai-host-b
infra/models/sfm-models up asr ai-host-b
for i in 1 2 3; do infra/models/scripts/check.sh asr --url "$ASR" --model Qwen/Qwen3-ASR-1.7B \
  --audio /tmp/sfm-asr.wav --expect "the quick brown fox jumps over the lazy dog"; done
```

Without row 2's path A, leave the `asr` block out and set `SFM_EMBED_GPU_MEMORY=0.90`.

### Switch to path B when

A criterion fails, typically because vLLM on XPU rejects the pooling conversion or two vLLM processes do not share the card. On an out-of-memory error, first retry path A with `SFM_EMBED_CTX=8192`.

### Path B

`embed` on llama.cpp Vulkan with the 8-bit GGUF, and `asr`, when it stays on this host, on llama.cpp Vulkan as in row 2's path B with `SFM_ASR_VARIANT=vulkan`:

```
SFM_EMBED_RUNTIME=llamacpp
SFM_EMBED_VARIANT=vulkan
SFM_EMBED_REPO=Qwen/Qwen3-Embedding-8B-GGUF
SFM_EMBED_REVISION=69d0e58a13e463cd99a9b83e3f5fee7c10265fab
SFM_EMBED_INCLUDE=Qwen3-Embedding-8B-Q8_0.gguf
SFM_EMBED_MODEL=Qwen3-Embedding-8B-GGUF/Qwen3-Embedding-8B-Q8_0.gguf
SFM_EMBED_CTX=8192
SFM_EMBED_EXTRA_ARGS=
```

## Row 4 — the single-machine recipe on the Mac

No `sfm-models` here: the Mac runs the runtimes natively.

### Path A

Follow [ollama.md](ollama.md) (Install, Models, Start, Check) and, for `asr`, the `llama-server` with Qwen3-ASR of [llamacpp-metal.md](llamacpp-metal.md) (only its last model and last check). Then the whisper.cpp server in Docker of [whisper.md](whisper.md), on port 8013 so both transcription servers can run (`SFM_ASR_PORT=8013` in `hosts/mac.env`), and its check against port 8013. Criteria: every check passes three times; record `tokens/s` without a threshold, since the Mac is a development machine.

### Path B

Follow [lm-studio.md](lm-studio.md) the same way. Stop the Ollama instance from path A if it was started for this validation (end its `ollama serve`, or quit the app). Run path B as well to validate both guides.

## Record

Fill `validation/reference-results.md` from [../validation/results-template.md](../validation/results-template.md): one section per row, every field, both paths when both ran. Use the host aliases, never addresses. When a path needed a different image, write the image and the reason.
