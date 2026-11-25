# Local AI kit

Recipes to run SFM's AI functions on your own GPUs, and the tools around them. SFM only needs an OpenAI-compatible endpoint per function (`chat`, `vision`, `embed`, `rerank`, `asr`); this kit is one way to get them. Nothing here is required: SFM also works with cloud providers, or with no AI at all.

## Layout

| Path | What it is |
|---|---|
| [vllm/](vllm) | `chat.yml`, `embed.yml`, `rerank.yml`, `asr.yml` on vLLM; Compose profiles `nvidia`, `amd`, `intel` |
| [llamacpp/](llamacpp) | the same four functions on llama.cpp; profiles `cuda`, `rocm`, `vulkan` |
| [whisper/asr.yml](whisper/asr.yml) | whisper.cpp transcription server; profiles `cpu`, `cuda`, `vulkan` |
| [hosts/example.env](hosts/example.env) | the host file template. Your `hosts/<alias>.env` and `hosts/<alias>.inventory` files stay out of git |
| [sfm-models](sfm-models) | `up`, `down`, `status`, `logs` and `pull` of one function on one host, through the host's Docker over SSH with a key |
| [scripts/inventory.sh](scripts/inventory.sh) | what a host has: GPUs, drivers, container runtime support, Docker, free disk, taken ports |
| [scripts/fetch.sh](scripts/fetch.sh) | downloads public models from Hugging Face without a token, resuming and checking SHA-256 |
| [scripts/check.sh](scripts/check.sh) | checks one function of any OpenAI-compatible endpoint, local or cloud |
| [scripts/validate-recipes.sh](scripts/validate-recipes.sh) | renders every recipe with `docker compose config` |
| [docs/](docs) | [Ollama](docs/ollama.md), [LM Studio](docs/lm-studio.md), [llama.cpp on a Mac](docs/llamacpp-metal.md), [a transcription server](docs/whisper.md), [the reference topology](docs/reference-topology.md) |

Default ports: `chat` 8000, `embed` 8001, `rerank` 8002, `asr` 8003.

## Quick start

1. Key access: `ssh -o BatchMode=yes <user>@<host> true` must succeed. The kit never asks for, stores or sends a password; without key access it stops and says so.
2. Inventory: `infra/models/scripts/inventory.sh <user>@<host> > infra/models/hosts/gpu1.inventory`.
3. Host file: `cp infra/models/hosts/example.env infra/models/hosts/gpu1.env`, then edit it with what the inventory says (GPU vendor, group ids, a writable models directory, free ports).
4. Models and images: `infra/models/sfm-models pull chat gpu1`. It checks the disk before anything lands: the model files must fit with 1 GiB to spare, and Docker's directory needs room for the image (40 GiB for vLLM, 15 for llama.cpp, 5 for whisper.cpp; `SFM_DOCKER_MIN_FREE_GIB` in the host file changes it).
5. Start and watch: `infra/models/sfm-models up chat gpu1`, then `status` and `logs` the same way.
6. Check: `infra/models/scripts/check.sh chat --url <the URL that up printed>`.

## Rules the kit keeps

- `sfm-models up` refuses a port that anything else holds, and the kit only ever starts or stops its own Compose projects: `sfm-chat`, `sfm-embed`, `sfm-rerank`, `sfm-asr`.
- Model containers read the models from a read-only mount and need no network: `HF_HUB_OFFLINE=1`, vLLM usage statistics off.
- `check.sh` takes an API key only through the name of an environment variable (`--key-env`), never on the command line.
- Images are pinned to versions; change them only through the `SFM_*_IMAGE_*` variables of a host file.

## Development

`make models-test` runs the kit's tests (stubs instead of hosts, GPUs and network), `make models-compose-config` renders every recipe, and `make models-shellcheck` lints the scripts.
