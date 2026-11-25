# AI recipes

Open **Administration › AI** in the app to configure optional AI features. In the setup wizard,
pick a recipe and add its connections. Choose each connection's preset and URL, and enter an API
key if it needs one. Review the models SFM discovers, run the capability tests and assign the
models that pass to their roles. You can also enter a model name manually.

| Role | Used for | Without it |
|---|---|---|
| `chat` | Classifying files, writing summaries, interpreting search queries, and answering questions in Ask | AI categories, summaries and tags are unavailable, and Ask is disabled |
| `vision` | Describing images, scanned pages and video frames | Search uses the names, metadata, transcripts and notes for images and videos |
| `asr` | Transcribing speech | Audio and video have no transcript, and voice notes stay audio only |
| `embed` | Creating vectors for semantic search | Search matches terms and displays a degraded-search warning |
| `rerank` | Reordering search candidates | Search keeps the order from rank fusion and displays a degraded-search warning |

External connections require confirmation and a daily budget. The app shows every user which
roles use local or external connections. See [what leaves the host](privacy.md).

## Reference (local Qwen)

Start one server per port using the [local AI kit](../../infra/models/README.md) in `infra/models`.
Use `infra/models/sfm-models up ROLE HOST_ALIAS` for `chat`, `embed`, `rerank` and `asr` after
preparing each host and downloading the models as described in the kit. The `chat` server serves
both `chat` and `vision`.

| Role | Model | Default port |
|---|---|---:|
| `chat`, `vision` | Qwen3.8-27B | 8000 |
| `embed` | Qwen3-Embedding-8B | 8001 |
| `rerank` | Qwen3-Reranker-8B | 8002 |
| `asr` | Qwen3-ASR-1.7B | 8003 |

Add one connection per port. Select `vllm` (vLLM) or `llamacpp` (llama.cpp) and use
`http://<gpu-host>:<port>/v1`. The `llamacpp` preset lacks an `asr` role. For transcription
with a `llama-server` that serves the audio endpoint, select `openai-compatible`
(OpenAI-compatible) for that connection and verify it with the transcription test. This recipe
works with `SFM_AI_EXTERNAL=deny` when all the runtimes are local to SFM.

## Single machine

Use `ollama` (Ollama) or `lmstudio` (LM Studio) with a small vision-capable chat model and an
embedding model. Use rerank via chat for ranking. The wizard flags its higher latency and cost
compared with a dedicated reranker.

For transcription, run the kit's [whisper.cpp server](../../infra/models/docs/whisper.md). Select
`whispercpp` (whisper.cpp server) with `http://<host>:8003` as the base URL. Leave `/v1` off. The
preset sends requests to `/v1/audio/transcriptions` and checks `/health`. Ollama can also
transcribe with a model whose audio capability test passes. Use the Whisper connection for
LM Studio, which provides no transcription role.

For a runtime on the Docker host, use `http://host.docker.internal:<port>` and add `/v1` for an
OpenAI-compatible base URL. The runtime must listen on an address the containers can reach.
Binding only to the host's loopback address may prevent access from the containers.

## Cloud only

One `openrouter` (OpenRouter) connection can serve all five roles. You can also use `openai`
(OpenAI) for chat, vision, embeddings and transcription, with rerank via chat. Assign models that
pass their tests and set daily budgets for the external connection. Each role sends the data
described in [Privacy](privacy.md) to the provider as it runs. Query understanding is off by
default with external `chat`. `embed` and `rerank` can still send queries to their providers.

## Hybrid

Assign `embed` and `rerank` to local `vllm` (vLLM) connections. Keep Qdrant on your network and
leave query understanding off to keep the index and searches local. Assign `chat`, `vision`
and `asr` to `openrouter` (OpenRouter). File analysis, image and video descriptions, transcription
and questions in **Ask** go to the provider.

## No AI

You can leave all roles unassigned. Files, folders, uploads, downloads, name search and term
search still work. If you configure AI later, the app shows an estimate before you confirm
processing the files already stored.

## Automated setup

Use the [AI bootstrap file format](../ai/bootstrap.md) and start from one of these examples.

- [Local Qwen](../ai/examples/reference-qwen-local.yaml)
- [Single machine](../ai/examples/single-machine.yaml)
- [Cloud only](../ai/examples/cloud-only.yaml)
- [Hybrid](../ai/examples/hybrid.yaml)

Copy your recipe to `infra/compose/prod/config/ai-bootstrap.yaml`. The containers mount that
directory at `/etc/sfm`. In the production `.env`, set
`SFM_AI_BOOTSTRAP_FILE=/etc/sfm/ai-bootstrap.yaml`.

Put the values the recipe refers to, such as `AI_HOST` or `OPENROUTER_API_KEY`, in
`infra/compose/prod/config/ai.env` as `NAME=value`, one per line. Compose passes them to both the
server and worker. Keep `config/ai.env` private and keep keys out of the YAML file so the
container can read the recipe without granting access to the host credentials file. Git ignores
both files.

The server applies the file once, at startup, if no AI connections exist and it has never applied
a bootstrap file before. Afterwards, edit the configuration in **Administration › AI**.
