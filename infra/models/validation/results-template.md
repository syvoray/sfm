# Reference topology: results

Procedure: [../docs/reference-topology.md](../docs/reference-topology.md). One section per row; copy the block of a row once per path that ran. Hosts by alias only.

- Date:
- Kit commit:

## Row 1 — chat and vision on gpu-amd

- Path: A | B
- Image (with digest):
- Model (repository@revision, file):
- Host file settings (`SFM_CHAT_*`):
- Loads (time to healthy, log lines of concern):
- check.sh chat, 3 runs:
- check.sh vision, 3 runs:
- Tokens per second (median of the 3 chat runs):
- VRAM used / total per GPU after the checks:
- Decision (keep | switch to B | neither) and why:
- Notes:

## Row 2 — rerank on gpu-amd, and asr in path B

- Path: A | B
- Image (with digest):
- Model (repository@revision, file):
- Host file settings (`SFM_RERANK_*`, `SFM_ASR_*`):
- Loads (time to healthy, log lines of concern):
- check.sh rerank, 3 runs:
- check.sh asr, 3 runs:
- VRAM used / total per GPU after the checks:
- Decision (keep | switch to B | neither) and why:
- Notes:

## Row 3 — embed on gpu-intel, and asr when row 2 used path A

- Path: A | B
- Image (with digest):
- Model (repository@revision, file):
- Host file settings (`SFM_EMBED_*`, `SFM_ASR_*`):
- Loads (time to healthy, log lines of concern):
- check.sh embed, 3 runs:
- check.sh asr, 3 runs:
- VRAM used / total after the checks:
- Decision (keep | switch to B | neither) and why:
- Notes:

## Row 4 — the single-machine recipe on the Mac

- Path: A (Ollama) | B (LM Studio)
- Runtime version:
- Models:
- check.sh chat, 3 runs:
- check.sh vision, 3 runs:
- check.sh embed, 3 runs:
- check.sh asr against llama-server (Qwen3-ASR), 3 runs:
- check.sh asr against whisper.cpp in Docker, 3 runs:
- Tokens per second (median of the 3 chat runs):
- Notes:

## Final topology

| Function | Host | Runtime and variant | Model | Port |
|---|---|---|---|---|
| chat and vision | | | | |
| embed | | | | |
| rerank | | | | |
| asr | | | | |
