# SFM P02B — Fila, worker e probe — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Dar ao SFM o trabalho em segundo plano: uma fila de jobs no Postgres, o processo `worker`, o estágio `probe` (tipo real, metadados técnicos e miniaturas de cada versão de arquivo), a rota de miniatura, a fila na administração, a purga agendada da lixeira e das versões antigas, e a importação em massa de uma coleção que já existe (`sfm admin import`). Tudo sem nenhuma IA configurada.

**Architecture:** A fila é a tabela `jobs`, reivindicada com `FOR UPDATE SKIP LOCKED`, acordada por `LISTEN/NOTIFY` com sondagem de reserva, com batimento por worker e retomada dos jobs de um worker que morreu; tarefas periódicas rodam uma vez por intervalo no conjunto inteiro, sob trava consultiva de transação. Quando uma versão vira a atual, o gancho `files.OnVersionCreated` cria a execução do pipeline e enfileira o `probe` na mesma transação, na prioridade que o contexto carrega (importação = `backfill`). O `probe` roda no worker: detecta o tipo pelos bytes e pela extensão, lê EXIF em Go e chama `ffprobe`, `pdfinfo`, `ffmpeg` e `pdftoppm` como processos separados e limitados (`toolrun`); grava o artefato `probe` no Postgres e as miniaturas como arquivos derivados, endereçados pelo hash do blob e pelo tamanho. `serve`, `serve --with-worker` e `worker` montam os mesmos serviços a partir da raiz de composição do P02A; o `worker` serve `/metrics` e um `/healthz` que acompanha o batimento da fila em `SFM_METRICS_ADDR` (contrato §3.5).

**Tech Stack:** Go 1.27 · github.com/gabriel-vasile/mimetype v1.4.16 (MIT) · github.com/bep/imagemeta v1.1.2 (MIT; no binário só traz `golang.org/x/text`, BSD-3-Clause) · e as do P01/P02A sem mudança de versão: pgx v5.13.0 (MIT), google/uuid v1.6.0 (BSD-3-Clause), prometheus/client_golang v1.25.0 (Apache-2.0), oapi-codegen v2.9.0, oapi-codegen/runtime v1.9.1, kin-openapi v0.153.0, sqlc v1.31.1, goose v3.30.1, testcontainers-go v0.45.0, golangci-lint v2.15.0, go-licenses v2.0.1 · PostgreSQL 18 · na imagem do servidor, só como processos separados (spec §4): `ffmpeg`/`ffprobe` (pacote `ffmpeg`), `pdfinfo`/`pdftoppm` (pacote `poppler-utils`) e `prlimit` (pacote `util-linux`) do Debian trixie

**Spec:** `docs/superpowers/specs/2026-11-22-sfm-design.md` — este plano implementa a metade "fila, worker e `probe`" da linha P02 do §19: §8.1 (subcomando `worker`, `serve --with-worker`, `admin import`), §8.2 (tabelas `jobs`, `pipeline_runs`, `artifacts`; regra de importação em massa; agendamento da purga da lixeira e da poda de versões), §8.3 (rota de miniatura; fila na administração), §10 (só o estágio `probe`, as miniaturas, os estados de estágio e o cálculo do estado do arquivo), §3 G1 (importação em massa), §16 (ferramentas externas com limite de tempo e de recursos) e §17 (métricas de fila e de pipeline). Contrato entre planos: `docs/superpowers/plans/2026-11-22-sfm-plan-contract.md`, §3, §4.1–§4.9 e §4.14 (o resumo que o `sfm admin import` imprime antes de copiar e o `--dry-run`).

## Global Constraints

Valem todas as do P01 (licença e cabeçalho SPDX, dependências permitidas, inglês em tudo que vai para o repositório, Conventional Commits com `-s`, módulo `github.com/syvoray/sfm/server`, contrato OpenAPI como fonte única, código gerado versionado e nunca editado à mão, `snake_case`, `problem+json`, UUIDv7, configuração só por `SFM_*`, sem telemetria) e as do contrato. Mais as deste plano:

- Trabalho no branch `p02b-worker-probe`, criado a partir de `main` com o P02A integrado.
- Migrações só na faixa `00020`–`00029`. Consultas em `internal/store/queries/jobs.sql`, `pipeline.sql` e `imports.sql`.
- Handlers devolvem `error`; o erro visível ao cliente é sempre `*apperr.Error`. Quem não tem acesso a um nó recebe `apperr.NotFound`; `Forbidden` só para "esta ação é de admin".
- Nenhum programa externo é chamado por shell nem com `os/exec` direto: tudo passa por `toolrun.Run` (tempo máximo, saída máxima, memória máxima quando há `prlimit`, ambiente mínimo, grupo de processos próprio). `ffmpeg` e `poppler` nunca são ligados ao binário (spec §4).
- Nada neste plano chama IA. Tudo funciona sem nenhuma função de IA configurada.
- Teste que usa `ffmpeg`, `ffprobe`, `pdfinfo` ou `pdftoppm` começa com `exttool.Require(t, ...)` (contrato §3.4). Arquivos de exemplo são gerados no teste (`testutil/samples`), nunca baixados.
- Prioridades do contrato: `jobs.PriorityInteractive` (100), `jobs.PriorityNormal` (50), `jobs.PriorityBackfill` (10). Upload recente passa à frente de importação (spec §10).
- Miniaturas: JPEG de 256 e 1024 pixels no lado maior, nunca ampliadas, com transparência achatada sobre branco e orientação aplicada.
- Toda mudança de estado de um job em execução confere `locked_by`: um worker que perdeu o job não sobrescreve quem o retomou.
- A origem de uma importação nunca é alterada: o importador só lê, e o Compose a monta somente leitura.
- Toda chave estrangeira deste plano para `nodes`, `file_versions` e `users` tem `ON DELETE CASCADE`: a purga e a poda do P02A apagam essas linhas.
- O trabalho em segundo plano é montado sobre a raiz de composição do P02A (`newApp`, em `cli/wire.go`): nenhum comando (`serve`, `worker`, `admin import`) monta os serviços do P02A por conta própria; só o `filestest`, nos testes, repete essa montagem.
- Valores da spec e do contrato, usados como padrão: lixeira 720 h (`SFM_TRASH_RETENTION`); 10 versões por arquivo (`SFM_VERSION_KEEP`).

## Review Focus

Falhas que a spec implica e que mais provavelmente mordem quem usa. Cada linha aponta o teste que a prende.

1. **O worker morre no meio de um job** (o contêiner reinicia, o `ffmpeg` estoura a memória). Esperado: o job volta à fila depois de `StaleAfter` e roda em outro worker; nunca fica "em execução" para sempre; um job que derruba o worker toda vez termina `failed` depois de `MaxAttempts` em vez de girar sem fim, e o estágio do arquivo fica `failed`. Testes: `TestReclaimsJobsOfDeadWorker` e `TestJobThatKeepsKillingWorkersFails` (Task 4), `TestProbeFailureMarksStageFailed` (Task 9).
2. **Arquivo corrompido, vazio ou com a extensão errada** (um `.jpg` que é texto, um vídeo truncado, um PDF ilegível, zero bytes). Esperado: o `probe` termina `done` com o que conseguiu ler, sem miniatura, e o arquivo fica `ready`; nunca `failed`, nunca tentativas sem fim. Testes: `TestInspectTrustsContentOverExtension`, `TestInspectCorruptMediaIsBestEffort` e `TestInspectEmptyFile` (Task 7), `TestProbeOfCorruptFileIsDoneWithoutThumbnail` (Task 9).
3. **Foto e vídeo gravados com o celular de lado** (EXIF orientation 6 ou 8; vídeo com matriz de rotação). Esperado: miniatura em pé, e largura e altura como exibidas. Testes: `TestImageThumbnailHonoursEXIFOrientation` e `TestVideoThumbnailHonoursRotation` (Task 8), `TestInspectReportsDisplayedSize` (Task 7).
4. **Importação interrompida e repetida** (Ctrl-C, worker reiniciado, o admin roda o mesmo comando de novo). Esperado: nenhum arquivo duplicado, o que já entrou é pulado sem reler o conteúdo, a origem fica intacta. Testes: `TestImportRerunSkipsUnchangedFiles`, `TestImportResumesAfterInterruption` e `TestImportNeverWritesToSource` (Task 12).
5. **Uma importação grande enterra o upload de agora.** Esperado: o `probe` de um arquivo recém-enviado roda antes da fila acumulada da importação. Testes: `TestHigherPriorityRunsFirst` (Task 3), `TestNewVersionHookUsesContextPriority` (Task 6), `TestImportedFilesProbeAtBackfillPriority` (Task 12).

Outras bordas que os testes das tarefas já cobrem: ferramenta que trava ou inunda a saída (Task 2), dois workers disputando o mesmo job (Task 3), Postgres que derruba a conexão do `LISTEN` (Task 4), worker vivo mas sem banco, que o `/healthz` acusa (`TestHealthFollowsTheHeartbeat`, Task 4), tarefa periódica com vários workers vivos (Task 5), duas etapas atualizando a mesma execução ao mesmo tempo (Task 6), texto com `\u0000` num artefato (Task 6), URL assinada de outro arquivo na rota de miniatura (Task 11), nomes de lixo do sistema operacional e links simbólicos na origem da importação (Task 12).

## Fatos verificados em 2026-11-22

Executados nesta máquina (macOS 27, Apple Silicon), num diretório descartável, com Go 1.27.0, FFmpeg 9.0.1 e as ferramentas fixadas pelo P01. O daemon do Docker não respondeu durante a escrita deste plano, então nada abaixo foi rodado contra Postgres, Debian ou Ubuntu: isso está em "A verificar no início".

**Bibliotecas**

- `go list -m` resolve `github.com/gabriel-vasile/mimetype v1.4.16` (publicada em 2026-10-17) e `github.com/bep/imagemeta v1.1.2` (2026-11-16), as duas MIT. O código de produção do imagemeta só importa a biblioteca padrão e `golang.org/x/text` (BSD-3-Clause); o `andybalholm/brotli` do seu `go.mod` aparece só num comentário e nos testes.
- mimetype v1.4.16 (`mimetype.DetectFile`, `mimetype.Detect`) reconhece pelo conteúdo: PNG, JPEG, GIF, BMP, TIFF, SVG (`image/svg+xml`), MP4 (`video/mp4`), M4A (`audio/x-m4a`), WebM (`video/webm`), Matroska (`video/matroska`), MP3 (`audio/mpeg`), WAV (`audio/wav`), FLAC (`audio/flac`), Ogg Opus (`audio/ogg`), PDF, ZIP, gzip, JSON, CSV (`text/csv`), XML, HTML, RTF (`text/rtf`), e-mail (`message/rfc822`), e contêineres mínimos montados com `archive/zip` de docx, xlsx, pptx, odt, ods, epub e jar, cada um com o seu MIME específico. Texto vem com parâmetro (`text/plain; charset=utf-8`, `charset=utf-16le`, `charset=iso-8859-1`), que este plano remove. Markdown, YAML e Go são só `text/plain`; bytes aleatórios são `application/octet-stream`; um texto chamado `.jpg` é `text/plain`; **um arquivo vazio é `text/plain`**.
- imagemeta v1.1.2: `imagemeta.Decode(imagemeta.Options{R, ImageFormat, Sources: imagemeta.EXIF | imagemeta.CONFIG, ShouldHandleTag, HandleTag})` exige o formato (`ImageFormatAuto` não está implementado; BMP não está na lista e dá erro). Formatos: `JPEG`, `TIFF`, `PNG`, `WebP`, `HEIF`, `AVIF`, `GIF` (só `CONFIG`) e RAW. Com `ShouldHandleTag` devolvendo sempre `true`, chegam as tags de `IFD0`, `IFD0/ExifIFDP` e `IFD0/GPSInfoIFD`: `DateTimeOriginal` e `OffsetTimeOriginal` como `string`, `Orientation` como `uint16`, `Make` e `Model` como `string`, `GPSLatitude`/`GPSLongitude` já em graus decimais (`float64`, sem sinal) com `GPSLatitudeRef`/`GPSLongitudeRef` (`"S"`, `"W"`). `DecodeResult.ImageConfig` traz a largura e a altura **gravadas**, sem aplicar a orientação. `Tags.GetLatLong()` aplica as referências, mas devolve `0, 0` sem erro quando não há GPS. **`Tags.GetDateTime()` interpreta um `DateTimeOriginal` sem `OffsetTimeOriginal` no fuso local da máquina** (deu `-03` aqui): o plano lê os dois campos e usa UTC quando não há deslocamento.

**ffprobe e ffmpeg 9.0.1**

- `ffprobe -v error -print_format json -show_format -show_streams` devolve `format.format_name`, `format.duration` como string (`"3.000000"`), `format.tags` (`creation_time` `"2024-05-06T07:08:09.000000Z"`, `location` em ISO 6709 `"+37.3349-122.0090/"`, `title`, `artist`) e, por fluxo, `codec_type`, `codec_name`, `width` e `height` (números), `sample_rate` (string), `channels` (número), `avg_frame_rate` (`"25/1"`), `disposition.attached_pic` (0 ou 1) e `side_data_list` com `{"side_data_type": "Display Matrix", "rotation": 90}`. A caixa das chaves das tags muda com o formato (`ENCODER` no Matroska, `encoder` no MP4).
- A rotação do `ffprobe` é em graus anti-horários: vídeos gravados com `-display_rotation 90`, `270` e `180` aparecem com `90`, `-90` e `-180`.
- Vídeo truncado: `ffprobe` sai com 1, `stdout` `{}` e `moov atom not found` no `stderr`; o `ffmpeg` sai com 183. Arquivo vazio ou de texto: `ffprobe` sai com 1. Mas um texto chamado `.jpg` faz o `ffprobe` sair com **0** (ele escolhe o demuxer pela extensão): por isso o plano só chama `ffprobe` quando os bytes dizem áudio, vídeo ou imagem sem dimensões.
- O grafo de miniatura da Task 8 (`-noautorotate`, transparência achatada sobre branco com `drawbox` + `overlay`, filtro de orientação, `split` em dois `scale` com `w='min(N,iw)':h='min(N,ih)':force_original_aspect_ratio=decrease`, `-q:v 4`) produz, a partir da imagem de quadrantes (vermelho, verde, azul, branco), as oito orientações EXIF da tabela da Task 8; 3000×2000 vira 256×171 e 1024×683; 1023×577 vira 256×144 e 1023×577; 40×20 fica 40×20 nos dois tamanhos; o PNG transparente com só o quadrante vermelho opaco sai vermelho e branco.
- Sem `-noautorotate`, o ffmpeg 9 já gira JPEG pela orientação EXIF e vídeo pela matriz de rotação; com `-noautorotate` e o filtro explícito o resultado é o mesmo. O plano usa sempre o caminho explícito, para não depender de qual versão do ffmpeg gira imagens.
- Vídeo com `-display_rotation 90`, `270` e `180`, com `-noautorotate` e os filtros `transpose=2`, `transpose=1` e `hflip,vflip`, dá o mesmo quadro que o ffmpeg girando sozinho.
- `-ss` depois do fim do vídeo não produz quadro: o `ffmpeg` sai com 234 e não grava nada. A Task 8 tenta de novo na posição 0.
- Vídeo de amostra só com codificadores nativos (sem libx264): `ffmpeg -loop 1 -framerate 10 -i quad.png -f lavfi -i sine=frequency=440:duration=2 -t 2 -c:v mpeg4 -q:v 3 -pix_fmt yuv420p -c:a aac -shortest out.mp4`, e a rotação depois com `ffmpeg -display_rotation 90 -i out.mp4 -c copy rotated.mp4`. Essa cópia **descarta** a tag `creation_time` (mantém `location`); passar `-metadata creation_time=... -metadata location=...` no passo da cópia mantém as duas e a rotação 90.

**`toolrun`**

- O pacote da Task 2, escrito numa pasta descartável, passa nesta máquina: captura do `stdout`, programa ausente, saída diferente de zero com o fim do `stderr`, morte do grupo de processos no tempo máximo (volta em 0,3 s mesmo com um filho em segundo plano), limite de saída (para uma inundação em 0,01 s), ambiente sem `SFM_*`, `stdin` vazio e cancelamento pelo chamador. O teste de memória pula: o macOS não tem `prlimit`.

**sqlc e oapi-codegen**

- As migrações e consultas das Tasks 3, 6, 9 e 12, sobre um esboço das tabelas do P02A (`users.email`, `nodes.current_version_id`, `nodes.trashed_at`, `file_versions.media_kind`), geram com sqlc 1.31.1 e compilam. Com a configuração anulável que o P02A anuncia (`emit_pointers_for_null_types: true` e sobrescritas `nullable` de `uuid` e `timestamptz`), `jobs.node_id` vira `*uuid.UUID`, `jobs.locked_at` vira `*time.Time`, e `jsonb`/`bytea` anuláveis continuam `[]byte`. `sqlc.arg(media_kind)::text` dá `string` mesmo numa coluna anulável. Os métodos e parâmetros gerados são os que as tarefas citam (por exemplo `ClaimJobs(ctx, ClaimJobsParams{WorkerID, Kind, MaxJobs int32}) ([]ClaimJobsRow, error)`, `EnqueueJob(ctx, EnqueueJobParams{ID, Kind, Payload []byte, Priority int32, DelaySeconds float64, UniqueKey, NodeID *uuid.UUID}) (uuid.UUID, error)`, `InsertPipelineRun(...) (int64, error)`, `TryLockSchedule(ctx, name string) (bool, error)`).
- oapi-codegen 2.9.0 com os fragmentos das Tasks 10 e 11 gera `gen.QueueStats{Kinds []QueueKindStats; OldestQueuedSeconds float64; Parked []QueueParkedReason}`, `gen.QueueKindStats{Done, Failed int64; Kind string; OldestQueuedSeconds float64; Parked, Queued, Running int64}`, `gen.QueueParkedReason{Jobs int64; Reason string}`, `gen.PipelineStatus{Stages map[string]PipelineStage; Status PipelineStatusStatus; VersionId openapi_types.UUID}`, `gen.PipelineStage{Reason *string; State PipelineStageState; UpdatedAt time.Time}`, as constantes `gen.PipelineProcessing`, `gen.PipelineReady`, `gen.PipelinePartial` e `gen.StagePending` … `gen.StageSkipped`, o campo `File.Pipeline *PipelineStatus` com `omitempty`, e na interface strict `GetQueueStats(ctx, GetQueueStatsRequestObject) (GetQueueStatsResponseObject, error)`, com `GetQueueStats200JSONResponse` e `GetQueueStatsdefaultApplicationProblemPlusJSONResponse{Body Problem; StatusCode int}`. A operação `raw` da miniatura não gera nada.
- **Com `exclude-tags: [raw]`, o contrato embutido (`gen.GetSpec()`) guarda o caminho da operação `raw` mas sem a operação**: o roteador do kin-openapi responde "method not allowed" para `GET /v1/files/{id}/thumbnail`, então o `assertMatchesContract` do P01 não serve para rotas `raw`. Validando contra `api/openapi.yaml` carregado com `openapi3.NewLoader().LoadFromFile`, as respostas 200 `image/jpeg` (o corpo binário não é validado), 304 sem corpo e 404 `problem+json` passam com `IncludeResponseStatus: true`. A Task 11 usa esse caminho.

**Compose**

- `docker compose config` (Compose v5; só lê os arquivos, não precisa do daemon) aceita o arquivo da Task 14 montado sobre o do P01 com o que o plano do P02A acrescenta (`SFM_SECRET_KEY`, `SFM_DATA_DIR`, volume `data`): as extensões `x-sfm-build: &sfm-build` e `x-sfm-env: &sfm-env` usadas como `build: *sfm-build` e `environment: *sfm-env` nos dois serviços dão ao `worker` exatamente o ambiente do `server` (`SFM_DATABASE_URL`, `SFM_DATA_DIR`, `SFM_HTTP_ADDR`, `SFM_METRICS_ADDR`, `SFM_SECRET_KEY`, todas presentes no Compose de produção do P11); `command` sai `["worker"]`, a porta `127.0.0.1:9091->9090`, o teste de saúde `["CMD", "/usr/local/bin/sfm", "healthcheck", "--metrics"]`, `depends_on.server.condition` `service_healthy`, e `${SFM_IMPORT_DIR:-./import}:/import:ro` vira um bind com `read_only: true`.

**Fumaça**

- O JSON que `encoding/json` gera para o `Pipeline` de um `gen.File` (os tipos gerados de "oapi-codegen" acima) é `"pipeline":{"stages":{"probe":{"state":"done","updated_at":"2026-11-22T10:00:00.123456Z"}},"status":"ready","version_id":"<uuid>"}`. Os filtros `jq` do bloco da Task 14, sobre uma página `{"items": [...], "next_cursor": null}` com esse objeto e sobre um `QueueStats`: o de identificador devolve o id do arquivo pelo nome; o de pipeline dá `true` e, num `File` sem `pipeline`, sai com 1; o de duplicata conta 1; o da fila dá `true`.
- O PNG 8×8 (91 bytes) e o PDF de uma página (702 bytes) de `samples.PNG(8, 8)` e `samples.PDF(1, "Smoke", "SFM")`, em base64 no bloco da Task 14, voltam idênticos com o `base64 -d` do macOS, e o mimetype v1.4.16 os detecta como `image/png` e `application/pdf`.
- `bash -n` aceita o bloco do `smoke.sh` da Task 14 montado sobre o cabeçalho do P01 e os auxiliares do P02A (`authed`, `token`, `admin_email`). O `shellcheck` não está instalado nesta máquina; o CI o roda (`make shellcheck`, P01).
- `pdfinfo` e `pdftoppm` não estão instalados nesta máquina e não rodaram: o formato de saída e as opções que o plano supõe para eles são conferidos pelos itens 19 e 21 de "A verificar no início", antes de qualquer código, e pelos testes com `exttool.Require` no CI.

## A verificar no início

O que não pôde ser executado aqui: o código do P02A ainda não existe (os nomes dele abaixo vêm do plano dele, já terminado), e o daemon do Docker não respondeu enquanto este plano era escrito (então nada rodou contra Postgres, Debian ou Ubuntu). A Task 1 roda estes comandos antes de qualquer código e anota os resultados no corpo do commit da Task 1.

| # | Suposição | Comando | Esperado |
|---|---|---|---|
| 1 | O P02A está integrado e verde | `git switch main && make ci` | última linha `SMOKE PASS` |
| 2 | Construtores do P02A que `filestest` usa | `grep -rn '^func New' server/internal/secrets server/internal/auth server/internal/blob server/internal/files` | `secrets.New`, `auth.NewTokens`, `auth.NewService`, `auth.NewContentSigner`, `blob.NewFS` e `files.NewService(st, blobs, signer)`, como no plano do P02A |
| 3 | Usuário com espaço pessoal | `grep -rn 'func (s \*Service) CreateUser\|func (s \*Service) OnUserCreated\|func (s \*Service) CreatePersonalSpaceTx' server/internal` | `auth.Service.CreateUser(ctx, auth.NewUser)`, `auth.Service.OnUserCreated` e `files.Service.CreatePersonalSpaceTx` |
| 4 | A raiz de composição | `sed -n '/^type app struct/,/^}/p;/^func/p' server/internal/cli/wire.go` | `app` com os campos `cfg`, `store`, `keyring`, `tokens`, `auth`, `blobs`, `content`, `files`, `uploads` e `hub`; `newApp(cfg, st, log)`, `(*app).deps(log, instanceID, reg)` e `(*app).run(ctx)`, que roda o `hub.Run` e o `ticker` de limpeza de uploads que a Task 13 troca por `Queue.Every` |
| 5 | Onde ficam blobs e uploads | `grep -n 'DataDir' server/internal/cli/wire.go` | `<DataDir>/blobs` e `<DataDir>/uploads` |
| 6 | `httpapi.Deps` e a rota `raw` de conteúdo | `grep -n 'Files \|Content \|Uploads \|Events ' server/internal/httpapi/server.go; grep -rn 'files/{id}/content' server/internal/httpapi/*.go` | `Deps.Files`, `Deps.Content`, `Deps.Uploads` e `Deps.Events`; `mux.Handle("GET /v1/files/{id}/content", contentHandler(d))` em `NewHandler` |
| 7 | Escrever um `*apperr.Error` como problema numa rota `raw` | `grep -rn 'func WriteError' server/internal/httpapi` | `func WriteError(w http.ResponseWriter, r *http.Request, err error)` |
| 8 | `FileView`, `SetMediaKind` e a conversão para `gen.File` | `grep -n 'MediaKind' server/internal/files/*.go; grep -n 'func toFile' server/internal/httpapi/files.go` | `FileView.MediaKind *string`, `func (s *Service) SetMediaKind(ctx context.Context, versionID uuid.UUID, kind string) error` e `toFile(files.FileView) gen.File` |
| 9 | Colunas do P02A que este plano lê | `grep -n 'CREATE TABLE\|email\|current_version_id\|trashed_at' server/internal/store/migrations/0001*.sql` | `users.email`; `nodes.current_version_id` e `nodes.trashed_at` |
| 10 | sqlc com ponteiros para colunas anuláveis | `grep -n 'emit_pointers_for_null_types\|nullable' server/sqlc.yaml` | `emit_pointers_for_null_types: true` e as sobrescritas `nullable` de `uuid` e `timestamptz` |
| 11 | Variáveis do P02 em `config.Config` | `grep -n 'SFM_SECRET_KEY\|SFM_DATA_DIR\|SFM_TRASH_RETENTION\|SFM_VERSION_KEEP' server/internal/config/config.go` | os campos `SecretKey` (`config.Secret`), `DataDir`, `TrashRetention` e `VersionKeep` |
| 12 | Registro de coletores Prometheus e o `sfm healthcheck` | `grep -n 'func (r \*Registry)' server/internal/metrics/*.go; grep -n 'SFM_HTTP_ADDR\|func ' server/internal/cli/healthcheck.go` | `Handler`, `Registerer` e `HTTPMiddleware` (P01, Task 8); a função que monta a URL de `/healthz` a partir de `SFM_HTTP_ADDR`, que a Task 13 reusa para `--metrics` |
| 13 | O despacho de `sfm admin` | `grep -n 'func runAdmin\|case "' server/internal/cli/admin.go` | `runAdmin(ctx, args, getenv, stdout, stderr) int` com `case "user"`, onde entra `case "import"` |
| 14 | O que o `smoke.sh` do P02A deixa pronto | `grep -n 'authed()\|^token=\|^admin_email=\|finish()\|fail()\|^echo "[0-9]*\.' infra/scripts/smoke.sh` | `authed` (curl com o token), `token` e `admin_email`, `finish` e `fail` como o P01 os deixou, e o último passo numerado 20 (o bloco da Task 14 começa no 21) |
| 15 | O serviço `server` no Compose | `sed -n '/^  server:/,/^  [a-z]*:$/p' infra/compose/docker-compose.yml` | `build`, `environment` (com `SFM_SECRET_KEY` e `SFM_DATA_DIR`) e o volume `data` |
| 16 | Filtro por tipo de mídia na listagem, e a tag `admin` | `grep -n 'media_kind\|^  - name:' api/openapi.yaml` | o parâmetro de `GET /v1/files` que filtra por tipo, e a tag `admin` |
| 17 | Um ajudante de contrato para rotas `raw` | nenhum: resolvido pelo plano do P02A | o P02A define `assertMatchesFileContract` em `contract_test.go` (Task 14 dele), no pacote `httpapi_test`; os testes das Tasks 10, 11 e 13 deste plano são do pacote interno `httpapi`, que não o enxerga, então `loadContractFile` e `assertRawMatchesContract` ficam |
| 18 | As versões novas resolvem | `cd server && go list -m github.com/gabriel-vasile/mimetype@v1.4.16 github.com/bep/imagemeta@v1.1.2` | as duas linhas, sem erro |
| 19 | Ferramentas no Debian da imagem | `docker run --rm debian:trixie-slim sh -c 'apt-get update -qq && apt-get install -y -qq --no-install-recommends ffmpeg poppler-utils >/dev/null && ffmpeg -version \| head -1 && pdfinfo -v 2>&1 \| head -1 && command -v prlimit && ffmpeg -hide_banner -h full \| grep -c display_rotation'` | ffmpeg 7.x, poppler 25.x, `/usr/bin/prlimit` e um número ≥ 1 |
| 20 | Ferramentas no runner do CI | o mesmo comando com a imagem da versão do Ubuntu que o `ubuntu-latest` do GitHub usa no dia (`ubuntu:24.04` ou `ubuntu:26.04`) | ffmpeg ≥ 6.1, `prlimit` e um número ≥ 1 |
| 21 | Saída do `pdfinfo` | no contêiner do item 19, `pdfinfo -isodates doc.pdf` sobre o PDF de `samples.PDF(3, "Sample title", "Sample author")` | as linhas `Title:           Sample title`, `Author:          Sample author`, `CreationDate:    2024-05-06T07:08:09Z` e `Pages:           3` |

O que fazer com cada divergência:

- Itens 2 a 8 e 11 a 13: os nomes do P02A aparecem neste plano como o plano dele os define (conferidos contra o plano terminado). Se o código tiver outros, use os reais, sem mudar o que as tarefas produzem.
- Item 9: se `users.email` ou as duas colunas de `nodes` tiverem outro nome, ajuste as consultas `ImportUserIDByEmail` (Task 12) e `CurrentVersionsWithoutRun` (Task 6).
- Item 10: se a sobrescrita `nullable` de `uuid` faltar, acrescente ao `sqlc.yaml` a sobrescrita de coluna `jobs.node_id` → `*uuid.UUID` (como em "Fatos verificados").
- Item 14: no bloco do `smoke.sh` da Task 14, use os nomes reais de `authed`, `token` e `admin_email` e renumere os passos 21 a 25 a partir do último passo do P02A.
- Item 15: o que o P02A tiver posto em `build` e `environment` do `server` vai, como está, para as extensões `x-sfm-build` e `x-sfm-env` da Task 14.
- Itens 19 e 20: se `display_rotation` faltar no ffmpeg do runner, `samples.Video` (Task 2) grava a rotação com `-metadata:s:v:0 rotate=<graus no sentido horário>`; se `prlimit` faltar na imagem, acrescente `util-linux` ao `apt-get install` da Task 14.
- Item 21: se o formato do `pdfinfo` for outro, ajuste o texto de exemplo de `TestParsePDFInfo` (Task 7) ao real antes de implementar `parsePDFInfo`.

Comportamentos do Postgres que o plano usa e que não rodaram aqui — `ON CONFLICT` com o predicado de um índice único parcial, `FOR UPDATE SKIP LOCKED`, `NOTIFY` entregue só no `COMMIT`, `pg_try_advisory_xact_lock` e a cascata de `ON DELETE` — são confirmados pelos primeiros testes que os exercitam: `TestEnqueueSameUniqueKeyDebounces` e `TestTwoQueuesNeverRunTheSameJob` (Task 3), `TestNotifyWakesWorkerBeforePoll` (Task 4), `TestEveryRunsOncePerIntervalAcrossWorkers` (Task 5) e `TestRunsAndArtifactsGoAwayWithTheVersion` (Task 6).

## Mapa de arquivos

```
server/internal/testutil/exttool/exttool.go  exttool_test.go                  Task 1
server/internal/testutil/filestest/filestest.go  filestest_test.go            Task 1
server/internal/toolrun/toolrun.go  toolrun_test.go                           Task 2
server/internal/testutil/samples/samples.go  media.go  samples_test.go        Task 2
server/internal/store/migrations/00020_jobs.sql                               Task 3
server/internal/store/queries/jobs.sql                                        Task 3 (cresce na Task 5)
server/internal/jobs/jobs.go  queue.go  run.go                                Task 3
server/internal/jobs/helpers_test.go  queue_test.go  run_test.go              Task 3
server/internal/jobs/listen.go  recover.go  (+ _test.go)                      Task 4
server/internal/jobs/every.go  stats.go  metrics.go   (+ _test.go)            Task 5
server/internal/store/migrations/00021_pipeline.sql                           Task 6
server/internal/store/queries/pipeline.sql                                    Task 6
server/internal/pipeline/stages.go  runs.go  artifacts.go  hook.go  (+ _test.go, helpers_test.go)  Task 6
server/internal/pipeline/detect.go  exif.go  ffprobe.go  pdfinfo.go  inspect.go  (+ _test.go)     Task 7 (`detect.go` e `detect_test.go` mudam na Task 13)
server/internal/thumbs/store.go  make.go   (+ _test.go)                       Task 8
server/internal/pipeline/prober.go  prober_test.go                            Task 9
api/openapi.yaml                                                              Tasks 10 e 11
server/internal/files/view.go                                                 Task 10 (modificado)
server/internal/pipeline/lookup.go  lookup_test.go                            Task 10
server/internal/httpapi/pipeline.go  pipeline_test.go                         Task 10
server/internal/httpapi/files.go                                              Task 10 (modificado: toFile)
server/internal/httpapi/thumbnail.go  thumbnail_test.go                       Task 11
server/internal/httpapi/queue.go  queue_test.go                               Task 11
server/internal/httpapi/server.go  api.go                                     Task 11 (modificados)
server/internal/store/migrations/00022_imports.sql                            Task 12
server/internal/store/queries/imports.sql                                     Task 12
server/internal/importer/importer.go  walk.go  (+ _test.go)                   Task 12 (`walk.go` muda na Task 13)
server/internal/importer/survey.go  survey_test.go                            Task 13
server/internal/config/config.go  config_test.go                              Task 13 (modificados)
server/internal/httpapi/worker_listener.go  worker_listener_test.go           Task 13
server/internal/cli/background.go  worker.go  admin_import.go  (+ _test.go)   Task 13
server/internal/cli/cli.go  serve.go  admin.go  healthcheck.go  wire.go       Task 13 (modificados)
server/Dockerfile  infra/compose/docker-compose.yml  infra/compose/.env.example   Task 14
infra/compose/import/.gitkeep  .gitignore  .github/workflows/server.yml       Task 14
infra/scripts/smoke.sh  README.md  CONTRIBUTING.md                            Task 14
server/go.mod  go.sum                                                         Task 7 (crescem)
server/internal/store/db/  server/internal/httpapi/gen/api.gen.go   (gerados; mudam nas Tasks 3, 6, 9, 10, 11 e 12)
```

Convenções dos blocos abaixo:

- Nos testes os `import` são omitidos. Tudo é biblioteca padrão (`testing`), sem framework de asserção.
- `uuid.UUID` é `github.com/google/uuid`; `pgx.Tx` é `github.com/jackc/pgx/v5`; `db` é `github.com/syvoray/sfm/server/internal/store/db`; `gen` é `github.com/syvoray/sfm/server/internal/httpapi/gen`.
- Depois de mexer em `api/openapi.yaml`, numa migração ou numa consulta, rode `make server-generate` e inclua o código gerado no mesmo commit.
- Fragmentos YAML trazem a indentação com que entram no arquivo: caminhos com dois espaços, sob `paths:`; schemas com quatro, sob `components.schemas:`.
- `waitFor(t, what, cond)` (definido na Task 3, em cada pacote de teste que precisa dele) consulta `cond` a cada 20 ms e falha com `timed out waiting for <what>` depois de 15 s.

---

### Task 1: Verificação inicial, `exttool` e o mundo de teste `filestest`

**Files:**
- Create: `server/internal/testutil/exttool/exttool.go`, `server/internal/testutil/filestest/filestest.go`
- Test: `server/internal/testutil/exttool/exttool_test.go`, `server/internal/testutil/filestest/filestest_test.go`

**Interfaces:**
- Consumes: `pgtest.NewDatabase`, `store.Migrate`, `store.Open`, `(*store.Store).Close` (P01). Do P02A (contrato §4.3–§4.5 e os construtores do plano dele): `secrets.New`; `auth.NewTokens`, `auth.NewService`, `(*auth.Service).OnUserCreated`, `(*auth.Service).CreateUser`, `auth.NewUser`, `auth.RoleUser`, `auth.NewContentSigner`; `blob.NewFS`; `files.NewService`, `(*files.Service).CreatePersonalSpaceTx`, `PersonalSpace`, `SpaceRoot`, `EnsureFolder`, `PutFile`, `CurrentVersion` e `OnVersionCreated`; `files.PutFileParams`, `files.Node`, `files.Version`, `files.KindFolder`; `blob.Store`.
- Produces:
  ```go
  package exttool

  // Require skips the test when any of the named programs is missing from PATH, or fails it
  // when SFM_TEST_REQUIRE_TOOLS=1.
  func Require(t testing.TB, programs ...string)
  ```
  Mensagens exatas, com os ausentes na ordem pedida e separados por `, `: ao pular, `missing external programs: <a>, <b> (install them, or set SFM_TEST_REQUIRE_TOOLS=1 to make this a failure)`; ao falhar, `missing external programs: <a>, <b> (required because SFM_TEST_REQUIRE_TOOLS=1)`.
  ```go
  package filestest

  // SecretKeyBase64 is the SFM_SECRET_KEY of every World: 32 bytes of 0x07.
  const SecretKeyBase64 = "BwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwc="

  // World is a migrated database with the P02 part A services over it, a temporary data directory
  // laid out the way `sfm serve` lays out SFM_DATA_DIR, and one user who owns a personal space.
  type World struct {
  	DSN     string
  	DataDir string
  	Store   *store.Store
  	Files   *files.Service
  	Blobs   blob.Store // a *blob.FS at <DataDir>/blobs, where sfm serve keeps them
  	Signer  *auth.ContentSigner
  	UserID  uuid.UUID
  	Email   string // "user-<n>@example.test"
  	SpaceID uuid.UUID
  	Root    files.Node
  }

  func New(t testing.TB) *World

  // AddUser creates another user with a personal space.
  func (w *World) AddUser(t testing.TB) (userID uuid.UUID, email string)

  // PutFile stores content in the blob store and puts it under parentID as w.UserID with
  // OnConflict "version". ctx is the one the OnVersionCreated hooks receive.
  func (w *World) PutFile(t testing.TB, ctx context.Context, parentID uuid.UUID, name string, content []byte) (files.Node, files.Version)
  ```

- [ ] **Step 1: Criar o branch e rodar as verificações iniciais**

```bash
git switch main
git switch -c p02b-worker-probe
```

Rode os comandos de "A verificar no início", na ordem (o item 17 já está resolvido e não tem comando), e anote o resultado de cada um (com os nomes reais do P02A) num arquivo temporário fora do repositório; ele vira o corpo do commit do Step 7.
Expected: `git branch --show-current` imprime `p02b-worker-probe`; cada comando dá o esperado da tabela ou uma divergência anotada com a ação que a tabela manda.

- [ ] **Step 2: Write the failing tests**

`server/internal/testutil/exttool/exttool_test.go` (mesmo pacote, para usar o `fakeTB`):

```go
package exttool

// fakeTB records Skipf and Fatalf instead of stopping the goroutine. The embedded nil TB only
// satisfies the interface; Require must not call anything else.
type fakeTB struct {
	testing.TB
	skipped, failed bool
	msg             string
}

func (f *fakeTB) Helper() {}
func (f *fakeTB) Skipf(format string, args ...any) {
	f.skipped, f.msg = true, fmt.Sprintf(format, args...)
}
func (f *fakeTB) Fatalf(format string, args ...any) {
	f.failed, f.msg = true, fmt.Sprintf(format, args...)
}

// pathWith returns a PATH holding only executables with the given names.
func pathWith(t *testing.T, names ...string) string {
	dir := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRequirePassesWhenEveryProgramExists(t *testing.T) {
	t.Setenv("PATH", pathWith(t, "ffmpeg", "ffprobe"))
	t.Setenv("SFM_TEST_REQUIRE_TOOLS", "")
	f := &fakeTB{}
	Require(f, "ffmpeg", "ffprobe")
	if f.skipped || f.failed {
		t.Errorf("skipped=%v failed=%v msg=%q", f.skipped, f.failed, f.msg)
	}
}

func TestRequireSkipsNamingTheMissingPrograms(t *testing.T) {
	t.Setenv("PATH", pathWith(t, "ffmpeg"))
	t.Setenv("SFM_TEST_REQUIRE_TOOLS", "")
	f := &fakeTB{}
	Require(f, "ffmpeg", "pdfinfo", "pdftoppm")
	if !f.skipped || f.failed {
		t.Fatalf("skipped=%v failed=%v", f.skipped, f.failed)
	}
	want := "missing external programs: pdfinfo, pdftoppm (install them, or set SFM_TEST_REQUIRE_TOOLS=1 to make this a failure)"
	if f.msg != want {
		t.Errorf("msg = %q\nwant  %q", f.msg, want)
	}
}

func TestRequireFailsWhenToolsAreRequired(t *testing.T) {
	t.Setenv("PATH", pathWith(t))
	t.Setenv("SFM_TEST_REQUIRE_TOOLS", "1")
	f := &fakeTB{}
	Require(f, "ffprobe")
	if !f.failed || f.skipped {
		t.Fatalf("skipped=%v failed=%v", f.skipped, f.failed)
	}
	if want := "missing external programs: ffprobe (required because SFM_TEST_REQUIRE_TOOLS=1)"; f.msg != want {
		t.Errorf("msg = %q", f.msg)
	}
}
```

`server/internal/testutil/filestest/filestest_test.go`:

```go
package filestest_test

func TestWorldHasUsersWithPersonalSpaces(t *testing.T) {
	w := filestest.New(t)
	space, err := w.Files.PersonalSpace(context.Background(), w.UserID)
	if err != nil || space != w.SpaceID {
		t.Fatalf("PersonalSpace = %v, %v; want %v", space, err, w.SpaceID)
	}
	if w.Root.SpaceID != w.SpaceID || w.Root.ParentID != nil || w.Root.Kind != files.KindFolder {
		t.Errorf("root = %+v", w.Root)
	}
	if !strings.HasPrefix(w.Email, "user-") || !strings.HasSuffix(w.Email, "@example.test") {
		t.Errorf("email = %q", w.Email)
	}
	other, email := w.AddUser(t)
	if other == w.UserID || email == w.Email {
		t.Errorf("AddUser returned the first user again: %v %q", other, email)
	}
	if s, err := w.Files.PersonalSpace(context.Background(), other); err != nil || s == w.SpaceID {
		t.Errorf("second user's space = %v, %v", s, err)
	}
}

func TestSecretKeyIs32Bytes(t *testing.T) {
	key, err := base64.StdEncoding.DecodeString(filestest.SecretKeyBase64)
	if err != nil || !bytes.Equal(key, bytes.Repeat([]byte{7}, 32)) {
		t.Errorf("key = %x, %v", key, err)
	}
}

func TestPutFileVersionsTheSameName(t *testing.T) {
	w := filestest.New(t)
	ctx := context.Background()
	n, v1 := w.PutFile(t, ctx, w.Root.ID, "a.txt", []byte("one"))
	n2, v2 := w.PutFile(t, ctx, w.Root.ID, "a.txt", []byte("two"))
	if n2.ID != n.ID || v1.NodeID != n.ID || v2.VersionNo != v1.VersionNo+1 {
		t.Fatalf("v1 = %+v, v2 = %+v", v1, v2)
	}
	cur, err := w.Files.CurrentVersion(ctx, n.ID)
	if err != nil || cur.ID != v2.ID {
		t.Fatalf("current = %+v, %v; want %s", cur, err, v2.ID)
	}
	r, err := w.Blobs.Open(ctx, v2.BlobSHA256)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if b, _ := io.ReadAll(r); string(b) != "two" {
		t.Errorf("content = %q", b)
	}
}

func TestEnsureFolderIsIdempotent(t *testing.T) {
	w := filestest.New(t)
	ctx := context.Background()
	a, err := w.Files.EnsureFolder(ctx, w.Root.ID, "Photos", w.UserID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := w.Files.EnsureFolder(ctx, w.Root.ID, "Photos", w.UserID)
	if err != nil || b.ID != a.ID || a.Kind != files.KindFolder {
		t.Errorf("a = %+v, b = %+v, err = %v", a, b, err)
	}
}

type ctxKey struct{}

// The pipeline relies on OnVersionCreated running inside PutFile's transaction and receiving
// PutFile's context: job priorities travel in it.
func TestOnVersionCreatedRunsInTheCallersTransactionAndContext(t *testing.T) {
	w := filestest.New(t)
	var seen []string
	w.Files.OnVersionCreated(func(ctx context.Context, tx pgx.Tx, n files.Node, v files.Version) error {
		var visible bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM file_versions WHERE id = $1)", v.ID).Scan(&visible)
		if err != nil {
			return err
		}
		label, _ := ctx.Value(ctxKey{}).(string)
		seen = append(seen, fmt.Sprintf("%s visible=%v", label, visible))
		return nil
	})
	w.PutFile(t, context.WithValue(context.Background(), ctxKey{}, "caller"), w.Root.ID, "b.txt", []byte("x"))
	if len(seen) != 1 || seen[0] != "caller visible=true" {
		t.Errorf("hook saw %v", seen)
	}
}

func TestFailingHookRollsBackThePut(t *testing.T) {
	w := filestest.New(t)
	ctx := context.Background()
	fail := true
	w.Files.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		if fail {
			return errors.New("hook says no")
		}
		return nil
	})
	sha, size, err := w.Blobs.Put(ctx, strings.NewReader("y"))
	if err != nil {
		t.Fatal(err)
	}
	p := files.PutFileParams{ParentID: w.Root.ID, Name: "c.txt", BlobSHA256: sha, Size: size,
		CreatedBy: w.UserID, OnConflict: "fail"}
	if _, _, err := w.Files.PutFile(ctx, p); err == nil {
		t.Fatal("PutFile succeeded although the hook failed")
	}
	fail = false
	// With OnConflict "fail" this only works if the first attempt left nothing behind.
	if _, _, err := w.Files.PutFile(ctx, p); err != nil {
		t.Fatalf("second PutFile: %v", err)
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `cd server && go test ./internal/testutil/exttool/ ./internal/testutil/filestest/`
Expected: FAIL de compilação (`Require`, `filestest.New` e os demais não existem).

- [ ] **Step 4: Implement `exttool`**

Conforme a interface: `exec.LookPath` para cada programa; com algum ausente, `t.Helper()` e `t.Fatalf` quando `os.Getenv("SFM_TEST_REQUIRE_TOOLS") == "1"`, senão `t.Skipf`, com as mensagens exatas; `return` logo depois (o `fakeTB` não para a goroutine).

- [ ] **Step 5: Implement `filestest`**

Só cola, montada como a raiz de composição do P02A (`newApp`, em `cli/wire.go`) monta os mesmos serviços, com os nomes que o Step 1 confirmou:

- `New`: `pgtest.NewDatabase(t)`, `store.Migrate`, `store.Open(ctx, dsn, 10*time.Second)` com `t.Cleanup(st.Close)`; `DataDir` é `t.TempDir()`; `keyring, _ := secrets.New(<SecretKeyBase64 decodificada>)`; `blobs, _ := blob.NewFS(filepath.Join(DataDir, "blobs"))` (o mesmo subdiretório do `serve`, para que um `sfm worker` apontado para esse `SFM_DATA_DIR` ache os blobs); `signer := auth.NewContentSigner(keyring, 6*time.Hour)`; `fs := files.NewService(st, blobs, signer)`; `accounts := auth.NewService(st, auth.NewTokens(keyring, 15*time.Minute), 24*time.Hour)` com `accounts.OnUserCreated(fs.CreatePersonalSpaceTx)`; o usuário por `AddUser`; `SpaceID` de `PersonalSpace` e `Root` de `SpaceRoot`.
- `AddUser`: `accounts.CreateUser(ctx, auth.NewUser{Email: "user-<n>@example.test", Name: "User <n>", Password: "filestest-password", Role: auth.RoleUser})`, com `n` de um contador atômico do processo; o espaço pessoal nasce no gancho `OnUserCreated`.
- `PutFile`: `w.Blobs.Put(ctx, bytes.NewReader(content))` e `w.Files.PutFile(ctx, files.PutFileParams{ParentID: parentID, Name: name, BlobSHA256: sha, Size: size, CreatedBy: w.UserID, OnConflict: "version"})` (o `PutFile` do P02A chama `ClaimBlob` sozinho); qualquer erro vira `t.Fatalf`.

- [ ] **Step 6: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/testutil/...`
Expected: `ok` nos dois pacotes. Se `TestOnVersionCreatedRunsInTheCallersTransactionAndContext` ou `TestFailingHookRollsBackThePut` falharem, o P02A não cumpre o contrato §4.5 nem o próprio plano ("os ganchos de `OnVersionCreated`… erro de um gancho desfaz tudo", passo 6 do `PutFileTx`): corrija no `files` do P02A (passar `ctx` e `tx` ao gancho dentro da transação) e registre a correção na mensagem do commit.

- [ ] **Step 7: Commit**

```bash
git add -A
git commit -s -m "test: add external tool guard and a files world for worker tests" \
  -m "Start-up checks: <one line per item of the table, with the real P02 part A names>"
```

---

### Task 2: Programas externos limitados (`toolrun`) e geradores de amostras

**Files:**
- Create: `server/internal/toolrun/toolrun.go`, `server/internal/testutil/samples/samples.go`, `server/internal/testutil/samples/media.go`
- Test: `server/internal/toolrun/toolrun_test.go`, `server/internal/testutil/samples/samples_test.go`

**Interfaces:**
- Consumes: `exttool.Require` (Task 1).
- Produces:
  ```go
  package toolrun

  // Options bound one run of an external program (spec §16).
  type Options struct {
  	Timeout   time.Duration // default 30s
  	MaxOutput int64         // bytes of stdout kept; default 4 MiB; more is an error
  	MemoryMB  int           // address-space limit through prlimit(1) when it exists; default 2048; negative disables
  	Dir       string        // working directory; default os.TempDir()
  }

  var (
  	ErrNotInstalled   = errors.New("toolrun: program not installed")
  	ErrOutputTooLarge = errors.New("toolrun: output too large")
  )

  // ExitError reports a program that failed or ran out of time. Stderr keeps the last 2 KiB.
  type ExitError struct {
  	Program  string
  	Code     int // -1 when killed
  	TimedOut bool
  	Stderr   string
  }

  func (e *ExitError) Error() string // "toolrun: <program> timed out" or "toolrun: <program> exited with code <n>: <stderr>"

  func Available(program string) bool
  func MemoryLimitSupported() bool

  // Run executes program with args, never through a shell, with an empty stdin, the environment
  // reduced to PATH, HOME, TMPDIR, LANG=C.UTF-8 and LC_ALL=C.UTF-8, and its own process group,
  // which is killed as a whole on timeout or cancellation. It returns stdout. A cancelled ctx
  // gives ctx.Err().
  func Run(ctx context.Context, program string, args []string, opts Options) ([]byte, error)
  ```
  ```go
  package samples

  // Quadrant colours of the test picture: top-left red, top-right green, bottom-left blue, bottom-right white.
  var Red, Green, Blue, White color.RGBA

  func Quadrants(w, h int) *image.RGBA
  func PNG(w, h int) []byte
  // TransparentPNG is fully transparent except for an opaque red top-left quadrant.
  func TransparentPNG(w, h int) []byte
  func JPEG(w, h int) []byte // quality 95

  // EXIF is what JPEGWithEXIF writes into an APP1 segment right after SOI. Zero fields are left out.
  type EXIF struct {
  	Orientation        int    // 1..8
  	Make, Model        string
  	DateTimeOriginal   string // "2024:05:06 07:08:09"
  	OffsetTimeOriginal string // "-03:00"
  	HasGPS             bool
  	Latitude           float64 // negative is south
  	Longitude          float64 // negative is west
  }

  func JPEGWithEXIF(w, h int, e EXIF) []byte

  // PDF is a minimal, valid PDF 1.4 with pages US Letter pages showing "Page N of M", and the
  // Title, Author and CreationDate D:20240506070809Z in the information dictionary.
  func PDF(pages int, title, author string) []byte

  // Corners decodes a PNG or JPEG and names the colour at the centre of each quadrant (TL, TR, BL,
  // BR) as "red", "green", "blue", "white", "black", "transparent" or "rgb(r,g,b)".
  func Corners(t testing.TB, img []byte) (w, h int, colours [4]string)

  type VideoOptions struct {
  	Seconds       int    // default 2
  	Width, Height int    // even; default 160x90
  	Audio         bool   // add a 440 Hz tone
  	Rotation      int    // display rotation, degrees counter-clockwise (ffmpeg -display_rotation)
  	CreationTime  string // RFC 3339, written to the creation_time tag
  	Location      string // ISO 6709, written to the location tag
  }

  // Video renders the quadrant picture as an MPEG-4 Part 2 clip (AAC audio) with ffmpeg into
  // dir/name and returns the path. Callers call exttool.Require(t, "ffmpeg") first.
  func Video(t testing.TB, dir, name string, o VideoOptions) string

  // Audio renders a 440 Hz tone of the given length into dir/name; the codec follows the
  // extension: .wav pcm_s16le, .flac flac, .m4a aac, .mkv flac.
  func Audio(t testing.TB, dir, name string, seconds int) string
  ```

- [ ] **Step 1: Write the failing tests**

`server/internal/toolrun/toolrun_test.go`:

```go
package toolrun_test

func sh(script string) []string { return []string{"-c", script} }

func TestRunReturnsStdout(t *testing.T) {
	out, err := toolrun.Run(context.Background(), "sh", sh("printf hello; printf noise >&2"), toolrun.Options{})
	if err != nil || string(out) != "hello" {
		t.Fatalf("out = %q, err = %v", out, err)
	}
}

func TestAvailable(t *testing.T) {
	if !toolrun.Available("sh") || toolrun.Available("sfm-no-such-program") {
		t.Error("Available disagrees with PATH")
	}
}

func TestRunMissingProgram(t *testing.T) {
	_, err := toolrun.Run(context.Background(), "sfm-no-such-program", nil, toolrun.Options{})
	if !errors.Is(err, toolrun.ErrNotInstalled) {
		t.Fatalf("err = %v, want ErrNotInstalled", err)
	}
}

func TestRunNonZeroExitCarriesStderr(t *testing.T) {
	_, err := toolrun.Run(context.Background(), "sh", sh("echo boom >&2; exit 3"), toolrun.Options{})
	var ee *toolrun.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("err = %v, want *ExitError", err)
	}
	if ee.Code != 3 || ee.TimedOut || !strings.Contains(ee.Stderr, "boom") || ee.Program != "sh" {
		t.Errorf("ExitError = %+v", ee)
	}
}

func TestRunKillsWholeProcessGroupOnTimeout(t *testing.T) {
	start := time.Now()
	_, err := toolrun.Run(context.Background(), "sh", sh("sleep 30 & sleep 30"), toolrun.Options{Timeout: 300 * time.Millisecond})
	var ee *toolrun.ExitError
	if !errors.As(err, &ee) || !ee.TimedOut {
		t.Fatalf("err = %v, want a timed-out *ExitError", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("returned after %v: the background child kept the pipe open, so the group was not killed", elapsed)
	}
}

func TestRunCapsOutput(t *testing.T) {
	start := time.Now()
	_, err := toolrun.Run(context.Background(), "sh", sh("while :; do echo aaaaaaaaaaaaaaaa; done"),
		toolrun.Options{MaxOutput: 1024, Timeout: 20 * time.Second})
	if !errors.Is(err, toolrun.ErrOutputTooLarge) {
		t.Fatalf("err = %v, want ErrOutputTooLarge", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %v to stop a program that floods stdout", time.Since(start))
	}
}

func TestRunDoesNotLeakEnvironment(t *testing.T) {
	t.Setenv("SFM_SECRET_KEY", "hunter2-master-key")
	t.Setenv("SFM_DATABASE_URL", "postgres://sfm:hunter2@db/sfm")
	out, err := toolrun.Run(context.Background(), "env", nil, toolrun.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(out); strings.Contains(s, "SFM_") || strings.Contains(s, "hunter2") {
		t.Errorf("child environment leaks server configuration:\n%s", s)
	}
	if !strings.Contains(string(out), "PATH=") || !strings.Contains(string(out), "LC_ALL=C.UTF-8") {
		t.Errorf("child environment lacks PATH or LC_ALL:\n%s", out)
	}
}

func TestRunStdinIsEmpty(t *testing.T) {
	out, err := toolrun.Run(context.Background(), "cat", nil, toolrun.Options{Timeout: 5 * time.Second})
	if err != nil || len(out) != 0 {
		t.Fatalf("out = %q, err = %v", out, err)
	}
}

func TestRunStopsWhenCallerCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := toolrun.Run(ctx, "sleep", []string{"30"}, toolrun.Options{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestRunEnforcesMemoryLimit(t *testing.T) {
	if !toolrun.MemoryLimitSupported() {
		t.Skip("prlimit(1) is not available on this system")
	}
	script := `x=$(head -c 200000000 /dev/zero | tr '\0' a); echo ${#x}`
	out, err := toolrun.Run(context.Background(), "sh", sh(script), toolrun.Options{MemoryMB: 1024})
	if err != nil || strings.TrimSpace(string(out)) != "200000000" {
		t.Fatalf("with room: out = %q, err = %v", out, err)
	}
	_, err = toolrun.Run(context.Background(), "sh", sh(script), toolrun.Options{MemoryMB: 64})
	var ee *toolrun.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("err = %v, want the program to fail under a 64 MiB limit", err)
	}
}
```

`server/internal/testutil/samples/samples_test.go`:

```go
package samples_test

func TestQuadrantPicturesDecode(t *testing.T) {
	quad := [4]string{"red", "green", "blue", "white"}
	for name, b := range map[string][]byte{
		"png":  samples.PNG(120, 80),
		"jpeg": samples.JPEG(120, 80),
		"exif": samples.JPEGWithEXIF(120, 80, samples.EXIF{Orientation: 6, Make: "Acme", HasGPS: true, Latitude: -23.5, Longitude: -46.6}),
	} {
		if w, h, c := samples.Corners(t, b); w != 120 || h != 80 || c != quad {
			t.Errorf("%s: %dx%d %v", name, w, h, c)
		}
	}
	w, h, c := samples.Corners(t, samples.TransparentPNG(120, 80))
	if w != 120 || h != 80 || c != [4]string{"red", "transparent", "transparent", "transparent"} {
		t.Errorf("transparent: %dx%d %v", w, h, c)
	}
}

func TestEXIFSegmentFollowsSOI(t *testing.T) {
	b := samples.JPEGWithEXIF(8, 8, samples.EXIF{Orientation: 3})
	if !bytes.Equal(b[:4], []byte{0xFF, 0xD8, 0xFF, 0xE1}) || string(b[6:12]) != "Exif\x00\x00" {
		t.Errorf("head = % x", b[:12])
	}
}

func TestPDFXrefPointsAtObjects(t *testing.T) {
	b := samples.PDF(3, "Sample title", "Sample author")
	if !bytes.HasPrefix(b, []byte("%PDF-1.4\n")) || !bytes.HasSuffix(b, []byte("%%EOF\n")) {
		t.Fatalf("not a PDF")
	}
	for _, want := range []string{"/Count 3", "(Page 3 of 3)", "/Title (Sample title)", "/Author (Sample author)"} {
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("missing %q", want)
		}
	}
	xref := bytes.Index(b, []byte("xref\n"))
	lines := strings.Split(string(b[xref:]), "\n")
	for i, line := range lines[3:] { // after "xref", "0 <n>" and the free entry
		if !strings.HasSuffix(line, " n ") {
			break
		}
		off, _ := strconv.Atoi(line[:10])
		if want := fmt.Sprintf("%d 0 obj", i+1); !bytes.HasPrefix(b[off:], []byte(want)) {
			t.Errorf("xref entry %d points at %q", i+1, b[off:off+10])
		}
	}
}

func TestVideoAndAudio(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	v := samples.Video(t, dir, "clip.mp4", samples.VideoOptions{Seconds: 2, Width: 160, Height: 90, Audio: true, Rotation: 90})
	out, err := toolrun.Run(context.Background(), "ffprobe",
		[]string{"-v", "error", "-print_format", "json", "-show_format", "-show_streams", v}, toolrun.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"codec_name": "mpeg4"`, `"codec_name": "aac"`, `"width": 160`, `"rotation": 90`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("ffprobe output lacks %s:\n%s", want, out)
		}
	}
	a := samples.Audio(t, dir, "tone.wav", 1)
	if fi, err := os.Stat(a); err != nil || fi.Size() < 40000 {
		t.Errorf("tone.wav: %v, %v", fi, err)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/toolrun/ ./internal/testutil/samples/`
Expected: FAIL de compilação (pacotes inexistentes).

- [ ] **Step 3: Implement `toolrun`**

Conforme a interface. Pontos que a assinatura não fixa: `exec.CommandContext` sobre um contexto com `Timeout`; `cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}` e `cmd.Cancel` matando o grupo (`syscall.Kill(-pid, SIGKILL)`); `cmd.WaitDelay = 5 * time.Second`; com `MemoryMB > 0` e `prlimit` no `PATH`, o comando vira `prlimit --as=<MemoryMB·2²⁰> -- <programa> <args>`; o `stdout` vai para um buffer que, ao passar de `MaxOutput`, cancela a execução e faz `Run` devolver `ErrOutputTooLarge`; o `stderr` vai para um buffer circular de 2 KiB. A ordem de classificação do resultado é: saída grande demais; `ctx` do chamador cancelado (`ctx.Err()`); tempo esgotado (`ExitError{TimedOut: true, Code: -1}`); saída diferente de zero (`ExitError` com o código).

- [ ] **Step 4: Implement `samples`**

`samples.go`: as imagens e o PDF. O PDF é o algoritmo que a assinatura não determina; escreva-o assim:

```go
func PDF(pages int, title, author string) []byte {
	var objs []string
	kids := make([]string, pages)
	for i := range kids {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	objs = append(objs,
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pages),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	)
	for i := 0; i < pages; i++ {
		content := fmt.Sprintf("BT /F1 24 Tf 72 700 Td (Page %d of %d) Tj ET", i+1, pages)
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+2*i),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		)
	}
	info := len(objs) + 1
	objs = append(objs, fmt.Sprintf("<< /Title (%s) /Author (%s) /CreationDate (D:20240506070809Z) >>", title, author))
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, info, xref)
	return b.Bytes()
}
```

O EXIF é um TIFF little-endian (`II*\0`, IFD0 no deslocamento 8) com `Make` (0x010F), `Model` (0x0110), `Orientation` (0x0112, SHORT) e os ponteiros `ExifIFD` (0x8769) e `GPSInfo` (0x8825); no ExifIFD, `DateTimeOriginal` (0x9003) e `OffsetTimeOriginal` (0x9011); no GPS, `LatitudeRef` (1), `Latitude` (2), `LongitudeRef` (3) e `Longitude` (4), estas como três RATIONAL (graus, minutos, segundos×100/100). Valores maiores que 4 bytes vão depois da tabela de cada IFD, em deslocamento par. O segmento é `FF E1`, tamanho big-endian (2 + 6 + TIFF), `Exif\0\0` e o TIFF, inserido logo depois do `FF D8` do JPEG de `JPEG(w, h)`.

`Corners` amostra os pontos (¼, ¼), (¾, ¼), (¼, ¾) e (¾, ¾) da imagem e classifica cada um, com os canais em 8 bits: alfa < 30 → `transparent`; canais > 180 são "altos" e < 80 "baixos"; R alto com G e B baixos → `red` (e assim `green`, `blue`); os três altos → `white`; os três baixos → `black`; senão `rgb(r,g,b)`.

`media.go`: `Video` grava `Quadrants(w, h)` como PNG em `dir` e roda, por `toolrun.Run` com 60 s, `ffmpeg -nostdin -hide_banner -loglevel error -y -loop 1 -framerate 10 -i <png> [-f lavfi -i sine=frequency=440:duration=<s>] -t <s> -c:v mpeg4 -q:v 3 -pix_fmt yuv420p [-c:a aac -shortest] <metadados> <saída>`; com `Rotation`, a codificação vai para um arquivo intermediário e um segundo passo grava a saída com `ffmpeg -nostdin -hide_banner -loglevel error -y -display_rotation <r> -i <intermediário> -c copy <metadados> <saída>`. Os `<metadados>` (`-metadata creation_time=<...>`, `-metadata location=<...>`) vão sempre no **último** passo: a cópia com `-display_rotation` descarta o `creation_time` do intermediário (ver "Fatos verificados"). `Audio` roda `ffmpeg -nostdin -hide_banner -loglevel error -y -f lavfi -i sine=frequency=440:duration=<s> -c:a <codec> <saída>`. Qualquer erro vira `t.Fatalf` com o `stderr` do `ExitError`.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/toolrun/ ./internal/testutil/samples/`
Expected: `ok` nos dois pacotes. No macOS, `TestRunEnforcesMemoryLimit` aparece como `SKIP`; no Linux ele roda.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(server): run external programs with time, output and memory limits"
```

---

### Task 3: Fila — tabela, enfileirar e executar

**Files:**
- Create: `server/internal/store/migrations/00020_jobs.sql`, `server/internal/store/queries/jobs.sql`
- Create: `server/internal/jobs/jobs.go` (tipos, prioridades, `Park`, `RetryAfter`), `server/internal/jobs/queue.go` (`New`, `Register`, `OnFailed`, `Enqueue`, `EnqueueTx`, `Release`), `server/internal/jobs/run.go` (`Run`, despacho e desfecho)
- Create (gerado): `server/internal/store/db/jobs.sql.go`
- Test: `server/internal/jobs/helpers_test.go`, `server/internal/jobs/queue_test.go`, `server/internal/jobs/run_test.go`

**Interfaces:**
- Consumes: `store.Store` com `Queries()` e `InTx` (P01/P02A), `pgtest.NewDatabase`.
- Produces — o contrato §4.8, com estas adições do dono (marcadas):
  ```go
  package jobs

  const (
  	PriorityInteractive = 100 // a user is waiting
  	PriorityNormal      = 50  // fresh uploads
  	PriorityBackfill    = 10  // import, mass re-analysis, reindex
  )

  type Job struct {
  	ID      uuid.UUID
  	Kind    string
  	Payload json.RawMessage
  	Attempt int // 1 on the first run
  	NodeID  *uuid.UUID
  }

  type Handler func(ctx context.Context, job Job) error

  func Park(reason string) error
  func RetryAfter(d time.Duration, cause error) error

  type KindOptions struct {
  	Concurrency int           // parallel jobs of this kind per process; default 1
  	Timeout     time.Duration // per attempt; default 5m
  	MaxAttempts int           // default 5
  }

  type EnqueueParams struct {
  	Kind      string
  	Payload   any       // JSON-encoded; nil is {}
  	Priority  int       // one of the Priority constants; 0 means PriorityNormal
  	RunAt     time.Time // zero means now
  	UniqueKey string    // at most one queued or parked job per (Kind, UniqueKey); enqueueing again moves RunAt and keeps the higher priority
  	NodeID    *uuid.UUID
  }

  // Options tune a Queue. Zero values take the defaults. (addition)
  type Options struct {
  	WorkerID      string        // default "<hostname>-<pid>-<8 random hex>"
  	PollInterval  time.Duration // fallback when no notification arrives; default 5s
  	Heartbeat     time.Duration // default 10s (Task 4)
  	StaleAfter    time.Duration // running job without heartbeat for this long is reclaimed; default 1m (Task 4)
  	BackoffBase   time.Duration // delay after the first failed attempt, doubled per attempt; default 10s
  	BackoffMax    time.Duration // default 1h
  	ShutdownGrace time.Duration // how long Run waits for handlers once ctx is done; default 15s
  	KeepDone      time.Duration // finished jobs are deleted after this; default 24h (Task 5)
  	KeepFailed    time.Duration // default 168h (Task 5)
  	Logger        *slog.Logger  // default slog.Default()
  }

  type Queue struct{ /* ... */ }

  // New does not touch the database; databaseURL is used by Run for its LISTEN connection. (addition)
  func New(st *store.Store, databaseURL string, opts Options) *Queue
  func (q *Queue) Register(kind string, h Handler, opts KindOptions)
  // OnFailed registers fn, called once when a job of kind is marked failed. (addition)
  func (q *Queue) OnFailed(kind string, fn func(ctx context.Context, job Job, err error))
  func (q *Queue) Enqueue(ctx context.Context, p EnqueueParams) (uuid.UUID, error)
  func (q *Queue) EnqueueTx(ctx context.Context, tx pgx.Tx, p EnqueueParams) (uuid.UUID, error)
  func (q *Queue) Release(ctx context.Context, reason string) (released int, err error)
  func (q *Queue) Run(ctx context.Context) error // blocks until ctx is done; nil on a clean stop

  // WithPriority sets the priority that follow-up jobs enqueued with ctx should use; Run puts the
  // running job's priority in every handler's ctx. PriorityFrom reads it. (additions)
  func WithPriority(ctx context.Context, priority int) context.Context
  func PriorityFrom(ctx context.Context, fallback int) int
  ```
  Desfecho de cada tentativa (o que `run.go` faz com o retorno do handler):

  | Retorno do handler | Condição | Transição |
  |---|---|---|
  | qualquer erro | o `ctx` de `Run` acabou (desligamento) | `RequeueJob` com `attempt_delta -1`, sem espera, `last_error` `interrupted by shutdown` |
  | `nil` | — | `FinishJob` → `done` |
  | `Park(reason)` | — | `ParkJob` → `parked`, a tentativa é devolvida |
  | qualquer outro erro, inclusive tempo esgotado e pânico | `Attempt >= MaxAttempts` | `FailJob` → `failed`, depois os `OnFailed` do tipo |
  | `RetryAfter(d, cause)` | `Attempt < MaxAttempts` | `RequeueJob` com espera `d`, `last_error` = `cause` |
  | outro erro | `Attempt < MaxAttempts` | `RequeueJob` com espera `min(BackoffBase·2^(Attempt−1), BackoffMax)` |

  Um job reivindicado com `Attempt > MaxAttempts` (os workers que o rodavam morreram `MaxAttempts` vezes; Task 4) vai direto para `FailJob` com `abandoned after <Attempt−1> attempts: the worker running it was lost`, e os `OnFailed`, sem chamar o handler. `last_error` guarda no máximo 2000 bytes. `Enqueue` e `Release` emitem `NOTIFY sfm_jobs` com o tipo como payload (`Enqueue` só quando o job já está vencido).

- [ ] **Step 1: Write the failing tests**

`server/internal/jobs/helpers_test.go`:

```go
package jobs_test

func newStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st, dsn
}

// fastOptions keeps the queue's timings short for tests.
func fastOptions() jobs.Options {
	return jobs.Options{
		PollInterval: 50 * time.Millisecond, Heartbeat: 50 * time.Millisecond, StaleAfter: time.Second,
		BackoffBase: 10 * time.Millisecond, BackoffMax: 50 * time.Millisecond, ShutdownGrace: 5 * time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// start runs q until the test ends and fails the test if Run returns an error.
func start(t *testing.T, q *jobs.Queue) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- q.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
}

func enqueue(t *testing.T, q *jobs.Queue, p jobs.EnqueueParams) uuid.UUID {
	t.Helper()
	id, err := q.Enqueue(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func job(t *testing.T, st *store.Store, id uuid.UUID) db.GetJobRow {
	t.Helper()
	row, err := st.Queries().GetJob(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitState(t *testing.T, st *store.Store, id uuid.UUID, state string) db.GetJobRow {
	t.Helper()
	var row db.GetJobRow
	waitFor(t, "job "+id.String()+" to be "+state, func() bool {
		row = job(t, st, id)
		return row.State == state
	})
	return row
}

func recv[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting on a channel")
		panic("unreachable")
	}
}

// sameJSON compares two JSON documents by value (jsonb normalises spacing and key order).
func sameJSON(got []byte, want string) bool {
	var a, b any
	return json.Unmarshal(got, &a) == nil && json.Unmarshal([]byte(want), &b) == nil && reflect.DeepEqual(a, b)
}
```

`server/internal/jobs/queue_test.go`:

```go
package jobs_test

func TestEnqueueStoresTheJob(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	node := uuid.Must(uuid.NewV7())
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "k", Payload: map[string]int{"a": 1}, Priority: jobs.PriorityBackfill, NodeID: &node})
	row := job(t, st, id)
	if row.Kind != "k" || row.State != "queued" || row.Attempt != 0 || row.Priority != 10 ||
		!sameJSON(row.Payload, `{"a":1}`) || row.NodeID == nil || *row.NodeID != node {
		t.Errorf("row = %+v, payload %s", row, row.Payload)
	}
	if row := job(t, st, enqueue(t, q, jobs.EnqueueParams{Kind: "k"})); row.Priority != 50 || !sameJSON(row.Payload, `{}`) {
		t.Errorf("defaults: priority %d, payload %s", row.Priority, row.Payload)
	}
}

func TestEnqueueSameUniqueKeyDebounces(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	a := enqueue(t, q, jobs.EnqueueParams{Kind: "analyze", UniqueKey: "v1", Priority: jobs.PriorityBackfill, RunAt: time.Now().Add(time.Hour)})
	b := enqueue(t, q, jobs.EnqueueParams{Kind: "analyze", UniqueKey: "v1", Priority: jobs.PriorityInteractive})
	if a != b {
		t.Fatalf("enqueueing the same key created another job: %s, %s", a, b)
	}
	if row := job(t, st, a); time.Until(row.RunAt) > time.Second || row.Priority != 100 {
		t.Errorf("after the second enqueue: run_at in %v, priority %d", time.Until(row.RunAt), row.Priority)
	}
	if c := enqueue(t, q, jobs.EnqueueParams{Kind: "describe", UniqueKey: "v1"}); c == a {
		t.Error("another kind with the same key must be another job")
	}
	if d, e := enqueue(t, q, jobs.EnqueueParams{Kind: "analyze"}), enqueue(t, q, jobs.EnqueueParams{Kind: "analyze"}); d == e {
		t.Error("jobs without a key must never be merged")
	}
}

func TestEnqueueTxIsVisibleOnlyAfterCommit(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	ctx := context.Background()
	var id uuid.UUID
	err := st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		if id, err = q.EnqueueTx(ctx, tx, jobs.EnqueueParams{Kind: "k"}); err != nil {
			return err
		}
		if _, err := st.Queries().GetJob(ctx, id); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("job visible outside its transaction before commit: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if job(t, st, id).State != "queued" {
		t.Error("committed job is not queued")
	}
	var lost uuid.UUID
	_ = st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		lost, _ = q.EnqueueTx(ctx, tx, jobs.EnqueueParams{Kind: "k"})
		return errors.New("roll back")
	})
	if _, err := st.Queries().GetJob(ctx, lost); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("job of a rolled-back transaction exists: %v", err)
	}
}

func TestPriorityTravelsInContext(t *testing.T) {
	if jobs.PriorityFrom(context.Background(), 50) != 50 ||
		jobs.PriorityFrom(jobs.WithPriority(context.Background(), jobs.PriorityBackfill), 50) != 10 {
		t.Fatal("WithPriority/PriorityFrom round trip")
	}
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	got := make(chan int, 1)
	q.Register("p", func(ctx context.Context, _ jobs.Job) error { got <- jobs.PriorityFrom(ctx, -1); return nil }, jobs.KindOptions{})
	enqueue(t, q, jobs.EnqueueParams{Kind: "p", Priority: jobs.PriorityBackfill})
	start(t, q)
	if p := recv(t, got); p != 10 {
		t.Errorf("handler ctx priority = %d, want 10", p)
	}
}
```

`server/internal/jobs/run_test.go`:

```go
package jobs_test

func TestRunExecutesJobAndMarksItDone(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	got := make(chan jobs.Job, 1)
	q.Register("echo", func(_ context.Context, j jobs.Job) error { got <- j; return nil }, jobs.KindOptions{})
	node := uuid.Must(uuid.NewV7())
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "echo", Payload: map[string]string{"x": "y"}, NodeID: &node})
	start(t, q)
	j := recv(t, got)
	if j.ID != id || j.Kind != "echo" || j.Attempt != 1 || !sameJSON(j.Payload, `{"x":"y"}`) || j.NodeID == nil || *j.NodeID != node {
		t.Errorf("job = %+v, payload %s", j, j.Payload)
	}
	waitState(t, st, id, "done")
}

func TestHigherPriorityRunsFirst(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	var mu sync.Mutex
	var order []string
	q.Register("p", func(_ context.Context, j jobs.Job) error {
		var p struct{ Name string }
		_ = json.Unmarshal(j.Payload, &p)
		mu.Lock()
		order = append(order, p.Name)
		mu.Unlock()
		return nil
	}, jobs.KindOptions{Concurrency: 1})
	for _, j := range []struct {
		name string
		prio int
	}{{"import-1", jobs.PriorityBackfill}, {"upload", jobs.PriorityNormal}, {"import-2", jobs.PriorityBackfill}, {"user", jobs.PriorityInteractive}} {
		enqueue(t, q, jobs.EnqueueParams{Kind: "p", Payload: map[string]string{"Name": j.name}, Priority: j.prio})
		time.Sleep(5 * time.Millisecond)
	}
	start(t, q)
	waitFor(t, "four jobs", func() bool { mu.Lock(); defer mu.Unlock(); return len(order) == 4 })
	if want := []string{"user", "upload", "import-1", "import-2"}; !slices.Equal(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
}

func TestFailedJobIsRetriedWithBackoffThenFails(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	var calls atomic.Int32
	failed := make(chan string, 1)
	q.Register("flaky", func(context.Context, jobs.Job) error { calls.Add(1); return errors.New("boom") }, jobs.KindOptions{MaxAttempts: 3})
	q.OnFailed("flaky", func(_ context.Context, j jobs.Job, err error) { failed <- fmt.Sprintf("%d %v", j.Attempt, err) })
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "flaky"})
	start(t, q)
	row := waitState(t, st, id, "failed")
	if calls.Load() != 3 || row.Attempt != 3 || row.LastError != "boom" {
		t.Errorf("calls = %d, row = %+v", calls.Load(), row)
	}
	if got := recv(t, failed); got != "3 boom" {
		t.Errorf("OnFailed got %q", got)
	}
}

func TestRetryAfterReschedulesAndConsumesAnAttempt(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("limited", func(context.Context, jobs.Job) error {
		return jobs.RetryAfter(time.Hour, errors.New("rate limited"))
	}, jobs.KindOptions{})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "limited"})
	start(t, q)
	var row db.GetJobRow
	waitFor(t, "the retry", func() bool { row = job(t, st, id); return row.State == "queued" && row.Attempt == 1 })
	if d := time.Until(row.RunAt); d < 59*time.Minute || d > 61*time.Minute || row.LastError != "rate limited" {
		t.Errorf("run_at in %v, last_error %q", d, row.LastError)
	}
}

func TestParkDoesNotConsumeAttemptsUntilRelease(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	var calls atomic.Int32
	attempts := make(chan int, 2)
	q.Register("vision", func(_ context.Context, j jobs.Job) error {
		attempts <- j.Attempt
		if calls.Add(1) == 1 {
			return jobs.Park("model:vision")
		}
		return nil
	}, jobs.KindOptions{MaxAttempts: 1})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "vision"})
	start(t, q)
	if row := waitState(t, st, id, "parked"); row.Attempt != 0 || row.ParkReason != "model:vision" {
		t.Errorf("parked row = %+v", row)
	}
	ctx := context.Background()
	if n, err := q.Release(ctx, "model:chat"); err != nil || n != 0 {
		t.Errorf("Release(model:chat) = %d, %v", n, err)
	}
	if n, err := q.Release(ctx, "model:vision"); err != nil || n != 1 {
		t.Errorf("Release(model:vision) = %d, %v", n, err)
	}
	waitState(t, st, id, "done")
	if first, second := recv(t, attempts), recv(t, attempts); first != 1 || second != 1 {
		t.Errorf("attempts = %d, %d: parking must not consume one", first, second)
	}
}

func TestEnqueueWhileParkedKeepsTheJobParked(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("k", func(context.Context, jobs.Job) error { return jobs.Park("nomodel:asr") }, jobs.KindOptions{})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "k", UniqueKey: "n1"})
	start(t, q)
	waitState(t, st, id, "parked")
	if again := enqueue(t, q, jobs.EnqueueParams{Kind: "k", UniqueKey: "n1"}); again != id || job(t, st, id).State != "parked" {
		t.Errorf("enqueue while parked: id %s (want %s), state %s", again, id, job(t, st, id).State)
	}
}

func TestTimeoutIsAFailedAttempt(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("slow", func(ctx context.Context, _ jobs.Job) error { <-ctx.Done(); return ctx.Err() },
		jobs.KindOptions{Timeout: 100 * time.Millisecond, MaxAttempts: 1})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "slow"})
	start(t, q)
	if row := waitState(t, st, id, "failed"); !strings.Contains(row.LastError, "deadline exceeded") {
		t.Errorf("last_error = %q", row.LastError)
	}
}

func TestShutdownRequeuesWithoutConsumingTheAttempt(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	running := make(chan struct{})
	q.Register("long", func(ctx context.Context, _ jobs.Job) error { close(running); <-ctx.Done(); return ctx.Err() }, jobs.KindOptions{})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "long"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- q.Run(ctx) }()
	recv(t, running)
	cancel()
	if err := recv(t, done); err != nil {
		t.Fatalf("Run = %v, want nil on shutdown", err)
	}
	if row := job(t, st, id); row.State != "queued" || row.Attempt != 0 || row.LockedBy != "" {
		t.Errorf("after shutdown: %+v", row)
	}
}

func TestPanicIsAFailedAttemptAndTheQueueGoesOn(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("bad", func(context.Context, jobs.Job) error { panic("kaboom") }, jobs.KindOptions{MaxAttempts: 1})
	q.Register("good", func(context.Context, jobs.Job) error { return nil }, jobs.KindOptions{})
	bad := enqueue(t, q, jobs.EnqueueParams{Kind: "bad"})
	start(t, q)
	if row := waitState(t, st, bad, "failed"); !strings.Contains(row.LastError, "panic: kaboom") {
		t.Errorf("last_error = %q", row.LastError)
	}
	waitState(t, st, enqueue(t, q, jobs.EnqueueParams{Kind: "good"}), "done")
}

func TestConcurrencyLimitPerKind(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	var cur, peak atomic.Int32
	q.Register("c", func(context.Context, jobs.Job) error {
		n := cur.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(100 * time.Millisecond)
		cur.Add(-1)
		return nil
	}, jobs.KindOptions{Concurrency: 2})
	var ids []uuid.UUID
	for range 6 {
		ids = append(ids, enqueue(t, q, jobs.EnqueueParams{Kind: "c"}))
	}
	start(t, q)
	for _, id := range ids {
		waitState(t, st, id, "done")
	}
	if peak.Load() != 2 {
		t.Errorf("peak concurrency = %d, want 2", peak.Load())
	}
}

func TestTwoQueuesNeverRunTheSameJob(t *testing.T) {
	st, dsn := newStore(t)
	var seen sync.Map
	var total atomic.Int32
	h := func(_ context.Context, j jobs.Job) error {
		if _, dup := seen.LoadOrStore(j.ID, true); dup {
			t.Errorf("job %s ran twice", j.ID)
		}
		total.Add(1)
		return nil
	}
	a, b := jobs.New(st, dsn, fastOptions()), jobs.New(st, dsn, fastOptions())
	a.Register("x", h, jobs.KindOptions{Concurrency: 4})
	b.Register("x", h, jobs.KindOptions{Concurrency: 4})
	for range 200 {
		enqueue(t, a, jobs.EnqueueParams{Kind: "x"})
	}
	start(t, a)
	start(t, b)
	waitFor(t, "200 jobs", func() bool { return total.Load() == 200 })
}

func TestUnregisteredKindStaysQueued(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("known", func(context.Context, jobs.Job) error { return nil }, jobs.KindOptions{})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "unknown"})
	start(t, q)
	time.Sleep(300 * time.Millisecond)
	if row := job(t, st, id); row.State != "queued" {
		t.Errorf("state = %s", row.State)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/jobs/`
Expected: FAIL de compilação (o pacote `jobs` e `db.GetJobRow` não existem).

- [ ] **Step 3: Criar a migração e as consultas, e gerar**

`server/internal/store/migrations/00020_jobs.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE jobs (
    id          uuid PRIMARY KEY,
    kind        text NOT NULL,
    payload     jsonb NOT NULL,
    state       text NOT NULL DEFAULT 'queued'
                CHECK (state IN ('queued', 'running', 'parked', 'done', 'failed')),
    priority    integer NOT NULL,
    attempt     integer NOT NULL DEFAULT 0,
    run_at      timestamptz NOT NULL DEFAULT now(),
    unique_key  text NOT NULL DEFAULT '',
    -- No foreign key: the queue also runs jobs that are not about files, purges never wait on it,
    -- and a job whose node is gone ends without doing anything.
    node_id     uuid,
    park_reason text NOT NULL DEFAULT '',
    locked_by   text NOT NULL DEFAULT '',
    locked_at   timestamptz,
    last_error  text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    finished_at timestamptz
);

-- At most one queued or parked job per (kind, unique_key): enqueueing again moves run_at.
CREATE UNIQUE INDEX jobs_unique_key_idx ON jobs (kind, unique_key)
    WHERE unique_key <> '' AND state IN ('queued', 'parked');
-- The claim query: due jobs of one kind, highest priority first, then oldest.
CREATE INDEX jobs_claim_idx ON jobs (kind, priority DESC, run_at, id) WHERE state = 'queued';
CREATE INDEX jobs_running_idx ON jobs (locked_at) WHERE state = 'running';
CREATE INDEX jobs_parked_idx ON jobs (park_reason) WHERE state = 'parked';
CREATE INDEX jobs_finished_idx ON jobs (finished_at) WHERE state IN ('done', 'failed');

-- Last run of each periodic task (Queue.Every), shared by every worker.
CREATE TABLE job_schedules (
    name        text PRIMARY KEY,
    last_run_at timestamptz NOT NULL,
    last_error  text NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE job_schedules;
DROP TABLE jobs;
```

`server/internal/store/queries/jobs.sql` (as Tasks 4 e 5 acrescentam mais consultas):

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: EnqueueJob :one
INSERT INTO jobs (id, kind, payload, priority, run_at, unique_key, node_id)
VALUES (sqlc.arg(id), sqlc.arg(kind), sqlc.arg(payload), sqlc.arg(priority),
        now() + make_interval(secs => sqlc.arg(delay_seconds)::float8), sqlc.arg(unique_key), sqlc.narg(node_id))
ON CONFLICT (kind, unique_key) WHERE unique_key <> '' AND state IN ('queued', 'parked')
DO UPDATE SET run_at     = EXCLUDED.run_at,
              priority   = GREATEST(jobs.priority, EXCLUDED.priority),
              updated_at = now()
RETURNING id;

-- name: NotifyJobs :exec
SELECT pg_notify('sfm_jobs', sqlc.arg(kind)::text);

-- name: ClaimJobs :many
WITH next AS (
    SELECT j.id
    FROM jobs j
    WHERE j.state = 'queued' AND j.kind = sqlc.arg(kind) AND j.run_at <= now()
    ORDER BY j.priority DESC, j.run_at, j.id
    LIMIT sqlc.arg(max_jobs)
    FOR UPDATE SKIP LOCKED
)
UPDATE jobs
SET state = 'running', attempt = jobs.attempt + 1, locked_by = sqlc.arg(worker_id),
    locked_at = now(), updated_at = now()
FROM next
WHERE jobs.id = next.id
RETURNING jobs.id, jobs.kind, jobs.payload, jobs.attempt, jobs.priority, jobs.node_id;

-- name: FinishJob :execrows
UPDATE jobs
SET state = 'done', locked_by = '', locked_at = NULL, last_error = '',
    finished_at = now(), updated_at = now()
WHERE id = sqlc.arg(id) AND state = 'running' AND locked_by = sqlc.arg(worker_id);

-- name: FailJob :execrows
UPDATE jobs
SET state = 'failed', locked_by = '', locked_at = NULL, last_error = sqlc.arg(last_error),
    finished_at = now(), updated_at = now()
WHERE id = sqlc.arg(id) AND state = 'running' AND locked_by = sqlc.arg(worker_id);

-- name: RequeueJob :execrows
-- Back to the queue after a failed attempt (attempt_delta 0) or an interrupted one (attempt_delta -1).
-- When a newer queued or parked job has the same key, this one is finished instead: the newer one
-- does the work and the unique index stays valid.
UPDATE jobs
SET state = CASE WHEN dup.found THEN 'done' ELSE 'queued' END,
    finished_at = CASE WHEN dup.found THEN now() END,
    attempt = jobs.attempt + sqlc.arg(attempt_delta)::int,
    run_at = now() + make_interval(secs => sqlc.arg(delay_seconds)::float8),
    locked_by = '', locked_at = NULL, last_error = sqlc.arg(last_error), updated_at = now()
FROM (SELECT EXISTS (
          SELECT 1 FROM jobs o
          JOIN jobs me ON me.id = sqlc.arg(id)
          WHERE o.kind = me.kind AND o.unique_key = me.unique_key AND me.unique_key <> ''
            AND o.state IN ('queued', 'parked') AND o.id <> me.id) AS found) dup
WHERE jobs.id = sqlc.arg(id) AND jobs.state = 'running' AND jobs.locked_by = sqlc.arg(worker_id);

-- name: ParkJob :execrows
UPDATE jobs
SET state = CASE WHEN dup.found THEN 'done' ELSE 'parked' END,
    finished_at = CASE WHEN dup.found THEN now() END,
    park_reason = CASE WHEN dup.found THEN '' ELSE sqlc.arg(reason)::text END,
    attempt = jobs.attempt - 1,
    locked_by = '', locked_at = NULL, updated_at = now()
FROM (SELECT EXISTS (
          SELECT 1 FROM jobs o
          JOIN jobs me ON me.id = sqlc.arg(id)
          WHERE o.kind = me.kind AND o.unique_key = me.unique_key AND me.unique_key <> ''
            AND o.state IN ('queued', 'parked') AND o.id <> me.id) AS found) dup
WHERE jobs.id = sqlc.arg(id) AND jobs.state = 'running' AND jobs.locked_by = sqlc.arg(worker_id);

-- name: SupersedeJob :execrows
-- Fallback when RequeueJob or ParkJob lose a race with a concurrent enqueue of the same key (23505).
UPDATE jobs
SET state = 'done', locked_by = '', locked_at = NULL, finished_at = now(), updated_at = now(),
    last_error = 'superseded by a newer job with the same key'
WHERE id = sqlc.arg(id) AND state = 'running' AND locked_by = sqlc.arg(worker_id);

-- name: ReleaseParkedJobs :many
UPDATE jobs
SET state = 'queued', park_reason = '', run_at = now(), updated_at = now()
WHERE state = 'parked' AND park_reason = sqlc.arg(reason)
RETURNING kind;

-- name: GetJob :one
SELECT id, kind, payload, state, attempt, priority, run_at, unique_key, node_id, park_reason, locked_by, last_error
FROM jobs WHERE id = sqlc.arg(id);
```

Run: `make server-generate`
Expected: `server/internal/store/db/jobs.sql.go` com `EnqueueJob`, `ClaimJobs` (linhas `ClaimJobsRow{ID, Kind, Payload, Attempt, Priority int32, NodeID *uuid.UUID}`), `FinishJob`, `FailJob`, `RequeueJob`, `ParkJob`, `SupersedeJob` (os cinco `(int64, error)`), `ReleaseParkedJobs` (`[]string`) e `GetJob`.

- [ ] **Step 4: Implement `jobs.go`, `queue.go` and `run.go`**

Conforme as interfaces e a tabela de desfechos. O que a assinatura não fixa:

- `Park` e `RetryAfter` devolvem tipos de erro não exportados (`parkError{reason}`, `retryError{after, cause}`, este com `Unwrap`), reconhecidos com `errors.As`.
- `Register` entra em pânico se for chamado depois de `Run` começar ou duas vezes para o mesmo tipo (erro de programação). Padrões de `KindOptions`: 1, `5m`, 5.
- `EnqueueTx` codifica o payload (`nil` vira `{}`), gera o id com `uuid.NewV7()`, calcula `delay_seconds` como `time.Until(RunAt)` (zero quando `RunAt` é zero) e chama `EnqueueJob` e, se o atraso não for positivo, `NotifyJobs` com `q.WithTx(tx)`. `Enqueue` é `EnqueueTx` dentro de `st.InTx`.
- `Run` sobe um despachante por tipo registrado. Cada despachante guarda quantos jobs do tipo estão rodando; com vagas, reivindica `ClaimJobs(kind, vagas)` e dispara cada job numa goroutine; se encheu as vagas, reivindica de novo na hora; senão espera um aviso de acordar (Task 4), uma vaga liberada ou `PollInterval`. Com o `ctx` de `Run` encerrado, para de reivindicar e espera os jobs em curso por até `ShutdownGrace`; depois `Run` devolve `nil`.
- Cada job roda com `ctx` derivado do de `Run`, com `KindOptions.Timeout` e `WithPriority(ctx, row.Priority)`; um `recover` transforma pânico em `fmt.Errorf("panic: %v", r)` e registra a pilha em `Error`. As consultas de desfecho usam `context.WithoutCancel(ctx)` com 10 s, para gravar mesmo no desligamento. Se `RequeueJob` ou `ParkJob` derem violação de unicidade (`23505`), chame `SupersedeJob`. Se a consulta de desfecho afetar 0 linhas, o job foi retomado por outro worker: registre em `Warn` e siga.
- O `WorkerID` padrão é `<hostname>-<pid>-<8 hex aleatórios>`, para que duas `Queue` no mesmo processo sejam workers diferentes.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/jobs/`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(jobs): add the Postgres job queue with priorities, retries and parking"
```

---

### Task 4: Fila — acordar por `NOTIFY`, batimento e retomada de jobs de workers mortos

**Files:**
- Create: `server/internal/jobs/listen.go`, `server/internal/jobs/recover.go`
- Modify: `server/internal/store/queries/jobs.sql`, `server/internal/jobs/run.go` (sobe as duas rotinas)
- Test: `server/internal/jobs/listen_test.go`, `server/internal/jobs/recover_test.go`

**Interfaces:**
- Consumes: `jobs.Queue`, `Options.PollInterval`, `Options.Heartbeat`, `Options.StaleAfter` e o despachante de `run.go` (Task 3); `pgx.Connect`, `(*pgx.Conn).WaitForNotification`.
- Produces:
  ```go
  package jobs

  // Health is nil while Run is running and its last heartbeat round reached the database less than
  // StaleAfter ago. Past that, other workers reclaim this worker's jobs: it is alive but not working.
  // The worker's GET /healthz answers with it (Task 13; contract §3.5).
  func (q *Queue) Health() error
  ```
  Erros de `Health`, exatos: `jobs: the queue is not running` (antes de `Run` começar e depois de ele voltar) e `jobs: no heartbeat for <duração arredondada ao segundo>: <último erro>`.

  E o comportamento de `Run`:
  - Uma conexão própria (não do pool), aberta com o `databaseURL` de `New`, roda só `LISTEN sfm_jobs` e espera notificações. Cada notificação acorda o despachante do tipo do payload. Ao conectar e a cada reconexão, todos os despachantes são acordados (pegam o que chegou enquanto não havia escuta). Se a conexão cai, a fila continua por sondagem e reconecta com espera de 1 s dobrando até 30 s.
  - Uma rodada de batimento logo que `Run` começa e depois a cada `Heartbeat`: `HeartbeatJobs` renova `locked_at` dos jobs deste worker (e, se der certo, marca a hora que `Health` consulta); `ReclaimStaleJobs` devolve à fila os jobs em execução sem batimento há mais de `StaleAfter` (a tentativa continua gasta) e acorda os seus tipos; `SupersedeStaleJobs` encerra os que sobraram porque já existe um job mais novo com a mesma chave.

- [ ] **Step 1: Write the failing tests**

`server/internal/jobs/listen_test.go`:

```go
package jobs_test

func rawConn(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(context.Background()) })
	return c
}

// listeners returns the backend pids whose last statement was the queue's LISTEN.
func listeners(t *testing.T, c *pgx.Conn) []int32 {
	t.Helper()
	rows, err := c.Query(context.Background(),
		"SELECT pid FROM pg_stat_activity WHERE datname = current_database() AND query = 'LISTEN sfm_jobs'")
	if err != nil {
		t.Fatal(err)
	}
	pids, err := pgx.CollectRows(rows, pgx.RowTo[int32])
	if err != nil {
		t.Fatal(err)
	}
	return pids
}

func TestNotifyWakesWorkerBeforePoll(t *testing.T) {
	st, dsn := newStore(t)
	opts := fastOptions()
	opts.PollInterval = time.Minute // only a notification can wake the worker in time
	q := jobs.New(st, dsn, opts)
	ran := make(chan struct{}, 1)
	q.Register("n", func(context.Context, jobs.Job) error { ran <- struct{}{}; return nil }, jobs.KindOptions{})
	start(t, q)
	c := rawConn(t, dsn)
	waitFor(t, "the LISTEN connection", func() bool { return len(listeners(t, c)) == 1 })
	enqueue(t, q, jobs.EnqueueParams{Kind: "n"})
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the job did not run within 5s: NOTIFY did not wake the worker")
	}
}

func TestListenerReconnectsAfterItsConnectionDies(t *testing.T) {
	st, dsn := newStore(t)
	opts := fastOptions()
	opts.PollInterval = time.Minute
	q := jobs.New(st, dsn, opts)
	ran := make(chan struct{}, 1)
	q.Register("n", func(context.Context, jobs.Job) error { ran <- struct{}{}; return nil }, jobs.KindOptions{})
	start(t, q)
	c := rawConn(t, dsn)
	var first []int32
	waitFor(t, "the LISTEN connection", func() bool { first = listeners(t, c); return len(first) == 1 })
	if _, err := c.Exec(context.Background(), "SELECT pg_terminate_backend($1)", first[0]); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a new LISTEN connection", func() bool {
		p := listeners(t, c)
		return len(p) == 1 && p[0] != first[0]
	})
	enqueue(t, q, jobs.EnqueueParams{Kind: "n"})
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the job did not run after the listener reconnected")
	}
}
```

`server/internal/jobs/recover_test.go`:

```go
package jobs_test

// abandon makes id look like a job whose worker died a minute ago, after attempt attempts.
func abandon(t *testing.T, dsn string, id uuid.UUID, attempt int) {
	t.Helper()
	_, err := rawConn(t, dsn).Exec(context.Background(), `UPDATE jobs
		SET state = 'running', attempt = $2, locked_by = 'dead-worker', locked_at = now() - interval '1 minute'
		WHERE id = $1`, id, attempt)
	if err != nil {
		t.Fatal(err)
	}
}

func TestReclaimsJobsOfDeadWorker(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	attempt := make(chan int, 1)
	q.Register("r", func(_ context.Context, j jobs.Job) error { attempt <- j.Attempt; return nil }, jobs.KindOptions{MaxAttempts: 3})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "r"})
	abandon(t, dsn, id, 1)
	start(t, q)
	if a := recv(t, attempt); a != 2 {
		t.Errorf("attempt = %d, want 2 (the dead worker's attempt stays consumed)", a)
	}
	waitState(t, st, id, "done")
}

func TestJobThatKeepsKillingWorkersFails(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("killer", func(context.Context, jobs.Job) error {
		t.Error("the handler must not run again after MaxAttempts lost workers")
		return nil
	}, jobs.KindOptions{MaxAttempts: 3})
	failed := make(chan string, 1)
	q.OnFailed("killer", func(_ context.Context, _ jobs.Job, err error) { failed <- err.Error() })
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "killer"})
	abandon(t, dsn, id, 3)
	start(t, q)
	row := waitState(t, st, id, "failed")
	if row.LastError != "abandoned after 3 attempts: the worker running it was lost" {
		t.Errorf("last_error = %q", row.LastError)
	}
	if msg := recv(t, failed); !strings.HasPrefix(msg, "abandoned") {
		t.Errorf("OnFailed got %q", msg)
	}
}

func TestHeartbeatKeepsALongJobOwned(t *testing.T) {
	st, dsn := newStore(t)
	opts := fastOptions()
	opts.StaleAfter = 300 * time.Millisecond
	var runs atomic.Int32
	h := func(context.Context, jobs.Job) error { runs.Add(1); time.Sleep(1500 * time.Millisecond); return nil }
	a, b := jobs.New(st, dsn, opts), jobs.New(st, dsn, opts)
	a.Register("long", h, jobs.KindOptions{Timeout: 10 * time.Second})
	b.Register("long", h, jobs.KindOptions{Timeout: 10 * time.Second})
	id := enqueue(t, a, jobs.EnqueueParams{Kind: "long"})
	start(t, a)
	start(t, b)
	waitState(t, st, id, "done")
	if n := runs.Load(); n != 1 {
		t.Errorf("the job ran %d times; the heartbeat should keep it with its worker", n)
	}
}

func TestStaleJobWithANewerTwinIsSuperseded(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("other", func(context.Context, jobs.Job) error { return nil }, jobs.KindOptions{})
	old := enqueue(t, q, jobs.EnqueueParams{Kind: "k", UniqueKey: "same"})
	abandon(t, dsn, old, 1)
	newer := enqueue(t, q, jobs.EnqueueParams{Kind: "k", UniqueKey: "same"})
	if newer == old {
		t.Fatal("a running job must not absorb a new enqueue of its key")
	}
	start(t, q)
	if row := waitState(t, st, old, "done"); !strings.Contains(row.LastError, "superseded") {
		t.Errorf("old job last_error = %q", row.LastError)
	}
	if row := job(t, st, newer); row.State != "queued" {
		t.Errorf("newer job state = %s", row.State)
	}
}

func TestHealthFollowsTheHeartbeat(t *testing.T) {
	_, dsn := newStore(t)
	// A store of its own, so the test can cut this queue off the database.
	own, err := store.Open(context.Background(), dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	opts := fastOptions()
	opts.StaleAfter = 300 * time.Millisecond
	q := jobs.New(own, dsn, opts)
	if err := q.Health(); err == nil || err.Error() != "jobs: the queue is not running" {
		t.Fatalf("Health before Run = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- q.Run(ctx) }()
	waitFor(t, "a healthy queue", func() bool { return q.Health() == nil })
	own.Close() // every query of this queue fails from now on
	waitFor(t, "an unhealthy queue", func() bool {
		err := q.Health()
		return err != nil && strings.HasPrefix(err.Error(), "jobs: no heartbeat for ")
	})
	cancel()
	recv(t, done)
	if err := q.Health(); err == nil || err.Error() != "jobs: the queue is not running" {
		t.Errorf("Health after Run = %v", err)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test -run 'Notify|Listener|Reclaim|Killing|Heartbeat|Twin' ./internal/jobs/`
Expected: FAIL de compilação (`q.Health` não existe). Com um `Health` provisório que devolve `nil`, o mesmo comando falha por tempo esgotado: `TestNotifyWakesWorkerBeforePoll` e `TestListenerReconnectsAfterItsConnectionDies` esperam o `LISTEN`, e os quatro de retomada esperam um job que nada devolve à fila.

- [ ] **Step 3: Acrescentar as consultas e gerar**

Ao fim de `server/internal/store/queries/jobs.sql`:

```sql
-- name: HeartbeatJobs :execrows
UPDATE jobs SET locked_at = now() WHERE state = 'running' AND locked_by = sqlc.arg(worker_id);

-- name: ReclaimStaleJobs :many
-- Jobs whose worker stopped sending heartbeats go back to the queue. The attempt stays consumed, so
-- a job that kills its worker every time ends failed (Run checks Attempt > MaxAttempts at claim).
UPDATE jobs
SET state = 'queued', locked_by = '', locked_at = NULL, run_at = now(), updated_at = now(),
    last_error = 'worker lost'
WHERE state = 'running'
  AND locked_at < now() - make_interval(secs => sqlc.arg(stale_seconds)::float8)
  AND NOT EXISTS (
      SELECT 1 FROM jobs o
      WHERE o.kind = jobs.kind AND o.unique_key = jobs.unique_key AND jobs.unique_key <> ''
        AND o.state IN ('queued', 'parked') AND o.id <> jobs.id)
RETURNING id, kind;

-- name: SupersedeStaleJobs :execrows
-- What ReclaimStaleJobs left behind already has a newer queued or parked job with the same key.
UPDATE jobs
SET state = 'done', locked_by = '', locked_at = NULL, finished_at = now(), updated_at = now(),
    last_error = 'worker lost; superseded by a newer job with the same key'
WHERE state = 'running'
  AND locked_at < now() - make_interval(secs => sqlc.arg(stale_seconds)::float8);
```

Run: `make server-generate`
Expected: `HeartbeatJobs(ctx, workerID string) (int64, error)`, `ReclaimStaleJobs(ctx, staleSeconds float64) ([]ReclaimStaleJobsRow, error)` e `SupersedeStaleJobs(ctx, staleSeconds float64) (int64, error)` em `jobs.sql.go`.

- [ ] **Step 4: Implement `listen.go` and `recover.go`**

Conforme o Produces. A conexão de escuta só executa `LISTEN sfm_jobs` (é por isso que o teste a encontra em `pg_stat_activity`). Um aviso para um tipo sem despachante é ignorado; o canal de aviso de cada tipo tem capacidade 1 e o envio não bloqueia. Erros de batimento e de retomada vão para o log em `Warn` e não param a fila. Cada job retomado gera um `Warn` com `job_id` e `kind`. `Health` lê, sob um `sync.Mutex`, se `Run` está rodando, a hora do último `HeartbeatJobs` bem-sucedido e o último erro de batimento.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/jobs/`
Expected: `ok` (os testes da Task 3 continuam passando).

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(jobs): wake workers with LISTEN/NOTIFY and reclaim jobs of dead workers"
```

---

### Task 5: Fila — tarefas periódicas, estatísticas e métricas

**Files:**
- Create: `server/internal/jobs/every.go`, `server/internal/jobs/stats.go`, `server/internal/jobs/metrics.go`
- Modify: `server/internal/store/queries/jobs.sql`, `server/internal/jobs/queue.go` (agenda a limpeza), `server/internal/jobs/run.go` (conta desfechos e durações)
- Test: `server/internal/jobs/every_test.go`, `server/internal/jobs/stats_test.go`, `server/internal/jobs/metrics_test.go`

**Interfaces:**
- Consumes: `jobs.Queue` e o desfecho de cada tentativa (Tasks 3 e 4); `metrics.New`, `(*metrics.Registry).Handler` e `(*metrics.Registry).Registerer` (P01, Task 8; contrato §3.1: cada plano registra as próprias métricas por ali); `prometheus.Collector` (client_golang v1.25.0).
- Produces:
  ```go
  package jobs

  // Every runs fn at the given interval on exactly one worker at a time (Postgres advisory lock).
  // Each Run checks every min(interval, 1m), and once right away; under the lock it runs fn only when
  // the schedule's last run, shared by all workers in job_schedules, is older than interval. An error
  // from fn is recorded and logged; the next run still waits for the interval.
  func (q *Queue) Every(name string, interval time.Duration, fn func(ctx context.Context) error)

  type KindStats struct {
  	Kind                                  string
  	Queued, Running, Parked, Failed, Done int64
  	OldestQueued                          time.Duration // age of the oldest queued job that is due
  }

  type ParkedReason struct {
  	Reason string
  	Jobs   int64
  }

  type Stats struct {
  	Kinds        []KindStats    // sorted by kind
  	Parked       []ParkedReason // sorted by reason
  	OldestQueued time.Duration  // the largest OldestQueued of all kinds
  }

  func (q *Queue) Stats(ctx context.Context) (Stats, error)

  // Collector exposes what this process did: sfm_job_attempts_total{kind,outcome} (outcome done,
  // retry, failed, parked, interrupted), sfm_job_duration_seconds{kind}, sfm_jobs_reclaimed_total{kind}
  // and sfm_scheduled_runs_total{name,outcome} (outcome ok, error).
  func (q *Queue) Collector() prometheus.Collector

  // StatsCollector reads Stats at scrape time: sfm_jobs{kind,state} (all five states of every kind
  // present), sfm_jobs_oldest_queued_seconds{kind} and sfm_jobs_parked{reason}.
  func (q *Queue) StatsCollector() prometheus.Collector
  ```
  Quem monta o processo registra os coletores com `reg.Registerer().MustRegister(...)` (Task 13); este plano não acrescenta nada ao pacote `metrics`.
  - `New` agenda `q.Every("jobs-cleanup", time.Hour, ...)`, que apaga os jobs `done` terminados há mais de `KeepDone` e os `failed` há mais de `KeepFailed`.
  - Buckets de `sfm_job_duration_seconds`: `.05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 300, 900, 3600`.

- [ ] **Step 1: Write the failing tests**

`server/internal/jobs/every_test.go`:

```go
package jobs_test

func TestEveryRunsOncePerIntervalAcrossWorkers(t *testing.T) {
	st, dsn := newStore(t)
	var runs, cur, peak atomic.Int32
	fn := func(context.Context) error {
		runs.Add(1)
		n := cur.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(50 * time.Millisecond)
		cur.Add(-1)
		return nil
	}
	a, b := jobs.New(st, dsn, fastOptions()), jobs.New(st, dsn, fastOptions())
	a.Every("tick", 300*time.Millisecond, fn)
	b.Every("tick", 300*time.Millisecond, fn)
	start(t, a)
	start(t, b)
	time.Sleep(1500 * time.Millisecond)
	if n := runs.Load(); n < 3 || n > 6 {
		t.Errorf("ran %d times in 1.5s with a 300ms interval on two workers, want 3 to 6", n)
	}
	if peak.Load() != 1 {
		t.Error("two workers ran the task at the same time")
	}
}

func TestEveryRecordsErrorsAndKeepsGoing(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	var calls atomic.Int32
	q.Every("flaky", 200*time.Millisecond, func(context.Context) error {
		if calls.Add(1) == 1 {
			return errors.New("boom")
		}
		return nil
	})
	start(t, q)
	ctx := context.Background()
	waitFor(t, "the failed run", func() bool {
		s, err := st.Queries().GetSchedule(ctx, "flaky")
		return err == nil && s.LastError == "boom"
	})
	waitFor(t, "a later successful run", func() bool {
		s, err := st.Queries().GetSchedule(ctx, "flaky")
		return err == nil && calls.Load() >= 2 && s.LastError == ""
	})
}

func TestEveryWaitsForTheIntervalAcrossRestarts(t *testing.T) {
	st, dsn := newStore(t)
	var runs atomic.Int32
	fn := func(context.Context) error { runs.Add(1); return nil }
	first := jobs.New(st, dsn, fastOptions())
	first.Every("hourly", time.Hour, fn)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- first.Run(ctx) }()
	waitFor(t, "the first run right after start", func() bool { return runs.Load() == 1 })
	cancel()
	recv(t, done)

	second := jobs.New(st, dsn, fastOptions())
	second.Every("hourly", time.Hour, fn)
	start(t, second)
	time.Sleep(500 * time.Millisecond)
	if n := runs.Load(); n != 1 {
		t.Errorf("ran %d times; a restart must not run it again before the interval", n)
	}
}

func TestCleanupDeletesOldFinishedJobs(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	c := rawConn(t, dsn)
	finish := func(state, age string) uuid.UUID {
		id := enqueue(t, q, jobs.EnqueueParams{Kind: "k"})
		_, err := c.Exec(context.Background(),
			"UPDATE jobs SET state = $2, finished_at = now() - $3::interval WHERE id = $1", id, state, age)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	oldDone, newDone := finish("done", "25 hours"), finish("done", "1 hour")
	oldFailed, newFailed := finish("failed", "8 days"), finish("failed", "1 day")
	start(t, q)
	gone := func(id uuid.UUID) bool {
		_, err := st.Queries().GetJob(context.Background(), id)
		return errors.Is(err, pgx.ErrNoRows)
	}
	waitFor(t, "the cleanup", func() bool { return gone(oldDone) && gone(oldFailed) })
	if gone(newDone) || gone(newFailed) {
		t.Error("the cleanup deleted recent finished jobs")
	}
}
```

`server/internal/jobs/stats_test.go`:

```go
package jobs_test

func TestStatsCountsByKindAndState(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	c := rawConn(t, dsn)
	ctx := context.Background()
	set := func(id uuid.UUID, sql string) {
		if _, err := c.Exec(ctx, "UPDATE jobs SET "+sql+" WHERE id = $1", id); err != nil {
			t.Fatal(err)
		}
	}
	set(enqueue(t, q, jobs.EnqueueParams{Kind: "a"}), "run_at = now() - interval '90 seconds'")
	enqueue(t, q, jobs.EnqueueParams{Kind: "a"})
	enqueue(t, q, jobs.EnqueueParams{Kind: "a", RunAt: time.Now().Add(time.Hour)})
	set(enqueue(t, q, jobs.EnqueueParams{Kind: "b"}), "state = 'parked', park_reason = 'model:vision'")
	set(enqueue(t, q, jobs.EnqueueParams{Kind: "c"}), "state = 'done', finished_at = now()")
	set(enqueue(t, q, jobs.EnqueueParams{Kind: "d"}), "state = 'failed', finished_at = now()")
	set(enqueue(t, q, jobs.EnqueueParams{Kind: "e"}), "state = 'running', locked_by = 'w', locked_at = now()")

	s, err := q.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Kinds) != 5 || s.Kinds[0].Kind != "a" {
		t.Fatalf("kinds = %+v", s.Kinds)
	}
	if age := s.Kinds[0].OldestQueued; age < 89*time.Second || age > 120*time.Second || s.OldestQueued != age {
		t.Errorf("oldest queued: kind a %v, overall %v; want about 90s", age, s.OldestQueued)
	}
	for i := range s.Kinds {
		s.Kinds[i].OldestQueued = 0
	}
	wantKinds := []jobs.KindStats{
		{Kind: "a", Queued: 3}, {Kind: "b", Parked: 1}, {Kind: "c", Done: 1}, {Kind: "d", Failed: 1}, {Kind: "e", Running: 1},
	}
	if !reflect.DeepEqual(s.Kinds, wantKinds) {
		t.Errorf("kinds = %+v\nwant    %+v", s.Kinds, wantKinds)
	}
	if want := []jobs.ParkedReason{{Reason: "model:vision", Jobs: 1}}; !reflect.DeepEqual(s.Parked, want) {
		t.Errorf("parked = %+v", s.Parked)
	}
}
```

`server/internal/jobs/metrics_test.go`:

```go
package jobs_test

func scrape(t *testing.T, r *metrics.Registry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec.Body.String()
}

func TestCollectorsExposeTheQueue(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("m", func(context.Context, jobs.Job) error { return nil }, jobs.KindOptions{})
	q.Register("p", func(context.Context, jobs.Job) error { return jobs.Park("model:vision") }, jobs.KindOptions{})
	reg := metrics.New()
	reg.Registerer().MustRegister(q.Collector(), q.StatsCollector())
	m := enqueue(t, q, jobs.EnqueueParams{Kind: "m"})
	p := enqueue(t, q, jobs.EnqueueParams{Kind: "p"})
	start(t, q)
	waitState(t, st, m, "done")
	waitState(t, st, p, "parked")
	waitFor(t, "the cleanup schedule", func() bool {
		_, err := st.Queries().GetSchedule(context.Background(), "jobs-cleanup")
		return err == nil
	})
	out := scrape(t, reg)
	for _, want := range []string{
		`sfm_job_attempts_total{kind="m",outcome="done"} 1`,
		`sfm_job_attempts_total{kind="p",outcome="parked"} 1`,
		`sfm_job_duration_seconds_count{kind="m"} 1`,
		`sfm_jobs{kind="m",state="done"} 1`,
		`sfm_jobs{kind="m",state="queued"} 0`,
		`sfm_jobs{kind="p",state="parked"} 1`,
		`sfm_jobs_parked{reason="model:vision"} 1`,
		`sfm_jobs_oldest_queued_seconds{kind="m"} 0`,
		`sfm_scheduled_runs_total{name="jobs-cleanup",outcome="ok"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/jobs/`
Expected: FAIL de compilação (`Every`, `Stats`, `Collector` e `StatsCollector` não existem).

- [ ] **Step 3: Acrescentar as consultas e gerar**

Ao fim de `server/internal/store/queries/jobs.sql`:

```sql
-- name: TryLockSchedule :one
SELECT pg_try_advisory_xact_lock(hashtextextended('sfm.schedule:' || sqlc.arg(name)::text, 0)) AS locked;

-- name: ScheduleIsDue :one
SELECT NOT EXISTS (
    SELECT 1 FROM job_schedules
    WHERE name = sqlc.arg(name)
      AND last_run_at > now() - make_interval(secs => sqlc.arg(interval_seconds)::float8)
) AS due;

-- name: TouchSchedule :exec
INSERT INTO job_schedules (name, last_run_at, last_error)
VALUES (sqlc.arg(name), now(), sqlc.arg(last_error))
ON CONFLICT (name) DO UPDATE SET last_run_at = now(), last_error = EXCLUDED.last_error;

-- name: GetSchedule :one
SELECT name, last_run_at, last_error FROM job_schedules WHERE name = sqlc.arg(name);

-- name: DeleteFinishedJobs :execrows
DELETE FROM jobs
WHERE (state = 'done' AND finished_at < now() - make_interval(secs => sqlc.arg(done_seconds)::float8))
   OR (state = 'failed' AND finished_at < now() - make_interval(secs => sqlc.arg(failed_seconds)::float8));

-- name: JobStateCounts :many
SELECT kind, state, count(*)::bigint AS jobs,
       COALESCE(EXTRACT(EPOCH FROM now() - min(run_at) FILTER (WHERE state = 'queued' AND run_at <= now())), 0)::float8
           AS oldest_due_seconds
FROM jobs
GROUP BY kind, state
ORDER BY kind, state;

-- name: ParkedJobCounts :many
SELECT park_reason, count(*)::bigint AS jobs
FROM jobs
WHERE state = 'parked'
GROUP BY park_reason
ORDER BY park_reason;
```

Run: `make server-generate`
Expected: `TryLockSchedule(ctx, name string) (bool, error)`, `ScheduleIsDue(ctx, ScheduleIsDueParams{Name, IntervalSeconds float64}) (bool, error)`, `TouchSchedule`, `GetSchedule(ctx, name string) (JobSchedule, error)`, `DeleteFinishedJobs(ctx, DeleteFinishedJobsParams{DoneSeconds, FailedSeconds float64}) (int64, error)`, `JobStateCounts` (linhas `{Kind, State, Jobs int64, OldestDueSeconds float64}`) e `ParkedJobCounts`.

- [ ] **Step 4: Implement `every.go`, `stats.go` and `metrics.go`**

Conforme as interfaces. O algoritmo de uma verificação de `Every`, que a assinatura não determina: dentro de `st.InTx`, `TryLockSchedule(name)`; sem a trava, nada a fazer; com ela, `ScheduleIsDue(name, interval)`; se vencida, roda `fn(ctx)` com a transação aberta (a trava vale até o `COMMIT`) e grava `TouchSchedule(name, <erro ou "">)`, de modo que o `now()` gravado é o início da verificação. Um erro de `fn` vai para `last_error`, para o log em `Error` e para `sfm_scheduled_runs_total{outcome="error"}`; não desfaz a transação. `Stats` monta `Kinds` a partir de `JobStateCounts` (um `KindStats` por tipo, `OldestQueued` do estado `queued`) e `Parked` de `ParkedJobCounts`. `StatsCollector` chama `Stats` com 2 s; com erro, registra em `Warn` e não emite nada.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/jobs/`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(jobs): add cluster-wide periodic tasks, queue statistics and metrics"
```

---

### Task 6: Execuções do pipeline, estados de estágio e artefatos

**Files:**
- Create: `server/internal/store/migrations/00021_pipeline.sql`, `server/internal/store/queries/pipeline.sql`
- Create: `server/internal/pipeline/stages.go` (estados, nomes, `Run`, `ComputeStatus`, `Probe`), `server/internal/pipeline/runs.go`, `server/internal/pipeline/artifacts.go`, `server/internal/pipeline/hook.go`
- Create (gerado): `server/internal/store/db/pipeline.sql.go`
- Test: `server/internal/pipeline/helpers_test.go`, `server/internal/pipeline/stages_test.go`, `server/internal/pipeline/runs_test.go`, `server/internal/pipeline/artifacts_test.go`, `server/internal/pipeline/hook_test.go`

**Interfaces:**
- Consumes: `filestest.New`, `(*filestest.World).PutFile` (Task 1); `jobs.New`, `(*jobs.Queue).EnqueueTx`, `jobs.PriorityFrom`, `jobs.WithPriority`, as constantes de prioridade (Task 3); `files.Service.Node`, `files.Service.PruneVersions`, `files.Node`, `files.Version`; `events.Event` (contrato §4.7); `store.Store.InTx`.
- Produces — o contrato §4.9 (com as seis constantes de estágio, as cinco do P05 inclusive, que o P05 usa sem declarar de novo; sem a lógica dos estágios do P05 e sem os tipos de artefato que ele escreve), mais as adições do dono:
  ```go
  package pipeline

  type StageState string

  const (
  	Pending       StageState = "pending"
  	Running       StageState = "running"
  	Done          StageState = "done"
  	Failed        StageState = "failed"
  	WaitingModel  StageState = "waiting_model"
  	NoModel       StageState = "no_model"
  	WaitingBudget StageState = "waiting_budget"
  	Skipped       StageState = "skipped"
  )

  const (
  	StageProbe       = "probe"        // P02
  	StageExtractText = "extract_text" // P05
  	StageTranscribe  = "transcribe"   // P05
  	StageDescribe    = "describe"     // P05
  	StageAnalyze     = "analyze"      // P05
  	StageChunk       = "chunk"        // P05
  )

  const (
  	StatusProcessing = "processing" // (addition)
  	StatusReady      = "ready"
  	StatusPartial    = "partial"
  )

  type StageInfo struct {
  	State     StageState
  	Reason    string
  	UpdatedAt time.Time
  }

  type Run struct {
  	VersionID uuid.UUID
  	NodeID    uuid.UUID
  	Status    string // "processing" | "ready" | "partial"
  	Stages    map[string]StageInfo
  }

  // ComputeStatus applies spec §10: processing while any stage is pending or running; ready when
  // every stage is done or skipped; partial otherwise (failed or waiting). (addition)
  func ComputeStatus(stages map[string]StageInfo) string

  var ErrNoRun = errors.New("pipeline: the version has no run") // (addition)

  // Publisher is the part of *events.Hub that Runs uses. (addition)
  type Publisher interface{ Publish(events.Event) }

  type Runs struct{ /* ... */ }

  func NewRuns(st *store.Store, fs *files.Service, pub Publisher, log *slog.Logger) *Runs // (addition)
  // Start creates the run for a new version with only the probe stage pending.
  func (r *Runs) Start(ctx context.Context, tx pgx.Tx, nodeID, versionID uuid.UUID) error
  // AddStages registers further stages for a run (P05 calls it after probe, with the stages that apply to the media kind).
  func (r *Runs) AddStages(ctx context.Context, versionID uuid.UUID, stages map[string]StageState) error
  // SetStage updates one stage, recomputes Status (spec §10) and publishes pipeline.progress.
  func (r *Runs) SetStage(ctx context.Context, versionID uuid.UUID, stage string, state StageState, reason string) error
  func (r *Runs) Get(ctx context.Context, versionID uuid.UUID) (Run, bool, error)
  // AfterProbe lets a later plan react when probe finishes; P05 registers the function that plans the AI stages.
  func (r *Runs) AfterProbe(fn func(ctx context.Context, nodeID, versionID uuid.UUID, p Probe) error)
  // Collector exposes sfm_pipeline_runs{status}, read from the database at scrape time. (addition)
  func (r *Runs) Collector() prometheus.Collector

  // ProbePayload is the payload of a probe job. (addition)
  type ProbePayload struct {
  	NodeID    uuid.UUID `json:"node_id"`
  	VersionID uuid.UUID `json:"version_id"`
  }

  // NewVersionHook is what the composition root registers with files.OnVersionCreated: in the
  // transaction that makes v current it starts v's run and enqueues its probe job (kind "probe",
  // UniqueKey v.ID.String(), NodeID n.ID) at jobs.PriorityFrom(ctx, jobs.PriorityNormal). A version
  // that already has a run (an old version restored) is probed again only when its probe stage is
  // not done; its probe stage then goes back to pending. (addition)
  func (r *Runs) NewVersionHook(q *jobs.Queue) func(ctx context.Context, tx pgx.Tx, n files.Node, v files.Version) error

  // Backfill starts runs, with probe jobs at jobs.PriorityBackfill, for up to limit live files whose
  // current version has no run (files stored before this plan). It returns how many it started. (addition)
  func (r *Runs) Backfill(ctx context.Context, q *jobs.Queue, limit int) (started int, err error)

  type Artifacts struct{ /* ... */ }

  func NewArtifacts(st *store.Store) *Artifacts // (addition)
  // Put stores a JSON document for (version, kind), replacing any previous one. Documents larger
  // than 64 KiB, or holding a NUL character (jsonb rejects \u0000), are kept gzip-compressed in
  // artifacts.body; the rest in artifacts.doc as jsonb.
  func (a *Artifacts) Put(ctx context.Context, versionID uuid.UUID, kind string, doc any) error
  func (a *Artifacts) Get(ctx context.Context, versionID uuid.UUID, kind string, out any) (found bool, err error)

  const ArtifactProbe = "probe" // (addition)

  // kind "probe" — written by P02 (Task 9). Exactly the contract's shape; JSON keys are the field names.
  type Probe struct {
  	MediaKind  string // document | image | audio | video | archive | code | data | other
  	MIME       string
  	Extension  string // lowercase, without the dot
  	DurationMS *int64
  	Width      *int
  	Height     *int
  	Pages      *int
  	CapturedAt *time.Time
  	Latitude   *float64
  	Longitude  *float64
  	HasAudio   bool
  	HasVideo   bool
  	Extra      map[string]any // author, camera, codecs and other technical metadata
  }
  ```
  - Na coluna `pipeline_runs.stages` e no evento, cada estágio é `{"state": "...", "reason": "...", "updated_at": "<RFC 3339>"}`, com `reason` omitido quando vazio.
  - O evento é `events.Event{Type: "pipeline.progress", SpaceID: &<espaço do nó>, Data: {"node_id", "version_id", "status", "stages"}}`, publicado depois do `COMMIT`; o espaço vem de `files.Service.Node`. `Start` não publica (roda dentro da transação de outro).

- [ ] **Step 1: Write the failing tests**

`server/internal/pipeline/helpers_test.go`:

```go
package pipeline_test

type fakePublisher struct {
	mu     sync.Mutex
	events []events.Event
}

func (f *fakePublisher) Publish(e events.Event) { f.mu.Lock(); f.events = append(f.events, e); f.mu.Unlock() }

func (f *fakePublisher) all() []events.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.events)
}

type env struct {
	w    *filestest.World
	q    *jobs.Queue
	runs *pipeline.Runs
	arts *pipeline.Artifacts
	pub  *fakePublisher
	log  *slog.Logger
}

// newEnv builds the pipeline over a files world; with hook, new versions start runs.
func newEnv(t *testing.T, hook bool) *env {
	t.Helper()
	w := filestest.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := &env{w: w, pub: &fakePublisher{}, log: log, arts: pipeline.NewArtifacts(w.Store),
		q: jobs.New(w.Store, w.DSN, jobs.Options{PollInterval: 50 * time.Millisecond, BackoffBase: time.Millisecond,
			BackoffMax: 10 * time.Millisecond, Logger: log})}
	e.runs = pipeline.NewRuns(w.Store, w.Files, e.pub, log)
	if hook {
		w.Files.OnVersionCreated(e.runs.NewVersionHook(e.q))
	}
	return e
}

func rawConn(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(context.Background()) })
	return c
}

type probeJob struct {
	ID       uuid.UUID
	State    string
	Priority int32
	Payload  []byte
	NodeID   *uuid.UUID
}

// probeJobs lists the probe jobs of a version, oldest first.
func probeJobs(t *testing.T, dsn string, versionID uuid.UUID) []probeJob {
	t.Helper()
	rows, err := rawConn(t, dsn).Query(context.Background(),
		`SELECT id, state, priority, payload, node_id FROM jobs WHERE kind = 'probe' AND unique_key = $1 ORDER BY created_at`,
		versionID.String())
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[probeJob])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func ptr[T any](v T) *T { return &v }
```

`server/internal/pipeline/stages_test.go`:

```go
package pipeline_test

func TestComputeStatus(t *testing.T) {
	s := func(pairs ...string) map[string]pipeline.StageInfo {
		m := map[string]pipeline.StageInfo{}
		for i := 0; i < len(pairs); i += 2 {
			m[pairs[i]] = pipeline.StageInfo{State: pipeline.StageState(pairs[i+1])}
		}
		return m
	}
	cases := []struct {
		stages map[string]pipeline.StageInfo
		want   string
	}{
		{s("probe", "pending"), "processing"},
		{s("probe", "running"), "processing"},
		{s("probe", "done"), "ready"},
		{s("probe", "skipped"), "ready"},
		{s("probe", "done", "extract_text", "skipped", "analyze", "done"), "ready"},
		{s("probe", "done", "transcribe", "pending"), "processing"},
		{s("probe", "done", "analyze", "no_model", "extract_text", "running"), "processing"},
		{s("probe", "done", "describe", "waiting_model"), "partial"},
		{s("probe", "done", "analyze", "waiting_budget"), "partial"},
		{s("probe", "done", "analyze", "no_model"), "partial"},
		{s("probe", "failed"), "partial"},
	}
	for _, c := range cases {
		if got := pipeline.ComputeStatus(c.stages); got != c.want {
			t.Errorf("%v: got %s, want %s", c.stages, got, c.want)
		}
	}
}
```

`server/internal/pipeline/hook_test.go`:

```go
package pipeline_test

func TestNewVersionHookStartsRunAndEnqueuesProbe(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("hello"))
	run, ok, err := e.runs.Get(ctx, v.ID)
	if err != nil || !ok {
		t.Fatalf("Get = %v, %v", ok, err)
	}
	if run.NodeID != n.ID || run.VersionID != v.ID || run.Status != "processing" ||
		len(run.Stages) != 1 || run.Stages["probe"].State != pipeline.Pending || run.Stages["probe"].UpdatedAt.IsZero() {
		t.Errorf("run = %+v", run)
	}
	jobsFor := probeJobs(t, e.w.DSN, v.ID)
	if len(jobsFor) != 1 || jobsFor[0].State != "queued" || jobsFor[0].Priority != jobs.PriorityNormal ||
		jobsFor[0].NodeID == nil || *jobsFor[0].NodeID != n.ID {
		t.Fatalf("probe jobs = %+v", jobsFor)
	}
	var p pipeline.ProbePayload
	if err := json.Unmarshal(jobsFor[0].Payload, &p); err != nil || p.NodeID != n.ID || p.VersionID != v.ID {
		t.Errorf("payload = %s, %v", jobsFor[0].Payload, err)
	}
}

func TestNewVersionHookUsesContextPriority(t *testing.T) {
	e := newEnv(t, true)
	ctx := jobs.WithPriority(context.Background(), jobs.PriorityBackfill)
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "imported.txt", []byte("from an import"))
	if j := probeJobs(t, e.w.DSN, v.ID); len(j) != 1 || j[0].Priority != jobs.PriorityBackfill {
		t.Errorf("probe jobs = %+v, want one at backfill priority", j)
	}
}

func TestRestoredVersionIsProbedAgainOnlyWhenNeeded(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("hello"))
	c := rawConn(t, e.w.DSN)
	if _, err := c.Exec(ctx, "UPDATE jobs SET state = 'done' WHERE kind = 'probe' AND unique_key = $1", v.ID.String()); err != nil {
		t.Fatal(err)
	}
	hook := e.runs.NewVersionHook(e.q)
	runHook := func() {
		if err := e.w.Store.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error { return hook(ctx, tx, n, v) }); err != nil {
			t.Fatal(err)
		}
	}
	queued := func() (k int) {
		for _, j := range probeJobs(t, e.w.DSN, v.ID) {
			if j.State == "queued" {
				k++
			}
		}
		return k
	}
	if err := e.runs.SetStage(ctx, v.ID, pipeline.StageProbe, pipeline.Done, ""); err != nil {
		t.Fatal(err)
	}
	runHook()
	if queued() != 0 {
		t.Error("a version whose probe is done must not be probed again")
	}
	if err := e.runs.SetStage(ctx, v.ID, pipeline.StageProbe, pipeline.Failed, "boom"); err != nil {
		t.Fatal(err)
	}
	runHook()
	run, _, _ := e.runs.Get(ctx, v.ID)
	if queued() != 1 || run.Stages["probe"].State != pipeline.Pending {
		t.Errorf("queued = %d, probe stage = %+v; want a new probe", queued(), run.Stages["probe"])
	}
}

func TestBackfillStartsRunsForVersionsWithoutOne(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	_, a := e.w.PutFile(t, ctx, e.w.Root.ID, "old-1.txt", []byte("1"))
	_, b := e.w.PutFile(t, ctx, e.w.Root.ID, "old-2.txt", []byte("2"))
	trashed, c := e.w.PutFile(t, ctx, e.w.Root.ID, "gone.txt", []byte("3"))
	if _, err := rawConn(t, e.w.DSN).Exec(ctx, "UPDATE nodes SET trashed_at = now() WHERE id = $1", trashed.ID); err != nil {
		t.Fatal(err)
	}
	started, err := e.runs.Backfill(ctx, e.q, 10)
	if err != nil || started != 2 {
		t.Fatalf("Backfill = %d, %v; want 2", started, err)
	}
	for _, v := range []files.Version{a, b} {
		if j := probeJobs(t, e.w.DSN, v.ID); len(j) != 1 || j[0].Priority != jobs.PriorityBackfill {
			t.Errorf("version %s: probe jobs %+v", v.ID, j)
		}
	}
	if _, ok, _ := e.runs.Get(ctx, c.ID); ok {
		t.Error("a trashed file must not be backfilled")
	}
	if again, err := e.runs.Backfill(ctx, e.q, 10); err != nil || again != 0 {
		t.Errorf("second Backfill = %d, %v; want 0", again, err)
	}
}
```

`server/internal/pipeline/runs_test.go`:

```go
package pipeline_test

func TestSetStagePublishesProgress(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("hello"))
	if got := e.pub.all(); len(got) != 0 {
		t.Fatalf("Start must not publish: %+v", got)
	}
	if err := e.runs.SetStage(ctx, v.ID, pipeline.StageProbe, pipeline.Running, ""); err != nil {
		t.Fatal(err)
	}
	got := e.pub.all()
	if len(got) != 1 || got[0].Type != "pipeline.progress" || got[0].UserID != nil ||
		got[0].SpaceID == nil || *got[0].SpaceID != e.w.SpaceID {
		t.Fatalf("events = %+v", got)
	}
	raw, _ := json.Marshal(got[0].Data)
	var data struct {
		NodeID    uuid.UUID `json:"node_id"`
		VersionID uuid.UUID `json:"version_id"`
		Status    string    `json:"status"`
		Stages    map[string]map[string]any
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	probe := data.Stages["probe"]
	if data.NodeID != n.ID || data.VersionID != v.ID || data.Status != "processing" || probe["state"] != "running" || probe["updated_at"] == nil {
		t.Errorf("data = %s", raw)
	}
	if _, ok := probe["reason"]; ok {
		t.Errorf("empty reason must be omitted: %s", raw)
	}
}

func TestPartialCarriesTheReason(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "photo.jpg", []byte("not really"))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(e.runs.AddStages(ctx, v.ID, map[string]pipeline.StageState{pipeline.StageDescribe: pipeline.Pending}))
	must(e.runs.SetStage(ctx, v.ID, pipeline.StageProbe, pipeline.Done, ""))
	must(e.runs.SetStage(ctx, v.ID, pipeline.StageDescribe, pipeline.WaitingModel, "model:vision"))
	run, _, _ := e.runs.Get(ctx, v.ID)
	if run.Status != "partial" || run.Stages["describe"].Reason != "model:vision" {
		t.Errorf("run = %+v", run)
	}
}

func TestConcurrentSetStageLosesNothing(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "clip.mp4", []byte("video"))
	err := e.runs.AddStages(ctx, v.ID, map[string]pipeline.StageState{
		pipeline.StageExtractText: pipeline.Pending, pipeline.StageTranscribe: pipeline.Pending, pipeline.StageDescribe: pipeline.Skipped,
	})
	if err != nil {
		t.Fatal(err)
	}
	if run, _, _ := e.runs.Get(ctx, v.ID); run.Status != "processing" || len(run.Stages) != 4 {
		t.Fatalf("after AddStages: %+v", run)
	}
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for _, stage := range []string{pipeline.StageProbe, pipeline.StageExtractText, pipeline.StageTranscribe} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			if err := e.runs.SetStage(ctx, v.ID, stage, pipeline.Done, ""); err != nil {
				t.Error(err)
			}
		}()
	}
	close(gate)
	wg.Wait()
	run, _, _ := e.runs.Get(ctx, v.ID)
	for _, stage := range []string{"probe", "extract_text", "transcribe"} {
		if run.Stages[stage].State != pipeline.Done {
			t.Errorf("%s = %s: an update was lost", stage, run.Stages[stage].State)
		}
	}
	if run.Status != "ready" {
		t.Errorf("status = %s, want ready (describe is skipped)", run.Status)
	}
}

func TestSetStageWithoutRun(t *testing.T) {
	e := newEnv(t, true)
	err := e.runs.SetStage(context.Background(), uuid.Must(uuid.NewV7()), pipeline.StageProbe, pipeline.Done, "")
	if !errors.Is(err, pipeline.ErrNoRun) {
		t.Errorf("err = %v, want ErrNoRun", err)
	}
}

func TestRunsAndArtifactsGoAwayWithTheVersion(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	_, v1 := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("1"))
	e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("2"))
	_, v3 := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("3"))
	if err := e.arts.Put(ctx, v1.ID, pipeline.ArtifactProbe, pipeline.Probe{MediaKind: "document"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.w.Files.PruneVersions(ctx, 1, 100); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := e.runs.Get(ctx, v1.ID); ok {
		t.Error("the run of a pruned version survived")
	}
	var p pipeline.Probe
	if found, _ := e.arts.Get(ctx, v1.ID, pipeline.ArtifactProbe, &p); found {
		t.Error("the artifact of a pruned version survived")
	}
	if _, ok, _ := e.runs.Get(ctx, v3.ID); !ok {
		t.Error("the run of the current version is gone")
	}
}

func TestCollectorCountsRunsByStatus(t *testing.T) {
	e := newEnv(t, true)
	e.w.PutFile(t, context.Background(), e.w.Root.ID, "a.txt", []byte("1"))
	reg := metrics.New()
	reg.Registerer().MustRegister(e.runs.Collector())
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(rec.Body.String(), `sfm_pipeline_runs{status="processing"} 1`) {
		t.Errorf("metrics:\n%s", rec.Body.String())
	}
}
```

`server/internal/pipeline/artifacts_test.go`:

```go
package pipeline_test

func TestArtifactsRoundTrip(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "a.png", []byte("png"))
	c := rawConn(t, e.w.DSN)
	storage := func(kind string) (inline bool, size int64) {
		t.Helper()
		err := c.QueryRow(ctx, "SELECT doc IS NOT NULL AND body IS NULL, size FROM artifacts WHERE version_id = $1 AND kind = $2",
			v.ID, kind).Scan(&inline, &size)
		if err != nil {
			t.Fatal(err)
		}
		return inline, size
	}

	small := pipeline.Probe{MediaKind: "image", MIME: "image/png", Extension: "png", Width: ptr(10), Height: ptr(20),
		CapturedAt: ptr(time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)), Extra: map[string]any{"camera_make": "Acme"}}
	if err := e.arts.Put(ctx, v.ID, pipeline.ArtifactProbe, small); err != nil {
		t.Fatal(err)
	}
	var got pipeline.Probe
	if found, err := e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &got); err != nil || !found || !reflect.DeepEqual(got, small) {
		t.Errorf("Get = %v, %v, %+v", found, err, got)
	}
	if inline, _ := storage(pipeline.ArtifactProbe); !inline {
		t.Error("a small document must be stored as jsonb")
	}

	big := map[string]string{"text": strings.Repeat("x", 300_000)}
	if err := e.arts.Put(ctx, v.ID, "text", big); err != nil {
		t.Fatal(err)
	}
	var gotBig map[string]string
	if found, err := e.arts.Get(ctx, v.ID, "text", &gotBig); err != nil || !found || gotBig["text"] != big["text"] {
		t.Errorf("big document did not round-trip: %v, %v", found, err)
	}
	if inline, size := storage("text"); inline || size != int64(len(`{"text":""}`)+300_000) {
		t.Errorf("big document: inline=%v size=%d", inline, size)
	}

	nul := map[string]string{"text": "a\x00b"}
	if err := e.arts.Put(ctx, v.ID, "nul", nul); err != nil {
		t.Fatalf("a NUL character must not break Put: %v", err)
	}
	var gotNul map[string]string
	if _, err := e.arts.Get(ctx, v.ID, "nul", &gotNul); err != nil || gotNul["text"] != "a\x00b" {
		t.Errorf("NUL document = %q, %v", gotNul["text"], err)
	}

	if found, err := e.arts.Get(ctx, v.ID, "missing", &got); found || err != nil {
		t.Errorf("missing artifact: found=%v err=%v", found, err)
	}
	replacement := pipeline.Probe{MediaKind: "other"}
	if err := e.arts.Put(ctx, v.ID, pipeline.ArtifactProbe, replacement); err != nil {
		t.Fatal(err)
	}
	if _, _ = e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &got); got.MediaKind != "other" {
		t.Errorf("Put did not replace the document: %+v", got)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/pipeline/`
Expected: FAIL de compilação (o pacote `pipeline` não existe).

- [ ] **Step 3: Criar a migração e as consultas, e gerar**

`server/internal/store/migrations/00021_pipeline.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE pipeline_runs (
    version_id uuid PRIMARY KEY REFERENCES file_versions (id) ON DELETE CASCADE,
    node_id    uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    status     text NOT NULL CHECK (status IN ('processing', 'ready', 'partial')),
    -- {"<stage>": {"state": "...", "reason": "...", "updated_at": "<RFC 3339>"}}
    stages     jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX pipeline_runs_node_idx ON pipeline_runs (node_id);
CREATE INDEX pipeline_runs_status_idx ON pipeline_runs (status);

CREATE TABLE artifacts (
    version_id uuid NOT NULL REFERENCES file_versions (id) ON DELETE CASCADE,
    kind       text NOT NULL,
    -- Exactly one is set: doc (jsonb) for small documents, body (gzip of the JSON) for large ones
    -- and for documents with a NUL character, which jsonb rejects.
    doc        jsonb,
    body       bytea,
    size       bigint NOT NULL, -- bytes of the uncompressed JSON
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (version_id, kind),
    CHECK ((doc IS NULL) <> (body IS NULL))
);

-- +goose Down
DROP TABLE artifacts;
DROP TABLE pipeline_runs;
```

`server/internal/store/queries/pipeline.sql` (a Task 9 acrescenta uma consulta):

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: InsertPipelineRun :execrows
INSERT INTO pipeline_runs (version_id, node_id, status, stages)
VALUES (sqlc.arg(version_id), sqlc.arg(node_id), 'processing', sqlc.arg(stages))
ON CONFLICT (version_id) DO NOTHING;

-- name: GetPipelineRun :one
SELECT version_id, node_id, status, stages FROM pipeline_runs WHERE version_id = sqlc.arg(version_id);

-- name: LockPipelineRun :one
SELECT version_id, node_id, status, stages FROM pipeline_runs
WHERE version_id = sqlc.arg(version_id) FOR UPDATE;

-- name: UpdatePipelineRun :exec
UPDATE pipeline_runs SET status = sqlc.arg(status), stages = sqlc.arg(stages), updated_at = now()
WHERE version_id = sqlc.arg(version_id);

-- name: ListPipelineRuns :many
SELECT version_id, node_id, status, stages FROM pipeline_runs
WHERE version_id = ANY(sqlc.arg(version_ids)::uuid[]);

-- name: PipelineStatusCounts :many
SELECT status, count(*)::bigint AS runs FROM pipeline_runs GROUP BY status ORDER BY status;

-- name: UpsertArtifact :exec
INSERT INTO artifacts (version_id, kind, doc, body, size)
VALUES (sqlc.arg(version_id), sqlc.arg(kind), sqlc.narg(doc), sqlc.narg(body), sqlc.arg(size))
ON CONFLICT (version_id, kind)
DO UPDATE SET doc = EXCLUDED.doc, body = EXCLUDED.body, size = EXCLUDED.size, updated_at = now();

-- name: GetArtifact :one
SELECT doc, body FROM artifacts WHERE version_id = sqlc.arg(version_id) AND kind = sqlc.arg(kind);

-- name: CurrentVersionsWithoutRun :many
-- Live files whose current version has no pipeline run (stored before this plan, for example).
SELECT n.id AS node_id, n.current_version_id::uuid AS version_id
FROM nodes n
LEFT JOIN pipeline_runs r ON r.version_id = n.current_version_id
WHERE n.current_version_id IS NOT NULL AND n.trashed_at IS NULL AND r.version_id IS NULL
ORDER BY n.id
LIMIT sqlc.arg(max_rows);
```

Run: `make server-generate`
Expected: `pipeline.sql.go` com `InsertPipelineRun(...) (int64, error)`, `GetPipelineRun`, `LockPipelineRun`, `UpdatePipelineRun`, `ListPipelineRuns(ctx, versionIds []uuid.UUID)`, `PipelineStatusCounts`, `UpsertArtifact`, `GetArtifact` (linha `{Doc, Body []byte}`) e `CurrentVersionsWithoutRun(ctx, maxRows int32) ([]CurrentVersionsWithoutRunRow{NodeID, VersionID uuid.UUID}, error)`.

- [ ] **Step 4: Implement `stages.go`, `runs.go`, `artifacts.go` and `hook.go`**

Conforme as interfaces. O que a assinatura não fixa:

- `SetStage` e `AddStages` rodam em `st.InTx`: `LockPipelineRun` (sem linha → `ErrNoRun`), alteram o mapa, recalculam `ComputeStatus`, `UpdatePipelineRun`; depois do `COMMIT`, buscam o nó (`files.Service.Node`) e publicam. Um erro ao buscar o nó vai para o log em `Warn` e não desfaz nada.
- `Start` grava `{"probe": {"state": "pending", ...}}` com `InsertPipelineRun` sobre `db.New(tx)`. O gancho de `NewVersionHook` usa o mesmo caminho e, quando a linha já existia, `LockPipelineRun` na mesma transação para decidir se refaz o `probe`.
- `Backfill` lê `CurrentVersionsWithoutRun(limit)` e, para cada linha, numa transação própria, cria a execução e enfileira o `probe` com `jobs.PriorityBackfill`.
- `Artifacts.Put` codifica com `encoding/json`; vai para `doc` quando o JSON tem até 64 KiB e não contém `\u0000`; senão vai comprimido com `gzip` para `body`. `size` é o tamanho do JSON. `Get` lê o que estiver preenchido; `pgx.ErrNoRows` vira `found == false`.
- `Collector` emite `sfm_pipeline_runs{status}` para os três estados, com zero quando não há execuções no estado.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/pipeline/`
Expected: `ok`. Se `TestBackfillStartsRunsForVersionsWithoutOne` falhar por nome de coluna, ajuste o `UPDATE` do teste e a consulta ao que o item 9 de "A verificar no início" mostrou.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(pipeline): add pipeline runs, stage states, artifacts and the new-version hook"
```

---

### Task 7: O documento `probe` — tipo real, classificação e metadados técnicos

**Files:**
- Create: `server/internal/pipeline/detect.go` (`DetectType`, `MediaKind` e as tabelas), `server/internal/pipeline/exif.go`, `server/internal/pipeline/ffprobe.go`, `server/internal/pipeline/pdfinfo.go`, `server/internal/pipeline/inspect.go`
- Modify: `server/go.mod`, `server/go.sum`
- Test: `server/internal/pipeline/detect_test.go`, `server/internal/pipeline/inspect_test.go`, `server/internal/pipeline/parse_test.go` (pacote interno)

**Interfaces:**
- Consumes: `pipeline.Probe` (Task 6); `toolrun.Run`, `toolrun.Options`, `toolrun.ErrNotInstalled`, `toolrun.ExitError` (Task 2); `samples.*` e `exttool.Require` (Tasks 1 e 2); `mimetype.DetectFile` (v1.4.16); `imagemeta.Decode` (v1.1.2).
- Produces:
  ```go
  package pipeline

  // Inspection is what Inspect learned: the probe document plus what the thumbnailer needs.
  type Inspection struct {
  	Probe       Probe
  	Orientation int    // EXIF orientation 1..8 of an image; 0 when absent
  	Rotation    int    // display rotation of a video, degrees counter-clockwise: 0, 90, 180 or 270
  	ThumbSource string // "image", "video", "pdf", or "" when no thumbnail can be made
  }

  // Inspect learns what a local file is: its real type from its first bytes and its name, and its
  // technical metadata from EXIF (images, read in Go), ffprobe (audio, video, and images Go cannot
  // measure) and pdfinfo (PDF). A malformed file or a missing or failing tool never makes it fail:
  // what could not be read stays empty and the reason goes to Probe.Extra["probe_errors"]
  // ([]string, "<tool>: <reason>"). It fails only when path cannot be read or ctx is done.
  func Inspect(ctx context.Context, path, name string, tools toolrun.Options) (Inspection, error)

  // DetectType returns the real MIME type, without parameters, from the first bytes of path and
  // its extension (lowercase, no dot). An empty file is typed by its extension alone.
  func DetectType(path, ext string, size int64) (string, error)

  // MediaKind classifies into document, image, audio, video, archive, code, data or other (spec §10).
  func MediaKind(mime, ext string) string
  ```
  Chaves de `Probe.Extra`: imagens — `camera_make`, `camera_model`, `orientation` (int), `frames` (int, só quando > 1); áudio e vídeo — `format`, `video_codec`, `audio_codec`, `frame_rate` (float64), `sample_rate` (int), `channels` (int), `bit_rate` (int64), `rotation` (int, só quando ≠ 0), `title`, `artist`, `album`; PDF — `pdf_title`, `pdf_author`, `pdf_creator`, `pdf_producer`, `pdf_created` (texto ISO 8601), `encrypted` (bool); qualquer tipo — `probe_errors`.

- [ ] **Step 1: Write the failing tests**

`server/internal/pipeline/detect_test.go`:

```go
package pipeline_test

func writeTemp(t *testing.T, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func zipOf(t *testing.T, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, n := range names {
		f, err := w.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte("<x/>"))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func noise(n int) []byte {
	r := rand.New(rand.NewPCG(1, 2))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

func TestDetectTypeAndMediaKind(t *testing.T) {
	docx := zipOf(t, "[Content_Types].xml", "_rels/.rels", "word/document.xml")
	cases := []struct {
		name       string
		content    []byte
		mime, kind string
	}{
		{"photo.png", samples.PNG(8, 8), "image/png", "image"},
		{"photo.jpg", samples.JPEG(8, 8), "image/jpeg", "image"},
		{"photo.jpg.png", samples.JPEG(8, 8), "image/jpeg", "image"}, // the bytes win over the name
		{"fake.jpg", []byte("hello, I am text\n"), "text/plain", "document"},
		{"doc.pdf", samples.PDF(1, "t", "a"), "application/pdf", "document"},
		{"report.docx", docx, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "document"},
		{"a.zip", zipOf(t, "a.txt"), "application/zip", "archive"},
		{"main.go", []byte("package main\n\nfunc main() {}\n"), "text/x-go", "code"},
		{"run.sh", []byte("#!/bin/sh\necho hi\n"), "text/x-shellscript", "code"},
		{"conf.yaml", []byte("a: 1\nb: [2, 3]\n"), "application/yaml", "data"},
		{"t.csv", []byte("a,b\n1,2\n"), "text/csv", "data"},
		{"d.json", []byte(`{"a": 1}`), "application/json", "data"},
		{"readme.md", []byte("# Title\n\nText.\n"), "text/markdown", "document"},
		{"page.html", []byte("<!DOCTYPE html><html><body>x</body></html>"), "text/html", "document"},
		{"blob.bin", noise(4096), "application/octet-stream", "other"},
		{"damaged.docx", noise(4096), "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "document"},
		{"empty.txt", nil, "text/plain", "document"},
		{"empty.bin", nil, "application/octet-stream", "other"},
	}
	for _, c := range cases {
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(c.name), "."))
		mime, err := pipeline.DetectType(writeTemp(t, c.name, c.content), ext, int64(len(c.content)))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if kind := pipeline.MediaKind(mime, ext); mime != c.mime || kind != c.kind {
			t.Errorf("%s: got %s/%s, want %s/%s", c.name, mime, kind, c.mime, c.kind)
		}
	}
}
```

`server/internal/pipeline/inspect_test.go`:

```go
package pipeline_test

func inspect(t *testing.T, path, name string, tools toolrun.Options) pipeline.Inspection {
	t.Helper()
	ins, err := pipeline.Inspect(context.Background(), path, name, tools)
	if err != nil {
		t.Fatalf("Inspect(%s): %v", name, err)
	}
	return ins
}

func probeErrors(p pipeline.Probe) []string {
	errs, _ := p.Extra["probe_errors"].([]string)
	return errs
}

func near(p *float64, want float64) bool { return p != nil && math.Abs(*p-want) < 1e-4 }

func TestInspectTrustsContentOverExtension(t *testing.T) {
	ins := inspect(t, writeTemp(t, "holiday.mp4", samples.PNG(8, 6)), "Holiday.MP4", toolrun.Options{})
	p := ins.Probe
	if p.MediaKind != "image" || p.MIME != "image/png" || p.Extension != "mp4" || *p.Width != 8 || *p.Height != 6 ||
		ins.ThumbSource != "image" || len(probeErrors(p)) != 0 {
		t.Errorf("inspection = %+v, probe = %+v", ins, p)
	}
}

func TestInspectImageWithEXIF(t *testing.T) {
	jpg := samples.JPEGWithEXIF(120, 80, samples.EXIF{Orientation: 6, Make: "Acme", Model: "Cam 1",
		DateTimeOriginal: "2024:05:06 07:08:09", OffsetTimeOriginal: "-03:00", HasGPS: true, Latitude: -23.5505, Longitude: -46.6333})
	ins := inspect(t, writeTemp(t, "photo.jpg", jpg), "photo.jpg", toolrun.Options{})
	p := ins.Probe
	if p.MediaKind != "image" || p.MIME != "image/jpeg" || *p.Width != 80 || *p.Height != 120 || ins.Orientation != 6 {
		t.Errorf("probe = %+v, orientation %d", p, ins.Orientation)
	}
	if p.CapturedAt == nil || !p.CapturedAt.Equal(time.Date(2024, 5, 6, 10, 8, 9, 0, time.UTC)) {
		t.Errorf("captured at %v, want 2024-05-06T10:08:09Z", p.CapturedAt)
	}
	if !near(p.Latitude, -23.5505) || !near(p.Longitude, -46.6333) {
		t.Errorf("gps = %v, %v", p.Latitude, p.Longitude)
	}
	if p.Extra["camera_make"] != "Acme" || p.Extra["camera_model"] != "Cam 1" || p.Extra["orientation"] != 6 {
		t.Errorf("extra = %v", p.Extra)
	}
}

func TestInspectEXIFWithoutOffsetIsUTC(t *testing.T) {
	defer func(l *time.Location) { time.Local = l }(time.Local)
	time.Local = time.FixedZone("UTC-3", -3*3600) // a machine zone must not leak into the result
	jpg := samples.JPEGWithEXIF(16, 8, samples.EXIF{DateTimeOriginal: "2024:05:06 07:08:09"})
	p := inspect(t, writeTemp(t, "photo.jpg", jpg), "photo.jpg", toolrun.Options{}).Probe
	if p.CapturedAt == nil || !p.CapturedAt.Equal(time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)) {
		t.Errorf("captured at %v, want 2024-05-06T07:08:09Z", p.CapturedAt)
	}
	if p.Latitude != nil || p.Longitude != nil {
		t.Errorf("a photo without GPS got %v, %v", *p.Latitude, *p.Longitude)
	}
}

func TestInspectReportsDisplayedSize(t *testing.T) {
	for orientation, want := range map[int][2]int{1: {120, 80}, 3: {120, 80}, 5: {80, 120}, 8: {80, 120}} {
		jpg := samples.JPEGWithEXIF(120, 80, samples.EXIF{Orientation: orientation})
		p := inspect(t, writeTemp(t, "o.jpg", jpg), "o.jpg", toolrun.Options{}).Probe
		if *p.Width != want[0] || *p.Height != want[1] {
			t.Errorf("orientation %d: %dx%d, want %dx%d", orientation, *p.Width, *p.Height, want[0], want[1])
		}
	}
}

func TestInspectEmptyFile(t *testing.T) {
	p := inspect(t, writeTemp(t, "notes.txt", nil), "notes.txt", toolrun.Options{}).Probe
	if p.MediaKind != "document" || p.MIME != "text/plain" || len(probeErrors(p)) != 0 {
		t.Errorf("probe = %+v", p)
	}
}

func TestInspectVideo(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	v := samples.Video(t, t.TempDir(), "clip.mp4", samples.VideoOptions{Seconds: 2, Width: 160, Height: 90, Audio: true,
		CreationTime: "2024-05-06T07:08:09Z", Location: "+37.3349-122.0090/"})
	ins := inspect(t, v, "Clip.MP4", toolrun.Options{})
	p := ins.Probe
	if p.MediaKind != "video" || p.MIME != "video/mp4" || p.Extension != "mp4" || !p.HasVideo || !p.HasAudio ||
		*p.Width != 160 || *p.Height != 90 || ins.Rotation != 0 || ins.ThumbSource != "video" {
		t.Errorf("inspection = %+v, probe = %+v", ins, p)
	}
	if p.DurationMS == nil || *p.DurationMS < 1900 || *p.DurationMS > 2100 {
		t.Errorf("duration = %v", p.DurationMS)
	}
	if p.CapturedAt == nil || !p.CapturedAt.Equal(time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)) {
		t.Errorf("captured at %v", p.CapturedAt)
	}
	if !near(p.Latitude, 37.3349) || !near(p.Longitude, -122.009) {
		t.Errorf("gps = %v, %v", p.Latitude, p.Longitude)
	}
	if p.Extra["video_codec"] != "mpeg4" || p.Extra["audio_codec"] != "aac" {
		t.Errorf("extra = %v", p.Extra)
	}
}

func TestInspectRotatedVideoReportsDisplayedSize(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	for _, r := range []int{90, 270} {
		v := samples.Video(t, dir, fmt.Sprintf("r%d.mp4", r), samples.VideoOptions{Seconds: 1, Width: 160, Height: 90, Rotation: r})
		ins := inspect(t, v, "r.mp4", toolrun.Options{})
		if ins.Rotation != r || *ins.Probe.Width != 90 || *ins.Probe.Height != 160 || ins.Probe.Extra["rotation"] != r {
			t.Errorf("rotation %d: inspection %+v, size %dx%d", r, ins, *ins.Probe.Width, *ins.Probe.Height)
		}
	}
}

func TestInspectAudio(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	p := inspect(t, samples.Audio(t, dir, "tone.wav", 2), "tone.wav", toolrun.Options{}).Probe
	if p.MediaKind != "audio" || p.MIME != "audio/wav" || !p.HasAudio || p.HasVideo || p.Width != nil ||
		p.DurationMS == nil || *p.DurationMS != 2000 {
		t.Errorf("wav probe = %+v", p)
	}
	mkv := inspect(t, samples.Audio(t, dir, "song.mkv", 1), "song.mkv", toolrun.Options{})
	if mkv.Probe.MediaKind != "audio" || mkv.ThumbSource != "" {
		t.Errorf("audio-only Matroska = %+v (its bytes say video/matroska; the streams say audio)", mkv)
	}
}

func TestInspectPDF(t *testing.T) {
	exttool.Require(t, "pdfinfo")
	ins := inspect(t, writeTemp(t, "doc.pdf", samples.PDF(3, "Sample title", "Sample author")), "doc.pdf", toolrun.Options{})
	p := ins.Probe
	if p.MediaKind != "document" || p.MIME != "application/pdf" || p.Pages == nil || *p.Pages != 3 || ins.ThumbSource != "pdf" {
		t.Errorf("inspection = %+v, probe = %+v", ins, p)
	}
	if p.Extra["pdf_title"] != "Sample title" || p.Extra["pdf_author"] != "Sample author" || p.Extra["encrypted"] != false {
		t.Errorf("extra = %v", p.Extra)
	}
}

func TestInspectCorruptMediaIsBestEffort(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe", "pdfinfo")
	dir := t.TempDir()
	full, err := os.ReadFile(samples.Video(t, dir, "full.mp4", samples.VideoOptions{Seconds: 4}))
	if err != nil {
		t.Fatal(err)
	}
	ins := inspect(t, writeTemp(t, "clip.mp4", full[:len(full)/2]), "clip.mp4", toolrun.Options{})
	if p := ins.Probe; p.MediaKind != "video" || p.MIME != "video/mp4" || p.DurationMS != nil || ins.ThumbSource != "" ||
		len(probeErrors(p)) != 1 || !strings.HasPrefix(probeErrors(p)[0], "ffprobe: ") {
		t.Errorf("truncated video: %+v", ins)
	}
	ins = inspect(t, writeTemp(t, "broken.pdf", []byte("%PDF-1.4\nthis is not a real PDF\n")), "broken.pdf", toolrun.Options{})
	if p := ins.Probe; p.MediaKind != "document" || p.Pages != nil || ins.ThumbSource != "" ||
		len(probeErrors(p)) != 1 || !strings.HasPrefix(probeErrors(p)[0], "pdfinfo: ") {
		t.Errorf("broken PDF: %+v", ins)
	}
}

func TestInspectWithoutTools(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	v := samples.Video(t, t.TempDir(), "clip.mp4", samples.VideoOptions{Seconds: 1})
	t.Setenv("PATH", t.TempDir())
	ins := inspect(t, v, "clip.mp4", toolrun.Options{})
	if errs := probeErrors(ins.Probe); ins.Probe.MediaKind != "video" || ins.ThumbSource != "" ||
		!slices.Equal(errs, []string{"ffprobe: not installed"}) {
		t.Errorf("inspection = %+v, errors %q", ins, errs)
	}
}

func TestInspectSurvivesToolTimeout(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	mp4 := writeTemp(t, "clip.mp4", append([]byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isomiso2mp41"), make([]byte, 64)...))
	start := time.Now()
	ins := inspect(t, mp4, "clip.mp4", toolrun.Options{Timeout: 300 * time.Millisecond})
	if time.Since(start) > 3*time.Second {
		t.Errorf("Inspect took %v with a hanging ffprobe", time.Since(start))
	}
	if errs := probeErrors(ins.Probe); !slices.Equal(errs, []string{"ffprobe: timed out"}) {
		t.Errorf("errors = %q", errs)
	}
}
```

`server/internal/pipeline/parse_test.go` (pacote interno; a saída é a do ffprobe 9.0.1 de "Fatos verificados", com um fluxo de capa e uma tag em maiúsculas acrescentados):

```go
package pipeline

const ffprobeRotated = `{"streams":[
 {"codec_type":"video","codec_name":"mpeg4","width":120,"height":80,"avg_frame_rate":"10/1",
  "disposition":{"attached_pic":0},"side_data_list":[{"side_data_type":"Display Matrix","rotation":-90}]},
 {"codec_type":"audio","codec_name":"aac","sample_rate":"44100","channels":1,"avg_frame_rate":"0/0","disposition":{"attached_pic":0}},
 {"codec_type":"video","codec_name":"mjpeg","width":600,"height":600,"disposition":{"attached_pic":1}}],
 "format":{"format_name":"mov,mp4,m4a,3gp,3g2,mj2","duration":"2.000000","bit_rate":"87492",
  "tags":{"creation_time":"2024-05-06T07:08:09.000000Z","location":"+37.3349-122.0090/","TITLE":"Clip"}}}`

func TestParseFFprobe(t *testing.T) {
	m, err := parseFFprobe([]byte(ffprobeRotated))
	if err != nil {
		t.Fatal(err)
	}
	if *m.DurationMS != 2000 || *m.Width != 80 || *m.Height != 120 || m.Rotation != 270 || !m.HasVideo || !m.HasAudio {
		t.Errorf("media = %+v", m)
	}
	if !m.CapturedAt.Equal(time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)) || math.Abs(*m.Latitude-37.3349) > 1e-6 || math.Abs(*m.Longitude+122.009) > 1e-6 {
		t.Errorf("when/where = %v %v %v", m.CapturedAt, *m.Latitude, *m.Longitude)
	}
	want := map[string]any{"format": "mov,mp4,m4a,3gp,3g2,mj2", "video_codec": "mpeg4", "audio_codec": "aac", "frame_rate": 10.0,
		"sample_rate": 44100, "channels": 1, "bit_rate": int64(87492), "rotation": 270, "title": "Clip"}
	if !reflect.DeepEqual(m.Extra, want) {
		t.Errorf("extra = %#v\nwant    %#v", m.Extra, want)
	}
	if _, err := parseFFprobe([]byte(`{}`)); err != nil {
		t.Errorf("empty output must parse: %v", err)
	}
}

const pdfinfoOutput = `Title:           Sample title
Author:          Sample author
CreationDate:    2024-05-06T07:08:09Z
Tagged:          no
UserProperties:  no
Suspects:        no
Form:            none
JavaScript:      no
Pages:           3
Encrypted:       no
Page size:       612 x 792 pts (letter)
Page rot:        0
File size:       1251 bytes
Optimized:       no
PDF version:     1.4
`

func TestParsePDFInfo(t *testing.T) {
	got := parsePDFInfo(pdfinfoOutput)
	want := pdfInfo{Pages: 3, Title: "Sample title", Author: "Sample author", Created: "2024-05-06T07:08:09Z"}
	if got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if enc := parsePDFInfo("Pages: 1\nEncrypted:       yes (print:yes copy:no change:no addNotes:no algorithm:AES)\n"); !enc.Encrypted || enc.Pages != 1 {
		t.Errorf("encrypted = %+v", enc)
	}
}

func TestParseISO6709(t *testing.T) {
	cases := []struct {
		in       string
		lat, lon float64
		ok       bool
	}{
		{"+37.3349-122.0090/", 37.3349, -122.009, true},
		{"-23.5505-046.6333+760.000/", -23.5505, -46.6333, true},
		{"+48.8577+002.2950/", 48.8577, 2.295, true},
		{"somewhere", 0, 0, false},
		{"+91.0000+000.0000/", 0, 0, false},
	}
	for _, c := range cases {
		lat, lon, ok := parseISO6709(c.in)
		if ok != c.ok || (ok && (math.Abs(lat-c.lat) > 1e-6 || math.Abs(lon-c.lon) > 1e-6)) {
			t.Errorf("%q: %v %v %v", c.in, lat, lon, ok)
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/pipeline/`
Expected: FAIL de compilação (`DetectType`, `MediaKind`, `Inspect`, `parseFFprobe`, `parsePDFInfo`, `parseISO6709` não existem).

- [ ] **Step 3: Fixar as bibliotecas**

```bash
cd server
go get github.com/gabriel-vasile/mimetype@v1.4.16 github.com/bep/imagemeta@v1.1.2
```

Expected: as duas no `go.mod`; `make server-license-check` continua sem saída.

- [ ] **Step 4: Implement `detect.go`**

`DetectType`: com `size == 0`, o MIME é o da extensão (tabela abaixo) ou `application/octet-stream`. Senão, `mimetype.DetectFile(path)` sem parâmetros (`mime.ParseMediaType`). Se o resultado for genérico, a extensão o refina, desde que o MIME da extensão seja da mesma família:

| Detectado pelo conteúdo | Refinado pela extensão quando o MIME dela é… |
|---|---|
| `application/octet-stream` | qualquer um da tabela |
| `text/plain` | textual: `text/*`, `application/json`, `application/xml`, `application/yaml`, `application/toml`, `application/sql`, `message/rfc822` |
| `application/zip` | um formato sobre zip: os três OOXML, os três ODF, `application/epub+zip`, `application/java-archive`, `application/vnd.android.package-archive` |
| `application/x-ole-storage` | `application/msword`, `application/vnd.ms-excel`, `application/vnd.ms-powerpoint`, `application/vnd.ms-outlook` |
| `text/xml`, `application/xml` | `image/svg+xml`, `application/gpx+xml`, `application/vnd.google-earth.kml+xml` |

Fora desses, vale o conteúdo. A tabela de extensões (é dado, não algoritmo; escreva-a como um `map[string]string`):

```
txt text log → text/plain          md markdown → text/markdown       csv → text/csv
tsv → text/tab-separated-values    json → application/json           geojson → application/geo+json
xml → application/xml              yaml yml → application/yaml       toml → application/toml
html htm → text/html               rtf → text/rtf                    eml → message/rfc822
msg → application/vnd.ms-outlook   pdf → application/pdf             doc → application/msword
xls → application/vnd.ms-excel     ppt → application/vnd.ms-powerpoint
docx → application/vnd.openxmlformats-officedocument.wordprocessingml.document
xlsx → application/vnd.openxmlformats-officedocument.spreadsheetml.sheet
pptx → application/vnd.openxmlformats-officedocument.presentationml.presentation
odt → application/vnd.oasis.opendocument.text    ods → application/vnd.oasis.opendocument.spreadsheet
odp → application/vnd.oasis.opendocument.presentation    epub → application/epub+zip
zip → application/zip   gz tgz → application/gzip   tar → application/x-tar   7z → application/x-7z-compressed
rar → application/vnd.rar   bz2 → application/x-bzip2   xz → application/x-xz   zst → application/zstd
iso → application/x-iso9660-image   jar → application/java-archive   apk → application/vnd.android.package-archive
dmg → application/x-apple-diskimage   sqlite db → application/vnd.sqlite3   parquet → application/vnd.apache.parquet
gpx → application/gpx+xml   kml → application/vnd.google-earth.kml+xml
jpg jpeg → image/jpeg   png → image/png   gif → image/gif   webp → image/webp   heic → image/heic   heif → image/heif
avif → image/avif   tif tiff → image/tiff   bmp → image/bmp   svg → image/svg+xml
mp4 m4v → video/mp4   mov → video/quicktime   mkv → video/x-matroska   webm → video/webm   avi → video/x-msvideo
mp3 → audio/mpeg   m4a → audio/mp4   wav → audio/wav   flac → audio/flac   ogg oga → audio/ogg   opus → audio/opus   aac → audio/aac
go → text/x-go   py → text/x-python   js mjs → text/javascript   ts tsx → text/x-typescript   jsx → text/javascript
java → text/x-java   kt → text/x-kotlin   swift → text/x-swift   c h → text/x-c   cc cpp hpp → text/x-c++
cs → text/x-csharp   rb → text/x-ruby   php → text/x-php   rs → text/x-rust   sh bash zsh → text/x-shellscript
ps1 → text/x-powershell   sql → application/sql   css → text/css   scss → text/x-scss   dart → text/x-dart
lua → text/x-lua   r → text/x-r   scala → text/x-scala   vue → text/x-vue
```

`MediaKind`, na ordem: `image/*` → `image`; `video/*` → `video`; `audio/*` → `audio`; MIME de documento (`application/pdf`, os três OOXML, os três ODF, `application/msword`, `application/vnd.ms-excel`, `application/vnd.ms-powerpoint`, `application/vnd.ms-outlook`, `text/rtf`, `application/rtf`, `application/epub+zip`, `text/html`, `text/markdown`, `message/rfc822`) → `document`; MIME de arquivo compactado (`application/zip`, `gzip`, `x-tar`, `x-7z-compressed`, `vnd.rar`, `x-rar-compressed`, `x-bzip2`, `x-xz`, `zstd`, `x-iso9660-image`, `java-archive`, `vnd.android.package-archive`, `x-apple-diskimage`) → `archive`; MIME de dados (`text/csv`, `text/tab-separated-values`, `application/json`, `application/geo+json`, `application/xml`, `text/xml`, `application/yaml`, `application/toml`, `application/vnd.sqlite3`, `application/x-sqlite3`, `application/vnd.apache.parquet`, `application/gpx+xml`, `application/vnd.google-earth.kml+xml`) → `data`; `text/x-*`, `text/javascript`, `text/css`, `application/sql`, `application/javascript` → `code`; `text/plain` → `document`; o resto → `other`.

- [ ] **Step 5: Implement `exif.go`, `ffprobe.go`, `pdfinfo.go` and `inspect.go`**

Assinaturas internas que os testes usam:

```go
type mediaInfo struct {
	DurationMS          *int64
	Width, Height       *int // as displayed (swapped for 90 and 270)
	Rotation            int  // 0, 90, 180 or 270, counter-clockwise
	HasAudio, HasVideo  bool // attached pictures (cover art) are not video
	CapturedAt          *time.Time
	Latitude, Longitude *float64
	Extra               map[string]any
}

func parseFFprobe(raw []byte) (mediaInfo, error)

type pdfInfo struct {
	Pages                                   int
	Title, Author, Creator, Producer, Created string
	Encrypted                               bool
}

func parsePDFInfo(out string) pdfInfo
func parseISO6709(s string) (lat, lon float64, ok bool)
```

O que a assinatura não fixa:

- `exif.go`: `imagemeta.Decode` com o formato vindo do MIME (`image/jpeg` → `JPEG`, `image/png` → `PNG`, `image/tiff` → `TIFF`, `image/webp` → `WebP`, `image/heic` e `image/heif` → `HEIF`, `image/avif` → `AVIF`, `image/gif` → `GIF` só com `CONFIG`), `Sources: EXIF | CONFIG`, `ShouldHandleTag` sempre `true`, `Timeout: 10 * time.Second`. A data vem de `DateTimeOriginal` (`2006:01:02 15:04:05`) mais `OffsetTimeOriginal` quando existe; **sem deslocamento, é UTC** (nunca `GetDateTime`, que usa o fuso da máquina). A posição vem de `GetLatLong` só se a tag `GPSLatitude` existir. Orientações 5 a 8 trocam largura e altura.
- Imagens que o imagemeta não mede (BMP e outras) usam o `ffprobe` só para as dimensões; SVG não chama ferramenta nenhuma.
- `ffprobe.go`: `ffprobe -v error -print_format json -show_format -show_streams file:<caminho absoluto>`, por `toolrun.Run` com as opções recebidas. Duração em ms arredondada de `format.duration`; dimensões do primeiro fluxo de vídeo sem `attached_pic`; rotação do `side_data_list` normalizada para 0–359 (`-90` → `270`); tags procuradas sem diferenciar maiúsculas, primeiro em `format.tags`, depois no fluxo; `creation_time` em RFC 3339 com frações; posição de `location` ou de `com.apple.quicktime.location.ISO6709`. Áudio ou vídeo: `HasVideo` → `video`, senão `HasAudio` → `audio`, senão fica a classificação do MIME.
- `pdfinfo.go`: `pdfinfo -isodates <caminho absoluto>`; linhas `Chave: valor`; `Encrypted` é verdadeiro quando o valor começa com `yes`.
- `parseISO6709`: `^([+-]\d+(?:\.\d+)?)([+-]\d+(?:\.\d+)?)`; latitude fora de ±90 ou longitude fora de ±180 é inválida.
- Motivos em `probe_errors`: `<ferramenta>: not installed` (`ErrNotInstalled`), `<ferramenta>: timed out` (`ExitError.TimedOut`), senão `<ferramenta>: ` e a última linha não vazia do `stderr` (até 200 caracteres), com o caminho absoluto do arquivo (e `file:<caminho>`) trocado pelo nome do arquivo, para o caminho interno do blob nunca ir para o artefato. Um `pdfinfo` que sai com 0 mas sem `Pages` positivo conta como `pdfinfo: no pages`. O `ThumbSource` é `image` para imagens, `video` quando há fluxo de vídeo, `pdf` quando o `pdfinfo` leu páginas; senão vazio.

- [ ] **Step 6: Run tests to verify they pass**

Run: `cd server && go mod tidy && go test -race -count=1 ./internal/pipeline/`
Expected: `ok`. Sem `ffmpeg`, `ffprobe` ou `pdfinfo` na máquina, os testes que pedem essas ferramentas aparecem como `SKIP` (no CI eles rodam, com `SFM_TEST_REQUIRE_TOOLS=1`). Se o formato do `pdfinfo` diferir (item 21 de "A verificar no início"), ajuste `pdfinfoOutput` ao real antes de mexer no código.

- [ ] **Step 7: Commit**

```bash
git add -A
git commit -s -m "feat(pipeline): detect real file types and read technical metadata without AI"
```

---

### Task 8: Miniaturas (`thumbs`)

**Files:**
- Create: `server/internal/thumbs/store.go` (`Store`, `NewStore`, `Path`, `Has`, `Open`, `Sweep`, `ValidSize`), `server/internal/thumbs/make.go` (`Make` e os grafos de filtro)
- Test: `server/internal/thumbs/store_test.go`, `server/internal/thumbs/make_test.go`

**Interfaces:**
- Consumes: `toolrun.Run`, `toolrun.Options`, `toolrun.ExitError` (Task 2); `samples.*`, `exttool.Require` (Tasks 1 e 2).
- Produces:
  ```go
  package thumbs

  const (
  	Small = 256  // longest side, pixels
  	Large = 1024
  )

  var Sizes = [2]int{Small, Large}

  const (
  	FromImage = "image" // the same strings as pipeline.Inspection.ThumbSource
  	FromVideo = "video"
  	FromPDF   = "pdf"
  )

  // Source describes where the thumbnails of one blob come from.
  type Source struct {
  	Path        string        // a local copy of the blob
  	Kind        string        // FromImage, FromVideo or FromPDF
  	Orientation int           // EXIF orientation 1..8 of an image; 0 or 1 is upright
  	Rotation    int           // video display rotation, degrees counter-clockwise: 0, 90, 180 or 270
  	At          time.Duration // video frame position; when no frame comes out there, the first frame is used
  }

  type Store struct{ /* ... */ }

  // NewStore keeps thumbnails under root (the composition root passes <SFM_DATA_DIR>/thumbs).
  func NewStore(root string, tools toolrun.Options) *Store
  func ValidSize(size int) bool
  // Path is <root>/<sha[0:2]>/<sha>/<size>.jpg, or "" for anything but 64 lowercase hex digits and a valid size.
  func (s *Store) Path(sha256 string, size int) string
  // Has reports whether both sizes exist.
  func (s *Store) Has(sha256 string) bool
  // Make renders both sizes as JPEG and publishes them together (one directory rename): either
  // both appear or neither. It does nothing when Has is already true.
  func (s *Store) Make(ctx context.Context, sha256 string, src Source) error
  // Open opens one thumbnail; errors.Is(err, os.ErrNotExist) when there is none.
  func (s *Store) Open(sha256 string, size int) (*os.File, error)
  // Sweep removes the thumbnails of every blob for which exists is false, and temporary
  // directories older than an hour. It returns how many blobs' thumbnails it removed.
  func (s *Store) Sweep(ctx context.Context, exists func(ctx context.Context, sha256 string) (bool, error)) (removed int, err error)
  ```
  Filtros de orientação EXIF (com `-noautorotate`): 2 `hflip`, 3 `hflip,vflip`, 4 `vflip`, 5 `transpose=0`, 6 `transpose=1`, 7 `transpose=3`, 8 `transpose=2`. Filtros de rotação de vídeo: 90 `transpose=2`, 180 `hflip,vflip`, 270 `transpose=1`. Os dois mapas e o grafo do Step 3 são os de "Fatos verificados".

- [ ] **Step 1: Write the failing tests**

`server/internal/thumbs/make_test.go`:

```go
package thumbs_test

func newStore(t *testing.T) *thumbs.Store { return thumbs.NewStore(t.TempDir(), toolrun.Options{}) }

func key(i int) string { return fmt.Sprintf("%064x", i) }

func srcFile(t *testing.T, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func corners(t *testing.T, s *thumbs.Store, sha string, size int) (int, int, [4]string) {
	t.Helper()
	b, err := os.ReadFile(s.Path(sha, size))
	if err != nil {
		t.Fatal(err)
	}
	return samples.Corners(t, b)
}

var quad = [4]string{"red", "green", "blue", "white"}

func TestImageThumbnailSizesNeverEnlarge(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	cases := []struct{ w, h, sw, sh, lw, lh int }{
		{3000, 2000, 256, 171, 1024, 683},
		{1023, 577, 256, 144, 1023, 577},
		{40, 20, 40, 20, 40, 20},
	}
	s := newStore(t)
	for i, c := range cases {
		k := key(i + 1)
		if err := s.Make(context.Background(), k, thumbs.Source{Path: srcFile(t, "p.png", samples.PNG(c.w, c.h)), Kind: thumbs.FromImage}); err != nil {
			t.Fatal(err)
		}
		if w, h, col := corners(t, s, k, thumbs.Small); w != c.sw || h != c.sh || col != quad {
			t.Errorf("%dx%d small: %dx%d %v", c.w, c.h, w, h, col)
		}
		if w, h, col := corners(t, s, k, thumbs.Large); w != c.lw || h != c.lh || col != quad {
			t.Errorf("%dx%d large: %dx%d %v", c.w, c.h, w, h, col)
		}
	}
}

// What a viewer shows for each EXIF orientation of the stored quadrant picture.
var orientationCorners = map[int][4]string{
	1: {"red", "green", "blue", "white"}, 2: {"green", "red", "white", "blue"},
	3: {"white", "blue", "green", "red"}, 4: {"blue", "white", "red", "green"},
	5: {"red", "blue", "green", "white"}, 6: {"blue", "red", "white", "green"},
	7: {"white", "green", "blue", "red"}, 8: {"green", "white", "red", "blue"},
}

func TestImageThumbnailHonoursEXIFOrientation(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	s := newStore(t)
	for o := 1; o <= 8; o++ {
		jpg := samples.JPEGWithEXIF(120, 80, samples.EXIF{Orientation: o})
		if err := s.Make(context.Background(), key(o), thumbs.Source{Path: srcFile(t, "o.jpg", jpg), Kind: thumbs.FromImage, Orientation: o}); err != nil {
			t.Fatal(err)
		}
		w, h, col := corners(t, s, key(o), thumbs.Small)
		wantW, wantH := 120, 80
		if o >= 5 {
			wantW, wantH = 80, 120
		}
		if col != orientationCorners[o] || w != wantW || h != wantH {
			t.Errorf("orientation %d: %dx%d %v, want %dx%d %v", o, w, h, col, wantW, wantH, orientationCorners[o])
		}
	}
}

func TestTransparentImageIsFlattenedOnWhite(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	s := newStore(t)
	if err := s.Make(context.Background(), key(1), thumbs.Source{Path: srcFile(t, "a.png", samples.TransparentPNG(120, 80)), Kind: thumbs.FromImage}); err != nil {
		t.Fatal(err)
	}
	if _, _, col := corners(t, s, key(1), thumbs.Small); col != [4]string{"red", "white", "white", "white"} {
		t.Errorf("corners = %v", col)
	}
}

func TestVideoThumbnailHonoursRotation(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	want := map[int][4]string{
		0: {"red", "green", "blue", "white"}, 90: {"green", "white", "red", "blue"},
		180: {"white", "blue", "green", "red"}, 270: {"blue", "red", "white", "green"},
	}
	s, dir := newStore(t), t.TempDir()
	for r, wantCorners := range want {
		v := samples.Video(t, dir, fmt.Sprintf("r%d.mp4", r), samples.VideoOptions{Seconds: 2, Width: 160, Height: 90, Rotation: r})
		if err := s.Make(context.Background(), key(r+1), thumbs.Source{Path: v, Kind: thumbs.FromVideo, Rotation: r, At: 500 * time.Millisecond}); err != nil {
			t.Fatal(err)
		}
		w, h, col := corners(t, s, key(r+1), thumbs.Small)
		wantW, wantH := 160, 90
		if r == 90 || r == 270 {
			wantW, wantH = 90, 160
		}
		if col != wantCorners || w != wantW || h != wantH {
			t.Errorf("rotation %d: %dx%d %v", r, w, h, col)
		}
	}
}

func TestVideoThumbnailFallsBackToTheFirstFrame(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	s := newStore(t)
	v := samples.Video(t, t.TempDir(), "short.mp4", samples.VideoOptions{Seconds: 1})
	if err := s.Make(context.Background(), key(1), thumbs.Source{Path: v, Kind: thumbs.FromVideo, At: 10 * time.Second}); err != nil {
		t.Fatalf("a position past the end must fall back to the first frame: %v", err)
	}
	if !s.Has(key(1)) {
		t.Error("no thumbnail")
	}
}

func TestPDFThumbnailRendersAPage(t *testing.T) {
	exttool.Require(t, "ffmpeg", "pdftoppm")
	s := newStore(t)
	if err := s.Make(context.Background(), key(1), thumbs.Source{Path: srcFile(t, "doc.pdf", samples.PDF(3, "t", "a")), Kind: thumbs.FromPDF}); err != nil {
		t.Fatal(err)
	}
	white := [4]string{"white", "white", "white", "white"}
	if w, h, col := corners(t, s, key(1), thumbs.Large); h != 1024 || w < 790 || w > 792 || col != white {
		t.Errorf("large: %dx%d %v (US Letter scaled to 1024 high)", w, h, col)
	}
	if w, h, _ := corners(t, s, key(1), thumbs.Small); h != 256 || w < 197 || w > 199 {
		t.Errorf("small: %dx%d", w, h)
	}
}
```

`server/internal/thumbs/store_test.go`:

```go
package thumbs_test

func TestMakeIsIdempotentAndLeavesNoTemporaryFiles(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	root := t.TempDir()
	s := thumbs.NewStore(root, toolrun.Options{})
	src := thumbs.Source{Path: srcFile(t, "p.png", samples.PNG(64, 64)), Kind: thumbs.FromImage}
	if err := s.Make(context.Background(), key(1), src); err != nil {
		t.Fatal(err)
	}
	first, err := os.Stat(s.Path(key(1), thumbs.Small))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, key(1)[:2], key(1), "256.jpg"); s.Path(key(1), thumbs.Small) != want {
		t.Errorf("path = %s, want %s", s.Path(key(1), thumbs.Small), want)
	}
	if err := s.Make(context.Background(), key(1), src); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.Stat(s.Path(key(1), thumbs.Small)); !again.ModTime().Equal(first.ModTime()) {
		t.Error("the second Make rewrote an existing thumbnail")
	}
	entries, _ := os.ReadDir(filepath.Join(root, key(1)[:2]))
	if len(entries) != 1 || entries[0].Name() != key(1) {
		t.Errorf("left behind: %v", entries)
	}
}

func TestFailedMakeLeavesNothing(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	root := t.TempDir()
	s := thumbs.NewStore(root, toolrun.Options{})
	err := s.Make(context.Background(), key(1), thumbs.Source{Path: srcFile(t, "bad.png", []byte("not an image")), Kind: thumbs.FromImage})
	var ee *toolrun.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("err = %v, want *toolrun.ExitError", err)
	}
	if s.Has(key(1)) {
		t.Error("Has after a failed Make")
	}
	if entries, _ := os.ReadDir(filepath.Join(root, key(1)[:2])); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

func TestInvalidKeysAndSizesAreRejected(t *testing.T) {
	s := newStore(t)
	for _, bad := range []string{"", "../../etc/passwd", strings.Repeat("g", 64), strings.Repeat("A", 64), key(1)[:63]} {
		if p := s.Path(bad, thumbs.Small); p != "" {
			t.Errorf("Path(%q) = %q", bad, p)
		}
		if err := s.Make(context.Background(), bad, thumbs.Source{Kind: thumbs.FromImage}); err == nil {
			t.Errorf("Make(%q) succeeded", bad)
		}
	}
	if s.Path(key(1), 300) != "" || thumbs.ValidSize(300) || !thumbs.ValidSize(thumbs.Large) {
		t.Error("only 256 and 1024 are valid sizes")
	}
	if _, err := s.Open(key(1), thumbs.Small); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Open of a missing thumbnail = %v", err)
	}
}

func TestSweepRemovesThumbnailsOfDeletedBlobs(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	s := newStore(t)
	for _, k := range []string{key(1), key(2)} {
		if err := s.Make(context.Background(), k, thumbs.Source{Path: srcFile(t, "p.png", samples.PNG(32, 32)), Kind: thumbs.FromImage}); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := s.Sweep(context.Background(), func(_ context.Context, sha string) (bool, error) { return sha == key(1), nil })
	if err != nil || removed != 1 || !s.Has(key(1)) || s.Has(key(2)) {
		t.Errorf("Sweep = %d, %v; has(1)=%v has(2)=%v", removed, err, s.Has(key(1)), s.Has(key(2)))
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/thumbs/`
Expected: FAIL de compilação (o pacote `thumbs` não existe).

- [ ] **Step 3: Implement `store.go` and `make.go`**

Conforme a interface. O grafo do `ffmpeg` (o algoritmo que a assinatura não determina), montado em Go a partir de `Source`, com `<o>` o filtro de orientação ou de rotação seguido de vírgula (vazio quando não há):

- imagem: `[0:v:0]format=rgba,split=2[fg][x];[x]drawbox=c=white:t=fill:replace=1[bg];[bg][fg]overlay=format=auto[flat];[flat]<o>split=2[a][b];[a]scale=w='min(256,iw)':h='min(256,ih)':force_original_aspect_ratio=decrease:flags=lanczos[s];[b]scale=w='min(1024,iw)':h='min(1024,ih)':force_original_aspect_ratio=decrease:flags=lanczos[l]`
- vídeo: `[0:v:0]<o>split=2[a][b];` e os mesmos dois `scale`.
- argumentos: `-nostdin -hide_banner -loglevel error -y -noautorotate -threads 1 [-ss <segundos>] -i file:<origem> -filter_complex <grafo> -map [s] -frames:v 1 -q:v 4 -f image2 <tmp>/256.jpg -map [l] -frames:v 1 -q:v 4 -f image2 <tmp>/1024.jpg`.
- vídeo: `-ss` só com `At > 0`; se a primeira tentativa falhar ou não gravar os dois arquivos, repete sem `-ss`.
- PDF: `pdftoppm -png -f 1 -l 1 -singlefile -scale-to 1024 <origem> <tmp>/page`, e depois o caminho de imagem sobre `<tmp>/page.png`, sem orientação.

`Make` renderiza num diretório `<root>/<sha[0:2]>/.tmp-<16 hex aleatórios>` e o renomeia para `<root>/<sha[0:2]>/<sha>`; se o destino já existir (outro `Make` ganhou), apaga o temporário e devolve `nil`. Em qualquer erro, o temporário é apagado. `Sweep` percorre `<root>/*/*` e ignora o que não for um diretório com nome de SHA-256 válido, exceto `.tmp-*` com mais de uma hora, que apaga; um `root` que ainda não existe não é erro (nenhuma miniatura feita ainda).

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/thumbs/`
Expected: `ok` (com `ffmpeg` e `pdftoppm` instalados; sem eles, os testes de renderização aparecem como `SKIP` e `TestInvalidKeysAndSizesAreRejected` passa).

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(thumbs): render upright 256 and 1024 pixel thumbnails for images, videos and PDFs"
```

---

### Task 9: O estágio `probe` no worker

**Files:**
- Create: `server/internal/pipeline/prober.go`
- Test: `server/internal/pipeline/prober_test.go`

**Interfaces:**
- Consumes: `pipeline.Runs` (`SetStage`, `Get`, `AfterProbe`), `pipeline.Artifacts`, `pipeline.ProbePayload`, `pipeline.ArtifactProbe` (Task 6); `pipeline.Inspect` (Task 7); `thumbs.Store`, `thumbs.Source` (Task 8); `jobs.Queue.Register`, `jobs.Queue.OnFailed`, `jobs.Job`, `jobs.KindOptions` (Task 3); `files.Service.Version`, `CurrentVersion`, `Node`, `Hydrate` e `SetMediaKind` (P02A: grava `file_versions.media_kind`, pelo qual as listagens filtram, e `node_updated` no log quando o tipo muda); `changes.Head`, `changes.ReadAfter`, `changes.NodeUpdated` (P02A, no teste); `blob.Store.LocalPath`; `apperr.Error`, `apperr.NotFound`.
- Produces:
  ```go
  package pipeline

  type ProberDeps struct {
  	Store     *store.Store
  	Files     *files.Service
  	Blobs     blob.Store
  	Runs      *Runs
  	Artifacts *Artifacts
  	Thumbs    *thumbs.Store
  	Tools     toolrun.Options
  	Logger    *slog.Logger
  }

  type Prober struct{ /* ... */ }

  func NewProber(d ProberDeps) *Prober

  // Handle is the jobs.Handler of the probe stage (payload ProbePayload).
  func (p *Prober) Handle(ctx context.Context, job jobs.Job) error

  // Register makes q run probe jobs (kind StageProbe) with the given concurrency, 10 minutes per
  // attempt and 5 attempts, and marks the probe stage failed when a probe job fails for good.
  func (p *Prober) Register(q *jobs.Queue, concurrency int)
  ```
  O que `Handle` faz, nesta ordem:

  1. A versão sumiu (`apperr.NotFound` em `Version` ou em `CurrentVersion`): devolve `nil`, nada a fazer.
  2. A versão não é mais a atual: `SetStage(probe, skipped, "superseded")`, sem artefato nem `AfterProbe`; devolve `nil`.
  3. `SetStage(probe, running)`; `Blobs.Stat` (ausente → erro `blob <sha256>: not found`), `Blobs.LocalPath` (com `defer cleanup()`; o caminho é só lido) e `Inspect` com o nome do nó; qualquer erro desses três volta como `fmt.Errorf("blob %s: %w", sha, err)`, e a fila o repete.
  4. Se `ThumbSource` não é vazio e `Thumbs.Has(sha)` é falso: `Thumbs.Make`, com `At` = 10% da duração, no máximo 30 s (0 sem duração). Falha de miniatura não falha o job: vira `thumbnail: <motivo>` em `probe_errors`, com os motivos curtos da Task 7 (`not installed`, `timed out`, a última linha do `stderr`).
  5. `Artifacts.Put(version, "probe", probe)`; `Files.SetMediaKind(ctx, version, probe.MediaKind)`. Quando o tipo muda, o `SetMediaKind` do P02A grava `node_updated` do nó na própria transação (Task 11 dele): é por ali que o índice do P06 fica sabendo; os apps também recebem o `pipeline.progress` do passo 7.
  6. As funções de `AfterProbe`, na ordem de registro; o primeiro erro é devolvido (a fila repete o job inteiro, que é idempotente).
  7. `SetStage(probe, done)`. Por vir depois do passo 6, os estágios que o P05 acrescenta já existem quando o `probe` termina, e o estado do arquivo não pisca `ready`.

- [ ] **Step 1: Write the failing tests**

`server/internal/pipeline/prober_test.go`:

```go
package pipeline_test

func newProbeEnv(t *testing.T) (*env, *pipeline.Prober, *thumbs.Store) {
	t.Helper()
	e := newEnv(t, true)
	th := thumbs.NewStore(filepath.Join(e.w.DataDir, "thumbs"), toolrun.Options{})
	p := pipeline.NewProber(pipeline.ProberDeps{Store: e.w.Store, Files: e.w.Files, Blobs: e.w.Blobs, Runs: e.runs,
		Artifacts: e.arts, Thumbs: th, Tools: toolrun.Options{}, Logger: e.log})
	p.Register(e.q, 2)
	return e, p, th
}

func startQueue(t *testing.T, q *jobs.Queue) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- q.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
}

func waitRun(t *testing.T, e *env, versionID uuid.UUID, status string) pipeline.Run {
	t.Helper()
	var run pipeline.Run
	waitFor(t, "run "+versionID.String()+" to be "+status, func() bool {
		r, ok, err := e.runs.Get(context.Background(), versionID)
		run = r
		return err == nil && ok && r.Status == status
	})
	return run
}

// mediaKindOf is the media kind the file view shows (what the listings filter on).
func mediaKindOf(t *testing.T, e *env, nodeID uuid.UUID) string {
	t.Helper()
	views, err := e.w.Files.Hydrate(context.Background(), auth.Principal{UserID: e.w.UserID, Role: auth.RoleUser}, []uuid.UUID{nodeID})
	if err != nil || len(views) != 1 {
		t.Fatalf("Hydrate = %v, %v", views, err)
	}
	if views[0].MediaKind == nil {
		return ""
	}
	return *views[0].MediaKind
}

func TestProbeImageEndToEnd(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	e, _, th := newProbeEnv(t)
	ctx := context.Background()
	var mu sync.Mutex
	var seen []string
	e.runs.AfterProbe(func(ctx context.Context, _, versionID uuid.UUID, p pipeline.Probe) error {
		run, _, _ := e.runs.Get(ctx, versionID)
		mu.Lock()
		seen = append(seen, p.MediaKind+" "+string(run.Stages["probe"].State))
		mu.Unlock()
		return nil
	})
	startQueue(t, e.q)
	head, err := changes.Head(ctx, e.w.Store.Pool())
	if err != nil {
		t.Fatal(err)
	}
	jpg := samples.JPEGWithEXIF(120, 80, samples.EXIF{Orientation: 6, DateTimeOriginal: "2024:05:06 07:08:09"})
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "photo.jpg", jpg)
	run := waitRun(t, e, v.ID, "ready")
	if run.Stages["probe"].State != pipeline.Done {
		t.Errorf("probe stage = %+v", run.Stages["probe"])
	}
	var p pipeline.Probe
	if found, err := e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &p); err != nil || !found || p.MediaKind != "image" || *p.Width != 80 || *p.Height != 120 {
		t.Errorf("probe artifact = %+v (found %v, %v)", p, found, err)
	}
	if !th.Has(v.BlobSHA256) {
		t.Error("no thumbnail")
	}
	if k := mediaKindOf(t, e, n.ID); k != "image" {
		t.Errorf("media kind = %q, want image", k)
	}
	// The index (P06) follows only the change log: SetMediaKind's node_updated must be there.
	log, err := changes.ReadAfter(ctx, e.w.Store.Pool(), head, 100)
	if err != nil || !slices.ContainsFunc(log, func(c changes.Entry) bool { return c.Op == changes.NodeUpdated && c.NodeID == n.ID }) {
		t.Errorf("no node_updated for the probed file: %+v, %v", log, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(seen, []string{"image running"}) {
		t.Errorf("AfterProbe saw %v, want one call while probe was still running", seen)
	}
}

func TestProbeOfCorruptFileIsDoneWithoutThumbnail(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	e, _, th := newProbeEnv(t)
	ctx := context.Background()
	full, err := os.ReadFile(samples.Video(t, t.TempDir(), "full.mp4", samples.VideoOptions{Seconds: 4}))
	if err != nil {
		t.Fatal(err)
	}
	startQueue(t, e.q)
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "clip.mp4", full[:len(full)/2])
	if run := waitRun(t, e, v.ID, "ready"); run.Stages["probe"].State != pipeline.Done {
		t.Errorf("probe stage = %+v", run.Stages["probe"])
	}
	var p pipeline.Probe
	_, _ = e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &p)
	if p.MediaKind != "video" || len(probeErrors(p)) == 0 || th.Has(v.BlobSHA256) {
		t.Errorf("probe = %+v, thumbnail %v", p, th.Has(v.BlobSHA256))
	}
}

func TestProbeSkipsSupersededVersion(t *testing.T) {
	e, _, _ := newProbeEnv(t)
	ctx := context.Background()
	_, v1 := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("one"))
	_, v2 := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("two"))
	startQueue(t, e.q)
	waitRun(t, e, v2.ID, "ready")
	run1 := waitRun(t, e, v1.ID, "ready")
	if st := run1.Stages["probe"]; st.State != pipeline.Skipped || st.Reason != "superseded" {
		t.Errorf("old version's probe = %+v", st)
	}
	var p pipeline.Probe
	if found, _ := e.arts.Get(ctx, v1.ID, pipeline.ArtifactProbe, &p); found {
		t.Error("a superseded version got a probe artifact")
	}
}

func TestProbeFailureMarksStageFailed(t *testing.T) {
	e, _, _ := newProbeEnv(t)
	ctx := context.Background()
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "gone.txt", []byte("its blob will vanish"))
	if err := e.w.Blobs.Delete(ctx, v.BlobSHA256); err != nil {
		t.Fatal(err)
	}
	startQueue(t, e.q)
	run := waitRun(t, e, v.ID, "partial")
	if st := run.Stages["probe"]; st.State != pipeline.Failed || !strings.Contains(st.Reason, "blob "+v.BlobSHA256) {
		t.Errorf("probe stage = %+v", st)
	}
}

func TestProbeWorksWithoutTools(t *testing.T) {
	e, _, th := newProbeEnv(t)
	t.Setenv("PATH", t.TempDir())
	ctx := context.Background()
	startQueue(t, e.q)
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "photo.png", samples.PNG(32, 32))
	waitRun(t, e, v.ID, "ready")
	var p pipeline.Probe
	_, _ = e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &p)
	if p.MediaKind != "image" || *p.Width != 32 || !slices.Contains(probeErrors(p), "thumbnail: not installed") || th.Has(v.BlobSHA256) {
		t.Errorf("probe = %+v", p)
	}
}

func TestProbeIsIdempotent(t *testing.T) {
	e, p, _ := newProbeEnv(t)
	ctx := context.Background()
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "notes.txt", []byte("hello"))
	payload, _ := json.Marshal(pipeline.ProbePayload{NodeID: n.ID, VersionID: v.ID})
	job := jobs.Job{ID: uuid.Must(uuid.NewV7()), Kind: pipeline.StageProbe, Payload: payload, Attempt: 1, NodeID: &n.ID}
	for i := range 2 {
		if err := p.Handle(ctx, job); err != nil {
			t.Fatalf("Handle #%d: %v", i+1, err)
		}
	}
	run, _, _ := e.runs.Get(ctx, v.ID)
	var doc pipeline.Probe
	if found, _ := e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &doc); !found || doc.MediaKind != "document" || run.Status != "ready" {
		t.Errorf("after two runs: status %s, probe %+v", run.Status, doc)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test -run Probe ./internal/pipeline/`
Expected: FAIL de compilação (`pipeline.NewProber` e `ProberDeps` não existem).

- [ ] **Step 3: Implement `prober.go`**

Conforme o Produces. `Register` chama `q.Register(StageProbe, p.Handle, jobs.KindOptions{Concurrency: concurrency, Timeout: 10 * time.Minute, MaxAttempts: 5})` e `q.OnFailed(StageProbe, ...)`, que faz `SetStage(versão do payload, probe, failed, <err.Error() cortado em 200 caracteres>)` com um contexto de 10 s. Um `NotFound` se reconhece com `errors.As(err, &ae) && ae.Kind == apperr.NotFound`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/pipeline/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(pipeline): run the probe stage in the worker with thumbnails and media kind"
```

---

### Task 10: O estado do pipeline no schema `File`

**Files:**
- Modify: `api/openapi.yaml` (schemas `PipelineStatus` e `PipelineStage`; propriedade `pipeline` de `File`)
- Modify: `server/internal/files/view.go` (`FileView.Pipeline`, os tipos de visão, `SetPipelineLookup`, e `Hydrate` preenchendo o campo)
- Modify: `server/internal/httpapi/files.go` (`toFile(files.FileView) gen.File`, a única conversão do schema `File` no P02A)
- Create: `server/internal/pipeline/lookup.go`, `server/internal/httpapi/pipeline.go`
- Create (gerado): `server/internal/httpapi/gen/api.gen.go`
- Test: `server/internal/pipeline/lookup_test.go`, `server/internal/httpapi/pipeline_test.go` (pacote interno)

**Interfaces:**
- Consumes: `pipeline.Runs`, `ListPipelineRuns` (Task 6); `files.Service.Hydrate`, `files.FileView` (contrato §4.5, P02A); `auth.Principal`, `auth.RoleUser`.
- Produces:
  ```go
  package files // additions by P02 part B; the contract lets later plans add optional File fields and fill them in Hydrate

  // PipelineView is the Go form of the contract schema PipelineStatus.
  type PipelineView struct {
  	VersionID uuid.UUID
  	Status    string // processing | ready | partial
  	Stages    map[string]PipelineStageView
  }

  type PipelineStageView struct {
  	State     string
  	Reason    string
  	UpdatedAt time.Time
  }

  // PipelineLookup returns the pipeline of each given version that has one.
  type PipelineLookup func(ctx context.Context, versionIDs []uuid.UUID) (map[uuid.UUID]PipelineView, error)

  // SetPipelineLookup makes Hydrate fill FileView.Pipeline with one lookup per call; without it the field stays nil.
  func (s *Service) SetPipelineLookup(fn PipelineLookup)

  // FileView gains: Pipeline *PipelineView // the current version's run; nil when it has none
  ```
  ```go
  package pipeline

  // Lookup is the files.PipelineLookup the composition root installs (files cannot import pipeline:
  // pipeline already imports files).
  func (r *Runs) Lookup(ctx context.Context, versionIDs []uuid.UUID) (map[uuid.UUID]files.PipelineView, error)
  ```
  ```go
  package httpapi

  // pipelineStatus converts the files view to the contract type; nil stays nil.
  func pipelineStatus(v *files.PipelineView) *gen.PipelineStatus

  // loadContractFile loads api/openapi.yaml itself: the embedded copy lacks the raw operations.
  func loadContractFile(t *testing.T) *openapi3.T // in pipeline_test.go, reused by Task 11
  ```

- [ ] **Step 1: Write the failing tests**

`server/internal/pipeline/lookup_test.go`:

```go
package pipeline_test

func TestLookupReturnsViewsOfVersionsWithRuns(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	_, a := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("a"))
	_, b := e.w.PutFile(t, ctx, e.w.Root.ID, "b.txt", []byte("b"))
	if err := e.runs.SetStage(ctx, a.ID, pipeline.StageProbe, pipeline.Done, ""); err != nil {
		t.Fatal(err)
	}
	got, err := e.runs.Lookup(ctx, []uuid.UUID{a.ID, b.ID, uuid.Must(uuid.NewV7())})
	if err != nil || len(got) != 2 {
		t.Fatalf("Lookup = %v, %v", got, err)
	}
	if va := got[a.ID]; va.VersionID != a.ID || va.Status != "ready" || va.Stages["probe"].State != "done" || va.Stages["probe"].UpdatedAt.IsZero() {
		t.Errorf("a = %+v", va)
	}
	if vb := got[b.ID]; vb.Status != "processing" || vb.Stages["probe"].State != "pending" {
		t.Errorf("b = %+v", vb)
	}
}

func TestHydrateFillsThePipeline(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	e.w.Files.SetPipelineLookup(e.runs.Lookup)
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("a"))
	views, err := e.w.Files.Hydrate(ctx, auth.Principal{UserID: e.w.UserID, Role: auth.RoleUser}, []uuid.UUID{n.ID})
	if err != nil || len(views) != 1 {
		t.Fatalf("Hydrate = %v, %v", views, err)
	}
	if p := views[0].Pipeline; p == nil || p.VersionID != v.ID || p.Status != "processing" || p.Stages["probe"].State != "pending" {
		t.Errorf("pipeline = %+v", p)
	}
}
```

`server/internal/httpapi/pipeline_test.go`:

```go
package httpapi

func loadContractFile(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatalf("load contract: %v", err)
	}
	return doc
}

func TestPipelineStatusConversion(t *testing.T) {
	id := uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000002")
	at := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	got := pipelineStatus(&files.PipelineView{VersionID: id, Status: "partial", Stages: map[string]files.PipelineStageView{
		"probe":    {State: "done", UpdatedAt: at},
		"describe": {State: "waiting_model", Reason: "model:vision", UpdatedAt: at},
	}})
	want := &gen.PipelineStatus{VersionId: id, Status: gen.PipelinePartial, Stages: map[string]gen.PipelineStage{
		"probe":    {State: gen.StageDone, UpdatedAt: at},
		"describe": {State: gen.StageWaitingModel, Reason: new("model:vision"), UpdatedAt: at},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if pipelineStatus(nil) != nil {
		t.Error("nil must stay nil")
	}

	spec := loadContractFile(t)
	raw, _ := json.Marshal(got)
	var doc any
	_ = json.Unmarshal(raw, &doc)
	if err := spec.Components.Schemas["PipelineStatus"].Value.VisitJSON(doc); err != nil {
		t.Errorf("%s does not match the PipelineStatus schema: %v", raw, err)
	}
	file := spec.Components.Schemas["File"].Value
	if ref := file.Properties["pipeline"].Ref; ref != "#/components/schemas/PipelineStatus" || slices.Contains(file.Required, "pipeline") {
		t.Errorf("File.pipeline: ref %q, required %v", ref, file.Required)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/pipeline/ ./internal/httpapi/`
Expected: FAIL de compilação (`Runs.Lookup`, `files.PipelineView`, `SetPipelineLookup`, `pipelineStatus` e `gen.PipelineStatus` não existem).

- [ ] **Step 3: Acrescentar os schemas ao contrato e gerar**

Sob `components.schemas` de `api/openapi.yaml`:

```yaml
    PipelineStatus:
      type: object
      description: Where the ingestion pipeline stands for the file's current version.
      required: [version_id, status, stages]
      properties:
        version_id: { type: string, format: uuid }
        status:
          type: string
          enum: [processing, ready, partial]
          x-enum-varnames: [PipelineProcessing, PipelineReady, PipelinePartial]
          description: >-
            processing while any stage is pending or running; ready when every stage is done or
            skipped; partial otherwise (a stage failed or is waiting), with the reason in the stage.
        stages:
          type: object
          description: One entry per stage that applies to the file, keyed by stage name.
          additionalProperties: { $ref: "#/components/schemas/PipelineStage" }
    PipelineStage:
      type: object
      required: [state, updated_at]
      properties:
        state:
          type: string
          enum: [pending, running, done, failed, waiting_model, no_model, waiting_budget, skipped]
          x-enum-varnames: [StagePending, StageRunning, StageDone, StageFailed, StageWaitingModel, StageNoModel, StageWaitingBudget, StageSkipped]
        reason:
          type: string
          description: Why the stage waits, failed or was skipped, for example "model:vision".
        updated_at: { type: string, format: date-time }
```

E em `File.properties` (opcional; não entra em `required`):

```yaml
        pipeline:
          $ref: "#/components/schemas/PipelineStatus"
```

Run: `make server-generate`
Expected: `gen.PipelineStatus`, `gen.PipelineStage`, as constantes de "Fatos verificados" e `gen.File.Pipeline *PipelineStatus` com `json:"pipeline,omitempty"`.

- [ ] **Step 4: Implement the files additions, `Runs.Lookup`, `pipelineStatus` and the conversion**

- `files/view.go`: os tipos, o campo `Pipeline` em `FileView` e `SetPipelineLookup` (guardado num campo de `Service` protegido por `sync.RWMutex`). `Hydrate`, depois de montar as visões, junta os ids das versões atuais e chama a função uma vez; um erro dela é devolvido. Como `GET /v1/nodes/{id}/children` traz em cada arquivo o `File` montado pelo mesmo `Hydrate` (`file`, Tasks 11 e 13 do P02A), o estado do pipeline aparece também na listagem de uma pasta.
- `pipeline/lookup.go`: `ListPipelineRuns` e a conversão de cada linha (estados e motivos como texto).
- `httpapi/pipeline.go`: `pipelineStatus`; `Reason` vazio vira `nil`.
- Em `toFile` (P02A), acrescente `Pipeline: pipelineStatus(v.Pipeline)`.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/pipeline/ ./internal/httpapi/... ./internal/files/`
Expected: `ok` nos pacotes, incluindo os testes do P02A em `files` e `httpapi` (um `File` sem execução continua sem `pipeline`).

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(api): report each file's pipeline status"
```

---

### Task 11: Rotas — miniatura e fila na administração

**Files:**
- Modify: `api/openapi.yaml` (caminhos `/v1/files/{id}/thumbnail` e `/v1/admin/queue`; schemas `QueueStats`, `QueueKindStats`, `QueueParkedReason`)
- Create: `server/internal/httpapi/thumbnail.go`, `server/internal/httpapi/queue.go`
- Modify: `server/internal/httpapi/server.go` (campos de `Deps`, registro da rota `raw`), o arquivo de `httpapi` que declara `API` (embute `AdminQueue`)
- Create (gerado): `server/internal/httpapi/gen/api.gen.go`
- Test: `server/internal/httpapi/thumbnail_test.go`, `server/internal/httpapi/queue_test.go` (pacote interno, com `loadContractFile` da Task 10)

**Interfaces:**
- Consumes: `thumbs.Store.Open`, `thumbs.Store.Path`, `thumbs.Sizes`, `thumbs.ValidSize` (Task 8); `jobs.Queue.Stats`, `jobs.Stats` (Task 5); `auth.ContentSigner.CallerForContent`, `auth.ContentSigner.Token`, `auth.RequireAdmin`, `auth.WithPrincipal`, `auth.RoleAdmin`, `auth.RoleUser`; `files.Service.Authorize`, `Version`, `CurrentVersion`, `files.AccessRead`; `apperr.*`; `WriteError` do P02A (item 7 de "A verificar no início"); `filestest.World` (Task 1).
- Produces:
  ```go
  package httpapi

  // Deps gains (P02 part B):
  //	Queue  *jobs.Queue   // GET /v1/admin/queue; nil answers 503 queue_unavailable
  //	Thumbs *thumbs.Store // GET /v1/files/{id}/thumbnail; nil leaves the route unregistered

  // AdminQueue is the queue part of the admin area; API embeds it.
  type AdminQueue struct{ Queue *jobs.Queue }

  func (a AdminQueue) GetQueueStats(ctx context.Context, req gen.GetQueueStatsRequestObject) (gen.GetQueueStatsResponseObject, error)

  // NewThumbnailHandler serves GET /v1/files/{id}/thumbnail (tag raw), registered by hand on the mux.
  func NewThumbnailHandler(fs *files.Service, signer *auth.ContentSigner, th *thumbs.Store) http.Handler

  // assertRawMatchesContract validates a response against api/openapi.yaml (test helper).
  func assertRawMatchesContract(t *testing.T, req *http.Request, rec *httptest.ResponseRecorder)
  ```
  Comportamento da miniatura:
  - Quem pede: `signer.CallerForContent(r, id)`; sem portador nem `t` válido para esse nó → 401 `unauthenticated`. Em seguida `files.Authorize(ctx, principal, id, AccessRead)`: sem acesso → 404 `not_found`.
  - Qual versão: com um `t` válido, a versão para a qual ele foi emitido (que precisa ser do mesmo nó, senão 404); com o portador, a atual.
  - `size` ausente → 256; `256` ou `1024` → esse; outro valor → 422 `invalid_size`. Id que não é UUID → 404 `not_found`.
  - Sem miniatura daquele blob e tamanho → 404 `no_thumbnail`, `detail` `this file has no thumbnail yet`.
  - 200 com `Content-Type: image/jpeg`, `ETag: "<sha256>-<size>"`, `Cache-Control: private, no-cache`, servido por `http.ServeContent` (que responde 304 a um `If-None-Match` igual e atende `HEAD`).
  - Fila: sem principal → 401; não admin → 403 `forbidden`; `Queue` nil → 503 `queue_unavailable`; senão 200 com `QueueStats` (as listas vazias saem `[]`, nunca `null`).

- [ ] **Step 1: Write the failing tests**

`server/internal/httpapi/thumbnail_test.go`:

```go
package httpapi

func assertRawMatchesContract(t *testing.T, req *http.Request, rec *httptest.ResponseRecorder) {
	t.Helper()
	spec := loadContractFile(t)
	spec.Servers = nil
	router, err := gorillamux.NewRouter(spec)
	if err != nil {
		t.Fatal(err)
	}
	route, params, err := router.FindRoute(req)
	if err != nil {
		t.Fatalf("route not in the contract: %v", err)
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
		Status:                 rec.Code,
		Header:                 rec.Header(),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	in.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		t.Errorf("%s %s -> %d does not match the contract: %v", req.Method, req.URL, rec.Code, err)
	}
}

type thumbEnv struct {
	w    *filestest.World
	th   *thumbs.Store
	mux  *http.ServeMux
	node files.Node
	v    files.Version
}

// placeThumbs writes stand-in thumbnails ("<label>-256", "<label>-1024"): these tests need no ffmpeg.
func placeThumbs(t *testing.T, th *thumbs.Store, sha, label string) {
	t.Helper()
	for _, size := range thumbs.Sizes {
		p := th.Path(sha, size)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(fmt.Sprintf("%s-%d", label, size)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func newThumbEnv(t *testing.T) *thumbEnv {
	t.Helper()
	w := filestest.New(t)
	th := thumbs.NewStore(filepath.Join(w.DataDir, "thumbs"), toolrun.Options{})
	n, v := w.PutFile(t, context.Background(), w.Root.ID, "photo.jpg", []byte("first version"))
	placeThumbs(t, th, v.BlobSHA256, "v1")
	mux := http.NewServeMux()
	mux.Handle("GET /v1/files/{id}/thumbnail", NewThumbnailHandler(w.Files, w.Signer, th))
	return &thumbEnv{w: w, th: th, mux: mux, node: n, v: v}
}

func (e *thumbEnv) get(target string, p *auth.Principal, header map[string]string) (*http.Request, *httptest.ResponseRecorder) {
	req := httptest.NewRequest("GET", target, nil)
	if p != nil {
		req = req.WithContext(auth.WithPrincipal(req.Context(), *p))
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return req, rec
}

func (e *thumbEnv) owner() *auth.Principal { return &auth.Principal{UserID: e.w.UserID, Role: auth.RoleUser} }

func (e *thumbEnv) url(node uuid.UUID, query string) string {
	return "/v1/files/" + node.String() + "/thumbnail" + query
}

func problemCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type = %q, body %s", ct, rec.Body)
	}
	var p struct{ Code string }
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	return p.Code
}

func TestThumbnailWithBearer(t *testing.T) {
	e := newThumbEnv(t)
	req, rec := e.get(e.url(e.node.ID, ""), e.owner(), nil)
	if rec.Code != 200 || rec.Body.String() != "v1-256" || rec.Header().Get("Content-Type") != "image/jpeg" ||
		rec.Header().Get("ETag") != `"`+e.v.BlobSHA256+`-256"` || rec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Errorf("%d %q %v", rec.Code, rec.Body, rec.Header())
	}
	assertRawMatchesContract(t, req, rec)
	if _, rec := e.get(e.url(e.node.ID, "?size=1024"), e.owner(), nil); rec.Body.String() != "v1-1024" {
		t.Errorf("size=1024 body = %q", rec.Body)
	}
}

func TestThumbnailRejectsOtherSizes(t *testing.T) {
	e := newThumbEnv(t)
	req, rec := e.get(e.url(e.node.ID, "?size=300"), e.owner(), nil)
	if rec.Code != http.StatusUnprocessableEntity || problemCode(t, rec) != "invalid_size" {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	assertRawMatchesContract(t, req, rec)
}

func TestThumbnailSignedURLServesItsVersion(t *testing.T) {
	e := newThumbEnv(t)
	_, v2 := e.w.PutFile(t, context.Background(), e.w.Root.ID, "photo.jpg", []byte("second version"))
	placeThumbs(t, e.th, v2.BlobSHA256, "v2")
	token := e.w.Signer.Token(e.w.UserID, e.node.ID, e.v.ID)
	if _, rec := e.get(e.url(e.node.ID, "?t="+url.QueryEscape(token)), nil, nil); rec.Code != 200 || rec.Body.String() != "v1-256" {
		t.Errorf("signed URL of v1: %d %q", rec.Code, rec.Body)
	}
	if _, rec := e.get(e.url(e.node.ID, ""), e.owner(), nil); rec.Body.String() != "v2-256" {
		t.Errorf("bearer must get the current version: %q", rec.Body)
	}
}

func TestThumbnailRejectsATokenOfAnotherFile(t *testing.T) {
	e := newThumbEnv(t)
	other, ov := e.w.PutFile(t, context.Background(), e.w.Root.ID, "other.jpg", []byte("other"))
	token := e.w.Signer.Token(e.w.UserID, other.ID, ov.ID)
	req, rec := e.get(e.url(e.node.ID, "?t="+url.QueryEscape(token)), nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	problemCode(t, rec) // the code itself is P02 part A's choice; the body must still be a problem
	assertRawMatchesContract(t, req, rec)
}

func TestThumbnailWithoutCredentials(t *testing.T) {
	e := newThumbEnv(t)
	if _, rec := e.get(e.url(e.node.ID, ""), nil, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestThumbnailOfAnotherUsersFileIsNotFound(t *testing.T) {
	e := newThumbEnv(t)
	stranger, _ := e.w.AddUser(t)
	_, rec := e.get(e.url(e.node.ID, ""), &auth.Principal{UserID: stranger, Role: auth.RoleUser}, nil)
	if rec.Code != http.StatusNotFound || problemCode(t, rec) == "no_thumbnail" {
		t.Errorf("%d %s: a stranger must not learn whether a thumbnail exists", rec.Code, rec.Body)
	}
}

func TestThumbnailNotMadeYet(t *testing.T) {
	e := newThumbEnv(t)
	n, _ := e.w.PutFile(t, context.Background(), e.w.Root.ID, "fresh.jpg", []byte("no thumbnail yet"))
	req, rec := e.get(e.url(n.ID, ""), e.owner(), nil)
	if rec.Code != http.StatusNotFound || problemCode(t, rec) != "no_thumbnail" {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	assertRawMatchesContract(t, req, rec)
}

func TestThumbnailConditionalGet(t *testing.T) {
	e := newThumbEnv(t)
	req, rec := e.get(e.url(e.node.ID, ""), e.owner(), map[string]string{"If-None-Match": `"` + e.v.BlobSHA256 + `-256"`})
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Errorf("%d %q", rec.Code, rec.Body)
	}
	assertRawMatchesContract(t, req, rec)
}
```

`server/internal/httpapi/queue_test.go`:

```go
package httpapi

func newQueue(t *testing.T) (*jobs.Queue, *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close(ctx) })
	return jobs.New(st, dsn, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}), c
}

func kindOf(err error) apperr.Kind {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Kind
	}
	return ""
}

func TestQueueStatsIsForAdminsOnly(t *testing.T) {
	q, _ := newQueue(t)
	a := AdminQueue{Queue: q}
	ctx := context.Background()
	if _, err := a.GetQueueStats(ctx, gen.GetQueueStatsRequestObject{}); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("anonymous: %v", err)
	}
	user := auth.WithPrincipal(ctx, auth.Principal{UserID: uuid.Must(uuid.NewV7()), Role: auth.RoleUser})
	if _, err := a.GetQueueStats(user, gen.GetQueueStatsRequestObject{}); kindOf(err) != apperr.Forbidden {
		t.Errorf("user: %v", err)
	}
	admin := auth.WithPrincipal(ctx, auth.Principal{UserID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin})
	if _, err := (AdminQueue{}).GetQueueStats(admin, gen.GetQueueStatsRequestObject{}); kindOf(err) != apperr.Unavailable {
		t.Errorf("without a queue: %v", err)
	}
}

func TestQueueStatsResponse(t *testing.T) {
	q, c := newQueue(t)
	ctx := context.Background()
	admin := auth.WithPrincipal(ctx, auth.Principal{UserID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin})

	empty, err := AdminQueue{Queue: q}.GetQueueStats(admin, gen.GetQueueStatsRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := empty.VisitGetQueueStatsResponse(rec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.Body.String(), `"kinds":[]`) || !strings.Contains(rec.Body.String(), `"parked":[]`) {
		t.Errorf("empty lists must be [] : %s", rec.Body)
	}

	old, _ := q.Enqueue(ctx, jobs.EnqueueParams{Kind: "probe"})
	_, _ = q.Enqueue(ctx, jobs.EnqueueParams{Kind: "probe"})
	waiting, _ := q.Enqueue(ctx, jobs.EnqueueParams{Kind: "describe"})
	if _, err := c.Exec(ctx, "UPDATE jobs SET run_at = now() - interval '90 seconds' WHERE id = $1", old); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, "UPDATE jobs SET state = 'parked', park_reason = 'model:vision' WHERE id = $1", waiting); err != nil {
		t.Fatal(err)
	}
	resp, err := AdminQueue{Queue: q}.GetQueueStats(admin, gen.GetQueueStatsRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	body := resp.(gen.GetQueueStats200JSONResponse)
	if len(body.Kinds) != 2 || body.Kinds[0] != (gen.QueueKindStats{Kind: "describe", Parked: 1}) ||
		body.Kinds[1].Kind != "probe" || body.Kinds[1].Queued != 2 || body.Kinds[1].OldestQueuedSeconds < 89 {
		t.Errorf("kinds = %+v", body.Kinds)
	}
	if len(body.Parked) != 1 || body.Parked[0] != (gen.QueueParkedReason{Reason: "model:vision", Jobs: 1}) || body.OldestQueuedSeconds < 89 {
		t.Errorf("body = %+v", body)
	}
	// The contract case of this route: what the generated code writes must match api/openapi.yaml.
	rec = httptest.NewRecorder()
	if err := resp.VisitGetQueueStatsResponse(rec); err != nil {
		t.Fatal(err)
	}
	assertRawMatchesContract(t, httptest.NewRequest("GET", "/v1/admin/queue", nil), rec)
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/httpapi/`
Expected: FAIL de compilação (`NewThumbnailHandler`, `AdminQueue` e `gen.GetQueueStatsRequestObject` não existem).

- [ ] **Step 3: Acrescentar ao contrato e gerar**

Sob `paths:`:

```yaml
  /v1/files/{id}/thumbnail:
    get:
      tags: [files, raw]
      operationId: getFileThumbnail
      summary: Thumbnail of a file, as JPEG.
      description: >-
        Accepts the bearer token or the `t` token of a signed URL; with a signed URL the thumbnail is
        that of the version the URL was issued for, otherwise that of the current version. Served by
        hand (tag raw) because it streams bytes and honours If-None-Match.
      security:
        - bearerAuth: []
        - {}
      parameters:
        - name: id
          in: path
          required: true
          schema: { type: string, format: uuid }
        - name: size
          in: query
          description: Longest side in pixels. Pictures are never enlarged.
          schema: { type: integer, enum: [256, 1024], default: 256 }
        - name: t
          in: query
          description: Signed content token, as issued in the file's signed URLs.
          schema: { type: string }
      responses:
        "200":
          description: The thumbnail.
          headers:
            ETag: { schema: { type: string } }
            Cache-Control: { schema: { type: string } }
          content:
            image/jpeg:
              schema: { type: string, format: binary }
        "304":
          description: Not modified (If-None-Match matched).
        default:
          $ref: "#/components/responses/Problem"
  /v1/admin/queue:
    get:
      tags: [admin]
      operationId: getQueueStats
      summary: State of the background job queue. Admin only.
      responses:
        "200":
          description: Queue statistics.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/QueueStats" }
        default:
          $ref: "#/components/responses/Problem"
```

Sob `components.schemas:`:

```yaml
    QueueStats:
      type: object
      required: [kinds, parked, oldest_queued_seconds]
      properties:
        kinds:
          type: array
          items: { $ref: "#/components/schemas/QueueKindStats" }
        parked:
          type: array
          description: Parked jobs by reason, for example "model:vision".
          items: { $ref: "#/components/schemas/QueueParkedReason" }
        oldest_queued_seconds:
          type: number
          format: double
          description: Age of the oldest job that is due and still queued; 0 when there is none.
    QueueKindStats:
      type: object
      required: [kind, queued, running, parked, failed, done, oldest_queued_seconds]
      properties:
        kind: { type: string }
        queued: { type: integer, format: int64 }
        running: { type: integer, format: int64 }
        parked: { type: integer, format: int64 }
        failed:
          type: integer
          format: int64
          description: Jobs that failed for good; kept for 7 days.
        done:
          type: integer
          format: int64
          description: Finished jobs; kept for 24 hours.
        oldest_queued_seconds: { type: number, format: double }
    QueueParkedReason:
      type: object
      required: [reason, jobs]
      properties:
        reason: { type: string }
        jobs: { type: integer, format: int64 }
```

Se o item 16 de "A verificar no início" mostrou que a tag `admin` não existe, acrescente `- name: admin` à lista `tags` do topo.

Run: `make server-generate`
Expected: os nomes de "Fatos verificados"; nenhuma linha com `Thumbnail` em `api.gen.go` (`grep -c Thumbnail server/internal/httpapi/gen/api.gen.go` imprime `0`).

- [ ] **Step 4: Implement `thumbnail.go`, `queue.go` and the wiring**

Conforme o Produces. Os erros da miniatura passam por `WriteError(w, r, err)` do P02A, com `apperr.New(apperr.Invalid, "invalid_size", "size must be 256 or 1024")` e `apperr.New(apperr.NotFound, "no_thumbnail", "this file has no thumbnail yet")`. `GetQueueStats` chama `auth.RequireAdmin(ctx)` antes de olhar a fila; sem fila, `apperr.New(apperr.Unavailable, "queue_unavailable", "the job queue is not available")`; converte `jobs.Stats` (durações em segundos, `float64`) e começa as listas com `make(..., 0)`. Em `server.go`, `Deps` ganha `Queue` e `Thumbs`; `NewHandler` passa `AdminQueue{Queue: d.Queue}` para dentro de `API` e, se `d.Thumbs != nil`, faz `mux.Handle("GET /v1/files/{id}/thumbnail", NewThumbnailHandler(d.Files, d.Content, d.Thumbs))` logo depois da rota de conteúdo do P02A (`mux.Handle("GET /v1/files/{id}/content", contentHandler(d))`).

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/httpapi/...`
Expected: `ok` em `internal/httpapi` e `internal/httpapi/gen` (`TestGeneratedCodeMatchesContractPaths` do P01 passa: o caminho `raw` continua no contrato embutido).

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(api): serve file thumbnails and the admin view of the job queue"
```

---

### Task 12: Importação em massa (`importer`)

**Files:**
- Create: `server/internal/store/migrations/00022_imports.sql`, `server/internal/store/queries/imports.sql`
- Create: `server/internal/importer/importer.go` (`New`, `Start`, `Status`, `Register`), `server/internal/importer/walk.go` (`Handle`)
- Create (gerado): `server/internal/store/db/imports.sql.go`
- Test: `server/internal/importer/helpers_test.go`, `server/internal/importer/importer_test.go`, `server/internal/importer/walk_test.go`

**Interfaces:**
- Consumes: `jobs.Queue` (`EnqueueTx`, `Register`, `OnFailed`), `jobs.PriorityBackfill`, `jobs.PriorityFrom`, `jobs.WithPriority` (Tasks 3–5); `files.Service` (`PersonalSpace`, `SpaceRoot`, `EnsureFolder`, `PutFile`, `Location`, `OnVersionCreated`) e `files.ErrBlobMissing` (P02A); `blob.Store.Put`, `blob.Store.Open`, `blob.Store.Delete` (só no teste); `apperr.*`; `filestest.World` (Task 1).
- Produces:
  ```go
  package importer

  const JobKind = "import"

  type Request struct {
  	SourceDir string // a directory the workers see at the same path
  	UserEmail string // matched without regard to case
  	Into      string // folder path in the user's personal space; "" or "/" is its root; missing folders are created
  }

  type Status struct {
  	ID                                  uuid.UUID
  	State                               string // queued | running | done | failed
  	SourceDir                           string // absolute
  	DestPath                            string // "/Imported/2024"
  	// Counters of the latest attempt: a resumed import counts as skipped what an earlier attempt brought in.
  	Imported, Skipped, Ignored, Failed int64
  	Bytes                               int64 // bytes imported by the latest attempt
  	LastError                           string
  }

  type Importer struct{ /* ... */ }

  func New(st *store.Store, fs *files.Service, blobs blob.Store, q *jobs.Queue, log *slog.Logger) *Importer

  // Start validates req, resolves (creating) the destination folder, records the import and
  // enqueues its job at jobs.PriorityBackfill, all before returning. Errors: apperr.Invalid with
  // code source_not_found, source_not_directory, user_not_found or invalid_destination;
  // apperr.Conflict import_in_progress when the same directory is already being imported into the
  // same folder.
  func (im *Importer) Start(ctx context.Context, req Request) (uuid.UUID, error)
  func (im *Importer) Status(ctx context.Context, id uuid.UUID) (Status, error)

  // Handle is the jobs.Handler of JobKind; the payload is {"import_id": "<uuid>"}.
  func (im *Importer) Handle(ctx context.Context, job jobs.Job) error

  // Register makes q run import jobs one at a time per process, 24 hours per attempt, 3 attempts;
  // an import job that fails for good marks the import failed.
  func (im *Importer) Register(q *jobs.Queue)
  ```
  Regras do percurso (`Handle`), que os testes prendem:

  - Origem ausente ou que não é diretório **no worker**: a importação vira `failed` com `source directory <dir> is not visible to this worker` e `Handle` devolve `nil` (repetir não adianta).
  - `filepath.WalkDir` em ordem lexical. Links simbólicos e arquivos especiais nunca são seguidos nem lidos: contam em `Ignored`. Também contam em `Ignored`, sem serem lidos, os arquivos `.DS_Store`, `Thumbs.db`, `desktop.ini` e os nomes que começam com `._`, e os diretórios `.Trashes`, `.Spotlight-V100`, `.fseventsd`, `.TemporaryItems`, `$RECYCLE.BIN`, `System Volume Information` e `@eaDir` (pulados inteiros, contados uma vez).
  - Cada diretório vira `EnsureFolder(pai, nome, usuário)`. Um nome que o SFM recusa (`apperr.Invalid`) conta em `Failed` e a subárvore é pulada.
  - Cada arquivo comum, com `mtime` em UTC truncado em microssegundos (a precisão do Postgres) e a chave `(pasta de destino, caminho absoluto de origem)`:
    1. entrada `done` com o mesmo tamanho e `mtime` → `Skipped`, sem abrir o arquivo;
    2. entrada `done` com outro tamanho ou `mtime`: calcula o SHA-256 lendo o arquivo (só leitura); igual ao da entrada (só a data mudou) → atualiza a entrada → `Skipped`, sem guardar nada no armazenamento de blobs (um conteúdo guardado e nunca referenciado ficaria lá para sempre: a guarda de blobs do P02A só apaga blobs registrados);
    3. abre só para leitura e `blobs.Put` (falha de leitura → `Failed`, `LastError` = `<caminho relativo>: <erro>`);
    4. grava a entrada como `pending`; `PutFile` com `ClientMTime` = esse `mtime`, `MIME` vazio (o serviço detecta), `CreatedBy` = o usuário da importação e `OnConflict` `rename` quando não havia entrada (nunca sobrescreve um arquivo do usuário; o P02A dá o nome livre `nome (2).ext`) ou `version` quando havia (o arquivo mudou na origem, ou uma execução anterior parou entre o `PutFile` e o passo 5 — assim uma retomada nunca cria outro nome; no pior caso, a parada logo depois do `COMMIT` do `PutFile`, o arquivo ganha uma versão repetida). Se o `PutFile` devolver `files.ErrBlobMissing` (uma purga soltou o mesmo conteúdo entre o `Put` e o `PutFile`), repete os passos 3 e 4 uma vez;
    5. grava a entrada como `done` com um contexto que não é cancelado (`context.WithoutCancel`), para não perder o registro se o worker estiver parando; `Imported` += 1, `Bytes` += tamanho.
  - A entrada guarda o SHA-256 só como registro do que já veio; não segura o conteúdo. Um arquivo importado que o usuário apagou não volta numa nova importação enquanto não mudar na origem; apagar e purgar a pasta de destino inteira apaga as entradas (`ON DELETE CASCADE`), e a importação seguinte traz tudo de novo.
  - Cada tentativa começa gravando o estado `running` com os contadores zerados; os contadores vão para o banco a cada 2 s e no fim. Com o `ctx` cancelado, `Handle` grava os contadores e devolve `ctx.Err()` (a fila devolve o job sem gastar a tentativa). No fim: `done`, com o último erro de arquivo (se houve) em `LastError`.
  - O `PutFile` recebe o `ctx` do job, que carrega `jobs.PriorityBackfill`: os `probe` dos arquivos importados nascem com essa prioridade.

- [ ] **Step 1: Write the failing tests**

`server/internal/importer/helpers_test.go`:

```go
package importer_test

type created struct {
	node     files.Node
	version  files.Version
	priority int
}

type env struct {
	w            *filestest.World
	q            *jobs.Queue
	im           *importer.Importer
	mu           sync.Mutex
	versions     []created
	afterVersion func(n int) // called with the number of versions created so far
}

// newEnv builds an importer over a files world; with running, a queue runs import jobs.
func newEnv(t *testing.T, running bool) *env {
	t.Helper()
	w := filestest.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	q := jobs.New(w.Store, w.DSN, jobs.Options{PollInterval: 50 * time.Millisecond, BackoffBase: time.Millisecond,
		BackoffMax: 10 * time.Millisecond, Logger: log})
	e := &env{w: w, q: q, im: importer.New(w.Store, w.Files, w.Blobs, q, log)}
	w.Files.OnVersionCreated(func(ctx context.Context, _ pgx.Tx, n files.Node, v files.Version) error {
		e.mu.Lock()
		e.versions = append(e.versions, created{node: n, version: v, priority: jobs.PriorityFrom(ctx, -1)})
		count, after := len(e.versions), e.afterVersion
		e.mu.Unlock()
		if after != nil {
			after(count)
		}
		return nil
	})
	if running {
		e.im.Register(q)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- q.Run(ctx) }()
		t.Cleanup(func() { cancel(); <-done })
	}
	return e
}

// tree writes the given files (slash-separated paths) under a new temporary directory.
func tree(t *testing.T, contents map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range contents {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// run starts an import and waits until the running queue finishes it.
func (e *env) run(t *testing.T, req importer.Request) importer.Status {
	t.Helper()
	id, err := e.im.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	var s importer.Status
	deadline := time.Now().Add(30 * time.Second)
	for {
		if s, err = e.im.Status(context.Background(), id); err == nil && (s.State == "done" || s.State == "failed") {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("import did not finish: %+v, %v", s, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// paths returns the display path of every node the imports created, and how many distinct nodes.
// A version whose transaction was rolled back (an interrupted PutFile) was seen by the hook but
// left no node; it is skipped.
func (e *env) paths(t *testing.T) (map[string]bool, int) {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	out, nodes := map[string]bool{}, map[uuid.UUID]bool{}
	for _, c := range e.versions {
		p, _, err := e.w.Files.Location(context.Background(), c.node.ID)
		if kind, _ := codeOf(err); kind == apperr.NotFound {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		out[p], nodes[c.node.ID] = true, true
	}
	return out, len(nodes)
}

func codeOf(err error) (apperr.Kind, string) {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Kind, ae.Code
	}
	return "", ""
}

// renamed reports a path with the free name the "rename" policy gives ("a (2).txt").
func renamed(paths map[string]bool) bool {
	for p := range paths {
		if regexp.MustCompile(` \(\d+\)(\.[^/]*)?$`).MatchString(p) {
			return true
		}
	}
	return false
}

// losingStore loses the content of its first Put, as when a purge releases the same content
// between the importer's Put and its PutFile.
type losingStore struct {
	blob.Store
	lost atomic.Bool
}

func (s *losingStore) Put(ctx context.Context, r io.Reader) (string, int64, error) {
	sha, size, err := s.Store.Put(ctx, r)
	if err == nil && s.lost.CompareAndSwap(false, true) {
		err = s.Store.Delete(ctx, sha)
	}
	return sha, size, err
}
```

`server/internal/importer/importer_test.go`:

```go
package importer_test

func TestStartValidates(t *testing.T) {
	e := newEnv(t, false)
	src := tree(t, map[string]string{"a.txt": "a"})
	cases := []struct {
		req  importer.Request
		kind apperr.Kind
		code string
	}{
		{importer.Request{SourceDir: filepath.Join(src, "missing"), UserEmail: e.w.Email}, apperr.Invalid, "source_not_found"},
		{importer.Request{SourceDir: filepath.Join(src, "a.txt"), UserEmail: e.w.Email}, apperr.Invalid, "source_not_directory"},
		{importer.Request{SourceDir: src, UserEmail: "nobody@example.test"}, apperr.Invalid, "user_not_found"},
		{importer.Request{SourceDir: src, UserEmail: e.w.Email, Into: "/a/../b"}, apperr.Invalid, "invalid_destination"},
	}
	for _, c := range cases {
		_, err := e.im.Start(context.Background(), c.req)
		if kind, code := codeOf(err); kind != c.kind || code != c.code {
			t.Errorf("%+v: got %s/%s (%v), want %s/%s", c.req, kind, code, err, c.kind, c.code)
		}
	}
}

func TestStartQueuesABackfillJob(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	src := tree(t, map[string]string{"a.txt": "a"})
	id, err := e.im.Start(ctx, importer.Request{SourceDir: src, UserEmail: strings.ToUpper(e.w.Email), Into: "Imported//2024/"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := e.im.Status(ctx, id)
	if err != nil || s.State != "queued" || s.DestPath != "/Imported/2024" || s.SourceDir != src {
		t.Errorf("status = %+v, %v", s, err)
	}
	var prio int32
	var payload []byte
	c, _ := pgx.Connect(ctx, e.w.DSN)
	defer c.Close(ctx)
	if err := c.QueryRow(ctx, "SELECT priority, payload FROM jobs WHERE kind = 'import'").Scan(&prio, &payload); err != nil {
		t.Fatal(err)
	}
	var p struct {
		ImportID uuid.UUID `json:"import_id"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || prio != jobs.PriorityBackfill || p.ImportID != id {
		t.Errorf("job priority %d, payload %s", prio, payload)
	}
}

func TestStartRefusesTheSameImportTwice(t *testing.T) {
	e := newEnv(t, false)
	src := tree(t, map[string]string{"a.txt": "a"})
	req := importer.Request{SourceDir: src, UserEmail: e.w.Email, Into: "/Imported"}
	if _, err := e.im.Start(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if _, code := codeOf(func() error { _, err := e.im.Start(context.Background(), req); return err }()); code != "import_in_progress" {
		t.Errorf("second Start: code %q", code)
	}
	req.Into = "/Elsewhere"
	if _, err := e.im.Start(context.Background(), req); err != nil {
		t.Errorf("another destination must be allowed: %v", err)
	}
}
```

`server/internal/importer/walk_test.go`:

```go
package importer_test

func TestImportRecreatesTheTreeWithNamesAndDates(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "alpha", "Photos/2023/pic.png": "png-bytes", "Photos/notes.md": "# n", "empty.txt": ""})
	mtime := time.Date(2020, 1, 2, 3, 4, 5, 123456789, time.UTC)
	if err := os.Chtimes(filepath.Join(src, "a.txt"), mtime, mtime); err != nil {
		t.Fatal(err)
	}
	s := e.run(t, importer.Request{SourceDir: src, UserEmail: e.w.Email, Into: "/Imported"})
	if s.State != "done" || s.Imported != 4 || s.Skipped != 0 || s.Ignored != 0 || s.Failed != 0 || s.Bytes != 17 {
		t.Fatalf("status = %+v", s)
	}
	got, _ := e.paths(t)
	want := map[string]bool{"/Imported/a.txt": true, "/Imported/Photos/2023/pic.png": true, "/Imported/Photos/notes.md": true, "/Imported/empty.txt": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("created %v", got)
	}
	for _, c := range e.versions {
		if c.node.Name != "a.txt" {
			continue
		}
		if c.version.ClientMTime == nil || !c.version.ClientMTime.Equal(mtime.Truncate(time.Microsecond)) {
			t.Errorf("a.txt client mtime = %v", c.version.ClientMTime)
		}
		r, err := e.w.Blobs.Open(context.Background(), c.version.BlobSHA256)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		r.Close()
		if string(b) != "alpha" {
			t.Errorf("a.txt content = %q", b)
		}
	}
}

func TestImportedFilesProbeAtBackfillPriority(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "a", "b.txt": "b"})
	e.run(t, importer.Request{SourceDir: src, UserEmail: e.w.Email})
	if len(e.versions) != 2 {
		t.Fatalf("versions = %d", len(e.versions))
	}
	for _, c := range e.versions {
		if c.priority != jobs.PriorityBackfill {
			t.Errorf("%s was created with priority %d in its context, want %d (the probe hook uses it)", c.node.Name, c.priority, jobs.PriorityBackfill)
		}
	}
}

func TestImportRerunSkipsUnchangedFiles(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "a", "b/c.txt": "c"})
	req := importer.Request{SourceDir: src, UserEmail: e.w.Email, Into: "/Imported"}
	e.run(t, req)
	again := e.run(t, req)
	if again.State != "done" || again.Imported != 0 || again.Skipped != 2 || len(e.versions) != 2 {
		t.Errorf("second run: %+v, %d versions in total", again, len(e.versions))
	}
}

func TestImportPicksUpChangedAndNewFiles(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "one", "keep.txt": "k"})
	req := importer.Request{SourceDir: src, UserEmail: e.w.Email}
	e.run(t, req)
	later := time.Now().Add(time.Hour)
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(filepath.Join(src, "a.txt"), later, later)
	if err := os.WriteFile(filepath.Join(src, "b.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := e.run(t, req)
	if s.Imported != 2 || s.Skipped != 1 {
		t.Errorf("status = %+v", s)
	}
	paths, nodes := e.paths(t)
	if nodes != 3 || !paths["/b.txt"] || renamed(paths) {
		t.Errorf("nodes = %d, paths = %v", nodes, paths)
	}
	var a []created
	for _, c := range e.versions {
		if c.node.Name == "a.txt" {
			a = append(a, c)
		}
	}
	if len(a) != 2 || a[0].node.ID != a[1].node.ID || a[1].version.VersionNo != a[0].version.VersionNo+1 {
		t.Errorf("the changed file must become the next version of the same node: %+v", a)
	}
}

func TestImportResumesAfterInterruption(t *testing.T) {
	e := newEnv(t, false)
	contents := map[string]string{}
	for i := range 30 {
		contents[fmt.Sprintf("f%02d.txt", i)] = fmt.Sprintf("file %d", i)
	}
	src := tree(t, contents)
	id, err := e.im.Start(context.Background(), importer.Request{SourceDir: src, UserEmail: e.w.Email, Into: "/Imported"})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]uuid.UUID{"import_id": id})
	job := jobs.Job{ID: uuid.Must(uuid.NewV7()), Kind: importer.JobKind, Payload: payload, Attempt: 1}

	ctx, cancel := context.WithCancel(jobs.WithPriority(context.Background(), jobs.PriorityBackfill))
	e.afterVersion = func(n int) {
		if n == 10 {
			cancel() // what a shutdown does in the middle of a PutFile
		}
	}
	if err := e.im.Handle(ctx, job); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted Handle = %v, want context.Canceled", err)
	}
	e.afterVersion = nil
	if err := e.im.Handle(jobs.WithPriority(context.Background(), jobs.PriorityBackfill), job); err != nil {
		t.Fatal(err)
	}
	s, _ := e.im.Status(context.Background(), id)
	paths, nodes := e.paths(t)
	if s.State != "done" || s.Imported+s.Skipped != 30 || nodes != 30 {
		t.Errorf("status %+v, %d distinct nodes", s, nodes)
	}
	if renamed(paths) {
		t.Errorf("the resumed import duplicated a file: %v", paths)
	}
}

func TestImportNeverWritesToSource(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "a", "d/b.txt": "b"})
	snapshot := func() string {
		var b strings.Builder
		_ = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			fi, _ := d.Info()
			fmt.Fprintf(&b, "%s %d %v %v\n", p, fi.Size(), fi.ModTime().UnixNano(), fi.Mode())
			return nil
		})
		return b.String()
	}
	for _, p := range []string{filepath.Join(src, "d", "b.txt"), filepath.Join(src, "a.txt")} {
		_ = os.Chmod(p, 0o444)
	}
	_ = os.Chmod(filepath.Join(src, "d"), 0o555)
	_ = os.Chmod(src, 0o555)
	t.Cleanup(func() { _ = os.Chmod(src, 0o755); _ = os.Chmod(filepath.Join(src, "d"), 0o755) })
	before := snapshot()
	if s := e.run(t, importer.Request{SourceDir: src, UserEmail: e.w.Email}); s.State != "done" || s.Imported != 2 {
		t.Fatalf("status = %+v", s)
	}
	if after := snapshot(); after != before {
		t.Errorf("the source changed:\n%s\nbecame\n%s", before, after)
	}
}

func TestImportIgnoresJunkAndSymlinks(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "a", ".DS_Store": "x", "._a.txt": "x", "Thumbs.db": "x", "desktop.ini": "x",
		"@eaDir/a.txt/SYNOFILE_THUMB_M.jpg": "x", ".Trashes/old.txt": "x"})
	outside := tree(t, map[string]string{"secret.txt": "outside the source"})
	if err := os.Symlink(filepath.Join(src, "a.txt"), filepath.Join(src, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "linkdir")); err != nil {
		t.Fatal(err)
	}
	s := e.run(t, importer.Request{SourceDir: src, UserEmail: e.w.Email})
	if s.Imported != 1 || s.Ignored != 8 || s.Failed != 0 {
		t.Errorf("status = %+v", s)
	}
	if paths, _ := e.paths(t); !reflect.DeepEqual(paths, map[string]bool{"/a.txt": true}) {
		t.Errorf("created %v", paths)
	}
}

func TestImportCountsUnreadableFilesAsFailed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read anything")
	}
	e := newEnv(t, true)
	src := tree(t, map[string]string{"ok.txt": "ok", "secret.txt": "s"})
	secret := filepath.Join(src, "secret.txt")
	if err := os.Chmod(secret, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(secret, 0o644) })
	s := e.run(t, importer.Request{SourceDir: src, UserEmail: e.w.Email})
	if s.State != "done" || s.Imported != 1 || s.Failed != 1 || !strings.HasPrefix(s.LastError, "secret.txt: ") {
		t.Errorf("status = %+v", s)
	}
}

func TestImportPutsContentAgainWhenItWasReleased(t *testing.T) {
	e := newEnv(t, false)
	lossy := &losingStore{Store: e.w.Blobs}
	im := importer.New(e.w.Store, e.w.Files, lossy, e.q, slog.New(slog.NewTextHandler(io.Discard, nil)))
	src := tree(t, map[string]string{"a.txt": "alpha"})
	id, err := im.Start(context.Background(), importer.Request{SourceDir: src, UserEmail: e.w.Email})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]uuid.UUID{"import_id": id})
	job := jobs.Job{ID: uuid.Must(uuid.NewV7()), Kind: importer.JobKind, Payload: payload, Attempt: 1}
	if err := im.Handle(jobs.WithPriority(context.Background(), jobs.PriorityBackfill), job); err != nil {
		t.Fatal(err)
	}
	s, _ := im.Status(context.Background(), id)
	if !lossy.lost.Load() || s.State != "done" || s.Imported != 1 || s.Failed != 0 {
		t.Errorf("lost=%v status=%+v", lossy.lost.Load(), s)
	}
}

func TestImportOfAVanishedSourceFails(t *testing.T) {
	e := newEnv(t, false)
	src := tree(t, map[string]string{"a.txt": "a"})
	id, err := e.im.Start(context.Background(), importer.Request{SourceDir: src, UserEmail: e.w.Email})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]uuid.UUID{"import_id": id})
	if err := e.im.Handle(context.Background(), jobs.Job{ID: uuid.Must(uuid.NewV7()), Kind: importer.JobKind, Payload: payload, Attempt: 1}); err != nil {
		t.Fatalf("Handle = %v, want nil (retrying cannot help)", err)
	}
	s, _ := e.im.Status(context.Background(), id)
	if s.State != "failed" || s.LastError != "source directory "+src+" is not visible to this worker" {
		t.Errorf("status = %+v", s)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/importer/`
Expected: FAIL de compilação (o pacote `importer` não existe).

- [ ] **Step 3: Criar a migração e as consultas, e gerar**

`server/internal/store/migrations/00022_imports.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE imports (
    id             uuid PRIMARY KEY,
    user_id        uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    dest_id        uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    dest_path      text NOT NULL,
    source_dir     text NOT NULL,
    state          text NOT NULL DEFAULT 'queued'
                   CHECK (state IN ('queued', 'running', 'done', 'failed')),
    files_imported bigint NOT NULL DEFAULT 0,
    files_skipped  bigint NOT NULL DEFAULT 0,
    files_ignored  bigint NOT NULL DEFAULT 0,
    files_failed   bigint NOT NULL DEFAULT 0,
    bytes_imported bigint NOT NULL DEFAULT 0,
    last_error     text NOT NULL DEFAULT '',
    created_at     timestamptz NOT NULL DEFAULT now(),
    updated_at     timestamptz NOT NULL DEFAULT now()
);
-- One active import per source directory and destination folder.
CREATE UNIQUE INDEX imports_active_idx ON imports (dest_id, source_dir) WHERE state IN ('queued', 'running');

-- One row per source file brought into a destination folder. A later run skips the file while its
-- size and modification time match; 'pending' marks a file whose PutFile may not have happened.
CREATE TABLE import_entries (
    dest_id     uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    source_path text NOT NULL,
    size        bigint NOT NULL,
    mtime       timestamptz NOT NULL,
    sha256      text NOT NULL,
    state       text NOT NULL CHECK (state IN ('pending', 'done')),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (dest_id, source_path)
);

-- +goose Down
DROP TABLE import_entries;
DROP TABLE imports;
```

`server/internal/store/queries/imports.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: ImportUserIDByEmail :one
-- users belongs to P02 part A; the contract has no lookup by e-mail.
SELECT id FROM users WHERE lower(email) = lower(sqlc.arg(email));

-- name: InsertImport :exec
INSERT INTO imports (id, user_id, dest_id, dest_path, source_dir)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(dest_id), sqlc.arg(dest_path), sqlc.arg(source_dir));

-- name: GetImport :one
SELECT id, user_id, dest_id, dest_path, source_dir, state, files_imported, files_skipped,
       files_ignored, files_failed, bytes_imported, last_error
FROM imports WHERE id = sqlc.arg(id);

-- name: SetImportState :exec
UPDATE imports SET state = sqlc.arg(state), last_error = sqlc.arg(last_error), updated_at = now()
WHERE id = sqlc.arg(id);

-- name: SetImportCounts :exec
UPDATE imports
SET files_imported = sqlc.arg(files_imported), files_skipped = sqlc.arg(files_skipped),
    files_ignored = sqlc.arg(files_ignored), files_failed = sqlc.arg(files_failed),
    bytes_imported = sqlc.arg(bytes_imported), last_error = sqlc.arg(last_error), updated_at = now()
WHERE id = sqlc.arg(id);

-- name: GetImportEntry :one
SELECT size, mtime, sha256, state FROM import_entries
WHERE dest_id = sqlc.arg(dest_id) AND source_path = sqlc.arg(source_path);

-- name: UpsertImportEntry :exec
INSERT INTO import_entries (dest_id, source_path, size, mtime, sha256, state)
VALUES (sqlc.arg(dest_id), sqlc.arg(source_path), sqlc.arg(size), sqlc.arg(mtime), sqlc.arg(sha256), sqlc.arg(state))
ON CONFLICT (dest_id, source_path)
DO UPDATE SET size = EXCLUDED.size, mtime = EXCLUDED.mtime, sha256 = EXCLUDED.sha256,
              state = EXCLUDED.state, updated_at = now();
```

Run: `make server-generate`
Expected: `imports.sql.go` com os sete métodos e os parâmetros de "Fatos verificados" (`InsertImportParams{ID, UserID, DestID, DestPath, SourceDir}`, `SetImportCountsParams{FilesImported, FilesSkipped, FilesIgnored, FilesFailed, BytesImported, LastError, ID}`, `UpsertImportEntryParams{DestID, SourcePath, Size, Mtime, Sha256, State}`).

- [ ] **Step 4: Implement `importer.go` and `walk.go`**

Conforme o Produces. Em `Start`: `filepath.Abs` e `filepath.Clean` da origem; segmentos de `Into` separados por `/`, ignorando vazios, com `.` e `..` recusados (`invalid_destination`), e um `apperr.Invalid` de `EnsureFolder` também vira `invalid_destination`; `InsertImport` e `EnqueueTx` (`UniqueKey` = id da importação, `Priority` = `PriorityBackfill`) na mesma `st.InTx`, com a violação de unicidade `23505` de `imports_active_idx` virando `apperr.New(apperr.Conflict, "import_in_progress", ...)`. `Register` usa `KindOptions{Concurrency: 1, Timeout: 24 * time.Hour, MaxAttempts: 3}` e um `OnFailed` que grava `failed` com o erro.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/importer/`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(importer): import an existing collection safely, resumably and at backfill priority"
```

---

### Task 13: Linha de comando — `worker`, `serve --with-worker`, `admin import` e as tarefas agendadas

**Files:**
- Create: `server/internal/cli/background.go` (montagem comum e tarefas agendadas), `server/internal/cli/worker.go`, `server/internal/cli/admin_import.go`, `server/internal/httpapi/worker_listener.go`
- Modify: `server/internal/config/config.go`, `server/internal/cli/wire.go` (`run` sem o `ticker` de limpeza de uploads), `server/internal/cli/cli.go` (uso e despacho), `server/internal/cli/serve.go` (`--with-worker`, `Deps.Queue`, `Deps.Thumbs`, coletores), `server/internal/cli/admin.go` (subcomando `import`), `server/internal/cli/healthcheck.go` (`--metrics`)
- Test: `server/internal/config/config_test.go`, `server/internal/httpapi/worker_listener_test.go` (pacote interno), `server/internal/cli/background_test.go`, `server/internal/cli/worker_test.go`, `server/internal/cli/admin_import_test.go`
- Create (Steps 7 a 11, contrato §4.14): `server/internal/importer/survey.go`
- Modify (Steps 7 a 11): `server/internal/importer/walk.go` (a regra do percurso vira uma função que `Survey` também usa), `server/internal/pipeline/detect.go` (`TypeByExtension`), `server/internal/cli/admin_import.go` (`--dry-run`)
- Test (Steps 7 a 11): `server/internal/importer/survey_test.go`, `server/internal/pipeline/detect_test.go`, `server/internal/cli/admin_import_test.go`, `server/internal/cli/worker_test.go`

**Interfaces:**
- Consumes: tudo das Tasks 2 a 12, inclusive `jobs.Queue.Health` (Task 4), e, nos Steps 7 a 11, a tabela de extensões de `DetectType` e `MediaKind` (Task 7), a regra do percurso de `Handle` e os auxiliares de teste `tree` e `codeOf` (Task 12); a raiz de composição do P02A em `cli/wire.go` (`newApp(cfg, st, log)`, os campos `cfg`, `store`, `files`, `blobs`, `content`, `uploads` e `hub` de `app`, `(*app).deps` e `(*app).run`), `upload.Service.Cleanup` e `runAdmin` (P02A, Tasks 5, 15 e 17); `cli.runHTTP`, `run`, `freeAddr`, `getJSON` e o código de `sfm healthcheck` (P01, Task 7); `metrics.New`, `(*metrics.Registry).Handler` e `Registerer` (P01, Task 8); `WriteProblem`, `CodeNotReady`, `CodeNotFound` e `gen.Health` (P01); `filestest.World`, `filestest.SecretKeyBase64`.
- Produces:
  ```go
  package config

  // Config gains (P02 part B):
  //	ProbeConcurrency int           // SFM_PROBE_CONCURRENCY  default 2; 1..64
  //	ToolTimeout      time.Duration // SFM_TOOL_TIMEOUT       default 2m; > 0
  //	ToolMemoryMB     int           // SFM_TOOL_MEMORY_MB     default 2048; 0 disables the limit
  // (TrashRetention and VersionKeep come from P02 part A.)
  ```
  ```go
  package httpapi

  // NewWorkerListener is what sfm worker serves on SFM_METRICS_ADDR (contract §3.5): GET /metrics
  // from metrics, and GET /healthz, which answers {"status":"ok"} while health returns nil and a 503
  // not_ready problem otherwise (the error itself goes only to the log). Anything else is a 404 problem.
  func NewWorkerListener(log *slog.Logger, metrics http.Handler, health func() error) http.Handler
  ```
  ```go
  package cli

  // background is what every process that feeds or runs the job queue builds the same way.
  type background struct {
  	queue    *jobs.Queue
  	runs     *pipeline.Runs
  	arts     *pipeline.Artifacts
  	thumbs   *thumbs.Store
  	prober   *pipeline.Prober
  	importer *importer.Importer
  }

  // newBackground builds, over the services of a, the queue (no Run), the pipeline (publishing
  // through a.hub), the thumbnail store at <DataDir>/thumbs and the importer, and installs on
  // a.files the new-version hook and the pipeline lookup.
  func newBackground(a *app, log *slog.Logger) *background

  // work registers, for a process that runs the queue, the probe and import handlers and the
  // periodic tasks: purge-trash (1h), prune-versions (1h), uploads-cleanup (1h, a.uploads.Cleanup,
  // which P02 part A ran on a ticker in app.run), thumbs-sweep (24h) and pipeline-backfill (10m).
  func (b *background) work(a *app)

  type purger interface {
  	PurgeExpired(ctx context.Context, cutoff time.Time, limit int) (int, error)
  	PruneVersions(ctx context.Context, keep, limit int) (int, error)
  }

  const housekeepingBatch = 500

  // purgeTrash and pruneVersions call the files service in batches of housekeepingBatch until a
  // batch comes back short.
  func purgeTrash(p purger, retention time.Duration, now func() time.Time) func(context.Context) error
  func pruneVersions(p purger, keep int) func(context.Context) error
  ```
  Comandos:
  - `sfm worker`: carrega a configuração (erro → código 2), conecta e migra como `serve`, monta `a, err := newApp(cfg, st, log)` e `b := newBackground(a, log)`, chama `b.work(a)` e roda até o contexto acabar `a.run(ctx)` (o `hub.Run`: o worker publica `pipeline.progress`, e o P02A diz que todo processo que publica roda o hub) e `b.queue.Run(ctx)`; código 0. Se `SFM_METRICS_ADDR` não for vazio, escuta nele `NewWorkerListener(log, reg.Handler(), queue.Health)`, com `reg := metrics.New()` e `queue.Collector()` registrado por `reg.Registerer()`. Nunca abre `SFM_HTTP_ADDR`.
  - `sfm healthcheck --metrics`: o que o `sfm healthcheck` do P01 faz, com host e porta de `SFM_METRICS_ADDR` em vez de `SFM_HTTP_ADDR` (a mesma troca de host vazio, `0.0.0.0` ou `::` por `127.0.0.1`). Com `SFM_METRICS_ADDR` vazio: `sfm: SFM_METRICS_ADDR is not set` em `stderr`, código 1. É a verificação de saúde do `worker` no Compose (Task 14) e a que o Compose de produção (P11) pode usar.
  - `sfm serve`: sempre `newBackground(a, log)` logo depois de `newApp` (os uploads enfileiram `probe`, e a rota de miniatura e a fila na administração precisam de `Queue` e `Thumbs`: `d := a.deps(...)`, `d.Queue = b.queue`, `d.Thumbs = b.thumbs`), e registra `queue.Collector()`, `queue.StatsCollector()` e `runs.Collector()` por `reg.Registerer()`. Os dois últimos leem o banco inteiro e por isso só o `serve` os registra; o `worker` registra só o que ele mesmo fez. Com `--with-worker`, também `work` e `queue.Run` no mesmo processo.
  - `sfm admin import <dir> --user <email> [--into <pasta>] [--detach]`: o diretório pode vir antes ou depois das opções. Imprime `import <id> queued: <dir absoluto> -> <pasta>`; com `--detach`, sai com 0. Senão acompanha o estado a cada segundo, imprime `importing: <i> imported, <s> skipped, <g> ignored, <f> failed` quando os números mudam (no máximo a cada 5 s) e, uma vez, se depois de 30 s ainda estiver `queued`, `waiting for a worker to pick up the import (is "sfm worker" or "sfm serve --with-worker" running?)` em `stderr`. No fim, `import <id> done: <i> imported, <s> skipped, <g> ignored, <f> failed (<b> bytes)`; código 0, ou 1 com `sfm: <f> file(s) could not be imported; last error: <erro>` quando `f > 0`. Importação `failed`: `sfm: import <id> failed: <erro>`, código 1. Erro de `Start`: `sfm: <code>: <detail>`, como no `sfm admin user create` do P02A; código 1. Sem diretório, sem `--user` ou com argumentos a mais: `Usage: sfm admin import <dir> --user <email> [--into <folder>] [--detach]` em `stderr`, código 2. Contexto cancelado enquanto espera: `stopped waiting; import <id> continues in the background`, código 0.
  - Os `detail` de `Start` (Task 12) são exatamente: `source directory <dir> does not exist`, `<dir> is not a directory`, `no user with e-mail <email>`, `invalid destination folder <into>`, `<dir> is already being imported into <pasta>`.
  - O uso ganha as linhas `  worker                 run background jobs (probe, import, scheduled housekeeping)`, `  serve --with-worker    also run background jobs in the API process`, `  healthcheck --metrics  check /healthz on SFM_METRICS_ADDR (the worker)` e `  admin import <dir> --user <email> [--into <folder>] [--detach]`.
  - Dos Steps 7 a 11 (contrato §4.14): `sfm admin import` ganha `--dry-run`. Depois de validar os argumentos e antes de `Start`, percorre a origem uma vez com `importer.Survey` e imprime `Summary.String()` numa linha de `stdout`; um erro de `Survey` sai como os de `Start` (`sfm: <code>: <detail>`, código 1). Com `--dry-run`, sai com 0 logo depois dessa linha, sem chamar `Start`: nada é gravado (nem a importação, nem a pasta de destino, nem o job), e `--detach` não muda nada. Sem `--dry-run`, segue como acima. O erro de uso passa a `Usage: sfm admin import <dir> --user <email> [--into <folder>] [--detach] [--dry-run]`, e a linha do uso a `  admin import <dir> --user <email> [--into <folder>] [--detach] [--dry-run]`.
  ```go
  package importer

  // Summary is what a walk of the source finds before an import copies anything.
  type Summary struct {
  	Files  int64
  	Bytes  int64
  	ByKind map[string]int64 // media kind -> files
  }

  // Survey walks dir once by the rule Handle walks by (the same function: ignored names and
  // directories, links and special files) and opens no file. The media kind of each file is
  // pipeline.MediaKind(pipeline.TypeByExtension(ext), ext): the real type needs the content, which
  // the probe reads later. A name the SFM refuses is still counted (Handle counts it as failed).
  // It fails only when dir is missing or not a directory (apperr.Invalid source_not_found or
  // source_not_directory, with Start's details) or when ctx is done.
  func Survey(ctx context.Context, dir string) (Summary, error)

  // String is the line sfm admin import prints before copying, for example
  // "would import 3 files, 1536 bytes (document: 2, image: 1)": the kinds in the order of
  // pipeline.Probe.MediaKind (document, image, audio, video, archive, code, data, other), kinds with
  // no file left out, and no parentheses when there is no file at all.
  func (s Summary) String() string
  ```
  ```go
  package pipeline

  // TypeByExtension is the MIME type of the extension table (lowercase extension, no dot), or
  // application/octet-stream: what DetectType returns for an empty file.
  func TypeByExtension(ext string) string
  ```

- [ ] **Step 1: Write the failing tests**

Acrescente a `server/internal/config/config_test.go` (e acrescente os três campos novos, com os padrões, aos `want` de `TestLoadDefaults` e `TestLoadOverrides`):

```go
func TestLoadWorkerSettings(t *testing.T) {
	base := map[string]string{"SFM_DATABASE_URL": validDB, "SFM_SECRET_KEY": "BwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwc="}
	got, err := config.Load(env(base))
	if err != nil {
		t.Fatal(err)
	}
	if got.ProbeConcurrency != 2 || got.ToolTimeout != 2*time.Minute || got.ToolMemoryMB != 2048 ||
		got.TrashRetention != 720*time.Hour || got.VersionKeep != 10 {
		t.Errorf("defaults: %+v", got)
	}
	over := maps.Clone(base)
	maps.Copy(over, map[string]string{"SFM_PROBE_CONCURRENCY": "4", "SFM_TOOL_TIMEOUT": "30s", "SFM_TOOL_MEMORY_MB": "0"})
	if got, err := config.Load(env(over)); err != nil || got.ProbeConcurrency != 4 || got.ToolTimeout != 30*time.Second || got.ToolMemoryMB != 0 {
		t.Errorf("overrides: %+v, %v", got, err)
	}
	for _, bad := range []struct{ key, val string }{
		{"SFM_PROBE_CONCURRENCY", "0"}, {"SFM_PROBE_CONCURRENCY", "65"}, {"SFM_PROBE_CONCURRENCY", "two"},
		{"SFM_TOOL_TIMEOUT", "0s"}, {"SFM_TOOL_TIMEOUT", "soon"}, {"SFM_TOOL_MEMORY_MB", "-1"},
	} {
		m := maps.Clone(base)
		m[bad.key] = bad.val
		var ce *config.Error
		if _, err := config.Load(env(m)); !errors.As(err, &ce) || ce.Var != bad.key {
			t.Errorf("%s=%s: err = %v", bad.key, bad.val, err)
		}
	}
}
```

`server/internal/httpapi/worker_listener_test.go`:

```go
package httpapi

func TestWorkerListener(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	metrics := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "sfm_up 1\n") })
	var healthErr error
	h := NewWorkerListener(log, metrics, func() error { return healthErr })
	serve := func(path string) (*http.Request, *httptest.ResponseRecorder) {
		req := httptest.NewRequest("GET", path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return req, rec
	}
	req, rec := serve("/healthz")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Errorf("/healthz: %d %s", rec.Code, rec.Body)
	}
	assertRawMatchesContract(t, req, rec)
	if _, rec := serve("/metrics"); rec.Code != 200 || rec.Body.String() != "sfm_up 1\n" {
		t.Errorf("/metrics: %d %q", rec.Code, rec.Body)
	}
	healthErr = errors.New("jobs: no heartbeat for 75s: dial tcp 10.0.0.5:5432: connection refused")
	req, rec = serve("/healthz")
	if rec.Code != http.StatusServiceUnavailable || problemCode(t, rec) != "not_ready" || strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Errorf("/healthz of a stuck worker: %d %s", rec.Code, rec.Body)
	}
	assertRawMatchesContract(t, req, rec)
	for _, path := range []string{"/readyz", "/v1/server-info"} {
		if _, rec := serve(path); rec.Code != http.StatusNotFound || problemCode(t, rec) != "not_found" {
			t.Errorf("%s on the worker listener: %d %s", path, rec.Code, rec.Body)
		}
	}
}
```

`server/internal/cli/background_test.go`:

```go
package cli

type fakePurger struct {
	mu      sync.Mutex
	batches []int // what successive calls return
	cutoffs []time.Time
	keeps   []int
	limits  []int
}

func (f *fakePurger) next() int {
	n := f.batches[0]
	f.batches = f.batches[1:]
	return n
}

func (f *fakePurger) PurgeExpired(_ context.Context, cutoff time.Time, limit int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cutoffs, f.limits = append(f.cutoffs, cutoff), append(f.limits, limit)
	return f.next(), nil
}

func (f *fakePurger) PruneVersions(_ context.Context, keep, limit int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keeps, f.limits = append(f.keeps, keep), append(f.limits, limit)
	return f.next(), nil
}

func TestPurgeTrashLoopsUntilABatchIsShort(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	f := &fakePurger{batches: []int{500, 500, 3}}
	if err := purgeTrash(f, 720*time.Hour, func() time.Time { return now })(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := now.Add(-720 * time.Hour)
	if len(f.cutoffs) != 3 || f.cutoffs[0] != want || f.cutoffs[2] != want || !slices.Equal(f.limits, []int{500, 500, 500}) {
		t.Errorf("cutoffs %v, limits %v", f.cutoffs, f.limits)
	}
}

func TestPruneVersionsUsesTheConfiguredKeep(t *testing.T) {
	f := &fakePurger{batches: []int{2}}
	if err := pruneVersions(f, 10)(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.keeps, []int{10}) || !slices.Equal(f.limits, []int{500}) {
		t.Errorf("keeps %v, limits %v", f.keeps, f.limits)
	}
}
```

`server/internal/cli/worker_test.go`:

```go
package cli

func worldEnv(t *testing.T, w *filestest.World) map[string]string {
	return map[string]string{
		"SFM_DATABASE_URL": w.DSN, "SFM_SECRET_KEY": filestest.SecretKeyBase64, "SFM_DATA_DIR": w.DataDir,
		"SFM_HTTP_ADDR": freeAddr(t), "SFM_METRICS_ADDR": freeAddr(t), "SFM_LOG_LEVEL": "error",
	}
}

// startCommand runs "sfm <args>" until the test ends, once /healthz on healthAddr answers 200, and
// checks that it exits with 0 when cancelled.
func startCommand(t *testing.T, env map[string]string, healthAddr string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { code, _, _ := run(t, ctx, env, args...); done <- code }()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if code, _ := getJSON(t, "http://"+healthAddr+"/healthz"); code == 200 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("sfm %v did not become healthy", args)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Cleanup(func() {
		cancel()
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("sfm %v exited with %d", args, code)
			}
		case <-time.After(15 * time.Second):
			t.Errorf("sfm %v did not stop", args)
		}
	})
}

func scalar(t *testing.T, dsn, sql string, args ...any) int {
	t.Helper()
	c, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(context.Background())
	var n int
	if err := c.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAdminImportThroughABackgroundProcess(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	for _, c := range []struct {
		args   []string
		health string // the variable whose address serves /healthz
	}{{[]string{"worker"}, "SFM_METRICS_ADDR"}, {[]string{"serve", "--with-worker"}, "SFM_HTTP_ADDR"}} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			w := filestest.New(t)
			env := worldEnv(t, w)
			startCommand(t, env, env[c.health], c.args...)
			src := t.TempDir()
			png := samples.PNG(64, 48)
			for name, body := range map[string][]byte{"pic.png": png, "notes.txt": []byte("hello"), ".DS_Store": []byte("x")} {
				if err := os.WriteFile(filepath.Join(src, name), body, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			code, out, errs := run(t, context.Background(), env, "admin", "import", src, "--user", w.Email, "--into", "/Imported")
			if code != 0 || !strings.Contains(out, "done: 2 imported, 0 skipped, 1 ignored, 0 failed") {
				t.Fatalf("code %d\nstdout %s\nstderr %s", code, out, errs)
			}
			deadline := time.Now().Add(30 * time.Second)
			for scalar(t, w.DSN, "SELECT count(*) FROM pipeline_runs WHERE status = 'ready'") != 2 {
				if time.Now().After(deadline) {
					t.Fatal("the probes of the imported files did not finish")
				}
				time.Sleep(100 * time.Millisecond)
			}
			sum := sha256.Sum256(png)
			if !thumbs.NewStore(filepath.Join(w.DataDir, "thumbs"), toolrun.Options{}).Has(hex.EncodeToString(sum[:])) {
				t.Error("no thumbnail for the imported picture")
			}
		})
	}
}

func TestServeWithoutWorkerLeavesJobsQueued(t *testing.T) {
	w := filestest.New(t)
	env := worldEnv(t, w)
	startCommand(t, env, env["SFM_HTTP_ADDR"], "serve")
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := run(t, context.Background(), env, "admin", "import", "--detach", "--user", w.Email, src); code != 0 {
		t.Fatalf("code %d: %s", code, errs)
	}
	time.Sleep(time.Second)
	if n := scalar(t, w.DSN, "SELECT count(*) FROM imports WHERE state = 'queued'"); n != 1 {
		t.Errorf("queued imports = %d; serve without --with-worker must not run jobs", n)
	}
}

func TestWorkerServesHealthAndMetricsOnTheMetricsAddress(t *testing.T) {
	w := filestest.New(t)
	env := worldEnv(t, w)
	startCommand(t, env, env["SFM_METRICS_ADDR"], "worker")
	if code, body := getJSON(t, "http://"+env["SFM_METRICS_ADDR"]+"/healthz"); code != 200 || body["status"] != "ok" {
		t.Errorf("/healthz = %d %v", code, body)
	}
	if conn, err := net.DialTimeout("tcp", env["SFM_HTTP_ADDR"], time.Second); err == nil {
		conn.Close()
		t.Error("the worker must not listen on SFM_HTTP_ADDR")
	}
	if code, _, errs := run(t, context.Background(), env, "healthcheck", "--metrics"); code != 0 {
		t.Errorf("healthcheck --metrics = %d: %s", code, errs)
	}
	// Every periodic task runs once right after the worker starts.
	scheduled := func(out string) bool {
		for _, name := range []string{"jobs-cleanup", "purge-trash", "prune-versions", "uploads-cleanup", "thumbs-sweep", "pipeline-backfill"} {
			if !strings.Contains(out, `sfm_scheduled_runs_total{name="`+name+`",outcome="ok"} 1`) {
				return false
			}
		}
		return true
	}
	var out string
	deadline := time.Now().Add(15 * time.Second)
	for !scheduled(out) {
		if time.Now().After(deadline) {
			t.Fatalf("worker metrics:\n%s", out)
		}
		time.Sleep(100 * time.Millisecond)
		if resp, err := http.Get("http://" + env["SFM_METRICS_ADDR"] + "/metrics"); err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			out = string(b)
		}
	}
	if !strings.Contains(out, "sfm_build_info") {
		t.Errorf("worker metrics lack sfm_build_info:\n%s", out)
	}
}

func TestHealthcheckMetricsNeedsTheAddress(t *testing.T) {
	code, _, errs := run(t, context.Background(), map[string]string{"SFM_METRICS_ADDR": ""}, "healthcheck", "--metrics")
	if code != 1 || !strings.Contains(errs, "sfm: SFM_METRICS_ADDR is not set") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
	if code, _, _ := run(t, context.Background(), map[string]string{"SFM_METRICS_ADDR": freeAddr(t)}, "healthcheck", "--metrics"); code != 1 {
		t.Errorf("nothing listening: code %d, want 1", code)
	}
}
```

`server/internal/cli/admin_import_test.go`:

```go
package cli

func TestAdminImportDetachPrintsTheID(t *testing.T) {
	w := filestest.New(t)
	env := worldEnv(t, w)
	src := t.TempDir()
	code, out, errs := run(t, context.Background(), env, "admin", "import", "--user", w.Email, "--detach", src)
	if code != 0 || !regexp.MustCompile(`^import [0-9a-f-]{36} queued: `+regexp.QuoteMeta(src)+` -> /\n$`).MatchString(out) {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errs)
	}
}

func TestAdminImportErrors(t *testing.T) {
	w := filestest.New(t)
	env := worldEnv(t, w)
	src := t.TempDir()
	missing := filepath.Join(src, "missing")
	cases := []struct {
		args   []string
		code   int
		stderr string
	}{
		{[]string{"admin", "import"}, 2, "Usage: sfm admin import <dir> --user <email>"},
		{[]string{"admin", "import", src}, 2, "Usage: sfm admin import <dir> --user <email>"},
		{[]string{"admin", "import", src, "--user", "nobody@example.test"}, 1, "sfm: user_not_found: no user with e-mail nobody@example.test\n"},
		{[]string{"admin", "import", missing, "--user", w.Email}, 1, "sfm: source_not_found: source directory " + missing + " does not exist\n"},
	}
	for _, c := range cases {
		code, _, errs := run(t, context.Background(), env, c.args...)
		if code != c.code || !strings.Contains(errs, c.stderr) {
			t.Errorf("%v: code %d, stderr %q", c.args, code, errs)
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/config/ ./internal/httpapi/ ./internal/cli/`
Expected: FAIL de compilação (`ProbeConcurrency`, `NewWorkerListener`, `purgeTrash`, `pruneVersions` e os demais não existem).

- [ ] **Step 3: Implement the configuration and `NewWorkerListener`**

Conforme as interfaces. Inteiros com `strconv.Atoi`; durações com `time.ParseDuration`; erro como `*config.Error` com a variável. `NewWorkerListener` usa um `http.ServeMux` próprio: `GET /metrics` vai para o handler recebido; `GET /healthz` escreve `gen.Health{Status: "ok"}` como JSON quando `health()` é `nil`, e senão `WriteProblem(..., CodeNotReady, "the job queue is not working")` com 503 (o erro de `health` só no log, em `Warn`); qualquer outra rota, `WriteProblem(..., CodeNotFound, "")`.

- [ ] **Step 4: Implement `background.go`, `worker.go`, `admin_import.go` and the changes to `serve` and `admin`**

Conforme as interfaces. Pontos que elas não fixam:

- `newBackground`: `jobs.New(a.store, a.cfg.DatabaseURL, jobs.Options{Logger: log})`; `pipeline.NewRuns(a.store, a.files, a.hub, log)`; `toolrun.Options{Timeout: a.cfg.ToolTimeout, MemoryMB: <-1 quando a.cfg.ToolMemoryMB é 0, senão o valor>}`; `a.files.OnVersionCreated(runs.NewVersionHook(queue))` e `a.files.SetPipelineLookup(runs.Lookup)`. Ela é chamada uma vez por processo, logo depois de `newApp`, em `serve`, em `worker` e em `admin import` (que não roda o hub: ele só enfileira, e o `node.changed` da pasta de destino sai pelo gatilho de `changes` do P02A).
- `work`: `prober.Register(queue, a.cfg.ProbeConcurrency)`, `importer.Register(queue)` e as cinco tarefas; `purge-trash` e `prune-versions` com `a.cfg.TrashRetention` e `a.cfg.VersionKeep`; `uploads-cleanup` chama `a.uploads.Cleanup(ctx)`, e o `ticker` que fazia isso em `(*app).run` sai de `wire.go` (o `run` fica só com o `hub.Run`): sem nenhum processo rodando a fila, nada disso roda, como o resto do trabalho em segundo plano; `thumbs-sweep` usa `a.blobs.Stat` para saber se o blob existe; `pipeline-backfill` repete `runs.Backfill(ctx, queue, housekeepingBatch)` enquanto vierem lotes cheios.
- `worker.go`: com `SFM_METRICS_ADDR`, o ouvinte de `NewWorkerListener` sobe com `runHTTP` (P01) e para com o mesmo contexto; `queue.Run` roda na goroutine principal do comando, e o comando só sai depois que os dois terminaram.
- `healthcheck.go`: `--metrics` só troca a variável de onde vêm host e porta; o resto (tempo máximo de 2 s, código 0 só com 200) é o do P01, reusado pela função que o item 12 de "A verificar no início" encontrou.
- `serve --with-worker`: o `queue.Run` vai numa goroutine com o mesmo contexto do servidor HTTP; `serve` só sai depois que os dois terminaram.
- `admin import`: `flag.NewFlagSet("admin import", flag.ContinueOnError)` com `--user`, `--into` e `--detach`. O diretório pode vir antes, entre ou depois das opções: depois do primeiro `Parse`, o primeiro argumento que sobrou é o diretório e os seguintes passam por `Parse` de novo; sobrar mais de um argumento é erro de uso (código 2).

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/config/ ./internal/httpapi/... ./internal/cli/`
Expected: `ok` nos três pacotes, incluindo os testes do P01 e do P02A em `cli`.

Run: `make server-build && server/bin/sfm --help | grep -E 'worker|healthcheck --metrics|admin import'`
Expected: as quatro linhas novas do uso.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(cli): add the worker command, serve --with-worker and admin import"
```

- [ ] **Step 7: Write the failing tests for the import summary and `--dry-run`**

`server/internal/importer/survey_test.go`:

```go
package importer_test

func TestSurveyCountsWhatAnImportWouldBringIn(t *testing.T) {
	src := tree(t, map[string]string{
		"a.txt":              "hello",          // document
		"docs/report.pdf":    "%PDF-1.4 fake",  // document, by its extension: the survey reads no content
		"photos/IMG_1.JPG":   "jpeg",           // image
		"music/song.mp3":     "mp3",            // audio
		"code/main.go":       "package main\n", // code
		"notes":              "x",              // other: no extension
		".DS_Store":          "ds",             // ignored
		"photos/._IMG_1.JPG": "appledouble",    // ignored
		"@eaDir/thumb.jpg":   "t",              // inside a skipped directory
	})
	if err := os.Symlink(filepath.Join(src, "a.txt"), filepath.Join(src, "link.txt")); err != nil {
		t.Fatal(err)
	}
	s, err := importer.Survey(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	want := importer.Summary{Files: 6, Bytes: 39, ByKind: map[string]int64{"document": 2, "image": 1, "audio": 1, "code": 1, "other": 1}}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("survey = %+v, want %+v", s, want)
	}
	if got := s.String(); got != "would import 6 files, 39 bytes (document: 2, image: 1, audio: 1, code: 1, other: 1)" {
		t.Errorf("line = %q", got)
	}
}

func TestSurveyChecksTheSourceLikeStart(t *testing.T) {
	src := tree(t, map[string]string{"a.txt": "a"})
	missing, file := filepath.Join(src, "missing"), filepath.Join(src, "a.txt")
	for _, c := range []struct{ dir, code, detail string }{
		{missing, "source_not_found", "source directory " + missing + " does not exist"},
		{file, "source_not_directory", file + " is not a directory"},
	} {
		_, err := importer.Survey(context.Background(), c.dir)
		var ae *apperr.Error
		if kind, code := codeOf(err); kind != apperr.Invalid || code != c.code || !errors.As(err, &ae) || ae.Detail != c.detail {
			t.Errorf("%s: %v", c.dir, err)
		}
	}
	if s, err := importer.Survey(context.Background(), t.TempDir()); err != nil || s.String() != "would import 0 files, 0 bytes" {
		t.Errorf("empty source: %q, %v", s.String(), err)
	}
}
```

Acrescente a `server/internal/pipeline/detect_test.go`:

```go
func TestTypeByExtension(t *testing.T) {
	for ext, want := range map[string]string{
		"pdf": "application/pdf", "jpg": "image/jpeg", "mp3": "audio/mpeg", "go": "text/x-go",
		"": "application/octet-stream", "xyz": "application/octet-stream",
	} {
		if got := pipeline.TypeByExtension(ext); got != want {
			t.Errorf("%q: %s, want %s", ext, got, want)
		}
		// An empty file is typed by the same table.
		if got, err := pipeline.DetectType(writeTemp(t, "f."+ext, nil), ext, 0); err != nil || got != want {
			t.Errorf("DetectType of an empty .%s file: %s, %v", ext, got, err)
		}
	}
}
```

Em `server/internal/cli/admin_import_test.go`, `TestAdminImportDetachPrintsTheID` (Step 1) passa a esperar, antes da linha do id, o resumo da origem vazia:

```go
	if code != 0 || !regexp.MustCompile(`^would import 0 files, 0 bytes\nimport [0-9a-f-]{36} queued: `+regexp.QuoteMeta(src)+` -> /\n$`).MatchString(out) {
```

ao fim de `cases` em `TestAdminImportErrors` entra:

```go
		{[]string{"admin", "import", missing, "--user", w.Email, "--dry-run"}, 1, "sfm: source_not_found: source directory " + missing + " does not exist\n"},
```

e, no mesmo arquivo:

```go
func TestAdminImportDryRunPrintsTheSummaryAndWritesNothing(t *testing.T) {
	w := filestest.New(t)
	env := worldEnv(t, w)
	src := t.TempDir()
	for name, body := range map[string]string{"notes.txt": "hello", "pic.png": "png", ".DS_Store": "x"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, out, errs := run(t, context.Background(), env, "admin", "import", src, "--user", w.Email, "--into", "/Imported", "--dry-run")
	if code != 0 || out != "would import 2 files, 8 bytes (document: 1, image: 1)\n" {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errs)
	}
	if n := scalar(t, w.DSN, "SELECT count(*) FROM imports"); n != 0 {
		t.Errorf("imports = %d; --dry-run must record nothing", n)
	}
	if n := scalar(t, w.DSN, "SELECT count(*) FROM nodes WHERE name = 'Imported'"); n != 0 {
		t.Error("--dry-run created the destination folder")
	}
}
```

Em `server/internal/cli/worker_test.go`, em `TestAdminImportThroughABackgroundProcess` (Step 1), logo depois da verificação de `done: 2 imported, 0 skipped, 1 ignored, 0 failed`, o resumo que vem antes da cópia:

```go
			if want := fmt.Sprintf("would import 2 files, %d bytes (document: 1, image: 1)\n", len(png)+len("hello")); !strings.HasPrefix(out, want) {
				t.Errorf("stdout must start with %q:\n%s", want, out)
			}
```

- [ ] **Step 8: Run the tests to verify they fail**

Run: `cd server && go test ./internal/importer/ ./internal/pipeline/ ./internal/cli/`
Expected: FAIL de compilação (`importer.Survey`, `importer.Summary` e `pipeline.TypeByExtension` não existem).

- [ ] **Step 9: Implement `survey.go`, `TypeByExtension` and `--dry-run`**

Conforme as interfaces (Steps 7 a 11). Em `walk.go`, a decisão que `Handle` toma sobre cada entrada (ignorar o arquivo, pular o diretório inteiro, seguir) sai numa função que `Survey` também chama, para que as duas contagens nunca divirjam; a validação da origem que `Start` faz também é uma função só, com os dois códigos e textos. `Survey` usa `filepath.WalkDir`, o tamanho de `DirEntry.Info()` e a extensão em minúsculas, sem abrir arquivo; o que não consegue ler fica fora da contagem. Em `detect.go`, `DetectType` com `size == 0` passa a devolver `TypeByExtension(ext)`. Em `admin_import.go`, a opção `--dry-run` no `FlagSet` e o resumo entre a validação dos argumentos e `Start`.

- [ ] **Step 10: Run the tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/importer/ ./internal/pipeline/ ./internal/cli/`
Expected: `ok` nos três pacotes, inclusive os testes das Steps 1 a 6.

Run: `make server-build && server/bin/sfm --help | grep 'admin import'`
Expected: `  admin import <dir> --user <email> [--into <folder>] [--detach] [--dry-run]`.

- [ ] **Step 11: Commit**

```bash
git add -A
git commit -s -m "feat(cli): print what admin import would bring in, and add --dry-run"
```

---

### Task 14: Imagem, Compose, CI, fumaça e documentação

**Files:**
- Modify: `server/Dockerfile`, `infra/compose/docker-compose.yml`, `infra/compose/.env.example`, `.gitignore`, `.github/workflows/server.yml`, `infra/scripts/smoke.sh`, `README.md`, `CONTRIBUTING.md`
- Create: `infra/compose/import/.gitkeep` (vazio; o verificador de cabeçalho do P01 não olha esse nome)
- Test: `infra/scripts/smoke.sh` (passos 21 a 25), `make compose-config`, `make actionlint`

**Interfaces:**
- Consumes: `sfm worker`, `sfm healthcheck --metrics` e `sfm admin import` (Task 13); `pipeline` em `GET /v1/files/{id}` (Task 10); a rota de miniatura e `GET /v1/admin/queue` (Task 11); as métricas das Tasks 5 e 6; o `Dockerfile`, o Compose, o `.env.example` e o `smoke.sh` do P01 (Task 9: `dc`, `fail`, `finish`, `api`, `envfile`), com o que o P02A acrescentou (itens 14 e 15 de "A verificar no início"): `authed`, o token e o e-mail do admin em `token` e `admin_email`, e o `jq` que os passos dele já usam; a listagem `GET /v1/files?media_kind=` do P02A.
- Produces:
  - Imagem do servidor com `ffmpeg`, `ffprobe`, `pdfinfo`, `pdftoppm` e `prlimit`, chamados só como processos separados.
  - Serviço `worker` no Compose de desenvolvimento (contrato §3.5): mesma imagem e mesmo ambiente do `server` (extensões `x-sfm-build` e `x-sfm-env`), `command: ["worker"]`, volume `data`, `/metrics` e `/healthz` na porta 9090 do contêiner, publicada em `127.0.0.1:${SFM_WORKER_METRICS_PORT:-9091}` (o nome que o Compose de produção do P11 usa), verificação de saúde `sfm healthcheck --metrics`, subida depois de o `server` ficar saudável (é ele quem aplica as migrações).
  - `${SFM_IMPORT_DIR:-./import}` montado somente leitura em `/import` no `server` e no `worker`: uma coleção em `infra/compose/import/<pasta>` se importa com `docker compose ... exec server sfm admin import /import/<pasta> --user <email>`.
  - CI: o job `check` de `server.yml` instala `ffmpeg` e `poppler-utils` e roda `make server-test` com `SFM_TEST_REQUIRE_TOOLS=1`.
  - Passos 21 a 25 do `smoke.sh`.

- [ ] **Step 1: Write the failing smoke steps**

No topo de `infra/scripts/smoke.sh`, logo depois de `envfile="$(mktemp)"`, acrescente `importdir="$(mktemp -d)"`; no `heredoc` que escreve o `envfile`, as linhas `SFM_WORKER_METRICS_PORT=19091` e `SFM_IMPORT_DIR=$importdir`; depois de `api=...`, a linha `worker_metrics="http://127.0.0.1:19091"`. Em `finish`, `rm -f "$envfile"` passa a `rm -rf "$envfile" "$importdir"`; em `fail`, `dc logs --tail 40 server` passa a `dc logs --tail 40 server worker`.

E, antes de `echo "SMOKE PASS"`, o bloco abaixo. Ele continua a numeração do P02A, que termina no passo 20, e usa o `authed`, o `token` e o `admin_email` dos passos dele (item 14 de "A verificar no início"). Os arquivos importados são achados pela listagem do P02A filtrada por tipo de mídia, o que também confere o `files.SetMediaKind` chamado pelo `probe`.

```bash
# --- P02 part B: worker, probe, thumbnails and import ---
png_b64='iVBORw0KGgoAAAANSUhEUgAAAAgAAAAICAIAAABLbSncAAAAIklEQVR4nGL5z4AAjEgcJhgDHZAuwcLIgDD4PzE6SJcADABCKwQTznCFDQAAAABJRU5ErkJggg=='
pdf_b64='JVBERi0xLjQKMSAwIG9iago8PCAvVHlwZSAvQ2F0YWxvZyAvUGFnZXMgMiAwIFIgPj4KZW5kb2JqCjIgMCBvYmoKPDwgL1R5cGUgL1BhZ2VzIC9LaWRzIFs0IDAgUl0gL0NvdW50IDEgPj4KZW5kb2JqCjMgMCBvYmoKPDwgL1R5cGUgL0ZvbnQgL1N1YnR5cGUgL1R5cGUxIC9CYXNlRm9udCAvSGVsdmV0aWNhID4+CmVuZG9iago0IDAgb2JqCjw8IC9UeXBlIC9QYWdlIC9QYXJlbnQgMiAwIFIgL01lZGlhQm94IFswIDAgNjEyIDc5Ml0gL1Jlc291cmNlcyA8PCAvRm9udCA8PCAvRjEgMyAwIFIgPj4gPj4gL0NvbnRlbnRzIDUgMCBSID4+CmVuZG9iago1IDAgb2JqCjw8IC9MZW5ndGggNDIgPj4Kc3RyZWFtCkJUIC9GMSAyNCBUZiA3MiA3MDAgVGQgKFBhZ2UgMSBvZiAxKSBUaiBFVAplbmRzdHJlYW0KZW5kb2JqCjYgMCBvYmoKPDwgL1RpdGxlIChTbW9rZSkgL0F1dGhvciAoU0ZNKSAvQ3JlYXRpb25EYXRlIChEOjIwMjQwNTA2MDcwODA5WikgPj4KZW5kb2JqCnhyZWYKMCA3CjAwMDAwMDAwMDAgNjU1MzUgZiAKMDAwMDAwMDAwOSAwMDAwMCBuIAowMDAwMDAwMDU4IDAwMDAwIG4gCjAwMDAwMDAxMTUgMDAwMDAgbiAKMDAwMDAwMDE4NSAwMDAwMCBuIAowMDAwMDAwMzExIDAwMDAwIG4gCjAwMDAwMDA0MDMgMDAwMDAgbiAKdHJhaWxlcgo8PCAvU2l6ZSA3IC9Sb290IDEgMCBSIC9JbmZvIDYgMCBSID4+CnN0YXJ0eHJlZgo0ODcKJSVFT0YK'
import_smoke() { dc exec -T server sfm admin import /import/smoke --user "$admin_email" --into /Smoke; }
# The id of the live file called $2 among the files the probe classified as $1.
file_id() { authed "$api/v1/files?media_kind=$1" | jq -r --arg n "$2" '.items[] | select(.name == $n) | .id'; }
pipeline_ready() { authed "$api/v1/files/$1" | jq -e '.pipeline.status == "ready" and .pipeline.stages.probe.state == "done"' >/dev/null; }
thumbnail_type() { authed -o "$importdir/thumb.jpg" -w '%{content_type}' "$api/v1/files/$1/thumbnail?size=$2"; }

echo "21. the worker is healthy and serves its own metrics"
dc exec -T worker sfm healthcheck --metrics || fail "worker healthcheck"
[ "$(curl -fsS "$worker_metrics/healthz")" = '{"status":"ok"}' ] || fail "worker /healthz"
curl -fsS "$worker_metrics/metrics" | grep -q '^sfm_build_info' || fail "worker metrics"

echo "22. import a folder: the dry run first, junk ignored, the source untouched"
mkdir -p "$importdir/smoke"
printf '%s' "$png_b64" | base64 -d >"$importdir/smoke/sfm-smoke-picture.png"
printf '%s' "$pdf_b64" | base64 -d >"$importdir/smoke/sfm-smoke-document.pdf"
printf 'x' >"$importdir/smoke/.DS_Store"
chmod -R a+rX "$importdir"
before="$(ls -lR "$importdir/smoke")"
out="$(dc exec -T server sfm admin import /import/smoke --user "$admin_email" --into /Smoke --dry-run)" || fail "admin import --dry-run: $out"
[ "$out" = "would import 2 files, 793 bytes (document: 1, image: 1)" ] || fail "admin import --dry-run: $out"
out="$(import_smoke)" || fail "admin import: $out"
grep -q 'done: 2 imported, 0 skipped, 1 ignored, 0 failed' <<<"$out" || fail "admin import counts: $out"
[ "$(ls -lR "$importdir/smoke")" = "$before" ] || fail "the import changed its source"

echo "23. probe in the worker: media kind, pipeline ready, thumbnails of the picture and of the PDF"
pic="" pdf=""
for _ in $(seq 60); do
  pic="$(file_id image sfm-smoke-picture.png)" || pic=""
  pdf="$(file_id document sfm-smoke-document.pdf)" || pdf=""
  if [ -n "$pic" ] && [ -n "$pdf" ] && pipeline_ready "$pic" && pipeline_ready "$pdf"; then break; fi
  sleep 1
done
[ -n "$pic" ] || fail "the imported picture is not listed as an image"
[ -n "$pdf" ] || fail "the imported PDF is not listed as a document"
pipeline_ready "$pic" || fail "the pipeline of the picture is not ready"
pipeline_ready "$pdf" || fail "the pipeline of the PDF is not ready"
[ "$(thumbnail_type "$pic" 256)" = image/jpeg ] || fail "thumbnail of the picture"
[ "$(head -c 2 "$importdir/thumb.jpg" | od -An -tx1 | tr -d ' \n')" = ffd8 ] || fail "the thumbnail is not a JPEG"
[ "$(thumbnail_type "$pdf" 1024)" = image/jpeg ] || fail "thumbnail of the PDF"

echo "24. importing the same folder again changes nothing"
out="$(import_smoke)" || fail "second import: $out"
grep -q 'done: 0 imported, 2 skipped, 1 ignored, 0 failed' <<<"$out" || fail "second import counts: $out"
[ "$(authed "$api/v1/files?media_kind=image" | jq '[.items[] | select(.name | startswith("sfm-smoke-picture"))] | length')" = 1 ] \
  || fail "the second import duplicated the picture"

echo "25. the queue in the admin API and in the metrics"
authed "$api/v1/admin/queue" | jq -e '.kinds[] | select(.kind == "probe") | .done >= 2' >/dev/null || fail "admin queue"
curl -fsS "$worker_metrics/metrics" | grep -q '^sfm_job_attempts_total{kind="probe",outcome="done"}' || fail "worker job metrics"
curl -fsS http://127.0.0.1:19090/metrics | grep -q '^sfm_jobs{kind="probe",state="done"}' || fail "server queue metrics"
```

O PNG e o PDF são `samples.PNG(8, 8)` e `samples.PDF(1, "Smoke", "SFM")` (Task 2) em base64: 91 e 702 bytes decodificados (conferido em 2026-11-22), os 793 bytes da linha do `--dry-run`. A importação logo depois ainda traz os dois arquivos (`done: 2 imported, 0 skipped`), o que prova que o `--dry-run` não gravou nada.

- [ ] **Step 2: Run the smoke test to verify it fails**

Run: `bash infra/scripts/smoke.sh`
Expected: `SMOKE FAIL: worker healthcheck` (a pilha sobe e os passos 1 a 20 passam, mas ainda não existe o serviço `worker`).

- [ ] **Step 3: Pôr as ferramentas na imagem**

Em `server/Dockerfile`, no estágio final, a instalação de pacotes passa a ser (o resto da linha, com o `useradd` do P01 e o `mkdir` do P02A, não muda):

```dockerfile
# ffmpeg and poppler-utils run as separate, bounded processes for the probe stage and thumbnails.
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates ffmpeg poppler-utils \
    && rm -rf /var/lib/apt/lists/* \
```

Se o item 19 de "A verificar no início" mostrou que falta `prlimit`, acrescente `util-linux` à mesma lista.

- [ ] **Step 4: O serviço `worker` e a pasta de importação no Compose**

Em `infra/compose/docker-compose.yml`, o `build` e o `environment` do `server` viram extensões, que o `server` e o `worker` usam. Entre `name: sfm` e `services:` (com qualquer outra variável que o P02A tenha posto no `server` dentro de `x-sfm-env`, conforme o item 15):

```yaml
# The server and the worker run the same image with the same settings.
x-sfm-build: &sfm-build
  context: ../../server
  args:
    VERSION: ${SFM_VERSION:-dev}
    COMMIT: ${SFM_COMMIT:-unknown}

x-sfm-env: &sfm-env
  SFM_DATABASE_URL: postgres://sfm:${SFM_POSTGRES_PASSWORD}@postgres:5432/sfm?sslmode=disable
  SFM_HTTP_ADDR: ":8080"
  SFM_METRICS_ADDR: ":9090"
  SFM_SECRET_KEY: ${SFM_SECRET_KEY:?set SFM_SECRET_KEY}
  SFM_DATA_DIR: /var/lib/sfm
```

O serviço `postgres` e o bloco `volumes:` do fim (`pgdata` e `data`) não mudam. O `server` passa a ser, e o `worker` entra depois dele:

```yaml
  server:
    build: *sfm-build
    environment: *sfm-env
    ports:
      - "${SFM_HTTP_PORT:-8080}:8080"
      - "127.0.0.1:${SFM_METRICS_PORT:-9090}:9090"
    volumes:
      # Blobs and unfinished uploads. One volume: a finished upload becomes a blob by hard link.
      - data:/var/lib/sfm
      # Collections for "sfm admin import /import/<folder>", read-only: an import never changes its source.
      - ${SFM_IMPORT_DIR:-./import}:/import:ro
    depends_on:
      postgres:
        condition: service_healthy
    restart: unless-stopped

  # Background jobs: probe, thumbnails, imports, trash purge and version pruning.
  worker:
    build: *sfm-build
    command: ["worker"]
    environment: *sfm-env
    ports:
      - "127.0.0.1:${SFM_WORKER_METRICS_PORT:-9091}:9090"
    volumes:
      - data:/var/lib/sfm
      - ${SFM_IMPORT_DIR:-./import}:/import:ro
    healthcheck:
      # The worker answers /healthz on its metrics listener (SFM_METRICS_ADDR), not on SFM_HTTP_ADDR.
      test: ["CMD", "/usr/local/bin/sfm", "healthcheck", "--metrics"]
      interval: 10s
      timeout: 3s
      start_period: 30s
      retries: 3
    depends_on:
      # The server applies the migrations before the worker starts.
      server:
        condition: service_healthy
    restart: unless-stopped
```

Em `infra/compose/.env.example`, acrescente:

```
# Prometheus metrics and /healthz of the worker, on 127.0.0.1 only.
SFM_WORKER_METRICS_PORT=9091
# Folder whose subfolders "sfm admin import /import/<name>" can import. Mounted read-only.
SFM_IMPORT_DIR=./import
```

Crie `infra/compose/import/.gitkeep` vazio e acrescente ao `.gitignore`:

```
# Collections placed here for "sfm admin import" (mounted at /import by the compose stack).
/infra/compose/import/*
!/infra/compose/import/.gitkeep
```

Run: `make compose-config`
Expected: código de saída 0.

- [ ] **Step 5: Run the smoke test to verify it passes**

Run: `make smoke`
Expected: os passos 1 a 25 e a última linha `SMOKE PASS`. Se o passo 23 falhar por tempo, `dc logs worker` (com `--keep`) mostra o motivo: um `probe_errors` com `not installed` aponta para a imagem (Step 3).

- [ ] **Step 6: Instalar as ferramentas no CI**

Em `.github/workflows/server.yml`, o job `check` passa a terminar assim:

```yaml
      - run: make server-license-check
      - name: Install the external programs the probe tests run
        run: sudo apt-get update && sudo apt-get install -y --no-install-recommends ffmpeg poppler-utils
      - run: make server-test
        env:
          # A test that needs ffmpeg or poppler fails here instead of being skipped.
          SFM_TEST_REQUIRE_TOOLS: "1"
```

Run: `make actionlint`
Expected: código de saída 0, sem achados.

- [ ] **Step 7: Documentar**

No `README.md`, depois do início rápido do P01, uma seção em inglês:

```markdown
## Background jobs and importing an existing collection

`make dev-up` starts a `worker` next to the server. It detects the real type of every new file,
reads its technical metadata (EXIF, duration, pages) and makes its thumbnails, purges the trash
after `SFM_TRASH_RETENTION` and keeps the newest `SFM_VERSION_KEEP` versions of each file. For a
single process, run `sfm serve --with-worker` instead. The worker serves `/metrics` and `/healthz`
on `127.0.0.1:${SFM_WORKER_METRICS_PORT}` (9091 by default).

To bring in files you already have, put the folder under `infra/compose/import/` (or point
`SFM_IMPORT_DIR` in `infra/compose/.env` at the folder that holds it) and run:

    docker compose -f infra/compose/docker-compose.yml --env-file infra/compose/.env \
      exec server sfm admin import /import/<folder> --user you@example.com --into /Imported

Names, folders and modification times are kept. The source is mounted read-only and never
changed. Running the same command again brings in only what is new or changed, so an interrupted
import can simply be started again. Imported files are processed after the files people upload.
Before copying, the command prints how many files and bytes it would import, by media kind; add
`--dry-run` to stop there without importing anything.
```

No `CONTRIBUTING.md`, na lista de pré-requisitos: `ffmpeg` e `poppler-utils` (`pdfinfo`, `pdftoppm`) são opcionais para rodar os testes localmente; sem eles, os testes que precisam deles são pulados com uma mensagem que diz o que instalar, e `SFM_TEST_REQUIRE_TOOLS=1` (como no CI) transforma a falta em falha.

- [ ] **Step 8: Run the full local gate**

Run: `git add -A && make ci`
Expected: código de saída 0 e última linha `SMOKE PASS`. Se o `shellcheck` estiver instalado, `make shellcheck` também sai com 0 (no CI ele sempre roda).

- [ ] **Step 9: Commit**

```bash
git add -A && make check-headers
git commit -s -m "feat(infra): run the worker in compose with ffmpeg and poppler in the image"
```

---

## Pendências de interface

O que este plano acrescenta ao contrato, onde diverge dele e o que presume de outros planos. Cada linha diz o que foi feito.

1. **Saúde do `worker` (§3.5).** Resolvido: o contrato §3.5 agora registra `GET /metrics` e `GET /healthz` em `SFM_METRICS_ADDR`, o 503 com batimento parado há mais de um minuto e o health check `["CMD", "/usr/local/bin/sfm", "healthcheck", "--metrics"]`. `sfm worker` não abre `SFM_HTTP_ADDR`; o `/healthz` responde 200 `{"status":"ok"}` enquanto a fila roda e o último batimento chegou ao banco há menos de `StaleAfter` (1 min; `jobs.Queue.Health`), e 503 `not_ready` quando não. O Compose de produção (P11) usa esse teste em vez de `healthcheck: disable: true`.
2. **Acréscimos a `jobs` (§4.8).** `New(st, databaseURL, Options)`, `Options`, `OnFailed`, `WithPriority` e `PriorityFrom`, `Stats` (com `KindStats` e `ParkedReason`), `Collector`, `StatsCollector` e `Health`. `EnqueueParams.Priority` zero vale `PriorityNormal`; `Payload` nil vale `{}`. Enfileirar de novo com a mesma `UniqueKey` move `RunAt` e fica com a maior das duas prioridades, como o contrato §4.8 agora diz (resolvido): um pedido interativo não herda a prioridade de importação de um job que já estava na fila. Um job que derruba o worker gasta tentativas e termina `failed` depois de `MaxAttempts`.
3. **Acréscimos a `pipeline` (§4.9).** `StatusProcessing`, `StatusReady`, `StatusPartial`, `ComputeStatus`, `ErrNoRun`, `Publisher`, `NewRuns`, `NewArtifacts`, `ProbePayload`, `ArtifactProbe`, `NewVersionHook`, `Backfill`, `Lookup`, `Collector`, `Inspection`, `Inspect`, `DetectType`, `MediaKind`, `ProberDeps`, `NewProber` e `Prober`. As funções de `AfterProbe` rodam com o estágio `probe` ainda `running`, antes de ele ficar `done`: o P05 chama `AddStages` ali e o arquivo nunca passa por `ready` antes de os estágios de IA existirem. Um erro dessas funções faz a fila repetir o job `probe` inteiro.
4. **Artefatos grandes ficam no Postgres, não no armazenamento de blobs.** Resolvido: o comentário de `Artifacts.Put` no contrato §4.9 agora diz isso, e a pendência 2 do P02A foi corrigida. Eles ficam comprimidos com gzip em `artifacts.body` (acima de 64 KiB, ou com `\u0000`, que `jsonb` recusa): não guardam hash de blob, não precisam da guarda e somem com a versão (`ON DELETE CASCADE`).
5. **Acréscimos a `files` (permitidos por §4.5).** `FileView.Pipeline`, `PipelineView`, `PipelineStageView`, `PipelineLookup` e `SetPipelineLookup`; `Hydrate` faz uma consulta de pipeline por chamada.
6. **Tabelas do P02A lidas por consultas deste plano.** `users.email` (o contrato não tem busca de usuário por e-mail, de que `admin import --user` precisa) e `nodes.current_version_id` e `nodes.trashed_at` (`Backfill`). O tipo de mídia é gravado pelo `files.SetMediaKind` do P02A (pendência 1 dele), que, quando o tipo muda, grava `node_updated` do nó na mesma transação; o índice (P06) fica sabendo pelo log, e os apps também pelo `pipeline.progress`. `TestProbeImageEndToEnd` (Task 9) confere a entrada. Pedido ao P02A: uma busca de usuário por e-mail em `auth` tiraria a primeira consulta.
7. **Variáveis de configuração (§3.6).** Resolvido: o contrato §3.6 lista `SFM_PROBE_CONCURRENCY` (`2`), `SFM_TOOL_TIMEOUT` (`2m`) e `SFM_TOOL_MEMORY_MB` (`2048`; `0` desliga o limite) na linha do P02. O Compose de desenvolvimento não as define, e a checagem do P11 de que as variáveis do desenvolvimento existem na produção continua verde; o P11 deve repassá-las no modelo de ambiente de produção, como faz com as outras.
8. **Compose.** Variáveis novas do `.env`: `SFM_WORKER_METRICS_PORT` (`9091`, o nome do P11) e `SFM_IMPORT_DIR` (`./import`). A pasta de importação é montada somente leitura em `/import` no `server` e no `worker`: o comando valida a origem no processo em que roda e o worker a percorre, então o caminho precisa ser o mesmo nos dois. O Compose de produção do P11 não tem essa montagem; importar em produção exige acrescentá-la (decisão do P11).
9. **Pacotes fora da tabela de §3.1.** Resolvido: o contrato §3.1 lista `toolrun`, `importer`, `testutil/exttool`, `testutil/filestest` e `testutil/samples` como do P02 parte B, e o P05 reusa `toolrun` (todas as ferramentas dele) e estende `testutil/samples`.
10. **Schemas.** Além de `PipelineStatus` e `QueueStats`, os auxiliares `PipelineStage`, `QueueKindStats` e `QueueParkedReason`.
11. **`httpapi` e códigos de problema.** `Deps.Queue`, `Deps.Thumbs`, `AdminQueue`, `NewThumbnailHandler` e `NewWorkerListener`. Códigos novos: `no_thumbnail`, `invalid_size`, `queue_unavailable` e, na importação, `source_not_found`, `source_not_directory`, `user_not_found`, `invalid_destination` e `import_in_progress`. A rota de miniatura é `raw` e é validada contra `api/openapi.yaml` em disco, porque o contrato embutido não guarda operações `raw` (ver "Fatos verificados").
12. **Conexões ao Postgres.** Cada processo que roda `jobs.Queue.Run` mantém uma conexão a mais, fora do pool, só para o `LISTEN`.
13. **`OnVersionCreated`.** O plano usa o gancho como o P02A o implementa: dentro da transação do `PutFileTx`, com o contexto de quem chamou (a prioridade dos jobs viaja nele), e um erro do gancho desfaz o `PutFile`. A Task 1 confere isso com testes.
14. **Chaves estrangeiras (pendência 3 do P02A).** `pipeline_runs`, `artifacts`, `imports` e `import_entries` apontam para `nodes`, `file_versions` e `users` sempre com `ON DELETE CASCADE`. `jobs.node_id` não tem chave estrangeira, de propósito: a fila também serve a jobs que não são de arquivo (P04, P06), a purga nunca esbarra nela, e um job cujo nó sumiu termina sem fazer nada (o `probe` confere a versão antes de tudo).
15. **Guarda dos blobs no importador (pendência 2 do P02A).** O importador guarda o conteúdo com `blob.Store.Put` e o referencia pelo `PutFile` do P02A, que chama `ClaimBlob`; um `files.ErrBlobMissing` (o mesmo conteúdo solto por uma purga entre os dois) faz o importador guardar de novo e repetir uma vez. Um arquivo cuja data mudou e o conteúdo não é comparado pelo SHA-256 antes de guardar qualquer coisa, para não deixar conteúdo sem registro, que a guarda nunca apagaria. Um `PutFile` que falha de vez (`Failed`) deixa o conteúdo guardado, como um upload que falha no P02A. Nenhuma tabela deste plano segura conteúdo, então nenhum `BlobInUse` é registrado: `import_entries.sha256` é só o registro do que já veio, e as miniaturas, derivadas, são apagadas pela tarefa `thumbs-sweep` quando o blob some.
16. **Raiz de composição e processos (pendências 8, 13 e 15 do P02A).** O `worker` é montado por `newApp` e roda `(*app).run` (o `hub.Run`), porque publica `pipeline.progress`. A limpeza de uploads vencidos sai do `ticker` de `(*app).run` e vira a tarefa `uploads-cleanup` de `Queue.Every`: roda uma vez por hora no conjunto inteiro, em qualquer processo que rode a fila; com só um `sfm serve` sem `--with-worker`, ela não roda, como o resto do trabalho em segundo plano.
17. **Mensagens do `sfm admin import`.** Erros saem como `sfm: <code>: <detail>`, o formato do `sfm admin user create` do P02A, e o subcomando entra no despacho `runAdmin` dele.
18. **Resumo antes de importar (contrato §4.14).** Resolvido na Task 13 (Steps 7 a 11): antes de `Start`, o comando imprime `would import <n> files, <b> bytes (<tipo>: <n>, ...)`, e `--dry-run` para aí, sem gravar nada. O tipo de mídia vem da extensão (`pipeline.TypeByExtension` e `MediaKind`), porque o tipo real precisa do conteúdo e o levantamento não abre arquivo; um arquivo cuja extensão engana (um `.jpg` que é texto) aparece no resumo com o tipo da extensão e é classificado pelo conteúdo no `probe`. O número conta o que a origem tem hoje: numa importação repetida, o que não mudou entra no resumo e sai como `skipped` no fim.

## Fora do escopo

- Estágios de IA (`extract_text`, `transcribe`, `describe`, `analyze`, `chunk`), metadados do Tika em `Probe.Extra` e reanálise: P05. Índice, busca e `reindex`: P06.
- Miniaturas de formatos que o ffmpeg da imagem não decodifica, como documentos do Office (exigiriam LibreOffice): esses arquivos ficam sem miniatura, com o motivo em `probe_errors`.
- Prévias de vídeo e de áudio além da miniatura (transcodificação, trechos animados, forma de onda).
- Rotas para cancelar ou repetir jobs `failed`: a administração só lê a fila, e um job `failed` é apagado depois de 7 dias.
- Telas do app para a fila e para importar: P08 em diante.
- Push e pull request: o plano termina com o branch `p02b-worker-probe` local e `make ci` verde. Publicar é decisão do dono do repositório.

## Correções depois da execução (revisão final, 2026-11-23)

O que a execução mudou no que este plano prescreve. Os testes que prendem cada ponto estão no branch `p02b-worker-probe`.

1. **Task 4, batimento e retomada.** `HeartbeatJobs` renova só os jobs que o processo está executando (`id = ANY(ids)`): renovando toda linha `running` do worker, um job cujo desfecho não pôde ser gravado ficava `running` para sempre. `ReclaimStaleJobs` virou uma instrução só, que decide por `(kind, unique_key)`: o mais novo volta à fila, os demais terminam como substituídos. `SupersedeStaleJobs` saiu: com o seu próprio `now()`, encerrava como substituído um job sem gêmeo, e dois gêmeos parados faziam a retomada falhar com 23505 em toda rodada, para todos os tipos.
2. **Task 5.** `Every` segura a trava consultiva numa conexão própria, fora do pool: com `st.InTx`, uma tarefa que usa o pool trava num pool de uma conexão.
3. **Task 8, miniaturas.** O grafo reduz a imagem para 1024 antes de achatar a transparência e tira a de 256 da de 1024; o ffmpeg roda com uma thread no decodificador, no grafo (`-filter_complex_threads 1`) e em cada codificador. Com o grafo deste plano, uma foto de 64 MP passava do limite padrão de 2 GiB.
4. **Task 12, importação.** `import_entries.node_id` guarda o nó que cada arquivo da origem virou: um arquivo alterado na origem vira a versão seguinte desse nó, onde quer que o usuário o tenha posto; uma entrada pendente sem nó adota o arquivo vivo de mesmo nome que tenha o mesmo conteúdo; o resto entra com `rename`. A regra deste plano (`version` pelo nome quando havia entrada) punha a versão no arquivo do próprio usuário quando a primeira importação tinha precisado renomear. A raiz da origem pode ser um link simbólico.
5. **Task 13.** O `/healthz` do contrato ganhou a resposta 503 do `sfm worker`.

