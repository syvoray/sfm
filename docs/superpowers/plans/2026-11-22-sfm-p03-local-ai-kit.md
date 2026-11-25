# SFM P03 — Kit de IA local — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Entregar em `infra/models/` o kit que sobe cada função de IA (`chat`, `embed`,
`rerank`, `asr`) num runtime local em GPU NVIDIA, AMD ou Intel, com inventário de host,
download de modelos sem token, verificação de endpoints compatíveis com OpenAI, guias
para Ollama, LM Studio e Mac e um procedimento para validar a topologia de referência.

**Architecture:** Um arquivo Compose por função e por runtime (`vllm/`, `llamacpp/`, `whisper/`), com um serviço por fabricante escolhido por perfil do Compose; tudo que muda de host para host (GPU, quantização, fração de memória, contexto, caminho do modelo) vem de um arquivo de ambiente por host, fora do git. O script `sfm-models` aplica esses arquivos num host com o Compose local falando com o Docker do host por `DOCKER_HOST=ssh://`, sempre com chave: um invólucro de `ssh` posto à frente no `PATH` acrescenta `BatchMode=yes` até às conexões que o próprio Docker abre. Scripts independentes completam o kit: inventário do host (`host-probe.sh`, POSIX, roda no host), download de modelos públicos (`fetch.sh`, que lista no Hugging Face localmente e baixa no host), verificação de endpoint (`check.sh`) e validação das receitas (`validate-recipes.sh`). Os testes trocam `docker`, `ssh` e `curl` por stubs; o que só o hardware confirma vira o procedimento de validação da topologia de referência, executado nas Tasks 10 e 11, cujo registro tem um teste que reprova enquanto ele não estiver preenchido. Nada em `server/` é tocado.

**Tech Stack:** Bash (3.2.57 do macOS e 5.x do Linux) · `sh` POSIX (dash) para o que roda no host · Docker 29.5.2 com Compose v5.1.4 (Apache-2.0) · OpenSSH (BSD; 10.2 nos hosts) · curl (licença curl, tipo MIT) · jq ≥ 1.6 (MIT) · Python ≥ 3.9, só a biblioteca padrão, para a imagem de teste da visão (PSF) · `say` do macOS para o áudio de teste · ShellCheck v0.11.0 pela imagem `koalaman/shellcheck:v0.11.0` (GPL-3.0, processo separado) · actionlint v1.7.12 (MIT, o do P01) · vLLM v0.34.0 (Apache-2.0): `vllm/vllm-openai:v0.34.0`, `vllm/vllm-openai-rocm:v0.34.0`, `vllm/vllm-openai-xpu:v0.34.0`; tentativa alternativa para RDNA3 na Task 10: `rocm/vllm:rocm7.14.1_rdna_ubuntu24.04_py3.14_pytorch_2.11_vllm_0.23.0` (Apache-2.0) · llama.cpp b12627 (MIT): `ghcr.io/ggml-org/llama.cpp:server-cuda-b12627`, `server-rocm-b12627`, `server-vulkan-b12627`; no Mac, Homebrew `llama.cpp` 1.0.0 · whisper.cpp no commit `5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec` (MIT): `ghcr.io/ggml-org/whisper.cpp:main-<commit>`, `main-cuda-<commit>`, `main-vulkan-<commit>`, `main-arm64-<commit>` · Ollama v0.40.17 (MIT; Homebrew `ollama` 0.40.17, imagens `ollama/ollama:0.40.17` e `0.40.17-rocm`) · LM Studio 0.4.28 (proprietário, gratuito; só documentado, nada é distribuído) · modelos Apache-2.0: `Qwen/Qwen3.8-27B-FP8`, `unsloth/Qwen3.8-27B-GGUF`, `Qwen/Qwen3-Embedding-8B`, `Qwen/Qwen3-Embedding-8B-GGUF`, `Qwen/Qwen3-Reranker-8B`, `Voodisss/Qwen3-Reranker-8B-GGUF-llama_cpp`, `Qwen/Qwen3-ASR-1.7B`, `ggml-org/Qwen3-ASR-1.7B-GGUF`; para a máquina única, `unsloth/Qwen3.5-9B-GGUF`, `lmstudio-community/Qwen3.5-9B-GGUF` e, no Ollama, `qwen3.5:9b` e `qwen3-embedding:8b`; Whisper `ggerganov/whisper.cpp` (MIT)

**Spec:** `docs/superpowers/specs/2026-11-22-sfm-design.md` — este plano implementa a linha P03 do §19: o §15.2 inteiro (kit em `infra/models/`, `sfm-models`, portas padrão, topologia de referência com caminhos A e B), as receitas do §9.9, o ambiente do §4 e o item 1 do §21 (SSH só por chave). Do contrato (`docs/superpowers/plans/2026-11-22-sfm-plan-contract.md`): §5.

## Global Constraints

- Licença Apache-2.0. Todo arquivo `*.sh`, `*.yml`, `*.py`, `Makefile`, o `hosts/example.env` e o `sfm-models` (sem extensão) começam com o cabeçalho de duas linhas do P01 (`# SPDX-License-Identifier: Apache-2.0` e `# Copyright 2026 The Syvoray File Master Authors`), em scripts logo depois do shebang. O verificador do P01 não olha arquivos sem extensão nem `*.py`; o teste `test_kit_files_carry_the_spdx_header` (Task 1) cobre o kit inteiro.
- Tudo que vai para o repositório (scripts, comentários, YAML, guias, README, mensagens de commit) em inglês. Commits em Conventional Commits, sempre com `-s`.
- Este plano é dono de `infra/models/**`. Fora dali só mexe em `.gitignore`, `README.md`, `CONTRIBUTING.md`, `Makefile`, `infra/README.md`, `infra/scripts/smoke.sh` e `.github/workflows/infra.yml`. Nada em `server/`, `api/` ou `apps/`.
- **Acesso aos hosts só por chave SSH.** Nenhuma senha é escrita, pedida, lida ou guardada: nem em arquivo, nem em variável, nem em linha de comando, nem com `sudo`. Toda chamada `ssh` do kit, inclusive as que o Docker abre, leva `-o BatchMode=yes -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no`. Se o acesso por chave falhar, o trabalho naquele host para e o implementador pede ao dono que instale a chave pública.
- O kit atua apenas nos projetos Compose `sfm-chat`, `sfm-embed`, `sfm-rerank` e `sfm-asr`. Serviços e contêineres preexistentes ficam fora da validação.
- Portas padrão (contrato §5): `chat` 8000, `embed` 8001, `rerank` 8002, `asr` 8003. `sfm-models up` recusa, com código 3, uma porta ocupada por qualquer coisa que não seja o próprio projeto da função.
- Arquivos por host (`infra/models/hosts/*.env` e `*.inventory`) ficam fora do git; só `hosts/example.env` é versionado. Nenhum arquivo versionado do kit contém endereço de host real: os exemplos usam `192.0.2.x` (faixa de documentação) e os resultados usam os apelidos `ai-host-a` e `ai-host-b`; `test_versioned_files_name_no_private_address` (Task 1) reprova qualquer endereço `10.*`, `172.16–31.*` ou `192.168.*` no kit.
- Download de modelo público nunca usa token: o `fetch.sh` não lê `HF_TOKEN`, não manda `Authorization` e não usa `.netrc`.
- Chave de API de endpoint (nuvem ou local) só entra no `check.sh` pelo nome de uma variável de ambiente (`--key-env`); ela nunca vai para a linha de comando de um processo nem para a saída.
- Os contêineres de modelo não precisam de rede de saída: modelos lidos de um diretório local montado só para leitura, `HF_HUB_OFFLINE=1`, telemetria do vLLM desligada (`VLLM_NO_USAGE_STATS=1`, `DO_NOT_TRACK=1`).
- Imagens fixadas por versão (as do Tech Stack), nunca `latest`. Trocar de imagem só pelas variáveis `SFM_*_IMAGE_*` do arquivo do host, com o motivo registrado no arquivo de resultados.
- Scripts compatíveis com Bash 3.2: sem arrays associativos, sem `mapfile`, sem `${var,,}`, sem expandir array vazio com `set -u`. O que roda **no host** (`host-probe.sh`, `fetch-files.sh`) é `sh` POSIX e passa no `dash`.
- Nenhum teste automatizado fala com GPU, com os hosts ou com a internet: `docker`, `ssh` e `curl` são substituídos por stubs no `PATH`; só os testes de Compose usam o `docker compose config` de verdade, que não fala com daemon. O que só o hardware confirma está em "A verificar no início" e nas Tasks 10 e 11.
- Trabalho no branch `p03-local-ai-kit`, criado a partir de `main` com o P01 integrado.

## Review Focus

Falhas que a spec implica e que mais provavelmente mordem quem usa. Cada linha aponta o teste que a prende.

1. **Porta já ocupada no host**. Esperado: `sfm-models up` não toca no que está lá, sai com código 3 e diz a porta, quem a ocupa e qual variável mudar; o próprio projeto da função segurando a porta não é conflito. Testes: `test_up_refuses_port_in_use`, `test_up_refuses_port_held_by_a_process`, `test_up_allows_port_held_by_own_project` (Task 4), `test_probe_reports_port_owner` (Task 1).
2. **Acesso por chave ausente.** Esperado: qualquer script que fala com um host falha em segundos com código 4 e a mensagem que manda pedir a chave ao dono; nunca aparece um pedido de senha e nenhum `docker` é chamado. Testes: `test_inventory_stops_without_key_access` (Task 1), `test_up_stops_without_key_access`, `test_every_ssh_call_is_batch_mode` (Task 4), `test_fetch_runs_on_the_host_over_ssh` (Task 5).
3. **Arquivo do host incompleto ou função que não é daquele host.** Esperado: erro de uma linha que nomeia a variável e o arquivo, código 2, nenhum comando remoto. Testes: `test_up_names_missing_variable`, `test_unassigned_function_is_refused`, `test_gpu_groups_must_be_numeric` (Task 4), `test_compose_requires_model_and_models_dir` (Task 2).
4. **Download de dezenas de GB interrompido ou sem espaço.** Esperado: o auxiliar confere o espaço antes de começar, retoma o que ficou pela metade, confere tamanho e SHA-256 e nunca deixa arquivo truncado com o nome final. Testes: `test_fetch_refuses_when_disk_is_short`, `test_fetch_resumes_and_verifies`, `test_fetch_rejects_checksum_mismatch`, `test_fetch_never_sends_a_token` (Task 5).
5. **Endpoint que responde 200 com conteúdo errado.** Esperado: a verificação reprova, com o motivo, quando o JSON vem misturado com raciocínio, quando o reranker devolve a ordem de entrada, quando um vetor vem zerado ou quando a transcrição não tem as palavras; e a chave de API não aparece na saída nem na lista de processos. Testes: `test_chat_fails_when_reasoning_leaks_into_content`, `test_key_is_never_in_argv_or_output` (Task 6), `test_rerank_fails_on_input_order`, `test_embed_fails_on_zero_vector`, `test_asr_fails_when_words_are_missing` (Task 7).

## Fatos verificados em 2026-11-22

Executados num ambiente de referência (macOS 27.2, Docker 29.5.2 com Compose v5.1.4, Bash 3.2.57, dash, jq 1.6, Python 3.12.7), numa cópia descartável do kit. **Todo teste escrito neste plano foi rodado contra uma implementação de referência e passou** (`KIT TESTS PASS`, cerca de 17 s); `host-probe.sh` e `fetch-files.sh` passaram também com `dash` no papel de `sh`. Os testes de `tests/results.test.sh` (Tasks 10 e 11) foram rodados contra arquivos de resultado sintéticos: reprovam sem o arquivo, com o modelo sem preencher e com célula vazia; passam preenchidos. Depois, o kit foi remontado tarefa a tarefa a partir dos blocos de código deste próprio documento: em cada uma das 12 tarefas os testes falham antes da implementação (com as primeiras linhas citadas nos passos "Run test to verify it fails") e passam depois; com as partes que o plano descreve em prosa tiradas da referência, o resultado é idêntico a ela. Sem acesso ao daemon, a validação se limita a operações que dispensam o daemon (`docker compose config`, o CLI do Docker contra um `ssh` falso, as APIs HTTP dos registros).

**Docker e Compose**

- O `docker compose config` interpola **todos** os serviços do arquivo, inclusive os de perfis inativos: com `--profile a`, um `${NEEDED:?set NEEDED}` no serviço do perfil `b` derruba a renderização (`error while interpolating services.b.environment.X: required variable NEEDED is missing a value: set NEEDED`, código 1). Por isso só variável comum a todos os perfis usa `:?`; as que um fabricante exige (os GIDs numéricos) são conferidas pelo `sfm-models` (Task 4).
- Variável obrigatória ausente dentro de uma âncora: `error while interpolating x-llamacpp.command: required variable SFM_CHAT_MMPROJ is missing a value: set SFM_CHAT_MMPROJ in the host file`.
- `command: >-` com texto é dividido como num shell: `--limit-mm-per-prompt '{"image": 8, "video": 0}'` chega como um argumento só. `${VAR:+--hf-overrides '${VAR}'}` funciona com um JSON escrito sem aspas no arquivo de ambiente e some quando a variável está vazia.
- `configs.<nome>.content: |+` reproduz byte a byte o `qwen3_reranker.jinja` do vLLM v0.34.0 (685 bytes, SHA-256 `e1ee98e69aab7b2da366edf1c50efcef37e34b4a0c50fb816336213e68d9047a`, termina em `</think>\n\n`; com `|` o último `\n` se perde). No código do Compose v5.1.4 (`pkg/compose/secrets.go`), config com `content` vai para o contêiner por `CopyToContainer` da API, sem bind mount: funciona com daemon remoto.
- `gpus: all` vira `[{"count":-1}]`. Dois perfis ativos com o mesmo `container_name` são recusados: `services.nvidia: container name "sfm-rerank" is already in use by service …`.
- Com `DOCKER_HOST=ssh://tester@host`, o Docker 29.5.2 roda o `ssh` que achar primeiro no `PATH` assim: `ssh -l tester -o ConnectTimeout=30 -T -- host docker system dial-stdio`, cinco vezes por comando quando a conexão falha. Um `ssh` invólucro posto antes no `PATH` recebe a chamada e prefixa `-o BatchMode=yes …` (registro: `ssh [-o] [BatchMode=yes] … [-l] [tester] [-o ConnectTimeout=30] [-T] [--] [stub-host.invalid] [docker system dial-stdio]`); no OpenSSH vale o primeiro valor de cada opção, então o `ConnectTimeout=10` do kit prevalece sobre o `30` do Docker.
- Sem arquivo Compose, `docker compose -p sfm-rerank ps`, `down` e `logs` vão direto à API (listam contêineres pelos rótulos do projeto); `pull` para antes com `no configuration file provided: not found`. Por isso o `sfm-models` passa o arquivo da receita só em `up` e `pull`.

**Imagens** (consultadas hoje pela API HTTP dos registros, sem Docker: manifesto e configuração de `linux/amd64`)

| Imagem | Plataformas | Entrypoint e ambiente que importam |
|---|---|---|
| `vllm/vllm-openai:v0.34.0` | amd64, arm64 | `["vllm","serve"]`; `CUDA_VERSION=13.0.2` |
| `vllm/vllm-openai-rocm:v0.34.0` | amd64 | `["vllm","serve"]`; `PYTORCH_ROCM_ARCH=gfx90a;gfx942;gfx950;gfx1100;gfx1101;gfx1200;gfx1201;gfx1150;gfx1151` |
| `vllm/vllm-openai-xpu:v0.34.0` | amd64 | `["vllm","serve"]`; `VLLM_TARGET_DEVICE=xpu` |
| `intel/llm-scaler-vllm:1.5` | amd64 | `["bash","-c","source …oneapi… && exec vllm serve \"$@\"","--"]`: repassa os argumentos ao `vllm serve` |
| `rocm/vllm:rocm7.14.1_rdna_ubuntu24.04_py3.14_pytorch_2.11_vllm_0.23.0` | amd64 | sem entrypoint (`Cmd ["/bin/bash"]`); `PYTORCH_ROCM_ARCH` começa em `gfx1100` |
| `ghcr.io/ggml-org/llama.cpp:server-cuda-b12627` | amd64, arm64 | `["/app/llama-server"]`; `LLAMA_ARG_HOST=0.0.0.0`, `LLAMA_ARG_PORT=8080`; `CUDA_VERSION=12.8.1` |
| `ghcr.io/ggml-org/llama.cpp:server-rocm-b12627` | amd64 | `["/app/llama-server"]`; mesmas variáveis |
| `ghcr.io/ggml-org/llama.cpp:server-vulkan-b12627` | amd64, arm64 | `["/app/llama-server"]`; mesmas variáveis |
| `ghcr.io/ggml-org/whisper.cpp:main-<c>`, `main-cuda-<c>`, `main-arm64-<c>` (`c` = `5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec`) | amd64 / amd64 / arm64 | `["bash","-c"]`; `/app/build/bin` no `PATH`; cuda = `CUDA_VERSION=13.0.0` |
| `ghcr.io/ggml-org/whisper.cpp:main-vulkan-<c>` | amd64 | sem entrypoint (`Cmd ["/bin/bash"]`); binários em `/usr/local/bin` |
| `ollama/ollama:0.40.17`, `0.40.17-rocm` | amd64+arm64, amd64 | — |
| `koalaman/shellcheck:v0.11.0` | amd64, arm64, arm, riscv64 | — |

`ghcr.io/ggml-org/llama.cpp:server-cuda-b12631` responde 404: nem todo build vira imagem, por isso o plano fixa `b12627`. Os Dockerfiles dos estágios de execução do llama.cpp (cuda, rocm, vulkan) e do whisper.cpp (main, cuda, vulkan) instalam `curl`, que os healthchecks usam.

**Runtimes, pelo código e pela documentação**

- vLLM v0.34.0, pelo código da tag (`vllm/engine/arg_utils.py`, `vllm/config/model.py`, `vllm/entrypoints/common/cli_args.py`): existem `--served-model-name`, `--tensor-parallel-size`, `--gpu-memory-utilization`, `--max-model-len`, `--reasoning-parser`, `--limit-mm-per-prompt`, `--mm-encoder-tp-mode`, `--quantization`, `--runner`, `--convert` (`auto`, `none`, `embed`, `classify`), `--hf-overrides`, `--chat-template` e `--enforce-eager`; o template `examples/pooling/score/template/qwen3_reranker.jinja` é o do hash acima.
- vLLM, documentação de instalação (lida hoje): a ROCm suporta GPUs RDNA3 compatíveis (`gfx1100` e `gfx1101`) e roda a imagem com `--group-add=video --cap-add=SYS_PTRACE --security-opt seccomp=unconfined --device /dev/kfd --device /dev/dri --ipc=host`; XPU com `--device /dev/dri:/dev/dri -v /dev/dri/by-path:/dev/dri/by-path --ipc=host --privileged`; as imagens `rocm/vllm` aparecem como descontinuadas. Recipes do vLLM (páginas guardadas): Qwen3.8-27B com `--reasoning-parser qwen3` e `--mm-encoder-tp-mode data`; a variante de referência Intel XPU usa BF16 com `--enforce-eager`; Qwen3-ASR com `vllm serve Qwen/Qwen3-ASR-1.7B` e os extras de áudio (`librosa`, `soundfile`); Qwen3-Reranker com `--runner pooling --hf-overrides '{"architectures":["Qwen3ForSequenceClassification"],"classifier_from_token":["no","yes"],"is_original_qwen3_reranker":true}'` e rota `/v1/rerank`.
- llama.cpp `b12627`: `tools/server/server.cpp` registra `GET /health`, `GET /v1/models`, `POST /v1/embeddings`, `POST /v1/rerank` e `POST /v1/audio/transcriptions`, que exige modelo com projetor de áudio (`The current model does not support audio input.` caso contrário). `common/arg.cpp` aceita `--n-gpu-layers all`, `--split-mode`, `--tensor-split`, `--mmproj`, `--alias`, `--embedding`, `--pooling last|rank`, `--rerank`, `--batch-size`, `--ubatch-size`, `--ctx-size`, `--jinja`, `--reasoning-format deepseek`, `--no-webui`, `--list-devices`.
- whisper.cpp no commit fixado (`examples/server/server.cpp`): rotas `GET /`, `POST <--inference-path>`, `POST /load` e `GET /health` (200 `{"status":"ok"}` com o modelo carregado, 503 enquanto carrega); **não há `/v1/models`**. Flags `--host`, `--port`, `--model`, `--inference-path`, `--convert` (ffmpeg), `--language`.
- Homebrew (API pública, hoje): `llama.cpp` 1.0.0 (MIT), `whisper.cpp` 1.9.5 (MIT, compilado com `-DWHISPER_BUILD_SERVER=OFF`, ou seja, sem `whisper-server`), `ollama` 0.40.17 (MIT), cask `lm-studio` 0.4.28.
- Ollama (documentação, hoje): escuta em `127.0.0.1:11434`; `OLLAMA_HOST`, `OLLAMA_KEEP_ALIVE` (duração como `24h`), `OLLAMA_CONTEXT_LENGTH` (padrão 4096), `OLLAMA_MAX_LOADED_MODELS`; no app do macOS, `launchctl setenv OLLAMA_HOST "0.0.0.0:11434"`. A página de compatibilidade com a OpenAI documenta `/v1/audio/transcriptions` "with models that accept audio input"; a spec (§4 e a tabela do §9.4) foi corrigida, e o preset `ollama` do P04 oferece `asr`, com o teste de capacidade decidindo se o modelo carregado aceita áudio.
- LM Studio (documentação, hoje): `lms` vem com o app e funciona depois de abri-lo uma vez; `lms load <chave> --context-length N --identifier NOME`, `lms server start --port N --bind 0.0.0.0` (padrão `127.0.0.1`), `lms get <nome>@q4_k_m`, `lms ps`, `lms ls`, `lms unload --all`. Rotas compatíveis: `/v1/models`, `/v1/responses`, `/v1/chat/completions`, `/v1/embeddings`, `/v1/completions` (sem rerank e sem transcrição).
- P04 (plano final, Task 4): presets `vllm`, `llamacpp`, `ollama`, `lmstudio` e `openai-compatible` (nomes de tela "vLLM", "llama.cpp", "Ollama", "LM Studio", "OpenAI-compatible"), que verificam a saúde com `GET <base>/models`; `asr` está em `vllm`, `ollama` e `openai-compatible`, não em `llamacpp` nem em `lmstudio`. E o preset `whispercpp` (nível 2, nome de tela "whisper.cpp server"): URL padrão `http://localhost:8003`, só `asr`, sem listagem de modelos, saúde em `GET <base>/health` e transcrição em `<base>/v1/audio/transcriptions`.

**Modelos** (API pública do Hugging Face, sem token, nos commits fixados; todos `gated: false`)

| Repositório | Licença | Commit | Tamanho |
|---|---|---|---|
| `Qwen/Qwen3.8-27B-FP8` | apache-2.0 | `c3a462cc3d38cf351f3b26cbd763469eeb74ef81` | 30,89 GB (81 arquivos) |
| `unsloth/Qwen3.8-27B-GGUF` | apache-2.0 | `4af51b3542f775b0a8e4b310bfb3f17e01c306c9` | `Qwen3.8-27B-UD-Q6_K.gguf` 21,98 GB; `Qwen3.8-27B-Q8_0.gguf` 29,05 GB; `mmproj-F16.gguf` 0,93 GB |
| `Qwen/Qwen3-Embedding-8B` | apache-2.0 | `1d8ad4ca9b3dd8059ad90a75d4983776a23d44af` | 15,15 GB |
| `Qwen/Qwen3-Embedding-8B-GGUF` | apache-2.0 | `69d0e58a13e463cd99a9b83e3f5fee7c10265fab` | `Qwen3-Embedding-8B-Q8_0.gguf` 8,05 GB; `Qwen3-Embedding-8B-Q4_K_M.gguf` 4,68 GB |
| `Qwen/Qwen3-Reranker-8B` | apache-2.0 | `77d193c791ed757ca307ee72715aa132723da912` | 16,39 GB |
| `Voodisss/Qwen3-Reranker-8B-GGUF-llama_cpp` | apache-2.0 | `646e3a1fc04936cab940ad02e18ee6b14af46263` | `Qwen3-Reranker-8B.Q8_0.gguf` 8,05 GB; `Qwen3-Reranker-8B-Q4_K_M.gguf` 4,68 GB. Não há GGUF oficial; o cartão diz que a maioria das conversões da comunidade dá notas lixo por falta da cabeça de classificação |
| `Qwen/Qwen3-ASR-1.7B` | apache-2.0 | `7278e1e70fe206f11671096ffdd38061171dd6e5` | 4,70 GB |
| `ggml-org/Qwen3-ASR-1.7B-GGUF` | apache-2.0 | `3b2c29585c2180452ccb14d3b6b58127f352400d` | `Qwen3-ASR-1.7B-Q8_0.gguf` 2,17 GB; `mmproj-Qwen3-ASR-1.7B-Q8_0.gguf` 0,36 GB |
| `unsloth/Qwen3.5-9B-GGUF` | apache-2.0 | `3885219b6810b007914f3a7950a8d1b469d598a5` | `Qwen3.5-9B-Q4_K_M.gguf` 5,68 GB; `mmproj-F16.gguf` 0,92 GB |
| `lmstudio-community/Qwen3.5-9B-GGUF` | apache-2.0 | `1379f25c6b505a3fc737bd7818cb09389cf807c1` | `Qwen3.5-9B-Q4_K_M.gguf` 5,63 GB; `mmproj-Qwen3.5-9B-BF16.gguf` 0,92 GB (existe também `lmstudio-community/Qwen3.5-9B-MLX-4bit`) |
| `ggerganov/whisper.cpp` | mit | `5359861c739e955e79d9a303bcbc70fb988958b1` | `ggml-large-v3-turbo.bin` 1,62 GB; `ggml-large-v3-turbo-q8_0.bin` 0,87 GB; `ggml-small.bin` 0,49 GB |

- API: `GET /api/models/<repo>/revision/<rev>` → `{"sha": …}`; `GET /api/models/<repo>/tree/<commit>?recursive=true` → lista de `{"type":"file","size":…,"path":…,"lfs":{"oid":<sha256>,…}}` (arquivos pequenos sem `lfs`); `GET /<repo>/resolve/<commit>/<path>` → `302` para a CDN, com `accept-ranges: bytes`.
- Ollama (`registry.ollama.ai`, manifests): `qwen3.5:9b` 6,55 GB com camada `projector` (visão); `qwen3.5:4b` 3,32 GB com projector; `qwen3-embedding:8b` 4,68 GB; `qwen3-embedding:4b` 2,50 GB.

**Ferramentas locais**

- `say -o x.wav --file-format=WAVE --data-format=LEI16@16000 --channels=1 "The quick brown fox jumps over the lazy dog."` grava WAVE PCM (formato 1), 1 canal, 16 kHz, 16 bits, 3,5 s, com um bloco `FLLR` antes de `data`.
- `make-test-image.py 4817 n.png` (Task 6) grava um PNG cinza de 8 bits, 372×180, com `4817` legível.
- `actionlint` v1.7.12 (o do P01) não acusa nada no workflow da Task 12.
- Revisão de coerência com o P04 final (2026-11-22, bash 3.2.57): o `docs.test.sh` da Task 8, com o teste novo `test_guides_name_the_sfm_presets`, passa contra os quatro guias deste documento; trocar no `whisper.md` o preset `whispercpp` pelo `openai-compatible` faz esse teste falhar.

## A verificar no início

A Task 1 roda tudo isto e grava o resultado de cada host em `infra/models/hosts/<apelido>.inventory`. Itens 1–3 na máquina do implementador; 4–11 dependem do acesso por chave aos hosts.

1. `docker version --format '{{.Server.Version}}'` responde em segundos (o `make smoke` da Task 12 precisa do daemon local); `docker compose version` → `v5.1.4` ou posterior; `jq --version` → `jq-1.6` ou posterior; `python3 --version` → 3.9 ou posterior.
2. Cada imagem do Tech Stack ainda existe: o laço do Step 1 da Task 1 imprime `ok` para as 13 referências.
3. `command -v say afconvert` encontra os dois (o áudio de teste da transcrição sai do `say` do Mac).
4. **Acesso por chave a cada host** (`ssh -o BatchMode=yes … true` sai com 0). Se falhar, pare naquele host e peça ao administrador que instale a chave pública para a conta escolhida.
5. `docker.user_can_run=yes` no inventário (a conta roda `docker` sem `sudo`); se não, peça ao dono para pôr a conta no grupo `docker`.
6. Enumeração das GPUs AMD no contêiner: o primeiro comando do Step 11 da Task 1
   informa a ordem, o nome, a arquitetura e a VRAM de cada GPU visível.
7. Extras de áudio do vLLM nas imagens ROCm e XPU: `audio ok`.
8. XPU visível: `True`, seguido do nome da GPU e da memória livre e total em MiB.
9. As 13 flags do vLLM aparecem no `--help=all` da imagem ROCm (`13` ou mais).
10. llama.cpp lista as GPUs disponíveis para a variante. Compare as entradas ROCm
    ou Vulkan com o inventário antes de escolher os índices.
11. `whisper-server --help` da imagem Vulkan menciona `--inference-path`.

Ficam para as Tasks 10 e 11, porque só rodando o modelo se sabe: se o FP8 do Qwen3.8 carrega em RDNA3, se `--hf-overrides` do reranker funciona em ROCm e XPU, se dois processos vLLM dividem o mesmo Arc, se o Qwen3-ASR responde em `/v1/audio/transcriptions` no vLLM e no llama.cpp, e o comportamento de Ollama e LM Studio com saída estruturada e imagem. O `make models-shellcheck` também fica para o implementador (Task 12): a execução da imagem do ShellCheck depende de acesso ao daemon.

## Mapa de arquivos

```
infra/models/scripts/lib.sh                         Task 1 (cresce nas Tasks 2 e 4)
infra/models/scripts/host-probe.sh                  Task 1
infra/models/scripts/inventory.sh                   Task 1
infra/models/tests/helpers.sh                       Task 1 (cresce nas Tasks 4 e 5)
infra/models/tests/run.sh                           Task 1
infra/models/tests/host-probe.test.sh               Task 1
infra/models/tests/inventory.test.sh                Task 1
infra/models/tests/headers.test.sh                  Task 1
.gitignore                                          Task 1
infra/models/hosts/<apelido>.inventory   (fora do git)    Task 1
infra/models/vllm/chat.yml  embed.yml  rerank.yml  asr.yml          Task 2
infra/models/hosts/example.env                      Task 2
infra/models/scripts/validate-recipes.sh            Task 2
infra/models/tests/compose.test.sh                  Task 2 (cresce na Task 3)
infra/models/llamacpp/chat.yml  embed.yml  rerank.yml  asr.yml      Task 3
infra/models/whisper/asr.yml                        Task 3
infra/models/sfm-models                             Task 4 (ganha pull na Task 5)
infra/models/tests/sfm-models.test.sh               Task 4 (cresce na Task 5)
infra/models/scripts/fetch.sh  fetch-files.sh       Task 5
infra/models/tests/fetch.test.sh                    Task 5
infra/models/scripts/check.sh                       Task 6 (cresce na Task 7)
infra/models/scripts/make-test-image.py             Task 6
infra/models/tests/check.test.sh                    Task 6 (cresce na Task 7)
infra/models/docs/ollama.md  lm-studio.md  llamacpp-metal.md  whisper.md   Task 8
infra/models/tests/docs.test.sh                     Task 8 (cresce nas Tasks 9 e 12)
infra/models/docs/reference-topology.md             Task 9
infra/models/validation/results-template.md        Task 9
infra/models/tests/results.test.sh                  Task 10 (cresce na Task 11)
infra/models/hosts/ai-host-a.env  ai-host-b.env  mac.env  (fora do git)   Tasks 10 e 11
infra/models/validation/reference-results.md       Tasks 10 e 11
infra/models/README.md                              Task 12
Makefile  README.md  CONTRIBUTING.md  infra/README.md  infra/scripts/smoke.sh   Task 12 (modify)
.github/workflows/infra.yml                         Task 12
```

Convenções dos testes: cada `tests/*.test.sh` carrega `tests/helpers.sh`, define funções `test_*` e termina com a linha `run_tests "$@"`; roda com `bash infra/models/tests/<arquivo>` (um teste só: acrescente o nome da função). `tests/run.sh` roda todos. Quando uma tarefa "acrescenta testes" a um arquivo que já existe, eles entram **antes** da última linha (`run_tests "$@"`). Arquivos que o usuário executa (`sfm-models`, `scripts/*.sh`, `scripts/*.py`, `tests/*.sh`) recebem `chmod +x` antes do `git add`; `test_kit_commands_are_executable` confere.

Códigos de saída do kit (em `lib.sh`): 0 ok; 1 verificação reprovada ou falha remota; 2 uso ou configuração; 3 porta ocupada; 4 sem acesso por chave SSH; 5 disco insuficiente.

Valores que se repetem nas tarefas: projeto Compose e contêiner `sfm-<função>`; perfis `nvidia`, `amd`, `intel` (vLLM), `cuda`, `rocm`, `vulkan` (llama.cpp) e `cpu`, `cuda`, `vulkan` (whisper.cpp); porta interna 8000 no vLLM e 8080 no llama.cpp e no whisper.cpp; modelos montados só para leitura em `/models`; variáveis `SFM_<FUNÇÃO>_<ITEM>` com `FUNÇÃO` em `CHAT`, `EMBED`, `RERANK`, `ASR`.

---

### Task 1: Acesso por chave, inventário dos hosts e verificações iniciais

**Files:**
- Create: `infra/models/scripts/lib.sh`, `infra/models/scripts/host-probe.sh`, `infra/models/scripts/inventory.sh`
- Create: `infra/models/tests/helpers.sh`, `infra/models/tests/run.sh`
- Modify: `.gitignore`
- Test: `infra/models/tests/host-probe.test.sh`, `infra/models/tests/inventory.test.sh`, `infra/models/tests/headers.test.sh`
- Create (fora do git): `infra/models/hosts/ai-host-a.inventory`, `infra/models/hosts/ai-host-b.inventory`

**Interfaces:**
- Consumes: o cabeçalho SPDX do P01 (Task 1 do P01) e o `.gitignore` do P01, que já ignora `infra/models/hosts/*.env` e libera `infra/models/hosts/example.env`.
- Produces:
  ```bash
  # infra/models/scripts/lib.sh — source it; it has no side effects
  SFM_SSH_OPTS=(-o BatchMode=yes -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no -o ConnectTimeout=10)
  die CODE MESSAGE...   # prints "sfm: MESSAGE" on stderr and exits CODE
  need PROGRAM...       # exits 2 with "missing required program: P" when one is not on PATH
  env_get FILE KEY      # value of the last KEY=VALUE line of FILE, surrounding quotes removed; empty when absent
  ssh_check TARGET      # exits 4 with the three-line message below unless `ssh "${SFM_SSH_OPTS[@]}" TARGET true` works
  ```
  Mensagem do `ssh_check`, exata (stderr):
  ```
  sfm: cannot open an SSH session to TARGET with a key.
  sfm: this kit never uses passwords. Ask the owner of the host to install your public key
  sfm: and to confirm the host key is in your known_hosts, then run this again.
  ```
  - `sh host-probe.sh [MODELS_DIR [PORT...]]` (POSIX; roda no host, só lê): imprime linhas `chave=valor` — `probe.version=1`; `host.name|os|kernel|arch|mem_total_mib`; `docker.user_can_run` (`yes`/`no`/`not-installed`), `docker.server_version`, `docker.compose_version`, `docker.runtimes`, `docker.root_dir`, `disk.docker_free_gib`; `gpu.count` e, por GPU `N`, `gpu.N.vendor` (`nvidia`/`amd`/`intel`/`other`), `.pci`, `.pci_id`, `.model`, `.driver`, `.vram_total_mib`, `.vram_used_mib`, `.render_node`; `runtime.nvidia|amd|intel` (`yes`/`no`/`n/a`); `group.video_gid`, `group.render_gid`; `tools.curl`, `tools.sha256sum`; `disk.models_dir`, `disk.models_free_gib`, `disk.models_writable`; `ports.listening`; por porta pedida `port.P` (`free`/`in-use`), `port.P.owner`, `port.P.project` (projeto Compose de quem a publica); `container.N=nome|imagem|portas|redes|projeto`. Padrões: `MODELS_DIR=/srv/sfm/models`, portas `8000 8001 8002 8003`. `SFM_PROBE_ROOT` (só para testes) prefixa `/sys`, `/proc`, `/dev` e `/etc`.
  - `inventory.sh [--models-dir DIR] [--ports "P1 P2 ..."] SSH_TARGET`: confere o acesso por chave (`ssh_check`), imprime `inventory.target=…` e `inventory.date=<UTC ISO 8601>` e roda o `host-probe.sh` no host por `ssh "${SFM_SSH_OPTS[@]}" TARGET sh -s -- DIR PORTS… < host-probe.sh`. Recusa (código 2) `DIR` relativo ou com caracteres fora de `[A-Za-z0-9_./-]` e portas que não sejam números.
  - `tests/helpers.sh`: `KIT`, `TMP`, `STUB_BIN`, `STUB_LOG`; `stub NOME [CORPO]`, `calls NOME`, `reset_calls`, `run CMD…` (deixa `OUT`, `ERR`, `CODE`), `fail`, `assert_eq`, `assert_contains`, `assert_not_contains`, `assert_every_line`, `sha256`, `run_tests`. Cada caso começa limpo: sem stubs, sem chamadas, `$TMP` vazio (só `bin/`).
  - `tests/run.sh`: roda todo `tests/*.test.sh`; última linha `KIT TESTS PASS`.
  - Os registros `hosts/ai-host-a.inventory` e `hosts/ai-host-b.inventory`, de onde saem todas as escolhas por host das Tasks 10 e 11.

- [ ] **Step 1: Branch e "A verificar no início", parte local**

```bash
git switch main && git pull --ff-only
git switch -c p03-local-ai-kit
docker version --format '{{.Server.Version}}'
docker compose version
jq --version
python3 --version
command -v say afconvert
for img in vllm/vllm-openai:v0.34.0 vllm/vllm-openai-rocm:v0.34.0 vllm/vllm-openai-xpu:v0.34.0 \
  ghcr.io/ggml-org/llama.cpp:server-cuda-b12627 ghcr.io/ggml-org/llama.cpp:server-rocm-b12627 \
  ghcr.io/ggml-org/llama.cpp:server-vulkan-b12627 \
  ghcr.io/ggml-org/whisper.cpp:main-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec \
  ghcr.io/ggml-org/whisper.cpp:main-cuda-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec \
  ghcr.io/ggml-org/whisper.cpp:main-vulkan-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec \
  ghcr.io/ggml-org/whisper.cpp:main-arm64-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec \
  ollama/ollama:0.40.17 ollama/ollama:0.40.17-rocm koalaman/shellcheck:v0.11.0; do
  docker buildx imagetools inspect "$img" >/dev/null && echo "ok $img" || echo "MISSING $img"
done
```

Expected: `git branch --show-current` imprime `p03-local-ai-kit`; a versão do servidor Docker em segundos (se o comando travar, o daemon local está parado: abra o Docker Desktop antes de seguir, porque o laço abaixo e o `make smoke` da Task 12 precisam dele); `Docker Compose version v5.1.4` (ou posterior); `jq-1.6` ou posterior; `Python 3.9` ou posterior; dois caminhos (`/usr/bin/say`, `/usr/bin/afconvert`); 13 linhas `ok`. Uma linha `MISSING` significa que a tag sumiu do registro: pare e registre no commit desta tarefa qual tag a substitui.

- [ ] **Step 2: Write the failing tests**

`infra/models/tests/helpers.sh` (a infraestrutura dos testes, que cresce nas Tasks 4 e 5):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Shared helpers for the kit's tests. Source it from a *.test.sh file; do not run it.
# Tests never reach a host, a GPU or the network: docker, ssh and curl are stubs.
# shellcheck disable=SC2034 # KIT, OUT, ERR and CODE are read by the test files
set -euo pipefail

KIT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
STUB_BIN="$TMP/bin"
STUB_LOG="$TMP/calls.log"
mkdir -p "$STUB_BIN"
: > "$STUB_LOG"
export STUB_LOG TMP
PATH="$STUB_BIN:$PATH"

FAILED=0
CURRENT=""
OUT="" ERR="" CODE=0

# stub NAME [BODY]: puts an executable NAME first on PATH. Each call appends one line to
# $STUB_LOG (NAME, then every argument, tab-separated) and then runs BODY (bash; default exit 0).
stub() {
  local name="$1" body="${2:-exit 0}"
  {
    printf '#!/usr/bin/env bash\n'
    printf '{ printf "%%s" "%s"; for a in "$@"; do printf "\\t%%s" "$a"; done; printf "\\n"; } >> "$STUB_LOG"\n' "$name"
    printf '%s\n' "$body"
  } > "$STUB_BIN/$name"
  chmod +x "$STUB_BIN/$name"
}

# calls NAME: the logged calls of one stub, one per line (empty when it was never called).
calls() { grep "^$1	" "$STUB_LOG" || true; }
reset_calls() { : > "$STUB_LOG"; }

# run CMD...: runs CMD, leaving stdout in OUT, stderr in ERR and the exit code in CODE.
run() {
  set +e
  OUT="$("$@" 2>"$TMP/stderr")"
  CODE=$?
  set -e
  ERR="$(cat "$TMP/stderr")"
}

fail() { echo "  FAIL [$CURRENT]: $1" >&2; FAILED=1; }
assert_eq() { [ "$1" = "$2" ] || fail "${3:-values differ}: got '$1', want '$2'"; }
assert_contains() { case "$1" in *"$2"*) ;; *) fail "${3:-text is missing}: '$2' not in: $1" ;; esac; }
assert_not_contains() { case "$1" in *"$2"*) fail "${3:-text must not appear}: '$2' in: $1" ;; *) ;; esac; }
# assert_every_line TEXT NEEDLE: every non-empty line of TEXT contains NEEDLE. Loops that assert
# must not read from a pipe: the pipe runs them in a subshell, where fail is lost.
assert_every_line() {
  local line
  while IFS= read -r line; do
    [ -z "$line" ] || assert_contains "$line" "$2"
  done <<EOF
$1
EOF
}

# t NAME: starts a test case with no stubs, no calls and nothing else left in $TMP.
# run_tests "$@": runs the named test functions, or every function called test_*, and prints
# PASS or exits 1.
t() {
  CURRENT="$1"
  rm -f "$STUB_BIN"/*
  find "$TMP" -mindepth 1 -maxdepth 1 ! -name bin -exec rm -rf {} +
  : >"$STUB_LOG"
}
run_tests() {
  local fn list
  if [ "$#" -gt 0 ]; then list="$*"; else list="$(declare -F | awk '$3 ~ /^test_/ {print $3}')"; fi
  for fn in $list; do
    t "$fn"
    "$fn"
  done
  if [ "$FAILED" -eq 0 ]; then echo "PASS"; else echo "FAILED" >&2; exit 1; fi
}

# sha256: the SHA-256 of stdin, as lowercase hex.
sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum | cut -c1-64; else shasum -a 256 | cut -c1-64; fi
}
```

`infra/models/tests/run.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Runs every test of the local AI kit. Usage: run.sh
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
failed=0
for f in "$here"/*.test.sh; do
  name="$(basename "$f")"
  if out="$(bash "$f" 2>&1)"; then
    echo "ok   $name"
  else
    echo "FAIL $name"
    echo "$out" | sed 's/^/     /'
    failed=1
  fi
done
[ "$failed" -eq 0 ] || exit 1
echo "KIT TESTS PASS"
```

`infra/models/tests/host-probe.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

probe="$KIT/scripts/host-probe.sh"
root="$TMP/root"

# value KEY: the value of one key in the last probe output.
value() { printf '%s\n' "$OUT" | sed -n "s/^$1=//p"; }

tcp_row() { # LOCAL_HEX_ADDR:PORT STATE
  printf '   0: %s 00000000:0000 %s 00000000:00000000 00:00000000 00000000     0        0 1 1 0 100 0 0 10 0\n' "$1" "$2"
}

# Synthetic host with two AMD GPUs, Docker, IPv4 and IPv6 listeners,
# and an established connection that is not listening.
make_host() {
  rm -rf "$root"
  mkdir -p "$root/etc" "$root/proc/net" "$root/dev/dri" "$root/sys/class/drm"
  printf 'NAME="Ubuntu"\nPRETTY_NAME="Ubuntu 24.04.1 LTS"\n' > "$root/etc/os-release"
  printf 'root:x:0:\nvideo:x:44:\nrender:x:110:\n' > "$root/etc/group"
  printf 'MemTotal:       33554432 kB\nMemFree:        16777216 kB\n' > "$root/proc/meminfo"
  {
    echo '  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode'
    tcp_row 00000000:0016 0A
    tcp_row 00000000:208D 0A
    tcp_row 0100007F:1F41 01
    tcp_row 00000000:1F42 0A
    tcp_row 00000000:1F4E 0A
  } > "$root/proc/net/tcp"
  {
    echo '  sl  local_address                         remote_address                        st'
    tcp_row 00000000000000000000000000000000:1F40 0A
  } > "$root/proc/net/tcp6"
  : > "$root/dev/kfd"
  : > "$root/dev/dri/renderD128"
  : > "$root/dev/dri/renderD129"
  add_card 0 0x1002 1002:0001 amdgpu 0000:01:00.0 renderD128 17179869184 536870912
  add_card 1 0x1002 1002:0002 amdgpu 0000:02:00.0 renderD129 34359738368 0
  mkdir -p "$root/sys/class/drm/card0-HDMI-A-1"

  stub hostname 'echo ai-host-a'
  stub uname 'case "$1" in -r) echo 6.0.0-fixture ;; -m) echo x86_64 ;; esac'
  stub df 'printf "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/fixture 335544320 83886080 251658240 25%% /\n"'
  stub lspci 'echo "01:00.0 VGA compatible controller: AMD Radeon fixture accelerator"'
  stub docker '
case "$1 $2" in
  "version --format") echo 27.3.1 ;;
  "compose version") echo 2.29.7 ;;
  "info --format") case "$3" in *Runtimes*) echo "io.containerd.runc.v2 runc " ;; *) echo /var/lib/docker ;; esac ;;
  "ps --format") printf "inference-fixture|example/inference:1||host|\nother|example/api:1|0.0.0.0:8002->80/tcp, [::]:8002->80/tcp|bridge|other-stack\n" ;;
esac'
}

add_card() { # INDEX VENDOR PCI_ID DRIVER SLOT RENDER [VRAM_TOTAL VRAM_USED]
  local dev="$root/sys/class/drm/card$1/device"
  mkdir -p "$dev/drm/card$1" "$dev/drm/$6"
  echo "$2" > "$dev/vendor"
  printf 'DRIVER=%s\nPCI_CLASS=30000\nPCI_ID=%s\nPCI_SLOT_NAME=%s\n' "$4" "$3" "$5" > "$dev/uevent"
  if [ -n "${7:-}" ]; then
    echo "$7" > "$dev/mem_info_vram_total"
    echo "$8" > "$dev/mem_info_vram_used"
  fi
}

# SFM_TEST_SH=dash runs the probe with dash, the sh of Ubuntu hosts.
probe_host() { SFM_PROBE_ROOT="$root" run "${SFM_TEST_SH:-sh}" "$probe" "$@"; }

test_probe_reports_amd_gpus_from_sysfs() {
  make_host
  probe_host /srv/sfm/models
  assert_eq "$CODE" 0 "exit code"
  assert_eq "$(value probe.version)" 1
  assert_eq "$(value host.name)" ai-host-a
  assert_eq "$(value host.os)" "Ubuntu 24.04.1 LTS"
  assert_eq "$(value host.kernel)" 6.0.0-fixture
  assert_eq "$(value host.mem_total_mib)" 32768
  assert_eq "$(value gpu.count)" 2 "the HDMI connector is not a GPU"
  assert_eq "$(value gpu.0.vendor)" amd
  assert_eq "$(value gpu.0.pci)" 0000:01:00.0
  assert_eq "$(value gpu.0.pci_id)" 1002:0001
  assert_eq "$(value gpu.0.driver)" amdgpu
  assert_eq "$(value gpu.0.vram_total_mib)" 16384
  assert_eq "$(value gpu.0.vram_used_mib)" 512
  assert_eq "$(value gpu.0.render_node)" /dev/dri/renderD128
  assert_contains "$(value gpu.0.model)" "AMD Radeon fixture accelerator"
  assert_eq "$(value gpu.1.vram_total_mib)" 32768
  assert_eq "$(value runtime.amd)" yes
  assert_eq "$(value runtime.nvidia)" n/a
  assert_eq "$(value runtime.intel)" n/a
  assert_eq "$(value group.video_gid)" 44
  assert_eq "$(value group.render_gid)" 110
  assert_eq "$(value docker.user_can_run)" yes
  assert_eq "$(value docker.server_version)" 27.3.1
  assert_eq "$(value docker.compose_version)" 2.29.7
  assert_eq "$(value docker.runtimes)" io.containerd.runc.v2,runc
  assert_eq "$(value disk.models_dir)" /srv/sfm/models
  assert_eq "$(value disk.models_free_gib)" 240
  assert_eq "$(value disk.docker_free_gib)" 240
}

test_probe_reports_whether_the_models_dir_is_writable() {
  make_host
  mkdir -p "$TMP/models"
  probe_host "$TMP/models/qwen"
  assert_eq "$(value disk.models_writable)" yes "a missing directory under a writable parent"
  chmod a-w "$TMP/models"
  probe_host "$TMP/models/qwen"
  assert_eq "$(value disk.models_writable)" no "a missing directory under a read-only parent"
  chmod u+w "$TMP/models"
}

test_probe_reports_port_owner() {
  make_host
  probe_host /srv/sfm/models 8000 8001 8002 8003
  assert_eq "$(value ports.listening)" 22,8000,8002,8014,8333
  assert_eq "$(value port.8000)" in-use "a listener on IPv6 only still holds the port"
  assert_eq "$(value port.8000.owner)" "unknown; host-network containers: inference-fixture (example/inference:1)"
  assert_eq "$(value port.8001)" free "an established connection is not a listener"
  assert_eq "$(value port.8002)" in-use
  assert_eq "$(value port.8002.owner)" "container other (example/api:1)"
  assert_eq "$(value port.8003)" free
  assert_eq "$(value port.8002.project)" "other-stack"
  assert_eq "$(value port.8000.project)" "" "no project for a listener that is not a published port"
  assert_eq "$(value container.0)" "inference-fixture|example/inference:1||host|"
}

test_probe_reports_compose_project_and_tools() {
  make_host
  stub docker '
case "$1 $2" in
  "version --format") echo 27.3.1 ;;
  "ps --format") printf "sfm-rerank|ghcr.io/ggml-org/llama.cpp:server-rocm-b12627|0.0.0.0:8002->8080/tcp|sfm-rerank_default|sfm-rerank\n" ;;
esac'
  stub curl
  stub sha256sum
  probe_host /srv/sfm/models 8002
  assert_eq "$(value port.8002.owner)" "container sfm-rerank (ghcr.io/ggml-org/llama.cpp:server-rocm-b12627)"
  assert_eq "$(value port.8002.project)" sfm-rerank
  assert_eq "$(value tools.curl)" yes
  assert_eq "$(value tools.sha256sum)" yes
}

test_probe_counts_a_published_port_without_a_listener() {
  make_host
  probe_host /srv/sfm/models 9000
  assert_eq "$(value port.9000)" free
  stub docker '
case "$1 $2" in
  "version --format") echo 27.3.1 ;;
  "ps --format") printf "web|example/web:2|0.0.0.0:9000->80/tcp|bridge|\n" ;;
esac'
  probe_host /srv/sfm/models 9000
  assert_eq "$(value port.9000)" in-use "Docker forwards it by NAT when the userland proxy is off"
  assert_eq "$(value port.9000.owner)" "container web (example/web:2)"
}

test_probe_defaults_to_the_kit_ports() {
  make_host
  probe_host
  assert_eq "$(value disk.models_dir)" /srv/sfm/models
  assert_eq "$(value port.8000)" in-use
  assert_eq "$(value port.8003)" free
}

test_probe_reads_nvidia_memory_from_nvidia_smi() {
  make_host
  rm -rf "$root/sys/class/drm/card1" "$root/dev/kfd"
  add_card 0 0x10de 10DE:2684 nvidia 0000:01:00.0 renderD128
  stub nvidia-smi 'echo "00000000:01:00.0, NVIDIA GeForce RTX 4090, 24564, 811"'
  stub docker '
case "$1 $2" in
  "version --format") echo 27.3.1 ;;
  "compose version") echo 2.29.7 ;;
  "info --format") case "$3" in *Runtimes*) echo "io.containerd.runc.v2 nvidia runc " ;; *) echo /var/lib/docker ;; esac ;;
esac'
  probe_host
  assert_eq "$(value gpu.count)" 1
  assert_eq "$(value gpu.0.vendor)" nvidia
  assert_eq "$(value gpu.0.model)" "NVIDIA GeForce RTX 4090"
  assert_eq "$(value gpu.0.vram_total_mib)" 24564
  assert_eq "$(value gpu.0.vram_used_mib)" 811
  assert_eq "$(value runtime.nvidia)" yes
  assert_eq "$(value runtime.amd)" n/a
}

test_probe_reports_unknown_memory_for_intel() {
  make_host
  rm -rf "$root/sys/class/drm/card0" "$root/sys/class/drm/card1" "$root/dev/kfd" "$root/dev/dri/renderD129"
  add_card 0 0x8086 8086:E211 xe 0000:03:00.0 renderD128
  probe_host
  assert_eq "$(value gpu.0.vendor)" intel
  assert_eq "$(value gpu.0.driver)" xe
  assert_eq "$(value gpu.0.vram_total_mib)" unknown "no sysfs memory counter for this driver"
  assert_eq "$(value runtime.intel)" yes
}

test_probe_survives_without_docker_access() {
  make_host
  stub docker 'echo "permission denied while trying to connect to the Docker daemon socket" >&2; exit 1'
  probe_host
  assert_eq "$CODE" 0 "exit code"
  assert_eq "$(value docker.user_can_run)" no
  assert_eq "$(value docker.server_version)" ""
  assert_eq "$(value port.8002)" in-use "ports come from /proc, not from Docker"
  assert_eq "$(value port.8002.owner)" "unknown; not a container that publishes it"
}

run_tests "$@"
```

`infra/models/tests/inventory.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

inventory="$KIT/scripts/inventory.sh"

# An ssh that accepts key access and runs the remote command on this machine, reading the
# script from stdin exactly as the real one would. The "host" it answers for has no GPU.
ssh_that_works() {
  mkdir -p "$TMP/root/proc/net" "$TMP/root/etc" "$TMP/root/sys/class/drm"
  printf 'PRETTY_NAME="Debian GNU/Linux 13 (trixie)"\n' > "$TMP/root/etc/os-release"
  stub ssh '
while [ "$1" = "-o" ]; do shift 2; done
shift                       # the target
[ "$1" = true ] && exit 0   # the key-access check
SFM_PROBE_ROOT="$TMP/root" exec "$@"'
  stub docker 'exit 1'
}

test_inventory_stops_without_key_access() {
  stub ssh 'echo "tester@gpu.example: Permission denied (publickey,password)." >&2; exit 255'
  run bash "$inventory" tester@gpu.example
  assert_eq "$CODE" 4 "exit code"
  assert_eq "$OUT" "" "nothing may be reported for a host that was not reached"
  assert_contains "$ERR" "cannot open an SSH session to tester@gpu.example with a key"
  assert_contains "$ERR" "this kit never uses passwords"
  assert_contains "$ERR" "Ask the owner of the host to install your public key"
  assert_eq "$(calls ssh | wc -l | tr -d ' ')" 1 "only the access check may run"
  assert_contains "$(calls ssh)" "BatchMode=yes"
  assert_contains "$(calls ssh)" "PasswordAuthentication=no"
}

test_inventory_runs_the_probe_over_ssh() {
  ssh_that_works
  run bash "$inventory" --models-dir /data/models --ports "8000 8001" tester@gpu.example
  assert_eq "$CODE" 0 "exit code"
  assert_eq "$(printf '%s\n' "$OUT" | sed -n 1p)" "inventory.target=tester@gpu.example"
  case "$(printf '%s\n' "$OUT" | sed -n 2p)" in
    inventory.date=20[0-9][0-9]-[01][0-9]-[0-3][0-9]T[0-2][0-9]:[0-5][0-9]:[0-6][0-9]Z) ;;
    *) fail "second line is not a UTC timestamp: $(printf '%s\n' "$OUT" | sed -n 2p)" ;;
  esac
  assert_contains "$OUT" "host.os=Debian GNU/Linux 13 (trixie)"
  assert_contains "$OUT" "gpu.count=0"
  assert_contains "$OUT" "disk.models_dir=/data/models"
  assert_contains "$OUT" "port.8001=free"
  assert_not_contains "$OUT" "port.8002=" "only the requested ports are probed"
  assert_eq "$(calls ssh | wc -l | tr -d ' ')" 2 "one access check, one probe"
  local probe_call
  probe_call="$(calls ssh | sed -n 2p)"
  assert_contains "$probe_call" "BatchMode=yes"
  assert_contains "$probe_call" "$(printf 'tester@gpu.example\tsh\t-s\t--\t/data/models\t8000\t8001')"
}

test_inventory_rejects_unsafe_arguments() {
  ssh_that_works
  run bash "$inventory" --models-dir '/srv/models; reboot' tester@gpu.example
  assert_eq "$CODE" 2 "exit code for a path with shell characters"
  run bash "$inventory" --models-dir relative/dir tester@gpu.example
  assert_eq "$CODE" 2 "exit code for a relative path"
  run bash "$inventory" --ports '8000;id' tester@gpu.example
  assert_eq "$CODE" 2 "exit code for ports with shell characters"
  run bash "$inventory"
  assert_eq "$CODE" 2 "exit code without a target"
  assert_contains "$ERR" "usage: inventory.sh"
  assert_eq "$(calls ssh)" "" "no SSH call for invalid arguments"
}

run_tests "$@"
```

`infra/models/tests/headers.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"
# The repository's header check skips files without an extension and *.py; this one covers the
# whole kit. Markdown, host files other than the example and inventory records are exempt.

kit_files() {
  (cd "$KIT" && find . -type f ! -name '*.md' ! -name '*.inventory' ! -path './hosts/*.env' -print) | sed 's|^\./||' | sort
  [ ! -f "$KIT/hosts/example.env" ] || echo hosts/example.env
}
# versioned_files: every file git would track in the kit (host files and inventories are ignored).
versioned_files() {
  (cd "$KIT" && find . -type f ! -name '*.inventory' ! -path './hosts/*.env' -print) | sed 's|^\./||' | sort
  [ ! -f "$KIT/hosts/example.env" ] || echo hosts/example.env
}

test_kit_files_carry_the_spdx_header() {
  local f
  for f in $(kit_files); do
    head -n 3 "$KIT/$f" | grep -q 'SPDX-License-Identifier: Apache-2.0' || fail "missing SPDX header: infra/models/$f"
  done
}

test_kit_commands_are_executable() {
  local f
  for f in $(cd "$KIT" && ls sfm-models scripts/*.sh scripts/*.py tests/*.sh 2>/dev/null); do
    [ -x "$KIT/$f" ] || fail "not executable: infra/models/$f (chmod +x)"
  done
}

test_versioned_files_name_no_private_address() {
  local f hit
  for f in $(versioned_files); do
    hit="$(grep -n -E '(^|[^0-9.])(10\.[0-9]{1,3}|172\.(1[6-9]|2[0-9]|3[01])|192\.168)\.[0-9]{1,3}\.[0-9]{1,3}([^0-9]|$)' "$KIT/$f" | head -n 1 || true)"
    [ -z "$hit" ] || fail "infra/models/$f:$hit (use 192.0.2.x or a host alias)"
  done
}

run_tests "$@"
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `chmod +x infra/models/tests/*.sh && bash infra/models/tests/run.sh`
Expected: código 1, com `FAIL host-probe.test.sh` (as linhas indentadas mostram saídas vazias, como `values differ: got '', want 'free'`: o probe ainda não existe) e `FAIL inventory.test.sh`; `ok   headers.test.sh`. Os testes de cada arquivo rodam em ordem alfabética (`declare -F`).

- [ ] **Step 4: Implement `infra/models/scripts/lib.sh`**

Conteúdo exato (as Tasks 2 e 4 acrescentam funções no fim):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Shared by the kit's scripts. Source it; it has no side effects.
# Exit codes used across the kit: 0 ok, 1 failed check or remote failure, 2 usage or
# configuration error, 3 port in use, 4 no SSH key access, 5 not enough disk space.

# Every ssh call of the kit uses these. BatchMode makes ssh fail instead of asking for a password.
# shellcheck disable=SC2034 # used by the scripts that source this file
SFM_SSH_OPTS=(-o BatchMode=yes -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no -o ConnectTimeout=10)

die() {
  local code="$1"
  shift
  printf 'sfm: %s\n' "$*" >&2
  exit "$code"
}

need() {
  local p
  for p in "$@"; do
    command -v "$p" >/dev/null 2>&1 || die 2 "missing required program: $p"
  done
}

# env_get FILE KEY: the value of the last KEY=VALUE line, without surrounding quotes.
env_get() {
  sed -n "s/^[[:space:]]*$2=//p" "$1" | tail -n 1 | sed -e 's/^"\(.*\)"$/\1/' -e "s/^'\(.*\)'\$/\1/"
}

# ssh_check TARGET: exits 4 unless a key-only SSH session to TARGET works.
ssh_check() {
  if ! ssh "${SFM_SSH_OPTS[@]}" "$1" true >/dev/null 2>&1; then
    printf 'sfm: cannot open an SSH session to %s with a key.\n' "$1" >&2
    printf 'sfm: this kit never uses passwords. Ask the owner of the host to install your public key\n' >&2
    printf 'sfm: and to confirm the host key is in your known_hosts, then run this again.\n' >&2
    exit 4
  fi
}
```

- [ ] **Step 5: Implement `infra/models/scripts/host-probe.sh`**

Roda no host, por `sh -s`: só `sh` POSIX, nenhuma ferramenta de fabricante obrigatória (GPU vem do sysfs; `nvidia-smi` e `lspci` só completam nome e memória quando existem). Conteúdo exato:

```sh
#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Prints an inventory of this machine as key=value lines. It only reads; it changes nothing.
# Usage: sh host-probe.sh [MODELS_DIR [PORT...]]
# It runs on the GPU host; inventory.sh sends it there over SSH. POSIX sh only.
set -u

root="${SFM_PROBE_ROOT:-}" # tests point this at a fake /sys, /proc, /dev and /etc
models_dir="${1:-/srv/sfm/models}"
[ "$#" -gt 0 ] && shift
[ "$#" -gt 0 ] || set -- 8000 8001 8002 8003

kv() { printf '%s=%s\n' "$1" "$2"; }
have() { command -v "$1" >/dev/null 2>&1; }

# free_gib DIR: free space, in whole GiB, of the filesystem holding DIR or its nearest existing parent.
free_gib() {
  d="$1"
  while [ ! -d "$d" ] && [ "$d" != "/" ]; do d="$(dirname "$d")"; done
  df -Pk "$d" 2>/dev/null | awk 'NR == 2 { printf "%d", $4 / 1048576 }'
}

kv probe.version 1
kv host.name "$(hostname 2>/dev/null || echo unknown)"
os=""
[ -r "$root/etc/os-release" ] && os="$(sed -n 's/^PRETTY_NAME=//p' "$root/etc/os-release" | sed -n '1p' | tr -d '"')"
kv host.os "${os:-unknown}"
kv host.kernel "$(uname -r 2>/dev/null || echo unknown)"
kv host.arch "$(uname -m 2>/dev/null || echo unknown)"
mem=""
[ -r "$root/proc/meminfo" ] && mem="$(awk '/^MemTotal:/ { printf "%d", $2 / 1024 }' "$root/proc/meminfo")"
kv host.mem_total_mib "${mem:-unknown}"

# --- Docker ---------------------------------------------------------------------------------
docker_ok=no
runtimes=""
if ! have docker; then
  kv docker.user_can_run not-installed
elif ver="$(docker version --format '{{.Server.Version}}' 2>/dev/null)" && [ -n "$ver" ]; then
  docker_ok=yes
  kv docker.user_can_run yes
  kv docker.server_version "$ver"
  kv docker.compose_version "$(docker compose version --short 2>/dev/null || echo unavailable)"
  runtimes="$(docker info --format '{{range $k, $v := .Runtimes}}{{$k}} {{end}}' 2>/dev/null | sed 's/ *$//' | tr ' ' ',')"
  kv docker.runtimes "${runtimes:-unknown}"
  docker_root="$(docker info --format '{{.DockerRootDir}}' 2>/dev/null)"
  kv docker.root_dir "${docker_root:-unknown}"
  [ -n "$docker_root" ] && kv disk.docker_free_gib "$(free_gib "$docker_root")"
else
  kv docker.user_can_run no
fi

# --- GPUs (from sysfs, so it works without vendor tools) ---------------------------------------
n=0
vendors=""
for card in "$root"/sys/class/drm/card[0-9]*; do
  [ -r "$card/device/vendor" ] || continue
  case "${card##*/}" in *-*) continue ;; esac # connectors such as card0-HDMI-A-1
  vid="$(cat "$card/device/vendor")"
  case "$vid" in
    0x10de) vendor=nvidia ;;
    0x1002) vendor=amd ;;
    0x8086) vendor=intel ;;
    *) vendor=other ;;
  esac
  pci="$(sed -n 's/^PCI_SLOT_NAME=//p' "$card/device/uevent" 2>/dev/null)"
  driver="$(sed -n 's/^DRIVER=//p' "$card/device/uevent" 2>/dev/null)"
  pci_id="$(sed -n 's/^PCI_ID=//p' "$card/device/uevent" 2>/dev/null | tr 'A-F' 'a-f')"
  render=""
  for r in "$card"/device/drm/renderD*; do
    [ -e "$r" ] && { render="${r##*/}"; break; }
  done

  model=""
  total=""
  used=""
  if [ "$vendor" = nvidia ] && have nvidia-smi; then
    # nvidia-smi prints the bus id as 00000000:01:00.0; sysfs uses 0000:01:00.0.
    row="$(nvidia-smi --query-gpu=pci.bus_id,name,memory.total,memory.used --format=csv,noheader,nounits 2>/dev/null |
      awk -F', ' -v want="$pci" '{ id = tolower($1); if (substr(id, length(id) - length(want) + 1) == want) print }')"
    model="$(printf '%s' "$row" | awk -F', ' '{ print $2 }')"
    total="$(printf '%s' "$row" | awk -F', ' '{ print $3 }')"
    used="$(printf '%s' "$row" | awk -F', ' '{ print $4 }')"
  fi
  if [ -z "$total" ] && [ -r "$card/device/mem_info_vram_total" ]; then # amdgpu
    total="$(awk '{ printf "%d", $1 / 1048576 }' "$card/device/mem_info_vram_total")"
    used="$(awk '{ printf "%d", $1 / 1048576 }' "$card/device/mem_info_vram_used" 2>/dev/null)"
  fi
  if [ -z "$model" ] && have lspci && [ -n "$pci" ]; then
    model="$(lspci -s "$pci" 2>/dev/null | sed -n '1s/^[^:]*:[^:]*: //p')"
  fi

  kv "gpu.$n.vendor" "$vendor"
  kv "gpu.$n.pci" "${pci:-unknown}"
  kv "gpu.$n.pci_id" "${pci_id:-unknown}"
  kv "gpu.$n.model" "${model:-unknown}"
  kv "gpu.$n.driver" "${driver:-none}"
  kv "gpu.$n.vram_total_mib" "${total:-unknown}"
  kv "gpu.$n.vram_used_mib" "${used:-unknown}"
  if [ -n "$render" ] && [ -e "$root/dev/dri/$render" ]; then
    kv "gpu.$n.render_node" "/dev/dri/$render"
  else
    kv "gpu.$n.render_node" none
  fi
  vendors="$vendors $vendor"
  n=$((n + 1))
done
kv gpu.count "$n"

# --- What a container needs to reach each vendor's GPUs ----------------------------------------
has_vendor() { case " $vendors " in *" $1 "*) return 0 ;; *) return 1 ;; esac; }
render_nodes=0
for r in "$root"/dev/dri/renderD*; do
  [ -e "$r" ] && render_nodes=$((render_nodes + 1))
done

if ! has_vendor nvidia; then
  kv runtime.nvidia n/a
elif case ",$runtimes," in *,nvidia,*) true ;; *) false ;; esac || have nvidia-ctk; then
  kv runtime.nvidia yes
else
  kv runtime.nvidia no
fi
if ! has_vendor amd; then
  kv runtime.amd n/a
elif [ -e "$root/dev/kfd" ] && [ "${render_nodes:-0}" -gt 0 ]; then
  kv runtime.amd yes
else
  kv runtime.amd no
fi
if ! has_vendor intel; then
  kv runtime.intel n/a
elif [ "${render_nodes:-0}" -gt 0 ]; then
  kv runtime.intel yes
else
  kv runtime.intel no
fi
for g in video render; do
  gid="$(awk -F: -v g="$g" '$1 == g { print $3 }' "$root/etc/group" 2>/dev/null)"
  kv "group.${g}_gid" "${gid:-none}"
done

# --- Tools that sfm-models pull needs on the host ---------------------------------------------
for tool in curl sha256sum; do
  if have "$tool"; then kv "tools.$tool" yes; else kv "tools.$tool" no; fi
done

# --- Disk --------------------------------------------------------------------------------------
kv disk.models_dir "$models_dir"
kv disk.models_free_gib "$(free_gib "$models_dir")"
# Whether this user can write there: the directory itself, or the nearest existing parent.
d="$models_dir"
while [ ! -d "$d" ] && [ "$d" != "/" ]; do d="$(dirname "$d")"; done
if [ -w "$d" ]; then kv disk.models_writable yes; else kv disk.models_writable no; fi

# --- Ports -------------------------------------------------------------------------------------
listening="$(cat "$root/proc/net/tcp" "$root/proc/net/tcp6" 2>/dev/null | awk '
  function hex(s,    i, v) { v = 0; s = toupper(s); for (i = 1; i <= length(s); i++) v = v * 16 + index("0123456789ABCDEF", substr(s, i, 1)) - 1; return v }
  $4 == "0A" { k = split($2, a, ":"); print hex(a[k]) }' | sort -n | uniq)"
kv ports.listening "$(printf '%s' "$listening" | tr '\n' ',' | sed 's/,$//')"

containers=""
[ "$docker_ok" = yes ] && containers="$(docker ps --format '{{.Names}}|{{.Image}}|{{.Ports}}|{{.Networks}}|{{.Label "com.docker.compose.project"}}' 2>/dev/null)"
host_net="$(printf '%s\n' "$containers" | awk -F'|' '$4 == "host" { printf "%s%s (%s)", sep, $1, $2; sep = ", " }')"

for port in "$@"; do
  # A published port counts even without a listening socket: with the userland proxy off,
  # Docker forwards it by NAT only.
  owner="$(printf '%s\n' "$containers" | awk -F'|' -v p=":$port->" 'index($3, p) { printf "%s (%s)", $1, $2; exit }')"
  project="$(printf '%s\n' "$containers" | awk -F'|' -v p=":$port->" 'index($3, p) { print $5; exit }')"
  if [ -z "$owner" ] && ! printf '%s\n' "$listening" | grep -qx "$port"; then
    kv "port.$port" free
    continue
  fi
  kv "port.$port" in-use
  if [ -n "$owner" ]; then
    kv "port.$port.owner" "container $owner"
    [ -n "$project" ] && kv "port.$port.project" "$project"
  elif [ -n "$host_net" ]; then
    kv "port.$port.owner" "unknown; host-network containers: $host_net"
  else
    kv "port.$port.owner" "unknown; not a container that publishes it"
  fi
done

i=0
printf '%s\n' "$containers" | while IFS= read -r line; do
  [ -n "$line" ] || continue
  kv "container.$i" "$line"
  i=$((i + 1))
done
```

- [ ] **Step 6: Implement `infra/models/scripts/inventory.sh`**

Conforme a interface, com o cabeçalho SPDX e `set -euo pipefail`, carregando `lib.sh`. Opções `--models-dir` (padrão `/srv/sfm/models`) e `--ports` (padrão `"8000 8001 8002 8003"`) e um único alvo; uso errado → `die 2` com `usage: inventory.sh [--models-dir DIR] [--ports "P1 P2 ..."] SSH_TARGET`. Os dois valores viajam na linha de comando remota, por isso o diretório tem de ser absoluto e só com `[A-Za-z0-9_./-]` e as portas só dígitos e espaços (código 2). Depois `need ssh`, `ssh_check`, as duas linhas `inventory.*` (data com `date -u +%Y-%m-%dT%H:%M:%SZ`) e o probe pela entrada padrão; falha remota → `die 1 "the probe did not finish on <alvo>"`:

```bash
ssh "${SFM_SSH_OPTS[@]}" "$target" sh -s -- "$models_dir" $ports < "$here/host-probe.sh"
```

- [ ] **Step 7: Run tests to verify they pass**

Run: `chmod +x infra/models/scripts/*.sh && bash infra/models/tests/run.sh && SFM_TEST_SH=dash bash infra/models/tests/host-probe.test.sh`
Expected: `ok` nas três linhas, `KIT TESTS PASS`, e `PASS` do probe com `dash` (o `sh` dos hosts Ubuntu; no CI ele já é o `sh`).

- [ ] **Step 8: Ignorar os registros de inventário e commit**

Acrescente ao `.gitignore`, logo depois das linhas de `infra/models/hosts/` do P01: `infra/models/hosts/*.inventory`.

Run: `git add -A && git status --short`
Expected: só arquivos de `infra/models/scripts/`, `infra/models/tests/` e o `.gitignore`.

```bash
git commit -s -m "feat(models): add host inventory over key-only SSH"
```

- [ ] **Step 9: Acesso por chave aos dois hosts**

Defina `AI_HOST_A` e `AI_HOST_B` com os alvos SSH reais, no formato `conta@endereço`.
Os endereços de documentação do §4 da spec servem apenas como exemplos. O teste
abaixo mostra a conta selecionada e usa exclusivamente autenticação por chave.

```bash
: "${AI_HOST_A:?Defina o alvo SSH para ai-host-a}" "${AI_HOST_B:?Defina o alvo SSH para ai-host-b}"
for h in "$AI_HOST_A" "$AI_HOST_B"; do
  echo "$h user=$(ssh -G "$h" | awk '$1 == "user" { print $2 }')"
  ssh -o BatchMode=yes -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no -o ConnectTimeout=10 "$h" true; echo "exit=$?"
done
```

Expected: `exit=0` para cada host configurado. Com `exit=255` e `Permission denied (publickey…)`, **pare naquele host**, informe ao administrador qual conta foi tentada e siga para a Task 2; as Tasks 2 a 9 dispensam acesso aos hosts. Comece as Tasks 10 e 11 somente quando o inventário do respectivo host estiver pronto. Selecione outra conta com `<conta>@<endereço>`.

- [ ] **Step 10: Inventário dos hosts**

O inventário verifica as quatro portas padrão e o diretório de modelos. Use os alvos
SSH confirmados no Step 9.

```bash
infra/models/scripts/inventory.sh --models-dir /srv/sfm/models --ports "8000 8001 8002 8003" "$AI_HOST_A" > infra/models/hosts/ai-host-a.inventory
infra/models/scripts/inventory.sh --models-dir /srv/sfm/models --ports "8000 8001 8002 8003" "$AI_HOST_B" > infra/models/hosts/ai-host-b.inventory
grep -E '^(gpu\.|runtime\.|docker\.(user_can_run|server_version|compose_version)|group\.|tools\.|disk\.models|port\.)' infra/models/hosts/ai-host-a.inventory infra/models/hosts/ai-host-b.inventory
```

Expected: o inventário registra os dispositivos e as portas encontrados. As variantes
AMD e Intel abaixo são exemplos. Escolha as receitas e os índices das GPUs pelos
valores retornados e pelo dimensionamento do §15.2 da spec.

- `ai-host-a.inventory`: para ROCm, confirme `runtime.amd=yes` e GPUs `gpu.N.vendor=amd`
  com `driver=amdgpu`. Compare a memória livre com o dimensionamento das funções
  e verifique o estado das portas `8000` a `8003`.
- `ai-host-b.inventory`: para XPU, confirme `runtime.intel=yes` e uma GPU `gpu.N.vendor=intel`
  com driver `xe` ou `i915`. Quando `vram_total_mib=unknown`, use o check XPU do Step 11.
- Nos dois: `docker.user_can_run=yes`, `tools.curl=yes`, `tools.sha256sum=yes`, `disk.models_writable=yes`.

Decisões que saem daqui, para a Task 10: porta ocupada → outra porta na variável `SFM_<FUNÇÃO>_PORT` do arquivo do host (o kit nunca libera porta de ninguém); `docker.user_can_run=no` → peça ao dono para pôr a conta no grupo `docker` (o kit não usa `sudo`); `disk.models_writable=no` → rode de novo com `--models-dir /home/<conta>/sfm-models` (o mesmo valor vai para `SFM_MODELS_DIR`) ou peça ao dono um diretório gravável num disco com espaço (`disk.models_free_gib` ≥ 120 em `ai-host-a`, ≥ 40 em `ai-host-b`).

- [ ] **Step 11: "A verificar no início", parte dos hosts**

Confirme os alvos do Step 9 e defina os GIDs numéricos de `video` e `render` com
os valores do inventário do host. Acrescente a saída de cada comando ao respectivo
`.inventory`, precedida de uma linha `# check N`.

```bash
# Set AI_HOST_A_VIDEO_GID, AI_HOST_A_RENDER_GID, AI_HOST_B_VIDEO_GID and
# AI_HOST_B_RENDER_GID to the numeric group IDs from the corresponding inventory.
# ai-host-a: checks 6, 7, 9 and 10
ssh -o BatchMode=yes "$AI_HOST_A" docker run --rm --device /dev/kfd --device /dev/dri --group-add "${AI_HOST_A_VIDEO_GID:?}" --group-add "${AI_HOST_A_RENDER_GID:?}" \
  --security-opt seccomp=unconfined --entrypoint python3 vllm/vllm-openai-rocm:v0.34.0 -c \
  "'import torch; [print(i, torch.cuda.get_device_name(i), torch.cuda.get_device_properties(i).gcnArchName, torch.cuda.get_device_properties(i).total_memory // 2**20) for i in range(torch.cuda.device_count())]'"
ssh -o BatchMode=yes "$AI_HOST_A" docker run --rm --entrypoint python3 vllm/vllm-openai-rocm:v0.34.0 -c "'import librosa, soundfile; print(\"audio ok\")'"
ssh -o BatchMode=yes "$AI_HOST_A" "docker run --rm vllm/vllm-openai-rocm:v0.34.0 --help=all | grep -c -E -- '--(served-model-name|tensor-parallel-size|gpu-memory-utilization|max-model-len|reasoning-parser|limit-mm-per-prompt|mm-encoder-tp-mode|quantization|runner|convert|hf-overrides|chat-template|enforce-eager)\b'"
ssh -o BatchMode=yes "$AI_HOST_A" docker run --rm --device /dev/kfd --device /dev/dri --group-add "${AI_HOST_A_VIDEO_GID:?}" --group-add "${AI_HOST_A_RENDER_GID:?}" \
  --security-opt seccomp=unconfined ghcr.io/ggml-org/llama.cpp:server-rocm-b12627 --list-devices
# ai-host-b: checks 7, 8, 10 and 11
ssh -o BatchMode=yes "$AI_HOST_B" docker run --rm --entrypoint python3 vllm/vllm-openai-xpu:v0.34.0 -c "'import librosa, soundfile; print(\"audio ok\")'"
ssh -o BatchMode=yes "$AI_HOST_B" docker run --rm --privileged --device /dev/dri -v /dev/dri/by-path:/dev/dri/by-path -e ZES_ENABLE_SYSMAN=1 \
  --entrypoint python3 vllm/vllm-openai-xpu:v0.34.0 -c \
  "'import torch; f, t = torch.xpu.mem_get_info(0); print(torch.xpu.is_available(), torch.xpu.get_device_name(0), f // 2**20, t // 2**20)'"
ssh -o BatchMode=yes "$AI_HOST_B" docker run --rm --device /dev/dri --group-add "${AI_HOST_B_VIDEO_GID:?}" --group-add "${AI_HOST_B_RENDER_GID:?}" \
  ghcr.io/ggml-org/llama.cpp:server-vulkan-b12627 --list-devices
ssh -o BatchMode=yes "$AI_HOST_B" "docker run --rm --entrypoint whisper-server ghcr.io/ggml-org/whisper.cpp:main-vulkan-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec --help 2>&1 | grep -c -- --inference-path"
```

Expected: as saídas dos itens 6 a 11 de “A verificar no início”. A primeira execução
de cada imagem pode baixá-la. Anote os índices das GPUs reservadas para `chat` e
`vision` em `SFM_CHAT_GPUS` e os de `rerank` em `SFM_RERANK_GPUS`. Registre o suporte
ao áudio e a memória observada para escolher as variantes das Tasks 10 e 11.
Os inventários ficam fora do git.

---

### Task 2: Receitas vLLM, arquivo de host de exemplo e validação das receitas

**Files:**
- Create: `infra/models/vllm/chat.yml`, `infra/models/vllm/embed.yml`, `infra/models/vllm/rerank.yml`, `infra/models/vllm/asr.yml`
- Create: `infra/models/hosts/example.env`, `infra/models/scripts/validate-recipes.sh`
- Modify: `infra/models/scripts/lib.sh` (acrescenta `runtime_variants`)
- Test: `infra/models/tests/compose.test.sh`

**Interfaces:**
- Consumes: `die`, `need` e `env_get` de `lib.sh`; `tests/helpers.sh` (Task 1).
- Produces:
  ```bash
  runtime_variants RUNTIME   # prints the Compose profiles of a runtime; returns 1 for an unknown one
                             # vllm -> "nvidia amd intel"; llamacpp -> "cuda rocm vulkan"; whisper -> "cpu cuda vulkan"
  ```
  - Receita = um arquivo Compose por função e runtime: `<runtime>/<função>.yml`, projeto `sfm-<função>` (chave `name:`), um serviço por variante, todos com `container_name: sfm-<função>`, ativados só pelo perfil do mesmo nome. A porta interna é 8000 no vLLM, publicada em `${SFM_BIND:-0.0.0.0}:${SFM_<F>_PORT:-<padrão>}`. O modelo é lido de `/models/${SFM_<F>_MODEL}`, com `${SFM_MODELS_DIR}` montado só para leitura em `/models`.
  - Variáveis que as receitas vLLM leem do arquivo do host (`F` é `CHAT`, `EMBED`, `RERANK` ou `ASR`; obrigatórias marcadas com `!`):

    | Variável | Padrão | Uso |
    |---|---|---|
    | `SFM_MODELS_DIR` ! | — | diretório absoluto dos modelos no host |
    | `SFM_BIND` | `0.0.0.0` | interface em que as portas são publicadas |
    | `SFM_VIDEO_GID`, `SFM_RENDER_GID` | `video`, `render` | grupos dos dispositivos de GPU (`group_add` do vLLM `amd`, do llama.cpp `rocm` e `vulkan` e do whisper.cpp `vulkan`); o `sfm-models` exige o número nas variantes `amd`, `intel`, `rocm` e `vulkan` |
    | `SFM_VLLM_IMAGE_NVIDIA`, `_AMD`, `_INTEL` | as três imagens `v0.34.0` do Tech Stack | troca de imagem |
    | `SFM_F_MODEL` !, `SFM_F_NAME` ! | — | caminho sob `SFM_MODELS_DIR`; nome servido (`--served-model-name`) |
    | `SFM_F_PORT` | 8000, 8001, 8002, 8003 | porta publicada |
    | `SFM_F_GPUS` | `0` | índices visíveis (`CUDA_VISIBLE_DEVICES`, `HIP_VISIBLE_DEVICES`, `ZE_AFFINITY_MASK`) |
    | `SFM_F_TP` | `1` | `--tensor-parallel-size` |
    | `SFM_F_GPU_MEMORY` | `0.90` | `--gpu-memory-utilization` |
    | `SFM_F_CTX` | 32768 (`chat`, `embed`), 8192 (`rerank`, `asr`) | `--max-model-len` |
    | `SFM_F_QUANTIZATION` | vazio | `--quantization`, só quando definida |
    | `SFM_F_EXTRA_ARGS` | vazio | argumentos acrescentados ao fim, divididos como num shell |
    | `SFM_CHAT_MAX_IMAGES` | `8` | `--limit-mm-per-prompt` |
    | `SFM_RERANK_HF_OVERRIDES`, `SFM_RERANK_CHAT_TEMPLATE` | vazio | `--hf-overrides` e `--chat-template`, só quando definidas |

    O arquivo do host carrega também o que só o `sfm-models` lê (Task 4 e 5): `SFM_SSH_TARGET`, `SFM_ENDPOINT_HOST`, `SFM_F_RUNTIME` (`vllm`, `llamacpp`, `whisper` ou vazio = função fora deste host), `SFM_F_VARIANT`, `SFM_F_REPO`, `SFM_F_REVISION`, `SFM_F_INCLUDE`.
  - `bash infra/models/scripts/validate-recipes.sh [HOST_FILE...]`: renderiza com `docker compose -f <receita> --env-file <arquivo> --profile <variante> config -q` cada receita existente, em cada variante, com um arquivo de host sintético completo; depois, para cada arquivo de host dado (padrão `hosts/example.env`), cada função que ele atribui. Uma linha por renderização, `ok   <runtime>/<função>.yml [<variante>] <rótulo>` ou `FAIL <runtime>/<função>.yml [<variante>] <rótulo>: <erro>`, com o rótulo `synthetic` ou o nome do arquivo do host. Última linha em caso de sucesso: `RECIPES OK`; código 1 se alguma falhar, 2 para um arquivo que não existe. Nunca fala com um daemon.

- [ ] **Step 1: Write the failing test**

`infra/models/tests/compose.test.sh` (a Task 3 acrescenta os testes de llama.cpp e whisper.cpp):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"
# These tests run the real `docker compose config`, which never contacts a daemon.

host_file() { # writes $TMP/host.env from the arguments, one KEY=VALUE each
  printf '%s\n' "$@" >"$TMP/host.env"
}
reference_host() {
  host_file SFM_MODELS_DIR=/srv/sfm/models SFM_VIDEO_GID=44 SFM_RENDER_GID=110 \
    SFM_CHAT_MODEL=Qwen3.8-27B-FP8 SFM_CHAT_NAME=Qwen/Qwen3.8-27B-FP8 SFM_CHAT_GPUS=0,1 \
    SFM_CHAT_TP=2 SFM_CHAT_CTX=65536 \
    SFM_EMBED_MODEL=Qwen3-Embedding-8B SFM_EMBED_NAME=Qwen/Qwen3-Embedding-8B \
    SFM_RERANK_MODEL=Qwen3-Reranker-8B SFM_RERANK_NAME=Qwen/Qwen3-Reranker-8B SFM_RERANK_GPUS=2 \
    'SFM_RERANK_HF_OVERRIDES={"architectures":["Qwen3ForSequenceClassification"],"classifier_from_token":["no","yes"],"is_original_qwen3_reranker":true}' \
    SFM_RERANK_CHAT_TEMPLATE=/etc/sfm/qwen3_reranker.jinja \
    SFM_ASR_MODEL=Qwen3-ASR-1.7B SFM_ASR_NAME=Qwen/Qwen3-ASR-1.7B
}
# render RECIPE PROFILE: the rendered project as JSON in OUT (exit code in CODE).
render() { run docker compose -f "$KIT/$1" --env-file "$TMP/host.env" --profile "$2" config --format json; }
q() { printf '%s' "$OUT" | jq -c "$1"; }

test_vllm_chat_amd_renders_the_reference_command() {
  reference_host
  render vllm/chat.yml amd
  assert_eq "$CODE" 0 "render exit code: $ERR"
  assert_eq "$(q .services.amd.command)" '["/models/Qwen3.8-27B-FP8","--served-model-name","Qwen/Qwen3.8-27B-FP8","--host","0.0.0.0","--port","8000","--tensor-parallel-size","2","--gpu-memory-utilization","0.90","--max-model-len","65536","--reasoning-parser","qwen3","--limit-mm-per-prompt","{\"image\": 8, \"video\": 0}","--mm-encoder-tp-mode","data"]'
  assert_eq "$(q .services.amd.entrypoint)" '["vllm","serve"]'
  assert_eq "$(q .services.amd.image)" '"vllm/vllm-openai-rocm:v0.34.0"'
  assert_eq "$(q .services.amd.container_name)" '"sfm-chat"'
  assert_eq "$(q .name)" '"sfm-chat"'
}

test_vllm_variants_select_gpus_per_vendor() {
  reference_host
  render vllm/chat.yml nvidia
  assert_eq "$(q .services.nvidia.gpus)" '[{"count":-1}]'
  assert_eq "$(q .services.nvidia.environment.CUDA_VISIBLE_DEVICES)" '"0,1"'
  assert_eq "$(q .services.nvidia.image)" '"vllm/vllm-openai:v0.34.0"'
  render vllm/chat.yml amd
  assert_eq "$(q '[.services.amd.devices[].source]')" '["/dev/kfd","/dev/dri"]'
  assert_eq "$(q .services.amd.group_add)" '["44","110"]'
  assert_eq "$(q .services.amd.environment.HIP_VISIBLE_DEVICES)" '"0,1"'
  assert_eq "$(q .services.amd.security_opt)" '["seccomp=unconfined"]'
  render vllm/chat.yml intel
  assert_eq "$(q .services.intel.privileged)" true
  assert_eq "$(q .services.intel.entrypoint)" null "the Intel images keep their own entrypoint"
  assert_eq "$(q .services.intel.environment.ZE_AFFINITY_MASK)" '"0,1"'
  assert_contains "$(q '[.services.intel.volumes[].source]')" '"/dev/dri/by-path"'
}

test_models_are_mounted_read_only_and_offline() {
  reference_host
  for recipe in vllm/chat.yml vllm/embed.yml vllm/rerank.yml vllm/asr.yml; do
    render "$recipe" amd
    assert_eq "$(q '.services.amd.volumes[0] | [.source, .target, .read_only]')" '["/srv/sfm/models","/models",true]' "$recipe"
    assert_eq "$(q '.services.amd.environment | [.HF_HUB_OFFLINE, .VLLM_NO_USAGE_STATS, .DO_NOT_TRACK]')" '["1","1","1"]' "$recipe"
  done
  render vllm/embed.yml amd
  assert_eq "$(q '.services.amd.ports[0] | [.host_ip, .published, .target]')" '["0.0.0.0","8001",8000]'
}

test_compose_requires_model_and_models_dir() {
  host_file SFM_CHAT_MODEL=m SFM_CHAT_NAME=n
  render vllm/chat.yml nvidia
  assert_eq "$CODE" 1 "exit code without SFM_MODELS_DIR"
  assert_contains "$ERR" "set SFM_MODELS_DIR in the host file"
  host_file SFM_MODELS_DIR=/srv/sfm/models SFM_EMBED_NAME=n
  render vllm/embed.yml intel
  assert_eq "$CODE" 1 "exit code without SFM_EMBED_MODEL"
  assert_contains "$ERR" "set SFM_EMBED_MODEL in the host file"
}

test_vllm_embed_runs_as_pooling_model() {
  reference_host
  render vllm/embed.yml nvidia
  assert_contains "$(q .services.nvidia.command)" '"--runner","pooling","--convert","embed"'
  assert_eq "$(q .name)" '"sfm-embed"'
}

test_vllm_rerank_keeps_the_overrides_as_one_argument() {
  reference_host
  render vllm/rerank.yml amd
  assert_contains "$(q .services.amd.command)" '"--runner","pooling","--hf-overrides","{\"architectures\":[\"Qwen3ForSequenceClassification\"],\"classifier_from_token\":[\"no\",\"yes\"],\"is_original_qwen3_reranker\":true}","--chat-template","/etc/sfm/qwen3_reranker.jinja"'
  assert_eq "$(q .services.amd.environment.HIP_VISIBLE_DEVICES)" '"2"'
  assert_eq "$(q '.services.amd.configs[0].target')" '"/etc/sfm/qwen3_reranker.jinja"'
  # The injected template must be byte-identical to vLLM's qwen3_reranker.jinja.
  assert_eq "$(printf '%s' "$OUT" | jq -j .configs.qwen3_reranker.content | sha256)" \
    e1ee98e69aab7b2da366edf1c50efcef37e34b4a0c50fb816336213e68d9047a
}

test_optional_flags_appear_only_when_set() {
  reference_host
  render vllm/rerank.yml nvidia
  assert_not_contains "$(q .services.nvidia.command)" '--quantization'
  echo SFM_RERANK_QUANTIZATION=fp8 >>"$TMP/host.env"
  echo 'SFM_RERANK_EXTRA_ARGS=--enforce-eager --max-num-seqs 8' >>"$TMP/host.env"
  render vllm/rerank.yml nvidia
  assert_contains "$(q .services.nvidia.command)" '"--quantization","fp8","--enforce-eager","--max-num-seqs","8"'
  host_file SFM_MODELS_DIR=/srv/sfm/models SFM_RERANK_MODEL=m SFM_RERANK_NAME=n
  render vllm/rerank.yml nvidia
  assert_not_contains "$(q .services.nvidia.command)" '--hf-overrides' "no overrides unless the host file sets them"
}

test_every_recipe_renders_for_every_variant() {
  run bash "$KIT/scripts/validate-recipes.sh"
  assert_eq "$CODE" 0 "validate-recipes exit code: $OUT"
  assert_eq "$(printf '%s\n' "$OUT" | tail -n 1)" "RECIPES OK"
  assert_eq "$(printf '%s\n' "$OUT" | grep -c '^ok   vllm/.* synthetic$')" 12 "4 vLLM recipes x 3 variants"
  assert_contains "$OUT" "ok   vllm/chat.yml [amd] example.env"
  assert_contains "$OUT" "ok   vllm/rerank.yml [amd] example.env"
}

test_validate_recipes_reports_a_broken_host_file() {
  host_file SFM_MODELS_DIR=/srv/sfm/models SFM_CHAT_RUNTIME=vllm SFM_CHAT_VARIANT=amd SFM_CHAT_NAME=n
  run bash "$KIT/scripts/validate-recipes.sh" "$TMP/host.env"
  assert_eq "$CODE" 1 "exit code"
  assert_contains "$OUT" "FAIL vllm/chat.yml [amd] host.env"
  assert_contains "$OUT" "SFM_CHAT_MODEL"
}

run_tests "$@"
```

- [ ] **Step 2: Run test to verify it fails**

Run: `chmod +x infra/models/tests/compose.test.sh && bash infra/models/tests/compose.test.sh`
Expected: código 1; a primeira linha é `  FAIL [test_compose_requires_model_and_models_dir]: text is missing: 'set SFM_MODELS_DIR in the host file' not in: open <repo>/infra/models/vllm/chat.yml: no such file or directory` (o caminho absoluto do seu clone no lugar de `<repo>`).

- [ ] **Step 3: Acrescentar `runtime_variants` ao fim de `infra/models/scripts/lib.sh`**

```bash
# runtime_variants RUNTIME: the variants (Compose profiles) that a runtime's recipes offer.
runtime_variants() {
  case "$1" in
    vllm) echo "nvidia amd intel" ;;
    llamacpp) echo "cuda rocm vulkan" ;;
    whisper) echo "cpu cuda vulkan" ;;
    *) return 1 ;;
  esac
}
```

- [ ] **Step 4: Criar `infra/models/vllm/chat.yml`**

Conteúdo exato. As três variantes compartilham a âncora `x-vllm`; a de Intel troca o `entrypoint` pelo da própria imagem (que já é `vllm serve`), pede `privileged` e monta `/dev/dri/by-path`, como a documentação do vLLM para XPU. O healthcheck usa `python3`, que toda imagem vLLM tem.

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# chat and vision on vLLM. Pick the GPU vendor with --profile nvidia, amd or intel.
# Every value comes from the host file (hosts/<alias>.env); see hosts/example.env.
name: sfm-chat

x-vllm: &vllm
  container_name: sfm-chat
  restart: unless-stopped
  ipc: host
  ports:
    - "${SFM_BIND:-0.0.0.0}:${SFM_CHAT_PORT:-8000}:8000"
  volumes:
    - "${SFM_MODELS_DIR:?set SFM_MODELS_DIR in the host file}:/models:ro"
    - cache:/root/.cache
  healthcheck:
    test: ["CMD", "python3", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8000/health', timeout=5)"]
    interval: 30s
    timeout: 10s
    retries: 3
    start_period: 30m
  command: >-
    /models/${SFM_CHAT_MODEL:?set SFM_CHAT_MODEL in the host file}
    --served-model-name ${SFM_CHAT_NAME:?set SFM_CHAT_NAME in the host file}
    --host 0.0.0.0 --port 8000
    --tensor-parallel-size ${SFM_CHAT_TP:-1}
    --gpu-memory-utilization ${SFM_CHAT_GPU_MEMORY:-0.90}
    --max-model-len ${SFM_CHAT_CTX:-32768}
    --reasoning-parser qwen3
    --limit-mm-per-prompt '{"image": ${SFM_CHAT_MAX_IMAGES:-8}, "video": 0}'
    --mm-encoder-tp-mode data
    ${SFM_CHAT_QUANTIZATION:+--quantization ${SFM_CHAT_QUANTIZATION}}
    ${SFM_CHAT_EXTRA_ARGS:-}

x-env: &env
  HF_HUB_OFFLINE: "1"
  VLLM_NO_USAGE_STATS: "1"
  DO_NOT_TRACK: "1"

services:
  nvidia:
    <<: *vllm
    profiles: [nvidia]
    image: ${SFM_VLLM_IMAGE_NVIDIA:-vllm/vllm-openai:v0.34.0}
    entrypoint: ["vllm", "serve"]
    gpus: all
    environment:
      <<: *env
      CUDA_VISIBLE_DEVICES: "${SFM_CHAT_GPUS:-0}"

  amd:
    <<: *vllm
    profiles: [amd]
    image: ${SFM_VLLM_IMAGE_AMD:-vllm/vllm-openai-rocm:v0.34.0}
    entrypoint: ["vllm", "serve"]
    devices: [/dev/kfd, /dev/dri]
    group_add: ["${SFM_VIDEO_GID:-video}", "${SFM_RENDER_GID:-render}"]
    cap_add: [SYS_PTRACE]
    security_opt: [seccomp=unconfined]
    environment:
      <<: *env
      HIP_VISIBLE_DEVICES: "${SFM_CHAT_GPUS:-0}"

  intel:
    <<: *vllm
    profiles: [intel]
    image: ${SFM_VLLM_IMAGE_INTEL:-vllm/vllm-openai-xpu:v0.34.0}
    privileged: true
    devices: ["/dev/dri:/dev/dri"]
    volumes:
      - "${SFM_MODELS_DIR:?set SFM_MODELS_DIR in the host file}:/models:ro"
      - cache:/root/.cache
      - /dev/dri/by-path:/dev/dri/by-path
    environment:
      <<: *env
      ZE_AFFINITY_MASK: "${SFM_CHAT_GPUS:-0}"

volumes:
  cache:
```

- [ ] **Step 5: Criar `infra/models/vllm/embed.yml` e `infra/models/vllm/asr.yml`**

Cada um é uma cópia de `chat.yml` com: o comentário da linha 4 trocado (`# embed on vLLM, as a pooling model. Pick the GPU vendor with --profile nvidia, amd or intel.` e `# asr on vLLM (/v1/audio/transcriptions). Pick the GPU vendor with --profile nvidia, amd or intel.`); `name` e `container_name` `sfm-embed` e `sfm-asr`; todo `SFM_CHAT_` trocado por `SFM_EMBED_` ou `SFM_ASR_`, com porta padrão `8001` e `8003`; e o `command` abaixo no lugar do de `chat.yml`.

`embed.yml`:

```yaml
  command: >-
    /models/${SFM_EMBED_MODEL:?set SFM_EMBED_MODEL in the host file}
    --served-model-name ${SFM_EMBED_NAME:?set SFM_EMBED_NAME in the host file}
    --host 0.0.0.0 --port 8000
    --runner pooling --convert embed
    --tensor-parallel-size ${SFM_EMBED_TP:-1}
    --gpu-memory-utilization ${SFM_EMBED_GPU_MEMORY:-0.90}
    --max-model-len ${SFM_EMBED_CTX:-32768}
    ${SFM_EMBED_QUANTIZATION:+--quantization ${SFM_EMBED_QUANTIZATION}}
    ${SFM_EMBED_EXTRA_ARGS:-}
```

`asr.yml`:

```yaml
  command: >-
    /models/${SFM_ASR_MODEL:?set SFM_ASR_MODEL in the host file}
    --served-model-name ${SFM_ASR_NAME:?set SFM_ASR_NAME in the host file}
    --host 0.0.0.0 --port 8000
    --tensor-parallel-size ${SFM_ASR_TP:-1}
    --gpu-memory-utilization ${SFM_ASR_GPU_MEMORY:-0.90}
    --max-model-len ${SFM_ASR_CTX:-8192}
    ${SFM_ASR_QUANTIZATION:+--quantization ${SFM_ASR_QUANTIZATION}}
    ${SFM_ASR_EXTRA_ARGS:-}
```

- [ ] **Step 6: Criar `infra/models/vllm/rerank.yml`**

Também uma cópia de `chat.yml` (`sfm-rerank`, `SFM_RERANK_`, porta padrão `8002`), com três diferenças. O cabeçalho ganha a origem do template:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# rerank on vLLM (/v1/rerank). Pick the GPU vendor with --profile nvidia, amd or intel.
# Every value comes from the host file (hosts/<alias>.env); see hosts/example.env.
# The original Qwen3-Reranker checkpoints need SFM_RERANK_HF_OVERRIDES and
# SFM_RERANK_CHAT_TEMPLATE; the template below is vLLM's
# examples/pooling/score/template/qwen3_reranker.jinja (Apache-2.0).
name: sfm-rerank
```

A âncora `x-vllm` ganha, depois de `volumes`, o template montado pelo Compose, e o `command` é este:

```yaml
  configs:
    - source: qwen3_reranker
      target: /etc/sfm/qwen3_reranker.jinja
  healthcheck:
    test: ["CMD", "python3", "-c", "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8000/health', timeout=5)"]
    interval: 30s
    timeout: 10s
    retries: 3
    start_period: 30m
  command: >-
    /models/${SFM_RERANK_MODEL:?set SFM_RERANK_MODEL in the host file}
    --served-model-name ${SFM_RERANK_NAME:?set SFM_RERANK_NAME in the host file}
    --host 0.0.0.0 --port 8000
    --runner pooling
    ${SFM_RERANK_HF_OVERRIDES:+--hf-overrides '${SFM_RERANK_HF_OVERRIDES}'}
    ${SFM_RERANK_CHAT_TEMPLATE:+--chat-template ${SFM_RERANK_CHAT_TEMPLATE}}
    --tensor-parallel-size ${SFM_RERANK_TP:-1}
    --gpu-memory-utilization ${SFM_RERANK_GPU_MEMORY:-0.90}
    --max-model-len ${SFM_RERANK_CTX:-8192}
    ${SFM_RERANK_QUANTIZATION:+--quantization ${SFM_RERANK_QUANTIZATION}}
    ${SFM_RERANK_EXTRA_ARGS:-}

```

E, entre os serviços e o `volumes:` do fim, entra o template (o mesmo de `examples/pooling/score/template/qwen3_reranker.jinja` no vLLM v0.34.0). O `|+` mantém a linha em branco final, sem a qual o prompt não termina em `</think>\n\n`:

```yaml
configs:
  qwen3_reranker:
    # "|+" keeps the blank line below: the prompt must end with "</think>\n\n".
    content: |+
      <|im_start|>system
      Judge whether the Document meets the requirements based on the Query and the Instruct provided. Note that the answer can only be "yes" or "no".<|im_end|>
      <|im_start|>user
      <Instruct>: {{ instruction | default(instruct | default(messages | selectattr("role", "eq", "system") | map(attribute="content") | first | default("Given a web search query, retrieve relevant passages that answer the query", true), true), true) }}
      <Query>: {{ messages | selectattr("role", "eq", "query") | map(attribute="content") | first }}
      <Document>: {{ messages | selectattr("role", "eq", "document") | map(attribute="content") | first }}<|im_end|>
      <|im_start|>assistant
      <think>

      </think>

```

- [ ] **Step 7: Criar `infra/models/hosts/example.env`**

O exemplo é o host AMD da topologia de referência (Task 9), caminho A, com endereços da faixa de documentação. Conteúdo exato:

```bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Example host file for sfm-models. Copy it to hosts/<alias>.env (git ignores those files)
# and edit. One KEY=VALUE per line, no quotes, no comment after a value.
# This example is the reference AMD host: chat on two GPUs and rerank on the third.
# docs/reference-topology.md has the file of the other host and the fallback variants.

# --- Access: sfm-models drives the host's Docker over SSH with a key, never a password ---
SFM_SSH_TARGET=sfm@192.0.2.10
# Address clients use to reach the models (defaults to the host part of SFM_SSH_TARGET).
SFM_ENDPOINT_HOST=192.0.2.10
# Absolute path on the host where sfm-models pull stores model files.
SFM_MODELS_DIR=/srv/sfm/models
# Interface the model ports are published on.
SFM_BIND=0.0.0.0
# Numeric ids of the host's video and render groups (inventory: group.video_gid, group.render_gid).
# Required by the amd, intel, rocm and vulkan variants.
SFM_VIDEO_GID=44
SFM_RENDER_GID=110

# --- chat and vision: Qwen3.8-27B, FP8 checkpoint, tensor parallel over two GPUs ---
SFM_CHAT_RUNTIME=vllm
SFM_CHAT_VARIANT=amd
SFM_CHAT_PORT=8000
SFM_CHAT_REPO=Qwen/Qwen3.8-27B-FP8
SFM_CHAT_REVISION=c3a462cc3d38cf351f3b26cbd763469eeb74ef81
SFM_CHAT_INCLUDE=
SFM_CHAT_MODEL=Qwen3.8-27B-FP8
SFM_CHAT_NAME=Qwen/Qwen3.8-27B-FP8
SFM_CHAT_GPUS=0,1
SFM_CHAT_TP=2
SFM_CHAT_GPU_MEMORY=0.90
SFM_CHAT_CTX=65536
SFM_CHAT_MAX_IMAGES=8
SFM_CHAT_QUANTIZATION=
SFM_CHAT_EXTRA_ARGS=
# Path B (llama.cpp, 6-bit GGUF plus the vision projector, split over the same two GPUs):
# SFM_CHAT_RUNTIME=llamacpp
# SFM_CHAT_VARIANT=rocm
# SFM_CHAT_REPO=unsloth/Qwen3.8-27B-GGUF
# SFM_CHAT_REVISION=4af51b3542f775b0a8e4b310bfb3f17e01c306c9
# SFM_CHAT_INCLUDE=Qwen3.8-27B-UD-Q6_K.gguf mmproj-F16.gguf
# SFM_CHAT_MODEL=Qwen3.8-27B-GGUF/Qwen3.8-27B-UD-Q6_K.gguf
# SFM_CHAT_MMPROJ=Qwen3.8-27B-GGUF/mmproj-F16.gguf
# SFM_CHAT_SPLIT=1,1

# --- embed: not on this host in the reference topology (it runs on the Intel host) ---
SFM_EMBED_RUNTIME=

# --- rerank: Qwen3-Reranker-8B in 16 bits on the third GPU ---
SFM_RERANK_RUNTIME=vllm
SFM_RERANK_VARIANT=amd
SFM_RERANK_PORT=8002
SFM_RERANK_REPO=Qwen/Qwen3-Reranker-8B
SFM_RERANK_REVISION=77d193c791ed757ca307ee72715aa132723da912
SFM_RERANK_INCLUDE=
SFM_RERANK_MODEL=Qwen3-Reranker-8B
SFM_RERANK_NAME=Qwen/Qwen3-Reranker-8B
SFM_RERANK_GPUS=2
SFM_RERANK_GPU_MEMORY=0.90
SFM_RERANK_CTX=8192
SFM_RERANK_HF_OVERRIDES={"architectures":["Qwen3ForSequenceClassification"],"classifier_from_token":["no","yes"],"is_original_qwen3_reranker":true}
SFM_RERANK_CHAT_TEMPLATE=/etc/sfm/qwen3_reranker.jinja
SFM_RERANK_EXTRA_ARGS=
# Path B (llama.cpp, 8-bit GGUF, leaves room for asr on the same GPU):
# SFM_RERANK_RUNTIME=llamacpp
# SFM_RERANK_VARIANT=rocm
# SFM_RERANK_REPO=Voodisss/Qwen3-Reranker-8B-GGUF-llama_cpp
# SFM_RERANK_REVISION=646e3a1fc04936cab940ad02e18ee6b14af46263
# SFM_RERANK_INCLUDE=Qwen3-Reranker-8B.Q8_0.gguf
# SFM_RERANK_MODEL=Qwen3-Reranker-8B-GGUF-llama_cpp/Qwen3-Reranker-8B.Q8_0.gguf

# --- asr: not on this host in path A of the reference topology ---
SFM_ASR_RUNTIME=
```

- [ ] **Step 8: Implementar `infra/models/scripts/validate-recipes.sh`**

Conforme a interface, com o cabeçalho SPDX, carregando `lib.sh` e com `need docker`. O arquivo sintético (um `mktemp` apagado por `trap`) define só o que as receitas exigem, inclusive os projetores que o llama.cpp da Task 3 pede:

```bash
SFM_MODELS_DIR=/srv/sfm/models
SFM_VIDEO_GID=44
SFM_RENDER_GID=110
SFM_CHAT_MODEL=chat-model
SFM_CHAT_MMPROJ=chat-mmproj.gguf
SFM_CHAT_NAME=chat
SFM_EMBED_MODEL=embed-model
SFM_EMBED_NAME=embed
SFM_RERANK_MODEL=rerank-model
SFM_RERANK_NAME=rerank
SFM_ASR_MODEL=asr-model
SFM_ASR_MMPROJ=asr-mmproj.gguf
SFM_ASR_NAME=asr
```

O laço percorre `vllm llamacpp whisper`, cada `<runtime>/*.yml` que existe (uma pasta que ainda não existe é pulada) e cada variante de `runtime_variants`, rotulando `synthetic`; depois, para cada arquivo de host (padrão `"$kit/hosts/example.env"`; inexistente → `die 2 "no such host file: <arquivo>"`), cada função cujo `SFM_<F>_RUNTIME` não é vazio, com a variante `SFM_<F>_VARIANT` lida por `env_get` e o nome do arquivo como rótulo. Cada renderização imprime sua linha e marca a falha sem parar o laço; no fim, código 1 se algo falhou, senão `RECIPES OK`.

- [ ] **Step 9: Run test to verify it passes**

Run: `chmod +x infra/models/scripts/validate-recipes.sh && bash infra/models/tests/run.sh && bash infra/models/scripts/validate-recipes.sh | tail -n 3`
Expected: `KIT TESTS PASS`; depois `ok   vllm/chat.yml [amd] example.env`, `ok   vllm/rerank.yml [amd] example.env` e `RECIPES OK` (antes delas, 12 linhas `ok   vllm/… synthetic`).

- [ ] **Step 10: Commit**

```bash
git add infra/models
git commit -s -m "feat(models): add vLLM recipes, example host file and recipe validation"
```

---

### Task 3: Receitas llama.cpp e whisper.cpp

**Files:**
- Create: `infra/models/llamacpp/chat.yml`, `infra/models/llamacpp/embed.yml`, `infra/models/llamacpp/rerank.yml`, `infra/models/llamacpp/asr.yml`
- Create: `infra/models/whisper/asr.yml`
- Modify: `infra/models/tests/compose.test.sh` (acrescenta testes)

**Interfaces:**
- Consumes: a forma das receitas e as variáveis da Task 2; `validate-recipes.sh` e `runtime_variants` (Task 2), que já conhecem `llamacpp` e `whisper`.
- Produces:
  - llama.cpp: perfis `cuda`, `rocm`, `vulkan`; a imagem já tem `llama-server` como entrypoint, então o `command` só leva flags; porta interna 8080; healthcheck `GET /health`. Seleção de GPU por `CUDA_VISIBLE_DEVICES`, `HIP_VISIBLE_DEVICES` ou `GGML_VK_VISIBLE_DEVICES` a partir de `SFM_F_GPUS`. Variáveis a mais: `SFM_CHAT_MMPROJ` ! e `SFM_ASR_MMPROJ` ! (projetor de visão e de áudio, caminho sob `SFM_MODELS_DIR`), `SFM_F_SPLIT` (proporção do `--tensor-split` para dividir `chat`, `embed` ou `rerank` entre GPUs; vazio = uma GPU), `SFM_LLAMACPP_IMAGE_CUDA`, `_ROCM`, `_VULKAN`. `SFM_F_CTX` vale 32768 em `chat` e 8192 nas demais; em `embed` e `rerank` ele também fixa `--batch-size` e `--ubatch-size`, porque uma entrada inteira precisa caber num lote.
  - whisper.cpp: perfis `cpu`, `cuda`, `vulkan`; `entrypoint: ["whisper-server"]` (está no `PATH` das três imagens); rota `POST /v1/audio/transcriptions` pela flag `--inference-path`; porta interna 8080; healthcheck `GET /health`. Variáveis: `SFM_ASR_MODEL` ! (arquivo `ggml-*.bin`), `SFM_ASR_LANGUAGE` (`auto`), `SFM_WHISPER_IMAGE_CPU`, `_CUDA`, `_VULKAN`. Não tem `/v1/models`.

- [ ] **Step 1: Write the failing test**

Acrescente a `infra/models/tests/compose.test.sh`, antes da última linha (`run_tests "$@"`):

```bash
test_llamacpp_chat_rocm_splits_over_two_gpus() {
  reference_host
  printf '%s\n' SFM_CHAT_MODEL=Qwen3.8-27B-GGUF/Qwen3.8-27B-UD-Q6_K.gguf \
    SFM_CHAT_MMPROJ=Qwen3.8-27B-GGUF/mmproj-F16.gguf SFM_CHAT_SPLIT=1,1 >>"$TMP/host.env"
  render llamacpp/chat.yml rocm
  assert_eq "$CODE" 0 "render exit code: $ERR"
  assert_eq "$(q .services.rocm.command)" '["--model","/models/Qwen3.8-27B-GGUF/Qwen3.8-27B-UD-Q6_K.gguf","--mmproj","/models/Qwen3.8-27B-GGUF/mmproj-F16.gguf","--alias","Qwen/Qwen3.8-27B-FP8","--ctx-size","65536","--n-gpu-layers","all","--split-mode","layer","--tensor-split","1,1","--jinja","--reasoning-format","deepseek","--no-webui"]'
  assert_eq "$(q .services.rocm.image)" '"ghcr.io/ggml-org/llama.cpp:server-rocm-b12627"'
  assert_eq "$(q .services.rocm.environment.HIP_VISIBLE_DEVICES)" '"0,1"'
  assert_eq "$(q '.services.rocm.ports[0] | [.published, .target]')" '["8000",8080]'
  render llamacpp/chat.yml vulkan
  assert_eq "$(q .services.vulkan.environment.GGML_VK_VISIBLE_DEVICES)" '"0,1"'
  assert_eq "$(q '[.services.vulkan.devices[].source]')" '["/dev/dri"]'
}

test_llamacpp_embed_and_rerank_flags() {
  reference_host
  render llamacpp/embed.yml cuda
  assert_contains "$(q .services.cuda.command)" '"--embedding","--pooling","last","--ctx-size","8192","--batch-size","8192","--ubatch-size","8192"'
  assert_eq "$(q .services.cuda.image)" '"ghcr.io/ggml-org/llama.cpp:server-cuda-b12627"'
  render llamacpp/rerank.yml rocm
  assert_contains "$(q .services.rocm.command)" '"--rerank","--pooling","rank"'
  assert_eq "$(q .services.rocm.environment.HIP_VISIBLE_DEVICES)" '"2"'
}

test_llamacpp_asr_needs_the_projector() {
  reference_host
  render llamacpp/asr.yml vulkan
  assert_eq "$CODE" 1 "exit code without SFM_ASR_MMPROJ"
  assert_contains "$ERR" "set SFM_ASR_MMPROJ in the host file"
  echo SFM_ASR_MMPROJ=Qwen3-ASR-1.7B-GGUF/mmproj-Qwen3-ASR-1.7B-Q8_0.gguf >>"$TMP/host.env"
  render llamacpp/asr.yml vulkan
  assert_contains "$(q .services.vulkan.command)" '"--mmproj","/models/Qwen3-ASR-1.7B-GGUF/mmproj-Qwen3-ASR-1.7B-Q8_0.gguf"'
}

test_whisper_serves_the_openai_transcription_path() {
  reference_host
  echo SFM_ASR_MODEL=whisper/ggml-large-v3-turbo.bin >>"$TMP/host.env"
  render whisper/asr.yml cpu
  assert_eq "$(q .services.cpu.entrypoint)" '["whisper-server"]'
  assert_eq "$(q .services.cpu.command)" '["--host","0.0.0.0","--port","8080","--model","/models/whisper/ggml-large-v3-turbo.bin","--inference-path","/v1/audio/transcriptions","--convert","--language","auto"]'
  assert_eq "$(q '.services.cpu.ports[0] | [.published, .target]')" '["8003",8080]'
  assert_eq "$(q .services.cpu.healthcheck.test)" '["CMD","curl","-fsS","-o","/dev/null","http://127.0.0.1:8080/health"]'
  render whisper/asr.yml cuda
  assert_eq "$(q .services.cuda.image)" '"ghcr.io/ggml-org/whisper.cpp:main-cuda-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec"'
}

test_llamacpp_and_whisper_recipes_render_for_every_variant() {
  run bash "$KIT/scripts/validate-recipes.sh"
  assert_eq "$CODE" 0 "validate-recipes exit code: $OUT"
  assert_eq "$(printf '%s\n' "$OUT" | grep -c '^ok   llamacpp/.* synthetic$')" 12 "4 llama.cpp recipes x 3 variants"
  assert_eq "$(printf '%s\n' "$OUT" | grep -c '^ok   whisper/asr.yml .* synthetic$')" 3 "cpu, cuda, vulkan"
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/models/tests/compose.test.sh`
Expected: código 1; falham os cinco testes novos, o primeiro com `  FAIL [test_llamacpp_and_whisper_recipes_render_for_every_variant]: 4 llama.cpp recipes x 3 variants: got '0', want '12'`; os da Task 2 continuam passando.

- [ ] **Step 3: Criar `infra/models/llamacpp/chat.yml`**

Conteúdo exato. `--reasoning-format deepseek` separa o raciocínio do Qwen em `reasoning_content`, para que `content` traga só a resposta; `--n-gpu-layers all` põe o modelo inteiro na GPU.

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# chat and vision on llama.cpp (GGUF plus vision projector). Pick the GPU backend with
# --profile cuda, rocm or vulkan. Every value comes from the host file (hosts/<alias>.env).
name: sfm-chat

x-llamacpp: &llamacpp
  container_name: sfm-chat
  restart: unless-stopped
  ports:
    - "${SFM_BIND:-0.0.0.0}:${SFM_CHAT_PORT:-8000}:8080"
  volumes:
    - "${SFM_MODELS_DIR:?set SFM_MODELS_DIR in the host file}:/models:ro"
  healthcheck:
    test: ["CMD", "curl", "-fsS", "-o", "/dev/null", "http://127.0.0.1:8080/health"]
    interval: 30s
    timeout: 10s
    retries: 3
    start_period: 30m
  command: >-
    --model /models/${SFM_CHAT_MODEL:?set SFM_CHAT_MODEL in the host file}
    --mmproj /models/${SFM_CHAT_MMPROJ:?set SFM_CHAT_MMPROJ in the host file}
    --alias ${SFM_CHAT_NAME:?set SFM_CHAT_NAME in the host file}
    --ctx-size ${SFM_CHAT_CTX:-32768}
    --n-gpu-layers all
    ${SFM_CHAT_SPLIT:+--split-mode layer --tensor-split ${SFM_CHAT_SPLIT}}
    --jinja
    --reasoning-format deepseek
    --no-webui
    ${SFM_CHAT_EXTRA_ARGS:-}

services:
  cuda:
    <<: *llamacpp
    profiles: [cuda]
    image: ${SFM_LLAMACPP_IMAGE_CUDA:-ghcr.io/ggml-org/llama.cpp:server-cuda-b12627}
    gpus: all
    environment:
      CUDA_VISIBLE_DEVICES: "${SFM_CHAT_GPUS:-0}"

  rocm:
    <<: *llamacpp
    profiles: [rocm]
    image: ${SFM_LLAMACPP_IMAGE_ROCM:-ghcr.io/ggml-org/llama.cpp:server-rocm-b12627}
    devices: [/dev/kfd, /dev/dri]
    group_add: ["${SFM_VIDEO_GID:-video}", "${SFM_RENDER_GID:-render}"]
    security_opt: [seccomp=unconfined]
    environment:
      HIP_VISIBLE_DEVICES: "${SFM_CHAT_GPUS:-0}"

  vulkan:
    <<: *llamacpp
    profiles: [vulkan]
    image: ${SFM_LLAMACPP_IMAGE_VULKAN:-ghcr.io/ggml-org/llama.cpp:server-vulkan-b12627}
    devices: [/dev/dri]
    group_add: ["${SFM_VIDEO_GID:-video}", "${SFM_RENDER_GID:-render}"]
    environment:
      GGML_VK_VISIBLE_DEVICES: "${SFM_CHAT_GPUS:-0}"
```

- [ ] **Step 4: Criar `embed.yml`, `rerank.yml` e `asr.yml` em `infra/models/llamacpp/`**

Cada um é uma cópia de `llamacpp/chat.yml` com o nome da função no lugar de `chat` (`name`, `container_name`, `SFM_EMBED_`/`SFM_RERANK_`/`SFM_ASR_` e porta padrão 8001, 8002 e 8003). O começo do arquivo e o `command` de cada um:

`embed.yml` (`--pooling last` é o pooling do Qwen3-Embedding):

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# embed on llama.cpp (/v1/embeddings, last-token pooling). Pick the GPU backend with
# --profile cuda, rocm or vulkan. Every value comes from the host file (hosts/<alias>.env).
# The whole input of one embedding must fit one batch, so batch sizes follow the context.
name: sfm-embed
...
  command: >-
    --model /models/${SFM_EMBED_MODEL:?set SFM_EMBED_MODEL in the host file}
    --alias ${SFM_EMBED_NAME:?set SFM_EMBED_NAME in the host file}
    --embedding --pooling last
    --ctx-size ${SFM_EMBED_CTX:-8192}
    --batch-size ${SFM_EMBED_CTX:-8192}
    --ubatch-size ${SFM_EMBED_CTX:-8192}
    --n-gpu-layers all
    ${SFM_EMBED_SPLIT:+--split-mode layer --tensor-split ${SFM_EMBED_SPLIT}}
    --no-webui
    ${SFM_EMBED_EXTRA_ARGS:-}
```

`rerank.yml` (`--rerank --pooling rank` liga `/v1/rerank`; o GGUF precisa ter a cabeça de classificação):

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# rerank on llama.cpp (/v1/rerank). The GGUF must have been converted with the reranking
# head. Pick the GPU backend with --profile cuda, rocm or vulkan. Every value comes from the
# host file (hosts/<alias>.env). A query and one document must fit one batch.
name: sfm-rerank
...
  command: >-
    --model /models/${SFM_RERANK_MODEL:?set SFM_RERANK_MODEL in the host file}
    --alias ${SFM_RERANK_NAME:?set SFM_RERANK_NAME in the host file}
    --rerank --pooling rank
    --ctx-size ${SFM_RERANK_CTX:-8192}
    --batch-size ${SFM_RERANK_CTX:-8192}
    --ubatch-size ${SFM_RERANK_CTX:-8192}
    --n-gpu-layers all
    ${SFM_RERANK_SPLIT:+--split-mode layer --tensor-split ${SFM_RERANK_SPLIT}}
    --no-webui
    ${SFM_RERANK_EXTRA_ARGS:-}
```

`asr.yml` (o projetor de áudio é o que habilita `/v1/audio/transcriptions` no `llama-server`):

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# asr on llama.cpp: an audio model (GGUF plus audio projector) behind
# /v1/audio/transcriptions. Pick the GPU backend with --profile cuda, rocm or vulkan.
# Every value comes from the host file (hosts/<alias>.env).
name: sfm-asr
...
  command: >-
    --model /models/${SFM_ASR_MODEL:?set SFM_ASR_MODEL in the host file}
    --mmproj /models/${SFM_ASR_MMPROJ:?set SFM_ASR_MMPROJ in the host file}
    --alias ${SFM_ASR_NAME:?set SFM_ASR_NAME in the host file}
    --ctx-size ${SFM_ASR_CTX:-8192}
    --n-gpu-layers all
    --no-webui
    ${SFM_ASR_EXTRA_ARGS:-}
```

- [ ] **Step 5: Criar `infra/models/whisper/asr.yml`**

Conteúdo exato. As imagens `main` e `main-cuda` têm `bash -c` como entrypoint e a `main-vulkan` não tem nenhum; por isso a receita fixa `whisper-server`. `--convert` deixa o servidor converter com o `ffmpeg` da imagem qualquer áudio que chegue.

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# asr on whisper.cpp's server, answering the OpenAI route /v1/audio/transcriptions. For
# stacks whose runtime does not transcribe (LM Studio, or Ollama without a model that takes
# audio); SFM connects to it with the whispercpp preset. Pick --profile cpu, cuda or vulkan.
# Every value comes from the host file (hosts/<alias>.env).
name: sfm-asr

x-whisper: &whisper
  container_name: sfm-asr
  restart: unless-stopped
  entrypoint: ["whisper-server"]
  ports:
    - "${SFM_BIND:-0.0.0.0}:${SFM_ASR_PORT:-8003}:8080"
  volumes:
    - "${SFM_MODELS_DIR:?set SFM_MODELS_DIR in the host file}:/models:ro"
  healthcheck:
    test: ["CMD", "curl", "-fsS", "-o", "/dev/null", "http://127.0.0.1:8080/health"]
    interval: 30s
    timeout: 10s
    retries: 3
    start_period: 5m
  command: >-
    --host 0.0.0.0 --port 8080
    --model /models/${SFM_ASR_MODEL:?set SFM_ASR_MODEL in the host file}
    --inference-path /v1/audio/transcriptions
    --convert
    --language ${SFM_ASR_LANGUAGE:-auto}
    ${SFM_ASR_EXTRA_ARGS:-}

services:
  cpu:
    <<: *whisper
    profiles: [cpu]
    image: ${SFM_WHISPER_IMAGE_CPU:-ghcr.io/ggml-org/whisper.cpp:main-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec}

  cuda:
    <<: *whisper
    profiles: [cuda]
    image: ${SFM_WHISPER_IMAGE_CUDA:-ghcr.io/ggml-org/whisper.cpp:main-cuda-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec}
    gpus: all
    environment:
      CUDA_VISIBLE_DEVICES: "${SFM_ASR_GPUS:-0}"

  vulkan:
    <<: *whisper
    profiles: [vulkan]
    image: ${SFM_WHISPER_IMAGE_VULKAN:-ghcr.io/ggml-org/whisper.cpp:main-vulkan-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec}
    devices: [/dev/dri]
    group_add: ["${SFM_VIDEO_GID:-video}", "${SFM_RENDER_GID:-render}"]
    environment:
      GGML_VK_VISIBLE_DEVICES: "${SFM_ASR_GPUS:-0}"
```

- [ ] **Step 6: Run test to verify it passes**

Run: `bash infra/models/tests/run.sh && bash infra/models/scripts/validate-recipes.sh | grep -c '^ok .* synthetic$'`
Expected: `KIT TESTS PASS` e `27` (4 receitas vLLM × 3 variantes, 4 llama.cpp × 3 e 1 whisper.cpp × 3).

- [ ] **Step 7: Commit**

```bash
git add infra/models
git commit -s -m "feat(models): add llama.cpp and whisper.cpp recipes"
```

---

### Task 4: `sfm-models` — `up`, `down`, `status` e `logs` de uma função num host

**Files:**
- Create: `infra/models/sfm-models`
- Modify: `infra/models/scripts/lib.sh` (acrescenta `default_port` e `remote_docker`), `infra/models/tests/helpers.sh` (acrescenta `fake_host`, `listen` e `docker_stub`)
- Test: `infra/models/tests/sfm-models.test.sh`

**Interfaces:**
- Consumes: `SFM_SSH_OPTS`, `die`, `need`, `env_get`, `ssh_check` (Task 1) e `runtime_variants` (Task 2) de `lib.sh`; a saída `port.P`, `port.P.owner` e `port.P.project` de `host-probe.sh` (Task 1); as receitas das Tasks 2 e 3.
- Produces:
  ```bash
  default_port FUNCTION        # chat 8000, embed 8001, rerank 8002, asr 8003; returns 1 otherwise
  remote_docker TARGET ARGS... # runs `docker ARGS` with DOCKER_HOST=ssh://TARGET and DOCKER_CONTEXT unset; returns docker's code.
                               # An ssh wrapper first on PATH adds "${SFM_SSH_OPTS[@]}" to the ssh calls Docker makes itself.
  ```
  - `infra/models/sfm-models <up|down|status|logs|pull> <chat|embed|rerank|asr> <host> [--tail N] [--follow] [--dry-run]`, com `<host>` o apelido de `${SFM_HOSTS_DIR:-infra/models/hosts}/<host>.env` (só letras, dígitos, `-` e `_`). Projeto Compose `sfm-<função>`. Mensagens e códigos, exatos:

    | Situação | Código | stderr |
    |---|---|---|
    | argumentos inválidos | 2 | o uso, começando por `usage: sfm-models <up\|down\|status\|logs\|pull> <chat\|embed\|rerank\|asr> <host> [options]` |
    | arquivo do host ausente | 2 | `sfm: no host file <caminho> (start from hosts/example.env)` |
    | variável obrigatória vazia | 2 | `sfm: <arquivo>: <VARIÁVEL> is not set` |
    | função fora do host | 2 | `sfm: <arquivo> does not assign <função> to this host (SFM_<F>_RUNTIME is empty)` |
    | GID não numérico (variantes `amd`, `intel`, `rocm`, `vulkan`) | 2 | `sfm: <arquivo>: <SFM_VIDEO_GID ou SFM_RENDER_GID> must be the numeric group id from the inventory` |
    | sem acesso por chave | 4 | as três linhas de `ssh_check` |
    | porta ocupada por outro projeto ou processo | 3 | `sfm: port <P> on <host> is already in use: <dono>.` e `sfm: sfm-models never stops what it did not start. Choose a free port with SFM_<F>_PORT in <arquivo>.` |

  - `up`: valida tudo (sem nenhum comando remoto) → `ssh_check` → roda `host-probe.sh MODELS_DIR PORT` no host por `ssh … sh -s` → `docker compose -p sfm-<f> -f <receita> --env-file <arquivo do host> --profile <variante> up -d --remove-orphans` → imprime `sfm: sfm-<f> is starting on <host>: http://<SFM_ENDPOINT_HOST>:<porta>/v1 (model <SFM_F_NAME>)` e `sfm: watch it with: sfm-models logs <f> <host> --follow`. A porta é livre, ou é do próprio projeto `sfm-<f>` (um `up` repetido).
  - `down`: `docker compose -p sfm-<f> down` (mantém modelos e caches) → `sfm: sfm-<f> stopped on <host>`. `logs`: `docker compose -p sfm-<f> logs --tail N [--follow]` (N padrão 200). `status`: `docker compose -p sfm-<f> ps --all --format '{{.Name}}  {{.Status}}'` e depois o endpoint: `GET <url>/v1/models` → `sfm: <url>/v1 answers; models: <ids>`; no whisper.cpp, `GET <url>/health` → `sfm: <url>/health answers (whisper.cpp server; it has no /v1/models)`; endpoint mudo → código 1 e `sfm: <url>/v1 does not answer yet`.
  - `pull` aceita os argumentos desde já e é implementado na Task 5.
  - `tests/helpers.sh` ganha `fake_host` (um host Linux vazio para o probe e um `ssh` falso que roda o comando remoto aqui), `listen PORT` e `docker_stub` (registra `DOCKER_HOST`, responde `docker ps` com `$TMP/docker_ps` e `docker compose … ps` com `$TMP/compose_ps`, e chama o `ssh` como o Docker 29.5.2 chama).

- [ ] **Step 1: Write the failing test**

Acrescente ao fim de `infra/models/tests/helpers.sh`:

```bash
# fake_host: an empty Linux root for host-probe.sh at $TMP/root (no GPU, nothing listening) and an
# ssh stub that accepts key access and runs the remote command on this machine, as the real host
# would. Docker's own ssh call ("docker system dial-stdio") succeeds and does nothing.
fake_host() {
  mkdir -p "$TMP/root/proc/net" "$TMP/root/etc" "$TMP/root/sys/class/drm" "$TMP/root/dev/dri"
  printf 'PRETTY_NAME="Ubuntu 24.04.3 LTS"\n' >"$TMP/root/etc/os-release"
  printf '  sl  local_address rem_address   st\n' >"$TMP/root/proc/net/tcp"
  : >"$TMP/root/proc/net/tcp6"
  stub ssh '
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o | -l | -p) shift 2 ;;
    --) shift; break ;;
    -*) shift ;;
    *) break ;;
  esac
done
shift
case "$*" in true | "docker system dial-stdio") exit 0 ;; esac
SFM_PROBE_ROOT="$TMP/root" exec "$@"'
}

# listen PORT: the fake host gets a TCP listener on PORT.
listen() {
  printf '   0: 00000000:%04X 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1\n' "$1" >>"$TMP/root/proc/net/tcp"
}

# docker_stub: records DOCKER_HOST of every call in $TMP/docker_host.log, answers `docker ps` with
# $TMP/docker_ps and `docker compose ... ps` with $TMP/compose_ps. With an ssh:// DOCKER_HOST it
# first calls ssh the way Docker 29.5.2 does:
#   ssh -l USER -o ConnectTimeout=30 -T -- HOST docker system dial-stdio
docker_stub() {
  stub docker '
printf "%s\n" "${DOCKER_HOST:-}" >>"$TMP/docker_host.log"
case "$1" in
  version) echo 29.0.0 ;;
  ps) cat "$TMP/docker_ps" 2>/dev/null || true ;;
  compose)
    if [ -n "${DOCKER_HOST:-}" ]; then
      h="${DOCKER_HOST#ssh://}"
      ssh -l "${h%%@*}" -o ConnectTimeout=30 -T -- "${h#*@}" docker system dial-stdio || exit 1
    fi
    case " $* " in *" ps "*) cat "$TMP/compose_ps" 2>/dev/null || true ;; esac
    ;;
esac'
}
```

`infra/models/tests/sfm-models.test.sh` (a Task 5 acrescenta os testes de `pull`):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

sfm="$KIT/sfm-models"
export SFM_HOSTS_DIR="$TMP/hosts"

# A host that runs chat on vLLM with AMD GPUs; embed is not assigned to it.
amd_host() {
  mkdir -p "$SFM_HOSTS_DIR"
  cat >"$SFM_HOSTS_DIR/ai-host-a.env" <<'EOF'
SFM_SSH_TARGET=tester@gpu.example
SFM_ENDPOINT_HOST=192.0.2.10
SFM_MODELS_DIR=/srv/sfm/models
SFM_VIDEO_GID=44
SFM_RENDER_GID=110
SFM_CHAT_RUNTIME=vllm
SFM_CHAT_VARIANT=amd
SFM_CHAT_PORT=8000
SFM_CHAT_REPO=Qwen/Qwen3.8-27B-FP8
SFM_CHAT_MODEL=Qwen3.8-27B-FP8
SFM_CHAT_NAME=Qwen/Qwen3.8-27B-FP8
SFM_EMBED_RUNTIME=
EOF
  fake_host
  docker_stub
}
compose_calls() { calls docker | grep "	compose	-p	" || true; }

test_up_starts_the_function_on_the_host() {
  amd_host
  run bash "$sfm" up chat ai-host-a
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(compose_calls)" "$(printf 'docker\tcompose\t-p\tsfm-chat\t-f\t%s/vllm/chat.yml\t--env-file\t%s/ai-host-a.env\t--profile\tamd\tup\t-d\t--remove-orphans' "$KIT" "$SFM_HOSTS_DIR")"
  assert_eq "$(sort -u "$TMP/docker_host.log" | grep ssh)" "ssh://tester@gpu.example"
  assert_contains "$OUT" "sfm-chat is starting on ai-host-a: http://192.0.2.10:8000/v1 (model Qwen/Qwen3.8-27B-FP8)"
  assert_contains "$(calls ssh | sed -n 2p)" "$(printf 'tester@gpu.example\tsh\t-s\t--\t/srv/sfm/models\t8000')"
}

test_up_refuses_port_in_use() {
  amd_host
  listen 8000
  printf 'inference-fixture|example/inference:1|0.0.0.0:8000->8000/tcp|bridge|\n' >"$TMP/docker_ps"
  run bash "$sfm" up chat ai-host-a
  assert_eq "$CODE" 3 "exit code"
  assert_contains "$ERR" "port 8000 on ai-host-a is already in use: container inference-fixture (example/inference:1)"
  assert_contains "$ERR" "Choose a free port with SFM_CHAT_PORT in $SFM_HOSTS_DIR/ai-host-a.env"
  assert_eq "$(compose_calls)" "" "nothing may be started"
}

test_up_refuses_port_held_by_a_process() {
  amd_host
  listen 8000
  run bash "$sfm" up chat ai-host-a
  assert_eq "$CODE" 3 "exit code"
  assert_contains "$ERR" "unknown; not a container that publishes it"
  assert_eq "$(compose_calls)" ""
}

test_up_allows_port_held_by_own_project() {
  amd_host
  listen 8000
  printf 'sfm-chat|vllm/vllm-openai-rocm:v0.34.0|0.0.0.0:8000->8000/tcp|sfm-chat_default|sfm-chat\n' >"$TMP/docker_ps"
  run bash "$sfm" up chat ai-host-a
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_contains "$(compose_calls)" "up	-d	--remove-orphans"
}

test_up_stops_without_key_access() {
  amd_host
  stub ssh 'echo "tester@gpu.example: Permission denied (publickey)." >&2; exit 255'
  run bash "$sfm" up chat ai-host-a
  assert_eq "$CODE" 4 "exit code"
  assert_contains "$ERR" "this kit never uses passwords"
  assert_eq "$(calls docker)" "" "no docker call without key access"
}

test_every_ssh_call_is_batch_mode() {
  amd_host
  run bash "$sfm" up chat ai-host-a
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(calls ssh | wc -l | tr -d ' ')" 3 "access check, port check and docker's own connection"
  assert_contains "$(calls ssh | sed -n 3p)" "$(printf 'docker\tsystem\tdial-stdio')"
  assert_every_line "$(calls ssh)" "BatchMode=yes"
  assert_every_line "$(calls ssh)" "PasswordAuthentication=no"
}

test_up_names_missing_variable() {
  amd_host
  grep -v '^SFM_CHAT_MODEL=' "$SFM_HOSTS_DIR/ai-host-a.env" >"$TMP/h" && mv "$TMP/h" "$SFM_HOSTS_DIR/ai-host-a.env"
  run bash "$sfm" up chat ai-host-a
  assert_eq "$CODE" 2 "exit code"
  assert_eq "$ERR" "sfm: $SFM_HOSTS_DIR/ai-host-a.env: SFM_CHAT_MODEL is not set"
  assert_eq "$(calls ssh)" "" "no remote call for a broken host file"
}

test_unassigned_function_is_refused() {
  amd_host
  run bash "$sfm" up embed ai-host-a
  assert_eq "$CODE" 2 "exit code"
  assert_contains "$ERR" "does not assign embed to this host (SFM_EMBED_RUNTIME is empty)"
  assert_eq "$(calls ssh)" ""
}

test_gpu_groups_must_be_numeric() {
  amd_host
  sed 's/^SFM_RENDER_GID=110$/SFM_RENDER_GID=render/' "$SFM_HOSTS_DIR/ai-host-a.env" >"$TMP/h" && mv "$TMP/h" "$SFM_HOSTS_DIR/ai-host-a.env"
  run bash "$sfm" up chat ai-host-a
  assert_eq "$CODE" 2 "exit code"
  assert_contains "$ERR" "SFM_RENDER_GID must be the numeric group id from the inventory"
}

test_rejects_bad_arguments() {
  amd_host
  run bash "$sfm" up chats ai-host-a
  assert_eq "$CODE" 2 "unknown function"
  run bash "$sfm" up chat ../ai-host-a
  assert_eq "$CODE" 2 "alias with a path"
  run bash "$sfm" restart chat ai-host-a
  assert_eq "$CODE" 2 "unknown command"
  assert_contains "$ERR" "usage: sfm-models"
  run bash "$sfm" up chat gpu-nowhere
  assert_eq "$CODE" 2 "missing host file"
  assert_eq "$(calls ssh)" ""
}

test_down_stops_only_the_function_project() {
  amd_host
  run bash "$sfm" down chat ai-host-a
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(compose_calls)" "$(printf 'docker\tcompose\t-p\tsfm-chat\tdown')"
}

test_logs_passes_tail_and_follow() {
  amd_host
  run bash "$sfm" logs chat ai-host-a --tail 50 --follow
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(compose_calls)" "$(printf 'docker\tcompose\t-p\tsfm-chat\tlogs\t--tail\t50\t--follow')"
}

test_status_reports_container_and_endpoint() {
  amd_host
  printf 'sfm-chat  Up 3 minutes (healthy)\n' >"$TMP/compose_ps"
  stub curl 'echo "{\"data\":[{\"id\":\"Qwen/Qwen3.8-27B-FP8\"}]}"'
  run bash "$sfm" status chat ai-host-a
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_contains "$OUT" "sfm-chat  Up 3 minutes (healthy)"
  assert_contains "$OUT" "http://192.0.2.10:8000/v1 answers; models: Qwen/Qwen3.8-27B-FP8"
  assert_contains "$(calls curl)" "http://192.0.2.10:8000/v1/models"
}

test_status_of_a_whisper_server_uses_its_health_route() {
  amd_host
  printf '%s\n' SFM_ASR_RUNTIME=whisper SFM_ASR_VARIANT=vulkan SFM_ASR_PORT=8013 >>"$SFM_HOSTS_DIR/ai-host-a.env"
  stub curl 'echo "{\"status\":\"ok\"}"'
  run bash "$sfm" status asr ai-host-a
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(calls curl | awk -F'\t' '{ print $NF }')" "http://192.0.2.10:8013/health"
  assert_contains "$OUT" "sfm: http://192.0.2.10:8013/health answers (whisper.cpp server; it has no /v1/models)"
}

test_status_fails_when_endpoint_is_silent() {
  amd_host
  stub curl 'exit 7'
  run bash "$sfm" status chat ai-host-a
  assert_eq "$CODE" 1 "exit code"
  assert_contains "$ERR" "http://192.0.2.10:8000/v1 does not answer yet"
}

run_tests "$@"
```

- [ ] **Step 2: Run test to verify it fails**

Run: `chmod +x infra/models/tests/sfm-models.test.sh && bash infra/models/tests/sfm-models.test.sh`
Expected: código 1; a primeira linha é `  FAIL [test_down_stops_only_the_function_project]: exit code: bash: <repo>/infra/models/sfm-models: No such file or directory: got '127', want '0'`.

- [ ] **Step 3: Acrescentar `default_port` e `remote_docker` ao fim de `infra/models/scripts/lib.sh`**

O invólucro é a única forma de pôr `BatchMode=yes` nas conexões que o próprio Docker abre por `DOCKER_HOST=ssh://`; ver "Fatos verificados".

```bash
# default_port FUNCTION: the kit's standard port (contract §5).
default_port() {
  case "$1" in
    chat) echo 8000 ;;
    embed) echo 8001 ;;
    rerank) echo 8002 ;;
    asr) echo 8003 ;;
    *) return 1 ;;
  esac
}

# remote_docker TARGET ARGS...: runs `docker ARGS` against TARGET's Docker over SSH and returns
# docker's exit code. Docker starts ssh by itself; a wrapper first on PATH adds SFM_SSH_OPTS to
# those calls too, so they can never fall back to a password prompt.
remote_docker() {
  local target="$1" real wrap rc=0
  shift
  real="$(command -v ssh)" || die 2 "missing required program: ssh"
  wrap="$(mktemp -d)"
  {
    printf '#!/bin/sh\nexec "%s"' "$real"
    printf ' %s' "${SFM_SSH_OPTS[@]}"
    printf ' "$@"\n'
  } >"$wrap/ssh"
  chmod +x "$wrap/ssh"
  env -u DOCKER_CONTEXT PATH="$wrap:$PATH" DOCKER_HOST="ssh://$target" docker "$@" || rc=$?
  rm -f "$wrap/ssh"
  rmdir "$wrap"
  return "$rc"
}
```

- [ ] **Step 4: Implementar `infra/models/sfm-models`**

Script Bash com o cabeçalho SPDX, `set -euo pipefail`, `kit` = a pasta do próprio script, carregando `scripts/lib.sh`. Nesta ordem:

1. Argumentos: menos de três, ou comando desconhecido → o uso abaixo (exato, em stderr, código 2); função desconhecida → `die 2 "unknown function: <f> (chat, embed, rerank or asr)"`; apelido fora de `[A-Za-z0-9_-]` → `die 2 "a host alias uses only letters, digits, - and _: <apelido>"`; opções `--tail N` (só dígitos, padrão 200), `--follow` e `--dry-run`, qualquer outra → uso.
2. Arquivo do host (`die 2` se não existe), `FN` = a função em maiúsculas, `project=sfm-<f>`, `get KEY` = `env_get` no arquivo, `require KEY` = o valor em `REPLY` ou `die 2 "<arquivo>: KEY is not set"`. Logo em seguida `require SFM_SSH_TARGET`; `runtime` = `SFM_<F>_RUNTIME`; `port` = `SFM_<F>_PORT` ou `default_port`; `endpoint_host` = `SFM_ENDPOINT_HOST` ou o alvo sem `usuário@`.
3. As funções abaixo, exatas.
4. Um `case` pelo comando, como na interface: `up` é `assigned`, `ssh_check`, `port_check`, `compose_file up -d --remove-orphans` e as duas linhas; `down`, `logs` e `status` fazem `ssh_check` e usam `compose_project` (sem arquivo: o Compose acha o projeto pelos rótulos); `status` faz `need curl jq`, mostra o `ps` e só então consulta o endpoint com `curl -fsS --max-time 5` (`/v1/models`, ou `/health` quando `SFM_<F>_RUNTIME=whisper`; função fora do host → `die 1`). O ramo `pull` chega na Task 5, antes do último `esac`.

Tudo que se confere no arquivo do host vem antes de qualquer chamada remota (`test_up_names_missing_variable` exige zero chamadas de `ssh`), e a porta é conferida pelo mesmo `host-probe.sh` da Task 1, cuja linha `port.P.project` distingue o próprio projeto.

```bash
usage() {
  cat >&2 <<'EOF'
usage: sfm-models <up|down|status|logs|pull> <chat|embed|rerank|asr> <host> [options]
  up      start the function on the host (refuses a port that something else holds)
  down    stop it (keeps model files and caches)
  status  show its container and whether its endpoint answers
  logs    print its logs: [--tail N] [--follow]
  pull    download its image and model files to the host: [--dry-run]
<host> is the alias of infra/models/hosts/<host>.env.
EOF
  exit 2
}
```

```bash
# assigned: checks everything up and pull need, and sets recipe, variant and models_dir.
assigned() {
  local k
  [ -n "$runtime" ] || die 2 "$host_file does not assign $fn to this host (SFM_${FN}_RUNTIME is empty)"
  case "$runtime" in vllm | llamacpp | whisper) ;; *) die 2 "$host_file: SFM_${FN}_RUNTIME must be vllm, llamacpp or whisper" ;; esac
  require "SFM_${FN}_VARIANT"
  variant="$REPLY"
  case " $(runtime_variants "$runtime") " in
    *" $variant "*) ;;
    *) die 2 "$host_file: SFM_${FN}_VARIANT=$variant is not a variant of runtime '$runtime'" ;;
  esac
  recipe="$kit/$runtime/$fn.yml"
  [ -f "$recipe" ] || die 2 "the kit has no $runtime recipe for $fn"
  require SFM_MODELS_DIR
  models_dir="$REPLY"
  case "$models_dir" in /*) ;; *) die 2 "$host_file: SFM_MODELS_DIR must be an absolute path" ;; esac
  case "$models_dir" in *[!A-Za-z0-9_./-]*) die 2 "$host_file: SFM_MODELS_DIR has characters outside A-Z a-z 0-9 _ . / -" ;; esac
  require "SFM_${FN}_MODEL"
  require "SFM_${FN}_NAME"
  case "$runtime/$fn" in llamacpp/chat | llamacpp/asr) require "SFM_${FN}_MMPROJ" ;; esac
  case "$variant" in
    amd | intel | rocm | vulkan)
      for k in SFM_VIDEO_GID SFM_RENDER_GID; do
        require "$k"
        case "$REPLY" in *[!0-9]*) die 2 "$host_file: $k must be the numeric group id from the inventory" ;; esac
      done
      ;;
  esac
  case "$port" in "" | *[!0-9]*) die 2 "$host_file: SFM_${FN}_PORT must be a number" ;; esac
}

# port_check: exits 3 when the port is held by anything but this function's own project.
port_check() {
  local out state owner holder
  out="$(ssh "${SFM_SSH_OPTS[@]}" "$target" sh -s -- "$models_dir" "$port" <"$kit/scripts/host-probe.sh")" ||
    die 1 "the port check did not run on $target"
  state="$(printf '%s\n' "$out" | sed -n "s/^port\.$port=//p")"
  [ "$state" = in-use ] || return 0
  holder="$(printf '%s\n' "$out" | sed -n "s/^port\.$port\.project=//p")"
  [ "$holder" != "$project" ] || return 0
  owner="$(printf '%s\n' "$out" | sed -n "s/^port\.$port\.owner=//p")"
  printf 'sfm: port %s on %s is already in use: %s.\n' "$port" "$alias" "$owner" >&2
  printf 'sfm: sfm-models never stops what it did not start. Choose a free port with SFM_%s_PORT in %s.\n' "$FN" "$host_file" >&2
  exit 3
}

compose_file() { remote_docker "$target" compose -p "$project" -f "$recipe" --env-file "$host_file" --profile "$variant" "$@"; }
compose_project() { remote_docker "$target" compose -p "$project" "$@"; }
```

- [ ] **Step 5: Run test to verify it passes**

Run: `chmod +x infra/models/sfm-models && bash infra/models/tests/run.sh`
Expected: `KIT TESTS PASS`.

- [ ] **Step 6: Commit**

```bash
git add infra/models
git commit -s -m "feat(models): add sfm-models to run one function on one host over key-only SSH"
```

---

### Task 5: Download de modelos sem token e `sfm-models pull`

**Files:**
- Create: `infra/models/scripts/fetch.sh`, `infra/models/scripts/fetch-files.sh`
- Modify: `infra/models/sfm-models` (ramo `pull`), `infra/models/tests/helpers.sh` (acrescenta `hf_stub` e `disk_free`)
- Test: `infra/models/tests/fetch.test.sh`, `infra/models/tests/sfm-models.test.sh` (acrescenta testes)

**Interfaces:**
- Consumes: `SFM_SSH_OPTS`, `die`, `need`, `ssh_check` de `lib.sh`; `fake_host` (Task 4); em `sfm-models`, `assigned`, `require`, `get`, `compose_file` e as variáveis `target`, `models_dir`, `dry_run` (Task 4).
- Produces:
  - `infra/models/scripts/fetch.sh [--ssh TARGET] [--revision REV] [--include GLOB]... [--dry-run] REPO DEST`: baixa os arquivos de um repositório **público** do Hugging Face para `DEST`, nesta máquina ou, com `--ssh`, no host. Fixa o commit no início (`GET /api/models/REPO/revision/REV` → `sha`), lista os arquivos desse commit (`GET /api/models/REPO/tree/<sha>?recursive=true`) e baixa de `https://huggingface.co/REPO/resolve/<sha>/<arquivo>`. `--include` (repetível) filtra por glob do shell; sem ele, baixa tudo. Validação antes de qualquer pedido, código 2: `REPO` no formato `dono/nome`, `REV` só com `[A-Za-z0-9._-]`, `DEST` absoluto e só com `[A-Za-z0-9_./-]`; nome de arquivo do repositório com `..` ou fora de `[A-Za-z0-9._/+-]` é recusado com código 1 (`sfm: refusing an unsafe file name in REPO: <nome>`). Nunca lê `HF_TOKEN`, nunca manda `Authorization`, nunca usa `.netrc`; só HTTPS, também nos redirecionamentos.
  - Saída (stdout), exata: `fetch: <REPO> at commit <sha>: <N> files, <bytes> bytes, into <DEST>[ on <TARGET>]`; com `--dry-run`, uma linha `fetch: would get <arquivo> (<bytes> bytes)` por arquivo e nada mais; depois, por arquivo, `fetch: present <arquivo>` (já completo) ou `fetch: ok <arquivo>`; por fim `fetch: done: <DEST>`.
  - Códigos: 0; 1 (`fetch: size mismatch for <arquivo>: <n> bytes, expected <m>`, `fetch: checksum mismatch for <arquivo>`, `fetch: download of <arquivo> stopped; run the same command again to resume`, repositório inexistente ou privado); 2 (uso; nenhum arquivo casa com `--include`); 4 (sem chave, por `ssh_check`); 5 (`fetch: not enough disk space in <DEST>: <a> GiB needed (1 GiB margin included), <b> GiB free`).
  - `infra/models/scripts/fetch-files.sh` (POSIX, roda onde os arquivos ficam): `sh -s -- DEST BASE_URL`, seguido de `fetch_all` com o manifesto `TAMANHO<TAB>SHA256-ou-<TAB>CAMINHO` num here-document. Confere o espaço antes de baixar (o que falta, mais 1 GiB), baixa em `<arquivo>.part` com `curl -C -` (retoma), confere tamanho e SHA-256 (quando o arquivo é LFS) e só então renomeia; um `.part` reprovado é apagado.
  - `sfm-models pull <f> <host> [--dry-run]`: exige `SFM_F_REPO`; `SFM_F_REVISION` (padrão `main`) e `SFM_F_INCLUDE` (globs separados por espaço) opcionais. Sem `--dry-run`, primeiro `docker compose … --profile <variante> pull` (a imagem) e depois `fetch.sh --ssh <SFM_SSH_TARGET>` para `<SFM_MODELS_DIR>/<nome do repositório sem o dono>`; é esse caminho, relativo a `SFM_MODELS_DIR`, que vai em `SFM_F_MODEL` (por exemplo `Qwen3.8-27B-FP8` ou `Qwen3.8-27B-GGUF/Qwen3.8-27B-UD-Q6_K.gguf`).
  - `tests/helpers.sh` ganha `hf_stub REPO COMMIT` (um `curl` que serve um repositório falso de `$TMP/hf/files`, com retomada) e `disk_free KIB` (um `df` falso).

- [ ] **Step 1: Write the failing test**

Acrescente ao fim de `infra/models/tests/helpers.sh`:

```bash
# hf_stub REPO COMMIT: a curl that serves a public Hugging Face repository from $TMP/hf/files.
# The revision API answers COMMIT; the tree API lists the files (*.gguf and *.safetensors with
# their SHA-256, like LFS files), or prints $TMP/hf/tree.json when the test wrote one; resolve
# URLs copy the file to the -o target, appending to it when called with -C -.
hf_stub() {
  mkdir -p "$TMP/hf/files"
  printf '%s\n' "$1" >"$TMP/hf/repo"
  printf '%s\n' "$2" >"$TMP/hf/commit"
  stub curl '
repo="$(cat "$TMP/hf/repo")" commit="$(cat "$TMP/hf/commit")" files="$TMP/hf/files"
out="" resume="" url=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -C) resume="$2"; shift 2 ;;
    --proto | --proto-redir | --max-time | --retry | --retry-delay | -w | -K | -H | -D) shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
digest() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -c1-64; else shasum -a 256 "$1" | cut -c1-64; fi; }
case "$url" in
  "https://huggingface.co/api/models/$repo/revision/"*) printf "{\"sha\":\"%s\"}\n" "$commit" ;;
  "https://huggingface.co/api/models/$repo/tree/$commit?recursive=true")
    if [ -f "$TMP/hf/tree.json" ]; then cat "$TMP/hf/tree.json"; exit 0; fi
    cd "$files" && find . -type f | sed "s|^\./||" | sort | while IFS= read -r p; do
      n="$(wc -c <"$p" | tr -d " ")"
      case "$p" in
        *.gguf | *.safetensors) printf "{\"type\":\"file\",\"size\":%s,\"path\":\"%s\",\"lfs\":{\"oid\":\"%s\"}}\n" "$n" "$p" "$(digest "$p")" ;;
        *) printf "{\"type\":\"file\",\"size\":%s,\"path\":\"%s\"}\n" "$n" "$p" ;;
      esac
    done | jq -s . ;;
  "https://huggingface.co/$repo/resolve/$commit/"*)
    p="${url#"https://huggingface.co/$repo/resolve/$commit/"}"
    [ -f "$files/$p" ] || exit 22
    if [ "$resume" = "-" ] && [ -f "$out" ]; then
      tail -c +"$(($(wc -c <"$out") + 1))" "$files/$p" >>"$out"
    else
      cat "$files/$p" >"$out"
    fi ;;
  *) exit 22 ;;
esac'
}

# disk_free KIB: a df that reports KIB kilobytes available on every filesystem.
disk_free() {
  stub df "printf 'Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/sda1 999999999 1 $1 1%% /\n'"
}
```

`infra/models/tests/fetch.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

fetch="$KIT/scripts/fetch.sh"
commit=0123456789abcdef0123456789abcdef01234567
base="https://huggingface.co/Qwen/Tiny-1B/resolve/$commit"

# A public repository with a small config, a 3000-byte model, a GGUF and a nested file.
tiny_repo() {
  hf_stub Qwen/Tiny-1B "$commit"
  mkdir -p "$TMP/hf/files/tokenizer" "$TMP/dest"
  printf '{"model_type":"qwen3"}\n' >"$TMP/hf/files/config.json"
  awk 'BEGIN { for (i = 0; i < 3000; i++) printf "%c", 65 + i % 26 }' >"$TMP/hf/files/model.safetensors"
  awk 'BEGIN { for (i = 0; i < 500; i++) printf "%c", 97 + i % 26 }' >"$TMP/hf/files/tiny-Q8_0.gguf"
  printf 'vocab\n' >"$TMP/hf/files/tokenizer/vocab.txt"
  disk_free 900000000
  # SFM_TEST_SH=dash runs the part that executes on the host with dash, the sh of Ubuntu hosts.
  [ -z "${SFM_TEST_SH:-}" ] || stub sh "exec $SFM_TEST_SH \"\$@\""
}
same() { cmp -s "$TMP/hf/files/$1" "$TMP/dest/$1" || fail "$1 differs from the repository copy"; }
downloads() { calls curl | grep -c "/resolve/" || true; }

test_fetch_downloads_and_verifies_every_file() {
  tiny_repo
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR $OUT"
  for f in config.json model.safetensors tiny-Q8_0.gguf tokenizer/vocab.txt; do same "$f"; done
  assert_eq "$(find "$TMP/dest" -name '*.part' | wc -l | tr -d ' ')" 0 "no partial file may remain"
  assert_contains "$OUT" "fetch: Qwen/Tiny-1B at commit $commit: 4 files, 3529 bytes, into $TMP/dest"
  assert_contains "$OUT" "fetch: ok model.safetensors"
  assert_contains "$(calls curl | grep model.safetensors)" "$base/model.safetensors"
}

test_fetch_resumes_and_verifies() {
  tiny_repo
  head -c 1000 "$TMP/hf/files/model.safetensors" >"$TMP/dest/model.safetensors.part"
  run bash "$fetch" --include model.safetensors Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR $OUT"
  same model.safetensors
  assert_contains "$(calls curl | grep model.safetensors)" "$(printf -- '-C\t-\t-o\t%s/model.safetensors.part' "$TMP/dest")"
  assert_eq "$([ -e "$TMP/dest/model.safetensors.part" ] && echo left || echo gone)" gone
}

test_fetch_rejects_checksum_mismatch() {
  tiny_repo
  printf '[{"type":"file","size":3000,"path":"model.safetensors","lfs":{"oid":"%064d"}}]' 0 >"$TMP/hf/tree.json"
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 1 "exit code"
  assert_contains "$OUT" "fetch: checksum mismatch for model.safetensors"
  assert_eq "$(ls -A "$TMP/dest")" "" "neither the final file nor the partial one may remain"
}

test_fetch_refuses_when_disk_is_short() {
  tiny_repo
  disk_free 1000
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 5 "exit code"
  assert_contains "$OUT" "fetch: not enough disk space in $TMP/dest"
  assert_eq "$(downloads)" 0 "nothing may be downloaded"
}

test_fetch_never_sends_a_token() {
  tiny_repo
  HF_TOKEN=hf_secret_value HUGGING_FACE_HUB_TOKEN=hf_secret_value run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_not_contains "$(calls curl)" "hf_secret_value"
  assert_not_contains "$(calls curl)" "Authorization"
  assert_not_contains "$(calls curl)" "netrc"
  assert_every_line "$(calls curl)" "$(printf -- '--proto\t=https')"
}

test_fetch_include_selects_files() {
  tiny_repo
  run bash "$fetch" --include '*.gguf' --include 'tokenizer/*' Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(cd "$TMP/dest" && find . -type f | sort | tr '\n' ' ')" "./tiny-Q8_0.gguf ./tokenizer/vocab.txt "
  run bash "$fetch" --include '*.bin' Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 2 "exit code when nothing matches"
}

test_fetch_skips_complete_files() {
  tiny_repo
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  reset_calls
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(downloads)" 0 "complete files are not downloaded again"
  assert_contains "$OUT" "fetch: present model.safetensors"
}

test_fetch_dry_run_lists_without_downloading() {
  tiny_repo
  run bash "$fetch" --dry-run --revision v1 Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_contains "$OUT" "fetch: would get model.safetensors (3000 bytes)"
  assert_contains "$(calls curl | head -n 1)" "https://huggingface.co/api/models/Qwen/Tiny-1B/revision/v1"
  assert_eq "$(downloads)" 0
  assert_eq "$(ls -A "$TMP/dest")" ""
}

test_fetch_runs_on_the_host_over_ssh() {
  tiny_repo
  fake_host
  run bash "$fetch" --ssh tester@gpu.example Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR $OUT"
  same model.safetensors
  assert_eq "$(calls ssh | wc -l | tr -d ' ')" 2 "one access check, one download session"
  assert_contains "$(calls ssh | sed -n 2p)" "$(printf 'tester@gpu.example\tsh\t-s\t--\t%s\t%s' "$TMP/dest" "$base")"
  assert_every_line "$(calls ssh)" "BatchMode=yes"
  stub ssh 'echo "Permission denied (publickey)." >&2; exit 255'
  run bash "$fetch" --ssh tester@gpu.example Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 4 "exit code without key access"
}

test_fetch_rejects_unsafe_arguments() {
  tiny_repo
  for repo in ../Tiny Qwen 'Qwen/Tiny;id' Qwen/a/b; do
    run bash "$fetch" "$repo" "$TMP/dest"
    assert_eq "$CODE" 2 "exit code for REPO $repo"
  done
  run bash "$fetch" Qwen/Tiny-1B relative/dest
  assert_eq "$CODE" 2 "exit code for a relative DEST"
  run bash "$fetch" Qwen/Tiny-1B '/srv/models;reboot'
  assert_eq "$CODE" 2 "exit code for DEST with shell characters"
  assert_eq "$(calls curl)" "" "no request for invalid arguments"
  printf '[{"type":"file","size":4,"path":"../evil"}]' >"$TMP/hf/tree.json"
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 1 "exit code for a file name that climbs out of DEST"
  assert_contains "$ERR" "refusing an unsafe file name in Qwen/Tiny-1B: ../evil"
}

run_tests "$@"
```

Acrescente a `infra/models/tests/sfm-models.test.sh`, antes da última linha:

```bash
pull_host() { # the AMD host, its models directory on this machine, and a GGUF-only include
  amd_host
  sed "s|^SFM_MODELS_DIR=.*|SFM_MODELS_DIR=$TMP/models|" "$SFM_HOSTS_DIR/ai-host-a.env" >"$TMP/h"
  printf '%s\n' 'SFM_CHAT_REVISION=main' 'SFM_CHAT_INCLUDE=*.gguf mmproj-*' >>"$TMP/h"
  mv "$TMP/h" "$SFM_HOSTS_DIR/ai-host-a.env"
  hf_stub Qwen/Qwen3.8-27B-FP8 0123456789abcdef0123456789abcdef01234567
  printf 'weights' >"$TMP/hf/files/model-Q6_K.gguf"
  printf 'projector' >"$TMP/hf/files/mmproj-F16.gguf"
  printf '{}' >"$TMP/hf/files/config.json"
  disk_free 900000000
}

test_pull_fetches_image_and_model_on_the_host() {
  pull_host
  run bash "$sfm" pull chat ai-host-a
  assert_eq "$CODE" 0 "exit code: $ERR $OUT"
  assert_contains "$(compose_calls)" "$(printf -- '--profile\tamd\tpull')"
  assert_eq "$(cd "$TMP/models/Qwen3.8-27B-FP8" && ls | tr '\n' ' ')" "mmproj-F16.gguf model-Q6_K.gguf "
  assert_contains "$(calls ssh)" "$(printf 'sh\t-s\t--\t%s/models/Qwen3.8-27B-FP8' "$TMP")"
  assert_every_line "$(calls ssh)" "BatchMode=yes"
}

test_pull_dry_run_downloads_nothing() {
  pull_host
  run bash "$sfm" pull chat ai-host-a --dry-run
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_contains "$OUT" "fetch: would get model-Q6_K.gguf (7 bytes)"
  assert_eq "$(compose_calls)" "" "no image pull on a dry run"
  assert_eq "$([ -d "$TMP/models" ] && echo made || echo absent)" absent
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `chmod +x infra/models/tests/fetch.test.sh && bash infra/models/tests/run.sh`
Expected: código 1, com `FAIL fetch.test.sh` (as linhas indentadas citam `<repo>/infra/models/scripts/fetch.sh: No such file or directory`) e `FAIL sfm-models.test.sh` (os dois testes de `pull`: `pull` ainda não faz nada).

- [ ] **Step 3: Implementar `infra/models/scripts/fetch.sh`**

Roda na máquina do implementador: lista e confere tudo aqui e manda para o host só o script POSIX e o manifesto. Script Bash com o cabeçalho SPDX e `set -euo pipefail`, carregando `lib.sh`; lê as opções da interface (uso errado → `die 2` com a linha de uso), valida `REPO`, `--revision` e `DEST` como a interface diz (código 2) e faz `need curl jq`. `matches PATH` é verdadeira quando não houve `--include` ou quando `PATH` casa com algum dos globs (`case "$1" in $pattern)`). O resto, exato:

```bash
# Anonymous HTTPS only: no token, no Authorization header, no .netrc.
hub() { curl -fsS --proto '=https' --max-time 60 "$1"; }

commit="$(hub "https://huggingface.co/api/models/$repo/revision/$revision" | jq -r '.sha // empty')" ||
  die 1 "$repo@$revision was not found; only public repositories can be fetched"
case "$commit" in [0-9a-f]*) [ "${#commit}" -eq 40 ] || die 1 "unexpected commit id for $repo: $commit" ;; *) die 1 "$repo@$revision was not found" ;; esac

listing="$(hub "https://huggingface.co/api/models/$repo/tree/$commit?recursive=true")" ||
  die 1 "cannot list the files of $repo@$commit"
printf '%s' "$listing" | jq -e 'type == "array"' >/dev/null || die 1 "unexpected file listing for $repo@$commit"
manifest="" count=0 total=0
while IFS=$'\t' read -r size sha path; do
  [ -n "$path" ] || continue
  case "/$path/" in */../* | *[!A-Za-z0-9._/+-]*) die 1 "refusing an unsafe file name in $repo: $path" ;; esac
  matches "$path" || continue
  manifest="$manifest$size"$'\t'"$sha"$'\t'"$path"$'\n'
  count=$((count + 1))
  total=$((total + size))
done < <(printf '%s' "$listing" | jq -r '.[] | select(.type == "file") | "\(.size)\t\(.lfs.oid // "-")\t\(.path)"')
[ "$count" -gt 0 ] || die 2 "no file of $repo matches the --include patterns"

printf 'fetch: %s at commit %s: %s files, %s bytes, into %s%s\n' "$repo" "$commit" "$count" "$total" "$dest" "${target:+ on $target}"
if [ -n "$dry_run" ]; then
  printf '%s' "$manifest" | awk -F'\t' '{ printf "fetch: would get %s (%s bytes)\n", $3, $1 }'
  exit 0
fi

# fetch-files.sh runs where the files land; the manifest travels as a here-document.
script="$(cat "$here/fetch-files.sh")"$'\n'"fetch_all <<'SFM_MANIFEST'"$'\n'"$manifest""SFM_MANIFEST"
base="https://huggingface.co/$repo/resolve/$commit"
if [ -n "$target" ]; then
  ssh_check "$target"
  printf '%s\n' "$script" | ssh "${SFM_SSH_OPTS[@]}" "$target" sh -s -- "$dest" "$base"
else
  printf '%s\n' "$script" | sh -s -- "$dest" "$base"
fi
```

- [ ] **Step 4: Implementar `infra/models/scripts/fetch-files.sh`**

Conteúdo exato (só `sh` POSIX; passa no `dash`):

```sh
#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# The part of fetch.sh that runs where the files land (this machine or a GPU host). fetch.sh
# sends it to `sh -s -- DEST BASE_URL`, followed by `fetch_all` with a manifest of
# "SIZE<TAB>SHA256-or-dash<TAB>PATH" lines as a here-document. POSIX sh only.
set -u
dest="$1"
base="$2"

say() { printf 'fetch: %s\n' "$*"; }
size_of() { if [ -f "$1" ]; then wc -c <"$1" | tr -d ' '; else echo 0; fi; }
sha_of() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -c1-64; else shasum -a 256 "$1" | cut -c1-64; fi
}

fetch_all() {
  manifest="$(cat)"
  tab="$(printf '\t')"
  mkdir -p "$dest" || { say "cannot create $dest"; exit 1; }

  # Bytes still missing: complete files count nothing, partial ones count what is left.
  missing=0
  while IFS="$tab" read -r size sha path; do
    [ -n "$path" ] || continue
    [ "$(size_of "$dest/$path")" -eq "$size" ] && continue
    missing=$((missing + size - $(size_of "$dest/$path.part")))
  done <<EOF
$manifest
EOF
  free=$(($(df -Pk "$dest" | awk 'NR == 2 { print $4 }') * 1024))
  margin=1073741824
  if [ "$missing" -gt 0 ] && [ $((missing + margin)) -gt "$free" ]; then
    say "not enough disk space in $dest: $(((missing + margin) / 1073741824)) GiB needed (1 GiB margin included), $((free / 1073741824)) GiB free"
    exit 5
  fi

  while IFS="$tab" read -r size sha path; do
    [ -n "$path" ] || continue
    file="$dest/$path"
    if [ "$(size_of "$file")" -eq "$size" ]; then
      say "present $path"
      continue
    fi
    mkdir -p "$(dirname "$file")"
    if [ "$(size_of "$file.part")" -lt "$size" ]; then
      curl -fsSL --proto '=https' --proto-redir '=https' --retry 5 --retry-delay 10 -C - -o "$file.part" "$base/$path" ||
        { say "download of $path stopped; run the same command again to resume"; exit 1; }
    fi
    got="$(size_of "$file.part")"
    if [ "$got" -ne "$size" ]; then
      rm -f "$file.part"
      say "size mismatch for $path: $got bytes, expected $size"
      exit 1
    fi
    if [ "$sha" != "-" ] && [ "$(sha_of "$file.part")" != "$sha" ]; then
      rm -f "$file.part"
      say "checksum mismatch for $path"
      exit 1
    fi
    mv "$file.part" "$file"
    say "ok $path"
  done <<EOF
$manifest
EOF
  say "done: $dest"
}
```

- [ ] **Step 5: Acrescentar o ramo `pull` a `infra/models/sfm-models`, antes do último `esac`**

`set -f` impede que o shell expanda os globs de `SFM_F_INCLUDE` contra os arquivos locais.

```bash
  pull)
    assigned
    require "SFM_${FN}_REPO"
    repo="$REPLY"
    revision="$(get "SFM_${FN}_REVISION")"
    args=(--ssh "$target" --revision "${revision:-main}")
    set -f # the include patterns are for fetch.sh, not for this shell
    for pattern in $(get "SFM_${FN}_INCLUDE"); do args+=(--include "$pattern"); done
    set +f
    [ -z "$dry_run" ] || args+=("$dry_run")
    ssh_check "$target"
    if [ -z "$dry_run" ]; then
      compose_file pull || die 1 "docker compose pull failed on $alias"
    fi
    bash "$kit/scripts/fetch.sh" "${args[@]}" "$repo" "$models_dir/${repo#*/}"
    ;;
```

- [ ] **Step 6: Run test to verify it passes**

Run: `chmod +x infra/models/scripts/fetch.sh infra/models/scripts/fetch-files.sh && bash infra/models/tests/run.sh`
Expected: `KIT TESTS PASS`.

Run: `SFM_TEST_SH=dash bash infra/models/tests/fetch.test.sh`
Expected: `PASS` (o lado do host roda com o `dash`, o `sh` do Ubuntu; sem `dash` instalado, pule este passo, porque o CI o tem).

Run: `infra/models/scripts/fetch.sh --dry-run --revision 3b2c29585c2180452ccb14d3b6b58127f352400d --include 'Qwen3-ASR-1.7B-Q8_0.gguf' --include 'mmproj-Qwen3-ASR-1.7B-Q8_0.gguf' ggml-org/Qwen3-ASR-1.7B-GGUF "$PWD/models-dry-run"`
Expected (consulta a API pública, não baixa nada e não cria o diretório):
```
fetch: ggml-org/Qwen3-ASR-1.7B-GGUF at commit 3b2c29585c2180452ccb14d3b6b58127f352400d: 2 files, 2520744608 bytes, into <repo>/models-dry-run
fetch: would get Qwen3-ASR-1.7B-Q8_0.gguf (2165035232 bytes)
fetch: would get mmproj-Qwen3-ASR-1.7B-Q8_0.gguf (355709376 bytes)
```

- [ ] **Step 7: Commit**

```bash
git add infra/models
git commit -s -m "feat(models): add token-free model download and sfm-models pull"
```

---

### Task 6: Verificação de endpoint — `chat` e `vision`

**Files:**
- Create: `infra/models/scripts/check.sh`, `infra/models/scripts/make-test-image.py`
- Test: `infra/models/tests/check.test.sh`

**Interfaces:**
- Consumes: `die` e `need` de `lib.sh` (Task 1); `stub`, `run`, `calls` e os asserts de `tests/helpers.sh` (Task 1).
- Produces:
  - `infra/models/scripts/check.sh <chat|vision|embed|rerank|asr> --url BASE_URL [--model NAME] [--key-env VAR] [--timeout SECONDS] [--path ROUTE] [--extra-body JSON] [--min-tps N] [--image PNG --expect DIGITS] [--dimension N] [--audio FILE --expect TEXT]`. Funciona contra qualquer endpoint compatível com OpenAI, local ou de nuvem. Imprime **uma** linha, `PASS <função>: <detalhe>` ou `FAIL <função>: <motivo>`, e sai com 0, 1 ou 2 (uso). Sem `--model`, usa o primeiro `id` de `GET <url>/models`.
  - A chave de API só entra por `--key-env VAR` (o nome de uma variável de ambiente). Ela chega ao `curl` como arquivo de configuração na entrada padrão (`-K -`, linha `header = "Authorization: Bearer …"`): nunca na linha de comando de um processo, nunca na saída.
  - `--extra-body` é um objeto JSON mesclado (`jq '.[0] * .[1]'`) em todo pedido JSON; serve para `{"chat_template_kwargs":{"enable_thinking":false}}`.
  - `chat`: `POST <url>/chat/completions` com `temperature: 0`, `max_tokens: 4096`, a pergunta sobre a capital da França e `response_format` `json_schema` chamado `capital` (`strict`, campos `city` string e `population_millions` number). Passa quando `content` é um objeto JSON nesse esquema, sem `<think>`, com `city` contendo `paris`; informa segundos (`%{time_total}`, duas casas) e tokens por segundo (`usage.completion_tokens` / segundos, uma casa); `--min-tps N` reprova abaixo de N.
  - `vision`: sem `--image`, desenha um número aleatório de 4 dígitos com `make-test-image.py`; manda a imagem em `data:image/png;base64,…` e passa quando os dígitos da resposta contêm o número.
  - `python3 infra/models/scripts/make-test-image.py DIGITS OUT.png`: PNG em tons de cinza, 8 bits, dígitos 5×7 em blocos de 12 px, margem de 4 blocos (372×180 para 4 dígitos); código 2 se DIGITS não for só dígitos. Só biblioteca padrão.
  - Cada função é uma função de shell `check_<função>`, e a última linha do script é `"check_$fn"`; a Task 7 acrescenta `check_embed`, `check_rerank` e `check_asr` antes dela.

- [ ] **Step 1: Write the failing test**

`infra/models/tests/check.test.sh` (a Task 7 acrescenta os testes de `embed`, `rerank` e `asr`):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

check="$KIT/scripts/check.sh"
base=http://192.0.2.10:8000/v1

# api_stub: a curl that answers every route with $TMP/api/<route>.json (models, chat,
# embeddings, rerank, transcriptions), keeps the JSON request in $TMP/request.json and the
# config it read on stdin (-K -) in $TMP/curl-stdin, and prints -w with $STUB_HTTP (200) and
# $STUB_SECONDS (2.000000).
api_stub() {
  mkdir -p "$TMP/api"
  printf '{"data":[{"id":"model-a"},{"id":"model-b"}]}' >"$TMP/api/models.json"
  stub curl '
out="" fmt="" url="" body=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -w) fmt="$2"; shift 2 ;;
    -K) [ "$2" = - ] && cat >>"$TMP/curl-stdin"; shift 2 ;;
    --data-binary) body="${2#@}"; shift 2 ;;
    --max-time | -H | -F | --form-string) shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
[ -z "$body" ] || cp "$body" "$TMP/request.json"
case "$url" in
  */models) name=models ;;
  */chat/completions) name=chat ;;
  */embeddings) name=embeddings ;;
  */rerank) name=rerank ;;
  */audio/transcriptions) name=transcriptions ;;
  *) name=none ;;
esac
cp "$TMP/api/$name.json" "$out" 2>/dev/null || : >"$out"
printf "%s" "$fmt" | sed -e "s/%{http_code}/${STUB_HTTP:-200}/" -e "s/%{time_total}/${STUB_SECONDS:-2.000000}/"'
}
chat_reply() { # CONTENT [COMPLETION_TOKENS]
  jq -n --arg c "$1" --argjson t "${2:-80}" '{choices: [{message: {role: "assistant", content: $c}}], usage: {completion_tokens: $t}}' >"$TMP/api/chat.json"
}
request() { jq -c "$1" "$TMP/request.json"; }

test_chat_passes_with_schema_reply() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}'
  run bash "$check" chat --url "$base" --model Qwen/Qwen3.8-27B-FP8
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$OUT" 'PASS chat: JSON schema reply {"city":"Paris","population_millions":2.1} in 2.00 s, 40.0 tokens/s'
  assert_eq "$(request .response_format.type)" '"json_schema"'
  assert_eq "$(request .response_format.json_schema.schema.required)" '["city","population_millions"]'
  assert_eq "$(request .model)" '"Qwen/Qwen3.8-27B-FP8"'
  assert_contains "$(calls curl)" "$base/chat/completions"
}

test_chat_fails_when_reasoning_leaks_into_content() {
  api_stub
  chat_reply '<think>France, capital...</think>{"city":"Paris","population_millions":2.1}'
  run bash "$check" chat --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL chat: reasoning leaked into the reply content; serve the model with a reasoning parser"
}

test_chat_fails_on_reply_that_is_not_json() {
  api_stub
  chat_reply 'The capital of France is Paris, about 2.1 million people.'
  run bash "$check" chat --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_contains "$OUT" "FAIL chat: the reply is not a JSON object"
  chat_reply '{"city":"Lyon","population_millions":0.5}'
  run bash "$check" chat --url "$base" --model m
  assert_eq "$OUT" "FAIL chat: city is 'lyon', expected Paris"
}

test_chat_enforces_min_tps() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}' 80
  run bash "$check" chat --url "$base" --model m --min-tps 50
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL chat: 40.0 tokens/s is below 50 (the reply itself was valid)"
}

test_extra_body_is_merged_into_the_request() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}'
  run bash "$check" chat --url "$base" --model m --extra-body '{"chat_template_kwargs":{"enable_thinking":false}}'
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$(request .chat_template_kwargs)" '{"enable_thinking":false}'
  run bash "$check" chat --url "$base" --model m --extra-body '[1]'
  assert_eq "$CODE" 2 "exit code for a body that is not an object"
}

test_model_defaults_to_first_listed() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}'
  run bash "$check" chat --url "$base/"
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_contains "$(calls curl | head -n 1)" "$base/models"
  assert_eq "$(request .model)" '"model-a"'
}

test_key_is_never_in_argv_or_output() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}'
  MY_KEY=sk-test-123 run bash "$check" chat --url https://api.example.com/v1 --key-env MY_KEY
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_not_contains "$(calls curl)" "sk-test-123"
  assert_not_contains "$OUT$ERR" "sk-test-123"
  assert_contains "$(cat "$TMP/curl-stdin")" 'header = "Authorization: Bearer sk-test-123"'
  EMPTY_KEY="" run bash "$check" chat --url "$base" --key-env EMPTY_KEY
  assert_eq "$CODE" 2 "exit code when the variable is empty"
}

test_http_error_is_a_failure() {
  api_stub
  printf '{"error":"unauthorized"}' >"$TMP/api/chat.json"
  STUB_HTTP=401 run bash "$check" chat --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL chat: HTTP 401 from $base/chat/completions: {\"error\":\"unauthorized\"}"
}

test_vision_reads_the_given_image() {
  api_stub
  run python3 "$KIT/scripts/make-test-image.py" 4817 "$TMP/n.png"; assert_eq "$CODE" 0 "make-test-image exit code: $ERR"
  chat_reply '4817'
  run bash "$check" vision --url "$base" --model m --image "$TMP/n.png" --expect 4817
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$OUT" "PASS vision: read 4817 from the test image in 2.00 s"
  assert_eq "$(request '.messages[0].content[1].image_url.url')" "\"data:image/png;base64,$(base64 <"$TMP/n.png" | tr -d '\n')\""
}

test_vision_draws_a_number_and_fails_on_a_wrong_answer() {
  api_stub
  chat_reply '0000'
  run bash "$check" vision --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  case "$OUT" in "FAIL vision: expected "[1-9][0-9][0-9][0-9]", the model answered: 0000") ;; *) fail "unexpected: $OUT" ;; esac
  assert_contains "$(request '.messages[0].content[1].image_url.url')" "data:image/png;base64,iVBORw0KGgo"
}

test_make_test_image_writes_a_png() {
  run python3 "$KIT/scripts/make-test-image.py" 4817 "$TMP/n.png"
  assert_eq "$CODE" 0 "exit code"
  assert_eq "$(head -c 8 "$TMP/n.png" | od -An -tx1 | tr -d ' \n')" 89504e470d0a1a0a
  assert_eq "$(dd if="$TMP/n.png" bs=1 skip=16 count=8 2>/dev/null | od -An -tx1 | tr -d ' \n')" 00000174000000b4 "372 x 180 pixels"
  run python3 "$KIT/scripts/make-test-image.py" 48a7 "$TMP/x.png"
  assert_eq "$CODE" 2 "exit code for something that is not digits"
}

test_usage_errors() {
  api_stub
  run bash "$check" chat
  assert_eq "$CODE" 2 "missing --url"
  run bash "$check" translate --url "$base"
  assert_eq "$CODE" 2 "unknown function"
  assert_contains "$ERR" "usage: check.sh"
  run bash "$check" asr --url "$base" --expect "hello"
  assert_eq "$CODE" 2 "asr without --audio"
  run bash "$check" chat --url ftp://example.com
  assert_eq "$CODE" 2 "not an http URL"
  assert_eq "$(calls curl)" "" "no request for invalid arguments"
}

run_tests "$@"
```

- [ ] **Step 2: Run test to verify it fails**

Run: `chmod +x infra/models/tests/check.test.sh && bash infra/models/tests/check.test.sh`
Expected: código 1; a primeira linha é `  FAIL [test_chat_enforces_min_tps]: exit code: got '127', want '1'` (o script ainda não existe).

- [ ] **Step 3: Implementar `infra/models/scripts/make-test-image.py`**

Conteúdo exato (o PNG é montado à mão com `zlib` e `struct`):

```python
#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
"""Writes a PNG that shows DIGITS in large black type on white, for the vision check.

Usage: make-test-image.py DIGITS OUT.png
Standard library only, so it runs wherever python3 does.
"""
import struct
import sys
import zlib

# 5x7 bitmap glyphs, one string per row, "#" is ink.
GLYPHS = {
    "0": [" ### ", "#   #", "#  ##", "# # #", "##  #", "#   #", " ### "],
    "1": ["  #  ", " ##  ", "  #  ", "  #  ", "  #  ", "  #  ", " ### "],
    "2": [" ### ", "#   #", "    #", "   # ", "  #  ", " #   ", "#####"],
    "3": ["#####", "   # ", "  #  ", "   # ", "    #", "#   #", " ### "],
    "4": ["   # ", "  ## ", " # # ", "#  # ", "#####", "   # ", "   # "],
    "5": ["#####", "#    ", "#### ", "    #", "    #", "#   #", " ### "],
    "6": ["  ## ", " #   ", "#    ", "#### ", "#   #", "#   #", " ### "],
    "7": ["#####", "    #", "   # ", "  #  ", " #   ", " #   ", " #   "],
    "8": [" ### ", "#   #", "#   #", " ### ", "#   #", "#   #", " ### "],
    "9": [" ### ", "#   #", "#   #", " ####", "    #", "   # ", " ##  "],
}
SCALE = 12  # pixels per glyph cell
MARGIN = 4  # cells around the text


def render(digits: str) -> bytes:
    cols = len(digits) * 6 - 1 + 2 * MARGIN
    rows = 7 + 2 * MARGIN
    width, height = cols * SCALE, rows * SCALE
    raw = bytearray()
    for y in range(height):
        cy = y // SCALE - MARGIN
        raw.append(0)  # filter type: none
        for x in range(width):
            cx = x // SCALE - MARGIN
            ink = False
            if 0 <= cy < 7 and cx >= 0 and cx % 6 < 5 and cx // 6 < len(digits):
                ink = GLYPHS[digits[cx // 6]][cy][cx % 6] == "#"
            raw.append(0 if ink else 255)

    def chunk(kind: bytes, data: bytes) -> bytes:
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))

    ihdr = struct.pack(">IIBBBBB", width, height, 8, 0, 0, 0, 0)  # 8-bit greyscale
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", zlib.compress(bytes(raw), 9)) + chunk(b"IEND", b"")


def main(argv: list) -> int:
    if len(argv) != 3 or not argv[1].isdigit():
        print("usage: make-test-image.py DIGITS OUT.png", file=sys.stderr)
        return 2
    with open(argv[2], "wb") as out:
        out.write(render(argv[1]))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
```

- [ ] **Step 4: Implementar `infra/models/scripts/check.sh`**

Conforme a interface. O começo, exato:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Checks that an OpenAI-compatible endpoint, local or in the cloud, does one SFM function well
# enough. Prints one line, "PASS <function>: ..." or "FAIL <function>: ...".
# Exit: 0 pass, 1 fail, 2 usage error.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=infra/models/scripts/lib.sh
. "$here/lib.sh"

usage() {
  cat >&2 <<'EOF'
usage: check.sh <chat|vision|embed|rerank|asr> --url BASE_URL [options]
  --url URL          API base with its version, e.g. http://192.0.2.10:8000/v1
  --model NAME       model id (default: the first one that GET /models lists)
  --key-env VAR      send the API key held in environment variable VAR
  --timeout SECONDS  per request (default 300)
  --path ROUTE       route under the base (defaults: /chat/completions, /embeddings,
                     /rerank, /audio/transcriptions)
  --extra-body JSON  merged into JSON requests, e.g. '{"chat_template_kwargs":{"enable_thinking":false}}'
  chat:    --min-tps N               fail below N generated tokens per second
  vision:  --image PNG --expect DIGITS  (default: a generated image with a random number)
  embed:   --dimension N             expected vector size
  asr:     --audio FILE --expect TEXT   every word of TEXT must be in the transcript
EOF
  exit 2
}

```

Depois, a leitura dos argumentos: o primeiro é a função (senão, o uso); cada opção leva um valor (senão, o uso); `--url` perde uma barra final. Validações, todas `die 2`: `--url must be an http(s) URL`, `--timeout must be a number of seconds`, `--min-tps must be a number`, `--dimension must be a number`, `--extra-body must be a JSON object` (depois de `need curl jq`); `asr` sem `--audio` ou `--expect` → `asr needs --audio FILE and --expect TEXT`, e áudio inexistente → `no such audio file: <arquivo>`; `vision` com `--image` exige o arquivo e `--expect` (`--image needs an existing PNG and --expect DIGITS`). O resto desta tarefa, exato (as funções da Task 7 entram antes da última linha):

```bash
key=""
if [ -n "$key_env" ]; then
  case "$key_env" in *[!A-Za-z0-9_]*) die 2 "--key-env takes the name of an environment variable" ;; esac
  key="${!key_env:-}"
  [ -n "$key" ] || die 2 "environment variable $key_env is empty"
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pass() { printf 'PASS %s: %s\n' "$fn" "$*"; exit 0; }
reject() { printf 'FAIL %s: %s\n' "$fn" "$*"; exit 1; }

# call ROUTE [CURL_ARGS...]: requests BASE+ROUTE. The key reaches curl as a config file on stdin,
# so it is never on a command line. The body lands in $work/body; sets seconds.
call() {
  local target="$url$1" meta status
  shift
  meta="$(
    if [ -n "$key" ]; then printf 'header = "Authorization: Bearer %s"\n' "$key"; fi |
      curl -sS --max-time "$timeout" -K - -o "$work/body" -w '%{http_code} %{time_total}' "$@" "$target"
  )" || reject "no answer from $target"
  status="${meta%% *}"
  seconds="$(awk -v s="${meta#* }" 'BEGIN { printf "%.2f", s }')"
  [ "$status" = 200 ] || reject "HTTP $status from $target: $(head -c 300 "$work/body")"
}
# post_json ROUTE REQUEST_FILE: posts the request with --extra-body merged in.
post_json() {
  printf '%s' "$extra" >"$work/extra.json"
  jq -s '.[0] * .[1]' "$2" "$work/extra.json" >"$work/request.json"
  call "$1" -H 'Content-Type: application/json' --data-binary "@$work/request.json"
}
reply_text() { jq -r '.choices[0].message.content // empty' "$work/body"; }

if [ -z "$model" ]; then
  call /models
  model="$(jq -r '.data[0].id // empty' "$work/body")"
  [ -n "$model" ] || reject "$url/models lists no model; pass --model"
fi


check_chat() {
  jq -n --arg m "$model" '{model: $m, temperature: 0, max_tokens: 4096,
    messages: [{role: "system", content: "You reply with JSON only."},
               {role: "user", content: "Which city is the capital of France, and what is its population in millions?"}],
    response_format: {type: "json_schema", json_schema: {name: "capital", strict: true, schema: {
      type: "object", additionalProperties: false, required: ["city", "population_millions"],
      properties: {city: {type: "string"}, population_millions: {type: "number"}}}}}}' >"$work/base.json"
  post_json "${route:-/chat/completions}" "$work/base.json"
  local content city tps
  content="$(reply_text)"
  case "$content" in *"<think>"* | *"</think>"*) reject "reasoning leaked into the reply content; serve the model with a reasoning parser" ;; esac
  printf '%s' "$content" | jq -e 'type == "object"' >/dev/null 2>&1 ||
    reject "the reply is not a JSON object: $(printf '%s' "$content" | head -c 200)"
  printf '%s' "$content" | jq -e '(.city | type) == "string" and (.population_millions | type) == "number"' >/dev/null ||
    reject "the reply does not follow the schema: $content"
  city="$(printf '%s' "$content" | jq -r .city | tr '[:upper:]' '[:lower:]')"
  case "$city" in *paris*) ;; *) reject "city is '$city', expected Paris" ;; esac
  tps="$(jq -r --arg s "$seconds" '(.usage.completion_tokens // 0) as $t | ($s | tonumber) as $d | if $d > 0 then $t / $d else 0 end' "$work/body" | awk '{ printf "%.1f", $1 }')"
  if [ -n "$min_tps" ] && awk -v a="$tps" -v b="$min_tps" 'BEGIN { exit !(a < b) }'; then
    reject "$tps tokens/s is below $min_tps (the reply itself was valid)"
  fi
  pass "JSON schema reply $(printf '%s' "$content" | jq -c .) in $seconds s, $tps tokens/s"
}

check_vision() {
  if [ -z "$image" ]; then
    need python3
    expect="$((RANDOM % 9000 + 1000))"
    image="$work/number.png"
    python3 "$here/make-test-image.py" "$expect" "$image" || die 1 "could not draw the test image"
  fi
  jq -n --arg m "$model" --arg img "data:image/png;base64,$(base64 <"$image" | tr -d '\n')" '{model: $m,
    temperature: 0, max_tokens: 4096, messages: [{role: "user", content: [
      {type: "text", text: "What number is written in this image? Reply with the digits only."},
      {type: "image_url", image_url: {url: $img}}]}]}' >"$work/base.json"
  post_json "${route:-/chat/completions}" "$work/base.json"
  local answer
  answer="$(reply_text)"
  case "$(printf '%s' "$answer" | tr -cd '0-9')" in *"$expect"*) pass "read $expect from the test image in $seconds s" ;; esac
  reject "expected $expect, the model answered: $(printf '%s' "$answer" | head -c 120)"
}

"check_$fn"
```

- [ ] **Step 5: Run test to verify it passes**

Run: `chmod +x infra/models/scripts/check.sh infra/models/scripts/make-test-image.py && bash infra/models/tests/run.sh`
Expected: `KIT TESTS PASS`.

Run: `python3 infra/models/scripts/make-test-image.py 4817 /tmp/sfm-4817.png && open /tmp/sfm-4817.png`
Expected: a imagem mostra `4817` em preto sobre branco (no Linux, abra com o visualizador de imagens).

- [ ] **Step 6: Commit**

```bash
git add infra/models
git commit -s -m "feat(models): add endpoint checks for chat and vision"
```

---

### Task 7: Verificação de endpoint — `embed`, `rerank` e `asr`

**Files:**
- Modify: `infra/models/scripts/check.sh` (acrescenta `check_embed`, `check_rerank`, `words` e `check_asr`)
- Test: `infra/models/tests/check.test.sh` (acrescenta testes)

**Interfaces:**
- Consumes: de `check.sh` (Task 6): `call ROUTE [CURL_ARGS...]` (põe a resposta em `$work/body` e os segundos em `seconds`; reprova sozinho em HTTP diferente de 200), `post_json ROUTE REQUEST_FILE`, `pass`, `reject`, e as variáveis `model`, `route`, `dimension`, `audio`, `expect`, `work`.
- Produces:
  - `embed`: `POST <url>/embeddings` com três textos (`The cat sits on the mat.`, `A cat is sitting on a mat.`, `Quarterly revenue grew by eight percent.`); reprova com menos ou mais de 3 vetores, tamanhos diferentes, vetor todo zero, dimensão diferente de `--dimension`, ou quando o cosseno do par parecido (1–2) não é maior que o do par sem relação (1–3). Passa com `PASS embed: 3 vectors of <d> dimensions; similar pair <c12> > unrelated pair <c13>` (três casas).
  - `rerank`: `POST <url>/rerank` no formato Cohere/Jina (`query` sobre a capital da França e três `documents`, o relevante na posição 2); reprova sem 3 resultados, com notas todas iguais ou quando outro documento fica em primeiro. Passa com `PASS rerank: the relevant document ranked first (scores: s1,s2,s3)`, notas na ordem de entrada.
  - `asr`: `POST <url>/audio/transcriptions` em `multipart/form-data` (`file=@<áudio>`, e `model` e `response_format=json` como `--form-string`, que o `curl` nunca lê como arquivo); toda palavra de `--expect` (minúsculas, só letras e dígitos) precisa estar na transcrição. Passa com `PASS asr: "<texto>" in <s> s`.
  - `words TEXT`: TEXT em minúsculas, com todo caractere fora de `a-z0-9` trocado por espaço.

- [ ] **Step 1: Write the failing test**

Acrescente a `infra/models/tests/check.test.sh`, antes da última linha:

```bash
embeddings() { # three JSON arrays, the vectors of the three inputs in order
  printf '{"data":[{"index":2,"embedding":%s},{"index":0,"embedding":%s},{"index":1,"embedding":%s}]}' "$3" "$1" "$2" >"$TMP/api/embeddings.json"
}

test_embed_checks_dimension_and_similarity() {
  api_stub
  embeddings '[1,0,0,0]' '[0.9,0.1,0,0]' '[0,0,1,0]'
  run bash "$check" embed --url "$base" --model m --dimension 4
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$OUT" "PASS embed: 3 vectors of 4 dimensions; similar pair 0.994 > unrelated pair 0.000"
  assert_eq "$(request '.input | length')" 3
  run bash "$check" embed --url "$base" --model m --dimension 4096
  assert_eq "$OUT" "FAIL embed: dimension 4, expected 4096"
}

test_embed_fails_on_zero_vector() {
  api_stub
  embeddings '[1,0,0,0]' '[0.9,0.1,0,0]' '[0,0,0,0]'
  run bash "$check" embed --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL embed: vector 3 is all zeros"
}

test_embed_fails_when_unrelated_text_is_closer() {
  api_stub
  embeddings '[1,0,0,0]' '[0,0,1,0]' '[0.9,0.1,0,0]'
  run bash "$check" embed --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL embed: the unrelated text is as close as the similar one (0.994 >= 0.000)"
}

rerank_scores() { # three scores, for documents 1, 2 and 3; listed in a shuffled order
  printf '{"results":[{"index":1,"relevance_score":%s},{"index":2,"relevance_score":%s},{"index":0,"relevance_score":%s}]}' "$2" "$3" "$1" >"$TMP/api/rerank.json"
}

test_rerank_passes_when_relevant_document_wins() {
  api_stub
  rerank_scores 0.01 0.97 0.002
  run bash "$check" rerank --url "$base" --model m
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$OUT" "PASS rerank: the relevant document ranked first (scores: 0.01,0.97,0.002)"
  assert_eq "$(request '.documents[1]')" '"Paris is the capital and largest city of France."'
  assert_contains "$(calls curl)" "$base/rerank"
}

test_rerank_fails_on_input_order() {
  api_stub
  rerank_scores 0.9 0.5 0.1
  run bash "$check" rerank --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL rerank: document 1 ranked first; the relevant one is document 2 (scores: 0.9,0.5,0.1)"
}

test_rerank_fails_when_scores_are_equal() {
  api_stub
  rerank_scores 0.5 0.5 0.5
  run bash "$check" rerank --url "$base" --model m
  assert_eq "$OUT" "FAIL rerank: every document got the same score"
}

test_asr_passes_when_expected_words_are_present() {
  api_stub
  printf 'RIFF' >"$TMP/clip.wav"
  printf '{"text":"The quick brown fox jumps over the lazy dog."}' >"$TMP/api/transcriptions.json"
  run bash "$check" asr --url "$base" --model whisper --audio "$TMP/clip.wav" --expect "the quick brown fox jumps over the lazy dog"
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$OUT" 'PASS asr: "The quick brown fox jumps over the lazy dog." in 2.00 s'
  assert_contains "$(calls curl)" "$(printf -- '-F\tfile=@%s/clip.wav\t--form-string\tmodel=whisper' "$TMP")"
  assert_contains "$(calls curl)" "$base/audio/transcriptions"
}

test_asr_fails_when_words_are_missing() {
  api_stub
  printf 'RIFF' >"$TMP/clip.wav"
  printf '{"text":"The quick brown cat."}' >"$TMP/api/transcriptions.json"
  run bash "$check" asr --url "$base" --model whisper --audio "$TMP/clip.wav" --expect "the quick brown fox jumps over the lazy dog"
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" 'FAIL asr: words missing from the transcript: fox jumps over lazy dog (heard: "The quick brown cat.")'
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/models/tests/check.test.sh`
Expected: código 1; a primeira linha é `  FAIL [test_asr_fails_when_words_are_missing]: exit code: got '127', want '1'` (na saída de erro, `check_asr: command not found`); os testes da Task 6 continuam passando.

- [ ] **Step 3: Acrescentar as funções a `infra/models/scripts/check.sh`, antes da última linha (`"check_$fn"`)**

Os vereditos saem de um `jq` só, como palavras (`count`, `sizes`, `zero`, `equal`, `top`, `ok`), e o shell decide a mensagem. Conteúdo exato:

```bash
check_embed() {
  jq -n --arg m "$model" '{model: $m, input: ["The cat sits on the mat.", "A cat is sitting on a mat.",
    "Quarterly revenue grew by eight percent."]}' >"$work/base.json"
  post_json "${route:-/embeddings}" "$work/base.json"
  local verdict near far
  verdict="$(jq -r 'def dot(a; b): [a, b] | transpose | map(.[0] * .[1]) | add;
    [(.data // []) | sort_by(.index)[] | .embedding] as $v
    | if ($v | length) != 3 then "count \($v | length)"
      elif ([$v[] | length] | unique | length) != 1 then "sizes"
      else ([range(0; 3) | select(all($v[.][]; . == 0))] | first // -1) as $zero
        | if $zero >= 0 then "zero \($zero + 1)"
          else (dot($v[0]; $v[0]) | sqrt) as $a | (dot($v[1]; $v[1]) | sqrt) as $b | (dot($v[2]; $v[2]) | sqrt) as $c
            | "ok \($v[0] | length) \(dot($v[0]; $v[1]) / ($a * $b)) \(dot($v[0]; $v[2]) / ($a * $c))"
          end
      end' "$work/body" 2>/dev/null)" || reject "the answer is not JSON: $(head -c 200 "$work/body")"
  # shellcheck disable=SC2086 # the verdict is a list of words on purpose
  set -- $verdict
  case "$1" in
    count) reject "expected 3 vectors, got $2" ;;
    sizes) reject "the vectors do not all have the same size" ;;
    zero) reject "vector $2 is all zeros" ;;
  esac
  if [ -n "$dimension" ] && [ "$2" != "$dimension" ]; then reject "dimension $2, expected $dimension"; fi
  near="$(awk -v x="$3" 'BEGIN { printf "%.3f", x }')"
  far="$(awk -v x="$4" 'BEGIN { printf "%.3f", x }')"
  awk -v a="$3" -v b="$4" 'BEGIN { exit !(a > b) }' ||
    reject "the unrelated text is as close as the similar one ($far >= $near)"
  pass "3 vectors of $2 dimensions; similar pair $near > unrelated pair $far"
}

check_rerank() {
  jq -n --arg m "$model" '{model: $m, query: "What is the capital of France?", documents: [
    "Bananas are rich in potassium and fiber.", "Paris is the capital and largest city of France.",
    "Mount Everest is the highest mountain on Earth."]}' >"$work/base.json"
  post_json "${route:-/rerank}" "$work/base.json"
  local verdict
  verdict="$(jq -r '[(.results // [])[] | {i: (.index // -1), s: .relevance_score}] as $r
    | if ($r | length) != 3 then "count \($r | length)"
      elif ([$r[].s] | unique | length) == 1 then "equal"
      else "top \($r | max_by(.s) | .i) \([$r | sort_by(.i)[] | .s | tostring] | join(","))"
      end' "$work/body" 2>/dev/null)" || reject "the answer is not JSON: $(head -c 200 "$work/body")"
  # shellcheck disable=SC2086 # the verdict is a list of words on purpose
  set -- $verdict
  case "$1" in
    count) reject "expected 3 results, got $2" ;;
    equal) reject "every document got the same score" ;;
  esac
  [ "$2" = 1 ] || reject "document $(($2 + 1)) ranked first; the relevant one is document 2 (scores: $3)"
  pass "the relevant document ranked first (scores: $3)"
}

# words TEXT: TEXT in lower case, with every character other than a-z and 0-9 turned into a space.
words() { printf '%s' "$1" | tr '[:upper:]' '[:lower:]' | tr -c 'a-z0-9' ' '; }

check_asr() {
  call "${route:-/audio/transcriptions}" -F "file=@$audio" --form-string "model=$model" --form-string "response_format=json"
  local text heard missing="" word
  text="$(jq -r '.text // empty' "$work/body")"
  heard=" $(words "$text" | tr -s ' ') "
  for word in $(words "$expect"); do
    case "$heard" in *" $word "*) ;; *) missing="$missing $word" ;; esac
  done
  if [ -n "$missing" ]; then reject "words missing from the transcript:$missing (heard: \"$text\")"; fi
  pass "\"$text\" in $seconds s"
}
```

- [ ] **Step 4: Run test to verify it passes**

Run: `bash infra/models/tests/run.sh`
Expected: `KIT TESTS PASS`.

- [ ] **Step 5: Commit**

```bash
git add infra/models
git commit -s -m "feat(models): add endpoint checks for embeddings, rerank and transcription"
```

---

### Task 8: Guias da receita "máquina única" e do servidor de transcrição

**Files:**
- Create: `infra/models/docs/ollama.md`, `infra/models/docs/lm-studio.md`, `infra/models/docs/llamacpp-metal.md`, `infra/models/docs/whisper.md`
- Test: `infra/models/tests/docs.test.sh`

**Interfaces:**
- Consumes: `check.sh` (Tasks 6 e 7), `fetch.sh` (Task 5), `sfm-models` (Tasks 4 e 5), `whisper/asr.yml` e as receitas llama.cpp (Task 3), `hosts/example.env` (Task 2); os presets do P04, pelo nome de tela e pelo id do catálogo (o do arquivo de bootstrap, `docs/ai/bootstrap.md`): **Ollama** (`ollama`, com `asr` que o teste de capacidade decide), **LM Studio** (`lmstudio`, sem `asr`), **llama.cpp** (`llamacpp`, sem `asr`), **OpenAI-compatible** (`openai-compatible`) e **whisper.cpp server** (`whispercpp`: URL sem `/v1`, saúde em `/health`, transcrição em `/v1/audio/transcriptions`).
- Produces: quatro guias em inglês, cada um com as seções `## Install`, `## Models`, `## Start`, `## Check` e `## Connect SFM`, nessa ordem; todo `check.sh <função>` e `sfm-models <comando> <função>` citado existe; todo link relativo resolve. A Task 9 e a Task 12 acrescentam testes a `docs.test.sh`.

Modelos recomendados da receita "máquina única" (spec §9.9), com o que "Fatos verificados" confirmou:

| Runtime | `chat` e `vision` | `embed` | `rerank` | `asr` |
|---|---|---|---|---|
| Ollama 0.40.17 | `qwen3.5:9b` (6,6 GB, com visão); 16 GB de memória: `qwen3.5:4b` | `qwen3-embedding:8b` (4,7 GB, 4096 dim.); 16 GB: `qwen3-embedding:4b` | via chat | servidor separado |
| LM Studio 0.4.28 | `lmstudio-community/Qwen3.5-9B-GGUF` `Q4_K_M` (ou `Qwen3.5-9B-MLX-4bit` no Apple Silicon) | `Qwen/Qwen3-Embedding-8B-GGUF` `Q4_K_M` | via chat | servidor separado |
| `llama-server` nativo (Metal) | `unsloth/Qwen3.5-9B-GGUF` `Q4_K_M` + `mmproj-F16.gguf` | `Qwen3-Embedding-8B-Q4_K_M.gguf` | `Qwen3-Reranker-8B-Q4_K_M.gguf` | `Qwen3-ASR-1.7B-Q8_0.gguf` + projetor |
| whisper.cpp (Docker) | — | — | — | `ggml-large-v3-turbo.bin` (GPU) ou `ggml-large-v3-turbo-q8_0.bin` (CPU) |

- [ ] **Step 1: Write the failing test**

`infra/models/tests/docs.test.sh` (as Tasks 9 e 12 acrescentam testes):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

guides="ollama.md lm-studio.md llamacpp-metal.md whisper.md"
markdown() { (cd "$KIT" && find . -name '*.md' | sed 's|^\./||' | sort); }

test_guides_have_the_required_sections() {
  local g h
  for g in $guides; do
    [ -f "$KIT/docs/$g" ] || { fail "missing docs/$g"; continue; }
    case "$(head -n 1 "$KIT/docs/$g")" in "# "?*) ;; *) fail "docs/$g must start with a '# ' title" ;; esac
    for h in "## Install" "## Models" "## Start" "## Check" "## Connect SFM"; do
      grep -qx "$h" "$KIT/docs/$g" || fail "docs/$g has no '$h' section"
    done
  done
}

test_guides_name_the_recommended_models() {
  assert_contains "$(cat "$KIT/docs/ollama.md")" "ollama pull qwen3.5:9b"
  assert_contains "$(cat "$KIT/docs/ollama.md")" "ollama pull qwen3-embedding:8b"
  assert_contains "$(cat "$KIT/docs/ollama.md")" "http://127.0.0.1:11434/v1"
  assert_contains "$(cat "$KIT/docs/lm-studio.md")" "lmstudio-community/Qwen3.5-9B-GGUF"
  assert_contains "$(cat "$KIT/docs/lm-studio.md")" "lms server start --port 1234"
  assert_contains "$(cat "$KIT/docs/llamacpp-metal.md")" "brew install llama.cpp"
  assert_contains "$(cat "$KIT/docs/llamacpp-metal.md")" "ggml-org/Qwen3-ASR-1.7B-GGUF"
  assert_contains "$(cat "$KIT/docs/whisper.md")" "ggml-large-v3-turbo.bin"
  assert_contains "$(cat "$KIT/docs/whisper.md")" "main-arm64-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec"
}

# The presets of SFM's AI layer (P04), by display name and catalog id, as the setup screen and the
# bootstrap file name them.
test_guides_name_the_sfm_presets() {
  assert_contains "$(cat "$KIT/docs/ollama.md")" "the **Ollama** preset (\`ollama\`)"
  assert_contains "$(cat "$KIT/docs/lm-studio.md")" "the **LM Studio** preset (\`lmstudio\`)"
  assert_contains "$(cat "$KIT/docs/llamacpp-metal.md")" "the **OpenAI-compatible** preset (\`openai-compatible\`)"
  assert_contains "$(cat "$KIT/docs/whisper.md")" "the **whisper.cpp server** preset (\`whispercpp\`) and the URL \`http://<host>:8003\`"
}

test_relative_links_resolve() {
  local md link dir
  for md in $(markdown); do
    dir="$(dirname "$KIT/$md")"
    for link in $(grep -o '](\([^)]*\))' "$KIT/$md" | sed 's/^](//; s/)$//'); do
      case "$link" in http://* | https://* | mailto:* | '#'*) continue ;; esac
      [ -e "$dir/${link%%#*}" ] || fail "$md links to a missing file: $link"
    done
  done
}

test_kit_commands_in_docs_are_real() {
  local md word
  for md in $(markdown); do
    for word in $(grep -o 'check\.sh [a-z]*' "$KIT/$md" | awk '{ print $2 }'); do
      case "$word" in chat | vision | embed | rerank | asr) ;; *) fail "$md: check.sh has no function '$word'" ;; esac
    done
    while read -r _ cmd fn; do
      [ -n "$cmd" ] || continue
      case "$cmd" in up | down | status | logs | pull) ;; *) fail "$md: sfm-models has no command '$cmd'" ;; esac
      case "$fn" in chat | embed | rerank | asr) ;; *) fail "$md: '$fn' is not a function (sfm-models $cmd $fn)" ;; esac
    done <<EOF
$(grep -o 'sfm-models [a-z][a-z]* [a-z][a-z]*' "$KIT/$md" || true)
EOF
  done
}

run_tests "$@"
```

- [ ] **Step 2: Run test to verify it fails**

Run: `chmod +x infra/models/tests/docs.test.sh && bash infra/models/tests/docs.test.sh`
Expected: código 1, começando por `  FAIL [test_guides_have_the_required_sections]: missing docs/ollama.md`.

- [ ] **Step 3: Escrever `infra/models/docs/ollama.md`**

Conteúdo exato:

````markdown
# Ollama: the single-machine recipe

Ollama serves `chat`, `vision` and `embed` on one machine, an Apple Silicon Mac included (it uses Metal there). It has no rerank route, so SFM reranks through the chat model ("rerank via chat"). Its OpenAI-compatible API documents `/v1/audio/transcriptions` for models that accept audio input, and SFM's Ollama preset offers `asr`, so the capability test tells whether the loaded model transcribes; this recipe, like SFM's single-machine recipe, takes transcription from a separate server, see [whisper.md](whisper.md). Tested with Ollama 0.40.17.

## Install

- macOS: `brew install ollama`, then `brew services start ollama`. The app from https://ollama.com/download works too.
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
````

- [ ] **Step 4: Escrever `infra/models/docs/lm-studio.md`**

Conteúdo exato:

````markdown
# LM Studio: the single-machine recipe

LM Studio serves `chat`, `vision` and `embed` through an OpenAI-compatible server, on macOS (Apple Silicon, with MLX or GGUF models), Windows and Linux. Like Ollama it has no rerank route, and it has no transcription route either: SFM reranks through the chat model, and transcription comes from [whisper.md](whisper.md). LM Studio is free but not open source; SFM only connects to it. Tested with LM Studio 0.4.28.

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
````

- [ ] **Step 5: Escrever `infra/models/docs/llamacpp-metal.md`**

Os comandos são os das receitas llama.cpp da Task 3, rodando nativos (o Docker no macOS não chega à GPU). Conteúdo exato:

````markdown
# llama.cpp on a Mac with Metal

Docker on macOS cannot reach the GPU, so on an Apple Silicon Mac the llama.cpp recipes run natively, with the same flags as the Compose files in [../llamacpp](../llamacpp). Each function is one `llama-server` on its kit port. This is also the Mac's fastest transcription server: `llama-server` answers `/v1/audio/transcriptions` with Qwen3-ASR. Tested with Homebrew's `llama.cpp` 1.0.0.

## Install

```bash
brew install llama.cpp
llama-server --version
```

## Models

[fetch.sh](../scripts/fetch.sh) downloads them without a token. Choose the models
that fit the Mac's available unified memory and validate them together before use.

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
````

- [ ] **Step 6: Escrever `infra/models/docs/whisper.md`**

O servidor do whisper.cpp não tem `/v1/models`; o preset `whispercpp` do P04 confere a saúde em `/health` e manda a transcrição para `/v1/audio/transcriptions`, a partir de uma URL sem `/v1` (ver "Pendências de interface"). Conteúdo exato:

````markdown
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
````

- [ ] **Step 7: Run test to verify it passes**

Run: `bash infra/models/tests/run.sh`
Expected: `KIT TESTS PASS`.

- [ ] **Step 8: Commit**

```bash
git add infra/models
git commit -s -m "docs(models): add single-machine and transcription server guides"
```

---

### Task 9: Procedimento de validação da topologia de referência e modelo de resultados

**Files:**
- Create: `infra/models/docs/reference-topology.md`, `infra/models/validation/results-template.md`
- Modify: `infra/models/tests/docs.test.sh` (acrescenta testes)

**Interfaces:**
- Consumes: `sfm-models` (Tasks 4 e 5), `check.sh` (Tasks 6 e 7), `inventory.sh` (Task 1), as variáveis das receitas (Tasks 2 e 3), os guias (Task 8).
- Produces:
  - `docs/reference-topology.md`: as quatro linhas da tabela da spec §15.2, cada uma com `### Path A`, `### Path B` e, nas linhas 1 a 3, `### Switch to path B when`; os critérios de aprovação, mensuráveis:

    | Critério | Regra |
    |---|---|
    | Carrega | `sfm-models status` mostra o contêiner saudável e o endpoint respondendo até 30 min depois do `up` (10 min para `embed`, `rerank` e `asr`); `sfm-models logs --tail 400` sem `out of memory`, `OutOfMemory`, `HIP error`, `not supported`, `Traceback` |
    | Saída estruturada (linha 1) | `check.sh chat` passa |
    | Visão (linha 1) | `check.sh vision` passa |
    | Velocidade (linha 1) | mediana de `tokens/s` das três rodadas de `check.sh chat`, sem raciocínio, ≥ 15 (`--min-tps 15`) |
    | Função (linhas 2 e 3) | `check.sh rerank`, `check.sh embed --dimension 4096` e `check.sh asr` passam |
    | Folga de memória | toda GPU da linha com ≥ 1024 MiB livres depois das verificações |

    Cada `check.sh` roda três vezes e só passa se as três passarem. Caminho A fica quando passa; senão `down`, caminho B, e as duas tentativas são registradas; se nenhum passar, a função fica sem host (`SFM_<F>_RUNTIME=`) e o dono é avisado. Nada que o kit não subiu é parado.
  - `validation/results-template.md`: cabeçalho (`- Date:`, `- Kit commit:`), uma seção `## Row N — …` por linha com os campos `- Campo:` a preencher, e a tabela `## Final topology` (função, host, runtime e variante, modelo, porta). As Tasks 10 e 11 copiam para `validation/reference-results.md`.

- [ ] **Step 1: Write the failing test**

Acrescente a `infra/models/tests/docs.test.sh`, antes da última linha:

```bash
test_reference_procedure_covers_every_row() {
  local doc="$KIT/docs/reference-topology.md" row
  for row in "## Row 1 — chat and vision on gpu-amd" "## Row 2 — rerank on gpu-amd, and asr in path B" \
    "## Row 3 — embed on gpu-intel, and asr when row 2 used path A" "## Row 4 — the single-machine recipe on the Mac"; do
    grep -qx "$row" "$doc" || fail "reference-topology.md has no '$row'"
  done
  grep -qx '## Pass criteria' "$doc" || fail "reference-topology.md has no '## Pass criteria'"
  assert_eq "$(grep -c '^### Path A$' "$doc")" 4 "a path A per row"
  assert_eq "$(grep -c '^### Path B$' "$doc")" 4 "a path B per row"
  assert_eq "$(grep -c '^### Switch to path B when$' "$doc")" 3 "rows 1 to 3 say when to switch"
}

test_pass_criteria_are_measurable() {
  local doc
  doc="$(cat "$KIT/docs/reference-topology.md" 2>/dev/null || true)"
  assert_contains "$doc" "within 30 minutes of \`sfm-models up\`"
  assert_contains "$doc" "--min-tps 15"
  assert_contains "$doc" "at least 1024 MiB free"
  assert_contains "$doc" "check.sh embed --dimension 4096"
  assert_contains "$doc" "all three runs print \`PASS\`"
}

test_results_template_has_every_field() {
  local tpl="$KIT/validation/results-template.md" field
  assert_eq "$(grep -c -F -- "- Path:" "$tpl")" 4 "a path field in every row"
  for field in "- Image (with digest):" "- Model (repository@revision, file):" \
    "- Loads (time to healthy, log lines of concern):" "- Decision (keep | switch to B | neither) and why:"; do
    assert_eq "$(grep -c -F -- "$field" "$tpl")" 3 "'$field' in rows 1 to 3"
  done
  assert_contains "$(cat "$tpl")" "- Tokens per second (median of the 3 chat runs):"
  assert_contains "$(cat "$tpl")" "## Final topology"
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/models/tests/docs.test.sh`
Expected: código 1; falham os três testes novos, a começar por `test_pass_criteria_are_measurable` (``text is missing: 'within 30 minutes of `sfm-models up`' not in:``, com o texto vazio, porque o procedimento ainda não existe).

- [ ] **Step 3: Escrever `infra/models/docs/reference-topology.md`**

Conteúdo exato. Os blocos de variáveis são os que as Tasks 10 e 11 põem nos arquivos dos hosts; tamanhos e commits são os de "Fatos verificados".

````markdown
# Reference topology: validation procedure

The reference recipe assigns AI functions to example hosts. Validate each row on your hardware: try path A first, then path B when path A misses a criterion. Copy [../validation/results-template.md](../validation/results-template.md) to `validation/reference-results.md` and fill one section per row as you go.

| Row | Host | GPUs | Functions | Path A | Path B |
|---|---|---|---|---|---|
| 1 | `ai-host-a` | GPU capacity for chat and vision | `chat` and `vision`: Qwen3.8-27B | vLLM ROCm, FP8 checkpoint, with tensor parallelism for multiple GPUs | llama.cpp ROCm, 6-bit GGUF and vision projector, with the split adapted to the assigned GPUs |
| 2 | `ai-host-a` | Separate GPU capacity for reranking and speech | `rerank`: Qwen3-Reranker-8B and `asr` in path B | vLLM ROCm, 16-bit; `asr` goes to row 3 | llama.cpp ROCm, 8-bit GGUF, and `asr` when both models fit |
| 3 | `ai-host-b` | GPU compatible with the selected embedding runtime | `embed`: Qwen3-Embedding-8B and `asr` when row 2 used path A | vLLM XPU, 16-bit, with Qwen3-ASR-1.7B when it fits | llama.cpp Vulkan, 8-bit GGUF, with Qwen3-ASR-1.7B GGUF when it fits |
| 4 | a Mac | Apple Silicon with enough unified memory for the example models | the single-machine recipe | Ollama ([ollama.md](ollama.md)) | LM Studio ([lm-studio.md](lm-studio.md)) |

## Before you start

1. Both host files exist (`hosts/ai-host-a.env`, `hosts/ai-host-b.env`) and both inventories (`hosts/ai-host-a.inventory`, `hosts/ai-host-b.inventory`) show `docker.user_can_run=yes`, `tools.curl=yes`, `tools.sha256sum=yes` and `disk.models_writable=yes`.
2. Use the container's GPU order from the `ai-host-a` inventory. Set `SFM_CHAT_GPUS`
   to the indices reserved for chat and vision. Set `SFM_RERANK_GPUS` and `SFM_ASR_GPUS`
   from the remaining capacity and leave room for the runtime.
3. Make the speech clip on the Mac, once:
   `say -o /tmp/sfm-asr.wav --file-format=WAVE --data-format=LEI16@16000 --channels=1 "The quick brown fox jumps over the lazy dog."`
4. Set `SFM_ENDPOINT_HOST` from each inventory to the address used by the client.
   Set `CHAT`, `RERANK`, `EMBED`, or `ASR` to the URL printed by the corresponding
   `sfm-models up` command, including the selected port. Refresh the URL after
   switching paths.
5. Leave existing services running. Choose free ports and check available GPU memory before starting each recipe.

## Pass criteria

A path passes a row when all of these hold. Run each `check.sh` three times; a check passes when all three runs print `PASS`.

1. **Loads.** `sfm-models status <function> <host>` shows the container healthy and the endpoint answering within 30 minutes of `sfm-models up` (10 minutes for `embed`, `rerank` and `asr`), and `sfm-models logs <function> <host> --tail 400` has none of: `out of memory`, `OutOfMemory`, `HIP error`, `not supported`, `Traceback`.
2. **Structured output** (row 1): `check.sh chat` passes.
3. **Vision** (row 1): `check.sh vision` passes.
4. **Speed** (row 1): the median `tokens/s` of the three `check.sh chat` runs, thinking off, is at least 15. `--min-tps 15` makes each run fail below that.
5. **Function** (rows 2 and 3): `check.sh rerank`, `check.sh embed --dimension 4096` and `check.sh asr` pass.
6. **Memory headroom.** After the checks, every GPU used has at least 1024 MiB
   free. Run `infra/models/scripts/inventory.sh "$AI_HOST_A"` or
   `infra/models/scripts/inventory.sh "$AI_HOST_B"` for the corresponding host.
   Read `gpu.N.vram_used_mib` and `gpu.N.vram_total_mib`. If sysfs does not expose
   the memory on the XPU host, repeat inventory check 8 (`torch.xpu.mem_get_info`).

Path A stays when it passes. Otherwise run `sfm-models down` for it, switch the host file to path B, and run the row again. Record both attempts. If neither path passes, leave the function unassigned in the host file (`SFM_<FUNCTION>_RUNTIME=`), record why, and tell the owner.

## Row 1 — chat and vision on gpu-amd

### Path A

`hosts/ai-host-a.env` as in [../hosts/example.env](../hosts/example.env), with
`SFM_CHAT_GPUS` set to the indices reserved for this model. Then:

```bash
infra/models/sfm-models pull chat ai-host-a
infra/models/sfm-models up chat ai-host-a
infra/models/sfm-models status chat ai-host-a
infra/models/sfm-models logs chat ai-host-a --tail 400
for i in 1 2 3; do infra/models/scripts/check.sh chat --url "${CHAT:?Use the URL printed by sfm-models up}" --model Qwen/Qwen3.8-27B-FP8 \
  --extra-body '{"chat_template_kwargs":{"enable_thinking":false}}' --min-tps 15; done
for i in 1 2 3; do infra/models/scripts/check.sh vision --url "${CHAT:?Use the URL printed by sfm-models up}" --model Qwen/Qwen3.8-27B-FP8 \
  --extra-body '{"chat_template_kwargs":{"enable_thinking":false}}'; done
```

### Switch to path B when

Any criterion fails. The likely ones: the FP8 checkpoint does not load on RDNA3 (`not supported` or a missing kernel in the logs), out of memory at 65536 tokens of context (first retry path A with `SFM_CHAT_CTX=32768`), vision errors, or less than 15 tokens/s.

### Path B

Replace the chat block of `hosts/ai-host-a.env` with the commented path B lines of the example (`SFM_CHAT_RUNTIME=llamacpp`, `SFM_CHAT_VARIANT=rocm`, the `unsloth/Qwen3.8-27B-GGUF` 6-bit file, `mmproj-F16.gguf`). When using two GPUs of the same capacity, `SFM_CHAT_SPLIT=1,1` is an example. Keep `SFM_CHAT_NAME`, and repeat the commands of path A. If the 6-bit file fails only on quality (the vision answer), try `Qwen3.8-27B-Q8_0.gguf` (29 GB) before giving up.

## Row 2 — rerank on gpu-amd, and asr in path B

### Path A

The rerank block of the example, `SFM_RERANK_GPUS` set to the GPU reserved for reranking. `asr` is not on this host in path A.

```bash
infra/models/sfm-models pull rerank ai-host-a
infra/models/sfm-models up rerank ai-host-a
infra/models/sfm-models status rerank ai-host-a
for i in 1 2 3; do infra/models/scripts/check.sh rerank --url "${RERANK:?Use the URL printed by sfm-models up}" --model Qwen/Qwen3-Reranker-8B; done
```

### Switch to path B when

A criterion fails, or row 3 cannot hold `asr` next to `embed`.

### Path B

Rerank on llama.cpp with the commented path B lines of the example (`Voodisss/Qwen3-Reranker-8B-GGUF-llama_cpp`, `Qwen3-Reranker-8B.Q8_0.gguf`), and `asr` on the same GPU:

```
SFM_ASR_RUNTIME=llamacpp
SFM_ASR_VARIANT=rocm
SFM_ASR_PORT=8003
SFM_ASR_REPO=ggml-org/Qwen3-ASR-1.7B-GGUF
SFM_ASR_REVISION=3b2c29585c2180452ccb14d3b6b58127f352400d
SFM_ASR_INCLUDE=Qwen3-ASR-1.7B-Q8_0.gguf mmproj-Qwen3-ASR-1.7B-Q8_0.gguf
SFM_ASR_MODEL=Qwen3-ASR-1.7B-GGUF/Qwen3-ASR-1.7B-Q8_0.gguf
SFM_ASR_MMPROJ=Qwen3-ASR-1.7B-GGUF/mmproj-Qwen3-ASR-1.7B-Q8_0.gguf
SFM_ASR_NAME=Qwen/Qwen3-ASR-1.7B
SFM_ASR_GPUS=2
```

`SFM_ASR_GPUS` can use the same GPU if both models fit. Pull and start `rerank`, then `asr`, and check both:

```bash
for i in 1 2 3; do infra/models/scripts/check.sh rerank --url "${RERANK:?Use the URL printed by sfm-models up}" --model Qwen/Qwen3-Reranker-8B; done
for i in 1 2 3; do infra/models/scripts/check.sh asr --url "${ASR:?Use the URL printed by sfm-models up}" --model Qwen/Qwen3-ASR-1.7B \
  --audio /tmp/sfm-asr.wav --expect "the quick brown fox jumps over the lazy dog"; done
```

If the community GGUF gives every document the same score, the conversion lacks the reranking head: report it and keep path A.

## Row 3 — embed on gpu-intel, and asr when row 2 used path A

### Path A

In `hosts/ai-host-b.env`, replace the two documentation addresses below with the
operator's confirmed SSH target and reachable endpoint from the inventory.

```
SFM_SSH_TARGET=sfm@192.0.2.20
SFM_ENDPOINT_HOST=192.0.2.20
SFM_MODELS_DIR=<a directory the inventory reports writable>
SFM_BIND=0.0.0.0
SFM_VIDEO_GID=<group.video_gid>
SFM_RENDER_GID=<group.render_gid>
SFM_CHAT_RUNTIME=
SFM_RERANK_RUNTIME=
SFM_EMBED_RUNTIME=vllm
SFM_EMBED_VARIANT=intel
SFM_EMBED_PORT=8001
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
SFM_ASR_PORT=8003
SFM_ASR_REPO=Qwen/Qwen3-ASR-1.7B
SFM_ASR_REVISION=7278e1e70fe206f11671096ffdd38061171dd6e5
SFM_ASR_MODEL=Qwen3-ASR-1.7B
SFM_ASR_NAME=Qwen/Qwen3-ASR-1.7B
SFM_ASR_GPUS=0
SFM_ASR_GPU_MEMORY=0.20
SFM_ASR_EXTRA_ARGS=--enforce-eager
```

The example fractions add up to 0.90 of the GPU's memory. Check available memory and
leave room for the two models and runtime overhead. If they do not fit, run embeddings
first and validate speech on another host or with a smaller model.

```bash
infra/models/sfm-models pull embed ai-host-b
infra/models/sfm-models up embed ai-host-b
for i in 1 2 3; do infra/models/scripts/check.sh embed --url "${EMBED:?Use the URL printed by sfm-models up}" --model Qwen/Qwen3-Embedding-8B --dimension 4096; done
infra/models/sfm-models pull asr ai-host-b
infra/models/sfm-models up asr ai-host-b
for i in 1 2 3; do infra/models/scripts/check.sh asr --url "${ASR:?Use the URL printed by sfm-models up}" --model Qwen/Qwen3-ASR-1.7B \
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

Follow [lm-studio.md](lm-studio.md) the same way, with Ollama stopped (`brew services stop ollama`). Path B is not a fallback here: run it too, so both guides are proven.

## Record

Fill `validation/reference-results.md` from [../validation/results-template.md](../validation/results-template.md): one section per row, every field, both paths when both ran. Use the host aliases, never addresses. When a path needed a different image, write the image and the reason.
````

- [ ] **Step 4: Escrever `infra/models/validation/results-template.md`**

Conteúdo exato:

````markdown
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
````

- [ ] **Step 5: Run test to verify it passes**

Run: `bash infra/models/tests/run.sh`
Expected: `KIT TESTS PASS`.

- [ ] **Step 6: Commit**

```bash
git add infra/models
git commit -s -m "docs(models): add the reference topology validation procedure"
```

---

### Task 10: Validação no `ai-host-a` — linhas 1 e 2 da topologia de referência

**Files:**
- Create: `infra/models/tests/results.test.sh`, `infra/models/validation/reference-results.md`
- Create (fora do git): `infra/models/hosts/ai-host-a.env`

**Interfaces:**
- Consumes: o registro `hosts/ai-host-a.inventory` (Task 1: alvo SSH, GIDs, ordem das GPUs, portas livres, diretório de modelos gravável); `sfm-models` (Tasks 4 e 5); `check.sh` (Tasks 6 e 7); `inventory.sh` (Task 1); `docs/reference-topology.md` e `validation/results-template.md` (Task 9).
- Produces:
  - `hosts/ai-host-a.env` com o caminho que passou em cada linha (fica fora do git; `.gitignore` do P01).
  - `validation/reference-results.md` com o cabeçalho e as seções das linhas 1 e 2 preenchidas, só com apelidos de host.
  - `tests/results.test.sh`, com `section TITLE` (as linhas de uma seção `## TITLE`; `""` é o trecho antes da primeira seção) e `filled TEXT WHERE` (todo campo `- Campo:` tem valor, `Path` é `A` ou `B`, a decisão começa por `keep`, `switch to B` ou `neither`), que a Task 11 reaproveita.

Use portas livres para a validação e deixe os serviços existentes em execução.

- [ ] **Step 1: Write the failing test**

`infra/models/tests/results.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"
# validation/reference-results.md is filled by hand on the real hardware (docs/reference-topology.md).

results="$KIT/validation/reference-results.md"

# section TITLE: the lines of the "## TITLE" section, without its heading; "" is the part before
# the first section.
section() {
  if [ -z "$1" ]; then awk '/^## / { exit } { print }' "$results"; return; fi
  awk -v t="## $1" '$0 == t { on = 1; next } /^## / { on = 0 } on' "$results"
}

# filled TEXT WHERE: every "- Field:" line of TEXT has a value, Path is A or B, and the decision
# starts with one of its three choices.
filled() {
  local line field value seen=0
  while IFS= read -r line; do
    case "$line" in "- "*:*) ;; *) continue ;; esac
    seen=1
    field="${line%%:*}"
    field="${field#- }"
    value="$(printf '%s' "${line#*:}" | sed 's/^ *//; s/ *$//')"
    if [ -z "$value" ]; then fail "$2: '$field' is empty"; continue; fi
    case "$field" in
      Path) case "$value" in A | B | "A (Ollama)" | "B (LM Studio)") ;; *) fail "$2: Path is '$value', want A or B" ;; esac ;;
      "Decision (keep | switch to B | neither) and why")
        case "$value" in keep* | "switch to B"* | neither*) ;; *) fail "$2: the decision must start with keep, switch to B or neither" ;; esac ;;
    esac
  done <<EOT
$1
EOT
  [ "$seen" -eq 1 ] || fail "$2: no field found"
}

test_results_file_exists() {
  [ -f "$results" ] || fail "missing infra/models/validation/reference-results.md (copy validation/results-template.md)"
}

test_results_header_is_filled() {
  [ -f "$results" ] || return 0
  filled "$(section "")" "header"
}

test_ai_host_a_rows_are_filled() {
  [ -f "$results" ] || return 0
  filled "$(section "Row 1 — chat and vision on gpu-amd")" "row 1"
  filled "$(section "Row 2 — rerank on gpu-amd, and asr in path B")" "row 2"
}

run_tests "$@"
```

- [ ] **Step 2: Run test to verify it fails**

Run: `chmod +x infra/models/tests/results.test.sh && bash infra/models/tests/results.test.sh`
Expected: código 1 e `  FAIL [test_results_file_exists]: missing infra/models/validation/reference-results.md (copy validation/results-template.md)`.

- [ ] **Step 3: Escrever o arquivo do host `ai-host-a`**

```bash
cp infra/models/hosts/example.env infra/models/hosts/ai-host-a.env
```

Preencha `SFM_SSH_TARGET` com o alvo confirmado no Step 9 da Task 1 e `SFM_ENDPOINT_HOST`
com o endereço real que os clientes usam. Use `SFM_MODELS_DIR`, `SFM_VIDEO_GID` e
`SFM_RENDER_GID` do inventário. Defina `SFM_CHAT_GPUS` e `SFM_RERANK_GPUS` pelos índices
das GPUs reservadas, com base na memória disponível. Se `8000` ou `8002` estiverem
ocupadas por outro projeto, ajuste `SFM_CHAT_PORT` ou `SFM_RERANK_PORT`.

Run: `bash infra/models/scripts/validate-recipes.sh infra/models/hosts/ai-host-a.env | tail -n 3 && git status --short infra/models/hosts`
Expected: `ok   vllm/chat.yml [amd] ai-host-a.env`, `ok   vllm/rerank.yml [amd] ai-host-a.env`, `RECIPES OK`, e nenhuma linha do `git status` (o arquivo é ignorado).

- [ ] **Step 4: Preparar o registro**

```bash
cp infra/models/validation/results-template.md infra/models/validation/reference-results.md
git rev-parse --short HEAD
```

Preencha `- Date:` com a data de hoje e `- Kit commit:` com o hash impresso. Faça a seção "Before you start" de `docs/reference-topology.md` (o clipe de fala e as variáveis `AMD` e `INTEL`; `INTEL` só será usada na Task 11).

- [ ] **Step 5: Linha 1, caminho A — `chat` e `vision` no vLLM ROCm com o FP8**

Siga "Row 1 → Path A" do procedimento. Saídas esperadas:

- `infra/models/sfm-models pull chat ai-host-a --dry-run` → primeira linha `fetch: Qwen/Qwen3.8-27B-FP8 at commit c3a462cc3d38cf351f3b26cbd763469eeb74ef81: 81 files, 30890041705 bytes, into <SFM_MODELS_DIR>/Qwen3.8-27B-FP8 on <alvo>`, depois 81 linhas `fetch: would get …`.
- `infra/models/sfm-models pull chat ai-host-a` → o `docker compose pull` da imagem e as linhas `fetch: ok …`; última linha `fetch: done: <SFM_MODELS_DIR>/Qwen3.8-27B-FP8`. Se cair no meio, rode de novo: retoma.
- `infra/models/sfm-models up chat ai-host-a` → mensagem com o endpoint configurado,
  modelo `Qwen/Qwen3.8-27B-FP8` e a dica de `logs`.
- `for i in $(seq 30); do infra/models/sfm-models status chat ai-host-a && break; sleep 60; done`
  → em até 30 minutos, `sfm-chat Up … (healthy)` com o endpoint informado pelo script
  e o modelo `Qwen/Qwen3.8-27B-FP8`.
- `infra/models/sfm-models logs chat ai-host-a --tail 400 | grep -i -E 'out of memory|OutOfMemory|HIP error|not supported|Traceback'` → nenhuma linha.
- Os dois laços de `check.sh` do procedimento → seis linhas, três `PASS chat: JSON schema reply {"city":"Paris",…} in <s> s, <t> tokens/s` (anote os três `tokens/s`; a mediana precisa ser ≥ 15) e três `PASS vision: read <número> from the test image in <s> s`.
- `infra/models/scripts/inventory.sh --ports 8000 "$AI_HOST_A" | grep -E '^gpu\.[0-9]+\.vram_(used|total)_mib='`
  → para cada GPU usada, `vram_total_mib - vram_used_mib` ≥ 1024.

Preencha a seção da linha 1. Para obter o digest da imagem de referência, rode
`ssh -o BatchMode=yes "$AI_HOST_A" "docker image inspect --format '{{index .RepoDigests 0}}' vllm/vllm-openai-rocm:v0.34.0"`.

Se o log mostrar `HIP error` ou `not supported` (o FP8 ou um kernel sem suporte em `gfx1100`), tente uma vez a imagem RDNA da AMD antes do caminho B: acrescente `SFM_VLLM_IMAGE_AMD=rocm/vllm:rocm7.14.1_rdna_ubuntu24.04_py3.14_pytorch_2.11_vllm_0.23.0` ao `ai-host-a.env` e rode `down`, `pull`, `up` e as verificações de novo (a receita já fixa o entrypoint que essa imagem não tem; a documentação do vLLM chama as imagens `rocm/vllm` de descontinuadas, por isso não é o padrão). Registre a imagem e o motivo.

- [ ] **Step 6: Linha 1, caminho B, só se o A reprovou**

`infra/models/sfm-models down chat ai-host-a`; no `ai-host-a.env`, troque o bloco do `chat` pelas linhas comentadas do caminho B (mantendo `SFM_CHAT_NAME`, `SFM_CHAT_GPUS` e `SFM_CHAT_CTX`) e repita o Step 5. O `pull --dry-run` agora diz `fetch: unsloth/Qwen3.8-27B-GGUF at commit 4af51b3542f775b0a8e4b310bfb3f17e01c306c9: 2 files, 22908048992 bytes, into <SFM_MODELS_DIR>/Qwen3.8-27B-GGUF on <alvo>`, e o `validate-recipes.sh` do Step 3 imprime `ok   llamacpp/chat.yml [rocm] ai-host-a.env`. Registre as duas tentativas na seção da linha 1, uma cópia do bloco para cada caminho.

- [ ] **Step 7: Linha 2, caminho A — `rerank` no vLLM ROCm em 16 bits**

Siga "Row 2 → Path A". `pull rerank ai-host-a --dry-run` → `fetch: Qwen/Qwen3-Reranker-8B at commit 77d193c791ed757ca307ee72715aa132723da912: 19 files, 16393071729 bytes, into <SFM_MODELS_DIR>/Qwen3-Reranker-8B on <alvo>`; `status rerank ai-host-a` em até 10 minutos; três `PASS rerank: the relevant document ranked first (scores: …)`; folga ≥ 1024 MiB na GPU usada. Preencha a seção da linha 2.

Se reprovar, faça "Row 2 → Path B" (rerank no llama.cpp com `Qwen3-Reranker-8B.Q8_0.gguf`, `fetch: Voodisss/Qwen3-Reranker-8B-GGUF-llama_cpp at commit 646e3a1fc04936cab940ad02e18ee6b14af46263: 1 files, 8047134304 bytes, …`, e `asr` na mesma placa, `fetch: ggml-org/Qwen3-ASR-1.7B-GGUF at commit 3b2c29585c2180452ccb14d3b6b58127f352400d: 2 files, 2520744608 bytes, …`), com três `PASS rerank` e três `PASS asr: "The quick brown fox jumps over the lazy dog." in <s> s` (pontuação e maiúsculas podem variar; o que conta é o `PASS`). Nesse caso a linha 3 da Task 11 roda sem o bloco do `asr`.

- [ ] **Step 8: Run test to verify it passes**

Run: `bash infra/models/tests/results.test.sh && bash infra/models/tests/run.sh`
Expected: `PASS` e `KIT TESTS PASS` (o `headers.test.sh` reprova o registro se ele tiver um endereço `192.168.*`: use os apelidos).

- [ ] **Step 9: Commit**

```bash
git add infra/models/tests/results.test.sh infra/models/validation/reference-results.md
git commit -s -m "docs(models): record reference topology results for ai-host-a"
```

---

### Task 11: Validação no `ai-host-b` e no Mac — linhas 3 e 4 e topologia final

**Files:**
- Modify: `infra/models/tests/results.test.sh` (acrescenta testes), `infra/models/validation/reference-results.md`
- Create (fora do git): `infra/models/hosts/ai-host-b.env`, `infra/models/hosts/mac.env`

**Interfaces:**
- Consumes: `section` e `filled` de `tests/results.test.sh` e o registro das linhas 1 e 2 (Task 10); `hosts/ai-host-b.inventory` (Task 1); os guias da Task 8; o procedimento da Task 9.
- Produces: `validation/reference-results.md` completo (linhas 3 e 4 e a tabela `## Final topology`), que é a topologia que o P04 e a documentação de instalação usam; `hosts/ai-host-b.env` e `hosts/mac.env`, fora do git.

Verifique a memória disponível em `ai-host-b` e deixe os serviços existentes em execução.

- [ ] **Step 1: Write the failing test**

Acrescente a `infra/models/tests/results.test.sh`, antes da última linha:

```bash
test_ai_host_b_and_mac_rows_are_filled() {
  [ -f "$results" ] || return 0
  filled "$(section "Row 3 — embed on gpu-intel, and asr when row 2 used path A")" "row 3"
  filled "$(section "Row 4 — the single-machine recipe on the Mac")" "row 4"
}

test_final_topology_is_filled() {
  [ -f "$results" ] || return 0
  local rows line
  rows="$(section "Final topology" | grep '^|' | grep -v '^|-' | sed -n '2,$p' || true)"
  assert_eq "$(printf '%s\n' "$rows" | awk -F'|' '{ gsub(/^ +| +$/, "", $2); print $2 }' | tr '\n' ';')" \
    "chat and vision;embed;rerank;asr;" "the functions of the final topology"
  while IFS= read -r line; do
    case "$line" in *"| |"* | *"|  |"*) fail "the final topology has an empty cell: $line" ;; esac
  done <<EOT
$rows
EOT
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/models/tests/results.test.sh`
Expected: código 1; a primeira linha é `  FAIL [test_final_topology_is_filled]: the final topology has an empty cell: | chat and vision | | | | |`, e `test_ai_host_b_and_mac_rows_are_filled` reprova `row 3: Path is 'A | B', want A or B`, `row 4: Path is 'A (Ollama) | B (LM Studio)', want A or B` e os campos vazios das linhas 3 e 4.

- [ ] **Step 3: Acesso por chave ao `ai-host-b`**

Se o acesso por chave a `ai-host-b` ainda não foi verificado, execute os Steps 9 a 11 da Task 1 para esse host. Se o acesso falhar, pare e peça ao administrador que instale a chave pública para a conta escolhida.

- [ ] **Step 4: Escrever o arquivo do host `ai-host-b`**

Crie `infra/models/hosts/ai-host-b.env` com o bloco “Row 3 → Path A” do procedimento.
Use o alvo SSH e o endereço acessível do inventário para preencher `SFM_SSH_TARGET` e
`SFM_ENDPOINT_HOST`. Se a Task 10 levou a linha 2 para o caminho B, tire o bloco do `asr`
e use `SFM_EMBED_GPU_MEMORY=0.90`. Escolha portas livres para `embed` e `asr`.

Run: `bash infra/models/scripts/validate-recipes.sh infra/models/hosts/ai-host-b.env | tail -n 3`
Expected: `ok   vllm/embed.yml [intel] ai-host-b.env`, `ok   vllm/asr.yml [intel] ai-host-b.env` e `RECIPES OK` (sem o `asr`, só a primeira linha e `RECIPES OK`).

- [ ] **Step 5: Memória livre no Arc**

Rode o check 8 do Step 11 da Task 1. Confirme `True`, o nome da GPU e a memória livre.
Se os dois modelos e o runtime não couberem, comece só com `embed`, ajuste
`SFM_EMBED_GPU_MEMORY` à memória disponível e registre a limitação.

- [ ] **Step 6: Linha 3, caminho A — `embed` e `asr` no vLLM XPU**

Siga "Row 3 → Path A". Saídas esperadas:

- `infra/models/sfm-models pull embed ai-host-b --dry-run` → `fetch: Qwen/Qwen3-Embedding-8B at commit 1d8ad4ca9b3dd8059ad90a75d4983776a23d44af: 17 files, 15150575778 bytes, into <SFM_MODELS_DIR>/Qwen3-Embedding-8B on <alvo>`.
- `status embed ai-host-b` em até 10 minutos → o endpoint configurado informa o modelo
  `Qwen/Qwen3-Embedding-8B`. Três `PASS embed` com vetores de 4096 dimensões e maior
  similaridade para o par relacionado.
- `infra/models/sfm-models pull asr ai-host-b --dry-run` → `fetch: Qwen/Qwen3-ASR-1.7B at commit 7278e1e70fe206f11671096ffdd38061171dd6e5: 12 files, 4703114308 bytes, into <SFM_MODELS_DIR>/Qwen3-ASR-1.7B on <alvo>`; `status asr ai-host-b` em até 10 minutos; três `PASS asr: "…" in <s> s`.
- Repita o check 8 e registre a memória livre. A aprovação exige a folga de
  1024 MiB por GPU definida no procedimento.

Preencha a seção da linha 3. Se reprovar, `down` das duas funções e "Row 3 → Path B" (llama.cpp Vulkan: `fetch: Qwen/Qwen3-Embedding-8B-GGUF at commit 69d0e58a13e463cd99a9b83e3f5fee7c10265fab: 1 files, 8047105824 bytes, …`; o `asr`, quando fica neste host, como na linha 2 caminho B com `SFM_ASR_VARIANT=vulkan`), e registre as duas tentativas.

- [ ] **Step 7: Se o `asr` não coube no `ai-host-b`**

E a linha 2 ficou no caminho A: no `ai-host-a`, faça "Row 2 → Path B" inteiro (`down rerank ai-host-a`, o rerank em GGUF de 8 bits e o `asr` na GPU reservada), com as verificações e o registro da Task 10, Step 7. Acrescente o novo bloco à seção da linha 2 (a decisão do bloco A passa a ser `switch to B: asr did not fit on ai-host-b`).

- [ ] **Step 8: Linha 4 — a receita "máquina única" no Mac**

Sem `sfm-models`: tudo nativo no Mac, seguindo os guias.

1. Caminho A: `docs/ollama.md` inteiro (Install, Models, Start, Check). Expected: três `PASS chat`, três `PASS vision` e três `PASS embed: 3 vectors of 4096 dimensions; …`.
2. Transcrição pelo `llama-server`: em `docs/llamacpp-metal.md`, `brew install llama.cpp`, o último `fetch.sh` (Qwen3-ASR), o último `llama-server` e o último `check.sh`. Expected: `fetch: ggml-org/Qwen3-ASR-1.7B-GGUF at commit 3b2c29585c2180452ccb14d3b6b58127f352400d: 2 files, 2520744608 bytes, into <HOME>/sfm-models/Qwen3-ASR-1.7B-GGUF` e três `PASS asr`.
3. Transcrição pelo whisper.cpp em Docker: `docs/whisper.md`, parágrafo do Mac, com `SFM_ASR_PORT=8013` em `hosts/mac.env`; o `check.sh asr` contra `http://127.0.0.1:8013/v1`. Expected: `curl -fsS http://127.0.0.1:8013/health` imprime `{"status":"ok"}` e três `PASS asr`.
4. Caminho B: pare a instância do Ollama iniciada para a validação (`brew services stop ollama`, ou Ctrl-C no `ollama serve`) e siga `docs/lm-studio.md` inteiro. Expected: três `PASS` de `chat`, `vision` e `embed`. Se `lms ls` mostrar chaves diferentes de `qwen3.5-9b` e `qwen3-embedding-8b`, use as dele e corrija o guia no mesmo commit.

Registre a linha 4 com um bloco por caminho (`Path: A (Ollama)` e `Path: B (LM Studio)`), com os `tokens/s` sem limite mínimo. Ao terminar, pare o que subiu no Mac: `docker compose -f infra/models/whisper/asr.yml --env-file infra/models/hosts/mac.env --profile cpu down`, o `llama-server` e o LM Studio (`lms server stop` e `lms unload --all`).

- [ ] **Step 9: Topologia final**

Preencha a tabela `## Final topology`: para cada função, o host (apelido), runtime e variante, modelo e porta que ficaram. Uma função sem caminho aprovado leva `unassigned` nas quatro células e o motivo na seção da linha; avise o dono.

- [ ] **Step 10: Run test to verify it passes**

Run: `bash infra/models/tests/results.test.sh && bash infra/models/tests/run.sh`
Expected: `PASS` e `KIT TESTS PASS`.

- [ ] **Step 11: Commit**

```bash
git add infra/models/tests/results.test.sh infra/models/validation/reference-results.md infra/models/docs
git commit -s -m "docs(models): record reference topology results for ai-host-b and the Mac"
```

---

### Task 12: README do kit, alvos `make`, CI `infra` e passo do `smoke.sh`

**Files:**
- Create: `infra/models/README.md`, `.github/workflows/infra.yml`
- Modify: `Makefile`, `README.md`, `CONTRIBUTING.md`, `infra/README.md`, `infra/scripts/smoke.sh`, `infra/models/tests/docs.test.sh` (acrescenta um teste)

**Interfaces:**
- Consumes: todo o kit (Tasks 1 a 11); do P01, o `Makefile` da raiz com `ci`, `compose-config`, `actionlint` e `smoke` (P01, Tasks 9 e 10), o `smoke.sh` com `root` e `fail` (P01, Task 9) e a lista de alvos do `CONTRIBUTING.md` (P01, Task 10).
- Produces:
  - `make models-test` (`bash infra/models/tests/run.sh`), `make models-compose-config` (`bash infra/models/scripts/validate-recipes.sh`), `make models-shellcheck` (`$(SHELLCHECK) -S warning -x` nos scripts do kit, com `SHELLCHECK ?= shellcheck`).
  - `make ci` com `models-compose-config` e `models-test` logo depois de `compose-config`.
  - Workflow `infra` (spec §15.4), job `models`: as receitas, o ShellCheck v0.11.0 pela imagem fixada e os testes do kit, em todo push para `main` e pull request que mexa em `infra/**`, `Makefile` ou no próprio workflow.
  - Passo `P03-1` do `smoke.sh`: as receitas do kit renderizam com o Compose que roda a pilha.

- [ ] **Step 1: Write the failing test**

Acrescente a `infra/models/tests/docs.test.sh`, antes da última linha:

```bash
test_kit_readme_links_every_tool_and_guide() {
  local readme="$KIT/README.md" item
  [ -f "$readme" ] || { fail "missing infra/models/README.md"; return; }
  for item in sfm-models scripts/inventory.sh scripts/fetch.sh scripts/check.sh scripts/validate-recipes.sh \
    hosts/example.env vllm llamacpp whisper/asr.yml; do
    grep -qF "]($item)" "$readme" || fail "README.md does not link $item"
  done
  for item in $(cd "$KIT/docs" && ls ./*.md | sed 's|^\./||'); do
    grep -qF "](docs/$item)" "$readme" || fail "README.md does not link docs/$item"
  done
  assert_contains "$(cat "$readme")" 'Default ports: `chat` 8000, `embed` 8001, `rerank` 8002, `asr` 8003.'
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/models/tests/docs.test.sh`
Expected: código 1 e `  FAIL [test_kit_readme_links_every_tool_and_guide]: missing infra/models/README.md`.

- [ ] **Step 3: Escrever `infra/models/README.md`**

Conteúdo exato:

````markdown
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
4. Models and images: `infra/models/sfm-models pull chat gpu1`.
5. Start and watch: `infra/models/sfm-models up chat gpu1`, then `status` and `logs` the same way.
6. Check: `infra/models/scripts/check.sh chat --url http://<host>:8000/v1`.

## Rules the kit keeps

- `sfm-models up` refuses a port that anything else holds, and the kit only ever starts or stops its own Compose projects: `sfm-chat`, `sfm-embed`, `sfm-rerank`, `sfm-asr`.
- Model containers read the models from a read-only mount and need no network: `HF_HUB_OFFLINE=1`, vLLM usage statistics off.
- `check.sh` takes an API key only through the name of an environment variable (`--key-env`), never on the command line.
- Images are pinned to versions; change them only through the `SFM_*_IMAGE_*` variables of a host file.

## Development

`make models-test` runs the kit's tests (stubs instead of hosts, GPUs and network), `make models-compose-config` renders every recipe, and `make models-shellcheck` lints the scripts.
````

Run: `bash infra/models/tests/run.sh`
Expected: `KIT TESTS PASS`.

- [ ] **Step 4: Acrescentar os alvos ao `Makefile` da raiz**

Ao fim do arquivo:

```make
# Local AI kit (infra/models)
SHELLCHECK ?= shellcheck
MODELS_SCRIPTS := infra/models/sfm-models infra/models/scripts/*.sh infra/models/tests/*.sh

.PHONY: models-test models-compose-config models-shellcheck

models-test:
	bash infra/models/tests/run.sh

models-compose-config:
	bash infra/models/scripts/validate-recipes.sh

# Errors and warnings only: the test stubs keep bash code in single quotes on purpose (SC2016, info).
models-shellcheck:
	$(SHELLCHECK) -S warning -x $(MODELS_SCRIPTS)
```

Na regra `ci`, acrescente `models-compose-config models-test` logo depois de `compose-config` (com só o P01 integrado, a linha fica `ci: check-headers server-check-generated server-lint server-license-check server-test compose-config models-compose-config models-test actionlint smoke`).

- [ ] **Step 5: Criar `.github/workflows/infra.yml`**

Conteúdo exato. O ShellCheck roda pela imagem fixada, não pelo do runner, para que local e CI deem o mesmo resultado:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: infra
on:
  push:
    branches: [main]
    paths: ["infra/**", "Makefile", ".github/workflows/infra.yml"]
  pull_request:
    paths: ["infra/**", "Makefile", ".github/workflows/infra.yml"]
permissions:
  contents: read
jobs:
  models:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - run: make models-compose-config
      - run: make models-shellcheck SHELLCHECK="docker run --rm -v $PWD:/mnt -w /mnt koalaman/shellcheck:v0.11.0"
      - run: make models-test
```

- [ ] **Step 6: Acrescentar o passo do kit ao `infra/scripts/smoke.sh`**

Logo antes da linha `echo "SMOKE PASS"`. O rótulo `P03-1`, em vez de um número, não colide com os passos que outros planos acrescentam:

```bash
echo "P03-1. local AI kit: every recipe renders for every GPU variant"
bash "$root/infra/models/scripts/validate-recipes.sh" >/dev/null || fail "infra/models recipes do not render"
```

- [ ] **Step 7: Atualizar `README.md`, `infra/README.md` e `CONTRIBUTING.md`**

Todos em inglês:

- `README.md`: uma seção `## Local AI models` depois do "Quick start": "SFM talks to any OpenAI-compatible endpoint. To run the models on your own GPUs (vLLM or llama.cpp on NVIDIA, AMD or Intel), or with Ollama or LM Studio on a single machine, see [infra/models](infra/models/README.md)."
- `infra/README.md`: a frase sobre `models/` passa a ser "`models/`: the local AI kit, recipes and tools to run SFM's AI functions on your own GPUs; see [models/README.md](models/README.md)."
- `CONTRIBUTING.md`, na lista de alvos `make`: `models-test` (the local AI kit's tests, with stubs instead of hosts, GPUs and network), `models-compose-config` (renders every recipe for every GPU variant) e `models-shellcheck` (ShellCheck at warning level; without a local `shellcheck`, run it as `make models-shellcheck SHELLCHECK="docker run --rm -v $PWD:/mnt -w /mnt koalaman/shellcheck:v0.11.0"`); e a regra: "Host files and inventories under `infra/models/hosts/` stay out of git, and the kit reaches hosts by SSH key only: never add a password anywhere."

- [ ] **Step 8: Rodar o ShellCheck e corrigir o que ele apontar**

Run: `make models-shellcheck` (sem `shellcheck` local: `make models-shellcheck SHELLCHECK="docker run --rm -v $PWD:/mnt -w /mnt koalaman/shellcheck:v0.11.0"`)
Expected: código 0 e nenhuma saída. O ShellCheck não pôde rodar durante a escrita deste plano: corrija no código o que ele apontar, sem `disable` para o arquivo inteiro e com um comentário na própria linha de cada `# shellcheck disable=` que acrescentar, e rode `bash infra/models/tests/run.sh` de novo.

- [ ] **Step 9: Run the full local gate**

Run: `git add -A && make ci`
Expected: código 0; a saída tem `RECIPES OK`, `KIT TESTS PASS` e, no `smoke`, a linha `P03-1. local AI kit: every recipe renders for every GPU variant`; o `actionlint` não acusa nada; a última linha é `SMOKE PASS`.

- [ ] **Step 10: Commit**

```bash
git add -A
git commit -s -m "ci(models): validate, lint and test the local AI kit"
```

---

## Pendências de interface

- **Saúde de um servidor whisper.cpp no P04.** Resolvida pelo P04 (Task 4 e pendência 11 dele): a verificação de saúde é configurável por preset, e o preset `whispercpp` (nível 2, `http://localhost:8003`, saúde em `/health`, transcrição em `/v1/audio/transcriptions`) é o que o guia `whisper.md` manda usar (Task 8).
- **Ollama e transcrição.** Resolvida: a spec (§4 e a tabela do §9.4) foi corrigida e o preset `ollama` do P04 oferece `asr`, com o teste de capacidade decidindo; os guias dizem isso, e a receita "máquina única" continua com o servidor de transcrição separado, como a spec §9.9 e o `docs/ai/examples/single-machine.yaml` do P04 (Task 8).
- **Arquivos do P01 que este plano altera.** O contrato só diz que cada plano estende o `smoke.sh`; este plano também acrescenta `infra/models/hosts/*.inventory` ao `.gitignore`, os alvos `models-*` ao `Makefile` e `models-compose-config models-test` à regra `ci`.
- **Workflow `infra`.** Resolvida pelo contrato §5, que dá ao P03 o `.github/workflows/infra.yml` (spec §15.4); este plano o cria, só com o job `models`, e outro plano que precise de verificações de infra acrescenta um job a ele.
- **Rótulo do passo do `smoke.sh`.** O contrato pede passos numerados; este plano usa `P03-1`, porque o número livre depende de quais planos já foram integrados (o P06 faz o mesmo com `P06-N`).
- **Instância de vLLM preexistente.** Execute o `embed` em um contêiner separado numa porta livre, normalmente 8001. Se faltar memória para os dois contêineres, use uma configuração compatível com a memória disponível (Task 11, Step 5).

## Fora do escopo

- Qualquer mudança no servidor (`server/`, presets, verificação de saúde): P04.
- Serviço novo em `infra/compose/docker-compose.yml`: o contrato (§3.5) não dá nenhum ao P03; os modelos rodam nos hosts de GPU, fora da pilha do SFM, e a Task 12 só estende o `smoke.sh`.
- Rodar modelos no CI: não há GPU; o CI só renderiza as receitas, roda o ShellCheck e os testes com stubs.
- Autenticação e TLS na frente dos endpoints locais: as receitas publicam as portas em `SFM_BIND` sem chave, como os serviços que já existem nos hosts. Quem quiser uma chave pode passar `--api-key` por `SFM_<F>_EXTRA_ARGS`, sabendo que ela fica no arquivo do host e na linha de comando do contêiner.
- As receitas "só nuvem" e "híbrido" da spec §9.9: são presets e documentação do P04; o `check.sh` serve para verificá-las (`--key-env`).
- Escolher modelos para hardware além do de referência e do Mac: os guias listam os recomendados; o resto é decisão de quem instala.
- Ollama e LM Studio nos hosts de GPU: os guias cobrem uma máquina (o Mac, ou um Linux com o contêiner do Ollama), e os hosts usam vLLM e llama.cpp.
- Push e pull request: o plano termina com o branch `p03-local-ai-kit` local e `make ci` verde, como o P01.

## Correções depois da execução (revisão final, 2026-11-23)

O que a execução mudou no que este plano prescreve. Os testes que prendem cada ponto estão no branch `p03-local-ai-kit`.

1. **Task 7, `check.sh rerank` (crítico).** O índice de cada resultado ia cru para `set --` e para a aritmética do shell (`$(($2 + 1))`), e o bash expande subscritos de vetor dentro da aritmética: uma resposta com `"index": "BASH_VERSINFO[$(cmd)]"` rodava `cmd` na máquina de quem verifica, a que tem as chaves SSH dos hosts. Agora o `jq` confere os tipos (índices 0, 1 e 2, uma vez cada; notas numéricas) e devolve já o número do documento: nada da resposta chega ao shell como código. O `embed` também confere que os vetores são listas de números.
2. **Tasks 6 e 7, respostas que não são JSON.** Um 200 com HTML (um proxy, ou uma interface web no endereço errado) terminava o `check.sh` com o código 4 do `jq` e sem linha `FAIL` em `chat`, `vision`, `asr` e na descoberta do modelo; agora sai `FAIL <função>: the answer is not JSON: ...`. Um `usage.completion_tokens` que não é número conta como zero. A imagem do `vision` vai por arquivo (`--rawfile`): o Linux limita um argumento a 128 KiB.
3. **Task 5, `fetch.sh`.** O commit, o tamanho, a soma e o id de cada arquivo vindos do Hugging Face passam por expressões exatas antes do uso (40 dígitos hexadecimais; só dígitos; 64 hexadecimais ou `-`): a checagem deste plano olhava só o primeiro caractere do commit, que chegava à linha de comando do `ssh` e ao shell do host, e o tamanho entrava cru na aritmética, mesmo com `--dry-run`. Uma listagem com mais páginas (`Link: ...; rel="next"`, acima de 1000 entradas) é recusada em vez de baixada pela metade, e um `--ssh` que começa com `-` também.
4. **Task 5, `fetch-files.sh`.** O manifesto ganhou a coluna `ID` (a SHA-256 de um arquivo LFS, o id de objeto do git de qualquer outro), e `DEST/.sfm-fetch` guarda o ID com que cada arquivo foi verificado: um arquivo só conta como presente quando tamanho e ID batem, de modo que uma revisão nova que mantém o tamanho de um arquivo o substitui (antes o arquivo antigo ficava e o comando dizia `done`). Uma parte `.part` começada para outro ID é descartada. Antes de baixar, o script confere que há `curl` e, quando há soma a conferir, `sha256sum` ou `shasum`; uma falha diz se repetir ajuda: HTTP 401, 403, 404 e 410 não ajudam, o resto se retoma rodando de novo.
5. **Tasks 4 e 5, `sfm-models pull`.** Baixa os arquivos do modelo primeiro e a imagem depois, e mede o diretório do Docker no host antes de qualquer coisa e de novo depois dos arquivos, que podem dividir o disco com ele: abaixo de 40 GiB para vLLM, 15 para llama.cpp e 5 para whisper.cpp (`SFM_DOCKER_MIN_FREE_GIB` no arquivo do host muda o mínimo), sai com 5 sem puxar a imagem. Com a ordem deste plano, a imagem vinha primeiro e sem medida, e num host com espaço insuficiente poderia encher o disco antes de validar o modelo.
6. **Task 9, o procedimento.** As verificações usam as URLs que `sfm-models up` imprimiu (`$CHAT`, `$RERANK`, `$EMBED`, `$ASR`), e os blocos de arquivo de host deixam a porta para quem escolhe uma livre: as portas padrão podem estar ocupadas e apontar para outro serviço (as Tasks 10 e 11 também seguem as URLs informadas pela execução). "Antes de começar" ganhou os mínimos de espaço livre da Task 1 (120 GiB no `ai-host-a`, 40 GiB no `ai-host-b`). O critério de velocidade é a mediana das três execuções, sem `--min-tps` em cada uma (que fazia a execução mais lenta decidir), e o de carga não conta avisos de recurso opcional "not supported".
7. **Menores.** Variáveis `SFM_*` exportadas no shell não chegam ao Compose, que as preferia ao `--env-file` (`remote_docker` e `validate-recipes.sh` as tiram do ambiente). `validate-recipes.sh` recusa uma variante que o runtime não tem: o Compose renderizava zero serviços e o script dizia `ok`. Todo `curl` do kit começa com `-q` e não lê `~/.curlrc`. `sfm-models up` imprime a URL sem `/v1` para o whisper.cpp, recusa um `SFM_SSH_TARGET` que começa com `-`, e `pull` confere `ssh` e `docker`. `ssh_check` mostra a última linha do que o `ssh` disse. Os stubs de `ssh` dos testes juntam os argumentos e os entregam a um shell, como o OpenSSH, para que um erro de aspas apareça nos testes. O teste de cabeçalhos lista os arquivos pelo git (um `.DS_Store` quebrava o `make models-test`). O guia do Ollama não sobe mais dois servidores na porta 11434, e os guias dizem "Written for", não "Tested with", até a Task 11 rodar. O CI mostra a versão do Compose, já que os testes comparam o JSON que ele gera.
