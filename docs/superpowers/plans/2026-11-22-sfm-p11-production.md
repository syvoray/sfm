# SFM P11 — Produção — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Deixar o SFM pronto para ser hospedado por terceiros: um Compose de produção com proxy reverso em três modos de rede, uma checagem que recusa segredos ausentes ou padrão, uso opcional do Qdrant que o operador já tem, backup e restauração com reconstrução do índice, atualização e volta atrás roteirizadas, a imagem do servidor publicada para `linux/amd64` e `linux/arm64` a cada tag de versão, e a documentação de hospedagem em `docs/hosting/`.

**Architecture:** Um diretório próprio, `infra/compose/prod/`, com um Compose (projeto `sfm-prod`) que roda a imagem publicada do servidor, nunca um build local, e lê os segredos de `infra/compose/prod/.env`. Perfis do Compose escolhem o modo de rede (`http`, `tls-provided` ou `tls-auto`, cada um com o seu serviço Caddy) e o Qdrant embutido (`qdrant`); um serviço `preflight` roda `prod-check.sh` antes de todos os outros e impede a subida com segredo ausente, padrão ou fraco. Scripts bash em `infra/scripts/` (`prod.sh`, `backup.sh`, `restore.sh`, `upgrade.sh`, `release-notes.sh`) só falam com `docker compose`; os testes deles trocam o `docker` por um executável falso no `PATH`, e o `smoke-prod.sh` faz a volta completa com Docker de verdade. O workflow `release` publica a imagem multi-arquitetura no GHCR, com versão e commit gravados no binário, e cria a release com as notas de `docs/releases/<versão>.md`.

**Tech Stack:** Docker Engine com o plugin Compose (verificado com Compose v5.1.4) · Caddy 2.11.9 (`caddy:2.11.9-alpine`, Apache-2.0) · PostgreSQL 18 (`postgres:18`, do P01; `pg_dump` e `pg_restore` da mesma imagem) · `qdrant/qdrant:v1.19.2` (Apache-2.0, a do P06) e `apache/tika:4.2.0-2` (Apache-2.0, a do P05), sempre as mesmas do Compose de desenvolvimento · bash 3.2 ou mais novo, `jq`, `openssl` (só nos testes) · GitHub Actions: `actions/checkout@v7` (v7.0.1, MIT), `docker/setup-qemu-action@v4` (v4.4.0, Apache-2.0), `docker/setup-buildx-action@v4` (v4.4.1, Apache-2.0), `docker/login-action@v4` (v4.8.0, Apache-2.0), `docker/metadata-action@v6` (v6.2.0, Apache-2.0), `docker/build-push-action@v7` (v7.4.0, Apache-2.0) e o GitHub CLI `gh` que já vem no runner (MIT) · actionlint v1.7.12 (MIT, do P01). O QEMU que `setup-qemu-action` registra no runner (imagem `tonistiigi/binfmt`) é GPL-2.0: é ferramenta de CI, roda fora da imagem e não entra nela.

**Spec:** `docs/superpowers/specs/2026-11-22-sfm-design.md` — linha P11 do §19; §15.1 (perfil de produção com proxy e TLS, imagens `linux/amd64` e `linux/arm64`, segredos em `.env` local, Qdrant externo por URL, chave e prefixo); §15.3 (onde a pilha roda e como os apps chegam, com as premissas); §16 (transporte, sem telemetria, chamadas de saída) e §17 do ponto de vista do operador; §9.9 (as receitas de IA, na documentação); §12.1 (números de dimensionamento). Contrato: `docs/superpowers/plans/2026-11-22-sfm-plan-contract.md`, §3.5, §3.6 e §5.

## Global Constraints

Valem todas as do P01 (licença e cabeçalho SPDX, dependências permitidas, inglês em tudo que vai para o repositório, Conventional Commits com `-s`, sem telemetria, segredos nunca em log nem em mensagem). Mais as deste plano:

- Trabalho no branch `p11-production`, criado a partir de `main` com P01 a P07 integrados. A faixa de migrações `00070`–`00079` fica reservada; este plano não usa nenhuma.
- Em produção nada é compilado: `server`, `worker` e `data-tool` rodam `${SFM_IMAGE:-ghcr.io/syvoray/sfm-server}:${SFM_VERSION}`, e `SFM_VERSION` é sempre uma versão exata (`1.2.3` ou `1.2.3-rc.1`), nunca `latest`.
- Só o proxy publica portas para a rede. As métricas do `server` e do `worker` ficam em `127.0.0.1`. PostgreSQL, Qdrant e Tika não publicam nada e ficam em redes `internal`.
- Chamadas de saída só as do §16 da spec (conexões de IA, Qdrant, Tika). O proxy só chama alguém no modo `tls-auto`, e só a CA ACME; nos outros modos não faz chamada nenhuma. A telemetria do Qdrant embutido vai desligada.
- Segredos só em `infra/compose/prod/.env` (fora do git, modo 600). Nenhum script imprime o valor de um segredo. Nenhum backup leva o `.env` nem a `SFM_SECRET_KEY`.
- Scripts: bash 3.2 ou mais novo (rodam no macOS em desenvolvimento e no Linux em produção), `set -euo pipefail`, falam com o Docker só por `docker compose` com o projeto, o arquivo e o `.env` de `lib.sh` (exceção: `docker ps`, `docker rm`, `docker volume` por rótulo, onde o Compose não alcança). Mensagens em stderr, prefixadas por `sfm: `; erro como `sfm: error: <o que houve>. Fix: <o que fazer>`. Códigos de saída: 0 sucesso, 1 falha ou recusa, 2 uso errado.
- Os testes de script nunca falam com um Docker de verdade: usam o `docker` falso de `infra/scripts/tests/stubs/`. Só `caddy.test.sh` e `smoke-prod.sh` sobem contêineres, sempre com nomes de projeto próprios (`sfm-test-*`, `sfm-smoke-*`).
- Documentação de hospedagem e textos dos scripts em inglês. Os exemplos de `docs/hosting/` usam só endereços de documentação (`192.0.2.0/24`, `files.example.org`).
- Imagens: `caddy:2.11.9-alpine`; `postgres`, `qdrant` e `tika` exatamente como no `infra/compose/docker-compose.yml` (o teste de paridade da Task 3 garante).
- Release: só a tag `X.Y.Z` da imagem (nenhuma `latest`), plataformas `linux/amd64` e `linux/arm64`, autenticação só pelo `GITHUB_TOKEN` do próprio workflow.

## Review Focus

Falhas que a spec implica e que mais provavelmente mordem quem hospeda. Cada linha aponta o teste que a prende.

1. **Subir com o modelo de ambiente como veio, ou com um segredo fraco.** `.env` copiado sem preencher, senha `change-me`, chave de 32 bytes zero, `SFM_VERSION=latest`, dois modos de rede, `tls-auto` com `nas.local`. Esperado: nada sobe, cada problema numa linha com o que fazer, e nenhum segredo impresso. Testes: `test_rejects_the_template_as_is`, `test_rejects_placeholders_and_weak_secrets`, `test_never_prints_a_secret`, `test_tls_auto_requires_a_public_domain_and_an_email` (Task 2); `test_every_service_waits_for_preflight` (Task 3); passo P1 do `smoke-prod.sh` (Task 11).
2. **Backup no meio do uso, ou interrompido** (upload e purga acontecendo, disco cheio, falha do `pg_dump`). Esperado: banco e arquivos do mesmo instante, porque `server` e `worker` param durante o backup e voltam mesmo quando ele falha; backup incompleto nunca fica com cara de completo; a retenção nunca apaga o que não é backup. Testes: `test_server_and_worker_are_stopped_while_dump_and_archive_run`, `test_a_failed_dump_restarts_the_services_and_leaves_no_backup`, `test_retention_keeps_the_newest_and_ignores_other_files` (Task 5).
3. **Restaurar no lugar errado ou com a coisa errada:** numa pilha que já tem dados, com outra `SFM_SECRET_KEY`, numa versão mais velha que a do backup, ou de um backup corrompido. Esperado: recusa antes de mexer em qualquer coisa, dizendo o que fazer; `--replace` só apaga banco, arquivos e índice, e mantém os certificados do proxy. Testes: `test_refuses_a_stack_that_has_data`, `test_refuses_another_master_key`, `test_refuses_to_restore_into_an_older_release`, `test_refuses_a_damaged_backup_before_touching_docker`, `test_replace_asks_and_keeps_the_proxy_certificates` (Task 6).
4. **Atualização que falha** (imagem não baixa, migração quebra, saúde nunca fica verde). Esperado: sem download nada muda; com falha depois de migrar, a mensagem traz o comando exato de restauração com o caminho do backup tirado antes; sem migração aplicada, basta voltar a versão. Testes: `test_a_failed_download_changes_nothing`, `test_failed_start_after_migrations_points_to_the_backup`, `test_failed_start_without_migrations_points_to_a_version_rollback` (Task 7).
5. **Expor o que devia ser privado.** Porta do banco ou do Qdrant publicada, métricas alcançáveis pela rede, proxy fazendo chamada de saída no modo de certificado próprio, a identidade do proxy nos cabeçalhos. Esperado: só o proxy publica para a rede; métricas só em `127.0.0.1`; `tls-provided` sem OCSP nem ACME; `tls-auto` com uma única CA. Testes: `test_only_the_proxy_is_reachable_from_the_network`, `test_data_stores_sit_on_internal_networks` (Task 3); `test_tls_provided_makes_no_outbound_calls`, `test_tls_auto_talks_to_one_ca` (Task 4); passos P3 e P4 do `smoke-prod.sh` (Task 11).

Outras bordas que os testes das tarefas já cobrem: trocar de modo de rede com a pilha no ar (o proxy antigo prenderia a porta; Task 3), servidor ainda sem administrador depois de subir (Task 3), restauração sem pedir reindexação e pedido de reindexação que não é gravado (Task 6), notas de release ausentes ou ambíguas sobre reindexação (Task 8).

## Fatos verificados em 2026-11-22

Executados nesta máquina, num diretório descartável, com Docker Compose v5.1.4, bash 3.2.57 (o do macOS), git 2.54, OpenSSL 3.0.15, jq e Go 1.27:

**Compose** (sem daemon: `docker compose config` não precisa dele e rende em 0,06 s)

- `docker compose -p P -f F --env-file E config --format json` devolve o modelo já interpolado. `COMPOSE_PROFILES` lido do `--env-file` escolhe os serviços com perfil: com `http,qdrant`, o serviço de perfil `tls-provided` some da saída.
- Em `environment`, uma chave sem valor (`SFM_TRASH_RETENTION:`) recebe o valor do `--env-file` quando ele define a variável, e sai `null` (não chega ao contêiner) quando ninguém define.
- Uma variável do ambiente do shell vence a do `--env-file` na interpolação: com `.env` em `SFM_VERSION=1.2.0`, `SFM_VERSION=1.3.0 docker compose ... config` rende a imagem `...:1.3.0`. O `upgrade.sh` usa isso para baixar a versão nova sem tocar no `.env`.
- `image: ...:${SFM_VERSION:?set SFM_VERSION in .env to a release such as 1.0.0}` com a variável vazia falha com `error while interpolating x-sfm.image: required variable SFM_VERSION is missing a value: set SFM_VERSION in .env to a release such as 1.0.0`.
- `depends_on.<serviço>.required: false` sobrevive à renderização (`"required": false`).
- `--profile '*'`, ou `COMPOSE_PROFILES='*'` no shell, liga todos os perfis; `SFM_VERSION=0.0.0 docker compose -f infra/compose/prod/docker-compose.yml --env-file infra/compose/prod/.env.example --profile '*' config -q` sai com 0 (é a linha nova do `make compose-config`).
- A documentação do Compose (página de perfis, lida e guardada) diz que um serviço com perfil chamado explicitamente na linha de comando, como em `docker compose run data-tool ...`, roda mesmo com o perfil desligado.
- O Compose v5.1.4 tem as opções que os scripts usam (lidas no `--help`): `run --rm --no-deps -T`, `exec -T`, `ps --status running --services`, `up --wait`, `down -v --remove-orphans`; e o `docker buildx build` tem `--platform` e `--load`.
- O Compose da Task 3 passa nos nove testes de `compose-prod.test.sh`; tirar o bloco comum do `tika` faz `test_long_running_services_restart_rotate_logs_and_have_limits` falhar com `got 'tika'`.
- Revisão de coerência (2026-11-22, só `docker compose config`, sem daemon, bash 3.2.57): o Compose e o modelo de ambiente atuais passam nos onze testes de `compose-prod.test.sh`, com o teste de paridade rodando contra um Compose de desenvolvimento montado com os fragmentos do P01, P02 parte A, P02 parte B, P04, P05 e P06. Tirar a verificação de saúde do `worker`, a montagem `/import`, o `env_file` de `config/ai.env`, o `SFM_TRUSTED_PROXIES` do servidor, o `SFM_QDRANT_TLS` ou a sub-rede de `edge` faz falhar, cada um, o teste que o prende. Um `env_file` com `required: false` some sem erro quando o arquivo não existe, e uma chave de `environment` vence a mesma chave dele.

**Registrado pelo autor anterior** (mesma máquina; saídas guardadas no diretório descartável)

- `up` com um serviço de checagem que sai com 1: `service "preflight" didn't complete successfully: exit 1`, e nada que dependa dele sobe.
- Bind com `create_host_path: false` e origem inexistente: `invalid mount config for type "bind": bind source path does not exist: <caminho>`. Com a origem padrão `/dev/null`, a pilha sobe.
- O perfil inteiro (modo `http`, Qdrant e Tika reais, um binário substituto no lugar do `sfm`) ficou saudável por `prod.sh up` em 18,6 s. Um `POST` tus através do `proxy-http` voltou com `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, sem `Server`, mas com `Via: 1.1 Caddy` (por isso o `-Via` da Task 4).
- `caddy adapt` em `caddy:2.11.9-alpine` dos três modos: `admin.disabled: true`; em `tls-provided`, `disable_ocsp_stapling: true` e o certificado em `tls.certificates.load_files`; em `tls-auto`, uma única política de automação com um único emissor ACME (`https://acme-v02.api.letsencrypt.org/directory`) e o e-mail; `protocols: ["h1","h2"]`; `trusted_proxies` estático com `127.0.0.1/32` por padrão.
- `pg_restore` de um dump `--format=custom` truncado falha com `pg_restore: error: could not read from input file: end of file`. O cabeçalho do dump da imagem `postgres:18` diz PostgreSQL 18.7.

**Scripts**

- Os testes `lib.test.sh`, `prod-check.test.sh`, `prod.test.sh`, `compose-prod.test.sh`, `backup.test.sh`, `restore.test.sh`, `upgrade.test.sh` e `release-notes.test.sh` deste plano passam, com o `docker` falso, contra os scripts que as tarefas descrevem, em bash 3.2.57; `docs-hosting.test.sh` passa contra páginas de exemplo e falha com um link quebrado ou um script inexistente. Todos os scripts passam em `bash -n`.
- No bash 3.2, a armadilha `EXIT` do script não roda quando um subshell `( … )` termina; `head -n 0` do macOS recusa o 0 (por isso a retenção só chama `head` com N > 0).
- `openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes ...` gera o par de teste; comparar `openssl x509 -pubkey | openssl pkey -pubin -outform DER` com `openssl pkey -pubout -outform DER` separa um par certo de um trocado.
- Com o `.gitignore` do P01 (`.env`, `.env.*`, `!.env.example`): `infra/compose/.env.prod.example` seria **ignorado**; `infra/compose/prod/.env.example` é rastreado; `infra/compose/prod/.env` e `infra/compose/prod/.env.bak-20261122T010203Z` são ignorados; `infra/compose/prod/config/ai-bootstrap.yaml` seria rastreado. Com as duas linhas de `config` que a Task 3 acrescenta, ele passa a ser ignorado e `infra/compose/prod/config/README.md` continua rastreado.
- GNU Make 3.81 roda o alvo `infra-test` da Task 1 (`$(filter-out ...,$(wildcard ...))`) e para no primeiro teste que falha.

**Release**

- Últimas versões pela API de releases do GitHub: `actions/checkout` v7.0.1, `docker/setup-qemu-action` v4.4.0, `docker/setup-buildx-action` v4.4.1, `docker/login-action` v4.8.0, `docker/metadata-action` v6.2.0, `docker/build-push-action` v7.4.0, Caddy v2.11.9 (2026-11-05), Qdrant v1.20.2 (o P06 fixa 1.19.2, a versão que o dono já roda), actionlint v1.7.12. No Docker Hub existem `apache/tika:3.3.3.1` (2026-11-20; a mais nova é 4.2.0) e `caddy:2.11.9-alpine`. O P05 fixou depois `apache/tika:4.2.0-2` no Compose de desenvolvimento, e este plano segue a de lá (Global Constraints).
- Licenças lidas nos repositórios: Caddy, Qdrant, Tika e as quatro ações `docker/*` Apache-2.0; `actions/checkout`, `cli/cli` (`gh`) e actionlint MIT.
- `docker/metadata-action` v6.2.0 (README e `action.yml`): põe o nome da imagem em minúsculas; `type=semver,pattern={{version}}` transforma `v1.2.3` em `1.2.3` e `v2.0.8-beta.67` em `2.0.8-beta.67`; `flavor: latest=false` não gera `latest`; saídas `version`, `tags`, `labels`, `json`. `docker/build-push-action` v7.4.0: entradas `context`, `platforms`, `push`, `tags`, `labels`, `build-args`; saída `digest`. `docker/setup-qemu-action` v4.4.0: imagem padrão `docker.io/tonistiigi/binfmt:latest`, plataformas padrão `all`. `docker/login-action` v4.8.0: `registry`, `username`, `password`.
- `gh` 2.100.0: `gh release create` tem `--verify-tag`, `--title`, `--notes-file` e `--prerelease`; `gh release edit` tem `--title` e `--notes-file`; `gh release view <tag>` existe (o workflow presume que ele falha para uma release inexistente, o que não foi executado aqui por exigir um repositório remoto).
- `go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12 .github/workflows/*.yml` aprova o `release.yml` e o `server.yml` da Task 8 junto com o `repo.yml` do P01, sem achados (o shellcheck embutido não rodou: não está instalado aqui).

**Caddy 2.11** (documentação oficial lida e guardada)

- Respostas `text/event-stream` são repassadas sem buffer; o corpo das requisições não é bufferizado por padrão (sem `request_buffers`). Tempos padrão do servidor: `read_body` e `write` sem limite; `read_body_idle` 1 min e `write_idle` 1 min, renovados a cada leitura ou escrita (SSE parado entre eventos não cai; upload parado por mais de 1 min cai e o tus retoma).
- O `reverse_proxy` define `X-Forwarded-For`, `X-Forwarded-Proto` e `X-Forwarded-Host` e ignora os que chegam, salvo de `trusted_proxies`.
- `header >Location ^http:// https://` troca, de forma adiada (depois do upstream), `http://` por `https://` no `Location`.
- No tusd v2.10.2 (o do P02 parte A, lido no cache de módulos), `handler.Config` tem `RespectForwardedHeaders bool` (ver a pendência 5).
- ACME: o desafio HTTP usa a porta 80 e o TLS-ALPN a 443 vistas de fora; nas novas tentativas com a Let's Encrypt, o Caddy passa a usar o endereço de staging dela.

## A verificar no início

O que depende do código dos planos anteriores, ou de um Docker que não respondia na hora de escrever (o daemon desta máquina ficou parado durante a escrita; os testes com contêiner deste plano rodam pela primeira vez na execução). A Task 1 roda estes comandos antes de qualquer código:

| Suposição | Comando | Esperado |
|---|---|---|
| P01 a P07 integrados e verdes | `git switch main && make ci` | última linha `SMOKE PASS` |
| As imagens de `postgres`, `qdrant` e `tika` do Compose de desenvolvimento | `docker compose -f infra/compose/docker-compose.yml --env-file infra/compose/.env.example config --format json \| jq -r '.services \| to_entries[] \| select(.key == "postgres" or .key == "qdrant" or .key == "tika") \| "\(.key) \(.value.image)"'` | `postgres postgres:18`, `qdrant qdrant/qdrant:v1.19.2`, `tika apache/tika:4.2.0-2`. Se `qdrant` ou `tika` vierem com outra tag, a Task 3 usa a do desenvolvimento (o teste de paridade exige) e o Tech Stack muda junto; se o `tika` de lá tiver `command` (o `-h 0.0.0.0` que o item 12 de "A verificar" do P05 pode ter pedido), a Task 3 dá ao `tika` de produção o mesmo `command` |
| A imagem do `tika` do P05 tem o `bash` da verificação de saúde da Task 3 (a que rodou antes era a `3.3.3.1`) | `docker run --rm --entrypoint bash apache/tika:4.2.0-2 -c 'echo ok'` | `ok`. Sem `bash`, a Task 3 troca o teste do `tika` por um que a imagem tenha, e a verificação continua obrigatória |
| O estágio de build do `server/Dockerfile` ainda é Go puro | `grep -n 'CGO_ENABLED=0' server/Dockerfile; grep -c '^FROM' server/Dockerfile` | uma linha com `CGO_ENABLED=0` e `2` |
| A imagem traz `/var/lib/sfm` do usuário 10001 e `env`, `tar`, `find` | `docker build -q -t sfm-server:p11 server && docker run --rm --entrypoint /usr/bin/env sfm-server:p11 sh -c 'stat -c %u /var/lib/sfm; command -v tar find'` | `10001`, `/usr/bin/tar`, `/usr/bin/find` |
| `sfm migrate status` no formato do P01 e `sfm admin reindex` não interativo | `make dev-up && docker compose -f infra/compose/docker-compose.yml --env-file infra/compose/.env exec -T server sfm migrate status \| head -n 2 && docker compose -f infra/compose/docker-compose.yml --env-file infra/compose/.env exec -T server sfm admin reindex </dev/null; echo "rc=$?"` | linhas `<versão>\t<arquivo>\tapplied`, a linha `reindex requested; a worker starts it within 10 seconds (GET /v1/admin/index shows the progress)` (P06, Task 20) e `rc=0` |
| O `postgres:18` (imagem do `preflight`) tem as ferramentas do `prod-check.sh` | `docker run --rm --entrypoint sh postgres:18 -c 'for c in bash base64 od fold sort sha256sum openssl; do command -v $c >/dev/null \|\| echo "missing $c"; done; echo checked'` | só `checked`. Sem `openssl`, a checagem pula a validade e o par do certificado (o Caddy ainda recusa um par errado ao subir); qualquer outra falta é bloqueante e vai para "Pendências de interface" |

Os formatos de requisição do `smoke-prod.sh` e do lembrete do `prod.sh` não precisam mais de verificação: vêm dos planos finais do P02 parte A (`SetupRequest`, `LoginRequest`, `AuthSession`, `SetupStatus` com `needed`, a chave `name` de `Upload-Metadata` e `Sfm-File-Id` no `PATCH` final; Tasks 5 e 15) e do P06 (`SearchRequest.query`, Task 19).

Só a execução do plano confirma: que `caddy validate` aceita as três configurações finais e que o `adapt` delas tem a forma que `caddy.test.sh` espera (Task 4; a forma do JSON de `header >Location` foi lida no código do Caddy v2.11.9: `response.replace.Location[]` com `search_regexp` e `replace`, e `deferred: true`), que `docker compose exec -T` e `run -T` repassam o dump e o tar sem corromper (Task 11, passos P6 a P8), que o `-Via` some de fato da resposta (Task 11, passo P4), e que o build multi-arquitetura passa (Task 8, passo 6, e o job `image` do CI).

## Mapa de arquivos

```
infra/scripts/lib.sh                                            Task 1
infra/scripts/tests/testlib.sh  infra/scripts/tests/stubs/docker   Task 1
infra/scripts/tests/lib.test.sh  .shellcheckrc                  Task 1
Makefile                                                        Tasks 1, 3, 4, 11
infra/compose/prod/.env.example                                 Task 2
infra/scripts/prod-check.sh  tests/prod-check.test.sh           Task 2
infra/compose/prod/docker-compose.yml                           Task 3
infra/compose/prod/config/README.md   .gitignore                Task 3
infra/scripts/prod.sh  tests/prod.test.sh  tests/compose-prod.test.sh   Task 3
infra/compose/prod/caddy/common.caddy  http.Caddyfile  tls-provided.Caddyfile  tls-auto.Caddyfile   Task 4
infra/scripts/tests/caddy.test.sh                               Task 4
infra/scripts/backup.sh  tests/backup.test.sh                   Task 5
infra/scripts/restore.sh  tests/restore.test.sh                 Task 6
infra/scripts/upgrade.sh  tests/upgrade.test.sh                 Task 7
server/Dockerfile (estágio de build)  .github/workflows/server.yml (job image)   Task 8
.github/workflows/release.yml                                   Task 8
infra/scripts/release-notes.sh  tests/release-notes.test.sh  docs/releases/README.md   Task 8
docs/hosting/README.md  install.md  network.md  configuration.md
docs/hosting/vector-database.md  operations.md  backup-restore.md  upgrade.md   Task 9
infra/scripts/tests/docs-hosting.test.sh                        Task 9 (cresce na Task 10)
docs/hosting/ai-recipes.md  privacy.md  sizing.md  troubleshooting.md  security-checklist.md   Task 10
infra/scripts/smoke-prod.sh                                     Task 11
infra/scripts/smoke.sh  .github/workflows/repo.yml  README.md  CONTRIBUTING.md   Task 11
```

Arquivos de outros planos que este modifica: `Makefile`, `.gitignore`, `README.md`, `CONTRIBUTING.md`, `infra/scripts/smoke.sh`, `.github/workflows/server.yml` e `repo.yml` (P01 e quem os estendeu); `server/Dockerfile` (P01 e P02 parte B), só no estágio de build.

Convenções dos blocos abaixo:

- Os caminhos de teste `tests/...` são relativos a `infra/scripts/`.
- Todo script e todo teste começam com o shebang `#!/usr/bin/env bash` e o cabeçalho SPDX do P01 logo abaixo; os testes usam `set -euo pipefail`, fazem `. "$(dirname "$0")/testlib.sh"` e terminam em `run_tests`. Os blocos abaixo mostram o arquivo inteiro quando ele é teste, configuração ou texto fixo; para os scripts, mostram a interface e os comandos que os testes conferem.
- Um teste roda sozinho com `bash infra/scripts/tests/<nome>.test.sh`; a última linha de sucesso é `PASS`.

---

### Task 1: Verificações iniciais, `lib.sh` e o arcabouço de testes de script

**Files:**
- Create: `infra/scripts/lib.sh`
- Create: `infra/scripts/tests/testlib.sh`, `infra/scripts/tests/stubs/docker` (executável)
- Create: `.shellcheckrc`
- Modify: `Makefile` (alvo `infra-test`)
- Test: `infra/scripts/tests/lib.test.sh`

**Interfaces:**
- Consumes: o `Makefile` da raiz (P01).
- Produces:
  ```bash
  # infra/scripts/lib.sh — sourced by the other scripts, never run. Each variable keeps a value
  # already present in the environment, which is how the tests and smoke-prod.sh redirect them.
  SFM_ROOT          # repository root; default: two directories above lib.sh
  SFM_COMPOSE_FILE  # default: $SFM_ROOT/infra/compose/prod/docker-compose.yml
  SFM_ENV_FILE      # default: $SFM_ROOT/infra/compose/prod/.env
  SFM_PROJECT       # default: sfm-prod

  log MESSAGE...           # prints "sfm: MESSAGE" on stderr
  die MESSAGE...           # prints "sfm: error: MESSAGE" on stderr and exits 1
  require_env_file         # dies with "<SFM_ENV_FILE> not found. Fix: cp <its dir>/.env.example <SFM_ENV_FILE>, fill it in and chmod 600 it (docs/hosting/install.md)"
  dc ARGS...               # docker compose -p "$SFM_PROJECT" -f "$SFM_COMPOSE_FILE" --env-file "$SFM_ENV_FILE" ARGS...
  env_value VAR            # value of the last "VAR=" line of SFM_ENV_FILE, without one pair of surrounding quotes; empty when absent
  set_env_value VAR VALUE  # rewrites the first "VAR=" line (dropping later ones) or appends it; the file keeps owner and mode; no temporary file stays
  sha256_file FILE         # lowercase hex (sha256sum, or shasum -a 256 on macOS)
  file_bytes FILE          # size in bytes
  semver_valid STRING      # status 0 for 1.2.3 or 1.2.3-rc.1 (no leading "v", no build metadata, no leading zeros)
  semver_cmp A B           # prints -1, 0 or 1 by the precedence rules of semver.org §11
  ```
  `testlib.sh` (abaixo, inteiro) dá aos testes: `tests_dir`, `scripts_dir`, `repo_root`, `sandbox` (com um `$sandbox/t` novo por teste), `fail`, `assert_eq`, `assert_contains`, `assert_not_contains`, `run_script` (define `$out` e `$code`), `use_docker_stub`, `docker_rules`, `calls`, `call_line`, `assert_called`, `assert_not_called`, `assert_order` e `run_tests`.

  `make infra-test`: roda, um a um, todos os `infra/scripts/tests/*.test.sh` menos `caddy.test.sh` (que precisa de Docker). Nenhum deles fala com o daemon do Docker; precisam do cliente `docker compose`, de `jq` e de `openssl`.

- [ ] **Step 1: Branch e verificações iniciais**

```bash
git switch main && git switch -c p11-production
```

Rode cada linha da tabela "A verificar no início" e anote o resultado na descrição do primeiro commit. Uma divergência muda só o que a própria tabela diz.

- [ ] **Step 2: Criar o arcabouço de testes**

`infra/scripts/tests/testlib.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Helpers for the script tests. Source it from a *.test.sh file, define test_* functions,
# then call run_tests. Works with bash 3.2 (macOS) and newer.
# shellcheck disable=SC2034  # the variables are for the test files that source this one

tests_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
scripts_dir="$(cd "$tests_dir/.." && pwd)"
repo_root="$(cd "$scripts_dir/../.." && pwd)"

sandbox="$(mktemp -d)"
trap 'rm -rf "$sandbox"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

assert_eq() { # got want what
  [ "$1" = "$2" ] || fail "$3: got '$1', want '$2'"
}

assert_contains() { # haystack needle what
  case "$1" in
    *"$2"*) ;;
    *) fail "$3: '$2' not found in: $1" ;;
  esac
}

assert_not_contains() { # haystack needle what
  case "$1" in
    *"$2"*) fail "$3: '$2' must not appear in: $1" ;;
  esac
}

# run_script SCRIPT ARGS... runs a script with bash and sets $out (stdout and stderr) and $code.
run_script() {
  set +e
  out="$(bash "$@" 2>&1)"
  code=$?
  set -e
}

# use_docker_stub puts the fake docker first on PATH. Every call is appended, one line per call,
# to $DOCKER_STUB_DIR/calls.log; $DOCKER_STUB_DIR/rules.sh (bash, optional) decides output and
# exit status from "$args", the arguments joined by spaces.
use_docker_stub() {
  DOCKER_STUB_DIR="$sandbox/docker-stub"
  rm -rf "$DOCKER_STUB_DIR"
  mkdir -p "$DOCKER_STUB_DIR"
  : >"$DOCKER_STUB_DIR/calls.log"
  export DOCKER_STUB_DIR
  case ":$PATH:" in
    *":$tests_dir/stubs:"*) ;;
    *) PATH="$tests_dir/stubs:$PATH" && export PATH ;;
  esac
}

# docker_rules writes the rules file of the fake docker from standard input.
docker_rules() { cat >"$DOCKER_STUB_DIR/rules.sh"; }

calls() { cat "$DOCKER_STUB_DIR/calls.log"; }

# call_line prints the 1-based line of the first recorded docker call containing $1, or nothing.
call_line() {
  grep -n -F -- "$1" "$DOCKER_STUB_DIR/calls.log" | head -n 1 | cut -d: -f1
}

assert_called() { # needle
  [ -n "$(call_line "$1")" ] || fail "docker was not called with: $1
calls were:
$(calls)"
}

assert_not_called() { # needle
  [ -z "$(call_line "$1")" ] || fail "docker must not be called with: $1
calls were:
$(calls)"
}

assert_order() { # first second
  local a b
  a="$(call_line "$1")"
  b="$(call_line "$2")"
  [ -n "$a" ] && [ -n "$b" ] && [ "$a" -lt "$b" ] || fail "expected '$1' before '$2'
calls were:
$(calls)"
}

# run_tests runs every test_* function of the calling file, in name order, each in a subshell
# with a fresh $sandbox/t directory, and prints PASS when all pass.
run_tests() {
  local t
  for t in $(declare -F | awk '{print $3}' | grep '^test_' | sort); do
    rm -rf "$sandbox/t" && mkdir -p "$sandbox/t"
    ("$t") || fail "$t"
    echo "ok $t"
  done
  echo "PASS"
}
```

`infra/scripts/tests/stubs/docker` (depois, `chmod +x`):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Fake docker for the script tests. It appends its arguments to $DOCKER_STUB_DIR/calls.log, then
# sources $DOCKER_STUB_DIR/rules.sh when it exists, with the arguments joined in $args. A rule
# prints what docker would print and calls exit; without a matching rule the call succeeds silently.
args="$*"
printf '%s\n' "$args" >>"$DOCKER_STUB_DIR/calls.log"
if [ -f "$DOCKER_STUB_DIR/rules.sh" ]; then
  # shellcheck source=/dev/null
  . "$DOCKER_STUB_DIR/rules.sh"
fi
exit 0
```

Uma regra do `docker` falso é um `case "$args" in ... esac` em bash; ela pode ler a entrada padrão (o que o script mandou por `<`), imprimir o que o Docker imprimiria e sair com o código que quiser. Sem regra que case, a chamada dá certo e não imprime nada.

`.shellcheckrc`, na raiz, para o `make shellcheck` do CI seguir os `.` entre scripts (cada linha `. arquivo` deste plano leva acima `# shellcheck source=<caminho relativo ao próprio script>`):

```
source-path=SCRIPTDIR
external-sources=true
```

- [ ] **Step 3: Write the failing test**

`infra/scripts/tests/lib.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"
# shellcheck source=../lib.sh
. "$scripts_dir/lib.sh"

test_semver_valid() {
  for v in 0.1.0 1.2.3 10.20.30 1.0.0-rc.1 1.0.0-alpha-2.x; do
    semver_valid "$v" || fail "$v must be valid"
  done
  for v in "" latest v1.2.3 1.2 1.2.3.4 01.2.3 1.2.3- "1.2.3 " 1.2.3+build; do
    if semver_valid "$v"; then fail "'$v' must be invalid"; fi
  done
}

test_semver_cmp_follows_semver_precedence() {
  # semver.org §11, lowest first.
  set -- 1.0.0-alpha 1.0.0-alpha.1 1.0.0-alpha.beta 1.0.0-beta 1.0.0-beta.2 1.0.0-beta.11 \
    1.0.0-rc.1 1.0.0 1.0.1 1.9.0 1.10.0 2.0.0
  local prev=""
  for v in "$@"; do
    if [ -n "$prev" ]; then
      assert_eq "$(semver_cmp "$prev" "$v")" -1 "$prev < $v"
      assert_eq "$(semver_cmp "$v" "$prev")" 1 "$v > $prev"
    fi
    assert_eq "$(semver_cmp "$v" "$v")" 0 "$v = $v"
    prev="$v"
  done
}

test_env_value_and_set_env_value() {
  SFM_ENV_FILE="$sandbox/t/.env"
  printf '%s\n' '# comment' 'SFM_VERSION=1.0.0' 'SFM_SECRET_KEY=abc+/def==' 'QUOTED="1.2.3"' >"$SFM_ENV_FILE"
  chmod 600 "$SFM_ENV_FILE"
  assert_eq "$(env_value SFM_VERSION)" 1.0.0 "plain value"
  assert_eq "$(env_value SFM_SECRET_KEY)" 'abc+/def==' "value with = and /"
  assert_eq "$(env_value QUOTED)" 1.2.3 "quotes stripped"
  assert_eq "$(env_value MISSING)" "" "absent"
  set_env_value SFM_VERSION 1.1.0
  set_env_value SFM_NEW yes
  assert_eq "$(env_value SFM_VERSION)" 1.1.0 "replaced"
  assert_eq "$(env_value SFM_NEW)" yes "appended"
  assert_eq "$(grep -c '^SFM_VERSION=' "$SFM_ENV_FILE")" 1 "one SFM_VERSION line"
  assert_eq "$(sed -n 1p "$SFM_ENV_FILE")" '# comment' "other lines kept"
  assert_eq "$(ls -l "$SFM_ENV_FILE" | cut -c1-10)" "-rw-------" "mode kept"
  assert_eq "$(ls -A "$sandbox/t")" ".env" "no temporary file left"
}

run_tests
```

- [ ] **Step 4: Run test to verify it fails**

Run: `bash infra/scripts/tests/lib.test.sh`
Expected: FAIL, com `infra/scripts/lib.sh: No such file or directory`.

- [ ] **Step 5: Implement `infra/scripts/lib.sh`**

Conforme a interface. `set_env_value` escreve num `mktemp "${SFM_ENV_FILE}.XXXXXX"` com `awk` (imprime `VAR=VALUE` no lugar da primeira linha que começa com `VAR=`, descarta as seguintes, acrescenta no fim se não houver nenhuma), copia com `cat tmp > "$SFM_ENV_FILE"` (preserva dono e modo, ao contrário de `mv`) e apaga o temporário. `semver_cmp` compara maior, menor e patch como números; sem pré-versão vence com pré-versão; pré-versões comparam identificador por identificador (separados por `.`): dois numéricos como números, numérico perde para alfanumérico, dois alfanuméricos pela ordem ASCII (`LC_ALL=C sort`), e quem acaba antes perde. Nada de `[[ ]]`, arrays associativos nem `${var,,}`: o bash do macOS é o 3.2.

- [ ] **Step 6: Run test to verify it passes**

Run: `bash infra/scripts/tests/lib.test.sh`
Expected: três linhas `ok test_...` e `PASS`.

- [ ] **Step 7: Acrescentar `infra-test` ao `Makefile` da raiz**

```make
INFRA_TESTS := $(filter-out infra/scripts/tests/caddy.test.sh,$(wildcard infra/scripts/tests/*.test.sh))

.PHONY: infra-test

infra-test:
	@for t in $(INFRA_TESTS); do echo "== $$t"; bash $$t || exit 1; done
```

Run: `make infra-test`
Expected: `== infra/scripts/tests/lib.test.sh` e `PASS`; código de saída 0 (verificado com GNU Make 3.81).

- [ ] **Step 8: Commit**

```bash
chmod +x infra/scripts/tests/stubs/docker
git add .shellcheckrc infra/scripts/lib.sh infra/scripts/tests Makefile
git commit -s -m "test(infra): add shared shell helpers and a fake docker for script tests"
```

---

### Task 2: Modelo de ambiente de produção e `prod-check.sh`

**Files:**
- Create: `infra/compose/prod/.env.example`
- Create: `infra/scripts/prod-check.sh` (executável)
- Test: `infra/scripts/tests/prod-check.test.sh`

**Interfaces:**
- Consumes: `testlib.sh` (Task 1).
- Produces:
  - `infra/compose/prod/.env.example`, com o conteúdo exato do Step 3. Os nomes de variável dele são a fonte para a Task 3 (Compose), a Task 9 (`configuration.md`) e o teste de documentação.
  - `prod-check.sh` lê só o próprio ambiente (o serviço `preflight` da Task 3 lhe passa as variáveis): `SFM_VERSION`, `SFM_POSTGRES_PASSWORD`, `SFM_SECRET_KEY`, `COMPOSE_PROFILES`, `SFM_DOMAIN`, `SFM_ACME_EMAIL`, `SFM_HTTP_PORT`, `SFM_HTTPS_PORT`, `SFM_QDRANT_URL`, `SFM_QDRANT_API_KEY`, `SFM_QDRANT_PREFIX`, e os arquivos `${SFM_CHECK_CERT_FILE:-/certs/cert.pem}` e `${SFM_CHECK_KEY_FILE:-/certs/key.pem}`. Imprime em stdout uma linha por problema, `ERROR <VAR>: <problema>. Fix: <correção>` ou `WARN  <VAR>: <problema>. Fix: <correção>` (dois espaços depois de `WARN`), e por último `prod-check: <N> error(s). Nothing was started.` (sai com 1) ou `prod-check: OK` (sai com 0). Avisos não mudam o código de saída. Nunca imprime o valor de uma variável secreta.
  - `prod-check.sh --key-check`: imprime os 16 primeiros dígitos hexadecimais de `sha256("sfm-key-check:" + SFM_SECRET_KEY)` (a string base64 como está no `.env`) e sai com 0; com a chave vazia, sai com 1. `backup.sh` grava esse valor e `restore.sh` o compara (Tasks 5 e 6).

  Regras, nesta ordem de verificação. Mensagens exatas (os testes conferem):

  | Variável | Quando | Problema | Correção |
  |---|---|---|---|
  | `SFM_VERSION` | vazia | `is empty` | `set it to the release you install, for example 1.0.0` |
  | `SFM_VERSION` | `latest` em qualquer caixa | `is 'latest', which makes upgrades and rollbacks unpredictable` | `set it to a release such as 1.0.0` |
  | `SFM_VERSION` | não casa com `semver_valid` (Task 1) | `is not a release number` | `use the number of a release without the leading v, for example 1.0.0` |
  | `SFM_POSTGRES_PASSWORD` | vazia | `is empty` | `generate one with: head -c 24 /dev/urandom \| base64 \| tr '+/' '-_' \| tr -d '='` (a mesma correção nas quatro linhas) |
  | `SFM_POSTGRES_PASSWORD` | em minúsculas, um de `change-me changeme change_me password postgres sfm secret example admin` | `is a placeholder or a well-known default` | idem |
  | `SFM_POSTGRES_PASSWORD` | algo fora de `[A-Za-z0-9_-]` | `has characters other than letters, digits, - and _ (it goes into a URL)` | idem |
  | `SFM_POSTGRES_PASSWORD` | menos de 16 caracteres | `is shorter than 16 characters` | idem |
  | `SFM_SECRET_KEY` | vazia | `is empty` | `generate one with: head -c 32 /dev/urandom \| base64` (a mesma nas quatro) |
  | `SFM_SECRET_KEY` | placeholder (a mesma lista) | `is a placeholder or a well-known default` | idem |
  | `SFM_SECRET_KEY` | `base64 --decode` não dá exatamente 32 bytes | `is not 32 bytes encoded in base64` | idem |
  | `SFM_SECRET_KEY` | menos de 8 valores de byte distintos | `is not random (it repeats the same few bytes)` | idem |
  | `COMPOSE_PROFILES` | um item fora de `http tls-provided tls-auto qdrant` | `has an unknown profile '<item>'` | `use http, tls-provided or tls-auto, plus qdrant for the bundled vector database` |
  | `COMPOSE_PROFILES` | número de modos de rede diferente de 1 | `must name exactly one network mode (found <n>)` | `set it to http, tls-provided or tls-auto, optionally followed by ,qdrant` |
  | `COMPOSE_PROFILES` (WARN) | modo `http` | `network mode http sends everything unencrypted` | `use it only on a private network or a VPN; otherwise switch to tls-provided or tls-auto` |
  | `SFM_DOMAIN` | `tls-auto`, vazio | `is empty` | `set it to the public DNS name of this server, e.g. files.example.com` |
  | `SFM_DOMAIN` | `tls-auto`, em minúsculas não casa `^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,}$` ou termina no rótulo `localhost`, `local`, `internal`, `lan`, `test`, `example`, `invalid` ou `home.arpa` | `is not a public DNS name, so no certificate authority will issue a certificate for it` | `use a public name, or switch to tls-provided or http` |
  | `SFM_ACME_EMAIL` | `tls-auto`, não casa `^[^@ ]+@[^@ ]+\.[^@ ]+$` | `is not an e-mail address` | `set it to an address you read; the certificate authority uses it for account notices` |
  | `SFM_ACME_EMAIL` | `tls-auto`, termina em `@example.com`, `.org` ou `.net` | `uses an example domain, which certificate authorities reject` | `set it to a real address` |
  | `SFM_HTTPS_PORT` (WARN) | `tls-auto`, `SFM_HTTP_PORT` ≠ 80 e `SFM_HTTPS_PORT` ≠ 443 | `neither port 80 nor 443 is published, and the certificate authority connects to one of them` | `publish 80 or 443, or forward them from your router to these ports` |
  | `SFM_DOMAIN` | `tls-provided`, vazio | `is empty` | `set it to the name clients use, which the certificate must cover` |
  | `SFM_TLS_CERT_FILE` | `tls-provided`, arquivo vazio ou sem `-----BEGIN CERTIFICATE-----` | `is unset, empty or not a PEM certificate` | `point it at the certificate chain file (PEM) on this host, as an absolute path` |
  | `SFM_TLS_CERT_FILE` | `tls-provided`, há `openssl` e `openssl x509 -checkend 0` falha | `has expired` | `renew the certificate, then start again` |
  | `SFM_TLS_KEY_FILE` | `tls-provided`, vazio ou sem `PRIVATE KEY-----` | `is unset, empty or not a PEM private key` | `point it at the private key file (PEM) on this host, as an absolute path` |
  | `SFM_TLS_KEY_FILE` | `tls-provided`, contém `ENCRYPTED` | `is protected by a passphrase, which the proxy cannot ask for` | `store the key without a passphrase, readable only by root` |
  | `SFM_TLS_KEY_FILE` | `tls-provided`, há `openssl` e a chave pública do certificado (`openssl x509 -pubkey -noout \| openssl pkey -pubin -outform DER`) difere da da chave (`openssl pkey -pubout -outform DER`) | `does not belong to the certificate in SFM_TLS_CERT_FILE` | `use the key that was generated with this certificate` |
  | `SFM_QDRANT_URL` | perfil `qdrant` e URL definida | `is set while the bundled vector database is enabled` | `either remove qdrant from COMPOSE_PROFILES or leave SFM_QDRANT_URL empty` |
  | `SFM_QDRANT_URL` | sem perfil `qdrant` e URL vazia | `is empty and the bundled vector database is not enabled` | `add qdrant to COMPOSE_PROFILES, or set SFM_QDRANT_URL to host:port of the gRPC endpoint of your own` |
  | `SFM_QDRANT_URL` | sem perfil `qdrant`, não casa `^[A-Za-z0-9.-]+:[0-9]+$` nem `^\[[0-9A-Fa-f:]+\]:[0-9]+$` | `is not host:port` | `write it without a scheme, for example 10.0.0.5:6334` |
  | `SFM_QDRANT_API_KEY` (WARN) | sem perfil `qdrant` e chave vazia | `is empty, so anyone who reaches your vector database can read the index` | `enable an API key there and set it here` |
  | `SFM_QDRANT_PREFIX` | não casa `^[a-z][a-z0-9_]{0,31}$` (vazio vale `sfm`) | `must start with a lowercase letter and contain only lowercase letters, digits and _ (32 at most)` | `use a prefix such as sfm` |

- [ ] **Step 1: Write the failing test**

`infra/scripts/tests/prod-check.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

check="$scripts_dir/prod-check.sh"
good_pw="Zq7-fK2_mX9pL4vT8sWb"
good_key="$(head -c 32 /dev/urandom | base64)"

# check_with VAR=value... runs the check with the variables of a valid "http + bundled qdrant"
# installation plus the given ones (later values win). Sets $out and $code.
check_with() {
  set +e
  out="$(env -i PATH="$PATH" SFM_POSTGRES_PASSWORD="$good_pw" SFM_SECRET_KEY="$good_key" \
    SFM_VERSION=1.0.0 COMPOSE_PROFILES=http,qdrant SFM_QDRANT_PREFIX=sfm "$@" bash "$check" 2>&1)"
  code=$?
  set -e
}

test_accepts_a_valid_http_installation() {
  check_with
  assert_eq "$code" 0 "exit code"
  assert_contains "$out" "prod-check: OK" "final line"
  assert_contains "$out" "WARN  COMPOSE_PROFILES: network mode http sends everything unencrypted" "http warning"
}

test_rejects_the_template_as_is() {
  check_with SFM_POSTGRES_PASSWORD= SFM_SECRET_KEY= SFM_VERSION=
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "ERROR SFM_VERSION: is empty. Fix: set it to the release you install, for example 1.0.0" "empty version"
  assert_contains "$out" "ERROR SFM_POSTGRES_PASSWORD: is empty. Fix: generate one with: head -c 24 /dev/urandom" "empty password"
  assert_contains "$out" "ERROR SFM_SECRET_KEY: is empty. Fix: generate one with: head -c 32 /dev/urandom | base64" "empty key"
  assert_contains "$out" "prod-check: 3 error(s). Nothing was started." "summary"
}

test_rejects_placeholders_and_weak_secrets() {
  check_with SFM_POSTGRES_PASSWORD=change-me
  assert_contains "$out" "ERROR SFM_POSTGRES_PASSWORD: is a placeholder or a well-known default" "placeholder password"
  check_with SFM_POSTGRES_PASSWORD=Short-1
  assert_contains "$out" "ERROR SFM_POSTGRES_PASSWORD: is shorter than 16 characters" "short password"
  check_with "SFM_POSTGRES_PASSWORD=has/slash:and@at-sign-123"
  assert_contains "$out" "ERROR SFM_POSTGRES_PASSWORD: has characters other than letters, digits, - and _" "password charset"
  check_with SFM_SECRET_KEY=change-me
  assert_contains "$out" "ERROR SFM_SECRET_KEY: is a placeholder or a well-known default" "placeholder key"
  check_with SFM_SECRET_KEY=dG9vLXNob3J0
  assert_contains "$out" "ERROR SFM_SECRET_KEY: is not 32 bytes encoded in base64" "short key"
  check_with SFM_SECRET_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
  assert_contains "$out" "ERROR SFM_SECRET_KEY: is not random" "all-zero key"
  assert_eq "$code" 1 "exit code"
}

test_never_prints_a_secret() {
  check_with SFM_POSTGRES_PASSWORD=has/slash:and@at-sign-123 SFM_SECRET_KEY=dG9vLXNob3J0
  assert_not_contains "$out" "has/slash" "password value"
  assert_not_contains "$out" "dG9vLXNob3J0" "key value"
  check_with
  assert_not_contains "$out" "$good_pw" "valid password value"
  assert_not_contains "$out" "$good_key" "valid key value"
}

test_version_must_be_a_release_number() {
  for bad in latest LATEST v1.0.0 1.0 main; do
    check_with "SFM_VERSION=$bad"
    assert_eq "$code" 1 "exit code for '$bad'"
    assert_contains "$out" "ERROR SFM_VERSION: " "version '$bad'"
  done
  check_with SFM_VERSION=latest
  assert_contains "$out" "ERROR SFM_VERSION: is 'latest', which makes upgrades and rollbacks unpredictable" "latest"
  check_with SFM_VERSION=1.2.0-rc.1
  assert_eq "$code" 0 "pre-release"
}

test_requires_exactly_one_network_mode() {
  check_with COMPOSE_PROFILES=qdrant
  assert_contains "$out" "ERROR COMPOSE_PROFILES: must name exactly one network mode (found 0)" "no mode"
  check_with COMPOSE_PROFILES=http,tls-auto,qdrant
  assert_contains "$out" "ERROR COMPOSE_PROFILES: must name exactly one network mode (found 2)" "two modes"
  check_with COMPOSE_PROFILES=http,qdrnt
  assert_contains "$out" "ERROR COMPOSE_PROFILES: has an unknown profile 'qdrnt'" "typo"
  assert_eq "$code" 1 "exit code"
}

test_tls_auto_requires_a_public_domain_and_an_email() {
  check_with COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=files.example.org SFM_ACME_EMAIL=ops@syvoray.org
  assert_eq "$code" 0 "valid tls-auto"
  for bad in "" nas.local 192.168.1.10 localhost sfm.internal files.lan nodots; do
    check_with COMPOSE_PROFILES=tls-auto,qdrant "SFM_DOMAIN=$bad" SFM_ACME_EMAIL=ops@syvoray.org
    assert_eq "$code" 1 "exit code for domain '$bad'"
    assert_contains "$out" "ERROR SFM_DOMAIN: " "domain '$bad'"
  done
  check_with COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=nas.local SFM_ACME_EMAIL=ops@syvoray.org
  assert_contains "$out" "is not a public DNS name, so no certificate authority will issue a certificate for it. Fix: use a public name, or switch to tls-provided or http" "domain fix"
  check_with COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=files.example.org SFM_ACME_EMAIL=
  assert_contains "$out" "ERROR SFM_ACME_EMAIL: is not an e-mail address" "missing email"
  check_with COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=files.example.org SFM_ACME_EMAIL=admin@example.com
  assert_contains "$out" "ERROR SFM_ACME_EMAIL: uses an example domain" "example email"
  check_with COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=files.example.org SFM_ACME_EMAIL=ops@syvoray.org \
    SFM_HTTP_PORT=8080 SFM_HTTPS_PORT=8443
  assert_eq "$code" 0 "other ports only warn"
  assert_contains "$out" "WARN  SFM_HTTPS_PORT: neither port 80 nor 443 is published" "ports warning"
}

make_cert() { # dir common-name days
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days "$3" \
    -subj "/CN=$2" -addext "subjectAltName=DNS:$2" -keyout "$1/key.pem" -out "$1/cert.pem" 2>/dev/null
}

test_tls_provided_checks_the_certificate_files() {
  local d="$sandbox/t/certs" o="$sandbox/t/other"
  mkdir -p "$d" "$o"
  make_cert "$d" files.example.org 2
  make_cert "$o" files.example.org 2
  local tls="COMPOSE_PROFILES=tls-provided,qdrant SFM_DOMAIN=files.example.org"

  # shellcheck disable=SC2086
  check_with $tls "SFM_CHECK_CERT_FILE=$d/cert.pem" "SFM_CHECK_KEY_FILE=$d/key.pem"
  assert_eq "$code" 0 "valid pair"

  # shellcheck disable=SC2086
  check_with $tls SFM_CHECK_CERT_FILE=/dev/null SFM_CHECK_KEY_FILE=/dev/null
  assert_eq "$code" 1 "unset files"
  assert_contains "$out" "ERROR SFM_TLS_CERT_FILE: is unset, empty or not a PEM certificate" "cert unset"
  assert_contains "$out" "ERROR SFM_TLS_KEY_FILE: is unset, empty or not a PEM private key" "key unset"

  # shellcheck disable=SC2086
  check_with $tls "SFM_CHECK_CERT_FILE=$d/cert.pem" "SFM_CHECK_KEY_FILE=$o/key.pem"
  assert_contains "$out" "ERROR SFM_TLS_KEY_FILE: does not belong to the certificate in SFM_TLS_CERT_FILE" "mismatched pair"

  printf -- '-----BEGIN ENCRYPTED PRIVATE KEY-----\nMIIB\n-----END ENCRYPTED PRIVATE KEY-----\n' >"$sandbox/t/enc.pem"
  # shellcheck disable=SC2086
  check_with $tls "SFM_CHECK_CERT_FILE=$d/cert.pem" "SFM_CHECK_KEY_FILE=$sandbox/t/enc.pem"
  assert_contains "$out" "ERROR SFM_TLS_KEY_FILE: is protected by a passphrase" "encrypted key"

  check_with COMPOSE_PROFILES=tls-provided,qdrant SFM_DOMAIN= "SFM_CHECK_CERT_FILE=$d/cert.pem" "SFM_CHECK_KEY_FILE=$d/key.pem"
  assert_contains "$out" "ERROR SFM_DOMAIN: is empty" "domain"
}

test_vector_database_is_bundled_or_external_never_both() {
  check_with COMPOSE_PROFILES=http
  assert_contains "$out" "ERROR SFM_QDRANT_URL: is empty and the bundled vector database is not enabled" "neither"
  check_with COMPOSE_PROFILES=http,qdrant SFM_QDRANT_URL=10.0.0.5:6334
  assert_contains "$out" "ERROR SFM_QDRANT_URL: is set while the bundled vector database is enabled" "both"
  check_with COMPOSE_PROFILES=http SFM_QDRANT_URL=http://10.0.0.5:6334
  assert_contains "$out" "ERROR SFM_QDRANT_URL: is not host:port" "scheme"
  check_with COMPOSE_PROFILES=http SFM_QDRANT_URL=qdrant.lan:6334
  assert_eq "$code" 0 "external without key is allowed"
  assert_contains "$out" "WARN  SFM_QDRANT_API_KEY: is empty" "external without key warns"
  check_with COMPOSE_PROFILES=http SFM_QDRANT_URL=10.0.0.5:6334 SFM_QDRANT_API_KEY=k SFM_QDRANT_PREFIX=Bad-Prefix
  assert_contains "$out" "ERROR SFM_QDRANT_PREFIX: must start with a lowercase letter" "prefix"
}

test_key_check_prints_a_fingerprint_not_the_key() {
  set +e
  a="$(env -i PATH="$PATH" SFM_SECRET_KEY="$good_key" bash "$check" --key-check)"
  b="$(env -i PATH="$PATH" SFM_SECRET_KEY="AAAA$good_key" bash "$check" --key-check)"
  set -e
  printf '%s' "$a" | grep -Eq '^[0-9a-f]{16}$' || fail "fingerprint '$a' is not 16 hex digits"
  [ "$a" != "$b" ] || fail "different keys must have different fingerprints"
  assert_not_contains "$a" "$good_key" "key value"
  set +e
  env -i PATH="$PATH" bash "$check" --key-check >/dev/null 2>&1
  code=$?
  set -e
  assert_eq "$code" 1 "empty key"
}

run_tests
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/scripts/tests/prod-check.test.sh`
Expected: FAIL em `test_accepts_a_valid_http_installation`, com `exit code: got '127', want '0'` (o script ainda não existe).

- [ ] **Step 3: Criar `infra/compose/prod/.env.example`**

Conteúdo exato:

```
# Syvoray File Master - production environment (docs/hosting/configuration.md).
#
# Copy this file to .env in the same directory, fill it in, then run:
#   chmod 600 .env
#   ../../scripts/prod.sh check
#
# Docker Compose reads it: one VARIABLE=value per line, no quotes, no spaces around "=".
# Never commit .env: it holds the secrets of this installation. Keep a copy of it, or at least of
# SFM_SECRET_KEY, outside this host: a backup can only be restored together with that key.

# --- Required -------------------------------------------------------------------------

# Release to run, without the leading "v", for example 1.0.0. Never "latest".
SFM_VERSION=

# Database password: letters, digits, "-" and "_" only (it goes into a URL), 16 characters or more.
# Generate one with: head -c 24 /dev/urandom | base64 | tr '+/' '-_' | tr -d '='
SFM_POSTGRES_PASSWORD=

# Master key, 32 random bytes in base64. It encrypts the AI provider credentials and signs
# sessions and content links. Generate it with: head -c 32 /dev/urandom | base64
SFM_SECRET_KEY=

# What runs besides the core services, comma separated:
#   exactly one network mode: http | tls-provided | tls-auto   (docs/hosting/network.md)
#   plus "qdrant" for the bundled vector database; leave it out to use your own (see below)
COMPOSE_PROFILES=http,qdrant

# --- Network (docs/hosting/network.md) --------------------------------------------------

# Address and ports the proxy publishes on this host. In http mode, prefer the LAN or VPN
# address of the host over 0.0.0.0 when the host is also reachable from the internet.
SFM_BIND_ADDR=0.0.0.0
SFM_HTTP_PORT=80
SFM_HTTPS_PORT=443

# tls-provided and tls-auto: the name clients use, for example files.example.org
SFM_DOMAIN=

# tls-provided: certificate chain and private key in PEM, as absolute paths on this host.
SFM_TLS_CERT_FILE=
SFM_TLS_KEY_FILE=

# tls-auto: an address you read; the certificate authority sends account notices to it.
SFM_ACME_EMAIL=
# tls-auto: the ACME directory. Default: Let's Encrypt. For a dry run use
# https://acme-staging-v02.api.letsencrypt.org/directory
#SFM_ACME_CA=

# Only when another proxy sits in front of this one: its address ranges (CIDR, separated by
# spaces), so that the address of the real client is kept.
#SFM_PROXY_TRUSTED_PROXIES=

# Address range of the Docker network "edge" between the proxy and the server. The server believes
# X-Forwarded-For only from this range. Change it only when it overlaps another network of this host.
#SFM_EDGE_SUBNET=172.31.255.0/24

# --- Vector database (docs/hosting/vector-database.md) ----------------------------------

# Leave empty to use the bundled Qdrant. To use your own, remove "qdrant" from COMPOSE_PROFILES
# and set host:port of its gRPC endpoint (usually 6334), and its API key.
SFM_QDRANT_URL=
SFM_QDRANT_API_KEY=
# true when your own Qdrant serves gRPC over TLS. The bundled one does not.
SFM_QDRANT_TLS=false
# Collections are created with this prefix, so they can live next to other collections.
SFM_QDRANT_PREFIX=sfm

# --- AI and privacy (docs/hosting/privacy.md) -------------------------------------------

# deny: the server never opens an AI connection to an address outside loopback and private networks.
SFM_AI_EXTERNAL=allow
#SFM_AI_LOCAL_HOSTS=
# Optional file that declares AI connections, models and roles on the first start; put it in
# ./config/ and the variables it names in ./config/ai.env (format: docs/ai/bootstrap.md).
#SFM_AI_BOOTSTRAP_FILE=/etc/sfm/ai-bootstrap.yaml
#SFM_SEARCH_STRICT=false

# --- Operations (docs/hosting/operations.md, docs/hosting/sizing.md) --------------------

# Prometheus metrics of the server and of the worker, published on 127.0.0.1 only.
SFM_METRICS_PORT=9090
SFM_WORKER_METRICS_PORT=9091

# Memory limit of each service.
SFM_MEM_SERVER=1g
SFM_MEM_WORKER=4g
SFM_MEM_POSTGRES=2g
SFM_MEM_QDRANT=4g
SFM_MEM_TIKA=2g

# Where backup.sh writes backups (docs/hosting/backup-restore.md). Default: /var/backups/sfm
#SFM_BACKUP_DIR=/var/backups/sfm

# Folder whose subfolders "sfm admin import /import/<name>" can import, mounted read-only in the
# server and the worker (docs/hosting/operations.md). Default: ./import next to this file.
#SFM_IMPORT_DIR=./import

# Image to run. Change it only if you build your own.
#SFM_IMAGE=ghcr.io/syvoray/sfm-server

# --- Server defaults: uncomment a line to change it (docs/hosting/configuration.md) -----
#SFM_LOG_LEVEL=info
#SFM_DB_CONNECT_TIMEOUT=30s
#SFM_AUTO_MIGRATE=true
#SFM_SHUTDOWN_TIMEOUT=15s
#SFM_MAX_UPLOAD_BYTES=53687091200
#SFM_ACCESS_TOKEN_TTL=15m
#SFM_REFRESH_TOKEN_TTL=1440h
#SFM_CONTENT_URL_TTL=6h
#SFM_UPLOAD_TTL=168h
#SFM_TRASH_RETENTION=720h
#SFM_VERSION_KEEP=10
#SFM_PROBE_CONCURRENCY=2
#SFM_TOOL_TIMEOUT=2m
#SFM_TOOL_MEMORY_MB=2048
#SFM_AI_HEALTH_INTERVAL=15s
#SFM_VISION_MAX_PDF_PAGES=50
#SFM_MEDIA_MAX_ANALYZED=4h
#SFM_NOTE_MAX_DURATION=10m
#SFM_SEARCH_RERANK_CANDIDATES=64
#SFM_EMBED_DIMENSIONS=0
```

- [ ] **Step 4: Implement `infra/scripts/prod-check.sh`**

Conforme a interface e a tabela. Ele roda dentro da imagem `postgres:18` (Debian), então só usa `bash`, `base64`, `od`, `fold`, `sort`, `grep`, `tr`, `wc`, `sha256sum` (ou `shasum -a 256`, para os testes no macOS) e, quando houver, `openssl`. O texto de cabeçalho em comentário diz o que o script faz, as duas formas de chamar e que ele nunca imprime um segredo.

- [ ] **Step 5: Run test to verify it passes**

Run: `bash infra/scripts/tests/prod-check.test.sh`
Expected: dez linhas `ok test_...` e `PASS`.

- [ ] **Step 6: Commit**

```bash
git add infra/compose/prod/.env.example infra/scripts/prod-check.sh infra/scripts/tests/prod-check.test.sh
git commit -s -m "feat(infra): add the production environment template and its preflight check"
```

---

### Task 3: Compose de produção, paridade com o desenvolvimento e `prod.sh`

**Files:**
- Create: `infra/compose/prod/docker-compose.yml`, `infra/compose/prod/config/README.md`
- Create: `infra/scripts/prod.sh` (executável)
- Modify: `.gitignore`, `Makefile` (alvo `compose-config`)
- Test: `infra/scripts/tests/compose-prod.test.sh`, `infra/scripts/tests/prod.test.sh`

**Interfaces:**
- Consumes: `lib.sh`, `testlib.sh` (Task 1); `.env.example` e `prod-check.sh` (Task 2); do Compose de desenvolvimento, as imagens de `postgres`, `qdrant` e `tika`, as variáveis `SFM_*` de `server` e `worker`, a verificação de saúde do `worker` (`["CMD", "/usr/local/bin/sfm", "healthcheck", "--metrics"]`, P02 parte B, contrato §3.5) e a montagem `${SFM_IMPORT_DIR:-./import}:/import:ro` (P02 parte B); `SFM_TRUSTED_PROXIES` do servidor (P02 parte A: IPs ou CIDRs separados por vírgula; contrato §3.2).
- Produces:
  - Projeto Compose `sfm-prod`. Serviços: `preflight` (sem perfil; roda e sai), `postgres`, `tika`, `server`, `worker` (sem perfil); `qdrant` (perfil `qdrant`); `proxy-http`, `proxy-tls-provided`, `proxy-tls-auto` (perfis `http`, `tls-provided`, `tls-auto`); `data-tool` (perfil `tools`, nunca sobe com `up`: `entrypoint` `/usr/bin/env`, sem rede, volume `data` em `/var/lib/sfm`, para `backup.sh` e `restore.sh`). Volumes: `pgdata`, `data`, `qdrant`, `caddy_data`, `caddy_config`. Redes: `backend` e `extract` (`internal`), `edge` (sub-rede fixa `${SFM_EDGE_SUBNET:-172.31.255.0/24}`).
  - Os proxies montam `./caddy` em `/etc/caddy` (Task 4) e `server` e `worker` montam `./config` em `/etc/sfm` (somente leitura), onde fica o arquivo opcional de bootstrap da IA (formato do P04, `docs/ai/bootstrap.md`); leem as variáveis de `./config/ai.env`, quando ele existe, que são as que o arquivo de bootstrap cita (`${AI_HOST}`, `${OPENROUTER_API_KEY}`…; nunca sobrepõem uma variável `SFM_*` da pilha); e montam `${SFM_IMPORT_DIR:-./import}` em `/import`, somente leitura, para `sfm admin import`.
  - O `server` acredita em `X-Forwarded-For` só vindo da rede `edge`, onde só o proxy fala com ele: `SFM_TRUSTED_PROXIES` recebe `${SFM_EDGE_SUBNET:-172.31.255.0/24}`. A variável dos proxies (as faixas de um proxy de fora em que o Caddy confia) chama-se `SFM_PROXY_TRUSTED_PROXIES`, para não se confundir com a do servidor.
  - Portas publicadas: só `${SFM_BIND_ADDR:-0.0.0.0}:${SFM_HTTP_PORT:-80}:80` (os três proxies) e `…:${SFM_HTTPS_PORT:-443}:443` (os dois TLS); métricas em `127.0.0.1:${SFM_METRICS_PORT:-9090}` (`server`) e `127.0.0.1:${SFM_WORKER_METRICS_PORT:-9091}` (`worker`).
  - CLI:
    ```
    prod.sh check            docker compose run --rm --no-deps -T preflight; warns when .env is world-readable
    prod.sh up [ARGS...]     check; removes containers of profiles no longer in COMPOSE_PROFILES
                             (docker ps -aq --filter label=com.docker.compose.project=<p>
                              --filter label=com.docker.compose.service=<s>, then docker rm -f);
                             docker compose up -d --wait ARGS...; then, if GET http://server:8080/v1/setup
                             (wget inside the running proxy) answers "needed":true, warns once:
                             "sfm: WARNING: this server has no administrator yet, and whoever reaches it first can become one."
                             "sfm: Create it now: docs/hosting/install.md#create-the-first-administrator"
    prod.sh pull [ARGS...]   check; docker compose pull ARGS...
    prod.sh COMMAND [ARGS]   docker compose COMMAND ARGS... for the stack (ps, logs, exec, restart, down…)
    no arguments             usage on stderr ("Usage: prod.sh check | up [ARGS...] | pull [ARGS...] | COMMAND [ARGS...]"), exit 2
    ```
  - `make compose-config` passa a validar também o Compose de produção, com todos os perfis.

- [ ] **Step 1: Write the failing tests**

`infra/scripts/tests/compose-prod.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Policy tests of the production Compose file. They render it with "docker compose config"
# (no Docker daemon needed) for each network mode and check the rendered JSON with jq.
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

prod_dir="$repo_root/infra/compose/prod"
dev_file="$repo_root/infra/compose/docker-compose.yml"
long_running='["postgres","qdrant","tika","server","worker","proxy-http","proxy-tls-provided","proxy-tls-auto"]'

# make_env VAR=value... copies .env.example to $sandbox/t/.env with the required values
# filled in and the given ones replaced or added.
make_env() {
  local f="$sandbox/t/.env" kv
  cp "$prod_dir/.env.example" "$f"
  for kv in SFM_VERSION=1.2.3 SFM_POSTGRES_PASSWORD=Zq7-fK2_mX9pL4vT8sWb \
    "SFM_SECRET_KEY=$(head -c 32 /dev/urandom | base64)" "$@"; do
    grep -v "^${kv%%=*}=" "$f" >"$f.tmp" || true
    printf '%s\n' "$kv" >>"$f.tmp"
    mv "$f.tmp" "$f"
  done
}

# render prints the rendered configuration as JSON for the current $sandbox/t/.env.
render() {
  docker compose -p sfm-test -f "$prod_dir/docker-compose.yml" --env-file "$sandbox/t/.env" config --format json
}

services_of() { render | jq -c '.services | keys'; }

test_each_network_mode_runs_exactly_its_proxy() {
  make_env COMPOSE_PROFILES=http,qdrant
  assert_eq "$(services_of)" '["postgres","preflight","proxy-http","qdrant","server","tika","worker"]' "http"
  make_env COMPOSE_PROFILES=tls-provided SFM_QDRANT_URL=10.0.0.5:6334 SFM_DOMAIN=files.example.org \
    SFM_TLS_CERT_FILE=/etc/ssl/sfm/cert.pem SFM_TLS_KEY_FILE=/etc/ssl/sfm/key.pem
  assert_eq "$(services_of)" '["postgres","preflight","proxy-tls-provided","server","tika","worker"]' "tls-provided"
  make_env COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=files.example.org SFM_ACME_EMAIL=ops@syvoray.org
  assert_eq "$(services_of)" '["postgres","preflight","proxy-tls-auto","qdrant","server","tika","worker"]' "tls-auto"
}

test_every_service_waits_for_preflight() {
  make_env COMPOSE_PROFILES=http,qdrant
  local missing
  missing="$(render | jq -r '.services | to_entries[] | select(.key != "preflight")
    | select(.value.depends_on.preflight.condition != "service_completed_successfully") | .key')"
  assert_eq "$missing" "" "services that do not wait for preflight"
}

test_long_running_services_restart_rotate_logs_and_have_limits() {
  for mode in http,qdrant tls-auto,qdrant; do
    make_env "COMPOSE_PROFILES=$mode" SFM_DOMAIN=files.example.org SFM_ACME_EMAIL=ops@syvoray.org
    local bad
    bad="$(render | jq -r --argjson lr "$long_running" '.services | to_entries[]
      | select(.key as $k | $lr | index($k)) | .key as $k | .value
      | select(.restart != "unless-stopped" or .logging.driver != "json-file"
               or .logging.options["max-size"] != "10m" or .logging.options["max-file"] != "5"
               or (.deploy.resources.limits.memory // "") == "" or (.deploy.resources.limits.pids // 0) == 0
               or ((.security_opt // []) | index("no-new-privileges:true")) == null)
      | $k')"
    assert_eq "$bad" "" "services without restart policy, log rotation, limits or no-new-privileges ($mode)"
  done
}

test_health_checks() {
  make_env COMPOSE_PROFILES=http,qdrant
  local json
  json="$(render)"
  for s in postgres qdrant tika server worker proxy-http; do
    [ "$(jq -r --arg s "$s" '.services[$s].healthcheck.test | length' <<<"$json")" -gt 0 ] ||
      fail "$s has no health check"
  done
  assert_eq "$(jq -r '.services.server.healthcheck.test | join(" ")' <<<"$json")" "CMD /usr/local/bin/sfm healthcheck" "server check"
  # The worker answers /healthz on its metrics listener, 503 once the queue heartbeat is a minute old.
  assert_eq "$(jq -r '.services.worker.healthcheck.test | join(" ")' <<<"$json")" "CMD /usr/local/bin/sfm healthcheck --metrics" "worker check"
}

test_only_the_proxy_is_reachable_from_the_network() {
  for mode in "http,qdrant" "tls-auto,qdrant"; do
    make_env "COMPOSE_PROFILES=$mode" SFM_DOMAIN=files.example.org SFM_ACME_EMAIL=ops@syvoray.org
    local json public
    json="$(render)"
    public="$(jq -r '.services | to_entries[] | .key as $k | (.value.ports // [])[]
      | select(.host_ip != "127.0.0.1") | $k' <<<"$json" | sort -u)"
    case "$mode" in
      http*) assert_eq "$public" "proxy-http" "public ports ($mode)" ;;
      tls-auto*) assert_eq "$public" "proxy-tls-auto" "public ports ($mode)" ;;
    esac
    for s in postgres qdrant tika preflight; do
      assert_eq "$(jq -r --arg s "$s" '.services[$s].ports // [] | length' <<<"$json")" 0 "$s publishes a port"
    done
    assert_eq "$(jq -r '[.services.server.ports[] | "\(.host_ip):\(.published)->\(.target)"] | join(",")' <<<"$json")" \
      "127.0.0.1:9090->9090" "server metrics only on loopback"
    assert_eq "$(jq -r '[.services.worker.ports[] | "\(.host_ip):\(.published)->\(.target)"] | join(",")' <<<"$json")" \
      "127.0.0.1:9091->9090" "worker metrics only on loopback"
  done
}

test_data_stores_sit_on_internal_networks() {
  make_env COMPOSE_PROFILES=http,qdrant
  local json
  json="$(render)"
  assert_eq "$(jq -r '.networks.backend.internal' <<<"$json")" true "backend is internal"
  assert_eq "$(jq -r '.networks.extract.internal' <<<"$json")" true "extract is internal"
  assert_eq "$(jq -r '.services.postgres.networks | keys | join(",")' <<<"$json")" backend "postgres networks"
  assert_eq "$(jq -r '.services.qdrant.networks | keys | join(",")' <<<"$json")" backend "qdrant networks"
  assert_eq "$(jq -r '.services.tika.networks | keys | join(",")' <<<"$json")" extract "tika networks"
  assert_eq "$(jq -r '.services["proxy-http"].networks | keys | join(",")' <<<"$json")" edge "proxy networks"
  assert_eq "$(jq -r '.services.preflight.network_mode' <<<"$json")" none "preflight has no network"
}

test_server_believes_forwarded_headers_only_from_the_edge_network() {
  make_env COMPOSE_PROFILES=http,qdrant
  local json
  json="$(render)"
  assert_eq "$(jq -r '.networks.edge.ipam.config[0].subnet' <<<"$json")" 172.31.255.0/24 "edge subnet"
  assert_eq "$(jq -r '.services.server.environment.SFM_TRUSTED_PROXIES' <<<"$json")" 172.31.255.0/24 "server trusts the edge network"
  assert_eq "$(jq -r '.services["proxy-http"].environment | has("SFM_TRUSTED_PROXIES")' <<<"$json")" false "the proxy reads SFM_PROXY_TRUSTED_PROXIES"
  make_env COMPOSE_PROFILES=http,qdrant SFM_EDGE_SUBNET=10.89.7.0/24 SFM_PROXY_TRUSTED_PROXIES=192.0.2.0/24
  json="$(render)"
  assert_eq "$(jq -r '"\(.networks.edge.ipam.config[0].subnet) \(.services.server.environment.SFM_TRUSTED_PROXIES)"' <<<"$json")" \
    "10.89.7.0/24 10.89.7.0/24" "subnet and trust move together"
  assert_eq "$(jq -r '.services["proxy-http"].environment.SFM_PROXY_TRUSTED_PROXIES' <<<"$json")" 192.0.2.0/24 "outer proxy"
}

test_external_vector_database() {
  make_env COMPOSE_PROFILES=http SFM_QDRANT_URL=10.0.0.5:6334 SFM_QDRANT_API_KEY=k1 SFM_QDRANT_PREFIX=sfm_home SFM_QDRANT_TLS=true
  local json
  json="$(render)"
  assert_eq "$(jq -r '.services.qdrant // "absent"' <<<"$json")" absent "bundled qdrant"
  assert_eq "$(jq -r '.services.server.environment | "\(.SFM_QDRANT_URL) \(.SFM_QDRANT_API_KEY) \(.SFM_QDRANT_PREFIX) \(.SFM_QDRANT_TLS)"' <<<"$json")" \
    "10.0.0.5:6334 k1 sfm_home true" "server settings"
  assert_eq "$(jq -r '.services.server.depends_on.qdrant.required' <<<"$json")" false "qdrant is optional"
}

# config/ai.env holds the variables an AI bootstrap file names (docs/ai/bootstrap.md). The test
# renders a copy of the production directory, so it never writes into the repository.
test_ai_bootstrap_variables_reach_server_and_worker() {
  make_env COMPOSE_PROFILES=http,qdrant
  cp -R "$prod_dir" "$sandbox/t/prod"
  rm -f "$sandbox/t/prod/config/ai.env"
  local copy="$sandbox/t/prod/docker-compose.yml" json
  json="$(docker compose -p sfm-test -f "$copy" --env-file "$sandbox/t/.env" config --format json)"
  assert_eq "$(jq -r '.services.server.environment.AI_HOST' <<<"$json")" null "without config/ai.env"
  printf '%s\n' AI_HOST=192.0.2.20 OPENROUTER_API_KEY=sk-test SFM_DATA_DIR=/tmp/elsewhere >"$sandbox/t/prod/config/ai.env"
  json="$(docker compose -p sfm-test -f "$copy" --env-file "$sandbox/t/.env" config --format json)"
  for s in server worker; do
    assert_eq "$(jq -r --arg s "$s" '.services[$s].environment | "\(.AI_HOST) \(.OPENROUTER_API_KEY) \(.SFM_DATA_DIR)"' <<<"$json")" \
      "192.0.2.20 sk-test /var/lib/sfm" "config/ai.env in $s, without overriding the stack"
  done
}

test_template_needs_a_version() {
  cp "$prod_dir/.env.example" "$sandbox/t/.env"
  set +e
  out="$(render 2>&1)"
  code=$?
  set -e
  [ "$code" -ne 0 ] || fail "rendering the template as is must fail"
  assert_contains "$out" "set SFM_VERSION in .env to a release such as 1.0.0" "message"
}

test_images_match_the_development_stack() {
  make_env COMPOSE_PROFILES=http,qdrant
  local prod dev
  prod="$(render)"
  dev="$(docker compose -p sfm-test-dev -f "$dev_file" --env-file "$repo_root/infra/compose/.env.example" config --format json)"
  for s in postgres qdrant tika; do
    assert_eq "$(jq -r --arg s "$s" '.services[$s].image' <<<"$prod")" \
      "$(jq -r --arg s "$s" '.services[$s].image' <<<"$dev")" "image of $s"
  done
  for s in server worker; do
    local missing
    missing="$(jq -r --arg s "$s" --argjson p "$(jq --arg s "$s" '.services[$s].environment | keys' <<<"$prod")" \
      '.services[$s].environment | keys[] | select(startswith("SFM_")) | select(. as $k | $p | index($k) | not)' <<<"$dev")"
    assert_eq "$missing" "" "variables the development $s gets and the production $s does not"
    assert_eq "$(jq -c --arg s "$s" '[.services[$s].volumes[] | select(.target == "/import") | {type, read_only}]' <<<"$prod")" \
      '[{"type":"bind","read_only":true}]' "the import folder in $s (sfm admin import)"
  done
  assert_eq "$(jq -c '.services.worker.command' <<<"$prod")" "$(jq -c '.services.worker.command' <<<"$dev")" "worker command"
  assert_eq "$(jq -c '.services.worker.healthcheck.test' <<<"$prod")" "$(jq -c '.services.worker.healthcheck.test' <<<"$dev")" "worker health check"
}

run_tests
```

`infra/scripts/tests/prod.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

prod="$scripts_dir/prod.sh"

setup_env() { # COMPOSE_PROFILES value
  export SFM_ENV_FILE="$sandbox/t/.env"
  printf '%s\n' "SFM_VERSION=1.2.0" "COMPOSE_PROFILES=$1" >"$SFM_ENV_FILE"
  chmod 600 "$SFM_ENV_FILE"
  use_docker_stub
}

test_up_checks_first_then_waits_for_health() {
  setup_env http,qdrant
  run_script "$prod" up
  assert_eq "$code" 0 "exit code"
  assert_order "run --rm --no-deps -T preflight" "up -d --wait"
  assert_called "compose -p sfm-prod -f $repo_root/infra/compose/prod/docker-compose.yml --env-file $SFM_ENV_FILE up -d --wait"
}

test_up_stops_when_the_check_fails() {
  setup_env http,qdrant
  docker_rules <<'EOF'
case "$args" in *"run --rm --no-deps -T preflight"*) echo "ERROR SFM_SECRET_KEY: is empty. Fix: generate one"; exit 1 ;; esac
EOF
  run_script "$prod" up
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "ERROR SFM_SECRET_KEY: is empty" "check output shown"
  assert_not_called "up -d --wait"
}

test_up_removes_the_proxy_of_the_previous_mode() {
  setup_env tls-auto,qdrant
  docker_rules <<'EOF'
case "$args" in *"com.docker.compose.service=proxy-http"*) echo 1a2b3c ;; esac
EOF
  run_script "$prod" up
  assert_eq "$code" 0 "exit code"
  assert_contains "$out" "removing proxy-http: its profile is not in COMPOSE_PROFILES any more" "message"
  assert_called "rm -f 1a2b3c"
  assert_order "rm -f 1a2b3c" "up -d --wait"
  assert_not_called "com.docker.compose.service=proxy-tls-auto"
}

test_up_warns_while_there_is_no_administrator() {
  setup_env http,qdrant
  docker_rules <<'EOF'
case "$args" in *"exec -T proxy-http wget -q -O - http://server:8080/v1/setup"*) echo '{"needed":true}' ;; esac
EOF
  run_script "$prod" up
  assert_eq "$code" 0 "exit code"
  assert_contains "$out" "this server has no administrator yet" "reminder"
  docker_rules <<'EOF'
case "$args" in *"/v1/setup"*) echo '{"needed":false}' ;; esac
EOF
  run_script "$prod" up
  assert_not_contains "$out" "no administrator" "no reminder once set up"
}

test_check_warns_about_a_world_readable_env_file() {
  setup_env http,qdrant
  chmod 644 "$SFM_ENV_FILE"
  run_script "$prod" check
  assert_contains "$out" "can be read by every user of this host. Fix: chmod 600" "warning"
}

test_other_commands_go_to_compose() {
  setup_env http,qdrant
  run_script "$prod" logs --tail 5 server
  assert_eq "$code" 0 "exit code"
  assert_called "--env-file $SFM_ENV_FILE logs --tail 5 server"
  assert_not_called "preflight"
}

test_missing_env_file_says_how_to_create_it() {
  export SFM_ENV_FILE="$sandbox/t/missing/.env"
  use_docker_stub
  run_script "$prod" up
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "not found. Fix: cp $sandbox/t/missing/.env.example $SFM_ENV_FILE" "fix"
  run_script "$prod"
  assert_eq "$code" 2 "usage"
  assert_contains "$out" "Usage: prod.sh check | up" "usage text"
}

run_tests
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `bash infra/scripts/tests/compose-prod.test.sh; bash infra/scripts/tests/prod.test.sh`
Expected: o primeiro falha em `test_ai_bootstrap_variables_reach_server_and_worker` (`open .../t/prod/docker-compose.yml: no such file or directory` na saída do Compose); o segundo em `test_check_warns_about_a_world_readable_env_file`, porque `prod.sh` não existe.

- [ ] **Step 3: Criar `infra/compose/prod/docker-compose.yml`**

Conteúdo exato. Se a verificação inicial mostrou outra tag para `qdrant` ou `tika` no Compose de desenvolvimento, use a de lá.

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Production stack of SFM (docs/hosting/install.md). Start it with infra/scripts/prod.sh up;
# plain "docker compose" in this directory works too, and reads ./.env.
#
# - Only the proxy publishes ports to the network; metrics are published on 127.0.0.1 only.
# - "backend" and "extract" are internal networks: PostgreSQL, Qdrant and Tika cannot reach
#   anything outside this stack. The server and the worker also join "edge", because they call
#   the AI endpoints you configure, and your own Qdrant if you use one.
# - Only the proxy talks to the server over "edge", so the server believes X-Forwarded-For from
#   that network's address range (SFM_EDGE_SUBNET) and from nowhere else.
# - Every service waits for "preflight", which refuses missing or default secrets.
name: sfm-prod

x-logging: &logging
  driver: json-file
  options:
    max-size: "10m"
    max-file: "5"

x-service: &service
  restart: unless-stopped
  security_opt:
    - no-new-privileges:true
  logging: *logging

x-after-preflight: &after-preflight
  preflight:
    condition: service_completed_successfully

x-sfm: &sfm
  <<: *service
  image: ${SFM_IMAGE:-ghcr.io/syvoray/sfm-server}:${SFM_VERSION:?set SFM_VERSION in .env to a release such as 1.0.0}
  init: true
  cap_drop: [ALL]
  stop_grace_period: 30s
  volumes:
    - data:/var/lib/sfm
    - ./config:/etc/sfm:ro
    # Collections for "sfm admin import /import/<folder>", read-only: an import never changes its source.
    - ${SFM_IMPORT_DIR:-./import}:/import:ro
  networks: [backend, extract, edge]
  extra_hosts:
    - "host.docker.internal:host-gateway"
  # The variables an AI bootstrap file names (docs/ai/bootstrap.md). The settings below win over it.
  env_file:
    - path: ./config/ai.env
      required: false
  environment:
    SFM_HTTP_ADDR: ":8080"
    SFM_METRICS_ADDR: ":9090"
    SFM_LOG_FORMAT: json
    SFM_DATABASE_URL: postgres://sfm:${SFM_POSTGRES_PASSWORD:-}@postgres:5432/sfm?sslmode=disable
    SFM_SECRET_KEY: ${SFM_SECRET_KEY:-}
    SFM_DATA_DIR: /var/lib/sfm
    SFM_TRUSTED_PROXIES: ${SFM_EDGE_SUBNET:-172.31.255.0/24}
    SFM_TIKA_URL: http://tika:9998
    SFM_QDRANT_URL: ${SFM_QDRANT_URL:-qdrant:6334}
    SFM_QDRANT_API_KEY: ${SFM_QDRANT_API_KEY:-}
    SFM_QDRANT_TLS: ${SFM_QDRANT_TLS:-false}
    SFM_QDRANT_PREFIX: ${SFM_QDRANT_PREFIX:-sfm}
    SFM_AI_EXTERNAL: ${SFM_AI_EXTERNAL:-allow}
    # Passed through only when set in .env; otherwise the server's own default applies.
    SFM_LOG_LEVEL:
    SFM_DB_CONNECT_TIMEOUT:
    SFM_AUTO_MIGRATE:
    SFM_SHUTDOWN_TIMEOUT:
    SFM_MAX_UPLOAD_BYTES:
    SFM_ACCESS_TOKEN_TTL:
    SFM_REFRESH_TOKEN_TTL:
    SFM_CONTENT_URL_TTL:
    SFM_UPLOAD_TTL:
    SFM_TRASH_RETENTION:
    SFM_VERSION_KEEP:
    SFM_PROBE_CONCURRENCY:
    SFM_TOOL_TIMEOUT:
    SFM_TOOL_MEMORY_MB:
    SFM_AI_LOCAL_HOSTS:
    SFM_AI_BOOTSTRAP_FILE:
    SFM_AI_HEALTH_INTERVAL:
    SFM_VISION_MAX_PDF_PAGES:
    SFM_MEDIA_MAX_ANALYZED:
    SFM_NOTE_MAX_DURATION:
    SFM_SEARCH_STRICT:
    SFM_SEARCH_RERANK_CANDIDATES:
    SFM_EMBED_DIMENSIONS:

x-proxy: &proxy
  <<: *service
  image: caddy:2.11.9-alpine
  networks: [edge]
  depends_on:
    <<: *after-preflight
    server:
      condition: service_healthy
  healthcheck:
    test: ["CMD", "wget", "-q", "-O", "/dev/null", "http://127.0.0.1:2020/"]
    interval: 10s
    timeout: 3s
    retries: 3
  deploy:
    resources:
      limits:
        memory: 256m
        pids: 256

services:
  preflight:
    image: postgres:18
    restart: "no"
    network_mode: none
    read_only: true
    entrypoint: ["bash", "/opt/sfm/prod-check.sh"]
    environment:
      COMPOSE_PROFILES: ${COMPOSE_PROFILES:-}
      SFM_VERSION: ${SFM_VERSION:-}
      SFM_POSTGRES_PASSWORD: ${SFM_POSTGRES_PASSWORD:-}
      SFM_SECRET_KEY: ${SFM_SECRET_KEY:-}
      SFM_DOMAIN: ${SFM_DOMAIN:-}
      SFM_ACME_EMAIL: ${SFM_ACME_EMAIL:-}
      SFM_HTTP_PORT: ${SFM_HTTP_PORT:-80}
      SFM_HTTPS_PORT: ${SFM_HTTPS_PORT:-443}
      SFM_QDRANT_URL: ${SFM_QDRANT_URL:-}
      SFM_QDRANT_API_KEY: ${SFM_QDRANT_API_KEY:-}
      SFM_QDRANT_PREFIX: ${SFM_QDRANT_PREFIX:-sfm}
    volumes:
      - ../../scripts/prod-check.sh:/opt/sfm/prod-check.sh:ro
      - type: bind
        source: ${SFM_TLS_CERT_FILE:-/dev/null}
        target: /certs/cert.pem
        read_only: true
        bind:
          create_host_path: false
      - type: bind
        source: ${SFM_TLS_KEY_FILE:-/dev/null}
        target: /certs/key.pem
        read_only: true
        bind:
          create_host_path: false
    logging:
      driver: json-file
      options:
        max-size: "1m"
        max-file: "2"

  postgres:
    <<: *service
    image: postgres:18
    environment:
      POSTGRES_USER: sfm
      POSTGRES_DB: sfm
      POSTGRES_PASSWORD: ${SFM_POSTGRES_PASSWORD:-}
    volumes:
      # PostgreSQL 18 images keep data under /var/lib/postgresql/18, so the volume mounts here.
      - pgdata:/var/lib/postgresql
    networks: [backend]
    shm_size: 256mb
    stop_grace_period: 1m
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U sfm -d sfm"]
      interval: 5s
      timeout: 3s
      retries: 20
    depends_on: *after-preflight
    deploy:
      resources:
        limits:
          memory: ${SFM_MEM_POSTGRES:-2g}
          pids: 512

  qdrant:
    <<: *service
    profiles: [qdrant]
    image: qdrant/qdrant:v1.19.2
    environment:
      QDRANT__TELEMETRY_DISABLED: "true"
    volumes:
      - qdrant:/qdrant/storage
    networks: [backend]
    healthcheck:
      test: ["CMD-SHELL", "bash -c ':> /dev/tcp/127.0.0.1/6333'"]
      interval: 5s
      timeout: 3s
      retries: 20
    depends_on: *after-preflight
    deploy:
      resources:
        limits:
          memory: ${SFM_MEM_QDRANT:-4g}
          pids: 512

  tika:
    <<: *service
    image: apache/tika:4.2.0-2
    networks: [extract]
    healthcheck:
      test: ["CMD-SHELL", "bash -c ':> /dev/tcp/127.0.0.1/9998'"]
      interval: 5s
      timeout: 3s
      retries: 20
    depends_on: *after-preflight
    deploy:
      resources:
        limits:
          memory: ${SFM_MEM_TIKA:-2g}
          pids: 512

  server:
    <<: *sfm
    ports:
      - "127.0.0.1:${SFM_METRICS_PORT:-9090}:9090"
    healthcheck:
      test: ["CMD", "/usr/local/bin/sfm", "healthcheck"]
      interval: 10s
      timeout: 3s
      start_period: 30s
      retries: 3
    depends_on:
      <<: *after-preflight
      postgres:
        condition: service_healthy
      tika:
        condition: service_healthy
      qdrant:
        condition: service_healthy
        required: false
    deploy:
      resources:
        limits:
          memory: ${SFM_MEM_SERVER:-1g}
          pids: 512

  worker:
    <<: *sfm
    command: ["worker"]
    ports:
      - "127.0.0.1:${SFM_WORKER_METRICS_PORT:-9091}:9090"
    healthcheck:
      # The worker answers /healthz on its metrics listener (SFM_METRICS_ADDR), not on SFM_HTTP_ADDR.
      test: ["CMD", "/usr/local/bin/sfm", "healthcheck", "--metrics"]
      interval: 10s
      timeout: 3s
      start_period: 30s
      retries: 3
    depends_on:
      <<: *after-preflight
      server:
        condition: service_healthy
    deploy:
      resources:
        limits:
          memory: ${SFM_MEM_WORKER:-4g}
          pids: 1024

  proxy-http:
    <<: *proxy
    profiles: [http]
    command: ["caddy", "run", "--config", "/etc/caddy/http.Caddyfile", "--adapter", "caddyfile"]
    environment:
      SFM_PROXY_TRUSTED_PROXIES:
    ports:
      - "${SFM_BIND_ADDR:-0.0.0.0}:${SFM_HTTP_PORT:-80}:80"
    volumes:
      - ./caddy:/etc/caddy:ro
      - caddy_data:/data
      - caddy_config:/config

  proxy-tls-provided:
    <<: *proxy
    profiles: [tls-provided]
    command: ["caddy", "run", "--config", "/etc/caddy/tls-provided.Caddyfile", "--adapter", "caddyfile"]
    environment:
      SFM_DOMAIN: ${SFM_DOMAIN:-}
      SFM_PROXY_TRUSTED_PROXIES:
    ports:
      - "${SFM_BIND_ADDR:-0.0.0.0}:${SFM_HTTP_PORT:-80}:80"
      - "${SFM_BIND_ADDR:-0.0.0.0}:${SFM_HTTPS_PORT:-443}:443"
    volumes:
      - ./caddy:/etc/caddy:ro
      - caddy_data:/data
      - caddy_config:/config
      - type: bind
        source: ${SFM_TLS_CERT_FILE:-/dev/null}
        target: /certs/cert.pem
        read_only: true
        bind:
          create_host_path: false
      - type: bind
        source: ${SFM_TLS_KEY_FILE:-/dev/null}
        target: /certs/key.pem
        read_only: true
        bind:
          create_host_path: false

  proxy-tls-auto:
    <<: *proxy
    profiles: [tls-auto]
    command: ["caddy", "run", "--config", "/etc/caddy/tls-auto.Caddyfile", "--adapter", "caddyfile"]
    environment:
      SFM_DOMAIN: ${SFM_DOMAIN:-}
      SFM_ACME_EMAIL: ${SFM_ACME_EMAIL:-}
      SFM_ACME_CA:
      SFM_PROXY_TRUSTED_PROXIES:
    ports:
      - "${SFM_BIND_ADDR:-0.0.0.0}:${SFM_HTTP_PORT:-80}:80"
      - "${SFM_BIND_ADDR:-0.0.0.0}:${SFM_HTTPS_PORT:-443}:443"
    volumes:
      - ./caddy:/etc/caddy:ro
      - caddy_data:/data
      - caddy_config:/config

  # Not started by "up": backup.sh and restore.sh run it to read and write the data volume.
  data-tool:
    profiles: [tools]
    image: ${SFM_IMAGE:-ghcr.io/syvoray/sfm-server}:${SFM_VERSION:?set SFM_VERSION in .env to a release such as 1.0.0}
    entrypoint: ["/usr/bin/env"]
    command: ["true"]
    restart: "no"
    network_mode: none
    cap_drop: [ALL]
    security_opt:
      - no-new-privileges:true
    healthcheck:
      disable: true
    volumes:
      - data:/var/lib/sfm
    logging: *logging

volumes:
  pgdata:
  data:
  qdrant:
  caddy_data:
  caddy_config:

networks:
  backend:
    internal: true
  extract:
    internal: true
  edge:
    ipam:
      config:
        - subnet: ${SFM_EDGE_SUBNET:-172.31.255.0/24}
```

Por que cada escolha (para quem revisa): `stop_grace_period: 30s` em `server` e `worker` passa dos 15 s de `SFM_SHUTDOWN_TIMEOUT` (o padrão de 10 s do Docker mataria o desligamento gracioso); `1m` no `postgres` evita recuperação de falha na próxima subida; `shm_size: 256mb` porque os 64 MB padrão quebram consultas paralelas do PostgreSQL; `healthcheck` do `server` escrito no Compose, igual ao da imagem, para o teste de política enxergá-lo; o do `worker` é o do Compose de desenvolvimento (P02 parte B, contrato §3.5): `/healthz` no ouvinte de métricas, com 503 quando o último batimento da fila tem mais de um minuto, então `up --wait` só volta com um worker que processa a fila; a sub-rede fixa de `edge` é o que permite ao `server` confiar em `X-Forwarded-For` só do proxy (`SFM_TRUSTED_PROXIES` do P02 parte A aceita IPs e CIDRs, não nomes), e `SFM_EDGE_SUBNET` a troca quando ela colide com outra rede do host; `preflight` na imagem `postgres:18`, que a pilha baixa de qualquer jeito e que traz bash, para a checagem rodar mesmo com `SFM_VERSION` errada.

`infra/compose/prod/config/README.md`, conteúdo exato:

```
Files in this directory are mounted read-only at /etc/sfm in the server and worker containers.
Put the optional AI bootstrap file here (SFM_AI_BOOTSTRAP_FILE=/etc/sfm/<file>; format:
docs/ai/bootstrap.md, examples: docs/ai/examples/), and the variables it names, one VAR=value per
line, in ai.env, which the server and the worker read. See docs/hosting/ai-recipes.md. Everything
here except this README is ignored by git, because these files can hold provider keys.
```

No `.gitignore` da raiz, acrescente (um arquivo de bootstrap e o `ai.env` podem conter chaves de provedor; a pasta de importação guarda coleções do operador):

```
infra/compose/prod/config/*
!infra/compose/prod/config/README.md
infra/compose/prod/import/
```

No `Makefile` da raiz, acrescente ao alvo `compose-config` do P01 a segunda linha abaixo (o `SFM_VERSION` do ambiente vence o vazio do modelo, e `--profile '*'` liga todos os perfis):

```make
compose-config:
	$(COMPOSE) --env-file infra/compose/.env.example config -q
	SFM_VERSION=0.0.0 docker compose -f infra/compose/prod/docker-compose.yml --env-file infra/compose/prod/.env.example --profile '*' config -q
```

- [ ] **Step 4: Implement `infra/scripts/prod.sh`**

Conforme a CLI da interface, com `lib.sh`. O texto de uso são as linhas de comentário do topo do script, impressas por `sed`. O lembrete de administrador descobre o modo pelo `COMPOSE_PROFILES` do `.env` (`env_value`), roda `dc exec -T proxy-<modo> wget -q -O - http://server:8080/v1/setup` e procura `"needed":true` (o `SetupStatus` do P02 parte A); qualquer falha desse passo é silenciosa.

- [ ] **Step 5: Run tests to verify they pass**

Run: `bash infra/scripts/tests/compose-prod.test.sh && bash infra/scripts/tests/prod.test.sh && make compose-config`
Expected: `PASS` duas vezes (onze e sete testes) e `compose-config` com código 0.

Run: `git check-ignore -v infra/compose/prod/.env infra/compose/prod/config/ai-bootstrap.yaml infra/compose/prod/config/ai.env infra/compose/prod/import/photos; git check-ignore infra/compose/prod/.env.example infra/compose/prod/config/README.md; echo "rc=$?"`
Expected: as quatro primeiras ignoradas (pelas regras `.env`, `infra/compose/prod/config/*` e `infra/compose/prod/import/`), e `rc=1` para as outras duas (rastreadas).

- [ ] **Step 6: Commit**

```bash
chmod +x infra/scripts/prod.sh
git add infra/compose/prod infra/scripts/prod.sh infra/scripts/tests .gitignore Makefile
git commit -s -m "feat(infra): add the production compose stack and prod.sh"
```

---

### Task 4: Proxy reverso: os três modos de rede

**Files:**
- Create: `infra/compose/prod/caddy/common.caddy`, `http.Caddyfile`, `tls-provided.Caddyfile`, `tls-auto.Caddyfile`
- Modify: `Makefile` (alvo `caddy-test`)
- Test: `infra/scripts/tests/caddy.test.sh`

**Interfaces:**
- Consumes: os serviços `proxy-*` da Task 3, que montam este diretório em `/etc/caddy` e passam `SFM_DOMAIN`, `SFM_ACME_EMAIL`, `SFM_ACME_CA` e `SFM_PROXY_TRUSTED_PROXIES`; os arquivos do certificado em `/certs/cert.pem` e `/certs/key.pem` (`tls-provided`).
- Produces:
  - Os três modos. Em todos: API de administração desligada, nada persistido em `/config`, tudo repassado a `server:8080` sem buffer, sem cache e sem limite de corpo, `Server` e `Via` removidos da resposta, `X-Content-Type-Options: nosniff` e `Referrer-Policy: no-referrer` acrescentados, `X-Forwarded-*` aceitos só de `SFM_PROXY_TRUSTED_PROXIES` (padrão `127.0.0.1/32`, ou seja, ninguém; sem isso o Caddy troca o `X-Forwarded-For` que chega pelo endereço do cliente, o único que o `server` lê), e um site `http://127.0.0.1:2020` só para o `healthcheck` do contêiner.
  - `http`: só HTTP na porta 80, sem TLS, sem chamada de saída.
  - `tls-provided`: HTTPS na 443 com `/certs/cert.pem` e `/certs/key.pem`, redirecionamento da 80, HSTS de um ano, `http://` trocado por `https://` em `Location`, só HTTP/1.1 e HTTP/2 (a porta UDP não é publicada), sem ACME e sem OCSP: nenhuma chamada de saída.
  - `tls-auto`: o mesmo, com certificado obtido e renovado por ACME para `SFM_DOMAIN`, uma única CA (`SFM_ACME_CA`, padrão Let's Encrypt) e o e-mail `SFM_ACME_EMAIL`. Esta é a única chamada de saída do proxy.
  - `make caddy-test` (precisa de Docker).

- [ ] **Step 1: Write the failing test**

`infra/scripts/tests/caddy.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Checks the three proxy configurations with Caddy's own "validate" and "adapt" commands, in
# throwaway containers of the image the production stack runs. Needs Docker.
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

caddy_image=caddy:2.11.9-alpine
caddy_dir="$repo_root/infra/compose/prod/caddy"
[ -f "$caddy_dir/common.caddy" ] || fail "missing $caddy_dir/common.caddy"

mkdir -p "$sandbox/certs"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 \
  -subj "/CN=files.example.org" -addext "subjectAltName=DNS:files.example.org" \
  -keyout "$sandbox/certs/key.pem" -out "$sandbox/certs/cert.pem" 2>/dev/null
chmod 644 "$sandbox/certs/key.pem"

# caddy_run MODE COMMAND [docker run options...] runs "caddy COMMAND" on MODE.Caddyfile.
caddy_run() {
  local mode="$1" cmd="$2"
  shift 2
  docker run --rm -v "$caddy_dir:/etc/caddy:ro" -v "$sandbox/certs:/certs:ro" \
    -e SFM_DOMAIN=files.example.org -e SFM_ACME_EMAIL=ops@syvoray.org "$@" \
    "$caddy_image" caddy "$cmd" --config "/etc/caddy/$mode.Caddyfile" --adapter caddyfile
}

# adapt MODE [docker run options...] prints the JSON configuration Caddy derives from MODE.
adapt() { caddy_run "$1" adapt "${@:2}" 2>/dev/null; }

test_every_mode_is_valid() {
  for m in http tls-provided tls-auto; do
    set +e
    out="$(caddy_run "$m" validate 2>&1)"
    code=$?
    set -e
    assert_eq "$code" 0 "caddy validate $m: $out"
    assert_contains "$out" "Valid configuration" "$m"
  done
}

test_admin_api_is_off_and_everything_goes_to_the_server() {
  local json
  for m in http tls-provided tls-auto; do
    json="$(adapt "$m")"
    assert_eq "$(jq -r '.admin.disabled' <<<"$json")" true "$m: admin API"
    assert_eq "$(jq -c '[.. | objects | select(.handler? == "reverse_proxy") | .upstreams[].dial]' <<<"$json")" \
      '["server:8080"]' "$m: upstream"
    assert_eq "$(jq -c '[.. | objects | select(.handler? == "headers") | .response.delete? // empty | .[]] | sort' <<<"$json")" \
      '["Server","Via"]' "$m: headers removed from responses"
  done
}

test_http_mode_has_no_tls() {
  local json
  json="$(adapt http)"
  assert_eq "$(jq -r '.apps.tls // "none"' <<<"$json")" none "tls app"
  assert_eq "$(jq -c '[.apps.http.servers[] | .automatic_https.disable]' <<<"$json")" '[true,true]' "automatic HTTPS"
}

test_tls_provided_makes_no_outbound_calls() {
  local json
  json="$(adapt tls-provided)"
  assert_eq "$(jq -r '.apps.tls.disable_ocsp_stapling' <<<"$json")" true "OCSP stapling"
  assert_eq "$(jq -r '.apps.tls.certificates.load_files[0].certificate' <<<"$json")" /certs/cert.pem "certificate"
  assert_eq "$(jq -r '.apps.tls.certificates.load_files[0].key' <<<"$json")" /certs/key.pem "key"
  assert_eq "$(jq -c '[.. | objects | .issuers? // empty] | length' <<<"$json")" 0 "certificate issuers"
}

test_tls_auto_talks_to_one_ca() {
  local json
  json="$(adapt tls-auto)"
  assert_eq "$(jq -c '[.apps.tls.automation.policies[].issuers[] | {ca, email}]' <<<"$json")" \
    '[{"ca":"https://acme-v02.api.letsencrypt.org/directory","email":"ops@syvoray.org"}]' "issuer"
  json="$(adapt tls-auto -e SFM_ACME_CA=https://acme-staging-v02.api.letsencrypt.org/directory)"
  assert_eq "$(jq -r '.apps.tls.automation.policies[0].issuers[0].ca' <<<"$json")" \
    https://acme-staging-v02.api.letsencrypt.org/directory "SFM_ACME_CA"
}

test_tls_modes_send_hsts_and_rewrite_http_locations() {
  local json
  for m in tls-provided tls-auto; do
    json="$(adapt "$m")"
    assert_eq "$(jq -c '[.. | objects | .set?["Strict-Transport-Security"]? // empty | .[]]' <<<"$json")" \
      '["max-age=31536000"]' "$m: HSTS"
    [ "$(jq '[.. | objects | .replace?.Location? // empty | .[] | select(.search_regexp == "^http://" and .replace == "https://")] | length' <<<"$json")" -eq 1 ] ||
      fail "$m does not rewrite http:// to https:// in Location"
    assert_eq "$(jq -c '[.apps.http.servers[] | select(.listen == [":443"]) | .protocols]' <<<"$json")" '[["h1","h2"]]' "$m: no HTTP/3"
  done
}

test_trusted_proxies_come_from_the_environment() {
  local json
  json="$(adapt http)"
  assert_eq "$(jq -c '[.apps.http.servers[].trusted_proxies.ranges] | unique' <<<"$json")" '[["127.0.0.1/32"]]' "default"
  json="$(adapt http -e "SFM_PROXY_TRUSTED_PROXIES=10.0.0.0/8 192.168.0.0/16")"
  assert_eq "$(jq -c '[.apps.http.servers[].trusted_proxies.ranges] | unique' <<<"$json")" \
    '[["10.0.0.0/8","192.168.0.0/16"]]' "two ranges"
}

run_tests
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/scripts/tests/caddy.test.sh`
Expected: `FAIL: missing .../infra/compose/prod/caddy/common.caddy`.

- [ ] **Step 3: Criar as configurações**

`infra/compose/prod/caddy/common.caddy`:

```caddy
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Snippets shared by the three network modes, imported by the *.Caddyfile next to this file.

# Liveness of the proxy itself, reachable only from inside its own container (health check).
(sfm_health) {
	http://127.0.0.1:2020 {
		bind 127.0.0.1
		respond "ok" 200
	}
}

# Everything goes to the SFM server: no caching, no compression and no body size limit. The
# server enforces its own limits, and uploads (tus) and event streams (SSE) pass unbuffered.
(sfm_upstream) {
	header {
		-Server
		-Via
		X-Content-Type-Options nosniff
		Referrer-Policy no-referrer
	}
	reverse_proxy server:8080 {
		transport http {
			dial_timeout 5s
		}
	}
}
```

`infra/compose/prod/caddy/http.Caddyfile`:

```caddy
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Network mode "http": plain HTTP, for a private network or a VPN. No TLS and no outbound calls.
{
	admin off
	persist_config off
	auto_https off
	servers {
		trusted_proxies static {$SFM_PROXY_TRUSTED_PROXIES:127.0.0.1/32}
	}
}

import common.caddy
import sfm_health

http://:80 {
	import sfm_upstream
}
```

`infra/compose/prod/caddy/tls-provided.Caddyfile`:

```caddy
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Network mode "tls-provided": HTTPS with a certificate the operator supplies. Certificate
# automation and OCSP stapling are off, so the proxy makes no outbound calls.
{
	admin off
	persist_config off
	auto_https disable_certs
	ocsp_stapling off
	servers {
		protocols h1 h2
		trusted_proxies static {$SFM_PROXY_TRUSTED_PROXIES:127.0.0.1/32}
	}
}

import common.caddy
import sfm_health

{$SFM_DOMAIN} {
	tls /certs/cert.pem /certs/key.pem
	header Strict-Transport-Security "max-age=31536000"
	header >Location ^http:// https://
	import sfm_upstream
}
```

`infra/compose/prod/caddy/tls-auto.Caddyfile`:

```caddy
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Network mode "tls-auto": HTTPS with certificates obtained and renewed automatically (ACME).
# This is the only mode in which the proxy calls out: to the ACME directory below, and only it.
{
	admin off
	persist_config off
	email {$SFM_ACME_EMAIL}
	acme_ca {$SFM_ACME_CA:https://acme-v02.api.letsencrypt.org/directory}
	servers {
		protocols h1 h2
		trusted_proxies static {$SFM_PROXY_TRUSTED_PROXIES:127.0.0.1/32}
	}
}

import common.caddy
import sfm_health

{$SFM_DOMAIN} {
	header Strict-Transport-Security "max-age=31536000"
	header >Location ^http:// https://
	import sfm_upstream
}
```

Os `{$VAR:padrão}` são trocados antes da leitura do arquivo, então `SFM_PROXY_TRUSTED_PROXIES` com duas faixas separadas por espaço vira dois argumentos. Indentação com tabulação, como o `caddy fmt` deixa.

No `Makefile` da raiz:

```make
.PHONY: caddy-test

caddy-test:
	bash infra/scripts/tests/caddy.test.sh
```

- [ ] **Step 4: Run test to verify it passes**

Run: `make caddy-test`
Expected: sete linhas `ok test_...` e `PASS`. A primeira execução baixa `caddy:2.11.9-alpine`.

- [ ] **Step 5: Commit**

```bash
git add infra/compose/prod/caddy infra/scripts/tests/caddy.test.sh Makefile
git commit -s -m "feat(infra): add the reverse proxy configuration for the three network modes"
```

---

### Task 5: `backup.sh`

**Files:**
- Create: `infra/scripts/backup.sh` (executável)
- Test: `infra/scripts/tests/backup.test.sh`

**Interfaces:**
- Consumes: `lib.sh` (`dc`, `env_value`, `sha256_file`, `file_bytes`, `die`, `log`), `testlib.sh` (Task 1); `prod-check.sh --key-check` pelo serviço `preflight` (Task 2); os serviços `postgres`, `server`, `worker` e `data-tool` (Task 3); `sfm version` (P01: imprime `sfm <versão> (<commit>)`).
- Produces:
  ```
  backup.sh [--dest DIR] [--keep N]
    DIR: --dest, else $SFM_BACKUP_DIR, else SFM_BACKUP_DIR in .env, else /var/backups/sfm
    N:   integer, default 7; 0 keeps every backup
    bad arguments: usage ("Usage: backup.sh [--dest DIR] [--keep N]" ...) on stderr, exit 2
    success: exit 0; the last line of stdout is the new backup directory, DIR/sfm-backup-<YYYYmmddTHHMMSSZ, UTC>
  ```
  Conteúdo de um backup (diretório e arquivos com `umask 077`):
  ```
  db.dump      pg_dump --format=custom of database sfm
  data.tar     tar of everything under /var/lib/sfm (the data volume), as uid 10001
  manifest     format=1, created_at=<RFC 3339 UTC>, sfm_version=<X.Y.Z>, project=<SFM_PROJECT>,
               key_check=<16 hex digits>, db_dump_bytes=<n>, data_tar_bytes=<n>   (one key=value per line, format first)
  SHA256SUMS   "<sha256>  <file>" for db.dump, data.tar and manifest
  ```
  Sequência, nesta ordem (as linhas de comando são as que os testes conferem):
  1. `dc run --rm --no-deps -T preflight --key-check` → `key_check`; se falhar: `sfm: error: the environment check failed. Fix: run prod.sh check`, sem tocar em nada.
  2. `dc up -d --wait postgres`; `dc ps --status running --services` diz quais de `server` e `worker` estão no ar.
  3. Versão: `dc exec -T server sfm version` se o `server` roda, senão `dc run --rm --no-deps -T data-tool sfm version`.
  4. Trabalho em `DIR/.sfm-backup-<carimbo>.partial`. `dc stop <os que rodavam>`.
  5. `dc exec -T postgres pg_dump -U sfm -d sfm --format=custom` > `db.dump` (erro: `pg_dump failed`; arquivo vazio: `pg_dump wrote nothing`).
  6. `dc run --rm --no-deps -T data-tool tar -C /var/lib/sfm -cf - .` > `data.tar` (erro: `archiving the data volume failed`).
  7. `dc start <os mesmos>` logo depois do tar, antes de calcular as somas; o tempo de parada vai para o log (`service interrupted for <n> s`).
  8. `manifest`, `SHA256SUMS`, `mv` do `.partial` para o nome final; retenção; imprime o caminho.

  Uma armadilha `EXIT` religa o que foi parado e apaga o `.partial` em qualquer saída. Se o `start` falhar, o backup é mantido e o script sai com 1 depois de `sfm: ERROR: server worker did not start again after the backup. Fix: run prod.sh up`. A retenção só considera diretórios cujo nome casa `sfm-backup-[0-9]{8}T[0-9]{6}Z` e que têm `manifest`, ordena pelo nome (o carimbo UTC ordena no tempo), nunca apaga o que acabou de criar e não toca em mais nada do diretório.

- [ ] **Step 1: Write the failing test**

`infra/scripts/tests/backup.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"
# shellcheck source=../lib.sh
. "$scripts_dir/lib.sh"

backup="$scripts_dir/backup.sh"

# setup writes a .env and fake docker rules for a running stack. $1: the services "ps" reports.
setup() {
  export SFM_ENV_FILE="$sandbox/t/.env"
  printf '%s\n' "SFM_VERSION=1.2.0" "COMPOSE_PROFILES=http,qdrant" >"$SFM_ENV_FILE"
  unset SFM_BACKUP_DIR
  use_docker_stub
  RUNNING="${1:-postgres server worker proxy-http}"
  export RUNNING
  docker_rules <<'EOF'
case "$args" in
  *"preflight --key-check"*) echo 0123456789abcdef; exit 0 ;;
  *"ps --status running --services"*) printf '%s\n' $RUNNING; exit 0 ;;
  *"exec -T server sfm version"*) echo "sfm 1.2.0 (abc123def456)"; exit 0 ;;
  *"data-tool sfm version"*) echo "sfm 1.2.0 (abc123def456)"; exit 0 ;;
  *"pg_dump"*) [ -f "$DOCKER_STUB_DIR/dump-fails" ] && exit 1; printf 'PGDMP-fake-dump'; exit 0 ;;
  *"data-tool tar -C /var/lib/sfm -cf - ."*) printf 'TAR-fake-archive'; exit 0 ;;
  *" start "*) [ -f "$DOCKER_STUB_DIR/start-fails" ] && exit 1; exit 0 ;;
esac
EOF
}

test_writes_a_complete_backup() {
  setup
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 0 "exit code"
  local dir
  dir="$(printf '%s\n' "$out" | tail -n 1)"
  printf '%s' "$dir" | grep -Eq "^$sandbox/t/b/sfm-backup-[0-9]{8}T[0-9]{6}Z$" || fail "last line is not the backup path: $dir"
  assert_eq "$(cat "$dir/db.dump")" "PGDMP-fake-dump" "db.dump"
  assert_eq "$(cat "$dir/data.tar")" "TAR-fake-archive" "data.tar"
  assert_eq "$(sed -n 1p "$dir/manifest")" "format=1" "manifest format"
  assert_contains "$(cat "$dir/manifest")" "sfm_version=1.2.0" "manifest version"
  assert_contains "$(cat "$dir/manifest")" "key_check=0123456789abcdef" "manifest key check"
  assert_contains "$(cat "$dir/manifest")" "project=sfm-prod" "manifest project"
  assert_contains "$(cat "$dir/SHA256SUMS")" "$(sha256_file "$dir/db.dump")  db.dump" "checksum of db.dump"
  assert_contains "$(cat "$dir/SHA256SUMS")" "$(sha256_file "$dir/data.tar")  data.tar" "checksum of data.tar"
  assert_contains "$(cat "$dir/SHA256SUMS")" "$(sha256_file "$dir/manifest")  manifest" "checksum of manifest"
  assert_eq "$(ls -ld "$dir" | cut -c1-10)" "drwx------" "backup directory mode"
  assert_eq "$(find "$sandbox/t/b" -name '*.partial')" "" "no partial directory left"
}

test_server_and_worker_are_stopped_while_dump_and_archive_run() {
  setup
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 0 "exit code"
  assert_order "stop server worker" "exec -T postgres pg_dump -U sfm -d sfm --format=custom"
  assert_order "pg_dump" "run --rm --no-deps -T data-tool tar -C /var/lib/sfm -cf - ."
  assert_order "data-tool tar" "start server worker"
}

test_only_services_that_were_running_are_restarted() {
  setup "postgres server"
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 0 "exit code"
  assert_called "stop server"
  assert_called "start server"
  assert_not_called "stop server worker"
}

test_a_failed_dump_restarts_the_services_and_leaves_no_backup() {
  setup
  touch "$DOCKER_STUB_DIR/dump-fails"
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "pg_dump failed" "message"
  assert_called "start server worker"
  assert_eq "$(ls -A "$sandbox/t/b")" "" "nothing left in the destination"
}

test_a_failed_restart_is_reported_and_the_backup_kept() {
  setup
  touch "$DOCKER_STUB_DIR/start-fails"
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "ERROR: server worker did not start again after the backup. Fix: run prod.sh up" "message"
  [ -n "$(find "$sandbox/t/b" -maxdepth 1 -name 'sfm-backup-*')" ] || fail "the backup must be kept"
}

test_retention_keeps_the_newest_and_ignores_other_files() {
  setup
  local b="$sandbox/t/b" i
  mkdir -p "$b/photos" "$b/sfm-backup-notes"
  for i in 1 2 3 4 5; do
    mkdir -p "$b/sfm-backup-2026010${i}T000000Z" && echo format=1 >"$b/sfm-backup-2026010${i}T000000Z/manifest"
  done
  run_script "$backup" --dest "$b" --keep 3
  assert_eq "$code" 0 "exit code"
  local left
  left="$(cd "$b" && ls -d sfm-backup-2026010* | tr '\n' ' ')"
  assert_eq "$left" "sfm-backup-20260104T000000Z sfm-backup-20260105T000000Z " "old backups kept"
  [ -d "$b/photos" ] && [ -d "$b/sfm-backup-notes" ] || fail "unrelated directories must stay"
  assert_eq "$(cd "$b" && ls -d sfm-backup-2* | wc -l | tr -d ' ')" 3 "three backups in all"
}

test_destination_comes_from_the_env_file() {
  setup
  echo "SFM_BACKUP_DIR=$sandbox/t/from-env" >>"$SFM_ENV_FILE"
  run_script "$backup"
  assert_eq "$code" 0 "exit code"
  assert_contains "$(printf '%s\n' "$out" | tail -n 1)" "$sandbox/t/from-env/sfm-backup-" "destination"
}

test_a_failed_check_touches_nothing() {
  setup
  docker_rules <<'EOF'
case "$args" in *"preflight --key-check"*) exit 1 ;; esac
EOF
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "the environment check failed. Fix: run prod.sh check" "message"
  assert_not_called " stop "
}

test_rejects_bad_arguments() {
  setup
  for args in "--keep -1" "--keep x" "--frobnicate" "--dest"; do
    # shellcheck disable=SC2086
    run_script "$backup" $args
    assert_eq "$code" 2 "exit code for '$args'"
    assert_contains "$out" "Usage: backup.sh [--dest DIR] [--keep N]" "usage for '$args'"
  done
}

run_tests
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/scripts/tests/backup.test.sh`
Expected: FAIL em `test_a_failed_check_touches_nothing`, com `exit code: got '127', want '1'`.

- [ ] **Step 3: Implement `infra/scripts/backup.sh`**

Conforme a interface. O comentário do topo diz, em inglês, o que entra no backup e o que não entra (o índice vetorial, que `restore.sh` reconstrói; o `.env`, cuja `SFM_SECRET_KEY` o operador guarda por conta própria) e que `server` e `worker` ficam parados enquanto o backup roda. Mensagens de progresso e a saída do Compose vão para stderr (`>&2`), para a última linha de stdout ser só o caminho. No macOS `head -n 0` é erro: chame `head` na retenção só quando houver o que apagar.

- [ ] **Step 4: Run test to verify it passes**

Run: `bash infra/scripts/tests/backup.test.sh`
Expected: nove linhas `ok test_...` e `PASS`.

- [ ] **Step 5: Commit**

```bash
chmod +x infra/scripts/backup.sh
git add infra/scripts/backup.sh infra/scripts/tests/backup.test.sh
git commit -s -m "feat(infra): add backup.sh with a consistent database dump, data archive and retention"
```

---

### Task 6: `restore.sh`

**Files:**
- Create: `infra/scripts/restore.sh` (executável)
- Test: `infra/scripts/tests/restore.test.sh`

**Interfaces:**
- Consumes: `lib.sh` (`dc`, `env_value`, `sha256_file`, `semver_valid`, `semver_cmp`), `testlib.sh` (Task 1); `prod-check.sh --key-check` (Task 2); os serviços e volumes da Task 3; o formato de backup da Task 5; `sfm admin reindex` (P06, Task 20: sem argumentos e sem confirmação, só grava um pedido no Postgres, que o próximo ciclo de manutenção de um worker executa, em até 10 s, e sai com 0, mesmo com as coleções do alvo ativo ausentes; um worker também reconstrói sozinho um alvo ativo cujas coleções sumiram, e até lá `GET /v1/admin/index` mostra `reindex_required: collections_missing`).
- Produces:
  ```
  restore.sh [--replace] [--yes] [--no-reindex] BACKUP_DIR
    --replace     first delete this stack's volumes pgdata, data and qdrant (never caddy_data or
                  caddy_config); asks to type the stack name (SFM_PROJECT) unless --yes
    --no-reindex  do not request a reindex; a worker still rebuilds an index whose collections are
                  gone (an empty Qdrant), so this matters only for your own Qdrant that kept them
    exit 0 restored; 1 refused or failed; 2 usage ("Usage: restore.sh [--replace] [--yes] [--no-reindex] BACKUP_DIR")
  ```
  Recusas, todas antes de qualquer escrita, com estas mensagens (prefixo `sfm: error: `):

  | Situação | Mensagem |
  |---|---|
  | falta um dos quatro arquivos | `<dir> is not a backup made by backup.sh: <arquivo> is missing` |
  | soma diferente do `SHA256SUMS` (conferida antes de qualquer chamada ao Docker) | `the backup is damaged: <arquivo> does not match SHA256SUMS` |
  | `format` diferente de 1 | `unknown backup format '<f>'; use the restore.sh of a newer release` |
  | `SFM_VERSION` do `.env` menor que `sfm_version` do backup | `this backup was made by SFM <b> and <.env> runs <t>. Restoring into an older release is not supported. Fix: set SFM_VERSION=<b> (or newer) in <.env>` |
  | `key_check` diferente | `this backup was made with another SFM_SECRET_KEY, so the AI credentials in it could not be read. Fix: put the key of the installation that made the backup in <.env>` |
  | resposta errada à confirmação do `--replace` | `not confirmed; nothing was changed` |
  | banco com alguma tabela fora de `pg_catalog` e `information_schema` | `the database of the stack "<p>" is not empty. Fix: restore into a new installation, or use --replace` |
  | algo dentro de `/var/lib/sfm` | `the data volume of the stack "<p>" is not empty. Fix: restore into a new installation, or use --replace` |

  Sequência depois das verificações (as linhas de comando são as que os testes conferem):
  1. Com `--replace`: `dc down`, e para cada volume `pgdata`, `data`, `qdrant`: `docker volume ls -q --filter label=com.docker.compose.project=<p> --filter label=com.docker.compose.volume=<v>` e `docker volume rm` do que vier.
  2. `dc up -d --wait postgres`; `dc exec -T postgres psql -U sfm -d sfm -tAc "SELECT count(*) FROM pg_catalog.pg_tables WHERE schemaname NOT IN ('pg_catalog', 'information_schema')"` tem de dar `0`; `dc run --rm --no-deps -T data-tool find /var/lib/sfm -mindepth 1 -maxdepth 1` tem de sair vazio.
  3. `dc exec -T postgres pg_restore -U sfm -d sfm --no-owner --single-transaction < db.dump` (falha: `pg_restore failed; the database was left empty`).
  4. `dc run --rm --no-deps -T data-tool tar -C /var/lib/sfm -xpf - < data.tar` (roda como 10001, o dono dos arquivos; falha: `restoring the data volume failed`).
  5. `dc up -d --wait` (falha: `the stack did not become healthy. Fix: see prod.sh logs server`). O servidor migra o banco se a versão for mais nova que a do backup. Como o `worker` tem verificação de saúde (Task 3), o `--wait` só volta com um worker processando a fila, que é quem executa o pedido do passo seguinte.
  6. Sem `--no-reindex`: `dc exec -T server sfm admin reindex`, cuja saída (`reindex requested; a worker starts it within 10 seconds …`) vai para o operador; o script não espera a reconstrução, que segue no worker (falha: sai com 1 e `the backup was restored, but the reindex could not be requested. Fix: run prod.sh exec server sfm admin reindex`). Com `--no-reindex`: `sfm: no reindex was requested. A worker rebuilds the index by itself only when its collections are gone; otherwise start it in Admin > Index, or run prod.sh exec server sfm admin reindex`.
  7. Última linha: `sfm: restored <BACKUP_DIR>`.

- [ ] **Step 1: Write the failing test**

`infra/scripts/tests/restore.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"
# shellcheck source=../lib.sh
. "$scripts_dir/lib.sh"

restore="$scripts_dir/restore.sh"

# make_backup DIR VERSION KEY_CHECK writes what backup.sh would have written.
make_backup() {
  mkdir -p "$1"
  printf 'PGDMP-fake-dump' >"$1/db.dump"
  printf 'TAR-fake-archive' >"$1/data.tar"
  printf '%s\n' format=1 created_at=2026-11-22T03:30:00Z "sfm_version=$2" project=sfm-prod "key_check=$3" >"$1/manifest"
  for f in db.dump data.tar manifest; do printf '%s  %s\n' "$(sha256_file "$1/$f")" "$f"; done >"$1/SHA256SUMS"
}

# setup VERSION: a .env running VERSION and fake docker rules for an empty stack whose key
# fingerprint is 0123456789abcdef.
setup() {
  export SFM_ENV_FILE="$sandbox/t/.env"
  printf '%s\n' "SFM_VERSION=${1:-1.2.0}" "COMPOSE_PROFILES=http,qdrant" >"$SFM_ENV_FILE"
  use_docker_stub
  docker_rules <<'EOF'
case "$args" in
  *"preflight --key-check"*) echo 0123456789abcdef; exit 0 ;;
  *"exec -T postgres psql"*) [ -f "$DOCKER_STUB_DIR/db-has-tables" ] && echo 12 || echo 0; exit 0 ;;
  *"data-tool find /var/lib/sfm"*) [ -f "$DOCKER_STUB_DIR/files-exist" ] && echo /var/lib/sfm/blobs; exit 0 ;;
  *"pg_restore"*) [ "$(cat)" = "PGDMP-fake-dump" ] || exit 9; exit 0 ;;
  *"data-tool tar -C /var/lib/sfm -xpf -"*) [ "$(cat)" = "TAR-fake-archive" ] || exit 9; exit 0 ;;
  *"volume ls -q"*"volume=pgdata"*) echo sfm-prod_pgdata ;;
  *"volume ls -q"*"volume=data"*) echo sfm-prod_data ;;
  *"volume ls -q"*"volume=qdrant"*) echo sfm-prod_qdrant ;;
  *"volume ls -q"*"volume=caddy_data"*) echo sfm-prod_caddy_data ;;
  *"sfm admin reindex"*) [ -f "$DOCKER_STUB_DIR/reindex-fails" ] && exit 1
    echo "reindex requested; a worker starts it within 10 seconds (GET /v1/admin/index shows the progress)"; exit 0 ;;
esac
EOF
  make_backup "$sandbox/t/backup" 1.2.0 0123456789abcdef
}

test_restores_into_an_empty_stack_then_reindexes() {
  setup
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 0 "exit code"
  assert_order "up -d --wait postgres" "exec -T postgres psql"
  assert_order "exec -T postgres psql" "exec -T postgres pg_restore -U sfm -d sfm --no-owner --single-transaction"
  assert_order "pg_restore" "run --rm --no-deps -T data-tool tar -C /var/lib/sfm -xpf -"
  assert_order "data-tool tar" "exec -T server sfm admin reindex"
  assert_eq "$(tail -n 2 "$DOCKER_STUB_DIR/calls.log" | head -n 1 | sed 's/.*--env-file [^ ]* //')" "up -d --wait" \
    "the whole stack starts after the files are back, before the reindex"
  assert_contains "$out" "restored $sandbox/t/backup" "final line"
}

test_refuses_a_damaged_backup_before_touching_docker() {
  setup
  printf 'X' >>"$sandbox/t/backup/data.tar"
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "the backup is damaged: data.tar does not match SHA256SUMS" "message"
  assert_eq "$(calls)" "" "docker calls"
  rm "$sandbox/t/backup/manifest"
  run_script "$restore" "$sandbox/t/backup"
  assert_contains "$out" "is not a backup made by backup.sh: manifest is missing" "missing file"
}

test_refuses_another_master_key() {
  setup
  rm -rf "$sandbox/t/backup" && make_backup "$sandbox/t/backup" 1.2.0 fedcba9876543210
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "this backup was made with another SFM_SECRET_KEY" "message"
  assert_not_called "pg_restore"
}

test_refuses_to_restore_into_an_older_release() {
  setup 1.1.0
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "this backup was made by SFM 1.2.0 and $SFM_ENV_FILE runs 1.1.0. Restoring into an older release is not supported. Fix: set SFM_VERSION=1.2.0" "message"
  assert_not_called "pg_restore"
  setup 1.3.0
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 0 "a newer release migrates the restored database"
}

test_refuses_a_stack_that_has_data() {
  setup
  touch "$DOCKER_STUB_DIR/db-has-tables"
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "the database of the stack \"sfm-prod\" is not empty. Fix: restore into a new installation, or use --replace" "database"
  assert_not_called "pg_restore"
  setup
  touch "$DOCKER_STUB_DIR/files-exist"
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "the data volume of the stack \"sfm-prod\" is not empty" "files"
  assert_not_called "pg_restore"
}

test_replace_asks_and_keeps_the_proxy_certificates() {
  setup
  set +e
  out="$(printf 'nope\n' | bash "$restore" --replace "$sandbox/t/backup" 2>&1)"
  code=$?
  set -e
  assert_eq "$code" 1 "wrong answer"
  assert_contains "$out" "not confirmed; nothing was changed" "message"
  assert_not_called "volume rm"
  set +e
  out="$(printf 'sfm-prod\n' | bash "$restore" --replace "$sandbox/t/backup" 2>&1)"
  code=$?
  set -e
  assert_eq "$code" 0 "confirmed"
  assert_order "down" "volume rm sfm-prod_pgdata"
  assert_called "volume rm sfm-prod_data"
  assert_called "volume rm sfm-prod_qdrant"
  assert_not_called "caddy"
  assert_order "volume rm sfm-prod_qdrant" "pg_restore"
}

test_replace_with_yes_does_not_ask() {
  setup
  set +e
  out="$(bash "$restore" --replace --yes "$sandbox/t/backup" 2>&1 </dev/null)"
  code=$?
  set -e
  assert_eq "$code" 0 "exit code"
  assert_not_contains "$out" "Type the name of the stack" "prompt"
  assert_called "volume rm sfm-prod_pgdata"
}

test_no_reindex_and_a_failed_reindex() {
  setup
  run_script "$restore" --no-reindex "$sandbox/t/backup"
  assert_eq "$code" 0 "exit code"
  assert_not_called "sfm admin reindex"
  assert_contains "$out" "no reindex was requested. A worker rebuilds the index by itself only when its collections are gone" "hint"
  setup
  touch "$DOCKER_STUB_DIR/reindex-fails"
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "the backup was restored, but the reindex could not be requested. Fix: run prod.sh exec server sfm admin reindex" "message"
}

test_usage() {
  setup
  run_script "$restore"
  assert_eq "$code" 2 "no directory"
  assert_contains "$out" "Usage: restore.sh [--replace] [--yes] [--no-reindex] BACKUP_DIR" "usage"
  run_script "$restore" --force "$sandbox/t/backup"
  assert_eq "$code" 2 "unknown option"
}

run_tests
```

O `docker` falso confere o que chega pela entrada padrão do `pg_restore` e do `tar` (sai com 9 se não for o conteúdo do backup), então o teste também prova que cada arquivo vai para o comando certo.

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/scripts/tests/restore.test.sh`
Expected: FAIL em `test_no_reindex_and_a_failed_reindex`, com `exit code: got '127', want '0'`.

- [ ] **Step 3: Implement `infra/scripts/restore.sh`**

Conforme a interface. A leitura do `SHA256SUMS` é um `while read -r sum name; do ...; done < SHA256SUMS` no próprio shell (sem pipe, para `die` encerrar o script). `manifest KEY` lê com `sed -n "s/^KEY=//p" | tail -n 1`. A confirmação do `--replace` imprime em stderr `This deletes the database, the files and the vector index of the stack "<p>".` e `Type the name of the stack to continue: `, e lê uma linha da entrada padrão. O comentário do topo diz que o índice vetorial é reconstruído no fim e que, com um provedor de embedding externo, isso reenvia todos os trechos de texto a ele.

- [ ] **Step 4: Run test to verify it passes**

Run: `bash infra/scripts/tests/restore.test.sh`
Expected: nove linhas `ok test_...` e `PASS`.

- [ ] **Step 5: Commit**

```bash
chmod +x infra/scripts/restore.sh
git add infra/scripts/restore.sh infra/scripts/tests/restore.test.sh
git commit -s -m "feat(infra): add restore.sh, which refuses unsafe restores and rebuilds the vector index"
```

---

### Task 7: `upgrade.sh` e a volta atrás

**Files:**
- Create: `infra/scripts/upgrade.sh` (executável)
- Test: `infra/scripts/tests/upgrade.test.sh`

**Interfaces:**
- Consumes: `lib.sh` (`dc`, `env_value`, `set_env_value`, `semver_valid`, `semver_cmp`, `SFM_ROOT`), `testlib.sh` (Task 1); `backup.sh` (Task 5, chamado como `bash "$(dirname "$0")/backup.sh" [--dest DIR]`, cuja última linha é o caminho); `restore.sh --replace` (Task 6, só citado na mensagem); `sfm migrate status` e `sfm version` (P01); `docs/releases/<versão>.md` com a linha `Reindex required: yes|no` (Task 8).
- Produces:
  ```
  upgrade.sh [--skip-backup] [--backup-dest DIR] VERSION
    VERSION must pass semver_valid, else usage ("Usage: upgrade.sh [--skip-backup] [--backup-dest DIR] VERSION") and exit 2
    exit 0 upgraded (or "sfm: already at VERSION"); 1 refused or failed
  ```
  Sequência (as linhas de comando são as que os testes conferem):
  1. Recusas sem mudar nada: VERSION menor que o `SFM_VERSION` do `.env` → `<new> is older than <old>. Downgrades are not supported; to go back, restore the backup taken before the upgrade (docs/hosting/upgrade.md#rollback)`; sem `$SFM_ROOT/docs/releases/<new>.md` → `the files in <SFM_ROOT> are not those of release <new>. Fix: git -C <SFM_ROOT> fetch --tags && git -C <SFM_ROOT> checkout v<new>`.
  2. `before` = quantas linhas de `dc exec -T server sfm migrate status` terminam em `<TAB>applied` (vazio se o comando falhar).
  3. `SFM_VERSION=<new> dc pull`: a variável do shell vence a do `.env` (ver "Fatos verificados"), então o `.env` ainda não muda. Falha → `could not download release <new>; nothing was changed`.
  4. Sem `--skip-backup`: `backup.sh` (com `--dest DIR` se dado); falha → `the backup failed; nothing was changed`. Com `--skip-backup`: `sfm: warning: no backup taken (--skip-backup)`.
  5. `set_env_value SFM_VERSION <new>`; `dc up -d --wait`. O servidor migra o banco ao subir (`SFM_AUTO_MIGRATE`, P01).
  6. Se o `up` falhar: `after` = o mesmo contador, agora de `dc run --rm --no-deps -T server migrate status`. Com `before` conhecido e igual a `after`: `release <new> did not become healthy, and no database migration was applied. To go back: set SFM_VERSION=<old> in <.env> and run prod.sh up`. Senão, com backup: `release <new> did not become healthy after migrating the database. To go back: set SFM_VERSION=<old> in <.env>, then run restore.sh --replace <backup>`. Sem backup: `... after migrating the database, and no backup was taken. See prod.sh logs server`. Sai com 1 nos três casos.
  7. `dc exec -T server sfm version` tem de começar com `sfm <new> `; senão `the server reports '<saída>', not release <new>`.
  8. `sfm: upgraded from <old> to <new>`, e, se as notas tiverem `Reindex required: yes`, `sfm: release <new> requires a reindex: start it in Admin > Index, which shows the estimated time and cost first`. O script não começa a reindexação: com um provedor externo ela custa dinheiro, e a spec (§9.6) manda mostrar a estimativa antes.

- [ ] **Step 1: Write the failing test**

`infra/scripts/tests/upgrade.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"
# shellcheck source=../lib.sh
. "$scripts_dir/lib.sh"

upgrade="$scripts_dir/upgrade.sh"

# setup: an installation running 1.2.0 with 3 migrations applied, the files of release 1.3.0
# checked out, and a fake docker whose "up" brings 1.3.0 up after applying $AFTER migrations.
setup() {
  export SFM_ROOT="$sandbox/t/root" SFM_ENV_FILE="$sandbox/t/.env" SFM_BACKUP_DIR="$sandbox/t/backups"
  mkdir -p "$SFM_ROOT/docs/releases"
  printf '%s\n' '# SFM 1.3.0' '' 'Reindex required: no' >"$SFM_ROOT/docs/releases/1.3.0.md"
  printf '%s\n' "SFM_VERSION=1.2.0" "COMPOSE_PROFILES=http,qdrant" >"$SFM_ENV_FILE"
  chmod 600 "$SFM_ENV_FILE"
  use_docker_stub
  echo "sfm 1.2.0 (abc123)" >"$DOCKER_STUB_DIR/version"
  echo 3 >"$DOCKER_STUB_DIR/after"
  docker_rules <<'EOF'
migrations() { for i in $(seq "$1"); do printf '%s\t%s\tapplied\n' "$i" "0000${i}_m.sql"; done; printf '9\t00009_new.sql\tpending\n'; }
case "$args" in
  *"exec -T server sfm migrate status") migrations 3; exit 0 ;;
  *"run --rm --no-deps -T server migrate status") migrations "$(cat "$DOCKER_STUB_DIR/after")"; exit 0 ;;
  *" pull") echo "$SFM_VERSION" >"$DOCKER_STUB_DIR/pulled"; [ -f "$DOCKER_STUB_DIR/pull-fails" ] && exit 1; exit 0 ;;
  *"preflight --key-check"*) echo 0123456789abcdef; exit 0 ;;
  *"ps --status running --services"*) printf '%s\n' postgres server worker; exit 0 ;;
  *"sfm version"*) cat "$DOCKER_STUB_DIR/version"; exit 0 ;;
  *"pg_dump"*) printf 'PGDMP'; exit 0 ;;
  *"data-tool tar"*) printf 'TAR'; exit 0 ;;
  *" up -d --wait") [ -f "$DOCKER_STUB_DIR/up-fails" ] && exit 1; echo "sfm 1.3.0 (def456)" >"$DOCKER_STUB_DIR/version"; exit 0 ;;
esac
EOF
}

test_upgrades_with_a_backup_first() {
  setup
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 0 "exit code"
  assert_eq "$(env_value SFM_VERSION)" 1.3.0 "SFM_VERSION in .env"
  assert_eq "$(cat "$DOCKER_STUB_DIR/pulled")" 1.3.0 "images of the new release were pulled"
  assert_order " pull" "pg_dump"
  assert_order "pg_dump" "start server worker"
  local up_line
  up_line="$(grep -n -E ' up -d --wait$' "$DOCKER_STUB_DIR/calls.log" | cut -d: -f1)"
  [ "$up_line" -gt "$(call_line "start server worker")" ] || fail "the new release must start after the backup"
  assert_contains "$out" "upgraded from 1.2.0 to 1.3.0" "message"
  [ -n "$(find "$SFM_BACKUP_DIR" -maxdepth 1 -name 'sfm-backup-*')" ] || fail "no backup"
  assert_eq "$(ls -l "$SFM_ENV_FILE" | cut -c1-10)" "-rw-------" ".env keeps its mode"
}

test_rejects_bad_older_and_same_versions() {
  setup
  run_script "$upgrade" latest
  assert_eq "$code" 2 "not a version"
  run_script "$upgrade" 1.1.0
  assert_eq "$code" 1 "older"
  assert_contains "$out" "Downgrades are not supported" "older message"
  run_script "$upgrade" 1.2.0
  assert_eq "$code" 0 "same version"
  assert_contains "$out" "already at 1.2.0" "same message"
  assert_not_called " pull"
}

test_requires_the_files_of_the_new_release() {
  setup
  rm "$SFM_ROOT/docs/releases/1.3.0.md"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "are not those of release 1.3.0. Fix: git -C $SFM_ROOT fetch --tags && git -C $SFM_ROOT checkout v1.3.0" "message"
  assert_eq "$(env_value SFM_VERSION)" 1.2.0 "unchanged"
  assert_not_called " pull"
}

test_a_failed_download_changes_nothing() {
  setup
  touch "$DOCKER_STUB_DIR/pull-fails"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "could not download release 1.3.0; nothing was changed" "message"
  assert_eq "$(env_value SFM_VERSION)" 1.2.0 "unchanged"
  assert_not_called "pg_dump"
  assert_not_called "up -d --wait"
}

test_failed_start_without_migrations_points_to_a_version_rollback() {
  setup
  touch "$DOCKER_STUB_DIR/up-fails"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "no database migration was applied. To go back: set SFM_VERSION=1.2.0 in $SFM_ENV_FILE and run prod.sh up" "message"
}

test_failed_start_after_migrations_points_to_the_backup() {
  setup
  touch "$DOCKER_STUB_DIR/up-fails"
  echo 5 >"$DOCKER_STUB_DIR/after"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 1 "exit code"
  local b
  b="$(find "$SFM_BACKUP_DIR" -maxdepth 1 -name 'sfm-backup-*')"
  assert_contains "$out" "after migrating the database. To go back: set SFM_VERSION=1.2.0 in $SFM_ENV_FILE, then run restore.sh --replace $b" "message"
}

test_reports_a_required_reindex() {
  setup
  printf '%s\n' '# SFM 1.3.0' '' 'Reindex required: yes' >"$SFM_ROOT/docs/releases/1.3.0.md"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 0 "exit code"
  assert_contains "$out" "release 1.3.0 requires a reindex: start it in Admin > Index" "notice"
}

test_skip_backup() {
  setup
  run_script "$upgrade" --skip-backup 1.3.0
  assert_eq "$code" 0 "exit code"
  assert_contains "$out" "warning: no backup taken (--skip-backup)" "warning"
  assert_not_called "pg_dump"
}

run_tests
```

O teste roda o `backup.sh` de verdade contra o mesmo `docker` falso, por isso as regras cobrem as chamadas dele.

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/scripts/tests/upgrade.test.sh`
Expected: FAIL em `test_a_failed_download_changes_nothing`, com `exit code: got '127', want '1'`.

- [ ] **Step 3: Implement `infra/scripts/upgrade.sh`**

Conforme a interface. O contador de migrações é uma função que recebe o comando, guarda a saída e devolve vazio se o comando falhar, para "não sei" nunca virar "zero":

```bash
# applied counts the migrations "sfm migrate status" reports as applied; empty when it cannot run.
applied() {
  local status
  status="$("$@" 2>/dev/null)" || return 0
  printf '%s\n' "$status" | grep -c "$(printf '\t')applied\$" || true
}
```

O comentário do topo diz que é preciso fazer checkout da tag da versão nova antes (o `docker-compose.yml` e os scripts mudam junto com a imagem).

- [ ] **Step 4: Run test to verify it passes**

Run: `bash infra/scripts/tests/upgrade.test.sh`
Expected: oito linhas `ok test_...` e `PASS`.

- [ ] **Step 5: Commit**

```bash
chmod +x infra/scripts/upgrade.sh
git add infra/scripts/upgrade.sh infra/scripts/tests/upgrade.test.sh
git commit -s -m "feat(infra): add upgrade.sh with a backup first and exact rollback instructions"
```

---

### Task 8: Imagem multi-arquitetura e workflow de release

**Files:**
- Modify: `server/Dockerfile` (só o estágio de build)
- Modify: `.github/workflows/server.yml` (job `image`)
- Create: `.github/workflows/release.yml`
- Create: `infra/scripts/release-notes.sh` (executável), `docs/releases/README.md`
- Test: `infra/scripts/tests/release-notes.test.sh`

**Interfaces:**
- Consumes: `lib.sh` (`semver_valid`, `die`, `SFM_ROOT`), `testlib.sh` (Task 1); os `ARG VERSION` e `ARG COMMIT` do `server/Dockerfile` e `sfm version` (P01); `make actionlint` (P01).
- Produces:
  - Imagem `ghcr.io/<dono do repositório, em minúsculas>/sfm-server:<X.Y.Z>`, um índice com `linux/amd64` e `linux/arm64`, rótulos OCI do `docker/metadata-action` (versão, revisão, origem, licença), e `sfm version` imprimindo `sfm <X.Y.Z> (<12 primeiros caracteres do commit>)`.
  - Workflow `release`: em tags `v[0-9]+.[0-9]+.[0-9]+` e `v[0-9]+.[0-9]+.[0-9]+-*`; job `image` (verifica as notas, constrói, publica e confere a versão gravada nas duas plataformas) e job `release` (cria a release com as notas, ou atualiza título e notas se ela já existir; pré-versão quando a versão tem `-`). Só `GITHUB_TOKEN`: `packages: write` no primeiro job, `contents: write` no segundo, `contents: read` no resto.
  - `release-notes.sh`:
    ```
    release-notes.sh --check VERSION          validates docs/releases/VERSION.md; prints nothing; exit 0
    release-notes.sh VERSION IMAGE DIGEST     prints the release notes (the file, then "## Server image" and "## Upgrading")
    SFM_RELEASES_DIR overrides docs/releases (tests)
    errors (exit 1): "'<v>' is not a release number such as 1.2.3 (tags are v1.2.3)";
      "docs/releases/<v>.md is missing. Fix: write the release notes (docs/releases/README.md), merge them, then tag again";
      "docs/releases/<v>.md must have exactly one 'Reindex required:' line (found <n>)";
      "docs/releases/<v>.md: write 'Reindex required: yes' or 'Reindex required: no'"
    wrong number of arguments: usage ("Usage: release-notes.sh --check VERSION" ...), exit 2
    ```
  - `docs/releases/<X.Y.Z>.md`: o formato que todo release exige (e que `upgrade.sh` lê na Task 7).

- [ ] **Step 1: Write the failing test**

`infra/scripts/tests/release-notes.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

notes="$scripts_dir/release-notes.sh"
digest="sha256:4f1c0a7e3b2d6c5a9e8f7061d2c3b4a5968778695a4b3c2d1e0f9a8b7c6d5e4f"

write_notes() { # body lines
  export SFM_RELEASES_DIR="$sandbox/t/releases"
  mkdir -p "$SFM_RELEASES_DIR"
  printf '%s\n' "$@" >"$SFM_RELEASES_DIR/1.3.0.md"
}

test_builds_the_release_notes() {
  write_notes "# SFM 1.3.0" "" "Reindex required: no" "" "## Changes" "- Faster thumbnails."
  run_script "$notes" 1.3.0 ghcr.io/syvoray/sfm-server "$digest"
  assert_eq "$code" 0 "exit code"
  assert_eq "$(printf '%s\n' "$out" | head -n 1)" "# SFM 1.3.0" "notes come first"
  assert_contains "$out" "- Faster thumbnails." "body"
  assert_contains "$out" "docker pull ghcr.io/syvoray/sfm-server:1.3.0" "pull command"
  assert_contains "$out" "Platforms: linux/amd64, linux/arm64. Digest: \`$digest\`" "digest"
  assert_contains "$out" "check out tag v1.3.0, then run \`infra/scripts/upgrade.sh 1.3.0\`" "upgrade"
}

test_check_accepts_a_valid_file_silently() {
  write_notes "# SFM 1.3.0" "Reindex required: yes"
  run_script "$notes" --check 1.3.0
  assert_eq "$code" 0 "exit code"
  assert_eq "$out" "" "output"
}

test_requires_the_file_and_one_reindex_line() {
  export SFM_RELEASES_DIR="$sandbox/t/none"
  run_script "$notes" --check 1.3.0
  assert_eq "$code" 1 "missing file"
  assert_contains "$out" "docs/releases/1.3.0.md is missing. Fix: write the release notes" "missing message"
  write_notes "# SFM 1.3.0"
  run_script "$notes" --check 1.3.0
  assert_contains "$out" "must have exactly one 'Reindex required:' line (found 0)" "no line"
  write_notes "Reindex required: no" "Reindex required: yes"
  run_script "$notes" --check 1.3.0
  assert_contains "$out" "(found 2)" "two lines"
  write_notes "Reindex required: maybe"
  run_script "$notes" --check 1.3.0
  assert_eq "$code" 1 "bad value"
  assert_contains "$out" "write 'Reindex required: yes' or 'Reindex required: no'" "value message"
}

test_rejects_bad_versions_and_arguments() {
  write_notes "Reindex required: no"
  run_script "$notes" --check v1.3.0
  assert_eq "$code" 1 "tag instead of version"
  assert_contains "$out" "'v1.3.0' is not a release number such as 1.2.3 (tags are v1.2.3)" "message"
  run_script "$notes" 1.3.0
  assert_eq "$code" 2 "missing image and digest"
  assert_contains "$out" "Usage: release-notes.sh --check VERSION" "usage"
}

run_tests
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/scripts/tests/release-notes.test.sh`
Expected: FAIL em `test_builds_the_release_notes`, com `exit code: got '127', want '0'`.

- [ ] **Step 3: Implement `infra/scripts/release-notes.sh` and `docs/releases/README.md`**

`release-notes.sh` conforme a interface. Depois do conteúdo do arquivo de notas, ele imprime exatamente:

````

## Server image

```
docker pull <IMAGE>:<VERSION>
```

Platforms: linux/amd64, linux/arm64. Digest: `<DIGEST>`

## Upgrading

Follow docs/hosting/upgrade.md: check out tag v<VERSION>, then run `infra/scripts/upgrade.sh <VERSION>`.
````

`docs/releases/README.md` (em inglês) explica aos mantenedores: (1) antes de cada tag, criar `docs/releases/<X.Y.Z>.md` (sem o `v`) neste formato e fazer merge em `main`:

```markdown
# SFM X.Y.Z

Reindex required: no

## Changes

- One line per user-visible change.

## Upgrade notes

- Anything an operator must do besides running upgrade.sh, or "None".
```

(2) `Reindex required: yes` quando a versão muda a formatação de consulta ou documento do embedding, o schema das coleções ou o tokenizador do vetor esparso (spec §12.4), e então as notas dizem se os vetores densos são copiados (só schema ou tokenizador; rápido) ou gerados de novo; (3) `git tag -a vX.Y.Z -m "SFM X.Y.Z" && git push origin vX.Y.Z` dispara o workflow `release`, que publica `ghcr.io/<dono>/sfm-server:X.Y.Z` para `linux/amd64` e `linux/arm64` e cria a release com essas notas; (4) depois da primeira publicação, conferir em Packages → `sfm-server` → Package settings que o pacote está público; (5) nenhuma tag `latest` é publicada, de propósito (o `prod-check.sh` recusa `latest`).

- [ ] **Step 4: Run test to verify it passes**

Run: `bash infra/scripts/tests/release-notes.test.sh`
Expected: quatro linhas `ok test_...` e `PASS`.

- [ ] **Step 5: Compilar o servidor para a plataforma de destino no estágio de build**

No `server/Dockerfile`, troque a primeira linha `FROM` e a linha `RUN CGO_ENABLED=0 go build ...` do estágio `build`, e acrescente os dois `ARG`, de modo que o estágio fique assim (o resto do arquivo não muda):

```dockerfile
FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=unknown
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags "-s -w -X github.com/syvoray/sfm/server/internal/buildinfo.Version=${VERSION} -X github.com/syvoray/sfm/server/internal/buildinfo.Commit=${COMMIT}" \
    -o /out/sfm ./cmd/sfm
```

O Go compila nativo na máquina do build para a arquitetura de destino; só o estágio final (o `apt-get` da imagem Debian) roda emulado na outra arquitetura.

- [ ] **Step 6: Conferir o build das duas plataformas nesta máquina**

Run:
```bash
for p in amd64 arm64; do
  docker buildx build --platform linux/$p --load -t sfm-server:p11-$p \
    --build-arg VERSION=0.0.0-p11 --build-arg COMMIT=local server
  docker image inspect -f '{{.Architecture}}' sfm-server:p11-$p
  docker run --rm --platform linux/$p sfm-server:p11-$p version
done
```
Expected: para cada plataforma, `amd64` ou `arm64` e a linha `sfm 0.0.0-p11 (local)`.

- [ ] **Step 7: Criar o workflow de release e tornar multi-arquitetura o build de CI**

`.github/workflows/release.yml`, conteúdo exato:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# On a version tag (v1.2.3 or v1.2.3-rc.1): build the server image for linux/amd64 and
# linux/arm64 with the version and commit stamped in, push it to the GitHub container registry
# and create the GitHub release with the notes of docs/releases/<version>.md.
# Only the workflow's own GITHUB_TOKEN is used; the repository holds no secret.
name: release
on:
  push:
    tags:
      - "v[0-9]+.[0-9]+.[0-9]+"
      - "v[0-9]+.[0-9]+.[0-9]+-*"
permissions:
  contents: read
concurrency:
  group: release-${{ github.ref }}
  cancel-in-progress: false
jobs:
  image:
    runs-on: ubuntu-latest
    permissions:
      contents: read
      packages: write
    outputs:
      version: ${{ steps.v.outputs.version }}
      image: ${{ steps.v.outputs.image }}
      digest: ${{ steps.build.outputs.digest }}
    steps:
      - uses: actions/checkout@v7
      - id: v
        name: Version, commit and release notes
        run: |
          version="${GITHUB_REF_NAME#v}"
          bash infra/scripts/release-notes.sh --check "$version"
          image="ghcr.io/${GITHUB_REPOSITORY_OWNER,,}/sfm-server"
          {
            echo "version=$version"
            echo "commit=${GITHUB_SHA::12}"
            echo "image=$image"
          } >>"$GITHUB_OUTPUT"
      - uses: docker/setup-qemu-action@v4
      - uses: docker/setup-buildx-action@v4
      - uses: docker/login-action@v4
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}
      - id: meta
        uses: docker/metadata-action@v6
        with:
          images: ${{ steps.v.outputs.image }}
          flavor: latest=false
          tags: type=semver,pattern={{version}}
      - id: build
        uses: docker/build-push-action@v7
        with:
          context: server
          platforms: linux/amd64,linux/arm64
          push: true
          tags: ${{ steps.meta.outputs.tags }}
          labels: ${{ steps.meta.outputs.labels }}
          build-args: |
            VERSION=${{ steps.v.outputs.version }}
            COMMIT=${{ steps.v.outputs.commit }}
      - name: Check the version stamped in each platform
        env:
          REF: ${{ steps.v.outputs.image }}@${{ steps.build.outputs.digest }}
          WANT: sfm ${{ steps.v.outputs.version }} (${{ steps.v.outputs.commit }})
        run: |
          for platform in linux/amd64 linux/arm64; do
            got="$(docker run --rm --platform "$platform" "$REF" version)"
            echo "$platform: $got"
            if [ "$got" != "$WANT" ]; then
              echo "::error::$platform prints '$got', want '$WANT'"
              exit 1
            fi
          done

  release:
    needs: image
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - uses: actions/checkout@v7
      - name: Create or update the GitHub release
        env:
          GH_TOKEN: ${{ github.token }}
          VERSION: ${{ needs.image.outputs.version }}
          IMAGE: ${{ needs.image.outputs.image }}
          DIGEST: ${{ needs.image.outputs.digest }}
        run: |
          notes="$RUNNER_TEMP/notes.md"
          bash infra/scripts/release-notes.sh "$VERSION" "$IMAGE" "$DIGEST" >"$notes"
          if gh release view "$GITHUB_REF_NAME" >/dev/null 2>&1; then
            gh release edit "$GITHUB_REF_NAME" --title "SFM $VERSION" --notes-file "$notes"
          else
            prerelease=()
            case "$VERSION" in *-*) prerelease=(--prerelease) ;; esac
            gh release create "$GITHUB_REF_NAME" --verify-tag --title "SFM $VERSION" --notes-file "$notes" "${prerelease[@]}"
          fi
```

Em `.github/workflows/server.yml`, o job `image` do P01 (que fazia `docker build -t sfm-server:ci server`) passa a ser:

```yaml
  image:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: docker/setup-qemu-action@v4
      - uses: docker/setup-buildx-action@v4
      - uses: docker/build-push-action@v7
        with:
          context: server
          platforms: linux/amd64,linux/arm64
          push: false
```

Assim um pull request que quebre o build de `arm64` falha antes de chegar a uma tag.

- [ ] **Step 8: Validar os workflows**

Run: `make actionlint`
Expected: código de saída 0 e nenhuma linha de achado (verificado com actionlint v1.7.12 contra estes dois arquivos e o `repo.yml` do P01).

- [ ] **Step 9: Commit**

```bash
chmod +x infra/scripts/release-notes.sh
git add server/Dockerfile .github/workflows infra/scripts/release-notes.sh infra/scripts/tests/release-notes.test.sh docs/releases
git commit -s -m "ci: publish the multi-architecture server image and the release notes on version tags"
```

---

### Task 9: `docs/hosting/`, parte 1: instalação, rede, configuração, Qdrant próprio, operação, backup e atualização

**Files:**
- Create: `docs/hosting/README.md`, `install.md`, `network.md`, `configuration.md`, `vector-database.md`, `operations.md`, `backup-restore.md`, `upgrade.md`
- Test: `infra/scripts/tests/docs-hosting.test.sh`

**Interfaces:**
- Consumes: o modelo `.env.example` (Task 2), os perfis, serviços e portas (Task 3), os modos do proxy (Task 4), a CLI e as mensagens de `prod.sh`, `backup.sh`, `restore.sh`, `upgrade.sh` (Tasks 3, 5, 6, 7) e o formato das notas de release (Task 8).
- Produces: as páginas abaixo, em inglês, com os títulos de seção exatos que o teste confere. Duas âncoras são citadas por scripts e não podem mudar: `install.md#create-the-first-administrator` (`prod.sh up`) e `upgrade.md#rollback` (`upgrade.sh`). As páginas desta tarefa ainda não ligam para as da Task 10 (o teste de links falharia); a Task 10 acrescenta esses links.

- [ ] **Step 1: Write the failing test**

`infra/scripts/tests/docs-hosting.test.sh` (a Task 10 o estende):

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Structure checks of docs/hosting: the pages exist, links resolve, every setting of the
# environment template is documented, and the facts other files point at are there.
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

docs="${SFM_DOCS_DIR:-$repo_root/docs/hosting}"
env_template="${SFM_ENV_TEMPLATE:-$repo_root/infra/compose/prod/.env.example}"

pages="README.md install.md network.md configuration.md vector-database.md operations.md
  backup-restore.md upgrade.md"

# require_lines FILE LINE... fails unless FILE has each LINE exactly.
require_lines() {
  local f="$docs/$1" l
  shift
  for l in "$@"; do
    grep -qxF -- "$l" "$f" || fail "$f has no line: $l"
  done
}

# require_text FILE TEXT... fails unless FILE contains each TEXT.
require_text() {
  local f="$docs/$1" t
  shift
  for t in "$@"; do
    grep -qF -- "$t" "$f" || fail "$f does not mention: $t"
  done
}

test_every_page_exists_and_the_index_links_to_it() {
  for p in $pages; do
    [ -s "$docs/$p" ] || fail "missing page docs/hosting/$p"
    [ "$p" = README.md ] || require_text README.md "]($p)"
  done
}

test_relative_links_resolve() {
  local f target
  for f in "$docs"/*.md; do
    for target in $(grep -oE '\]\([^)#]+' "$f" | sed 's/^](//' | grep -vE '^(https?|mailto):' || true); do
      [ -e "$(dirname "$f")/$target" ] || fail "$f links to $target, which does not exist"
    done
  done
}

test_every_setting_of_the_template_is_documented() {
  local v
  for v in $(sed -nE 's/^#?(SFM_[A-Z0-9_]+|COMPOSE_PROFILES)=.*/\1/p' "$env_template" | sort -u); do
    require_text configuration.md "\`$v\`"
  done
}

test_scripts_named_in_the_docs_exist() {
  local s
  for s in $(cat "$docs"/*.md | grep -oE 'infra/scripts/[a-z-]+\.sh' | sort -u); do
    [ -f "$repo_root/$s" ] || fail "the docs name $s, which does not exist"
  done
}

test_anchors_the_scripts_print_exist() {
  require_lines install.md "## Create the first administrator"
  require_lines upgrade.md "## Rollback"
}

test_network_modes() {
  require_lines network.md "## Mode http" "## Mode tls-provided" "## Mode tls-auto" "## Behind another reverse proxy"
  require_text network.md "the only outbound call" "SFM_PROXY_TRUSTED_PROXIES" "ports 80 and 443"
}





test_examples_use_documentation_addresses() {
  if grep -rqE '192\.168\.[0-9]+\.[0-9]+' "$docs"; then fail "use 192.0.2.x (RFC 5737) for example addresses in docs/hosting"; fi
}

run_tests
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/scripts/tests/docs-hosting.test.sh`
Expected: FAIL em `test_anchors_the_scripts_print_exist`, com `.../docs/hosting/install.md has no line: ## Create the first administrator` (o `grep` também reclama do arquivo inexistente).

- [ ] **Step 3: Escrever as páginas**

Inglês simples, frases curtas, comandos completos em blocos de código, nada de endereço real de máquina (use `files.example.org` e `192.0.2.10`). Todo comando roda a partir de uma instalação em `/opt/sfm`. O que cada página precisa conter:

`docs/hosting/README.md` — título `# Hosting SFM`; um parágrafo sobre o que é a pilha de produção (um host com Docker: proxy, PostgreSQL, Qdrant embutido ou o seu, Tika, servidor e worker; a IA fica onde você escolher); a ordem para começar (install → network → criar o administrador → backups); uma tabela com uma linha por página desta tarefa, cada uma ligada por link relativo (`[install.md](install.md)` etc.).

`install.md` — título `# Install SFM on a Linux host`, com estas seções, nesta ordem:
- `## Requirements`: host Linux x86-64 ou ARM64; Docker Engine com o plugin Compose (testado com Docker Compose v5.1.4); git; disco e memória conforme `sizing.md` (como texto, sem link, até a Task 10); para `tls-auto`, um nome DNS público apontando para o host e as portas 80 e 443 abertas para a internet.
- `## Get the files`: `sudo git clone --branch vX.Y.Z --depth 1 https://github.com/syvoray/sfm.git /opt/sfm`, explicando que X.Y.Z é a release a instalar e que arquivos e imagem precisam ser da mesma release.
- `## Configure`: `cd /opt/sfm/infra/compose/prod`, `sudo cp .env.example .env`, `sudo chmod 600 .env`; os dois geradores (`head -c 24 /dev/urandom | base64 | tr '+/' '-_' | tr -d '='` para `SFM_POSTGRES_PASSWORD`, `head -c 32 /dev/urandom | base64` para `SFM_SECRET_KEY`); o que preencher (`SFM_VERSION`, os dois segredos, `COMPOSE_PROFILES`, rede com link para `network.md`, Qdrant com link para `vector-database.md`); guardar a `SFM_SECRET_KEY` fora do host (gerenciador de senhas), porque sem ela um backup não volta inteiro.
- `## Check`: `sudo /opt/sfm/infra/scripts/prod.sh check`, a saída `prod-check: OK`, um exemplo de linha `ERROR ... Fix: ...`, e que nada sobe enquanto houver uma.
- `## Start`: `sudo /opt/sfm/infra/scripts/prod.sh up` (a primeira vez baixa as imagens e espera tudo ficar saudável), `prod.sh ps`, e `curl -fsS http://192.0.2.10/healthz` respondendo `{"status":"ok"}`.
- `## Create the first administrator` (título exato): a primeira conta criada vira a administradora, e até ela existir quem alcançar o servidor pode criá-la; o `prod.sh up` avisa enquanto não houver. Não existe variável de ambiente para ele: o primeiro administrador vem de `POST /v1/setup` (o que o app faz ao conectar a um servidor sem usuários) ou de `sfm admin user create` (P02 parte A). Em rede local ou VPN: abrir o app, conectar ao endereço do servidor e criar o administrador na hora. Para um servidor alcançável pela internet: subir primeiro com `COMPOSE_PROFILES=http,qdrant`, `SFM_BIND_ADDR=127.0.0.1` e `SFM_HTTP_PORT=8080`, criar o administrador sem expor nada, pela linha de comando (`sudo /opt/sfm/infra/scripts/prod.sh exec -T server sfm admin user create --email you@example.org --name "Your Name" --role admin`, que lê a senha da primeira linha da entrada padrão e nunca de um argumento) ou pelo app através de um túnel (`ssh -L 8080:127.0.0.1:8080 you@files.example.org`, app em `http://localhost:8080`), e só então trocar para `tls-auto` e rodar `prod.sh up` de novo.
- `## Back up from day one`: link para `backup-restore.md`.
- `## Everyday commands`: `prod.sh ps`, `prod.sh logs -f --tail 100 server worker`, `prod.sh restart server`, `prod.sh down` (para; os dados ficam nos volumes) e `prod.sh up`; e o aviso de nunca usar `down -v`, que apaga os volumes.

`network.md` — título `# Network modes`; uma tabela com as colunas Mode, Use it when, Ports published, Outbound calls by the proxy, What devices need, uma linha por modo (`http`: rede privada ou VPN, `SFM_HTTP_PORT`, nenhuma, nada, os apps mostram aviso de conexão sem criptografia; `tls-provided`: você tem um certificado, 80 para redirecionar e 443, nenhuma (sem OCSP e sem ACME), confiar na CA que assinou, e uma CA privada precisa estar instalada no sistema de cada aparelho porque os apps só confiam nos certificados do sistema; `tls-auto`: nome DNS público, 80 e 443, a CA ACME, nada). Seções:
- `## Mode http`: quando usar, `SFM_BIND_ADDR` no endereço da rede local ou da VPN, nunca exposto à internet.
- `## Mode tls-provided`: `SFM_DOMAIN`, `SFM_TLS_CERT_FILE` e `SFM_TLS_KEY_FILE` (caminhos absolutos, PEM, cadeia completa, chave sem senha e legível pelo root); renovar é trocar os arquivos e rodar `prod.sh restart proxy-tls-provided`; o `prod-check` confere par e validade.
- `## Mode tls-auto`: registro DNS A/AAAA; "ports 80 and 443" abertas para a internet, com essas palavras (desafios HTTP na 80 e TLS-ALPN na 443); `SFM_ACME_EMAIL`; os certificados ficam no volume `caddy_data`, que `restore.sh --replace` preserva, e apagá-lo à toa esbarra nos limites da Let's Encrypt; ensaio com `SFM_ACME_CA=https://acme-staging-v02.api.letsencrypt.org/directory`; e a frase "This is the only outbound call the proxy makes: to the ACME directory of the certificate authority (and, while retrying, to its staging endpoint)." — o teste procura "the only outbound call".
- `## How the apps reach the server`: as premissas do §15.3 da spec (a pilha roda em qualquer host com Docker da rede; os apps chegam pela rede local ou pela VPN; exposição à internet só com TLS; os apps confiam só nos certificados do sistema).
- `## Behind another reverse proxy`: quando o host já tem um proxy nas portas 80 e 443: `COMPOSE_PROFILES=http,...`, `SFM_BIND_ADDR=127.0.0.1`, `SFM_HTTP_PORT=8080` e `SFM_PROXY_TRUSTED_PROXIES` com o endereço de onde o seu proxy conecta, como o Caddy o vê (para um proxy no mesmo host, o gateway da rede `edge`, `172.31.255.1` com o `SFM_EDGE_SUBNET` padrão: `docker network inspect sfm-prod_edge -f '{{range .IPAM.Config}}{{.Gateway}}{{end}}'`); o servidor confia no Caddy por conta própria (a sub-rede de `edge`), e o Caddy repassa a ele o endereço real do cliente; e o que o proxy de fora precisa fazer: repassar `Host`, definir `X-Forwarded-For` e `X-Forwarded-Proto`, não bufferizar corpo de requisição nem resposta (uploads de até `SFM_MAX_UPLOAD_BYTES`, 50 GiB por padrão, e o fluxo de eventos), nenhum limite de corpo menor que esse, e tempo ocioso acima de um minuto.
- `## Switching modes`: editar `COMPOSE_PROFILES` e as variáveis do modo e rodar `prod.sh up`, que remove o proxy do modo anterior.
- `## Firewall`: abrir só `SFM_HTTP_PORT` e `SFM_HTTPS_PORT`; métricas ficam em 127.0.0.1; `prod.sh ps` mostra o que está publicado.

`configuration.md` — título `# Configuration reference`; como o arquivo é lido (o Compose lê `infra/compose/prod/.env`; uma variável do shell vence a do arquivo; depois de editar, `prod.sh up`); uma tabela Variable | Default | Meaning com **todas** as variáveis do `.env.example`, cada uma escrita entre crases (o teste procura `` `NOME` ``), com os padrões do modelo e, para as do servidor, os do contrato §3.6 (`SFM_LOG_LEVEL` `info`, `SFM_DB_CONNECT_TIMEOUT` `30s`, `SFM_AUTO_MIGRATE` `true`, `SFM_SHUTDOWN_TIMEOUT` `15s`, `SFM_MAX_UPLOAD_BYTES` `53687091200`, `SFM_ACCESS_TOKEN_TTL` `15m`, `SFM_REFRESH_TOKEN_TTL` `1440h`, `SFM_CONTENT_URL_TTL` `6h`, `SFM_UPLOAD_TTL` `168h`, `SFM_TRASH_RETENTION` `720h`, `SFM_VERSION_KEEP` `10`, `SFM_PROBE_CONCURRENCY` `2`, `SFM_TOOL_TIMEOUT` `2m`, `SFM_TOOL_MEMORY_MB` `2048` (`0` desliga o limite), `SFM_AI_EXTERNAL` `allow`, `SFM_AI_LOCAL_HOSTS` vazio, `SFM_AI_BOOTSTRAP_FILE` vazio, `SFM_AI_HEALTH_INTERVAL` `15s`, `SFM_VISION_MAX_PDF_PAGES` `50`, `SFM_MEDIA_MAX_ANALYZED` `4h`, `SFM_NOTE_MAX_DURATION` `10m`, `SFM_QDRANT_TLS` `false`, `SFM_QDRANT_PREFIX` `sfm`, `SFM_SEARCH_STRICT` `false`, `SFM_SEARCH_RERANK_CANDIDATES` `64`, `SFM_EMBED_DIMENSIONS` `0`), e as da pilha (`SFM_EDGE_SUBNET` `172.31.255.0/24`, `SFM_PROXY_TRUSTED_PROXIES` vazio, `SFM_IMPORT_DIR` `./import`); e uma segunda tabela, "Set by the stack; do not change", com `SFM_HTTP_ADDR` `:8080`, `SFM_METRICS_ADDR` `:9090`, `SFM_DATABASE_URL` (montada com a senha), `SFM_DATA_DIR` `/var/lib/sfm`, `SFM_TRUSTED_PROXIES` (o valor de `SFM_EDGE_SUBNET`: o servidor só acredita em `X-Forwarded-For` vindo do proxy), `SFM_TIKA_URL` `http://tika:9998` e `SFM_LOG_FORMAT` `json`. Nenhuma variável cria o primeiro administrador (ver `install.md`).

`vector-database.md` — título `# Vector database`; o Qdrant embutido (perfil `qdrant`, rede interna, sem chave, volume `qdrant`, telemetria desligada, memória em `SFM_MEM_QDRANT`); `## Use your own Qdrant`: tirar `qdrant` de `COMPOSE_PROFILES`, `SFM_QDRANT_URL` como `host:port` do gRPC (6334 no Qdrant por padrão), `SFM_QDRANT_API_KEY`, `SFM_QDRANT_PREFIX` (toda coleção e todo alias que o SFM cria começa com ele, para conviver com outras coleções); alcançar um Qdrant no próprio host por `host.docker.internal:6334` (o Compose mapeia o nome) e escutando numa interface que os contêineres alcançam; usar a versão do serviço `qdrant` do `docker-compose.yml` ou mais nova na mesma versão maior; `SFM_QDRANT_TLS=true` quando o seu Qdrant serve o gRPC com TLS (P06), e mesmo assim de preferência numa rede privada ou VPN; nunca duas instalações com o mesmo prefixo no mesmo Qdrant; `## Not in backups`: o índice não entra no backup e é reconstruído pela reindexação, que também é preciso rodar ao trocar o embutido pelo seu ou o contrário.

`operations.md` — título `# Operating SFM` (o §17 da spec do ponto de vista de quem hospeda): `## Health` (`/healthz` sempre 200 com o processo vivo; `/readyz` 200 `{"status":"ready"}` ou 503 com `not_ready` quando o banco não responde; `prod.sh ps` mostra a saúde de cada contêiner; a do `worker` é `sfm healthcheck --metrics`, o `/healthz` em `127.0.0.1:9091`, que responde 503 quando o último batimento da fila chegou ao banco há mais de um minuto); `## Logs` (JSON com `request_id`; `prod.sh logs -f --tail 100 server`; achar uma requisição pelo `X-Request-Id` com `prod.sh logs server | grep '"request_id":"<id>"'`; rotação: até 5 arquivos de 10 MB por contêiner); `## Metrics` (Prometheus em `127.0.0.1:9090`, servidor, e `127.0.0.1:9091`, worker; o bloco `scrape_configs` com `job_name: sfm` e os dois alvos; `sfm_build_info`, `sfm_http_requests_total`, `sfm_http_request_duration_seconds`, e `curl -s 127.0.0.1:9090/metrics | grep '^# HELP sfm_'` para ver as demais); `## Admin screens` (saúde da IA, uso e orçamento, fila e índice, na Administração do app); `## Import existing files` (pôr a pasta dentro de `SFM_IMPORT_DIR`, `infra/compose/prod/import/` por padrão, legível pelo usuário 10001 do contêiner, e rodar `sudo /opt/sfm/infra/scripts/prod.sh exec -T server sfm admin import /import/<folder> --user you@example.org --into /Imported`; a origem fica montada somente leitura e nunca muda; repetir o comando traz só o que é novo ou mudou; os arquivos importados são processados depois dos que as pessoas enviam); `## Restarts and limits` (`restart: unless-stopped`, limites `SFM_MEM_*`, como ver `OOMKilled` com `docker inspect -f '{{.State.OOMKilled}}' <container>`, 30 s de parada graciosa para servidor e worker e 1 min para o PostgreSQL).

`backup-restore.md` — título `# Backup and restore`; seções `## What a backup contains` (os quatro arquivos e o que é cada um; o que não entra: o índice vetorial, reconstruído; o `.env` e a `SFM_SECRET_KEY`, que o operador guarda à parte e sem a qual o `restore.sh` recusa; os certificados do proxy), `## Take a backup` (`sudo /opt/sfm/infra/scripts/backup.sh --dest /var/backups/sfm --keep 14`; servidor e worker param enquanto ele roda e os apps veem o servidor indisponível; a duração acompanha o tamanho dos dados), `## Schedule it` (o arquivo `/etc/cron.d/sfm-backup` com a linha `30 3 * * * root /opt/sfm/infra/scripts/backup.sh --keep 14 >>/var/log/sfm-backup.log 2>&1`), `## Keep copies elsewhere` (copiar para outra máquina, cifrado, porque o backup tem todos os arquivos e os hashes de senha; conferir com `cd <backup> && sha256sum -c SHA256SUMS`), `## Restore on a new host` (instalar até "Configure", com a mesma `SFM_SECRET_KEY` e uma `SFM_VERSION` igual ou mais nova que a do backup, sem rodar `prod.sh up`, e então `sudo /opt/sfm/infra/scripts/restore.sh /var/backups/sfm/sfm-backup-<stamp>`), `## Restore over an existing installation` (`--replace`, o que ele apaga e o que mantém, `--yes` para automação), `## The vector index after a restore` (o `restore.sh` pede a reconstrução por `sfm admin reindex` depois que a pilha, worker incluído, fica saudável; um worker a começa em até 10 segundos, e até lá Administração › Índice mostra `collections_missing`; com o Qdrant vazio, como o embutido de uma pilha nova, o worker reconstrói mesmo sem o pedido; a busca vai se completando enquanto isso; com um provedor de embedding externo todos os trechos são reenviados e cobrados; `--no-reindex` só importa com um Qdrant seu que manteve as coleções, e então a reindexação começa depois pela Administração, que mostra a estimativa antes; duração em `upgrade.md#how-long-a-reindex-takes`), `## Test your backups` (um ensaio numa pilha separada no mesmo host: `SFM_PROJECT=sfm-drill SFM_ENV_FILE=/root/drill.env /opt/sfm/infra/scripts/restore.sh <backup>`, com outro `SFM_HTTP_PORT` e outro `SFM_EDGE_SUBNET` (por exemplo `172.31.254.0/24`) no `drill.env` e a mesma chave, e depois `docker compose -p sfm-drill -f /opt/sfm/infra/compose/prod/docker-compose.yml --env-file /root/drill.env down -v`).

`upgrade.md` — título `# Upgrade`; seções `## Before you start` (ler `docs/releases/X.Y.Z.md` da versão nova, em especial `Reindex required`; pular versões é permitido, as migrações rodam em ordem; não há downgrade), `## Upgrade` (os três comandos `sudo git -C /opt/sfm fetch --tags`, `sudo git -C /opt/sfm checkout vX.Y.Z`, `sudo /opt/sfm/infra/scripts/upgrade.sh X.Y.Z`, e o que o script faz em ordem: baixa as imagens, e nada muda se falhar; faz o backup, com servidor e worker parados enquanto isso; grava `SFM_VERSION`; sobe a pilha; o servidor aplica as migrações ao subir; confere a versão; mais `--backup-dest` e `--skip-backup`), `## When a reindex is needed` (notas com `Reindex required: yes`; troca do modelo de embedding na Administração; depois de uma restauração; ao trocar o Qdrant embutido pelo seu ou o contrário; como começar: Administração › Índice, que mostra a estimativa e pede confirmação, ou `prod.sh exec server sfm admin reindex`), `## How long a reindex takes` (quando só mudaram schema ou tokenizador, os vetores densos são copiados do índice ativo e não há chamada de embedding; senão cada trecho é vetorizado de novo e o tempo é o número de trechos dividido pela taxa do modelo de embedding, com o exemplo "3 million chunks at 200 chunks per second take about 4 hours 10 minutes", dito como ilustração e com a orientação de medir a taxa na tela do índice nos primeiros minutos; durante a reindexação a busca usa o índice antigo, e se o modelo antigo sumiu ela fica só por termos e avisa `reindexing`; a troca para o índice novo é atômica), `## Rollback` (título exato; o backup que o `upgrade.sh` tirou antes; os dois casos das mensagens do script: sem migração, voltar `SFM_VERSION` e `prod.sh up`; com migração, voltar `SFM_VERSION`, `git checkout` da tag antiga e `restore.sh --replace <backup>`, perdendo o que foi gravado depois do backup; por que a versão antiga não roda num banco já migrado), `## PostgreSQL major versions` (a pilha fixa `postgres:18`; uma troca de versão maior virá com notas de release: backup na versão antiga e restauração na nova, porque um dump lógico atravessa versões maiores).

- [ ] **Step 4: Run test to verify it passes**

Run: `bash infra/scripts/tests/docs-hosting.test.sh && make infra-test`
Expected: sete linhas `ok test_...` e `PASS`; depois todos os testes de `infra-test` com `PASS`.

- [ ] **Step 5: Commit**

```bash
git add docs/hosting infra/scripts/tests/docs-hosting.test.sh
git commit -s -m "docs(hosting): add install, network, configuration, operations, backup and upgrade guides"
```

---

### Task 10: `docs/hosting/`, parte 2: IA por receita, privacidade, dimensionamento, problemas por sintoma e checklist de segurança

**Files:**
- Create: `docs/hosting/ai-recipes.md`, `privacy.md`, `sizing.md`, `troubleshooting.md`, `security-checklist.md`
- Modify: `docs/hosting/README.md`, `docs/hosting/install.md` (links para as páginas novas)
- Modify (test): `infra/scripts/tests/docs-hosting.test.sh`

**Interfaces:**
- Consumes: o teste e as páginas da Task 9; as mensagens dos scripts (Tasks 2, 3, 5, 6, 7) e do Compose ("Fatos verificados"); as receitas do §9.9, as funções do §9.1, a privacidade do §9.7, os números do §12.1, os avisos do §13.3 e a segurança do §16 da spec.
- Produces: as cinco páginas, em inglês; o índice e o guia de instalação passam a ligar para elas.

- [ ] **Step 1: Estender o teste**

Em `infra/scripts/tests/docs-hosting.test.sh`, a lista de páginas passa a ser:

```bash
pages="README.md install.md network.md configuration.md vector-database.md operations.md
  backup-restore.md upgrade.md ai-recipes.md privacy.md sizing.md troubleshooting.md security-checklist.md"
```

e entram estes testes, antes de `run_tests`:

```bash
test_ai_recipes() {
  require_lines ai-recipes.md "## Reference (local Qwen)" "## Single machine" "## Cloud only" "## Hybrid" "## No AI" "## Automated setup"
  require_text ai-recipes.md "Qwen3.8-27B" "Qwen3-Embedding-8B" "Qwen3-Reranker-8B" "Qwen3-ASR-1.7B" "rerank via chat"
  # Preset ids of the AI layer (P04) and the format of its bootstrap file, linked so that the link test checks it.
  require_text ai-recipes.md "\`vllm\`" "\`llamacpp\`" "\`ollama\`" "\`lmstudio\`" "\`whispercpp\`" "\`openai-compatible\`" "\`openrouter\`" \
    "](../ai/bootstrap.md)" "config/ai.env"
}

test_sizing_table_from_the_spec() {
  require_lines sizing.md "| 4096 | 16 GB | 4 GB |" "| 2048 | 8 GB | 2 GB |" "| 1024 | 4 GB | 1 GB |"
  require_text sizing.md "200,000 files" "3 million chunks" "SFM_MEM_QDRANT"
}

test_privacy_and_security() {
  require_text privacy.md "SFM_AI_EXTERNAL=deny" "SFM_AI_LOCAL_HOSTS" "No telemetry" "QDRANT__TELEMETRY_DISABLED"
  [ "$(grep -c '^- \[ \] ' "$docs/security-checklist.md")" -ge 12 ] || fail "security-checklist.md needs at least 12 checkbox items"
}

test_troubleshooting_covers_the_messages_operators_see() {
  require_text troubleshooting.md \
    "didn't complete successfully" "bind source path does not exist" "port is already allocated" \
    "required variable SFM_VERSION is missing a value" "is not empty" "made with another SFM_SECRET_KEY" \
    "Restoring into an older release is not supported" "embed_unavailable" "OOMKilled" "Pool overlaps"
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/scripts/tests/docs-hosting.test.sh`
Expected: FAIL em `test_ai_recipes`, com `.../docs/hosting/ai-recipes.md has no line: ## Reference (local Qwen)`.

- [ ] **Step 3: Escrever as páginas**

`ai-recipes.md` — título `# AI recipes`. Abertura: a IA é configurada no app (Administração › IA, um assistente): escolher uma receita, cadastrar conexões (preset, URL, chave), ver os modelos descobertos, atribuir as cinco funções e assistir aos testes de capacidade passarem; nada disso é obrigatório. Uma tabela das funções com as colunas Role, Used for, Without it, copiada do §9.1 da spec (`chat`, `vision`, `asr`, `embed`, `rerank`). Uma frase sobre conexões externas: pedem confirmação e um orçamento diário, e todo usuário vê se cada função é local ou externa (link para `privacy.md`). Uma seção por receita, com estes títulos exatos:
Os presets são citados pelo id do catálogo do P04 (o mesmo do arquivo de bootstrap), com o nome de tela ao lado.
- `## Reference (local Qwen)`: Qwen3.8-27B em `chat` e `vision`, Qwen3-Embedding-8B, Qwen3-Reranker-8B e Qwen3-ASR-1.7B, em vLLM ou llama.cpp; como subi-los com o kit de `infra/models` (citado como texto, `infra/models/README.md`), nas portas padrão `chat` 8000, `embed` 8001, `rerank` 8002, `asr` 8003; uma conexão por porta (cada função é um servidor) com o preset `vllm` (vLLM) ou `llamacpp` (llama.cpp) e a URL `http://<gpu-host>:<port>/v1`; o `llamacpp` não oferece `asr`, então a transcrição num `llama-server` usa o preset `openai-compatible` (OpenAI-compatible); tudo local, funciona com `SFM_AI_EXTERNAL=deny`.
- `## Single machine`: Ollama (`ollama`) ou LM Studio (`lmstudio`) com um modelo de visão pequeno e um de embedding, "rerank via chat" (mais lento e mais caro que um reranker dedicado, e o assistente diz isso), e o servidor whisper.cpp do kit para a transcrição, com o preset `whispercpp` (whisper.cpp server) e a URL `http://<host>:8003`, sem `/v1` (o preset acrescenta `/v1/audio/transcriptions` e confere a saúde em `/health`); o Ollama também transcreve com um modelo que aceite áudio, e o teste de capacidade diz se o carregado aceita; o LM Studio não transcreve; um runtime no próprio host Docker é alcançado em `http://host.docker.internal:<port>` e precisa escutar num endereço que os contêineres alcançam, não só em 127.0.0.1.
- `## Cloud only`: uma chave do OpenRouter (`openrouter`) atende as cinco funções; ou OpenAI (`openai`), com rerank via chat; cada conexão externa exige orçamento diário; tudo o que `privacy.md` lista sai da rede; o entendimento da consulta vem desligado porque `chat` é externo.
- `## Hybrid`: `embed` e `rerank` locais num vLLM (`vllm`; o índice e as buscas ficam na rede), `chat`, `vision` e `asr` no OpenRouter (`openrouter`; a análise dos arquivos e o Perguntar vão ao provedor).
- `## No AI`: nada a configurar; arquivos, pastas, envio, download e busca por nome e por termos funcionam; ao configurar depois, o servidor processa o que já está guardado, mostrando antes a estimativa.
- `## Automated setup`: o arquivo de bootstrap do P04, cujo formato está em [`docs/ai/bootstrap.md`](../ai/bootstrap.md) e cujas quatro receitas acima estão prontas em `docs/ai/examples/` (`reference-qwen-local.yaml`, `single-machine.yaml`, `cloud-only.yaml`, `hybrid.yaml`); copiar uma para `infra/compose/prod/config/ai-bootstrap.yaml` (montado em `/etc/sfm`), pôr `SFM_AI_BOOTSTRAP_FILE=/etc/sfm/ai-bootstrap.yaml` no `.env` e as variáveis que o arquivo cita (`AI_HOST`, `OPENROUTER_API_KEY`…) em `infra/compose/prod/config/ai.env`, que `server` e `worker` leem; o servidor aplica o arquivo uma vez, na primeira subida sem conexão de IA, e depois tudo muda pela Administração; o diretório fica fora do git porque esses arquivos podem ter chaves.

`privacy.md` — título `# Privacy`; `## What leaves this host`: uma tabela Destination | When | What is sent com: conexão de IA externa (quando uma função é ligada a ela, depois da confirmação; por função, o que o §9.7 lista: `chat` texto dos arquivos, notas e, no Perguntar, a pergunta com os trechos; `vision` imagens e quadros; `asr` áudio; `embed` trechos e consultas; `rerank` consultas e trechos candidatos); conexão de IA local (os mesmos dados, para uma máquina da sua rede; se ela repassa para a nuvem, o SFM não tem como saber); o seu Qdrant, se houver (todos os metadados, trechos e vetores); a CA ACME, só em `tls-auto` (o nome de domínio e o e-mail da conta); o registro de imagens, quando você roda `prod.sh pull` ou `upgrade.sh` (nada dos seus arquivos). Depois, a frase com "No telemetry": o SFM não envia nenhuma, o Qdrant embutido roda com `QDRANT__TELEMETRY_DISABLED=true` numa rede interna, e PostgreSQL e Tika não alcançam a internet. `## Switches`: `SFM_AI_EXTERNAL=deny` (só endereços locais, conferidos na hora de conectar, no endereço já resolvido), `SFM_AI_LOCAL_HOSTS` (redes privadas fora das faixas usuais), a confirmação e o orçamento das conexões externas, a chave própria do entendimento da consulta (ligada por padrão só quando `chat` é local), o indicador local/externo sempre visível nos apps, e os presets de nuvem já na opção mais privada do provedor. `## Keys and secrets`: chaves de provedor cifradas com `SFM_SECRET_KEY` (AES-GCM) no banco e nunca devolvidas pela API; os backups as levam cifradas; perder a chave obriga a recadastrar as chaves dos provedores.

`sizing.md` — título `# Sizing`; `## Vector index (Qdrant)` com a tabela exata:

```markdown
| Dimensions | Disk per million chunks | Memory per million chunks |
|---|---|---|
| 4096 | 16 GB | 4 GB |
| 2048 | 8 GB | 2 GB |
| 1024 | 4 GB | 1 GB |
```

seguida de: vetores originais em disco e forma quantizada em memória; a dimensão é a do modelo de embedding, ou menor se ele for Matryoshka e `SFM_EMBED_DIMENSIONS` reduzir; o alvo de projeto da v1 é "up to about 200,000 files and 3 million chunks", o que dá cerca de 48 GB de disco e 12 GB de memória para o Qdrant a 4096 dimensões, e 12 GB e 3 GB a 1024; `SFM_MEM_QDRANT` acima da memória da tabela com folga (o padrão `4g` comporta cerca de um milhão de trechos a 4096). `## Files and database`: o volume `data` ocupa o tamanho dos arquivos (conteúdo igual guardado uma vez) mais as versões mantidas (10 por arquivo, `SFM_VERSION_KEEP`) e a lixeira até a purga (30 dias); o PostgreSQL guarda metadados e texto extraído; cada backup mantido ocupa um dump mais um tar do volume `data`. `## Memory limits`: tabela com `SFM_MEM_SERVER` 1g, `SFM_MEM_WORKER` 4g, `SFM_MEM_POSTGRES` 2g, `SFM_MEM_QDRANT` 4g, `SFM_MEM_TIKA` 2g e o proxy fixo em 256m. `## AI hardware`: separado deste host; ver `ai-recipes.md` e `infra/models/README.md`.

`troubleshooting.md` — título `# Troubleshooting`; uma seção `## ` por sintoma, cada uma com causa e conserto, cobrindo pelo menos: `required variable SFM_VERSION is missing a value`; linhas `ERROR` do `prod.sh check`; `service "preflight" didn't complete successfully: exit 1` (rodar `prod.sh check` para ver o porquê); `bind source path does not exist` (caminhos de `SFM_TLS_CERT_FILE` e `SFM_TLS_KEY_FILE`); `port is already allocated` (outro programa na porta, muitas vezes um proxy nas portas 80 e 443: trocar as portas ou seguir `network.md#behind-another-reverse-proxy`); `Pool overlaps with other one on this address space` ao criar a rede `edge` (outra rede do host, ou outra pilha do SFM, usa a mesma faixa: escolher um `SFM_EDGE_SUBNET` livre); `tls-auto` sem certificado (DNS, portas, limites da CA, ensaio com o staging, `prod.sh logs proxy-tls-auto`); aparelhos que não confiam no certificado de `tls-provided`; apps dizendo que o servidor está indisponível (502: `prod.sh ps`, `prod.sh logs server`); `/readyz` com 503 `not_ready`; envios que travam atrás de outro proxy; avisos de busca `embed_unavailable`, `rerank_unavailable`, `reindexing` e `dense_incomplete` (o que cada um quer dizer, conforme o §13.3); busca vazia depois de restaurar (reindexação em curso ou não iniciada); arquivos parados em "aguardando modelo"; contêiner reiniciando sem parar (`OOMKilled` em `docker inspect`, aumentar `SFM_MEM_*`); recusas do `restore.sh` (`is not empty`, `made with another SFM_SECRET_KEY`, `Restoring into an older release is not supported`, `does not match SHA256SUMS`); falhas do `backup.sh` (espaço, permissão no destino, `pg_dump failed`); `SFM_SECRET_KEY` perdida.

`security-checklist.md` — título `# Security checklist`; pelo menos 12 itens `- [ ] `, tirados do §16 da spec e deste plano: `.env` com modo 600 e dono root, segredos gerados como em `install.md`, `SFM_SECRET_KEY` guardada fora do host; HTTPS (`tls-provided` ou `tls-auto`) sempre que a rede não for privada ou VPN, lembrando que os apps aceitam HTTP só com aviso; o primeiro administrador criado logo depois da primeira subida; firewall só com as portas do proxy, métricas em loopback e nenhuma porta de banco publicada (`prod.sh ps`); `SFM_AI_EXTERNAL=deny` quando tudo deve ficar local, e revisão de quais funções são externas, com orçamento; Qdrant embutido na rede interna, ou o seu com chave, numa rede privada e com prefixo próprio; backups agendados, copiados para fora, cifrados e com restauração testada (eles têm todos os arquivos e os hashes de senha; arquivos apagados seguem neles até sair da retenção); atualizar logo que sair uma release, conferindo as notas; sistema do host e Docker atualizados, SSH só por chave; `SFM_PROXY_TRUSTED_PROXIES` correto quando há outro proxy na frente, porque o limite de taxa das rotas de login depende do endereço real do cliente; logs com rotação e sem segredos; Tika numa rede interna própria e imagens atualizadas; vulnerabilidades relatadas em privado, como manda o `SECURITY.md`.

No `README.md` de `docs/hosting/`, acrescente à tabela uma linha para cada página nova, com link relativo. No `install.md`, troque as menções em texto a `sizing.md` e às receitas por links (`[sizing.md](sizing.md)`, `[ai-recipes.md](ai-recipes.md)`) e acrescente, depois de "Create the first administrator", a seção `## Configure AI` com o link para `ai-recipes.md`.

- [ ] **Step 4: Run test to verify it passes**

Run: `bash infra/scripts/tests/docs-hosting.test.sh && make infra-test`
Expected: onze linhas `ok test_...` e `PASS`; depois todos os testes de `infra-test` com `PASS`.

- [ ] **Step 5: Commit**

```bash
git add docs/hosting infra/scripts/tests/docs-hosting.test.sh
git commit -s -m "docs(hosting): add AI recipes, privacy, sizing, troubleshooting and the security checklist"
```

---

### Task 11: Fumaça de produção, passo novo no `smoke.sh`, CI e `make ci` verde

**Files:**
- Create: `infra/scripts/smoke-prod.sh` (executável)
- Modify: `infra/scripts/smoke.sh` (um passo novo, o último), `Makefile` (alvos `smoke-prod`, `shellcheck`, `ci`), `.github/workflows/repo.yml`, `README.md`, `CONTRIBUTING.md`
- Test: `infra/scripts/smoke-prod.sh` (é o próprio teste de ida e volta)

**Interfaces:**
- Consumes: tudo das Tasks 1 a 8; da API do P02 parte A, `POST /v1/setup` (`SetupRequest`: `email`, `name`, `password`, `device_name`, `platform`; 201 com `AuthSession.access_token`), `POST /v1/auth/login` (`LoginRequest`: `email`, `password`, `device_name`, `platform`; 200 com `AuthSession`), o upload tus em `/v1/uploads` (`Authorization`, `Upload-Metadata` com a chave `name`, sem `parent_id` vai para a raiz do espaço pessoal; `Location` relativo) com o cabeçalho `Sfm-File-Id` na resposta do `PATCH` que completa o envio, e `GET /v1/files/{id}/content`; do P06, `POST /v1/search` (`SearchRequest.query`; a resposta lista `hits[].file.id`); do P01, `/healthz`, `/readyz`, `/v1/server-info` e `/metrics` no ouvinte de métricas; do P02 parte B, `/healthz` no ouvinte de métricas do `worker`.
- Produces:
  - `infra/scripts/smoke-prod.sh [--keep]`: monta a imagem do servidor deste checkout (`sfm-server-smoke:0.0.0-smoke`), sobe a pilha de produção no modo `http` em `127.0.0.1:28080` (projeto `sfm-smoke-prod`; métricas em 29090 e 29091), cria o administrador, envia dois arquivos pelo proxy, faz backup, derruba a pilha, restaura o backup num projeto novo e vazio (`sfm-smoke-restore`, mesma chave, outra senha do banco) e confere que os mesmos bytes voltam ao mesmo usuário e que a busca reconstruída acha um arquivo pelo nome. Derruba tudo com os volumes no fim, a menos de `--keep`. Última linha de sucesso: `SMOKE-PROD PASS`; falha: `SMOKE-PROD FAIL: <passo>` e o fim dos logs.
  - `make smoke-prod`; `make ci` com `infra-test` e `caddy-test` antes de `smoke`, e o `smoke` incluindo, como último passo, a fumaça de produção.

- [ ] **Step 1: Write the round-trip test**

`infra/scripts/smoke-prod.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Smoke test of the production profile. Usage: smoke-prod.sh [--keep]
# The server image is built from this checkout; the stack runs in http mode on 127.0.0.1;
# files go in through the proxy; a backup is restored into a second, empty stack, and the same
# files come out of it. Last line on success: SMOKE-PROD PASS
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
scripts="$root/infra/scripts"
keep="${1:-}"
work="$(mktemp -d)"
image=sfm-server-smoke
version=0.0.0-smoke
port=28080
api="http://127.0.0.1:$port"
key="$(head -c 32 /dev/urandom | base64)"
export SFM_COMPOSE_FILE="$root/infra/compose/prod/docker-compose.yml"

# use_stack PROJECT selects the stack the scripts and dc talk to.
use_stack() { export SFM_PROJECT="$1" SFM_ENV_FILE="$work/$1.env"; }
dc() { docker compose -p "$SFM_PROJECT" -f "$SFM_COMPOSE_FILE" --env-file "$SFM_ENV_FILE" "$@"; }

# write_env writes the environment of the current stack: http + bundled Qdrant on 127.0.0.1.
write_env() {
  cat >"$SFM_ENV_FILE" <<EOF
SFM_VERSION=$version
SFM_IMAGE=$image
SFM_POSTGRES_PASSWORD=smoke$(head -c 24 /dev/urandom | base64 | tr -dc 'A-Za-z0-9' | head -c 20)
SFM_SECRET_KEY=$key
COMPOSE_PROFILES=http,qdrant
SFM_BIND_ADDR=127.0.0.1
SFM_HTTP_PORT=$port
SFM_METRICS_PORT=29090
SFM_WORKER_METRICS_PORT=29091
SFM_IMPORT_DIR=$work/import
SFM_MEM_QDRANT=1g
SFM_MEM_TIKA=1g
EOF
  chmod 600 "$SFM_ENV_FILE"
  mkdir -p "$work/import"
}

finish() {
  if [ "$keep" != "--keep" ]; then
    for p in sfm-smoke-prod sfm-smoke-restore; do
      docker compose -p "$p" -f "$SFM_COMPOSE_FILE" --env-file "$work/$p.env" down -v --remove-orphans >/dev/null 2>&1 || true
    done
    rm -rf "$work"
  fi
}
trap finish EXIT
fail() {
  echo "SMOKE-PROD FAIL: $1" >&2
  dc logs --tail 40 server proxy-http >&2 || true
  exit 1
}
status() { curl -s -o /dev/null -w '%{http_code}' "$1" || true; }
wait_status() { # url wanted seconds
  for _ in $(seq "$3"); do [ "$(status "$1")" = "$2" ] && return 0; sleep 1; done
  return 1
}
sha() { if command -v sha256sum >/dev/null; then sha256sum | cut -d' ' -f1; else shasum -a 256 | cut -d' ' -f1; fi; }

# --- API calls (request shapes: api/openapi.yaml, operations createFirstAdmin, login, createUpload)
auth_body='"email":"smoke@example.org","password":"smoke-password-1","device_name":"smoke","platform":"cli"'
api_setup() { # prints the access token of the new first administrator
  curl -fsS -X POST "$api/v1/setup" -H 'Content-Type: application/json' \
    -d "{\"name\":\"Smoke\",$auth_body}" | grep -o '"access_token":"[^"]*"' | cut -d'"' -f4
}
api_login() { # prints an access token for the same administrator
  curl -fsS -X POST "$api/v1/auth/login" -H 'Content-Type: application/json' -d "{$auth_body}" |
    grep -o '"access_token":"[^"]*"' | cut -d'"' -f4
}
tus_upload() { # TOKEN FILE: uploads FILE to the personal space root, prints the new file id
  local size meta loc
  size="$(wc -c <"$2" | tr -d ' ')"
  meta="name $(basename "$2" | tr -d '\n' | base64)"
  loc="$(curl -fsS -D - -o /dev/null -X POST "$api/v1/uploads" -H "Authorization: Bearer $1" \
    -H 'Tus-Resumable: 1.0.0' -H "Upload-Length: $size" -H "Upload-Metadata: $meta" |
    tr -d '\r' | sed -n 's/^[Ll]ocation: //p')"
  case "$loc" in http*) ;; *) loc="$api$loc" ;; esac
  curl -fsS -D - -o /dev/null -X PATCH "$loc" -H 'Tus-Resumable: 1.0.0' -H 'Upload-Offset: 0' \
    -H 'Content-Type: application/offset+octet-stream' --data-binary "@$2" |
    tr -d '\r' | sed -n 's/^[Ss]fm-[Ff]ile-[Ii]d: //p'
}
content_sha() { curl -fsS "$api/v1/files/$2/content" -H "Authorization: Bearer $1" | sha; }

echo "P1. prod-check refuses the template as it is"
use_stack sfm-smoke-template
cp "$root/infra/compose/prod/.env.example" "$SFM_ENV_FILE"
if out="$(bash "$scripts/prod.sh" check 2>&1)"; then fail "the template must be refused"; fi
grep -q "required variable SFM_VERSION is missing a value" <<<"$out" || fail "missing SFM_VERSION not reported: $out"
echo "SFM_VERSION=$version" >>"$SFM_ENV_FILE"
if out="$(bash "$scripts/prod.sh" check 2>&1)"; then fail "empty secrets must be refused"; fi
grep -q "ERROR SFM_SECRET_KEY: is empty" <<<"$out" || fail "empty SFM_SECRET_KEY not reported: $out"
grep -q "ERROR SFM_POSTGRES_PASSWORD: is empty" <<<"$out" || fail "empty password not reported: $out"

echo "P2. the production stack starts in http mode and becomes healthy"
docker build -q -t "$image:$version" --build-arg VERSION="$version" --build-arg COMMIT=smoke "$root/server" >/dev/null ||
  fail "image build"
use_stack sfm-smoke-prod
write_env
bash "$scripts/prod.sh" up >/dev/null || fail "prod.sh up"
[ "$(curl -fsS "$api/healthz")" = '{"status":"ok"}' ] || fail "/healthz through the proxy"
[ "$(curl -fsS "$api/v1/server-info" | grep -o '"version":"[^"]*"')" = "\"version\":\"$version\"" ] || fail "version"

echo "P3. only the proxy and the loopback metrics are published"
for s in postgres qdrant tika; do
  [ -z "$(docker port "$(dc ps -q "$s")")" ] || fail "$s publishes a port"
done
curl -fsS http://127.0.0.1:29090/metrics | grep -q '^sfm_build_info' || fail "server metrics on 127.0.0.1:29090"
[ "$(curl -fsS http://127.0.0.1:29091/healthz)" = '{"status":"ok"}' ] || fail "worker /healthz on 127.0.0.1:29091"
[ "$(status "$api/metrics")" = 404 ] || fail "/metrics must not be reachable through the proxy"

echo "P4. the proxy hides its identity and adds security headers"
headers="$(curl -fsS -D - -o /dev/null "$api/healthz" | tr -d '\r')"
grep -qix 'x-content-type-options: nosniff' <<<"$headers" || fail "X-Content-Type-Options"
grep -qix 'referrer-policy: no-referrer' <<<"$headers" || fail "Referrer-Policy"
if grep -qiE '^(server|via):' <<<"$headers"; then fail "Server or Via header leaks: $headers"; fi

echo "P5. first administrator and two uploads through the proxy"
printf 'smoke-alpha: the lease is adjusted every year.\n' >"$work/smoke-alpha.txt"
head -c 3145728 /dev/urandom >"$work/smoke-beta.bin"
token="$(api_setup)" && [ -n "$token" ] || fail "first administrator"
id_a="$(tus_upload "$token" "$work/smoke-alpha.txt")" && [ -n "$id_a" ] || fail "upload of the text file"
id_b="$(tus_upload "$token" "$work/smoke-beta.bin")" && [ -n "$id_b" ] || fail "upload of the binary file"
sum_a="$(sha <"$work/smoke-alpha.txt")"
sum_b="$(sha <"$work/smoke-beta.bin")"
[ "$(content_sha "$token" "$id_a")" = "$sum_a" ] || fail "download of the text file"
[ "$(content_sha "$token" "$id_b")" = "$sum_b" ] || fail "download of the binary file"

echo "P6. backup.sh writes a complete backup and the stack serves again"
backup_dir="$(bash "$scripts/backup.sh" --dest "$work/backups" --keep 2 | tail -n 1)" || fail "backup.sh"
for f in db.dump data.tar manifest SHA256SUMS; do [ -s "$backup_dir/$f" ] || fail "backup lacks $f"; done
wait_status "$api/readyz" 200 60 || fail "the server did not come back after the backup"
[ "$(content_sha "$token" "$id_b")" = "$sum_b" ] || fail "download after the backup"

echo "P7. restore.sh brings the backup into a new, empty stack"
dc down >/dev/null
use_stack sfm-smoke-restore
write_env
bash "$scripts/restore.sh" "$backup_dir" >/dev/null || fail "restore.sh"

echo "P8. the restored stack serves the same files to the same user"
token="$(api_login)" && [ -n "$token" ] || fail "login on the restored stack"
[ "$(content_sha "$token" "$id_a")" = "$sum_a" ] || fail "restored text file differs"
[ "$(content_sha "$token" "$id_b")" = "$sum_b" ] || fail "restored binary file differs"

echo "P9. the rebuilt index finds a restored file by name"
found=0
for _ in $(seq 120); do
  if curl -fsS -X POST "$api/v1/search" -H "Authorization: Bearer $token" -H 'Content-Type: application/json' \
    -d '{"query":"smoke-alpha"}' | grep -q "$id_a"; then
    found=1
    break
  fi
  sleep 1
done
[ "$found" = 1 ] || fail "search did not find the restored file within 120 s"

echo "SMOKE-PROD PASS"
```

As três funções `api_setup`, `api_login` e `tus_upload` são o único lugar que depende dos formatos de requisição do P02 parte A, e seguem os schemas finais dele (Tasks 5 e 15); o corpo da busca do passo P9 segue o `SearchRequest` do P06.

- [ ] **Step 2: Run the round trip**

Run: `bash infra/scripts/smoke-prod.sh`
Expected: as linhas `P1.` a `P9.` e, por último, `SMOKE-PROD PASS`. É a primeira vez que as Tasks 1 a 8 rodam juntas contra contêineres de verdade; se algo falhar, a linha `SMOKE-PROD FAIL: <passo>` aponta a origem: P1 (Tasks 2 e 3), P2 a P4 (Tasks 3 e 4), P5 (os formatos da API do P02 parte A), P6 (Task 5), P7 e P8 (Task 6), P9 (Task 6 e a reconstrução do índice pelo worker, P06). Corrija na tarefa de origem, com um caso novo no teste dela que reproduza o problema, antes de seguir.

- [ ] **Step 3: Pendurar a fumaça de produção no `smoke.sh`**

No fim de `infra/scripts/smoke.sh`, antes de `echo "SMOKE PASS"`, acrescente um passo numerado com o número seguinte ao último passo do arquivo (o P01 terminou no 8; os planos seguintes acrescentaram os seus). Ele derruba a pilha de desenvolvimento primeiro, para as duas não disputarem memória:

```bash
echo "<N>. production profile: compose stack, proxy, backup and restore (smoke-prod.sh)"
dc down -v --remove-orphans >/dev/null 2>&1 || true
bash "$root/infra/scripts/smoke-prod.sh" || fail "production profile"
```

No `Makefile` da raiz:

```make
.PHONY: smoke-prod

smoke-prod:
	bash infra/scripts/smoke-prod.sh
```

No alvo `shellcheck`, acrescente ao fim da lista de arquivos `infra/scripts/tests/*.sh infra/scripts/tests/stubs/docker`. No alvo `ci`, acrescente `infra-test caddy-test` imediatamente antes de `smoke` (o resto da lista fica como os planos anteriores deixaram).

Em `.github/workflows/repo.yml`, no job `checks`, depois de `- run: make compose-config`:

```yaml
      - run: make infra-test
      - run: make caddy-test
```

O job `smoke` não muda: `make smoke` já inclui a fumaça de produção.

- [ ] **Step 4: Documentar os alvos novos**

`README.md`: uma seção "Self-hosting" com uma frase e o link para `docs/hosting/README.md`. `CONTRIBUTING.md`: os alvos `make infra-test` (testes dos scripts de produção, sem Docker), `make caddy-test` e `make smoke-prod` (com Docker), e que uma release começa por `docs/releases/README.md`.

- [ ] **Step 5: Run the full local gate**

Run: `git add -A && make ci`
Expected: código de saída 0; `actionlint` sem achados; `infra-test` com `PASS` em cada arquivo; `caddy-test` com `PASS`; perto do fim, `SMOKE-PROD PASS`, e a última linha `SMOKE PASS`. `make shellcheck` roda no CI (aqui só se a ferramenta existir).

Run: `docker ps -a --filter label=com.docker.compose.project=sfm-smoke-prod -q; docker ps -a --filter label=com.docker.compose.project=sfm-smoke-restore -q; docker volume ls -q --filter label=com.docker.compose.project=sfm-smoke-restore`
Expected: nada (a fumaça limpou o que criou).

- [ ] **Step 6: Commit**

```bash
chmod +x infra/scripts/smoke-prod.sh
git add -A
git commit -s -m "test(infra): smoke-test the production profile with a backup and restore round trip"
```

---

## Pendências de interface

O que este plano precisou e o contrato não dá, e onde ele diverge. Cada linha diz o que foi presumido.

1. **Saúde do `worker`.** Resolvida pelo contrato §3.5 e pelo P02 parte B: `sfm worker` serve `/healthz` (503 com o batimento da fila mais velho que um minuto) em `SFM_METRICS_ADDR`, e o Compose de produção usa `["CMD", "/usr/local/bin/sfm", "healthcheck", "--metrics"]`, como o de desenvolvimento (Task 3).
2. **Métricas do `worker`.** Resolvida pelo P02 parte B: `sfm worker` honra `SFM_METRICS_ADDR` (`/metrics` e `/healthz`), publicado em `127.0.0.1:${SFM_WORKER_METRICS_PORT:-9091}`, o nome que o Compose de desenvolvimento também usa.
3. **`sfm admin reindex`.** Resolvida pelo P06 (Task 20 e pendência 11 dele) e pelo contrato §4.12: sem argumentos, sem confirmação, só grava um pedido que um worker executa em até 10 s, e funciona com as coleções ausentes; um worker também reconstrói sozinho um alvo ativo cujas coleções sumiram. O `restore.sh` faz o pedido depois de `up --wait`, que agora espera o `worker` saudável (Task 6).
4. **Formatos de requisição do teste de fumaça.** Resolvida pelos planos finais: `SetupRequest`, `LoginRequest`, `AuthSession`, a chave `name` de `Upload-Metadata` e `Sfm-File-Id` no `PATCH` final (P02 parte A, Tasks 5 e 15), e `SearchRequest.query` (P06, Task 19); a verificação inicial que os conferia saiu.
5. **Endereço do cliente e esquema atrás do proxy.** Resolvida pelo contrato §3.2 e pelo P02 parte A: o servidor só acredita em `X-Forwarded-For` vindo de `SFM_TRUSTED_PROXIES` (IPs ou CIDRs separados por vírgula, nunca nomes), e o `Location` do tus volta relativo. Este plano fixa a sub-rede da rede `edge` (`SFM_EDGE_SUBNET`) e a dá ao servidor como `SFM_TRUSTED_PROXIES`; a variável do Caddy virou `SFM_PROXY_TRUSTED_PROXIES`, para não colidir com a do servidor (Tasks 2 a 4).
6. **Backup sem parar o serviço.** Com o contrato atual, a purga apaga um blob assim que nenhuma versão o referencia; um dump seguido do tar com tudo no ar pode, numa corrida, guardar uma versão cujo blob sumiu. Por isso `backup.sh` para `server` e `worker`. Um período de carência na remoção de blobs (P02) permitiria backup sem parada.
7. **TLS até um Qdrant próprio.** Resolvida pelo contrato §3.6 e pelo P06: `SFM_QDRANT_TLS` (`false`), repassada ao `server` e ao `worker` e documentada em `vector-database.md`.
8. **Quem cria a release no GitHub.** O `release.yml` deste plano cria a release da tag (ou só atualiza título e notas, se ela já existir), e só roda nas tags `v[0-9]+.[0-9]+.[0-9]+` e `v[0-9]+.[0-9]+.[0-9]+-*`. Os workflows de release dos apps (P10) só anexam artefatos a ela, com `gh release upload`, nunca a recriam, e disparam nesses mesmos padrões. Resolvido: o `apps-release.yml` do P10 (Task 16) usa os dois padrões acima, então nenhuma tag dispara um sem o outro.
9. **`GET /v1/setup`.** Resolvida pelo contrato §4.13 e pelo P02 parte A: público, responde `SetupStatus` `{"needed": bool}`; o lembrete do `prod.sh up` procura `"needed":true` (Task 3).
10. **Arquivo de bootstrap da IA.** Resolvida pelo P04 (Task 20): formato em `docs/ai/bootstrap.md` e as receitas em `docs/ai/examples/`; os `${NOME}` do arquivo vêm do ambiente, que aqui é `infra/compose/prod/config/ai.env` (Task 3), e `ai-recipes.md` aponta para os dois (Task 10).
11. **O que a imagem precisa ter.** `backup.sh` e `restore.sh` usam `/usr/bin/env`, `tar`, `find` e `/var/lib/sfm` com dono 10001 da imagem do servidor (P01 e P02 parte A); a verificação inicial confere.
12. **Arquivos de outros planos.** O estágio de build do `server/Dockerfile` passa a compilar para a plataforma de destino, e o job `image` de `server.yml` passa a construir as duas arquiteturas; o resto desses arquivos não muda.
13. **Importação em produção** (pendência 8 do P02 parte B). `${SFM_IMPORT_DIR:-./import}` montado somente leitura em `/import` no `server` e no `worker`, como no desenvolvimento, e `sfm admin import` documentado em `operations.md` (Tasks 3 e 9).

## Fora do escopo

- Backup sem interrupção e recuperação a um instante no tempo (arquivamento de WAL): ver a pendência 6.
- Kubernetes, Helm, Swarm, alta disponibilidade e mais de uma réplica do servidor.
- Desafio ACME por DNS e certificados curinga (exigem módulos de provedor de DNS no Caddy).
- Assinatura da imagem, SBOM e atestados além do que o `docker/build-push-action` gera por padrão; publicação no Docker Hub.
- Uma pilha de monitoramento (Prometheus, Grafana) pronta: a documentação só mostra como coletar as métricas.
- Atualização automática do PostgreSQL entre versões maiores (a documentação descreve o caminho por backup e restauração).
- Releases dos apps e o que vai neles: P10.
- Criar tags, publicar releases e fazer push: o plano termina com o branch `p11-production` local e `make ci` verde; publicar é decisão do dono do repositório.
