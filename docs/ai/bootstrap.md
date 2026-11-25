# AI bootstrap file

The AI layer is configured by an administrator, in the app or through `/v1/admin/ai/*`. For unattended installs,
`SFM_AI_BOOTSTRAP_FILE` can point the server to a YAML file that declares connections, models and role
bindings. The server applies it **once**: on a start where no AI connection exists and no bootstrap file was
applied before. After that the file is ignored, and everything is changed through the administration.

If the file cannot be applied (a syntax error, an unknown preset, an unset variable, a host that does not
resolve), the server logs the reason, writes nothing and tries again on the next start. Nothing is written
halfway: the file is applied in one transaction.

## Format

```yaml
version: 1                          # required; the only version is 1
connections:
  - name: Local vLLM                # required, unique (case does not matter)
    preset: vllm                    # required: an id from GET /v1/admin/ai/presets
    base_url: http://${AI_HOST}:8000/v1   # default: the preset's URL
    api_key: ${VLLM_API_KEY}        # optional; stored encrypted, never returned
    extra_headers: { X-Tenant: acme }     # optional; stored encrypted
    options: {}                     # optional: overrides of the preset's protocol settings
    max_concurrency: 4              # optional, 1 to 256 (default 4)
    requests_per_minute: 0          # optional, 0 = no limit (default)
    budgets:                        # optional; required for an external address
      chat: { mode: units, limit: 2000000 }   # per UTC day: tokens, audio seconds or documents
      asr: { mode: cost, limit: 1.5 }         # US dollars: needs the model's price (see below)
      embed: { mode: unlimited }
    enabled: true                   # optional (default true)
    confirm_external: false         # must be true when the address is not local
    models:
      - name: Qwen/Qwen3.8-27B      # the name the provider lists
        roles: [chat, vision]
        adapters: {}                # optional: override the preset's adapter for a role
        manual_profile: {}          # optional: as manual_profile in the API
roles:                              # optional: chat, vision, asr, embed, rerank
  chat:
    connection: Local vLLM
    model: Qwen/Qwen3.8-27B         # a model declared above with this role
    concurrency: 2                  # optional, 1 to 64 (default 2)
    uses:                           # optional, per use: analyze, query, ask (chat); describe_image, describe_video (vision)
      ask: { reasoning: medium, temperature: 0.3, max_output_tokens: 1024, timeout_ms: 120000 }
settings:
  query_understanding: auto         # optional: auto (default), on or off
```

- `${NAME}` is replaced with the environment variable `NAME` in `base_url`, `api_key` and the values of
  `extra_headers`, and nowhere else. A variable that is unset or empty stops the bootstrap. Keep keys in
  the environment (or a secret manager that fills it), not in the file.
- An address is local when it resolves to loopback or a private network, or is listed in
  `SFM_AI_LOCAL_HOSTS`; anything else is external. An external connection needs `confirm_external: true` and a
  budget for every role its preset serves (`unlimited` counts, when chosen explicitly). With
  `SFM_AI_EXTERNAL=deny`, external connections are refused.
- A budget in US dollars counts only with the model's price for the role's unit: OpenRouter's listing
  gives token prices; otherwise set `price` in the model's `manual_profile`. Without a price, the role's
  background work waits as if the budget were spent; use a budget in units instead.
- Roles bound by the file still pass the capability test before they serve anything: the health checker
  runs it in the process that runs the background jobs (`sfm worker`, or `sfm serve --with-worker`),
  within one `SFM_AI_HEALTH_INTERVAL` of its start. A model that fails it leaves the role unavailable,
  with the reason on the administration screen.

## Examples

The recipes of the documentation, as bootstrap files, are in [`examples/`](examples/):

| File | Recipe |
|---|---|
| `reference-qwen-local.yaml` | Qwen3.8-27B for chat and vision, Qwen3-Embedding-8B, Qwen3-Reranker-8B and Qwen3-ASR-1.7B on vLLM, on the ports of the local AI kit (8000 to 8003) |
| `single-machine.yaml` | Ollama with a small vision model and an embedding model, rerank through chat, and the whisper.cpp server for transcription |
| `cloud-only.yaml` | One OpenRouter key for the five roles |
| `hybrid.yaml` | Embedding and rerank on a local vLLM; chat, vision and transcription on OpenRouter |

Without AI there is no file: the server works as a plain file manager, and configuring AI later processes
what is already stored.
