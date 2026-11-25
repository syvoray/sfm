# SFM P02A — Contas e arquivos — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Fazer do servidor um gerenciador de arquivos completo e sem IA: contas e sessões, espaços, pastas e arquivos com versões, upload retomável, download com `Range`, lixeira, tags, favoritos, listagens, log de mudanças e eventos por SSE.

**Architecture:** Pacotes novos sob `server/internal/`: `apperr`, `secrets`, `auth`, `blob`, `changes`, `events`, `files` e `upload`. O Postgres é a verdade; o conteúdo vai para um armazenamento endereçado por SHA-256 no disco. Toda mutação da árvore roda numa transação que trava o espaço, grava no log `changes` e, quando uma versão vira a atual, chama os ganchos de `OnVersionCreated`. Um gatilho transforma cada linha de `changes` num `NOTIFY`, e é assim que os eventos chegam aos fluxos SSE de qualquer processo. As rotas JSON são geradas do contrato (modo strict); tus, conteúdo e SSE são rotas `raw` registradas à mão. Os três tipos de token (acesso, renovação, URL de conteúdo) são HMAC-SHA256 sobre a biblioteca padrão; o de acesso é um JWT HS256 de cabeçalho fixo, então não há negociação de algoritmo nem dependência nova. O endereço do cliente, que o limite de taxa e o log de acesso usam, sai de `httpapi.ClientIP`, que só acredita em `X-Forwarded-For` quando a conexão vem de um proxy listado em `SFM_TRUSTED_PROXIES`.

**Tech Stack:** Go 1.27 · tusd v2.10.2 (MIT; `pkg/handler`, `pkg/filestore`, `pkg/memorylocker`) · golang.org/x/crypto v0.59.0 (BSD-3-Clause; `argon2`) · golang.org/x/text v0.44.0 (BSD-3-Clause; `unicode/norm`, `cases`) · golang.org/x/time v0.16.0 (BSD-3-Clause; `rate`) · golang.org/x/exp (BSD-3-Clause; `slog`, na versão que o tusd seleciona) · e as do P01, sem mudança de versão: oapi-codegen v2.9.0, oapi-codegen/runtime v1.9.1, kin-openapi v0.153.0, sqlc v1.31.1, goose v3.30.1, pgx v5.13.0, google/uuid v1.6.0, prometheus/client_golang v1.25.0, testcontainers-go v0.45.0, PostgreSQL 18

**Spec:** `docs/superpowers/specs/2026-11-22-sfm-design.md` — §8.2 (tabelas `users`, `sessions`, `spaces`, `space_members`, `nodes`, `file_versions`, `blobs`, `tags`, `node_tags`, `favorites`, `changes`, e as regras de versões, lixeira, tags da IA e autorização), §8.3 (Auth, Espaços e nós, Listagens, Upload, Conteúdo sem a miniatura, Tags e favoritos, Eventos, usuários em Admin, e as três credenciais para requisições longas), §16 (autenticação, autorização, limite de taxa, segredos) e §17 (métricas dessas áreas). Contrato: `docs/superpowers/plans/2026-11-22-sfm-plan-contract.md`, §3, §4.1 a §4.7 e §4.13.

## Global Constraints

Valem todas as do P01 (licença e cabeçalho SPDX, dependências permitidas, inglês em tudo que vai para o repositório, Conventional Commits com `-s`, módulo `github.com/syvoray/sfm/server`, contrato OpenAPI como fonte única, código gerado versionado, `snake_case`, `problem+json`, UUIDv7, configuração só por `SFM_*`, sem telemetria). Mais as deste plano:

- Trabalho no branch `p02a-accounts-files`, criado a partir de `main` com o P01 integrado.
- Migrações só na faixa `00010`–`00019`. Consultas em `internal/store/queries/<área>.sql`.
- Handlers devolvem `error`; o erro visível ao cliente é sempre `*apperr.Error`. Ninguém escreve um problema à mão fora de `httpapi.WriteError` e `httpapi.WriteProblem`.
- Quem não tem acesso a um nó recebe `apperr.NotFound`, nunca `Forbidden`. `Forbidden` é só para "esta ação é de admin".
- Toda operação em nó vinda de um usuário passa por `files.Authorize`.
- Toda transação que muda a árvore de um espaço começa por `LockSpace` e grava em `changes` como último passo. Só `changes.Append` e `changes.AppendMany` inserem em `changes`.
- Segredos nunca aparecem em log, em mensagem de erro nem em saída de teste: a chave mestra só existe como `config.Secret`.
- Nenhuma rota deste plano depende de IA. As colunas `file_versions.media_kind` e `file_versions.category` ficam nulas aqui.
- Valores da spec, usados como padrão: token de acesso 15 min; token de renovação 1440 h; tolerância de renovação 60 s; URL de conteúdo 6 h; upload 168 h; lixeira 720 h; 10 versões por arquivo; upload máximo 53687091200 bytes; página de 1 a 200 itens, padrão 50.
- Neste plano o servidor só faz chamadas de saída para o Postgres.
- O endereço do cliente só sai de `httpapi.ClientIP`; fora de `httpapi/clientip.go`, nenhum código lê `X-Forwarded-For` nem decide algo por `RemoteAddr`.
- Coletores Prometheus entram por `metrics.Registry.Registerer()` (contrato §3.1).

## Review Focus

Falhas que a spec implica e que mais provavelmente mordem quem usa. Cada linha aponta o teste que a prende.

1. **A conexão cai no fim de um upload e o app tenta de novo.** Esperado: o arquivo é criado uma vez só e a nova tentativa recebe o mesmo `Sfm-File-Id`, mesmo depois de o servidor já ter apagado os dados temporários. Testes: `TestFinalizeIsIdempotent` e `TestRetryAfterCompletionGetsSameFile` (Task 15), passo 15 do `smoke.sh` (Task 18).
2. **O mesmo nome escrito de outro jeito.** `Relatório.PDF` vindo de um Mac (acento decomposto) e `relatório.pdf` vindo de um Android são o mesmo nome. Esperado: uma pasta nunca fica com os dois; o segundo envio vira versão, cópia renomeada ou erro, conforme a política. Testes: `TestNameKey` (Task 8), `TestPutFileConflictPolicies` e `TestConcurrentPutFileSameName` (Task 9).
3. **O app e um processo em segundo plano renovam o token ao mesmo tempo.** Esperado: os dois terminam com o mesmo token de renovação e ninguém é deslogado; um token de duas gerações atrás, ou o anterior depois de 60 s, revoga a sessão. Teste: `TestRefreshRotationGraceAndReuse` (Task 4).
4. **O banco cai por um instante com o usuário logado.** Esperado: 503, nunca 401. Um 401 faria o app apagar a sessão e pedir a senha de novo. Testes: `TestRequireReportsUnavailableWhenCheckFailed` (Task 3) e `TestDatabaseDownIs503NotLogout` (Task 5).
5. **A purga da lixeira apaga conteúdo que outro arquivo ainda usa.** Dois arquivos iguais dividem um blob. Esperado: o blob só some quando nenhuma versão o referencia, inclusive se o mesmo conteúdo estiver sendo enviado de novo naquele instante. Testes: `TestPurgeKeepsBlobSharedWithLiveFile` (Task 10), `TestPutFileReportsMissingBlob` e `TestReleaseBlobAsksEveryGate` (Task 9).

Outras bordas que os testes das tarefas já cobrem: restaurar da lixeira quando o nome foi reusado ou a pasta de origem ainda está na lixeira (Task 10), mover uma pasta para dentro dela mesma (Task 10), `Range` inválido e `If-None-Match` (Task 14), dois pedidos de criação do primeiro admin ao mesmo tempo (Task 4), `X-Forwarded-For` forjado para escapar do limite de taxa (Task 5), sessão revogada com fluxo SSE aberto (Task 16).

## Fatos verificados em 2026-11-22

Executados nesta máquina, num diretório descartável, com Go 1.27.0 e as ferramentas fixadas pelo P01. O daemon do Docker desta máquina parou de responder durante a escrita, então nada que precise de contêiner (PostgreSQL, imagem, volume) está nesta lista: essas suposições estão em "A verificar no início", com o comando que as confirma.

**tusd v2.10.2** (`github.com/tus/tusd/v2`, licença MIT)

- `pkg/handler`, `pkg/filestore` e `pkg/memorylocker` só trazem `golang.org/x/exp` como dependência de terceiros. O `pkg/filelocker` traria `github.com/tus/lockfile` (MIT) e não é usado: ele trava por arquivo de PID, o que num contêiner (sempre PID 1) deixa travas presas depois de uma queda.
- `handler.Config.Logger` é `*golang.org/x/exp/slog.Logger`, **não** o `log/slog` da biblioteca padrão. São tipos distintos. Um `Handler` do x/exp com quatro métodos (`Enabled`, `Handle`, `WithAttrs`, `WithGroup`) que repassa para um `log/slog.Handler` compila e funciona; `xslog.New(bridge)` dá o logger. Descartando os atributos `id`, `path` e `url`, o segredo de um upload que passou por criação, `PATCH`, `HEAD` e `Terminate` não aparece em nenhuma das 46 linhas de log da sessão.
- `handler.NewUnroutedHandler(cfg)` devolve `*UnroutedHandler` com `PostFile`, `HeadFile`, `PatchFile`, `DelFile` e `Middleware(http.Handler) http.Handler`. `HeadFile`, `PatchFile` e `DelFile` tiram o id de **todo** o `r.URL.Path` (só removem as barras), então a rota precisa de `http.StripPrefix("/v1/uploads/", ...)`. O `Middleware` responde `OPTIONS` sozinho (200, com `Tus-Version`, `Tus-Extension` e `Tus-Max-Size`) e exige `Tus-Resumable: 1.0.0` fora de `GET`/`HEAD` (senão 412 `ERR_UNSUPPORTED_VERSION`).
- Registrados num `http.ServeMux` com os padrões `POST /v1/uploads`, `OPTIONS /v1/uploads`, `HEAD|PATCH|DELETE /v1/uploads/{id}`, um middleware externo lê `r.Pattern` corretamente depois de `mux.ServeHTTP`, e um `GET` no id responde 405 do próprio mux, com `Allow: DELETE, HEAD, PATCH`.
- Com `composer.UseCore`, `UseTerminater`, `UseLengthDeferrer` e `UseLocker(memorylocker.New())`, sem `UseConcater`, as extensões anunciadas são `creation,creation-with-upload,termination,creation-defer-length`.
- `PreUploadCreateCallback func(handler.HookEvent) (handler.HTTPResponse, handler.FileInfoChanges, error)` roda **depois** da checagem de `MaxSize` (um `Upload-Length` acima do limite já saiu com 413 `ERR_MAX_SIZE_EXCEEDED`). `HookEvent.Context` guarda os valores do contexto da requisição, então `auth.From(ev.Context)` enxerga o que o middleware de autenticação pôs lá. `FileInfoChanges.ID` vira o id do upload e `FileInfoChanges.MetaData` **substitui** todos os metadados do cliente. Um erro `handler.Error{HTTPResponse: handler.HTTPResponse{StatusCode, Body, Header}}` chega ao cliente com esse status, corpo e cabeçalhos (`application/problem+json`, 401 com `WWW-Authenticate: Bearer`, 409).
- `PreFinishResponseCallback func(handler.HookEvent) (handler.HTTPResponse, error)` roda uma vez, no `PATCH` (ou no `POST` com corpo, ou no `POST` de tamanho zero) que completa o upload; os cabeçalhos devolvidos entram na resposta, e um erro vira a resposta. Um `PATCH` repetido com `Upload-Offset` igual ao tamanho responde 204 **sem** chamar o gancho.
- Os invólucros da Task 15 funcionam sobre isso: um `HEAD` passado a um `ResponseWriter` que só guarda status e cabeçalhos, seguido da conclusão quando `Upload-Offset` = `Upload-Length`, conclui um upload cuja conclusão tinha falhado; um `ResponseWriter` que intercepta `WriteHeader(204)` do `PatchFile` conclui no `PATCH` repetido; depois de `Terminate`, `HEAD` e `PATCH` no deslocamento final respondem pela linha gravada, e `PATCH` em outro deslocamento recebe 409.
- O cabeçalho `Location` da criação é sempre absoluto (`http://host/v1/uploads/<id>`) e é definido depois do gancho. Para devolvê-lo relativo é preciso embrulhar o `ResponseWriter` **por fora** de `Middleware`: o tusd guarda o `ResponseWriter` que o `Middleware` recebeu e ignora o que for passado depois a `PostFile`. O embrulho precisa de `Unwrap()`.
- O `filestore.New(dir)` grava `<dir>/<id>` e `<dir>/<id>.info`; `FileInfo.Storage["Path"]` traz o caminho do arquivo de dados. `store.GetUpload(ctx, id)` devolve `handler.ErrNotFound` para id desconhecido, e `store.AsTerminatableUpload(u).Terminate(ctx)` apaga os dois arquivos. Um `os.Link` do arquivo de dados para outro diretório do mesmo volume sobrevive ao `Terminate`.
- Erros do próprio protocolo saem como `text/plain` (`ERR_MISMATCHED_OFFSET: mismatched offset`, 409; `ERR_UPLOAD_NOT_FOUND`, 404).

**Tokens e senhas**

- `crypto/hkdf.Key(sha256.New, master, nil, info, 32)` existe na biblioteca padrão do Go 1.27.
- Um JWT montado à mão (`base64url(header) + "." + base64url(claims) + "." + base64url(HMAC-SHA256)`, com `base64.RawURLEncoding`) é aceito por `github.com/golang-jwt/jwt/v5` v5.3.1 com `WithValidMethods([]string{"HS256"})`. O cabeçalho `{"alg":"HS256","typ":"JWT"}` codificado é `eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9`, byte a byte igual ao que aquela biblioteca emite. Ela serviu só para conferir a interoperabilidade; não entra no projeto.
- `argon2.IDKey(password, salt, time, memoryKiB, threads, keyLen)` de `golang.org/x/crypto/argon2`; `argon2.Version` é 19. Com `time=3`, `memory=64*1024`, `threads=4`, sal de 16 bytes e chave de 32 (a segunda recomendação da RFC 9106), um hash leva cerca de 25 ms neste Mac e a string PHC tem 97 caracteres.
- Um tipo `type Secret string` com `String`, `GoString`, `LogValue` e `MarshalText` devolvendo `REDACTED` não vaza com `%v`, `%+v`, `%#v`, `%s`, `%q`, `slog` nem `encoding/json`, inclusive como campo de uma struct, e mantém a struct comparável com `==`.

**Nomes e idiomas**

- `norm.NFC.String(cases.Fold().String(norm.NFC.String(s)))` iguala `Relatório.PDF` (acento composto ou decomposto) a `relatório.pdf`, `STRASSE` a `straße`, `ﬁle` a `FILE` e `ΌΣΟΣ` a `όσος`, e mantém `a.txt` diferente de `b.txt`. `İstanbul` e `istanbul` continuam diferentes.
- `language.Parse` de `golang.org/x/text/language` devolve `pt-BR` para `pt-br`, `en-US` para `EN-us`, e erro (`tag is not well-formed`) para `not a language` e para a string vazia.

**`net/http`**

- `http.ServeContent` com um `io.ReadSeeker`, `ETag` e `Content-Type` definidos antes: 200 com `Accept-Ranges: bytes`; `Range: bytes=0-9` → 206 com `Content-Range: bytes 0-9/100`; `bytes=-5` → os 5 últimos; `bytes=200-` num conteúdo de 100 → 416 com `Content-Range: bytes */100`; dois intervalos → 206 `multipart/byteranges`; `If-None-Match` igual → 304; `If-Range` com outro ETag → 200 inteiro; `HEAD` → 200 sem corpo e com `Content-Length`.
- `mime.FormatMediaType("attachment", map[string]string{"filename": n})` devolve `attachment; filename=report.pdf` para ASCII e `attachment; filename*=utf-8''relat%C3%B3rio%20final.pdf` para o resto.
- `mime.TypeByExtension` conhece `.pdf`, `.png` e `.json` em qualquer sistema e devolve vazio para `.md` nesta máquina. `http.DetectContentType` devolve `application/pdf` para `%PDF-`, `text/plain; charset=utf-8` para texto e `application/octet-stream` para bytes desconhecidos.
- `rate.NewLimiter(rate.Every(6*time.Second), 3)`: três `ReserveN(now, 1)` com `DelayFrom(now) == 0`, o quarto com 6 s; `CancelAt(now)` devolve a ficha.

**Endereço do cliente** (`net/netip`)

- `netip.ParsePrefix("10.1.2.3/8").Masked()` dá `10.0.0.0/8`; `netip.ParseAddr` mais `PrefixFrom(a, a.BitLen())` dá `192.168.1.10/32` e `::1/128`; `::ffff:10.0.0.1` com `Unmap()` vira `10.0.0.1/32`. `10.0.0.0/33`, `proxy.local` e `10.0.0.1:80` são recusados. Os prefixos refeitos com `netip.MustParsePrefix` a partir de `String()` são iguais (`==`) aos originais.
- Os dez casos de `TestClientIP` (Task 5) passam contra uma implementação do algoritmo descrito na Task 5, compilada no módulo descartável.

**oapi-codegen 2.9.0 com o contrato deste plano inteiro** (31 caminhos, 40 operações)

- O contrato passa em `openapi3.T.Validate`. Com `output-options: { exclude-tags: [raw] }`, as seis operações `raw` somem do código gerado e os seus caminhos continuam no contrato embutido (`gen.GetSpec()` tem os 31 caminhos), então `TestGeneratedCodeMatchesContractPaths` do P01 segue valendo. Esses caminhos ficam vazios, sem a operação (contrato §3.2): os casos de contrato das rotas `raw` leem `api/openapi.yaml` do disco (`assertMatchesFileContract`, Task 14).
- kin-openapi v0.153.0, `openapi3filter.ValidateResponse` com `IncludeResponseStatus: true` sobre o contrato deste plano lido do disco: na rota de conteúdo, 200 `application/pdf` e `text/plain; charset=utf-8` (contra `*/*`, corpo binário não validado), 206, 304, 416 com o corpo em texto do `http.ServeContent` (a resposta não declara conteúdo) e os problemas 401 e 404 passam, e um problema sem `type` é recusado; no tus, 201 com `Location`, o `PATCH` 204 e o 401 em `problem+json`, copiados de respostas reais de um `httptest.Server`, passam; em `/v1/events` o 401 passa, e um 200 `text/event-stream` é recusado (`unsupported content type`): o kin-openapi não tem decodificador para esse tipo.
- `gen.StrictServerInterface` fica com 34 métodos, 31 deles deste plano, com os nomes dos `operationId` em PascalCase (`GetSetupStatus`, `CreateFirstAdmin`, `RefreshSession`, `ListNodeChildren`, `PurgeTrashedNode`, `RestoreFileVersion`, `SetFileTags`…). Cada um recebe `<Nome>RequestObject` (campos `Id`, `Params` e `Body`, conforme a operação) e devolve `<Nome>ResponseObject`; as respostas são `<Nome>200JSONResponse`, `<Nome>201JSONResponse` ou `<Nome>204Response`. Enquanto `API` não implementa todos, o compilador cita o primeiro que falta em ordem alfabética.
- `gen.StrictMiddlewareFunc = func(f gen.StrictHandlerFunc, operationID string) gen.StrictHandlerFunc`, com `gen.StrictHandlerFunc = func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error)`. O `operationID` é o nome do método (`"Login"`). Um erro devolvido pelo middleware vai para `ResponseErrorHandlerFunc`, e cabeçalhos postos em `w` antes disso saem na resposta.
- Tipos e constantes gerados que os handlers usam: `gen.Id = openapi_types.UUID`, `gen.Limit = int`, `gen.Cursor = string`; `gen.SetupStatus{Needed bool}`; `gen.UserRoleAdmin`, `gen.UserRoleUser`; `gen.PlatformAndroid`…; `gen.Bearer`; `gen.NodeKindFolder`, `gen.NodeKindFile`; `gen.NodeSortName|Recent|Size`; `gen.FileSortRecent|Name|Size`; `gen.MediaKindDocument`…; `gen.TagSourceUser`, `gen.TagSourceAi`; `gen.Personal`, `gen.Shared`; `gen.Owner`, `gen.Editor`, `gen.Viewer`; `gen.Rename`, `gen.Fail`. Campo `required` e `nullable` vira ponteiro sem `omitempty` (`File.MediaKind *gen.MediaKind`, `NodePage.NextCursor *string`).

**sqlc 1.31.1** (geração, sem banco)

- As cinco migrações e os seis arquivos de consultas deste plano geram código que compila, e todos os testes do plano passam em `go vet` contra ele. Com `emit_pointers_for_null_types: true` e as duas sobrescritas `nullable` do `sqlc.yaml` da Task 4, coluna anulável vira ponteiro (`*uuid.UUID`, `*time.Time`, `*string`, `*int64`); sem elas viraria `pgtype.UUID`.
- O sqlc aceita no schema a função PL/pgSQL do gatilho de `changes`, escrita entre `-- +goose StatementBegin` e `-- +goose StatementEnd`.

**Compose e `Makefile`** (sem o daemon)

- `docker compose config -q` aceita o `docker-compose.yml` com a chave e o volume `data` da Task 2, e falha com `required variable SFM_SECRET_KEY is missing a value: set SFM_SECRET_KEY` quando o `.env` não tem a chave.
- A receita de `dev-up` da Task 2, rodada duas vezes com `make`, cria o `.env` uma vez só, com uma única linha `SFM_SECRET_KEY` que decodifica para 32 bytes.

**Licenças**

- `go-licenses report` sobre um programa que importa exatamente os pacotes novos dá MIT para tusd e BSD-3-Clause para `golang.org/x/crypto`, `golang.org/x/exp`, `golang.org/x/text` e `golang.org/x/time`; todas estão na lista do P01.

## A verificar no início

O que não pôde ser executado aqui, porque depende do código do P01 já escrito ou do Docker. A Task 1 roda estes comandos antes de qualquer código:

| Suposição | Comando | Esperado |
|---|---|---|
| O Docker responde (os testes usam testcontainers; o smoke usa Compose) | `docker version --format '{{.Server.Version}}'` | uma versão, em poucos segundos |
| O P01 está integrado e verde | `git switch main && make ci` | última linha `SMOKE PASS` |
| O tipo único do P01 em `system.go` implementa a interface gerada | `grep -n -e StrictServerInterface -e '^func (' server/internal/httpapi/system.go` | um tipo não exportado com `GetHealthz`, `GetReadyz` e `GetServerInfo` |
| `serve` monta `httpapi.Deps` num lugar só | `grep -n "httpapi.Deps{" server/internal/cli/*.go` | uma ocorrência, em `serve.go` |
| O `http.Server` de `serve` não tem `ReadTimeout` nem `WriteTimeout` (matariam upload, download e SSE) | `grep -n -e ReadTimeout -e WriteTimeout server/internal/cli/*.go` | nenhuma linha (`ReadHeaderTimeout` não casa e pode existir) |
| As versões fixadas ainda resolvem | `cd server && go list -m github.com/tus/tusd/v2@v2.10.2 golang.org/x/crypto@v0.59.0 golang.org/x/text@v0.44.0 golang.org/x/time@v0.16.0` | as quatro linhas, sem erro |

Se a terceira ou a quarta linha derem outro resultado, a Task 1 adapta os nomes, sem mudar o que ela produz. Se a quinta mostrar `ReadTimeout` ou `WriteTimeout`, a Task 1 os remove e deixa só `ReadHeaderTimeout: 10 * time.Second`.

Resolvidos pelo plano do P01, já terminado, e por isso fora da tabela: `metrics.Registry.Registerer()` e o `Unwrap()` do invólucro do middleware de métricas existem (P01, Task 8; contrato §3.1), e `AccessLog` registra `remote_addr` e embrulha o `ResponseWriter` com `Unwrap()` (P01, Task 4).

A Task 2 supõe que um volume nomeado montado sobre um diretório que a imagem criou com dono 10001 nasce com esse dono, fica gravável por esse usuário e aceita hard link (o upload vira blob por `os.Link`). Confira:

```bash
printf 'FROM debian:trixie-slim\nRUN useradd --system --uid 10001 sfm && mkdir -p /var/lib/sfm && chown 10001:10001 /var/lib/sfm\n' \
  | docker build -q -t sfm-check-volume -
docker run --rm --user 10001 -v sfm-check-volume:/var/lib/sfm sfm-check-volume \
  sh -c 'echo x > /var/lib/sfm/a && ln /var/lib/sfm/a /var/lib/sfm/b && stat -c %h /var/lib/sfm/a'
docker volume rm sfm-check-volume && docker image rm sfm-check-volume
```

Expected: o `docker run` imprime `2`. Se ele falhar com `Permission denied`, pare: a Task 2 precisaria de um passo que ajuste o dono do volume na partida, e isso muda o `Dockerfile` do P01.

Comportamentos do PostgreSQL 18 que o desenho supõe e que só os testes das tarefas confirmam (eles precisam do banco em contêiner). Se um destes testes falhar pela razão da linha, a suposição caiu: pare e reveja o desenho da tarefa, sem afrouxar o teste.

| Suposição | Testes que confirmam (rode cada um com `cd server && go test -race -count=1 -run '^<teste>$' <pacote>`) | Esperado |
|---|---|---|
| O goose aplica a migração com a função PL/pgSQL entre `StatementBegin` e `StatementEnd` | `TestAppendReadAfterAndHead`, `./internal/changes/` (Task 7) | `ok` |
| `pg_advisory_xact_lock` antes do `INSERT` faz a ordem de `seq` ser a ordem de commit | `TestSeqOrderIsCommitOrder`, `./internal/changes/` (Task 7) | `ok` |
| O gatilho de `changes` emite o `NOTIFY` no commit e nada numa transação desfeita | `TestCommittedChangeBecomesNodeChanged`, `./internal/events/` (Task 7) | `ok` |
| O índice único parcial barra irmãos vivos com o mesmo `normalized_name` (23505) e libera o nome de quem está na lixeira | `TestCreateFolderAndNameConflicts`, `./internal/files/` (Task 8) | `ok` |
| A chave estrangeira adiada de `nodes.current_version_id` deixa inserir o nó antes da versão | `TestPutFileCreatesVersionOne`, `./internal/files/` (Task 9) | `ok` |
| `LockSpace` serializa: oito envios simultâneos do mesmo nome dão oito versões distintas de um nó só | `TestConcurrentPutFileSameName`, `./internal/files/` (Task 9) | `ok` |
| `TrashSubtree` marca os descendentes vivos com a mesma raiz de lixeira, e a restauração renomeia antes de `RestoreTrashRoot` (que bateria no índice único) | `TestTrashAndRestoreSubtree` e `TestRestoreIntoRootWhenTheFolderIsStillTrashed`, `./internal/files/` (Task 10) | `ok` |
| A paginação por chave (`k_kind`, `k_text`, `k_num`, `id`) não pula nem repete itens nas três ordenações | `TestChildrenSortsAndPages` e `TestListFilesFiltersAndSorts`, `./internal/files/` (Task 11) | `ok` |
| `UpsertTag` com `(xmax = 0) AS created` distingue criação de reuso e preserva o nome original | `TestTagCatalogue`, `./internal/files/` (Task 11) | `ok` |

Só a execução do plano confirma: que o golangci-lint do P01 aceita o código novo (Task 18, `make ci`) e que a pilha sobe com a chave e o volume `data` (Tasks 2 e 18, `smoke.sh`).

## Mapa de arquivos

```
api/openapi.yaml                                                      cresce nas Tasks 1, 5, 12, 13, 14, 15, 16
server/internal/httpapi/oapi-codegen.yaml  gen/spec_test.go           Task 1
server/internal/apperr/apperr.go  apperr_test.go                      Task 1
server/internal/httpapi/api.go  errors.go  errors_test.go             Task 1
server/internal/config/secret.go  proxies.go                          Task 2
server/internal/secrets/secrets.go  secrets_test.go                   Task 2
server/internal/auth/principal.go  password.go  tokens.go  content.go   (+ _test.go)   Task 3
server/sqlc.yaml  server/internal/store/tx.go  tx_test.go             Task 4
server/internal/store/migrations/00010_accounts.sql                   Task 4
server/internal/store/queries/accounts.sql                            Task 4
server/internal/auth/service.go  service_test.go                      Task 4
server/internal/httpapi/authn.go  clientip.go  ratelimit.go  auth.go  users.go   (+ _test.go)   Task 5
server/internal/httpapi/testenv_test.go                               Task 5 (cresce nas Tasks 12, 13, 15, 16)
server/internal/cli/wire.go                                           Task 5 (cresce nas Tasks 12, 13, 15, 16)
server/internal/blob/blob.go  fs.go  fs_test.go                       Task 6
server/internal/store/migrations/00011_changes.sql                    Task 7
server/internal/store/queries/changes.sql                             Task 7
server/internal/changes/changes.go  changes_test.go                   Task 7
server/internal/events/hub.go  hub_test.go                            Task 7
server/internal/store/migrations/00012_files.sql                      Task 8
server/internal/store/queries/nodes.sql                               Task 8
server/internal/files/types.go  names.go  service.go  spaces.go  nodes.go   (+ fixture_test.go e _test.go)   Task 8
server/internal/store/queries/versions.sql                            Task 9
server/internal/files/versions.go  blobgate.go  versions_test.go      Task 9
server/internal/files/tree.go  trash.go   (+ _test.go)                Task 10
server/internal/store/migrations/00013_tags_favorites.sql             Task 11
server/internal/store/queries/tags.sql                                Task 11
server/internal/files/listing.go  view.go  tags.go  cursor.go   (+ _test.go)   Task 11
server/internal/httpapi/nodes.go  nodes_test.go                       Task 12
server/internal/httpapi/files.go  tags.go  files_test.go              Task 13
server/internal/httpapi/content.go  content_test.go                   Task 14
server/internal/store/migrations/00014_uploads.sql                    Task 15
server/internal/store/queries/uploads.sql                             Task 15
server/internal/upload/upload.go  tus.go  logbridge.go  upload_test.go   Task 15
server/internal/httpapi/uploads.go  uploads_test.go                   Task 15
server/internal/httpapi/events.go  events_test.go                     Task 16
server/internal/cli/admin.go  admin_test.go                           Task 17
server/internal/store/db/   server/internal/httpapi/gen/api.gen.go    (gerados; mudam em quase toda tarefa)
```

Arquivos do P01 que este plano modifica: `server/internal/httpapi/server.go`, `system.go`, `middleware.go`, `contract_test.go` (Tasks 1, 5, 12 a 16); `server/internal/config/config.go` e `config_test.go` (Task 2); `server/internal/store/store.go` (Task 4); `server/internal/cli/cli.go`, `serve.go`, `serve_test.go`, `cli_test.go` (Tasks 2, 5, 13, 15, 17); `server/Dockerfile`, `infra/compose/docker-compose.yml`, `infra/compose/.env.example`, `Makefile` (Task 2); `infra/scripts/smoke.sh` (Tasks 2 e 18); `README.md` (Task 18).

Convenções dos blocos abaixo:

- Nos testes os `import` são omitidos. Tudo é biblioteca padrão (`testing`), sem framework de asserção.
- `uuid.UUID` é `github.com/google/uuid`; `pgx.Tx` é `github.com/jackc/pgx/v5`; `db` é `github.com/syvoray/sfm/server/internal/store/db`; `gen` é `github.com/syvoray/sfm/server/internal/httpapi/gen`.
- Depois de mexer em `api/openapi.yaml`, numa migração ou numa consulta, rode `make server-generate` e inclua o código gerado no mesmo commit.
- Cada fragmento YAML traz a indentação com que entra no arquivo: caminhos com dois espaços, sob `paths:`; schemas com quatro, sob `components.schemas:`.
- Todo erro de validação é `apperr.Invalid` (422) com o `Code` indicado; os códigos são parte da API e os testes os conferem.

---


### Task 1: Preparação — `apperr`, composição `httpapi.API`, erros e autenticação no contrato

**Files:**
- Create: `server/internal/apperr/apperr.go`
- Create: `server/internal/httpapi/api.go`, `server/internal/httpapi/errors.go`
- Modify: `api/openapi.yaml`, `server/internal/httpapi/oapi-codegen.yaml`, `server/internal/httpapi/system.go`, `server/internal/httpapi/server.go`
- Modify (gerado): `server/internal/httpapi/gen/api.gen.go`
- Test: `server/internal/apperr/apperr_test.go`, `server/internal/httpapi/errors_test.go`, `server/internal/httpapi/gen/spec_test.go`

**Interfaces:**
- Consumes: do P01, `gen.StrictServerInterface`, `httpapi.NewHandler`, `httpapi.Deps`, `httpapi.WriteProblem`, `httpapi.CodeInternal`, e os auxiliares de teste `do`, `decodeProblem`, `loadContract`.
- Produces:
  ```go
  package apperr

  type Kind string

  const (
  	Unauthenticated Kind = "unauthenticated" // 401
  	Forbidden       Kind = "forbidden"       // 403
  	NotFound        Kind = "not_found"       // 404
  	Conflict        Kind = "conflict"        // 409
  	Invalid         Kind = "invalid"         // 422
  	RateLimited     Kind = "rate_limited"    // 429
  	Unavailable     Kind = "unavailable"     // 503
  )

  // Error is the only error type handlers return to signal a client-visible failure.
  // Code is the stable machine code that goes into the problem's "code" field
  // (for example "name_conflict"); when empty the Kind string is used.
  type Error struct {
  	Kind   Kind
  	Code   string
  	Detail string // safe to show to the client
  	Err    error  // internal cause; logged, never sent
  }

  func New(kind Kind, code, detail string) *Error
  func Wrap(kind Kind, code, detail string, cause error) *Error
  func (e *Error) Error() string // "<kind>", then ": <detail>" and ": <cause>" when present
  func (e *Error) Unwrap() error
  ```
  ```go
  package httpapi

  // API implements gen.StrictServerInterface by embedding one struct per area. A route that the
  // contract declares and no area implements breaks the build.
  type API struct {
  	System
  }

  // System serves /healthz, /readyz and /v1/server-info. It is the P01 type, now exported.
  type System struct{ /* the fields the P01 type already had */ }

  // StatusOf maps a Kind to its HTTP status (the table in package apperr); 500 for anything else.
  func StatusOf(k apperr.Kind) int

  // WriteError writes err as a problem. An *apperr.Error anywhere in the chain gives StatusOf(Kind),
  // code = Code (or the Kind string) and detail = Detail; Unauthenticated also sets
  // "WWW-Authenticate: Bearer". Any other error gives 500 "internal" with no detail.
  // The cause is logged (Error level for 5xx, Info otherwise) with the logger of the request
  // context, slog.Default() when there is none, and never sent.
  func WriteError(w http.ResponseWriter, r *http.Request, err error)

  // WithLogger returns a copy of ctx carrying log, the logger WriteError uses. The outermost
  // middleware of NewHandler stores Deps.Logger with it; tests call it directly.
  func WithLogger(ctx context.Context, log *slog.Logger) context.Context
  ```
  - `WriteError` tem a assinatura do contrato (§3.2): é como as rotas `raw` deste plano (tus, conteúdo, SSE) e as de outros planos (`/v1/ask`, no P07) escrevem erros.
  - `NewHandler` passa a registrar `API{System: ...}`, a usar `WriteError` como `ResponseErrorHandlerFunc` e a pôr, por fora de toda a cadeia do P01, um middleware que chama `WithLogger(r.Context(), d.Logger)`.
  - No contrato: `bearerAuth` global, os parâmetros compartilhados `Id`, `Limit` e `Cursor`, e a exclusão da tag `raw` na geração.

- [ ] **Step 1: Conferir as suposições e criar o branch**

Rode os comandos da primeira tabela de "A verificar no início" e o bloco do volume logo abaixo dela, e trate o que divergir como a seção diz (a segunda tabela é conferida pelos testes das Tasks 7 a 11). Depois:

```bash
git switch main && git switch -c p02a-accounts-files
```

Expected: `git branch --show-current` imprime `p02a-accounts-files`.

- [ ] **Step 2: Write the failing tests**

`server/internal/apperr/apperr_test.go`:

```go
package apperr_test

func TestErrorCarriesKindCodeDetailAndCause(t *testing.T) {
	cause := errors.New("duplicate key value")
	err := apperr.Wrap(apperr.Conflict, "name_conflict", "a sibling already has this name", cause)
	if err.Kind != apperr.Conflict || err.Code != "name_conflict" || err.Detail != "a sibling already has this name" {
		t.Errorf("fields = %+v", err)
	}
	if !errors.Is(err, cause) {
		t.Error("Unwrap must expose the cause")
	}
	var got *apperr.Error
	if !errors.As(fmt.Errorf("layer: %w", err), &got) || got != err {
		t.Error("errors.As must find the *Error through wrapping")
	}
	if msg := err.Error(); msg != "conflict: a sibling already has this name: duplicate key value" {
		t.Errorf("Error() = %q", msg)
	}
	if msg := apperr.New(apperr.NotFound, "", "").Error(); msg != "not_found" {
		t.Errorf("Error() without detail or cause = %q", msg)
	}
}
```

`server/internal/httpapi/errors_test.go`:

```go
package httpapi_test

func writeErr(t *testing.T, log *slog.Logger, err error) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", "/x", nil)
	req = req.WithContext(httpapi.WithLogger(req.Context(), log))
	rec := httptest.NewRecorder()
	httpapi.WriteError(rec, req, err)
	return rec
}

func TestWriteErrorMapsEveryKind(t *testing.T) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := map[apperr.Kind]int{
		apperr.Unauthenticated: 401, apperr.Forbidden: 403, apperr.NotFound: 404, apperr.Conflict: 409,
		apperr.Invalid: 422, apperr.RateLimited: 429, apperr.Unavailable: 503,
	}
	for kind, status := range cases {
		rec := writeErr(t, quiet, apperr.New(kind, "", "shown to the client"))
		if rec.Code != status || httpapi.StatusOf(kind) != status {
			t.Errorf("%s: status = %d, StatusOf = %d, want %d", kind, rec.Code, httpapi.StatusOf(kind), status)
		}
		p := decodeProblem(t, rec)
		if p["code"] != string(kind) || p["detail"] != "shown to the client" {
			t.Errorf("%s: problem = %v", kind, p)
		}
	}
	if got := httpapi.StatusOf("made_up"); got != 500 {
		t.Errorf("unknown kind = %d, want 500", got)
	}
}

func TestWriteErrorUsesCodeAndHidesCause(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	err := fmt.Errorf("layer: %w", apperr.Wrap(apperr.Conflict, "name_conflict", "taken", errors.New("secret-cause")))
	rec := writeErr(t, log, err)
	if p := decodeProblem(t, rec); rec.Code != 409 || p["code"] != "name_conflict" || p["detail"] != "taken" {
		t.Errorf("status = %d, problem = %v", rec.Code, p)
	}
	if strings.Contains(rec.Body.String(), "secret-cause") {
		t.Errorf("response leaks the cause: %s", rec.Body.String())
	}
	if !strings.Contains(logs.String(), "secret-cause") {
		t.Errorf("cause was not logged: %s", logs.String())
	}
}

func TestWriteErrorUnknownErrorIs500WithoutDetail(t *testing.T) {
	var logs bytes.Buffer
	rec := writeErr(t, slog.New(slog.NewJSONHandler(&logs, nil)), errors.New("dial tcp 10.0.0.5:5432: refused"))
	p := decodeProblem(t, rec)
	if rec.Code != 500 || p["code"] != "internal" {
		t.Errorf("status = %d, problem = %v", rec.Code, p)
	}
	if _, ok := p["detail"]; ok || strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Errorf("response leaks the error: %s", rec.Body.String())
	}
	if !strings.Contains(logs.String(), "10.0.0.5") || !strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("error was not logged at Error level: %s", logs.String())
	}
}

func TestWriteErrorWithoutALoggerInTheContext(t *testing.T) {
	rec := httptest.NewRecorder()
	httpapi.WriteError(rec, httptest.NewRequest("GET", "/x", nil), apperr.New(apperr.NotFound, "node_not_found", ""))
	if p := decodeProblem(t, rec); rec.Code != 404 || p["code"] != "node_not_found" {
		t.Errorf("status = %d, problem = %v", rec.Code, p)
	}
}

func TestUnauthenticatedAsksForBearer(t *testing.T) {
	rec := writeErr(t, slog.New(slog.NewTextHandler(io.Discard, nil)), apperr.New(apperr.Unauthenticated, "", ""))
	if got := rec.Header().Get("WWW-Authenticate"); got != "Bearer" {
		t.Errorf("WWW-Authenticate = %q, want Bearer", got)
	}
}
```

Acrescente a `server/internal/httpapi/gen/spec_test.go`:

```go
func TestContractDeclaresBearerAuthAndProblemDefaults(t *testing.T) {
	spec := loadContract(t)
	scheme := spec.Components.SecuritySchemes["bearerAuth"]
	if scheme == nil || scheme.Value.Type != "http" || scheme.Value.Scheme != "bearer" {
		t.Fatalf("components.securitySchemes.bearerAuth is missing or not http bearer")
	}
	if len(spec.Security) != 1 {
		t.Fatalf("global security = %v, want exactly bearerAuth", spec.Security)
	}
	if _, ok := spec.Security[0]["bearerAuth"]; !ok {
		t.Fatalf("global security = %v, want bearerAuth", spec.Security)
	}
	public := map[string]bool{"getHealthz": true, "getReadyz": true, "getServerInfo": true}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if public[op.OperationID] && (op.Security == nil || len(*op.Security) != 0) {
				t.Errorf("%s must declare security: []", op.OperationID)
			}
			if strings.HasPrefix(path, "/v1/") && op.Responses.Default() == nil {
				t.Errorf("%s %s has no default Problem response", method, path)
			}
		}
	}
	for _, name := range []string{"Id", "Limit", "Cursor"} {
		if spec.Components.Parameters[name] == nil {
			t.Errorf("components.parameters.%s is missing", name)
		}
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `cd server && go test ./internal/apperr/ ./internal/httpapi/...`
Expected: FAIL de compilação (`apperr` e `httpapi.WriteError` não existem); em `gen`, `TestContractDeclaresBearerAuthAndProblemDefaults` falha com `bearerAuth is missing`.

- [ ] **Step 4: Editar o contrato e a configuração do gerador**

Em `api/openapi.yaml`:

1. Logo depois do bloco `servers:`, acrescente a segurança global e troque o bloco `tags:` por este:

   ```yaml
   security:
     - bearerAuth: []
   tags:
     - name: system
     - name: auth
     - name: admin
     - name: nodes
     - name: files
     - name: tags
     - name: raw
       description: Routes served outside the generated strict server (tus, SSE, content with Range).
   ```

2. Em cada uma das três operações de sistema (`getHealthz`, `getReadyz`, `getServerInfo`), acrescente `security: []` na linha seguinte à de `summary`.

3. Em `components:`, antes de `responses:`, acrescente:

   ```yaml
     securitySchemes:
       bearerAuth:
         type: http
         scheme: bearer
         bearerFormat: JWT
     parameters:
       Id:
         name: id
         in: path
         required: true
         schema: { type: string, format: uuid }
       Limit:
         name: limit
         in: query
         description: Page size.
         schema: { type: integer, minimum: 1, maximum: 200, default: 50 }
       Cursor:
         name: cursor
         in: query
         description: Opaque cursor taken from next_cursor of the previous page.
         schema: { type: string }
   ```

No fim de `server/internal/httpapi/oapi-codegen.yaml`:

```yaml
output-options:
  exclude-tags: [raw]
```

Run: `make server-generate`
Expected: `git diff --stat` mostra `api.gen.go` alterado (o contrato embutido mudou); nenhum tipo novo de rota.

- [ ] **Step 5: Implement `apperr`, `api.go`, `errors.go` and the changes in `system.go` and `server.go`**

Conforme as interfaces. Em `system.go`, o tipo do P01 passa a se chamar `System`; nada mais muda nele. Em `api.go` fica a struct `API` e a linha `var _ gen.StrictServerInterface = API{}`. Em `errors.go`, `WithLogger` guarda o logger numa chave de contexto não exportada e `WriteError` o lê de `r.Context()` (sem ele, `slog.Default()`), procura o `*apperr.Error` com `errors.As` e escreve o corpo com `NewProblem` do P01. Em `server.go`, `NewHandler` entrega `API{System: ...}` ao gerador, troca o `ResponseErrorHandlerFunc` por `func(w http.ResponseWriter, r *http.Request, err error) { WriteError(w, r, err) }` e embrulha a cadeia do P01 num último middleware, o mais externo, que troca a requisição por `r.WithContext(WithLogger(r.Context(), d.Logger))`. Ele fica por fora do middleware de métricas, como o P01 exige de quem troca a requisição.

- [ ] **Step 6: Run tests to verify they pass**

Run: `cd server && go test -race ./internal/apperr/ ./internal/httpapi/...`
Expected: `ok` nos três pacotes; os testes do P01 (`TestHealthz`, `TestResponsesMatchContract`…) continuam passando.

- [ ] **Step 7: Commit**

```bash
git add -A
git commit -s -m "feat(server): add apperr, composed API handlers and bearer auth in the contract"
```

---


### Task 2: Configuração do P02, chave mestra e volume de dados

**Files:**
- Create: `server/internal/config/secret.go`, `server/internal/config/proxies.go`, `server/internal/secrets/secrets.go`
- Modify: `server/internal/config/config.go`, `server/internal/cli/cli_test.go`, `server/internal/cli/serve_test.go`
- Modify: `server/Dockerfile`, `infra/compose/docker-compose.yml`, `infra/compose/.env.example`, `infra/scripts/smoke.sh`, `Makefile`
- Test: `server/internal/config/config_test.go`, `server/internal/secrets/secrets_test.go`

**Interfaces:**
- Consumes: `config.Config`, `config.Load`, `config.Error` e os auxiliares `validDB` e `env` de `config_test.go` (P01, Task 3); o Compose, o `Dockerfile` e o `smoke.sh` do P01 (Task 9).
- Produces:
  ```go
  package config

  // Secret holds a sensitive value. Every way of printing or encoding it gives "REDACTED";
  // []byte(s) gives the value itself. It is a string so that Config stays comparable.
  type Secret string

  func (Secret) String() string               // "REDACTED"
  func (Secret) GoString() string             // "REDACTED"
  func (Secret) LogValue() slog.Value         // "REDACTED"
  func (Secret) MarshalText() ([]byte, error) // "REDACTED"

  // Proxies is the validated SFM_TRUSTED_PROXIES: canonical prefixes joined by commas, "" for none.
  // It is a string so that Config stays comparable.
  type Proxies string

  // Prefixes returns the trusted proxies; a single address is a /32 or /128 prefix.
  func (p Proxies) Prefixes() []netip.Prefix

  // New fields of Config, after the P01 ones:
  	SecretKey       Secret        // SFM_SECRET_KEY         required; standard base64 of at least 32 bytes; holds the decoded bytes
  	TrustedProxies  Proxies       // SFM_TRUSTED_PROXIES    default ""; comma-separated IP addresses or CIDR prefixes
  	DataDir         string        // SFM_DATA_DIR           default "/var/lib/sfm"; must be an absolute path
  	MaxUploadBytes  int64         // SFM_MAX_UPLOAD_BYTES   default 53687091200; must be > 0
  	AccessTokenTTL  time.Duration // SFM_ACCESS_TOKEN_TTL   default 15m; > 0
  	RefreshTokenTTL time.Duration // SFM_REFRESH_TOKEN_TTL  default 1440h; > 0
  	ContentURLTTL   time.Duration // SFM_CONTENT_URL_TTL    default 6h; > 0
  	UploadTTL       time.Duration // SFM_UPLOAD_TTL         default 168h; > 0
  	TrashRetention  time.Duration // SFM_TRASH_RETENTION    default 720h; > 0
  	VersionKeep     int           // SFM_VERSION_KEEP       default 10; >= 1
  ```
  ```go
  package secrets

  // Keyring derives purpose-specific keys from SFM_SECRET_KEY with HKDF-SHA256.
  type Keyring struct{ /* a copy of the master key */ }

  func New(master []byte) (*Keyring, error) // error when shorter than 32 bytes
  // Derive is HKDF-SHA256 with no salt and info "sfm:"+purpose. n is at most 8160.
  func (k *Keyring) Derive(purpose string, n int) []byte
  func (k *Keyring) Seal(purpose string, plaintext []byte) ([]byte, error) // AES-256-GCM, nonce prepended
  func (k *Keyring) Open(purpose string, sealed []byte) ([]byte, error)
  ```
  Propósitos em uso: `access-token`, `refresh-token`, `content-url` (este plano) e `ai-credentials` (P04).
  - Imagem do servidor com `/var/lib/sfm` pertencente ao uid 10001; serviço `server` do Compose com `SFM_SECRET_KEY` obrigatória e o volume `data` montado em `/var/lib/sfm` (contrato §3.5).

- [ ] **Step 1: Write the failing tests**

Em `server/internal/config/config_test.go`, mantenha `validDB` e `env` do P01 e **substitua** `TestLoadDefaults`, `TestLoadOverrides` e `TestLoadRejectsBadValues` por:

```go
package config_test

// validKey is the standard base64 of the bytes 0x00 to 0x1f.
const validKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

func keyBytes() []byte {
	b := make([]byte, 32)
	for i := range b {
		b[i] = byte(i)
	}
	return b
}

// required returns the variables without which Load fails, plus extra.
func required(extra map[string]string) map[string]string {
	m := map[string]string{"SFM_DATABASE_URL": validDB, "SFM_SECRET_KEY": validKey}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestLoadDefaults(t *testing.T) {
	got, err := config.Load(env(required(nil)))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Config{
		HTTPAddr: ":8080", MetricsAddr: "", DatabaseURL: validDB,
		DBConnectTimeout: 30 * time.Second, AutoMigrate: true,
		LogLevel: slog.LevelInfo, LogFormat: "json", ShutdownTimeout: 15 * time.Second,
		SecretKey: config.Secret(keyBytes()), DataDir: "/var/lib/sfm", MaxUploadBytes: 53687091200,
		AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: 1440 * time.Hour, ContentURLTTL: 6 * time.Hour,
		UploadTTL: 168 * time.Hour, TrashRetention: 720 * time.Hour, VersionKeep: 10,
	}
	if got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestLoadOverrides(t *testing.T) {
	got, err := config.Load(env(required(map[string]string{
		"SFM_HTTP_ADDR": "127.0.0.1:9000", "SFM_METRICS_ADDR": ":9090",
		"SFM_DB_CONNECT_TIMEOUT": "5s", "SFM_AUTO_MIGRATE": "false",
		"SFM_LOG_LEVEL": "debug", "SFM_LOG_FORMAT": "text", "SFM_SHUTDOWN_TIMEOUT": "1m",
		"SFM_DATA_DIR": "/srv/sfm", "SFM_MAX_UPLOAD_BYTES": "1048576",
		"SFM_ACCESS_TOKEN_TTL": "5m", "SFM_REFRESH_TOKEN_TTL": "24h", "SFM_CONTENT_URL_TTL": "1h",
		"SFM_UPLOAD_TTL": "48h", "SFM_TRASH_RETENTION": "240h", "SFM_VERSION_KEEP": "3",
		"SFM_TRUSTED_PROXIES": " 10.0.0.0/8, 192.168.1.10 ,fd00::/8",
	})))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Config{
		HTTPAddr: "127.0.0.1:9000", MetricsAddr: ":9090", DatabaseURL: validDB,
		DBConnectTimeout: 5 * time.Second, AutoMigrate: false,
		LogLevel: slog.LevelDebug, LogFormat: "text", ShutdownTimeout: time.Minute,
		SecretKey: config.Secret(keyBytes()), TrustedProxies: "10.0.0.0/8,192.168.1.10/32,fd00::/8",
		DataDir: "/srv/sfm", MaxUploadBytes: 1048576,
		AccessTokenTTL: 5 * time.Minute, RefreshTokenTTL: 24 * time.Hour, ContentURLTTL: time.Hour,
		UploadTTL: 48 * time.Hour, TrashRetention: 240 * time.Hour, VersionKeep: 3,
	}
	if got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	cases := []struct{ name, key, val string }{
		{"missing database url", "SFM_DATABASE_URL", ""},
		{"non-postgres scheme", "SFM_DATABASE_URL", "mysql://sfm:hunter2@db/sfm"},
		{"http addr without port", "SFM_HTTP_ADDR", "localhost"},
		{"metrics addr without port", "SFM_METRICS_ADDR", "localhost"},
		{"unknown log level", "SFM_LOG_LEVEL", "loud"},
		{"unknown log format", "SFM_LOG_FORMAT", "xml"},
		{"unparsable duration", "SFM_SHUTDOWN_TIMEOUT", "soon"},
		{"non-positive duration", "SFM_DB_CONNECT_TIMEOUT", "0s"},
		{"unparsable bool", "SFM_AUTO_MIGRATE", "maybe"},
		{"missing secret key", "SFM_SECRET_KEY", ""},
		{"secret key not base64", "SFM_SECRET_KEY", "not base64!"},
		{"secret key of 16 bytes", "SFM_SECRET_KEY", "AAECAwQFBgcICQoLDA0ODw=="},
		{"proxy given as a host name", "SFM_TRUSTED_PROXIES", "proxy.local"},
		{"proxy prefix longer than the address", "SFM_TRUSTED_PROXIES", "10.0.0.0/33"},
		{"relative data dir", "SFM_DATA_DIR", "data"},
		{"zero max upload", "SFM_MAX_UPLOAD_BYTES", "0"},
		{"max upload with a unit", "SFM_MAX_UPLOAD_BYTES", "50GiB"},
		{"non-positive token ttl", "SFM_ACCESS_TOKEN_TTL", "0s"},
		{"unparsable retention", "SFM_TRASH_RETENTION", "30d"},
		{"zero versions kept", "SFM_VERSION_KEEP", "0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := required(nil)
			m[tc.key] = tc.val
			_, err := config.Load(env(m))
			var ce *config.Error
			if !errors.As(err, &ce) {
				t.Fatalf("err = %v, want *config.Error", err)
			}
			if ce.Var != tc.key {
				t.Errorf("Var = %q, want %q", ce.Var, tc.key)
			}
			if !strings.HasPrefix(err.Error(), "invalid configuration: "+tc.key+": ") {
				t.Errorf("message = %q", err.Error())
			}
			if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), validKey) {
				t.Errorf("error leaks a secret: %v", err)
			}
		})
	}
}

func TestTrustedProxiesPrefixes(t *testing.T) {
	cfg, err := config.Load(env(required(map[string]string{"SFM_TRUSTED_PROXIES": "10.1.2.3/8,::1"})))
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	if got := cfg.TrustedProxies.Prefixes(); cfg.TrustedProxies != "10.0.0.0/8,::1/128" || !slices.Equal(got, want) {
		t.Errorf("TrustedProxies = %q, Prefixes() = %v", cfg.TrustedProxies, got)
	}
	if got := config.Proxies("").Prefixes(); len(got) != 0 {
		t.Errorf("no proxies: Prefixes() = %v", got)
	}
}

func TestDatabaseURLIsCheckedBeforeTheSecretKey(t *testing.T) {
	_, err := config.Load(env(map[string]string{}))
	var ce *config.Error
	if !errors.As(err, &ce) || ce.Var != "SFM_DATABASE_URL" {
		t.Errorf("err = %v, want the SFM_DATABASE_URL error first", err)
	}
}

func TestSecretKeyIsNeverPrinted(t *testing.T) {
	cfg, err := config.Load(env(required(nil)))
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("config", "cfg", cfg, "key", cfg.SecretKey)
	asJSON, _ := json.Marshal(cfg)
	out := fmt.Sprintf("%v %+v %#v %s %q %x", cfg, cfg, cfg, cfg.SecretKey, cfg.SecretKey, cfg.SecretKey) +
		logs.String() + string(asJSON)
	if strings.Contains(out, validKey) || strings.Contains(out, string(keyBytes())) ||
		strings.Contains(out, "000102030405") {
		t.Errorf("the key leaks:\n%s", out)
	}
	if !strings.Contains(out, "REDACTED") {
		t.Errorf("want REDACTED in place of the key:\n%s", out)
	}
	if !bytes.Equal([]byte(cfg.SecretKey), keyBytes()) {
		t.Error("[]byte(SecretKey) must give the decoded key")
	}
}
```

`server/internal/secrets/secrets_test.go` (o vetor de `Derive` foi calculado com a implementação de referência; mudar o `info` do HKDF muda todos os tokens e todas as credenciais cifradas):

```go
package secrets_test

func master() []byte {
	m := make([]byte, 32)
	for i := range m {
		m[i] = byte(i)
	}
	return m
}

func TestNewRejectsShortMaster(t *testing.T) {
	if _, err := secrets.New(make([]byte, 31)); err == nil {
		t.Error("a 31-byte master key must be rejected")
	}
	if _, err := secrets.New(make([]byte, 32)); err != nil {
		t.Errorf("a 32-byte master key must be accepted: %v", err)
	}
}

func TestDeriveIsStableAndBoundToPurpose(t *testing.T) {
	k, _ := secrets.New(master())
	got := hex.EncodeToString(k.Derive("access-token", 32))
	// HKDF-SHA256, no salt, info "sfm:access-token". Changing this breaks every token and every sealed credential.
	if want := "56efd6724aa00c54f95caef2cb52603d4393699aed044e19a0470bb9e632934e"; got != want {
		t.Errorf("Derive(access-token) = %s, want %s", got, want)
	}
	if bytes.Equal(k.Derive("access-token", 32), k.Derive("refresh-token", 32)) {
		t.Error("different purposes must give different keys")
	}
	if n := len(k.Derive("content-url", 48)); n != 48 {
		t.Errorf("len = %d, want 48", n)
	}
	other, _ := secrets.New(bytes.Repeat([]byte{9}, 32))
	if bytes.Equal(k.Derive("access-token", 32), other.Derive("access-token", 32)) {
		t.Error("different master keys must give different keys")
	}
}

func TestSealOpen(t *testing.T) {
	k, _ := secrets.New(master())
	a, err := k.Seal("ai-credentials", []byte("sk-test"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := k.Seal("ai-credentials", []byte("sk-test"))
	if bytes.Equal(a, b) {
		t.Error("two seals of the same value must differ (random nonce)")
	}
	if bytes.Contains(a, []byte("sk-test")) {
		t.Error("sealed value contains the plaintext")
	}
	if len(a) != 12+len("sk-test")+16 {
		t.Errorf("sealed length = %d, want nonce(12) + plaintext + tag(16)", len(a))
	}
	if got, err := k.Open("ai-credentials", a); err != nil || string(got) != "sk-test" {
		t.Errorf("Open = %q, %v", got, err)
	}
	if _, err := k.Open("content-url", a); err == nil {
		t.Error("opening with another purpose must fail")
	}
	a[len(a)-1] ^= 1
	if _, err := k.Open("ai-credentials", a); err == nil {
		t.Error("a tampered value must not open")
	}
	if _, err := k.Open("ai-credentials", []byte("short")); err == nil {
		t.Error("a truncated value must not open")
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/config/ ./internal/secrets/`
Expected: FAIL de compilação (`config.Secret` e o pacote `secrets` não existem).

- [ ] **Step 3: Implement `secret.go`, the new fields in `config.go`, and `secrets.go`**

Conforme as interfaces. `Load` valida primeiro as variáveis do P01, na ordem que já tinham, e depois as deste plano, na ordem da tabela acima (`TestDatabaseURLIsCheckedBeforeTheSecretKey` prende isso). `SFM_SECRET_KEY` é decodificada com `base64.StdEncoding`; o `Reason` de um erro nunca cita o valor. `SFM_TRUSTED_PROXIES` é separada por vírgulas, cada item sem espaços nas pontas e itens vazios ignorados; um item com `/` passa por `netip.ParsePrefix` e `.Masked()`, os outros por `netip.ParseAddr`, `.Unmap()` e `netip.PrefixFrom(a, a.BitLen())`; o valor guardado são os prefixos em `String()`, unidos por vírgula (`Prefixes` refaz o caminho com `netip.MustParsePrefix`). `SFM_MAX_UPLOAD_BYTES` e `SFM_VERSION_KEEP` com `strconv.ParseInt`; `SFM_DATA_DIR` com `filepath.IsAbs`. Em `secrets`, `Derive` usa `crypto/hkdf.Key(sha256.New, master, nil, "sfm:"+purpose, n)` da biblioteca padrão; `Seal` gera um nonce de 12 bytes com `crypto/rand` e devolve `nonce || ciphertext || tag`.

- [ ] **Step 4: Dar a chave e o diretório de dados aos testes do `cli`**

A partir daqui `sfm serve` e `sfm migrate` exigem `SFM_SECRET_KEY`. Em `server/internal/cli/cli_test.go`, acrescente:

```go
// testSecretKey is the standard base64 of the bytes 0x00 to 0x1f.
const testSecretKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="
```

e, em cada mapa de ambiente que chega a `config.Load` com uma URL de banco, as chaves `"SFM_SECRET_KEY": testSecretKey` e `"SFM_DATA_DIR": t.TempDir()`. São os mapas de `TestServeUnreachableDatabaseExits1` e `TestMigrateUpAndStatus` (`cli_test.go`) e de `TestServeEndToEnd`, `TestServeLogsRedactedDatabaseURL` e `TestMetricsListenerIsSeparate` (`serve_test.go`). `TestServeWithoutDatabaseURLExits2` fica como está.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/config/ ./internal/secrets/ ./internal/cli/`
Expected: `ok` nos três pacotes.

- [ ] **Step 6: Chave e volume na pilha de desenvolvimento**

`server/Dockerfile`, no estágio final, a linha do `useradd` passa a terminar assim:

```dockerfile
    && useradd --system --uid 10001 --no-create-home --shell /usr/sbin/nologin sfm \
    && mkdir -p /var/lib/sfm && chown 10001:10001 /var/lib/sfm
```

Em `infra/compose/docker-compose.yml`, no serviço `server`, acrescente ao `environment` e monte o volume:

```yaml
      SFM_SECRET_KEY: ${SFM_SECRET_KEY:?set SFM_SECRET_KEY}
      SFM_DATA_DIR: /var/lib/sfm
    volumes:
      # Blobs and unfinished uploads. One volume: a finished upload becomes a blob by hard link.
      - data:/var/lib/sfm
```

e, no bloco `volumes:` do fim do arquivo, a linha `  data:` depois de `  pgdata:`.

Em `infra/compose/.env.example`, acrescente:

```
# 32 random bytes in standard base64, for example the output of: openssl rand -base64 32
# It signs tokens and content links: changing it signs every user out.
SFM_SECRET_KEY=change-me
```

No `Makefile` da raiz, o alvo `dev-up` passa a gerar a chave quando cria o `.env`:

```make
dev-up:
	@test -f infra/compose/.env || { grep -v '^SFM_SECRET_KEY=' infra/compose/.env.example > infra/compose/.env; \
	  printf 'SFM_SECRET_KEY=%s\n' "$$(head -c 32 /dev/urandom | base64)" >> infra/compose/.env; }
	$(COMPOSE) --env-file infra/compose/.env up -d --build --wait
```

Em `infra/scripts/smoke.sh`, no `heredoc` que escreve o `envfile`, acrescente a linha `SFM_SECRET_KEY=$(head -c 32 /dev/urandom | base64)`.

- [ ] **Step 7: Verificar a pilha**

Run: `make compose-config && make smoke`
Expected: `compose-config` sai com 0; a última linha do `smoke` é `SMOKE PASS` (os oito passos do P01, agora com a chave e o volume).

- [ ] **Step 8: Commit**

```bash
git add -A && make check-headers
git commit -s -m "feat(server): add P02 configuration, the secret keyring and the data volume"
```

---


### Task 3: Primitivas de `auth` — principal, senhas, tokens e URLs assinadas

**Files:**
- Create: `server/internal/auth/principal.go`, `password.go`, `tokens.go`, `content.go`
- Test: `server/internal/auth/principal_test.go`, `password_test.go`, `tokens_test.go`, `content_test.go`

**Interfaces:**
- Consumes: `apperr` (Task 1); `secrets.Keyring.Derive` (Task 2).
- Produces:
  ```go
  package auth

  type Role string

  const (
  	RoleAdmin Role = "admin"
  	RoleUser  Role = "user"
  )

  type Principal struct {
  	UserID    uuid.UUID
  	SessionID uuid.UUID
  	Role      Role
  }

  func From(ctx context.Context) (Principal, bool)
  func Require(ctx context.Context) (Principal, error)      // apperr.Unauthenticated when absent
  func RequireAdmin(ctx context.Context) (Principal, error) // apperr.Forbidden when not an admin
  func WithPrincipal(ctx context.Context, p Principal) context.Context // for tests and internal callers

  // WithFailure records that the credentials could not be checked (the database did not answer).
  // From then reports false, and Require and RequireAdmin return apperr.Unavailable wrapping cause,
  // so that a client keeps its session instead of being signed out by a 401.
  func WithFailure(ctx context.Context, cause error) context.Context

  // HashPassword returns an argon2id hash in PHC form: m=65536 KiB, t=3, p=4, 16-byte salt, 32-byte key.
  func HashPassword(password string) (string, error)
  // VerifyPassword checks password against a PHC argon2id hash with the parameters stored in it.
  // A malformed hash is an error, not a mismatch.
  func VerifyPassword(encoded, password string) (bool, error)

  var ErrInvalidToken = errors.New("auth: invalid token")

  // Tokens issues and checks access tokens (HS256 JWT) and refresh tokens.
  type Tokens struct {
  	Now func() time.Time // the clock; time.Now unless a test replaces it
  	/* keys derived from the keyring and the access TTL */
  }

  func NewTokens(k *secrets.Keyring, accessTTL time.Duration) *Tokens

  type AccessClaims struct {
  	UserID    uuid.UUID
  	SessionID uuid.UUID
  	ExpiresAt time.Time
  }

  // Access returns a JWT for the session, valid for the access TTL (expiry truncated to the second).
  func (t *Tokens) Access(userID, sessionID uuid.UUID) (token string, expiresAt time.Time)
  func (t *Tokens) ParseAccess(token string) (AccessClaims, error) // ErrInvalidToken for anything wrong or expired
  // Refresh derives the refresh token of a session generation; nothing about it is stored.
  func (t *Tokens) Refresh(sessionID uuid.UUID, generation int32) string
  func (t *Tokens) ParseRefresh(token string) (sessionID uuid.UUID, generation int32, err error)

  // ContentSigner issues and checks the `t` query token of content and thumbnail URLs.
  // It is built from secrets.Keyring (purpose "content-url") and SFM_CONTENT_URL_TTL.
  type ContentSigner struct {
  	Now func() time.Time
  	/* key and TTL */
  }

  func NewContentSigner(k *secrets.Keyring, ttl time.Duration) *ContentSigner

  // Token authorizes one user to read one version of one node until the TTL passes.
  func (c *ContentSigner) Token(userID, nodeID, versionID uuid.UUID) string

  // CallerForContent resolves who is asking for a node's content or thumbnail: the bearer principal
  // when there is one; otherwise the user of a valid `t` token issued for that node. versionID is the
  // version the token was issued for, or uuid.Nil with a bearer principal. apperr.Unauthenticated otherwise.
  // The version slot is opaque: nothing here looks the id up, so each caller checks it against what
  // it serves (the content and thumbnail routes require a version of nodeID; the voice-note audio
  // route of P05, which signs a note id in this slot, requires that note's id).
  func (c *ContentSigner) CallerForContent(r *http.Request, nodeID uuid.UUID) (p Principal, versionID uuid.UUID, err error)
  ```

- [ ] **Step 1: Write the failing tests**

`server/internal/auth/principal_test.go` (os auxiliares e valores fixos daqui servem aos outros testes do pacote):

```go
package auth_test

func keyring(t *testing.T, fill byte) *secrets.Keyring {
	t.Helper()
	k, err := secrets.New(bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func kindOf(err error) apperr.Kind {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Kind
	}
	return ""
}

var (
	userID    = uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000a1")
	sessionID = uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000b2")
	nodeID    = uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000c3")
	versionID = uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000d4")
	t0        = time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
)

func TestPrincipalInContext(t *testing.T) {
	ctx := context.Background()
	if _, ok := auth.From(ctx); ok {
		t.Error("From on an empty context must report false")
	}
	if _, err := auth.Require(ctx); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("Require without a principal = %v, want unauthenticated", err)
	}
	if _, err := auth.RequireAdmin(ctx); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("RequireAdmin without a principal = %v, want unauthenticated", err)
	}
	user := auth.Principal{UserID: userID, SessionID: sessionID, Role: auth.RoleUser}
	ctx = auth.WithPrincipal(ctx, user)
	if got, ok := auth.From(ctx); !ok || got != user {
		t.Errorf("From = %+v, %v", got, ok)
	}
	if got, err := auth.Require(ctx); err != nil || got != user {
		t.Errorf("Require = %+v, %v", got, err)
	}
	if _, err := auth.RequireAdmin(ctx); kindOf(err) != apperr.Forbidden {
		t.Errorf("RequireAdmin for a plain user = %v, want forbidden", err)
	}
	admin := auth.Principal{UserID: userID, SessionID: sessionID, Role: auth.RoleAdmin}
	if got, err := auth.RequireAdmin(auth.WithPrincipal(ctx, admin)); err != nil || got != admin {
		t.Errorf("RequireAdmin for an admin = %+v, %v", got, err)
	}
}

func TestRequireReportsUnavailableWhenCheckFailed(t *testing.T) {
	cause := errors.New("dial tcp: connection refused")
	ctx := auth.WithFailure(context.Background(), cause)
	if _, ok := auth.From(ctx); ok {
		t.Error("From must report false when the check failed")
	}
	_, err := auth.Require(ctx)
	if kindOf(err) != apperr.Unavailable {
		t.Fatalf("Require = %v, want unavailable (a 401 here would log the user out)", err)
	}
	if !errors.Is(err, cause) {
		t.Error("the cause must be kept for the log")
	}
	if _, err := auth.RequireAdmin(ctx); kindOf(err) != apperr.Unavailable {
		t.Errorf("RequireAdmin = %v, want unavailable", err)
	}
}
```

`server/internal/auth/password_test.go`:

```go
package auth_test

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := auth.HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Errorf("hash = %q, want the argon2id PHC format with m=65536,t=3,p=4", hash)
	}
	if again, _ := auth.HashPassword("correct horse battery staple"); again == hash {
		t.Error("two hashes of one password must differ (random salt)")
	}
	if ok, err := auth.VerifyPassword(hash, "correct horse battery staple"); err != nil || !ok {
		t.Errorf("right password: %v, %v", ok, err)
	}
	if ok, err := auth.VerifyPassword(hash, "Correct horse battery staple"); err != nil || ok {
		t.Errorf("wrong password: %v, %v", ok, err)
	}
}

func TestVerifyUsesTheParametersStoredInTheHash(t *testing.T) {
	// Produced with m=19456,t=2,p=1 and the salt "0123456789abcdef": older or future parameters keep working.
	const stored = "$argon2id$v=19$m=19456,t=2,p=1$MDEyMzQ1Njc4OWFiY2RlZg$gy5SuVm5Z7Vw7keB9se9p87QGcomaseB/S2U1OhTsM0"
	if ok, err := auth.VerifyPassword(stored, "correct horse battery staple"); err != nil || !ok {
		t.Errorf("VerifyPassword = %v, %v", ok, err)
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	for _, bad := range []string{"", "plaintext", "$argon2i$v=19$m=65536,t=3,p=4$c2FsdA$aGFzaA", "$argon2id$v=19$m=0,t=3,p=4$c2FsdA$aGFzaA", "$argon2id$v=19$m=65536,t=3,p=4$!!$aGFzaA"} {
		if ok, err := auth.VerifyPassword(bad, "x"); err == nil || ok {
			t.Errorf("VerifyPassword(%q) = %v, %v; want an error", bad, ok, err)
		}
	}
}
```

`server/internal/auth/tokens_test.go`:

```go
package auth_test

func tokensAt(t *testing.T, fill byte, now *time.Time) *auth.Tokens {
	tk := auth.NewTokens(keyring(t, fill), 15*time.Minute)
	tk.Now = func() time.Time { return *now }
	return tk
}

func TestAccessTokenRoundTrip(t *testing.T) {
	now := t0
	tk := tokensAt(t, 1, &now)
	token, exp := tk.Access(userID, sessionID)
	if !exp.Equal(t0.Add(15 * time.Minute)) {
		t.Errorf("expires at %v, want %v", exp, t0.Add(15*time.Minute))
	}
	if !strings.HasPrefix(token, "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.") || strings.Count(token, ".") != 2 {
		t.Errorf("token = %q, want a compact HS256 JWT", token)
	}
	claims, err := tk.ParseAccess(token)
	if err != nil || claims.UserID != userID || claims.SessionID != sessionID || !claims.ExpiresAt.Equal(exp) {
		t.Errorf("claims = %+v, %v", claims, err)
	}

	now = t0.Add(15*time.Minute - time.Second)
	if _, err := tk.ParseAccess(token); err != nil {
		t.Errorf("one second before expiry: %v", err)
	}
	now = t0.Add(15 * time.Minute)
	if _, err := tk.ParseAccess(token); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("at expiry: %v, want ErrInvalidToken", err)
	}
}

func TestAccessTokenRejectsForgeries(t *testing.T) {
	now := t0
	tk := tokensAt(t, 1, &now)
	token, _ := tk.Access(userID, sessionID)
	parts := strings.Split(token, ".")
	enc := base64.RawURLEncoding

	otherKey, _ := tokensAt(t, 2, &now).Access(userID, sessionID)
	swapped := parts[0] + "." + enc.EncodeToString([]byte(`{"sub":"`+uuid.NewString()+`","sid":"`+sessionID.String()+`","iat":1,"exp":9999999999}`)) + "." + parts[2]
	algNone := enc.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)) + "." + parts[1] + "."
	otherHeader := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"HS256"}`)) + "." + parts[1] + "." + parts[2]

	for name, forged := range map[string]string{
		"empty": "", "garbage": "abc", "two parts": parts[0] + "." + parts[1],
		"signed with another key": otherKey, "payload swapped": swapped,
		"alg none": algNone, "reordered header": otherHeader,
		"a refresh token": tk.Refresh(sessionID, 1),
	} {
		if _, err := tk.ParseAccess(forged); !errors.Is(err, auth.ErrInvalidToken) {
			t.Errorf("%s: err = %v, want ErrInvalidToken", name, err)
		}
	}
}

func TestRefreshTokenIsDerivedFromSessionAndGeneration(t *testing.T) {
	now := t0
	tk := tokensAt(t, 1, &now)
	first := tk.Refresh(sessionID, 1)
	if !strings.HasPrefix(first, "sfr_") {
		t.Errorf("token = %q, want the sfr_ prefix", first)
	}
	if tk.Refresh(sessionID, 1) != first {
		t.Error("the same session and generation must give the same token")
	}
	if tk.Refresh(sessionID, 2) == first || tk.Refresh(userID, 1) == first {
		t.Error("another generation or session must give another token")
	}
	id, gen, err := tk.ParseRefresh(tk.Refresh(sessionID, 7))
	if err != nil || id != sessionID || gen != 7 {
		t.Errorf("ParseRefresh = %v, %d, %v", id, gen, err)
	}
	for name, bad := range map[string]string{
		"empty": "", "no prefix": strings.TrimPrefix(first, "sfr_"), "truncated": first[:len(first)-2],
		"other key": tokensAt(t, 2, &now).Refresh(sessionID, 1), "flipped": first[:10] + "A" + first[11:],
	} {
		if _, _, err := tk.ParseRefresh(bad); !errors.Is(err, auth.ErrInvalidToken) {
			t.Errorf("%s: err = %v, want ErrInvalidToken", name, err)
		}
	}
}
```

`server/internal/auth/content_test.go`:

```go
package auth_test

func TestContentToken(t *testing.T) {
	now := t0
	signer := auth.NewContentSigner(keyring(t, 1), 6*time.Hour)
	signer.Now = func() time.Time { return now }
	token := signer.Token(userID, nodeID, versionID)

	get := func(target string) (auth.Principal, uuid.UUID, error) {
		return signer.CallerForContent(httptest.NewRequest("GET", target, nil), nodeID)
	}
	p, v, err := get("/v1/files/x/content?t=" + token)
	if err != nil || p != (auth.Principal{UserID: userID, Role: auth.RoleUser}) || v != versionID {
		t.Fatalf("valid token: %+v, %v, %v", p, v, err)
	}

	otherNode := uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000ff")
	if _, _, err := signer.CallerForContent(httptest.NewRequest("GET", "/x?t="+token, nil), otherNode); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("token used on another node: %v, want unauthenticated", err)
	}
	for name, target := range map[string]string{
		"no token": "/x", "garbage": "/x?t=abc", "tampered": "/x?t=" + token[:20] + "A" + token[21:],
	} {
		if _, _, err := get(target); kindOf(err) != apperr.Unauthenticated {
			t.Errorf("%s: %v, want unauthenticated", name, err)
		}
	}
	otherKey := auth.NewContentSigner(keyring(t, 2), 6*time.Hour)
	if _, _, err := get("/x?t=" + otherKey.Token(userID, nodeID, versionID)); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("token from another key: %v", err)
	}

	now = t0.Add(6*time.Hour - time.Second)
	if _, _, err := get("/x?t=" + token); err != nil {
		t.Errorf("one second before expiry: %v", err)
	}
	now = t0.Add(6 * time.Hour)
	if _, _, err := get("/x?t=" + token); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("at expiry: %v, want unauthenticated", err)
	}
}

func TestCallerForContentPrefersTheBearerPrincipal(t *testing.T) {
	signer := auth.NewContentSigner(keyring(t, 1), 6*time.Hour)
	bearer := auth.Principal{UserID: userID, SessionID: sessionID, Role: auth.RoleAdmin}
	req := httptest.NewRequest("GET", "/x?t=garbage", nil)
	p, v, err := signer.CallerForContent(req.WithContext(auth.WithPrincipal(req.Context(), bearer)), nodeID)
	if err != nil || p != bearer || v != uuid.Nil {
		t.Errorf("bearer principal: %+v, %v, %v; want the principal and uuid.Nil", p, v, err)
	}
	down := req.WithContext(auth.WithFailure(req.Context(), errors.New("db down")))
	if _, _, err := signer.CallerForContent(down, nodeID); kindOf(err) != apperr.Unavailable {
		t.Errorf("failed session check: %v, want unavailable", err)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/auth/`
Expected: FAIL de compilação (o pacote `auth` não existe).

- [ ] **Step 3: Implement the four files**

```bash
cd server && go get golang.org/x/crypto@v0.59.0
```

Conforme as interfaces. Formatos, que os testes prendem em parte e que ninguém fora do pacote lê:

- **Contexto:** uma chave não exportada guarda `{principal, falha}`; `WithFailure` grava só a falha.
- **Senha:** `argon2.IDKey`; a string é `$argon2id$v=19$m=65536,t=3,p=4$<sal>$<chave>` com `base64.RawStdEncoding`. `VerifyPassword` aceita `m` de 1 a 1048576, `t` de 1 a 16 e `p` ≥ 1, e compara com `subtle.ConstantTimeCompare`.
- **Token de acesso:** JWT compacto com o cabeçalho fixo `eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9` (`{"alg":"HS256","typ":"JWT"}`), claims `{"sub","sid","iat","exp"}` e HMAC-SHA256 com `Derive("access-token", 32)`; tudo em `base64.RawURLEncoding`. `ParseAccess` exige exatamente esse cabeçalho (não há negociação de algoritmo) e `Now() < exp`.
- **Token de renovação:** `"sfr_" + base64url(sessão[16] || geração uint32 big-endian || mac[32])`, com `mac = HMAC-SHA256(Derive("refresh-token", 32), "refresh\x00" || sessão || geração)`. Geração < 1 é inválida.
- **Token de conteúdo:** `base64url(usuário[16] || versão[16] || expiração uint64 big-endian em segundos Unix || mac[32])`, com `mac = HMAC-SHA256(Derive("content-url", 32), "content\x00" || nó || usuário || versão || expiração)`. O nó não viaja no token: vem da rota, e um token usado em outro nó não confere. Válido enquanto `Now() < expiração`. Com um token válido, o principal devolvido é `{UserID: <usuário>, Role: RoleUser}`; quem chama confere o acesso ao nó com `files.Authorize`.
- `CallerForContent`: se `Require` dá um principal, ele vence; se `Require` dá `Unavailable`, esse erro volta; senão vale o `t`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test -race ./internal/auth/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(auth): add principals, argon2id passwords, tokens and signed content URLs"
```

---


### Task 4: Contas e sessões — esquema, `store.InTx` e `auth.Service`

**Files:**
- Create: `server/internal/store/migrations/00010_accounts.sql`, `server/internal/store/queries/accounts.sql`
- Create: `server/internal/store/tx.go`, `server/internal/auth/service.go`
- Modify: `server/sqlc.yaml`, `server/internal/store/store.go`
- Modify (gerado): `server/internal/store/db/`
- Test: `server/internal/store/tx_test.go`, `server/internal/auth/service_test.go`

**Interfaces:**
- Consumes: `store.Store`, `store.Open`, `store.Migrate`, `(*Store).Queries`, `pgtest.NewDatabase` e o auxiliar `openMigrated` de `store_test.go` (P01, Task 6); `auth.Tokens`, `auth.HashPassword`, `auth.VerifyPassword`, `auth.Principal` e os auxiliares de teste `keyring`, `kindOf` e `t0` (Task 3); `apperr` (Task 1).
- Produces:
  ```go
  package store

  // Pool exposes the connection pool: for LISTEN connections and for reads outside a transaction.
  func (s *Store) Pool() *pgxpool.Pool

  // InTx runs fn in a transaction: commit when fn returns nil, rollback otherwise (and on panic,
  // which then propagates).
  func (s *Store) InTx(ctx context.Context, fn func(tx pgx.Tx, q *db.Queries) error) error
  ```
  ```go
  package auth

  type User struct {
  	ID        uuid.UUID
  	Email     string // trimmed and lowercased
  	Name      string
  	Role      Role
  	Locale    string // BCP 47 in canonical form ("pt-BR")
  	Disabled  bool
  	CreatedAt time.Time
  }

  type Session struct {
  	ID         uuid.UUID
  	UserID     uuid.UUID
  	DeviceName string
  	Platform   string
  	CreatedAt  time.Time
  	LastUsedAt time.Time // the last rotation of the refresh token
  	ExpiresAt  time.Time
  }

  // Device describes the client that signs in.
  type Device struct {
  	Name     string // 1 to 100 characters after trimming
  	Platform string // android | ios | macos | windows | linux | cli | other
  }

  type NewUser struct {
  	Email    string
  	Name     string
  	Password string // 8 to 1024 characters
  	Role     Role
  	Locale   string // BCP 47; empty means "en"
  }

  // Issued is what a sign-in or a refresh gives the client.
  type Issued struct {
  	AccessToken     string
  	AccessExpiresAt time.Time
  	RefreshToken    string
  	User            User
  	Session         Session
  }

  // UserChanges is an admin's edit of a user; nil fields stay as they are.
  type UserChanges struct {
  	Name     *string
  	Role     *Role
  	Locale   *string
  	Disabled *bool
  	Password *string
  }

  // MeChanges is a user's edit of their own account; NewPassword needs CurrentPassword.
  type MeChanges struct {
  	Name            *string
  	Locale          *string
  	CurrentPassword *string
  	NewPassword     *string
  }

  // RefreshGrace is how long after a rotation the previous refresh token is still honoured.
  const RefreshGrace = 60 * time.Second

  type Service struct{ /* store, tokens, refresh TTL, hooks */ }

  // NewService builds the account service. Its clock is tokens.Now.
  func NewService(st *store.Store, tokens *Tokens, refreshTTL time.Duration) *Service

  // OnUserCreated registers a function called inside the transaction that creates a user.
  // files.Service uses it to give every user a personal space (Task 8).
  func (s *Service) OnUserCreated(fn func(ctx context.Context, tx pgx.Tx, u User) error)

  func (s *Service) SetupNeeded(ctx context.Context) (bool, error) // true while no user exists
  // CreateFirstAdmin creates an admin (whatever nu.Role says) and signs them in, only while the
  // server has no user; apperr.Conflict "setup_done" otherwise.
  func (s *Service) CreateFirstAdmin(ctx context.Context, nu NewUser, dev Device) (Issued, error)
  func (s *Service) Login(ctx context.Context, email, password string, dev Device) (Issued, error)
  func (s *Service) Refresh(ctx context.Context, refreshToken string) (Issued, error)
  // Authenticate checks an access token and its session, and returns the user's current role.
  func (s *Service) Authenticate(ctx context.Context, accessToken string) (Principal, error)
  func (s *Service) SessionActive(ctx context.Context, sessionID uuid.UUID) (bool, error)
  func (s *Service) Logout(ctx context.Context, p Principal) error
  func (s *Service) User(ctx context.Context, id uuid.UUID) (User, error)
  func (s *Service) Session(ctx context.Context, id uuid.UUID) (Session, error)
  func (s *Service) UpdateMe(ctx context.Context, p Principal, ch MeChanges) (User, error)
  // Sessions lists the principal's live sessions, most recently rotated first.
  func (s *Service) Sessions(ctx context.Context, p Principal) ([]Session, error)
  func (s *Service) RevokeSession(ctx context.Context, p Principal, id uuid.UUID) error
  // ListUsers pages through all users, oldest first; next is "" on the last page.
  func (s *Service) ListUsers(ctx context.Context, cursor string, limit int) (users []User, next string, err error)
  func (s *Service) CreateUser(ctx context.Context, nu NewUser) (User, error)
  func (s *Service) UpdateUser(ctx context.Context, actor Principal, id uuid.UUID, ch UserChanges) (User, error)
  ```
  Códigos de erro (`apperr.Error.Code`) que este serviço produz e a API repassa: `setup_done`, `email_taken`, `last_admin` (409); `invalid_email`, `invalid_name`, `invalid_password`, `invalid_locale`, `invalid_role`, `invalid_platform`, `invalid_device_name`, `invalid_cursor`, `current_password_required`, `wrong_password` (422); `invalid_credentials`, `account_disabled`, `invalid_refresh_token`, `refresh_reused`, `session_ended`, `invalid_token` (401); `user_not_found`, `session_not_found` (404).

- [ ] **Step 1: Write the failing tests**

`server/internal/store/tx_test.go` (usa `openMigrated`, do `store_test.go` do P01):

```go
package store_test

func TestInTxCommitsOrRollsBack(t *testing.T) {
	ctx := context.Background()
	s, _ := openMigrated(t)
	put := func(q *db.Queries, key string) error {
		return q.InsertSettingIfAbsent(ctx, db.InsertSettingIfAbsentParams{Key: key, Value: []byte(`1`)})
	}
	if err := s.InTx(ctx, func(_ pgx.Tx, q *db.Queries) error { return put(q, "committed") }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Queries().GetSetting(ctx, "committed"); err != nil {
		t.Errorf("committed row: %v", err)
	}

	boom := errors.New("boom")
	err := s.InTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := put(q, "rolled-back"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Errorf("InTx = %v, want the error of fn", err)
	}
	if _, err := s.Queries().GetSetting(ctx, "rolled-back"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("row of a failed transaction: %v, want pgx.ErrNoRows", err)
	}

	func() {
		defer func() {
			if r := recover(); r != "kaboom" {
				t.Errorf("recovered %v, want the panic to propagate", r)
			}
		}()
		_ = s.InTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
			_ = put(q, "panicked")
			panic("kaboom")
		})
	}()
	if _, err := s.Queries().GetSetting(ctx, "panicked"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("row of a panicking transaction: %v, want pgx.ErrNoRows", err)
	}
}
```

`server/internal/auth/service_test.go`:

```go
package auth_test

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

// newService returns a Service over a fresh migrated database, with a clock that starts at t0.
func newService(t *testing.T) (*auth.Service, *store.Store, *clock) {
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
	clk := &clock{now: t0}
	tk := auth.NewTokens(keyring(t, 1), 15*time.Minute)
	tk.Now = clk.Now
	return auth.NewService(st, tk, 1440*time.Hour), st, clk
}

func codeOf(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

var phone = auth.Device{Name: "Pixel 9", Platform: "android"}

const anaPassword = "correct horse battery staple"

func ana() auth.NewUser {
	return auth.NewUser{Email: " Ana@Example.com", Name: "Ana", Password: anaPassword, Role: auth.RoleAdmin, Locale: "pt-br"}
}

func principalOf(is auth.Issued) auth.Principal {
	return auth.Principal{UserID: is.User.ID, SessionID: is.Session.ID, Role: is.User.Role}
}

func mustSetup(t *testing.T, svc *auth.Service) auth.Issued {
	t.Helper()
	is, err := svc.CreateFirstAdmin(context.Background(), ana(), phone)
	if err != nil {
		t.Fatal(err)
	}
	return is
}

func TestFirstAdminSetup(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	if req, err := svc.SetupNeeded(ctx); err != nil || !req {
		t.Fatalf("SetupNeeded on an empty server = %v, %v", req, err)
	}
	in := ana()
	in.Role = auth.RoleUser // ignored: the first user is always an admin
	got, err := svc.CreateFirstAdmin(ctx, in, phone)
	if err != nil {
		t.Fatal(err)
	}
	if got.User.Email != "ana@example.com" || got.User.Role != auth.RoleAdmin || got.User.Locale != "pt-BR" {
		t.Errorf("user = %+v", got.User)
	}
	if got.AccessToken == "" || !strings.HasPrefix(got.RefreshToken, "sfr_") ||
		!got.AccessExpiresAt.Equal(t0.Add(15*time.Minute)) {
		t.Errorf("tokens = %q, %q, %v", got.AccessToken, got.RefreshToken, got.AccessExpiresAt)
	}
	if got.Session.DeviceName != "Pixel 9" || got.Session.Platform != "android" ||
		!got.Session.ExpiresAt.Equal(t0.Add(1440*time.Hour)) || !got.Session.LastUsedAt.Equal(t0) {
		t.Errorf("session = %+v", got.Session)
	}
	if req, _ := svc.SetupNeeded(ctx); req {
		t.Error("SetupNeeded must be false once a user exists")
	}
	if _, err := svc.CreateFirstAdmin(ctx, ana(), phone); codeOf(err) != "setup_done" || kindOf(err) != apperr.Conflict {
		t.Errorf("second setup = %v, want conflict setup_done", err)
	}
}

func TestConcurrentFirstAdminCreatesOne(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newService(t)
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			in := ana()
			in.Email = fmt.Sprintf("admin%d@example.com", i)
			_, errs[i] = svc.CreateFirstAdmin(ctx, in, phone)
		}()
	}
	wg.Wait()
	created := 0
	for _, err := range errs {
		switch {
		case err == nil:
			created++
		case codeOf(err) != "setup_done":
			t.Errorf("unexpected error: %v", err)
		}
	}
	if n, _ := st.Queries().CountUsers(ctx); created != 1 || n != 1 {
		t.Errorf("created = %d, users = %d; want exactly one admin", created, n)
	}
}

func TestLoginChecksCredentials(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	admin := mustSetup(t, svc)

	got, err := svc.Login(ctx, "  ANA@example.COM ", anaPassword, auth.Device{Name: "MacBook", Platform: "macos"})
	if err != nil {
		t.Fatal(err)
	}
	if got.User.ID != admin.User.ID || got.Session.ID == admin.Session.ID || got.Session.Platform != "macos" {
		t.Errorf("login = %+v", got)
	}
	for name, c := range map[string][2]string{
		"wrong password": {"ana@example.com", "Correct horse battery staple"},
		"unknown email":  {"bob@example.com", anaPassword},
		"empty":          {"", ""},
	} {
		_, err := svc.Login(ctx, c[0], c[1], phone)
		if codeOf(err) != "invalid_credentials" || kindOf(err) != apperr.Unauthenticated {
			t.Errorf("%s: %v, want unauthenticated invalid_credentials", name, err)
		}
	}
	if _, err := svc.Login(ctx, "ana@example.com", anaPassword, auth.Device{Name: "Amiga", Platform: "amigaos"}); codeOf(err) != "invalid_platform" {
		t.Errorf("unknown platform: %v", err)
	}
	if _, err := svc.Login(ctx, "ana@example.com", anaPassword, auth.Device{Name: " ", Platform: "linux"}); codeOf(err) != "invalid_device_name" {
		t.Errorf("blank device name: %v", err)
	}
}

func TestRefreshRotationGraceAndReuse(t *testing.T) {
	ctx := context.Background()
	svc, _, clk := newService(t)
	gen1 := mustSetup(t, svc).RefreshToken

	// The app refreshes ten minutes later: generation 2.
	clk.now = t0.Add(10 * time.Minute)
	a, err := svc.Refresh(ctx, gen1)
	if err != nil || a.RefreshToken == gen1 || a.AccessToken == "" {
		t.Fatalf("rotation: %+v, %v", a, err)
	}
	if !a.Session.LastUsedAt.Equal(clk.now) || !a.Session.ExpiresAt.Equal(clk.now.Add(1440*time.Hour)) {
		t.Errorf("rotation must move last use and expiry: %+v", a.Session)
	}

	// 30 s later a background job refreshes with the token it still holds: it gets the same
	// refresh token as the app and a fresh access token. Nobody is signed out.
	clk.now = clk.now.Add(30 * time.Second)
	b, err := svc.Refresh(ctx, gen1)
	if err != nil || b.RefreshToken != a.RefreshToken || b.AccessToken == "" {
		t.Fatalf("grace: %+v, %v", b, err)
	}

	// The current token keeps rotating normally: generation 3.
	c, err := svc.Refresh(ctx, a.RefreshToken)
	if err != nil || c.RefreshToken == a.RefreshToken {
		t.Fatalf("second rotation: %+v, %v", c, err)
	}

	// Generation 1 is now two generations old: that is reuse, and the session is revoked.
	if _, err := svc.Refresh(ctx, gen1); codeOf(err) != "refresh_reused" || kindOf(err) != apperr.Unauthenticated {
		t.Errorf("reuse: %v, want unauthenticated refresh_reused", err)
	}
	if _, err := svc.Refresh(ctx, c.RefreshToken); codeOf(err) != "session_ended" {
		t.Errorf("after reuse the current token must stop working: %v", err)
	}
	if _, err := svc.Authenticate(ctx, c.AccessToken); codeOf(err) != "session_ended" {
		t.Errorf("after reuse the access token must stop working: %v", err)
	}
}

func TestRefreshGraceLastsSixtySeconds(t *testing.T) {
	ctx := context.Background()
	svc, _, clk := newService(t)
	gen1 := mustSetup(t, svc).RefreshToken
	a, err := svc.Refresh(ctx, gen1)
	if err != nil {
		t.Fatal(err)
	}
	clk.now = t0.Add(auth.RefreshGrace)
	if b, err := svc.Refresh(ctx, gen1); err != nil || b.RefreshToken != a.RefreshToken {
		t.Errorf("60 s after the rotation: %+v, %v; want the current token", b, err)
	}
	clk.now = t0.Add(auth.RefreshGrace + time.Second)
	if _, err := svc.Refresh(ctx, gen1); codeOf(err) != "refresh_reused" {
		t.Errorf("61 s after the rotation: %v, want refresh_reused", err)
	}
	if _, err := svc.Refresh(ctx, a.RefreshToken); codeOf(err) != "session_ended" {
		t.Errorf("the session must be revoked: %v", err)
	}
}

func TestRefreshRejectsBadAndExpiredTokens(t *testing.T) {
	ctx := context.Background()
	svc, _, clk := newService(t)
	admin := mustSetup(t, svc)
	if _, err := svc.Refresh(ctx, "sfr_garbage"); codeOf(err) != "invalid_refresh_token" {
		t.Errorf("garbage: %v", err)
	}
	if _, err := svc.Refresh(ctx, admin.AccessToken); codeOf(err) != "invalid_refresh_token" {
		t.Errorf("an access token: %v", err)
	}
	clk.now = t0.Add(1440*time.Hour + time.Second)
	if _, err := svc.Refresh(ctx, admin.RefreshToken); codeOf(err) != "session_ended" {
		t.Errorf("after the session expired: %v", err)
	}
}

func TestAuthenticateFollowsTheSession(t *testing.T) {
	ctx := context.Background()
	svc, _, clk := newService(t)
	admin := mustSetup(t, svc)
	p, err := svc.Authenticate(ctx, admin.AccessToken)
	if err != nil || p != principalOf(admin) {
		t.Fatalf("Authenticate = %+v, %v", p, err)
	}
	if ok, err := svc.SessionActive(ctx, p.SessionID); err != nil || !ok {
		t.Errorf("SessionActive = %v, %v", ok, err)
	}
	if _, err := svc.Authenticate(ctx, "not-a-token"); codeOf(err) != "invalid_token" {
		t.Errorf("garbage: %v", err)
	}
	clk.now = t0.Add(15 * time.Minute)
	if _, err := svc.Authenticate(ctx, admin.AccessToken); codeOf(err) != "invalid_token" {
		t.Errorf("expired: %v", err)
	}
	clk.now = t0
	if err := svc.Logout(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, admin.AccessToken); codeOf(err) != "session_ended" || kindOf(err) != apperr.Unauthenticated {
		t.Errorf("after logout: %v", err)
	}
	if ok, _ := svc.SessionActive(ctx, p.SessionID); ok {
		t.Error("SessionActive after logout must be false")
	}
}

func TestAuthenticateReadsTheCurrentRole(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	actor := principalOf(mustSetup(t, svc))
	bob, err := svc.CreateUser(ctx, auth.NewUser{Email: "bob@example.com", Name: "Bob", Password: "12345678", Role: auth.RoleUser})
	if err != nil {
		t.Fatal(err)
	}
	s, err := svc.Login(ctx, "bob@example.com", "12345678", phone)
	if err != nil {
		t.Fatal(err)
	}
	admin := auth.RoleAdmin
	if _, err := svc.UpdateUser(ctx, actor, bob.ID, auth.UserChanges{Role: &admin}); err != nil {
		t.Fatal(err)
	}
	if p, err := svc.Authenticate(ctx, s.AccessToken); err != nil || p.Role != auth.RoleAdmin {
		t.Errorf("after promotion: %+v, %v; want role admin without signing in again", p, err)
	}
}

func TestCreateUserValidates(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	mustSetup(t, svc)
	good := auth.NewUser{Email: "bob@example.com", Name: "Bob", Password: "12345678", Role: auth.RoleUser, Locale: "en"}
	cases := map[string]struct {
		mutate func(*auth.NewUser)
		code   string
	}{
		"email without at":   {func(u *auth.NewUser) { u.Email = "bob.example.com" }, "invalid_email"},
		"email with a space": {func(u *auth.NewUser) { u.Email = "bob smith@example.com" }, "invalid_email"},
		"blank name":         {func(u *auth.NewUser) { u.Name = "   " }, "invalid_name"},
		"short password":     {func(u *auth.NewUser) { u.Password = "1234567" }, "invalid_password"},
		"long password":      {func(u *auth.NewUser) { u.Password = strings.Repeat("x", 1025) }, "invalid_password"},
		"unknown role":       {func(u *auth.NewUser) { u.Role = "root" }, "invalid_role"},
		"bad locale":         {func(u *auth.NewUser) { u.Locale = "not a language" }, "invalid_locale"},
		"email taken":        {func(u *auth.NewUser) { u.Email = "ANA@example.com" }, "email_taken"},
	}
	for name, tc := range cases {
		in := good
		tc.mutate(&in)
		if _, err := svc.CreateUser(ctx, in); codeOf(err) != tc.code {
			t.Errorf("%s: err = %v, want code %s", name, err, tc.code)
		}
	}
	u, err := svc.CreateUser(ctx, good)
	if err != nil || u.Email != "bob@example.com" || u.Role != auth.RoleUser || u.Disabled || u.ID.Version() != 7 {
		t.Errorf("CreateUser = %+v, %v", u, err)
	}
	in := good
	in.Email, in.Locale = "carla@example.com", ""
	if u, err := svc.CreateUser(ctx, in); err != nil || u.Locale != "en" {
		t.Errorf("empty locale: %+v, %v; want en", u, err)
	}
	in.Email, in.Password = "dora@example.com", "senha com acentuação ✓" // 8+ characters, multibyte
	if _, err := svc.CreateUser(ctx, in); err != nil {
		t.Errorf("multibyte password: %v", err)
	}
}

func TestLastAdminCannotBeDemotedOrDisabled(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	admin := mustSetup(t, svc)
	actor := principalOf(admin)
	user, yes := auth.RoleUser, true
	if _, err := svc.UpdateUser(ctx, actor, admin.User.ID, auth.UserChanges{Role: &user}); codeOf(err) != "last_admin" {
		t.Errorf("demote the only admin: %v", err)
	}
	if _, err := svc.UpdateUser(ctx, actor, admin.User.ID, auth.UserChanges{Disabled: &yes}); codeOf(err) != "last_admin" {
		t.Errorf("disable the only admin: %v", err)
	}
	if _, err := svc.CreateUser(ctx, auth.NewUser{Email: "bia@example.com", Name: "Bia", Password: "12345678", Role: auth.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	if u, err := svc.UpdateUser(ctx, actor, admin.User.ID, auth.UserChanges{Role: &user}); err != nil || u.Role != auth.RoleUser {
		t.Errorf("with a second admin: %+v, %v", u, err)
	}
	name := "x"
	if _, err := svc.UpdateUser(ctx, actor, uuid.New(), auth.UserChanges{Name: &name}); codeOf(err) != "user_not_found" {
		t.Errorf("unknown user: %v", err)
	}
}

func TestDisablingOrResettingAUserEndsTheirSessions(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	actor := principalOf(mustSetup(t, svc))
	bob, _ := svc.CreateUser(ctx, auth.NewUser{Email: "bob@example.com", Name: "Bob", Password: "12345678", Role: auth.RoleUser})
	s1, _ := svc.Login(ctx, "bob@example.com", "12345678", phone)

	yes, no := true, false
	if u, err := svc.UpdateUser(ctx, actor, bob.ID, auth.UserChanges{Disabled: &yes}); err != nil || !u.Disabled {
		t.Fatalf("disable: %+v, %v", u, err)
	}
	if _, err := svc.Authenticate(ctx, s1.AccessToken); codeOf(err) != "session_ended" {
		t.Errorf("disabled user's token: %v", err)
	}
	if _, err := svc.Login(ctx, "bob@example.com", "12345678", phone); codeOf(err) != "account_disabled" {
		t.Errorf("disabled user's login: %v", err)
	}
	if _, err := svc.UpdateUser(ctx, actor, bob.ID, auth.UserChanges{Disabled: &no}); err != nil {
		t.Fatal(err)
	}
	s2, err := svc.Login(ctx, "bob@example.com", "12345678", phone)
	if err != nil {
		t.Fatalf("enabled again: %v", err)
	}
	pw := "a brand new password"
	if _, err := svc.UpdateUser(ctx, actor, bob.ID, auth.UserChanges{Password: &pw}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, s2.AccessToken); codeOf(err) != "session_ended" {
		t.Errorf("after an admin reset the password: %v", err)
	}
	if _, err := svc.Login(ctx, "bob@example.com", pw, phone); err != nil {
		t.Errorf("login with the new password: %v", err)
	}
}

func TestUpdateMe(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	admin := mustSetup(t, svc)
	other, _ := svc.Login(ctx, "ana@example.com", anaPassword, phone)
	p := principalOf(admin)

	name := "Ana Maria"
	if u, err := svc.UpdateMe(ctx, p, auth.MeChanges{Name: &name}); err != nil || u.Name != "Ana Maria" {
		t.Errorf("rename: %+v, %v", u, err)
	}
	newPw, wrong, cur := "a much better passphrase", "nope", anaPassword
	if _, err := svc.UpdateMe(ctx, p, auth.MeChanges{NewPassword: &newPw}); codeOf(err) != "current_password_required" {
		t.Errorf("without the current password: %v", err)
	}
	if _, err := svc.UpdateMe(ctx, p, auth.MeChanges{CurrentPassword: &wrong, NewPassword: &newPw}); codeOf(err) != "wrong_password" || kindOf(err) != apperr.Invalid {
		t.Errorf("wrong current password: %v, want invalid wrong_password (a 401 would sign the app out)", err)
	}
	if _, err := svc.UpdateMe(ctx, p, auth.MeChanges{CurrentPassword: &cur, NewPassword: &newPw}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, admin.AccessToken); err != nil {
		t.Errorf("the session that changed the password must stay: %v", err)
	}
	if _, err := svc.Authenticate(ctx, other.AccessToken); codeOf(err) != "session_ended" {
		t.Errorf("the other sessions must end: %v", err)
	}
	if _, err := svc.Login(ctx, "ana@example.com", anaPassword, phone); codeOf(err) != "invalid_credentials" {
		t.Errorf("old password: %v", err)
	}
	if _, err := svc.Login(ctx, "ana@example.com", newPw, phone); err != nil {
		t.Errorf("new password: %v", err)
	}
}

func TestSessionsListAndRevoke(t *testing.T) {
	ctx := context.Background()
	svc, _, clk := newService(t)
	a := mustSetup(t, svc)
	clk.now = t0.Add(time.Minute)
	b, _ := svc.Login(ctx, "ana@example.com", anaPassword, auth.Device{Name: "MacBook", Platform: "macos"})
	p := principalOf(a)

	list, err := svc.Sessions(ctx, p)
	if err != nil || len(list) != 2 || list[0].ID != b.Session.ID || list[1].ID != a.Session.ID {
		t.Fatalf("Sessions = %+v, %v; want the MacBook first", list, err)
	}
	if err := svc.RevokeSession(ctx, p, b.Session.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, b.AccessToken); codeOf(err) != "session_ended" {
		t.Errorf("revoked session: %v", err)
	}
	if err := svc.RevokeSession(ctx, p, b.Session.ID); codeOf(err) != "session_not_found" {
		t.Errorf("revoking twice: %v", err)
	}
	bob, _ := svc.CreateUser(ctx, auth.NewUser{Email: "bob@example.com", Name: "Bob", Password: "12345678", Role: auth.RoleUser})
	bs, _ := svc.Login(ctx, "bob@example.com", "12345678", phone)
	if err := svc.RevokeSession(ctx, p, bs.Session.ID); codeOf(err) != "session_not_found" || kindOf(err) != apperr.NotFound {
		t.Errorf("another user's session: %v", err)
	}
	if list, _ := svc.Sessions(ctx, auth.Principal{UserID: bob.ID}); len(list) != 1 {
		t.Errorf("bob's sessions = %+v", list)
	}
}

func TestOnUserCreatedRunsInTheSameTransaction(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newService(t)
	var seen []string
	svc.OnUserCreated(func(ctx context.Context, tx pgx.Tx, u auth.User) error {
		seen = append(seen, u.Email)
		if u.Email == "fail@example.com" {
			return errors.New("hook failed")
		}
		return nil
	})
	mustSetup(t, svc)
	if _, err := svc.CreateUser(ctx, auth.NewUser{Email: "fail@example.com", Name: "F", Password: "12345678", Role: auth.RoleUser}); err == nil {
		t.Fatal("a failing hook must fail CreateUser")
	}
	if _, err := st.Queries().GetUserByEmail(ctx, "fail@example.com"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("the user must not exist after the hook failed: %v", err)
	}
	if strings.Join(seen, ",") != "ana@example.com,fail@example.com" {
		t.Errorf("hook saw %v", seen)
	}
}

func TestListUsersPages(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	mustSetup(t, svc)
	for _, e := range []string{"b@example.com", "c@example.com"} {
		if _, err := svc.CreateUser(ctx, auth.NewUser{Email: e, Name: e, Password: "12345678", Role: auth.RoleUser}); err != nil {
			t.Fatal(err)
		}
	}
	var emails []string
	cursor := ""
	for range 3 {
		page, next, err := svc.ListUsers(ctx, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range page {
			emails = append(emails, u.Email)
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if strings.Join(emails, " ") != "ana@example.com b@example.com c@example.com" {
		t.Errorf("users = %v, want the oldest first", emails)
	}
	if _, _, err := svc.ListUsers(ctx, "%%%", 2); codeOf(err) != "invalid_cursor" {
		t.Errorf("bad cursor: %v", err)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/store/ ./internal/auth/`
Expected: FAIL de compilação (`InTx`, `auth.NewService` e os tipos acima não existem).

- [ ] **Step 3: Esquema, consultas e configuração do sqlc**

`server/internal/store/migrations/00010_accounts.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE users (
    id            uuid PRIMARY KEY,
    email         text NOT NULL,
    name          text NOT NULL,
    password_hash text NOT NULL,
    role          text NOT NULL CHECK (role IN ('admin', 'user')),
    locale        text NOT NULL,
    disabled_at   timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now()
);
-- Emails are stored trimmed and lowercased by the auth package.
CREATE UNIQUE INDEX users_email_key ON users (email);

CREATE TABLE sessions (
    id                 uuid PRIMARY KEY,
    user_id            uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    device_name        text NOT NULL,
    platform           text NOT NULL CHECK (platform IN ('android', 'ios', 'macos', 'windows', 'linux', 'cli', 'other')),
    -- The refresh token is derived from (id, refresh_generation); it is never stored.
    refresh_generation integer NOT NULL DEFAULT 1,
    rotated_at         timestamptz NOT NULL DEFAULT now(),
    expires_at         timestamptz NOT NULL,
    revoked_at         timestamptz,
    revoked_reason     text,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);

-- +goose Down
DROP TABLE sessions;
DROP TABLE users;
```

`server/internal/store/queries/accounts.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: LockAccounts :exec
-- Serialises first-admin creation and every change that could leave the server without an
-- active admin. Released when the transaction ends.
SELECT pg_advisory_xact_lock(7310001);

-- name: CountUsers :one
SELECT count(*) FROM users;

-- name: CountActiveAdmins :one
SELECT count(*) FROM users WHERE role = 'admin' AND disabled_at IS NULL;

-- name: CreateUser :one
INSERT INTO users (id, email, name, password_hash, role, locale)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserForUpdate :one
SELECT * FROM users WHERE id = $1 FOR UPDATE;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = $1;

-- name: ListUsers :many
SELECT * FROM users
WHERE id > sqlc.arg(after_id)
ORDER BY id
LIMIT sqlc.arg(page_limit);

-- name: UpdateUser :one
UPDATE users SET
    name          = COALESCE(sqlc.narg(name), name),
    role          = COALESCE(sqlc.narg(role), role),
    locale        = COALESCE(sqlc.narg(locale), locale),
    password_hash = COALESCE(sqlc.narg(password_hash), password_hash),
    disabled_at   = CASE
                        WHEN sqlc.narg(disabled)::boolean IS NULL THEN disabled_at
                        WHEN sqlc.narg(disabled)::boolean THEN COALESCE(disabled_at, now())
                        ELSE NULL
                    END,
    updated_at    = now()
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: CreateSession :one
INSERT INTO sessions (id, user_id, device_name, platform, rotated_at, expires_at, created_at)
VALUES (sqlc.arg(id), sqlc.arg(user_id), sqlc.arg(device_name), sqlc.arg(platform), sqlc.arg(now), sqlc.arg(expires_at), sqlc.arg(now))
RETURNING *;

-- name: GetSession :one
SELECT * FROM sessions WHERE id = $1;

-- name: GetSessionForUpdate :one
SELECT * FROM sessions WHERE id = $1 FOR UPDATE;

-- name: GetSessionPrincipal :one
-- The live session behind an access token, with the user's current role.
SELECT s.id AS session_id, u.id AS user_id, u.role
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.id = sqlc.arg(id) AND s.revoked_at IS NULL AND s.expires_at > sqlc.arg(now) AND u.disabled_at IS NULL;

-- name: RotateSession :exec
UPDATE sessions
SET refresh_generation = refresh_generation + 1, rotated_at = sqlc.arg(now), expires_at = sqlc.arg(expires_at), updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id);

-- name: RevokeSession :execrows
UPDATE sessions SET revoked_at = now(), revoked_reason = sqlc.arg(reason), updated_at = now()
WHERE id = sqlc.arg(id) AND user_id = sqlc.arg(user_id) AND revoked_at IS NULL;

-- name: RevokeUserSessions :execrows
UPDATE sessions SET revoked_at = now(), revoked_reason = sqlc.arg(reason), updated_at = now()
WHERE user_id = sqlc.arg(user_id) AND revoked_at IS NULL AND id <> sqlc.arg(except_id);

-- name: ListSessions :many
SELECT * FROM sessions
WHERE user_id = sqlc.arg(user_id) AND revoked_at IS NULL AND expires_at > sqlc.arg(now)
ORDER BY rotated_at DESC, id;
```

`server/sqlc.yaml` passa a ser (as duas sobrescritas `nullable` fazem coluna anulável virar ponteiro, em vez de `pgtype.UUID` e `pgtype.Timestamptz`):

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
version: "2"
sql:
  - engine: "postgresql"
    schema: "internal/store/migrations"
    queries: "internal/store/queries"
    gen:
      go:
        package: "db"
        out: "internal/store/db"
        sql_package: "pgx/v5"
        emit_pointers_for_null_types: true
        overrides:
          - db_type: "uuid"
            go_type: "github.com/google/uuid.UUID"
          - db_type: "uuid"
            nullable: true
            go_type: { import: "github.com/google/uuid", type: "UUID", pointer: true }
          - db_type: "timestamptz"
            go_type: "time.Time"
          - db_type: "timestamptz"
            nullable: true
            go_type: { import: "time", type: "Time", pointer: true }
```

Run: `make server-generate`
Expected: `server/internal/store/db/accounts.sql.go` existe, com `CreateUser`, `GetSessionPrincipal`, `RotateSession`, `RevokeUserSessions` e as demais; `go build ./...` passa.

- [ ] **Step 4: Implement `tx.go`, `Pool` and `auth.Service`**

```bash
cd server && go get golang.org/x/text@v0.44.0
```

Conforme as interfaces. O que as assinaturas não fixam:

- `InTx`: `pool.Begin`; `defer` que faz rollback se não houve commit (e repropaga um pânico); `fn(tx, db.New(tx))`; commit.
- Validação: e-mail com `strings.ToLower(strings.TrimSpace(...))`, exatamente um `@`, partes não vazias, sem espaço, até 254 bytes; nome com `TrimSpace`, de 1 a 200 caracteres; senha de 8 a 1024 caracteres (`utf8.RuneCountInString`); idioma vazio vira `en`, senão `language.Parse` de `golang.org/x/text/language` e `tag.String()`; dispositivo com `TrimSpace`, de 1 a 100 caracteres.
- `CreateFirstAdmin` e `CreateUser` rodam em `InTx` e chamam os ganchos de `OnUserCreated` depois do `INSERT`, na mesma transação. `CreateFirstAdmin` começa por `LockAccounts` e confere `CountUsers() == 0`. E-mail repetido (SQLSTATE 23505 em `users_email_key`) vira `email_taken`.
- `Login`: e-mail desconhecido roda `VerifyPassword` contra um hash fixo calculado uma vez no pacote, para que a resposta leve o mesmo tempo; senha errada ou e-mail desconhecido dão `invalid_credentials`; usuário desativado com senha certa dá `account_disabled`. A sessão nasce com geração 1, `rotated_at = Now()` e `expires_at = Now() + refreshTTL`.
- `Refresh`, numa transação com `GetSessionForUpdate`:
  - token ilegível (`ParseRefresh` falha) → `invalid_refresh_token`; sessão inexistente, revogada, vencida (`expires_at <= Now()`) ou de usuário desativado → `session_ended`;
  - geração igual à da sessão → `RotateSession` (geração + 1, `rotated_at` e `expires_at` a partir de `Now()`), e devolve o token da geração nova;
  - geração igual à anterior e `Now() - rotated_at <= RefreshGrace` → não gira; devolve o token da geração atual e um token de acesso novo;
  - qualquer outra geração → `RevokeSession` com motivo `refresh_reused`, commit, e `refresh_reused`.
- `Authenticate`: `ParseAccess` (falha → `invalid_token`); `GetSessionPrincipal(sid, Now())` sem linha → `session_ended`; o `sub` do token tem de ser o usuário da sessão. Erro de banco volta como está (não é `apperr`): é o que o middleware da Task 5 transforma em 503.
- `UpdateUser` começa por `LockAccounts` quando a mudança tira um admin ativo (papel para `user` ou `disabled = true`) e recusa com `last_admin` se `CountActiveAdmins() == 1`. Desativar ou trocar a senha revoga todas as sessões do usuário (`RevokeUserSessions` com `except_id = uuid.Nil`). `UpdateMe` com senha nova revoga as outras sessões, não a atual.
- Cursor de `ListUsers`: `base64.RawURLEncoding` dos 16 bytes do último id; busca `limit + 1` linhas para saber se há próxima página. `limit` de 1 a 200 (0 vale 50).

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go mod tidy && go test -race -count=1 ./internal/store/ ./internal/auth/`
Expected: `ok` nos dois pacotes.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(auth): add users and device sessions with rotating refresh tokens"
```

---


### Task 5: Autenticação na API — middleware, limite de taxa, rotas de conta e de usuários

**Files:**
- Modify: `api/openapi.yaml`
- Create: `server/internal/httpapi/authn.go`, `clientip.go`, `ratelimit.go`, `auth.go`, `users.go`
- Create: `server/internal/cli/wire.go`
- Modify: `server/internal/httpapi/api.go`, `server/internal/httpapi/server.go`, `server/internal/httpapi/middleware.go`, `server/internal/cli/serve.go`
- Modify (gerado): `server/internal/httpapi/gen/api.gen.go`
- Test: `server/internal/httpapi/testenv_test.go`, `clientip_test.go`, `auth_test.go`, `users_test.go`, `contract_test.go`; `server/internal/cli/serve_test.go`

**Interfaces:**
- Consumes: `auth.Service` e seus tipos (Task 4); `auth.Require`, `auth.RequireAdmin`, `auth.WithPrincipal`, `auth.WithFailure` (Task 3); `secrets.New` e `config.Proxies.Prefixes` (Task 2); `WriteError`, `WithLogger`, `StatusOf`, `API`, `System` (Task 1); `httpapi.Deps`, `NewHandler`, `AccessLog`, `metrics.Registry.Registerer` e os auxiliares de teste `decodeProblem` e `assertMatchesContract` (P01); `run`, `freeAddr`, `startServe` e `testSecretKey` em `cli` (P01 e Task 2).
- Produces:
  ```go
  package httpapi

  // New fields of Deps:
  	Auth           *auth.Service  // nil only in the P01 tests: then every request is anonymous
  	TrustedProxies []netip.Prefix // SFM_TRUSTED_PROXIES; empty: X-Forwarded-For is ignored

  // ClientIP returns the address of the client (contract §3.2): the host of r.RemoteAddr, or,
  // when that address is a trusted proxy, the right-most X-Forwarded-For entry that is not a
  // trusted proxy. It reads what ResolveClientIP stored; outside that middleware it is the host
  // of r.RemoteAddr. The rate limiter and the access log use it.
  func ClientIP(r *http.Request) string

  // ResolveClientIP computes ClientIP once per request with the given trusted proxies and
  // stores it in the request context. NewHandler installs it with Deps.TrustedProxies.
  func ResolveClientIP(trusted []netip.Prefix) func(http.Handler) http.Handler

  // Authenticate reads "Authorization: Bearer <token>" and puts the principal in the context.
  // It never rejects: without a usable token the request stays anonymous, and when the check
  // itself fails (database down) it records auth.WithFailure, so auth.Require answers 503, not 401.
  func Authenticate(svc *auth.Service) func(http.Handler) http.Handler

  // Auth serves /v1/setup, /v1/auth/*, /v1/me and /v1/me/sessions.
  type Auth struct{ Svc *auth.Service }

  // Admin serves /v1/admin/users.
  type Admin struct{ Svc *auth.Service }

  type API struct {
  	System
  	Auth
  	Admin
  }
  ```
  ```go
  package cli

  // app is the composition root: everything serve builds from the configuration. P02 part B
  // builds the worker from the same function.
  type app struct {
  	cfg     config.Config
  	store   *store.Store
  	keyring *secrets.Keyring
  	tokens  *auth.Tokens
  	auth    *auth.Service
  }

  func newApp(cfg config.Config, st *store.Store, log *slog.Logger) (*app, error)

  // deps returns what serve passes to httpapi.NewHandler.
  func (a *app) deps(log *slog.Logger, instanceID uuid.UUID, reg *metrics.Registry) httpapi.Deps
  ```
  Comportamento:
  - Cadeia, de fora para dentro: o logger da Task 1 → `RequestID` → `ResolveClientIP` → `Authenticate` → `AccessLog` → métricas → `Recover` → fallback 404/405. Os três primeiros depois do logger trocam a requisição (contexto novo), por isso ficam fora do middleware de métricas, que precisa da mesma requisição que chega ao mux (P01, Task 8).
  - `AccessLog` (P01) ganha o atributo `client_ip` = `ClientIP(r)`, ao lado do `remote_addr` que já tinha.
  - Limite de taxa nas operações `CreateFirstAdmin`, `Login` e `RefreshSession`, por `ClientIP(r)`: três tentativas falhas de uma vez, depois uma a cada 6 s (`rate.NewLimiter(rate.Every(6*time.Second), 3)`); uma tentativa que dá certo devolve a sua ficha (`Reservation.CancelAt`). Recusa: 429, problema `rate_limited` e `Retry-After` em segundos inteiros, arredondado para cima. Entradas paradas há mais de uma hora são esquecidas. Sem proxy confiável configurado, `X-Forwarded-For` não muda a chave: forjar o cabeçalho não escapa do limite.
  - `GET /v1/setup` é público e responde `{"needed": true}` enquanto não existe usuário (`auth.Service.SetupNeeded`), `false` depois.
  - Métrica `sfm_auth_attempts_total{op,result}`: `op` é `setup`, `login` ou `refresh`; `result` é `ok`, `rejected` (erro `apperr` 4xx), `limited` ou `error` (5xx).
  - `AuthSession.expires_in` são os segundos até `AccessExpiresAt`, arredondados; `token_type` é `Bearer`; `session.current` é `true`.
  - `POST /v1/admin/users` sem `locale` usa o idioma do admin que cria.
  - Parâmetro `limit` fora de 1 a 200 → 422 `invalid_limit`; ausente vale 50. O auxiliar `pageLimit(limit *int) (int, error)` de `httpapi` serve a todas as listagens deste plano.

- [ ] **Step 1: Write the failing tests**

`server/internal/httpapi/testenv_test.go` (cresce nas Tasks 12, 13, 15 e 16):

```go
package httpapi_test

// testEnv is the whole API over a fresh database, wired the way serve wires it.
type testEnv struct {
	t    *testing.T
	h    http.Handler
	st   *store.Store
	auth *auth.Service
}

// newTestEnv builds the environment; opts may adjust the dependencies before the handler is built.
func newTestEnv(t *testing.T, opts ...func(*httpapi.Deps)) *testEnv {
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
	kr, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	e := &testEnv{t: t, st: st}
	e.auth = auth.NewService(st, auth.NewTokens(kr, 15*time.Minute), 1440*time.Hour)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := httpapi.Deps{
		Logger:     log,
		Ready:      st,
		InstanceID: uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000001"),
		Auth:       e.auth,
	}
	for _, o := range opts {
		o(&d)
	}
	e.h = httpapi.NewHandler(d)
	return e
}

// request builds a request with an optional bearer token and an optional JSON body.
func request(method, target, token string, body any) *http.Request {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			panic(err)
		}
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, target, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func (e *testEnv) call(method, target, token string, body any) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, request(method, target, token, body))
	return rec
}

// checked serves the request and validates the response against the contract.
func (e *testEnv) checked(method, target, token string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	req := request(method, target, token, body)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	assertMatchesContract(e.t, req, rec)
	return rec
}

// decode fails the test unless the status is want, and decodes the JSON body.
func decode[T any](t *testing.T, rec *httptest.ResponseRecorder, want int) T {
	t.Helper()
	var v T
	if rec.Code != want {
		t.Fatalf("status = %d, want %d: %s", rec.Code, want, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode: %v: %s", err, rec.Body.String())
	}
	return v
}

// problemCode fails the test unless rec is a problem with the given status, and returns its code.
func problemCode(t *testing.T, rec *httptest.ResponseRecorder, status int) string {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, want %d: %s", rec.Code, status, rec.Body.String())
	}
	code, _ := decodeProblem(t, rec)["code"].(string)
	return code
}

const adminPassword = "correct horse battery staple"

// setup creates the first admin through POST /v1/setup.
func (e *testEnv) setup() gen.AuthSession {
	e.t.Helper()
	return decode[gen.AuthSession](e.t, e.call("POST", "/v1/setup", "", map[string]any{
		"email": "admin@example.com", "name": "Admin", "password": adminPassword,
		"locale": "pt-BR", "device_name": "test", "platform": "linux",
	}), http.StatusCreated)
}

func (e *testEnv) login(email, password string) gen.AuthSession {
	e.t.Helper()
	return decode[gen.AuthSession](e.t, e.call("POST", "/v1/auth/login", "", map[string]any{
		"email": email, "password": password, "device_name": "test", "platform": "linux",
	}), http.StatusOK)
}

// addUser has the admin create a plain user, and signs that user in.
func (e *testEnv) addUser(adminToken, email string) gen.AuthSession {
	e.t.Helper()
	decode[gen.User](e.t, e.call("POST", "/v1/admin/users", adminToken, map[string]any{
		"email": email, "name": email, "password": "12345678", "role": "user",
	}), http.StatusCreated)
	return e.login(email, "12345678")
}
```

`server/internal/httpapi/clientip_test.go`:

```go
package httpapi_test

// clientIPOf sends one request from remote, with the given X-Forwarded-For lines, through
// ResolveClientIP and returns what ClientIP saw.
func clientIPOf(trusted []netip.Prefix, remote string, forwardedFor ...string) string {
	var got string
	h := httpapi.ResolveClientIP(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = httpapi.ClientIP(r)
	}))
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = remote
	for _, v := range forwardedFor {
		req.Header.Add("X-Forwarded-For", v)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestClientIP(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	cases := []struct {
		name    string
		trusted []netip.Prefix
		remote  string
		xff     []string
		want    string
	}{
		{"no trusted proxies: the header is ignored", nil, "10.0.0.2:5000", []string{"198.51.100.1"}, "10.0.0.2"},
		{"untrusted peer: the header is ignored", proxies, "203.0.113.9:5000", []string{"198.51.100.1"}, "203.0.113.9"},
		{"trusted peer", proxies, "10.0.0.2:5000", []string{"198.51.100.1"}, "198.51.100.1"},
		{"trusted hops are skipped", proxies, "10.0.0.2:5000", []string{"198.51.100.1, 10.0.0.3"}, "198.51.100.1"},
		{"a forged left part does not count", proxies, "10.0.0.2:5000", []string{"6.6.6.6, 198.51.100.1"}, "198.51.100.1"},
		{"several header lines", proxies, "10.0.0.2:5000", []string{"198.51.100.1", "10.0.0.3"}, "198.51.100.1"},
		{"trusted peer without the header", proxies, "10.0.0.2:5000", nil, "10.0.0.2"},
		{"garbage in the header", proxies, "10.0.0.2:5000", []string{"unknown"}, "10.0.0.2"},
		{"every hop trusted", proxies, "10.0.0.2:5000", []string{"10.0.0.5, 10.0.0.3"}, "10.0.0.5"},
		{"IPv6 peer", proxies, "[::1]:5000", []string{"2001:db8::1"}, "2001:db8::1"},
	}
	for _, tc := range cases {
		if got := clientIPOf(tc.trusted, tc.remote, tc.xff...); got != tc.want {
			t.Errorf("%s: ClientIP = %q, want %q", tc.name, got, tc.want)
		}
	}
	// Outside ResolveClientIP, ClientIP is the host of RemoteAddr.
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Forwarded-For", "198.51.100.1")
	if got := httpapi.ClientIP(req); got != "192.0.2.1" {
		t.Errorf("ClientIP without the middleware = %q, want 192.0.2.1", got)
	}
}
```

`server/internal/httpapi/auth_test.go`:

```go
package httpapi_test

func TestSetupFlow(t *testing.T) {
	e := newTestEnv(t)
	if st := decode[gen.SetupStatus](t, e.call("GET", "/v1/setup", "", nil), 200); !st.Needed {
		t.Fatal("a fresh server must require setup")
	}
	s := e.setup()
	if s.TokenType != gen.Bearer || s.User.Role != gen.UserRoleAdmin || s.User.Email != "admin@example.com" ||
		s.User.Locale != "pt-BR" || !s.Session.Current || s.Session.Platform != gen.PlatformLinux ||
		s.ExpiresIn < 890 || s.ExpiresIn > 900 || !strings.HasPrefix(s.RefreshToken, "sfr_") {
		t.Errorf("session = %+v", s)
	}
	if st := decode[gen.SetupStatus](t, e.call("GET", "/v1/setup", "", nil), 200); st.Needed {
		t.Error("setup must not be required any more")
	}
	again := e.call("POST", "/v1/setup", "", map[string]any{
		"email": "x@example.com", "name": "X", "password": "12345678", "device_name": "t", "platform": "linux",
	})
	if code := problemCode(t, again, 409); code != "setup_done" {
		t.Errorf("second setup: code = %q", code)
	}
}

func TestLoginMeRefreshLogout(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	s := e.login(" ADMIN@example.com", adminPassword)
	if me := decode[gen.User](t, e.call("GET", "/v1/me", s.AccessToken, nil), 200); me.Email != "admin@example.com" {
		t.Errorf("me = %+v", me)
	}
	r := decode[gen.AuthSession](t, e.call("POST", "/v1/auth/refresh", "", map[string]any{"refresh_token": s.RefreshToken}), 200)
	if r.RefreshToken == s.RefreshToken || r.Session.Id != s.Session.Id || r.AccessToken == "" {
		t.Errorf("refresh = %+v", r)
	}
	if rec := e.call("POST", "/v1/auth/logout", r.AccessToken, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", rec.Code)
	}
	rec := e.call("GET", "/v1/me", r.AccessToken, nil)
	if code := problemCode(t, rec, 401); code != "unauthenticated" || rec.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Errorf("after logout: code %q, WWW-Authenticate %q", code, rec.Header().Get("WWW-Authenticate"))
	}
	bad := e.call("POST", "/v1/auth/login", "", map[string]any{"email": "admin@example.com", "password": "nope", "device_name": "t", "platform": "linux"})
	if code := problemCode(t, bad, 401); code != "invalid_credentials" {
		t.Errorf("wrong password: code %q", code)
	}
}

func TestProtectedRoutesNeedABearerToken(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	routes := []struct {
		method, path string
		body         any
	}{
		{"GET", "/v1/me", nil}, {"PATCH", "/v1/me", map[string]any{"name": "x"}}, {"GET", "/v1/me/sessions", nil},
		{"POST", "/v1/auth/logout", nil}, {"GET", "/v1/admin/users", nil},
	}
	for _, r := range routes {
		for _, token := range []string{"", "not-a-token"} {
			if code := problemCode(t, e.call(r.method, r.path, token, r.body), 401); code != "unauthenticated" {
				t.Errorf("%s %s with token %q: code %q", r.method, r.path, token, code)
			}
		}
	}
}

func TestDatabaseDownIs503NotLogout(t *testing.T) {
	var logs bytes.Buffer
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Logger = slog.New(slog.NewJSONHandler(&logs, nil)) })
	s := e.setup()
	e.st.Close() // the database goes away while the user holds a valid token
	rec := e.call("GET", "/v1/me", s.AccessToken, nil)
	if code := problemCode(t, rec, 503); code != "unavailable" {
		t.Errorf("code = %q, want unavailable: a 401 would make the app throw the session away", code)
	}
	if rec.Header().Get("WWW-Authenticate") != "" {
		t.Error("a 503 must not ask for credentials")
	}
	if !strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("the cause of the 503 must reach Deps.Logger at Error level:\n%s", logs.String())
	}
}

func TestFailedLoginsAreRateLimited(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	bad := map[string]any{"email": "admin@example.com", "password": "wrong", "device_name": "t", "platform": "linux"}
	for i := range 3 {
		if rec := e.call("POST", "/v1/auth/login", "", bad); rec.Code != 401 {
			t.Fatalf("attempt %d = %d, want 401", i+1, rec.Code)
		}
	}
	rec := e.call("POST", "/v1/auth/login", "", bad)
	if code := problemCode(t, rec, 429); code != "rate_limited" || rec.Header().Get("Retry-After") != "6" {
		t.Errorf("fourth attempt: code %q, Retry-After %q; want rate_limited and 6", code, rec.Header().Get("Retry-After"))
	}
	good := request("POST", "/v1/auth/login", "", map[string]any{"email": "admin@example.com", "password": adminPassword, "device_name": "t", "platform": "linux"})
	good.RemoteAddr = "198.51.100.7:4000"
	other := httptest.NewRecorder()
	e.h.ServeHTTP(other, good)
	if other.Code != 200 {
		t.Errorf("another address must not be limited: %d", other.Code)
	}
}

func TestRateLimitTrustsForwardedForOnlyBehindAProxy(t *testing.T) {
	bad := map[string]any{"email": "admin@example.com", "password": "wrong", "device_name": "t", "platform": "linux"}
	attempt := func(e *testEnv, forwardedFor string) int {
		req := request("POST", "/v1/auth/login", "", bad) // httptest requests come from 192.0.2.1
		req.Header.Set("X-Forwarded-For", forwardedFor)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec.Code
	}

	direct := newTestEnv(t)
	direct.setup()
	for _, ip := range []string{"198.51.100.1", "198.51.100.2", "198.51.100.3"} {
		attempt(direct, ip)
	}
	if code := attempt(direct, "198.51.100.4"); code != 429 {
		t.Errorf("without a trusted proxy, a forged X-Forwarded-For escaped the limit: %d", code)
	}

	proxied := newTestEnv(t, func(d *httpapi.Deps) { d.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")} })
	proxied.setup()
	for range 3 {
		attempt(proxied, "198.51.100.1")
	}
	if code := attempt(proxied, "198.51.100.1"); code != 429 {
		t.Errorf("behind the proxy, the fourth failure of one client = %d, want 429", code)
	}
	if code := attempt(proxied, "198.51.100.2"); code != 401 {
		t.Errorf("behind the proxy, another client = %d, want 401", code)
	}
}

func TestAccessLogRecordsTheClientIP(t *testing.T) {
	var logs bytes.Buffer
	e := newTestEnv(t, func(d *httpapi.Deps) {
		d.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
		d.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	})
	req := request("GET", "/v1/server-info", "", nil)
	req.Header.Set("X-Forwarded-For", "198.51.100.1")
	e.h.ServeHTTP(httptest.NewRecorder(), req)
	if !strings.Contains(logs.String(), `"client_ip":"198.51.100.1"`) {
		t.Errorf("the access log must carry ClientIP:\n%s", logs.String())
	}
}

func TestSuccessfulLoginsDoNotSpendTheBudget(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	for range 6 {
		e.login("admin@example.com", adminPassword)
	}
}

func TestAuthAttemptsAreCounted(t *testing.T) {
	reg := metrics.New()
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Metrics = reg })
	e.setup()
	e.login("admin@example.com", adminPassword)
	bad := map[string]any{"email": "admin@example.com", "password": "wrong", "device_name": "t", "platform": "linux"}
	for range 4 {
		e.call("POST", "/v1/auth/login", "", bad)
	}
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	for _, want := range []string{
		`sfm_auth_attempts_total{op="setup",result="ok"} 1`,
		`sfm_auth_attempts_total{op="login",result="ok"} 1`,
		`sfm_auth_attempts_total{op="login",result="rejected"} 3`,
		`sfm_auth_attempts_total{op="login",result="limited"} 1`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("missing %s in:\n%s", want, rec.Body.String())
		}
	}
}

func TestSessionsRoutes(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	b := e.login("admin@example.com", adminPassword)
	page := decode[gen.SessionPage](t, e.call("GET", "/v1/me/sessions", a.AccessToken, nil), 200)
	if len(page.Items) != 2 || page.NextCursor != nil {
		t.Fatalf("sessions = %+v", page)
	}
	for _, s := range page.Items {
		if s.Current != (s.Id == a.Session.Id) {
			t.Errorf("session %v: current = %v", s.Id, s.Current)
		}
	}
	if rec := e.call("DELETE", "/v1/me/sessions/"+b.Session.Id.String(), a.AccessToken, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d", rec.Code)
	}
	if rec := e.call("GET", "/v1/me", b.AccessToken, nil); rec.Code != 401 {
		t.Errorf("revoked session still works: %d", rec.Code)
	}
	if code := problemCode(t, e.call("DELETE", "/v1/me/sessions/"+b.Session.Id.String(), a.AccessToken, nil), 404); code != "session_not_found" {
		t.Errorf("revoke twice: code %q", code)
	}
}

func TestUpdateMeRoute(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	u := decode[gen.User](t, e.call("PATCH", "/v1/me", a.AccessToken, map[string]any{"name": "Root", "locale": "en-us"}), 200)
	if u.Name != "Root" || u.Locale != "en-US" {
		t.Errorf("user = %+v", u)
	}
	rec := e.call("PATCH", "/v1/me", a.AccessToken, map[string]any{"current_password": "nope", "new_password": "another long password"})
	if code := problemCode(t, rec, 422); code != "wrong_password" {
		t.Errorf("wrong current password: code %q", code)
	}
}
```

`server/internal/httpapi/users_test.go`:

```go
package httpapi_test

func TestAdminManagesUsers(t *testing.T) {
	e := newTestEnv(t)
	admin := e.setup()
	created := decode[gen.User](t, e.call("POST", "/v1/admin/users", admin.AccessToken, map[string]any{
		"email": "Bob@Example.com", "name": "Bob", "password": "12345678", "role": "user",
	}), 201)
	if created.Email != "bob@example.com" || created.Role != gen.UserRoleUser || created.Locale != "pt-BR" || created.Disabled {
		t.Errorf("created = %+v; the locale defaults to the admin's", created)
	}
	bob := e.login("bob@example.com", "12345678")
	if code := problemCode(t, e.call("GET", "/v1/admin/users", bob.AccessToken, nil), 403); code != "forbidden" {
		t.Errorf("a plain user lists users: code %q", code)
	}

	page := decode[gen.UserPage](t, e.call("GET", "/v1/admin/users?limit=1", admin.AccessToken, nil), 200)
	if len(page.Items) != 1 || page.Items[0].Email != "admin@example.com" || page.NextCursor == nil {
		t.Fatalf("first page = %+v", page)
	}
	page = decode[gen.UserPage](t, e.call("GET", "/v1/admin/users?limit=1&cursor="+url.QueryEscape(*page.NextCursor), admin.AccessToken, nil), 200)
	if len(page.Items) != 1 || page.Items[0].Email != "bob@example.com" || page.NextCursor != nil {
		t.Errorf("second page = %+v", page)
	}
	if code := problemCode(t, e.call("GET", "/v1/admin/users?limit=500", admin.AccessToken, nil), 422); code != "invalid_limit" {
		t.Errorf("limit 500: code %q", code)
	}

	upd := decode[gen.User](t, e.call("PATCH", "/v1/admin/users/"+created.Id.String(), admin.AccessToken, map[string]any{"disabled": true}), 200)
	if !upd.Disabled {
		t.Errorf("updated = %+v", upd)
	}
	if rec := e.call("GET", "/v1/me", bob.AccessToken, nil); rec.Code != 401 {
		t.Errorf("a disabled user's token still works: %d", rec.Code)
	}
	if code := problemCode(t, e.call("PATCH", "/v1/admin/users/"+admin.User.Id.String(), admin.AccessToken, map[string]any{"role": "user"}), 409); code != "last_admin" {
		t.Errorf("demote the last admin: code %q", code)
	}
	dup := map[string]any{"email": "BOB@example.com", "name": "B", "password": "12345678", "role": "user"}
	if code := problemCode(t, e.call("POST", "/v1/admin/users", admin.AccessToken, dup), 409); code != "email_taken" {
		t.Errorf("duplicate email: code %q", code)
	}
	weak := map[string]any{"email": "c@example.com", "name": "C", "password": "short", "role": "user"}
	if code := problemCode(t, e.call("POST", "/v1/admin/users", admin.AccessToken, weak), 422); code != "invalid_password" {
		t.Errorf("short password: code %q", code)
	}
}
```

Acrescente a `server/internal/httpapi/contract_test.go` (P01), que confere cada resposta contra o contrato com `assertMatchesContract`:

```go
func TestAuthResponsesMatchContract(t *testing.T) {
	e := newTestEnv(t)
	e.checked("GET", "/v1/setup", "", nil)
	setup := map[string]any{"email": "admin@example.com", "name": "Admin", "password": adminPassword, "device_name": "t", "platform": "cli"}
	s := decode[gen.AuthSession](t, e.checked("POST", "/v1/setup", "", setup), 201)
	e.checked("POST", "/v1/setup", "", setup) // 409
	login := map[string]any{"email": "admin@example.com", "password": adminPassword, "device_name": "t", "platform": "ios"}
	l := decode[gen.AuthSession](t, e.checked("POST", "/v1/auth/login", "", login), 200)
	e.checked("POST", "/v1/auth/refresh", "", map[string]any{"refresh_token": l.RefreshToken})
	e.checked("GET", "/v1/me", s.AccessToken, nil)
	e.checked("GET", "/v1/me", "", nil) // 401
	e.checked("PATCH", "/v1/me", s.AccessToken, map[string]any{"name": "Root"})
	e.checked("GET", "/v1/me/sessions", s.AccessToken, nil)
	e.checked("DELETE", "/v1/me/sessions/"+l.Session.Id.String(), s.AccessToken, nil)
	u := decode[gen.User](t, e.checked("POST", "/v1/admin/users", s.AccessToken, map[string]any{"email": "b@example.com", "name": "B", "password": "12345678", "role": "user"}), 201)
	e.checked("GET", "/v1/admin/users", s.AccessToken, nil)
	e.checked("PATCH", "/v1/admin/users/"+u.Id.String(), s.AccessToken, map[string]any{"disabled": true})
	e.checked("POST", "/v1/auth/logout", s.AccessToken, nil)
}
```

Acrescente a `server/internal/cli/serve_test.go`:

```go
// serveEnv is the environment of a serve process on a fresh database.
func serveEnv(t *testing.T) map[string]string {
	return map[string]string{
		"SFM_DATABASE_URL": pgtest.NewDatabase(t), "SFM_HTTP_ADDR": freeAddr(t),
		"SFM_SECRET_KEY": testSecretKey, "SFM_DATA_DIR": t.TempDir(),
	}
}

// postJSON sends body to url with an optional bearer token and decodes the JSON answer.
func postJSON(t *testing.T, url, token, body string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest("POST", url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestServeSetsUpTheFirstAdmin(t *testing.T) {
	env := serveEnv(t)
	stop := startServe(t, env)
	defer stop()
	base := "http://" + env["SFM_HTTP_ADDR"]

	code, s := postJSON(t, base+"/v1/setup", "",
		`{"email":"admin@example.com","name":"Admin","password":"correct horse battery staple","device_name":"cli test","platform":"cli"}`)
	token, _ := s["access_token"].(string)
	if code != 201 || token == "" {
		t.Fatalf("setup = %d %v", code, s)
	}
	req, _ := http.NewRequest("GET", base+"/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("/v1/me with the new token = %d", resp.StatusCode)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/httpapi/ ./internal/cli/`
Expected: FAIL de compilação (`httpapi.Deps` não tem `Auth` nem `TrustedProxies`; `httpapi.ClientIP` e `gen.AuthSession` não existem).

- [ ] **Step 3: Acrescentar as rotas de conta ao contrato e gerar**

Em `api/openapi.yaml`, acrescente ao fim de `paths:` (antes de `components:`):

```yaml
  /v1/setup:
    get:
      tags: [auth]
      operationId: getSetupStatus
      summary: Whether the server still needs its first admin (needed is true while no user exists). No authentication.
      security: []
      responses:
        "200":
          description: Setup status.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/SetupStatus" }
        default:
          $ref: "#/components/responses/Problem"
    post:
      tags: [auth]
      operationId: createFirstAdmin
      summary: Create the first admin and sign in. Works only while the server has no users.
      security: []
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/SetupRequest" }
      responses:
        "201":
          description: Admin created and signed in.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/AuthSession" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/auth/login:
    post:
      tags: [auth]
      operationId: login
      summary: Sign in with email and password. Creates a session for this device.
      security: []
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/LoginRequest" }
      responses:
        "200":
          description: Signed in.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/AuthSession" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/auth/refresh:
    post:
      tags: [auth]
      operationId: refreshSession
      summary: Exchange a refresh token for a new access token. Rotates the refresh token.
      security: []
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/RefreshRequest" }
      responses:
        "200":
          description: New tokens.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/AuthSession" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/auth/logout:
    post:
      tags: [auth]
      operationId: logout
      summary: Revoke the session of the access token in use.
      responses:
        "204":
          description: Signed out.
        default:
          $ref: "#/components/responses/Problem"
  /v1/me:
    get:
      tags: [auth]
      operationId: getMe
      summary: The signed-in user.
      responses:
        "200":
          description: The user.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/User" }
        default:
          $ref: "#/components/responses/Problem"
    patch:
      tags: [auth]
      operationId: updateMe
      summary: Change the signed-in user's name, locale or password.
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/UpdateMeRequest" }
      responses:
        "200":
          description: The updated user.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/User" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/me/sessions:
    get:
      tags: [auth]
      operationId: listSessions
      summary: The signed-in user's live sessions, most recently used first.
      responses:
        "200":
          description: Sessions.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/SessionPage" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/me/sessions/{id}:
    delete:
      tags: [auth]
      operationId: revokeSession
      summary: Revoke one of the signed-in user's sessions.
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "204":
          description: Revoked.
        default:
          $ref: "#/components/responses/Problem"
  /v1/admin/users:
    get:
      tags: [admin]
      operationId: listUsers
      summary: All users, oldest first. Admin only.
      parameters:
        - $ref: "#/components/parameters/Limit"
        - $ref: "#/components/parameters/Cursor"
      responses:
        "200":
          description: Users.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/UserPage" }
        default:
          $ref: "#/components/responses/Problem"
    post:
      tags: [admin]
      operationId: createUser
      summary: Create a user with a personal space. Admin only.
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/CreateUserRequest" }
      responses:
        "201":
          description: The new user.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/User" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/admin/users/{id}:
    patch:
      tags: [admin]
      operationId: updateUser
      summary: Change a user's name, role, locale or password, or disable the account. Admin only.
      parameters:
        - $ref: "#/components/parameters/Id"
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/UpdateUserRequest" }
      responses:
        "200":
          description: The updated user.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/User" }
        default:
          $ref: "#/components/responses/Problem"
```

e ao fim de `components.schemas:`:

```yaml
    UserRole:
      type: string
      enum: [admin, user]
    Platform:
      type: string
      enum: [android, ios, macos, windows, linux, cli, other]
    User:
      type: object
      required: [id, email, name, role, locale, disabled, created_at]
      properties:
        id: { type: string, format: uuid }
        email: { type: string }
        name: { type: string }
        role: { $ref: "#/components/schemas/UserRole" }
        locale: { type: string, description: BCP 47 language tag., example: pt-BR }
        disabled: { type: boolean }
        created_at: { type: string, format: date-time }
    UserPage:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/User" }
        next_cursor: { type: string, nullable: true }
    Session:
      type: object
      required: [id, device_name, platform, created_at, last_used_at, expires_at, current]
      properties:
        id: { type: string, format: uuid }
        device_name: { type: string }
        platform: { $ref: "#/components/schemas/Platform" }
        created_at: { type: string, format: date-time }
        last_used_at: { type: string, format: date-time, description: Last time the refresh token rotated. }
        expires_at: { type: string, format: date-time }
        current: { type: boolean, description: True for the session of the access token in use. }
    SessionPage:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/Session" }
        next_cursor: { type: string, nullable: true }
    AuthSession:
      type: object
      required: [access_token, refresh_token, token_type, expires_in, user, session]
      properties:
        access_token: { type: string }
        refresh_token: { type: string }
        token_type: { type: string, enum: [Bearer] }
        expires_in: { type: integer, format: int32, description: Lifetime of the access token in seconds. }
        user: { $ref: "#/components/schemas/User" }
        session: { $ref: "#/components/schemas/Session" }
    SetupStatus:
      type: object
      required: [needed]
      properties:
        needed:
          type: boolean
          description: True while the server has no user; POST /v1/setup then creates the first admin.
    SetupRequest:
      type: object
      required: [email, name, password, device_name, platform]
      properties:
        email: { type: string }
        name: { type: string }
        password: { type: string, minLength: 8, maxLength: 1024 }
        locale: { type: string, default: en }
        device_name: { type: string }
        platform: { $ref: "#/components/schemas/Platform" }
    LoginRequest:
      type: object
      required: [email, password, device_name, platform]
      properties:
        email: { type: string }
        password: { type: string }
        device_name: { type: string }
        platform: { $ref: "#/components/schemas/Platform" }
    RefreshRequest:
      type: object
      required: [refresh_token]
      properties:
        refresh_token: { type: string }
    UpdateMeRequest:
      type: object
      properties:
        name: { type: string }
        locale: { type: string }
        current_password: { type: string, description: Required together with new_password. }
        new_password: { type: string, minLength: 8, maxLength: 1024 }
    CreateUserRequest:
      type: object
      required: [email, name, password, role]
      properties:
        email: { type: string }
        name: { type: string }
        password: { type: string, minLength: 8, maxLength: 1024 }
        role: { $ref: "#/components/schemas/UserRole" }
        locale: { type: string, description: Defaults to the locale of the admin creating the user. }
    UpdateUserRequest:
      type: object
      properties:
        name: { type: string }
        role: { $ref: "#/components/schemas/UserRole" }
        locale: { type: string }
        disabled: { type: boolean }
        password: { type: string, minLength: 8, maxLength: 1024 }
```

Run: `make server-generate && cd server && go build ./...`
Expected: o gerador roda; o `go build` falha com `API does not implement gen.StrictServerInterface (missing method CreateFirstAdmin)` (o compilador cita o primeiro método que falta, em ordem alfabética). É a composição de `API` funcionando: rota declarada e não implementada não compila.

- [ ] **Step 4: Implement `authn.go`, `clientip.go`, `ratelimit.go`, `auth.go`, `users.go` and `wire.go`**

```bash
cd server && go get golang.org/x/time@v0.16.0
```

Conforme as interfaces. `Authenticate`: sem cabeçalho, ou cabeçalho que não começa por `Bearer `, segue anônimo; `svc.Authenticate` devolvendo `*apperr.Error` segue anônimo; qualquer outro erro vira `auth.WithFailure(ctx, err)`.

`ClientIP`, em `clientip.go`: o endereço da conexão sai de `netip.ParseAddrPort(r.RemoteAddr)` (com `net.SplitHostPort` como recurso), sempre com `.Unmap()`. Se ele não está em nenhum prefixo confiável, é a resposta. Se está, junte todas as linhas de `X-Forwarded-For` (`r.Header.Values`), separe por vírgula e percorra da direita para a esquerda: cada entrada que não é endereço IP encerra a busca; uma entrada fora dos prefixos confiáveis é a resposta; se todas forem confiáveis, vale a mais à esquerda. Sem entrada válida, vale o endereço da conexão. A resposta é `netip.Addr.String()`. `ResolveClientIP` calcula isso uma vez e guarda num valor de contexto que `ClientIP` lê.

O limite de taxa é um `gen.StrictMiddlewareFunc` que olha o `operationID` (`"Login"`, `"RefreshSession"`, `"CreateFirstAdmin"`), reserva uma ficha da chave `ClientIP(r)` antes de chamar o handler, e conta a métrica depois; um erro que ele devolve passa por `WriteError`, e o `Retry-After` vai em `w.Header()` antes disso. Em `NewHandler`, os contadores são criados ali e registrados com `d.Metrics.Registerer().MustRegister(...)` quando `d.Metrics` não é `nil` (contrato §3.1). Em `middleware.go`, `AccessLog` acrescenta `"client_ip", ClientIP(r)` ao registro. Em `wire.go`, `newApp` cria o `secrets.Keyring` a partir de `[]byte(cfg.SecretKey)`, os `auth.Tokens` com `cfg.AccessTokenTTL` e o `auth.Service` com `cfg.RefreshTokenTTL`; `deps` passa `Auth` e `TrustedProxies: cfg.TrustedProxies.Prefixes()`. Em `serve.go`, o `httpapi.Deps{...}` do P01 é trocado por `app.deps(log, instanceID, reg)`, chamado depois de `EnsureInstanceID`.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go mod tidy && go test -race -count=1 ./internal/httpapi/... ./internal/cli/ ./internal/metrics/`
Expected: `ok` nos quatro pacotes; os testes do P01 continuam passando.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(api): add sign-in, token refresh, sessions and user administration"
```

---


### Task 6: Armazenamento de blobs em disco

**Files:**
- Create: `server/internal/blob/blob.go`, `server/internal/blob/fs.go`
- Test: `server/internal/blob/fs_test.go`

**Interfaces:**
- Consumes: nada das tarefas anteriores.
- Produces:
  ```go
  package blob

  type Store interface {
  	// Put stores the content and returns its SHA-256 (lowercase hex). Identical content is stored once.
  	Put(ctx context.Context, r io.Reader) (sha256 string, size int64, err error)
  	Open(ctx context.Context, sha256 string) (io.ReadSeekCloser, error)
  	Stat(ctx context.Context, sha256 string) (size int64, found bool, err error)
  	// LocalPath returns a real file path for tools such as ffmpeg and pdftotext. With the
  	// filesystem driver it is the blob itself; cleanup is then a no-op. Callers must not write to it.
  	LocalPath(ctx context.Context, sha256 string) (path string, cleanup func(), err error)
  	Delete(ctx context.Context, sha256 string) error
  }

  // Adopter is implemented by stores that can take over a local file without copying its bytes.
  type Adopter interface {
  	// Adopt hashes the file at path and makes it the blob with that hash. Nobody may write to the
  	// file afterwards; the caller may remove its own name for it.
  	Adopt(ctx context.Context, path string) (sha256 string, size int64, err error)
  }

  var (
  	// ErrNotFound is returned by Open and LocalPath when the store has no such blob.
  	ErrNotFound = errors.New("blob: not found")
  	// ErrInvalidHash is returned for anything that is not 64 lowercase hexadecimal digits.
  	ErrInvalidHash = errors.New("blob: invalid hash")
  )

  // FS stores each blob as <dir>/<sha[0:2]>/<sha[2:4]>/<sha>, written through <dir>/tmp.
  type FS struct{ /* dir */ }

  // NewFS creates dir and dir/tmp when missing.
  func NewFS(dir string) (*FS, error)

  // FS implements Store and Adopter. Delete of a missing blob is not an error.
  ```
  `Store` é a interface do contrato (§4.4), sem mudança. `Adopter` é um acréscimo: é por ele que um upload de 50 GiB vira blob sem copiar os bytes (Task 15).

- [ ] **Step 1: Write the failing test**

`server/internal/blob/fs_test.go`:

```go
package blob_test

const helloSHA = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9" // "hello world"

func newFS(t *testing.T) (*blob.FS, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "blobs")
	f, err := blob.NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	return f, dir
}

// stored lists the regular files under dir, tmp excluded.
func stored(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "tmp" {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func tmpEntries(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "tmp"))
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func TestPutStoresByHashOnce(t *testing.T) {
	ctx := context.Background()
	f, dir := newFS(t)
	for range 2 {
		sha, size, err := f.Put(ctx, strings.NewReader("hello world"))
		if err != nil || sha != helloSHA || size != 11 {
			t.Fatalf("Put = %s, %d, %v", sha, size, err)
		}
	}
	want := filepath.Join("b9", "4d", helloSHA)
	if got := stored(t, dir); len(got) != 1 || got[0] != want {
		t.Errorf("stored files = %v, want [%s]", got, want)
	}
	if n := tmpEntries(t, dir); n != 0 {
		t.Errorf("%d files left in tmp", n)
	}
}

func TestOpenStatLocalPathDelete(t *testing.T) {
	ctx := context.Background()
	f, _ := newFS(t)
	sha, _, _ := f.Put(ctx, strings.NewReader("hello world"))

	rc, err := f.Open(ctx, sha)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rc.Seek(6, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	rest, _ := io.ReadAll(rc)
	rc.Close()
	if string(rest) != "world" {
		t.Errorf("read after Seek = %q", rest)
	}
	if size, found, err := f.Stat(ctx, sha); err != nil || !found || size != 11 {
		t.Errorf("Stat = %d, %v, %v", size, found, err)
	}
	path, cleanup, err := f.LocalPath(ctx, sha)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "hello world" {
		t.Errorf("LocalPath content = %q", b)
	}
	cleanup()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("cleanup must not remove the blob: %v", err)
	}

	if err := f.Delete(ctx, sha); err != nil {
		t.Fatal(err)
	}
	if _, found, err := f.Stat(ctx, sha); err != nil || found {
		t.Errorf("Stat after Delete = %v, %v", found, err)
	}
	if _, err := f.Open(ctx, sha); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("Open after Delete = %v, want ErrNotFound", err)
	}
	if _, _, err := f.LocalPath(ctx, sha); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("LocalPath after Delete = %v, want ErrNotFound", err)
	}
	if err := f.Delete(ctx, sha); err != nil {
		t.Errorf("deleting a missing blob = %v, want nil", err)
	}
}

func TestMalformedHashesAreRefused(t *testing.T) {
	ctx := context.Background()
	f, _ := newFS(t)
	for _, bad := range []string{"", "../../etc/passwd", strings.ToUpper(helloSHA), helloSHA[:63], helloSHA + "0", "zz" + helloSHA[2:]} {
		if _, err := f.Open(ctx, bad); !errors.Is(err, blob.ErrInvalidHash) {
			t.Errorf("Open(%q) = %v", bad, err)
		}
		if _, _, err := f.Stat(ctx, bad); !errors.Is(err, blob.ErrInvalidHash) {
			t.Errorf("Stat(%q) = %v", bad, err)
		}
		if _, _, err := f.LocalPath(ctx, bad); !errors.Is(err, blob.ErrInvalidHash) {
			t.Errorf("LocalPath(%q) = %v", bad, err)
		}
		if err := f.Delete(ctx, bad); !errors.Is(err, blob.ErrInvalidHash) {
			t.Errorf("Delete(%q) = %v", bad, err)
		}
	}
}

func TestAdoptLinksTheFileWithoutCopying(t *testing.T) {
	ctx := context.Background()
	f, dir := newFS(t)
	src := filepath.Join(filepath.Dir(dir), "upload.bin")
	if err := os.WriteFile(src, []byte("hello world"), 0o640); err != nil {
		t.Fatal(err)
	}
	sha, size, err := f.Adopt(ctx, src)
	if err != nil || sha != helloSHA || size != 11 {
		t.Fatalf("Adopt = %s, %d, %v", sha, size, err)
	}
	path, _, _ := f.LocalPath(ctx, sha)
	a, _ := os.Stat(src)
	b, _ := os.Stat(path)
	if !os.SameFile(a, b) {
		t.Error("the blob must be a hard link to the adopted file")
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "hello world" {
		t.Errorf("blob after removing the source = %q", got)
	}
}

func TestAdoptOfStoredContentKeepsTheStoredBlob(t *testing.T) {
	ctx := context.Background()
	f, dir := newFS(t)
	f.Put(ctx, strings.NewReader("hello world"))
	src := filepath.Join(filepath.Dir(dir), "again.bin")
	os.WriteFile(src, []byte("hello world"), 0o640)
	if sha, _, err := f.Adopt(ctx, src); err != nil || sha != helloSHA {
		t.Fatalf("Adopt = %s, %v", sha, err)
	}
	path, _, _ := f.LocalPath(ctx, helloSHA)
	a, _ := os.Stat(src)
	b, _ := os.Stat(path)
	if os.SameFile(a, b) {
		t.Error("content already stored: the existing blob stays, the source is not linked over it")
	}
	if got := stored(t, dir); len(got) != 1 {
		t.Errorf("stored = %v", got)
	}
}

func TestConcurrentPutsOfTheSameContent(t *testing.T) {
	ctx := context.Background()
	f, dir := newFS(t)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = f.Put(ctx, strings.NewReader(strings.Repeat("x", 1<<20)))
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := stored(t, dir); len(got) != 1 {
		t.Errorf("stored = %v, want one blob", got)
	}
	if n := tmpEntries(t, dir); n != 0 {
		t.Errorf("%d files left in tmp", n)
	}
}

type failingReader struct{ n int }

func (r *failingReader) Read(p []byte) (int, error) {
	if r.n > 0 {
		r.n--
		return copy(p, "data"), nil
	}
	return 0, errors.New("connection reset")
}

func TestFailedPutLeavesNothing(t *testing.T) {
	f, dir := newFS(t)
	if _, _, err := f.Put(context.Background(), &failingReader{n: 3}); err == nil {
		t.Fatal("Put must fail when the reader fails")
	}
	if got := stored(t, dir); len(got) != 0 {
		t.Errorf("stored = %v", got)
	}
	if n := tmpEntries(t, dir); n != 0 {
		t.Errorf("%d files left in tmp", n)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/blob/`
Expected: FAIL de compilação (o pacote `blob` não existe).

- [ ] **Step 3: Implement `blob.go` and `fs.go`**

Conforme as interfaces. `Put` copia o leitor para um arquivo de `os.CreateTemp(<dir>/tmp, "put-*")` passando por `sha256.New()` (`io.MultiWriter`), faz `Sync` e `Close`, e põe o arquivo no lugar com `os.Link(tmp, final)`; `fs.ErrExist` quer dizer que o conteúdo já estava lá e não é erro; o temporário sai sempre, com `defer os.Remove`. `Adopt` lê o arquivo uma vez para o hash e faz o mesmo `os.Link`; se o link falhar com outro erro (outro volume), copia com `Put` e confere que o hash não mudou. Diretórios com `0o750`. Todo método que recebe um hash o valida antes de montar um caminho.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd server && go test -race ./internal/blob/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(blob): add content-addressed filesystem blob store"
```

---


### Task 7: Log de mudanças e hub de eventos

**Files:**
- Create: `server/internal/store/migrations/00011_changes.sql`, `server/internal/store/queries/changes.sql`
- Create: `server/internal/changes/changes.go`, `server/internal/events/hub.go`
- Modify (gerado): `server/internal/store/db/`
- Test: `server/internal/changes/changes_test.go`, `server/internal/events/hub_test.go`

**Interfaces:**
- Consumes: `store.Store`, `(*Store).InTx`, `(*Store).Pool` (Task 4); `pgtest.NewDatabase`, `store.Migrate`, `store.Open` (P01).
- Produces:
  ```go
  package changes

  type Op string

  const (
  	NodeCreated     Op = "node_created"
  	NodeUpdated     Op = "node_updated" // rename, new current version, media kind or category (Task 11)
  	NodeMoved       Op = "node_moved"
  	NodeTrashed     Op = "node_trashed"
  	NodeRestored    Op = "node_restored"
  	NodePurged      Op = "node_purged"
  	TagsChanged     Op = "tags_changed"
  	FavoriteChanged Op = "favorite_changed"
  	AnalysisChanged Op = "analysis_changed" // written by P05
  	ChunksChanged   Op = "chunks_changed"   // written by P05
  	NotesChanged    Op = "notes_changed"    // written by P05
  )

  type Entry struct {
  	Seq     int64
  	SpaceID uuid.UUID
  	NodeID  uuid.UUID
  	Op      Op
  	At      time.Time
  }

  // Append must be called inside the transaction that performs the mutation.
  func Append(ctx context.Context, tx pgx.Tx, spaceID, nodeID uuid.UUID, op Op) (seq int64, err error)
  // AppendMany appends one entry per node, in the order given, and returns the seq of the last one
  // (0 for no nodes). Same rule as Append.
  func AppendMany(ctx context.Context, tx pgx.Tx, spaceID uuid.UUID, nodeIDs []uuid.UUID, op Op) (lastSeq int64, err error)
  func ReadAfter(ctx context.Context, q db.DBTX, afterSeq int64, limit int) ([]Entry, error)
  func Head(ctx context.Context, q db.DBTX) (int64, error)
  ```
  ```go
  package events

  type Event struct {
  	Type    string     // SSE event name
  	UserID  *uuid.UUID // deliver to this user only
  	SpaceID *uuid.UUID // else deliver to the members of this space
  	Data    any        // JSON payload; with both ids nil the event goes to every authenticated stream
  }

  // Message is what a subscriber receives: the SSE event name and its JSON data.
  type Message struct {
  	Type string
  	Data json.RawMessage
  }

  // Channel is the Postgres notification channel every process listens on.
  const Channel = "sfm_events"

  // SubscriberBuffer is how many messages a subscriber may fall behind before it is dropped.
  const SubscriberBuffer = 256

  type Hub struct{ /* pool, subscribers, publish queue */ }

  // NewHub returns a hub that delivers through LISTEN/NOTIFY, so that what any process
  // publishes (serve, or the worker of P02 part B) reaches the streams of every process.
  func NewHub(pool *pgxpool.Pool, log *slog.Logger) *Hub
  // Run listens and sends published events until ctx ends, reconnecting after a lost connection.
  // Every process that publishes or streams events runs it.
  func (h *Hub) Run(ctx context.Context) error
  // WaitListening returns once LISTEN is active (or ctx ends).
  func (h *Hub) WaitListening(ctx context.Context) error
  // Publish never blocks: the event is queued (1024 places) and sent with pg_notify; when the
  // queue is full or the JSON exceeds 7900 bytes it is dropped and counted.
  func (h *Hub) Publish(e Event)
  // Subscribe registers a stream of userID, a member of spaceIDs. Close it when the stream ends.
  func (h *Hub) Subscribe(userID uuid.UUID, spaceIDs []uuid.UUID) *Subscription
  // Collectors are sfm_events_dropped_total{reason="queue_full|too_large|slow_subscriber"} and
  // sfm_event_subscribers (gauge).
  func (h *Hub) Collectors() []prometheus.Collector

  type Subscription struct{ /* ... */ }

  // C delivers the messages. It is closed by Close, or by the hub when the subscriber fell
  // SubscriberBuffer messages behind.
  func (s *Subscription) C() <-chan Message
  func (s *Subscription) Close()
  func (s *Subscription) Overflowed() bool
  ```
  O gatilho da migração transforma cada linha nova de `changes` num `NOTIFY` do evento `node.changed` (dados `space_id`, `node_id`, `op`, `seq`, como no contrato §4.7). `NOTIFY` é transacional: só sai no commit, e uma transação desfeita não avisa ninguém.

- [ ] **Step 1: Write the failing tests**

`server/internal/changes/changes_test.go`:

```go
package changes_test

func openStore(t *testing.T) *store.Store {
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
	return st
}

func TestAppendReadAfterAndHead(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	if head, err := changes.Head(ctx, st.Pool()); err != nil || head != 0 {
		t.Fatalf("Head of an empty log = %d, %v", head, err)
	}
	space, a, b := uuid.New(), uuid.New(), uuid.New()
	var first, last int64
	err := st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		if first, err = changes.Append(ctx, tx, space, a, changes.NodeCreated); err != nil {
			return err
		}
		if none, err := changes.AppendMany(ctx, tx, space, nil, changes.NodeTrashed); err != nil || none != 0 {
			t.Errorf("AppendMany of nothing = %d, %v", none, err)
		}
		last, err = changes.AppendMany(ctx, tx, space, []uuid.UUID{a, b}, changes.NodeTrashed)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if last != first+2 {
		t.Errorf("seqs: first %d, last %d", first, last)
	}
	all, err := changes.ReadAfter(ctx, st.Pool(), 0, 100)
	if err != nil || len(all) != 3 {
		t.Fatalf("ReadAfter = %+v, %v", all, err)
	}
	want := []struct {
		node uuid.UUID
		op   changes.Op
	}{{a, changes.NodeCreated}, {a, changes.NodeTrashed}, {b, changes.NodeTrashed}}
	for i, w := range want {
		e := all[i]
		if e.NodeID != w.node || e.Op != w.op || e.SpaceID != space || e.At.IsZero() || (i > 0 && e.Seq <= all[i-1].Seq) {
			t.Errorf("entry %d = %+v, want %v %s", i, e, w.node, w.op)
		}
	}
	if page, _ := changes.ReadAfter(ctx, st.Pool(), all[0].Seq, 1); len(page) != 1 || page[0].Seq != all[1].Seq {
		t.Errorf("ReadAfter(first, 1) = %+v", page)
	}
	if head, _ := changes.Head(ctx, st.Pool()); head != all[2].Seq {
		t.Errorf("Head = %d, want %d", head, all[2].Seq)
	}
}

func TestSeqOrderIsCommitOrder(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	space := uuid.New()
	txA, err := st.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seqA, err := changes.Append(ctx, txA, space, uuid.New(), changes.NodeCreated)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan int64, 1)
	go func() {
		var seqB int64
		_ = st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
			var err error
			seqB, err = changes.Append(ctx, tx, space, uuid.New(), changes.NodeCreated)
			return err
		})
		done <- seqB
	}()
	select {
	case <-done:
		t.Fatal("B appended while A had not committed: a reader could skip A's entry")
	case <-time.After(300 * time.Millisecond):
	}
	if err := txA.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if seqB := <-done; seqB <= seqA {
		t.Errorf("seqB = %d, seqA = %d; B committed later and must come later", seqB, seqA)
	}
}
```

`server/internal/events/hub_test.go`:

```go
package events_test

// startHub runs a hub over a fresh database and waits until it listens.
func startHub(t *testing.T) (*events.Hub, *store.Store) {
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
	hub := events.NewHub(st.Pool(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	runCtx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		_ = hub.Run(runCtx)
		close(stopped)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
		st.Close()
	})
	wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
	defer wcancel()
	if err := hub.WaitListening(wctx); err != nil {
		t.Fatal(err)
	}
	return hub, st
}

func next(t *testing.T, s *events.Subscription) events.Message {
	t.Helper()
	select {
	case m, ok := <-s.C():
		if !ok {
			t.Fatal("subscription closed")
		}
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no message within 5 s")
	}
	return events.Message{}
}

func nothing(t *testing.T, s *events.Subscription) {
	t.Helper()
	select {
	case m := <-s.C():
		t.Errorf("unexpected message %s %s", m.Type, m.Data)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestEventsReachTheirAudience(t *testing.T) {
	hub, _ := startHub(t)
	spaceA, spaceB, alice, bob := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	sa := hub.Subscribe(alice, []uuid.UUID{spaceA})
	defer sa.Close()
	sb := hub.Subscribe(bob, []uuid.UUID{spaceB})
	defer sb.Close()

	hub.Publish(events.Event{Type: "test.space", SpaceID: &spaceA, Data: map[string]int{"n": 1}})
	if m := next(t, sa); m.Type != "test.space" || string(m.Data) != `{"n":1}` {
		t.Errorf("alice got %s %s", m.Type, m.Data)
	}
	nothing(t, sb)

	hub.Publish(events.Event{Type: "test.user", UserID: &bob, Data: "only bob"})
	if m := next(t, sb); m.Type != "test.user" || string(m.Data) != `"only bob"` {
		t.Errorf("bob got %s %s", m.Type, m.Data)
	}
	nothing(t, sa)

	hub.Publish(events.Event{Type: "test.all", Data: true})
	if next(t, sa).Type != "test.all" || next(t, sb).Type != "test.all" {
		t.Error("an event without user or space goes to everyone")
	}
}

func TestCommittedChangeBecomesNodeChanged(t *testing.T) {
	ctx := context.Background()
	hub, st := startHub(t)
	space, node := uuid.New(), uuid.New()
	sub := hub.Subscribe(uuid.New(), []uuid.UUID{space})
	defer sub.Close()

	_ = st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		if _, err := changes.Append(ctx, tx, space, node, changes.NodeTrashed); err != nil {
			return err
		}
		return errors.New("roll back")
	})
	nothing(t, sub)

	var seq int64
	if err := st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		seq, err = changes.Append(ctx, tx, space, node, changes.NodeCreated)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	m := next(t, sub)
	var data struct {
		SpaceID uuid.UUID `json:"space_id"`
		NodeID  uuid.UUID `json:"node_id"`
		Op      string    `json:"op"`
		Seq     int64     `json:"seq"`
	}
	if err := json.Unmarshal(m.Data, &data); err != nil {
		t.Fatal(err)
	}
	if m.Type != "node.changed" || data.SpaceID != space || data.NodeID != node || data.Op != "node_created" || data.Seq != seq {
		t.Errorf("message = %s %s", m.Type, m.Data)
	}
}

func TestSlowSubscriberIsDroppedWithoutBlockingOthers(t *testing.T) {
	hub, _ := startHub(t)
	space := uuid.New()
	slow := hub.Subscribe(uuid.New(), []uuid.UUID{space})
	defer slow.Close()
	fast := hub.Subscribe(uuid.New(), []uuid.UUID{space})
	defer fast.Close()

	total := events.SubscriberBuffer + 50
	got := make(chan int, 1)
	go func() {
		n := 0
		for range fast.C() {
			if n++; n == total {
				break
			}
		}
		got <- n
	}()
	for i := range total {
		hub.Publish(events.Event{Type: "tick", SpaceID: &space, Data: i})
	}
	select {
	case n := <-got:
		if n != total {
			t.Errorf("fast subscriber got %d of %d", n, total)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the fast subscriber did not get every message")
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-slow.C():
			if !ok {
				if !slow.Overflowed() {
					t.Error("Overflowed must report why the subscription ended")
				}
				return
			}
		case <-deadline:
			t.Fatal("the slow subscriber was not dropped")
		}
	}
}

func TestHubReconnectsAfterLosingItsConnection(t *testing.T) {
	ctx := context.Background()
	hub, st := startHub(t)
	space := uuid.New()
	sub := hub.Subscribe(uuid.New(), []uuid.UUID{space})
	defer sub.Close()
	// Every other backend of this database goes, the hub's LISTEN connection among them.
	if _, err := st.Pool().Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()`); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		hub.Publish(events.Event{Type: "ping", SpaceID: &space})
		select {
		case m := <-sub.C():
			if m.Type == "ping" {
				return
			}
		case <-time.After(500 * time.Millisecond):
		}
	}
	t.Fatal("no event after the connection was killed: the hub did not reconnect")
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/changes/ ./internal/events/`
Expected: FAIL de compilação (os pacotes não existem).

- [ ] **Step 3: Migração e consultas**

`server/internal/store/migrations/00011_changes.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
-- Append-only. No foreign keys: entries outlive the nodes they describe (node_purged).
CREATE TABLE changes (
    seq      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    space_id uuid NOT NULL,
    node_id  uuid NOT NULL,
    op       text NOT NULL,
    at       timestamptz NOT NULL DEFAULT now()
);

-- Every appended change becomes a node.changed event on the sfm_events channel. NOTIFY is
-- transactional: listeners see it only if, and when, the appending transaction commits.
-- +goose StatementBegin
CREATE FUNCTION changes_notify() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('sfm_events', json_build_object(
        'type', 'node.changed',
        'space_id', NEW.space_id,
        'data', json_build_object('space_id', NEW.space_id, 'node_id', NEW.node_id, 'op', NEW.op, 'seq', NEW.seq)
    )::text);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER changes_notify AFTER INSERT ON changes FOR EACH ROW EXECUTE FUNCTION changes_notify();

-- +goose Down
DROP TABLE changes;
DROP FUNCTION changes_notify();
```

`server/internal/store/queries/changes.sql` (a trava consultiva faz a ordem de `seq` ser a ordem de commit: sem ela, um leitor por cursor que lê `seq` 11 antes de a transação que pegou o 10 confirmar nunca mais vê o 10):

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: LockChanges :exec
-- Makes seq order equal commit order: appenders queue here until the previous one commits.
SELECT pg_advisory_xact_lock(7310002);

-- name: InsertChange :one
INSERT INTO changes (space_id, node_id, op) VALUES ($1, $2, $3) RETURNING seq;

-- name: InsertChanges :one
WITH ins AS (
    INSERT INTO changes (space_id, node_id, op)
    SELECT sqlc.arg(space_id), n, sqlc.arg(op) FROM unnest(sqlc.arg(node_ids)::uuid[]) WITH ORDINALITY AS t (n, ord)
    ORDER BY ord
    RETURNING seq
)
SELECT COALESCE(max(seq), 0)::bigint FROM ins;

-- name: ReadChangesAfter :many
SELECT seq, space_id, node_id, op, at FROM changes
WHERE seq > sqlc.arg(after_seq)
ORDER BY seq
LIMIT sqlc.arg(page_limit);

-- name: ChangesHead :one
SELECT COALESCE(max(seq), 0)::bigint FROM changes;
```

Run: `make server-generate`
Expected: `server/internal/store/db/changes.sql.go` com `LockChanges`, `InsertChange`, `InsertChanges`, `ReadChangesAfter` e `ChangesHead`.

- [ ] **Step 4: Implement `changes.go` and `hub.go`**

`Append` e `AppendMany` chamam `LockChanges` e depois o `INSERT`, com `db.New(tx)`. O hub:

- `Run` adquire uma conexão do pool (`pool.Acquire`), faz `LISTEN sfm_events` e fica em `conn.Conn().WaitForNotification(ctx)`; cada notificação é decodificada (`{"type", "user_id", "space_id", "data"}`) e entregue às inscrições que casam: `user_id` presente → só as desse usuário; senão `space_id` presente → as que têm o espaço; senão todas. Erro de conexão: descarta a conexão (`conn.Hijack` e `Close`, para ela não voltar ao pool), espera 1 s e recomeça. Uma segunda goroutine de `Run` esvazia a fila de `Publish` com `pool.Exec(ctx, "SELECT pg_notify($1, $2)", Channel, payload)`; erro de envio é registrado em log e o evento se perde.
- A entrega a uma inscrição nunca bloqueia: canal cheio fecha a inscrição e marca `Overflowed`.
- A métrica `sfm_event_subscribers` sobe em `Subscribe` e desce em `Close` (ou no fechamento por atraso).

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/changes/ ./internal/events/`
Expected: `ok` nos dois pacotes.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(server): add the change log and a LISTEN/NOTIFY event hub"
```

---


### Task 8: Espaços, nós e nomes — o núcleo de `files`

**Files:**
- Create: `server/internal/store/migrations/00012_files.sql`, `server/internal/store/queries/nodes.sql`
- Create: `server/internal/files/types.go`, `names.go`, `service.go`, `spaces.go`, `nodes.go`
- Modify (gerado): `server/internal/store/db/`
- Test: `server/internal/files/fixture_test.go`, `names_test.go`, `spaces_test.go`, `nodes_test.go`

**Interfaces:**
- Consumes: `auth.Principal`, `auth.User`, `auth.Service.OnUserCreated`, `auth.NewContentSigner` (Tasks 3 e 4); `blob.Store`, `blob.NewFS` (Task 6); `changes.Append`, `changes.ReadAfter`, `changes.Head` (Task 7); `store.Store`, `InTx`, `Pool` (Task 4); `apperr` (Task 1).
- Produces (os tipos e assinaturas do contrato §4.5 sem mudança, mais os acréscimos marcados):
  ```go
  package files

  type NodeKind string

  const (
  	KindFolder NodeKind = "folder"
  	KindFile   NodeKind = "file"
  )

  type Node struct {
  	ID               uuid.UUID
  	SpaceID          uuid.UUID
  	ParentID         *uuid.UUID // nil only for a space root
  	Kind             NodeKind
  	Name             string
  	CurrentVersionID *uuid.UUID // files only
  	CreatedBy        uuid.UUID
  	CreatedAt        time.Time
  	UpdatedAt        time.Time
  	TrashedAt        *time.Time
  }

  type Version struct {
  	ID          uuid.UUID
  	NodeID      uuid.UUID
  	VersionNo   int
  	BlobSHA256  string
  	Size        int64
  	MIME        string
  	ClientMTime *time.Time
  	CreatedAt   time.Time
  }

  type Tag struct {
  	Name     string
  	Source   string // "user" | "ai"
  	Rejected bool   // an AI tag the user removed; never re-applied
  }

  type Access int

  const (
  	AccessRead Access = iota
  	AccessWrite
  )

  // Added: an ancestor of a node.
  type NodeRef struct {
  	ID   uuid.UUID
  	Name string
  }

  // Added: a node as the API shows it.
  type NodeView struct {
  	Node
  	Size      int64     // current version's size; 0 for folders
  	MIME      string    // current version's type; "" for folders
  	Ancestors []NodeRef // from the space root to the parent; set only by View
  }

  // Added.
  type Space struct {
  	ID               uuid.UUID
  	Kind             string // personal | shared
  	Name             string
  	Role             string // the user's role: owner | editor | viewer
  	RootID           uuid.UUID
  	MetadataLanguage string
  }

  type Service struct{ /* store, blobs, signer, hooks */ }

  // NewService builds the file service. signer issues the content URLs of file views (Task 11).
  func NewService(st *store.Store, blobs blob.Store, signer *auth.ContentSigner) *Service

  // NameKey is the form names are compared in: NFC, Unicode case folding, NFC again.
  func NameKey(name string) string
  // CleanName returns name in NFC, or apperr.Invalid "invalid_name" when it is empty, "." or "..",
  // longer than 255 bytes, not UTF-8, or holds "/", NUL or another control character.
  func CleanName(name string) (string, error)

  // CreatePersonalSpaceTx gives u a personal space ("Personal", metadata language u.Locale, u as
  // owner) with its root folder. It has the signature of auth.Service.OnUserCreated.
  func (s *Service) CreatePersonalSpaceTx(ctx context.Context, tx pgx.Tx, u auth.User) error

  func (s *Service) PersonalSpace(ctx context.Context, userID uuid.UUID) (spaceID uuid.UUID, err error)
  func (s *Service) SpaceRoot(ctx context.Context, spaceID uuid.UUID) (Node, error)
  // Spaces lists the principal's spaces, the personal one first.
  func (s *Service) Spaces(ctx context.Context, p auth.Principal) ([]Space, error)
  func (s *Service) AccessibleSpaces(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
  func (s *Service) MetadataLanguage(ctx context.Context, spaceID uuid.UUID) (string, error) // BCP 47, e.g. "pt-BR"

  // Authorize returns the node when the principal may access it, apperr.NotFound otherwise.
  // Trashed nodes are returned too; each operation decides what a trashed node means for it.
  func (s *Service) Authorize(ctx context.Context, p auth.Principal, nodeID uuid.UUID, need Access) (Node, error)

  // The methods below do not check authorization; they are for internal callers (pipeline, index).
  func (s *Service) Node(ctx context.Context, nodeID uuid.UUID) (Node, error)
  // Location returns the display path ("/Documents/2023/contract.pdf") and the ancestor ids from
  // the space root to the parent. The root's path is "/".
  func (s *Service) Location(ctx context.Context, nodeID uuid.UUID) (path string, ancestors []uuid.UUID, err error)

  // Added: GET /v1/nodes/{id}: the node with its ancestors.
  func (s *Service) View(ctx context.Context, p auth.Principal, nodeID uuid.UUID) (NodeView, error)
  // Added: POST /v1/folders.
  func (s *Service) CreateFolder(ctx context.Context, p auth.Principal, parentID uuid.UUID, name string) (NodeView, error)
  // EnsureFolder returns the live folder called name under parentID, creating it when absent.
  func (s *Service) EnsureFolder(ctx context.Context, parentID uuid.UUID, name string, createdBy uuid.UUID) (Node, error)
  ```
  Códigos de erro: `node_not_found` (404), `name_conflict` (409), `invalid_name` e `not_a_folder` (422).

- [ ] **Step 1: Write the failing tests**

`server/internal/files/fixture_test.go` (o ambiente de todos os testes de `files`; cresce só com uso):

```go
package files_test

// fixture is a migrated database with two users, alice and bob, each with a personal space.
type fixture struct {
	ctx        context.Context
	st         *store.Store
	accounts   *auth.Service
	signer     *auth.ContentSigner
	blobs      *blob.FS
	svc        *files.Service
	alice, bob auth.Principal
	aliceRoot  uuid.UUID
	bobRoot    uuid.UUID
}

func newFixture(t *testing.T) *fixture {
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
	kr, err := secrets.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := blob.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{ctx: ctx, st: st, blobs: blobs, signer: auth.NewContentSigner(kr, 6*time.Hour)}
	f.svc = files.NewService(st, blobs, f.signer)
	f.accounts = auth.NewService(st, auth.NewTokens(kr, 15*time.Minute), 1440*time.Hour)
	f.accounts.OnUserCreated(f.svc.CreatePersonalSpaceTx)
	f.alice, f.aliceRoot = f.user(t, "alice@example.com", "pt-BR")
	f.bob, f.bobRoot = f.user(t, "bob@example.com", "en")
	return f
}

func (f *fixture) user(t *testing.T, email, locale string) (auth.Principal, uuid.UUID) {
	t.Helper()
	u, err := f.accounts.CreateUser(f.ctx, auth.NewUser{Email: email, Name: email, Password: "12345678", Role: auth.RoleUser, Locale: locale})
	if err != nil {
		t.Fatal(err)
	}
	space, err := f.svc.PersonalSpace(f.ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	root, err := f.svc.SpaceRoot(f.ctx, space)
	if err != nil {
		t.Fatal(err)
	}
	return auth.Principal{UserID: u.ID, Role: auth.RoleUser}, root.ID
}

func (f *fixture) folder(t *testing.T, p auth.Principal, parent uuid.UUID, name string) uuid.UUID {
	t.Helper()
	n, err := f.svc.CreateFolder(f.ctx, p, parent, name)
	if err != nil {
		t.Fatal(err)
	}
	return n.ID
}

func (f *fixture) head(t *testing.T) int64 {
	t.Helper()
	seq, err := changes.Head(f.ctx, f.st.Pool())
	if err != nil {
		t.Fatal(err)
	}
	return seq
}

// opsAfter lists the change log after seq as "<op> <node id>".
func (f *fixture) opsAfter(t *testing.T, seq int64) []string {
	t.Helper()
	entries, err := changes.ReadAfter(f.ctx, f.st.Pool(), seq, 1000)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range entries {
		out = append(out, string(e.Op)+" "+e.NodeID.String())
	}
	return out
}

func op(o changes.Op, id uuid.UUID) string { return string(o) + " " + id.String() }

func codeOf(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func kindOf(err error) apperr.Kind {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Kind
	}
	return ""
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}
```

`server/internal/files/names_test.go`:

```go
package files_test

const decomposedRelatorio = "relatório.pdf" // "relatório.pdf" with o + U+0301, as macOS writes it

func TestNameKey(t *testing.T) {
	same := [][2]string{
		{"Relatório.PDF", decomposedRelatorio},
		{"STRASSE.txt", "straße.txt"},
		{"ﬁle.txt", "FILE.txt"}, // the "fi" ligature
		{"ΌΣΟΣ", "όσος"},
	}
	for _, p := range same {
		if files.NameKey(p[0]) != files.NameKey(p[1]) {
			t.Errorf("NameKey(%q) = %q, NameKey(%q) = %q; want equal", p[0], files.NameKey(p[0]), p[1], files.NameKey(p[1]))
		}
	}
	if files.NameKey("a.txt") == files.NameKey("b.txt") {
		t.Error("different names must have different keys")
	}
	// Plain Unicode folding has no Turkish rule: dotted capital I stays distinct from i.
	if files.NameKey("İstanbul") == files.NameKey("istanbul") {
		t.Error("İstanbul and istanbul must stay distinct")
	}
}

func TestCleanName(t *testing.T) {
	got, err := files.CleanName(decomposedRelatorio)
	if err != nil || got != "relatório.pdf" {
		t.Errorf("CleanName(decomposed) = %q, %v; want the NFC form", got, err)
	}
	for _, bad := range []string{"", ".", "..", "a/b", "a\x00b", "tab\there", "new\nline", "del\x7f", strings.Repeat("a", 256), "\xff\xfe"} {
		if _, err := files.CleanName(bad); codeOf(err) != "invalid_name" {
			t.Errorf("CleanName(%q) = %v, want invalid_name", bad, err)
		}
	}
	for _, ok := range []string{"a", " leading space", "trailing.", "日本語.txt", strings.Repeat("é", 127), `back\slash`, "...", ".hidden"} {
		if _, err := files.CleanName(ok); err != nil {
			t.Errorf("CleanName(%q) = %v, want it accepted", ok, err)
		}
	}
}
```

`server/internal/files/spaces_test.go`:

```go
package files_test

func TestPersonalSpaceIsCreatedWithTheUser(t *testing.T) {
	f := newFixture(t)
	spaces, err := f.svc.Spaces(f.ctx, f.alice)
	if err != nil || len(spaces) != 1 {
		t.Fatalf("Spaces = %+v, %v", spaces, err)
	}
	s := spaces[0]
	if s.Kind != "personal" || s.Role != "owner" || s.RootID != f.aliceRoot || s.MetadataLanguage != "pt-BR" {
		t.Errorf("space = %+v", s)
	}
	if lang, err := f.svc.MetadataLanguage(f.ctx, s.ID); err != nil || lang != "pt-BR" {
		t.Errorf("MetadataLanguage = %q, %v", lang, err)
	}
	if id, err := f.svc.PersonalSpace(f.ctx, f.alice.UserID); err != nil || id != s.ID {
		t.Errorf("PersonalSpace = %v, %v", id, err)
	}
	root, err := f.svc.Node(f.ctx, f.aliceRoot)
	if err != nil || root.ParentID != nil || root.Kind != files.KindFolder || root.Name != "" || root.SpaceID != s.ID {
		t.Errorf("root = %+v, %v", root, err)
	}
	if ids, err := f.svc.AccessibleSpaces(f.ctx, f.alice.UserID); err != nil || len(ids) != 1 || ids[0] != s.ID {
		t.Errorf("AccessibleSpaces = %v, %v", ids, err)
	}
}
```

`server/internal/files/nodes_test.go`:

```go
package files_test

func TestAuthorizeHidesOtherSpaces(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	if n, err := f.svc.Authorize(f.ctx, f.alice, docs, files.AccessWrite); err != nil || n.ID != docs {
		t.Errorf("owner: %+v, %v", n, err)
	}
	for _, need := range []files.Access{files.AccessRead, files.AccessWrite} {
		if _, err := f.svc.Authorize(f.ctx, f.bob, docs, need); kindOf(err) != apperr.NotFound {
			t.Errorf("another user, access %d: %v, want not_found", need, err)
		}
	}
	if _, err := f.svc.Authorize(f.ctx, f.alice, uuid.New(), files.AccessRead); kindOf(err) != apperr.NotFound {
		t.Errorf("unknown node: %v", err)
	}
}

func TestCreateFolderAndNameConflicts(t *testing.T) {
	f := newFixture(t)
	head := f.head(t)
	v, err := f.svc.CreateFolder(f.ctx, f.alice, f.aliceRoot, "Relatórios")
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind != files.KindFolder || v.Name != "Relatórios" || *v.ParentID != f.aliceRoot ||
		v.CreatedBy != f.alice.UserID || v.ID.Version() != 7 || v.Size != 0 || v.MIME != "" {
		t.Errorf("folder = %+v", v)
	}
	if _, err := f.svc.CreateFolder(f.ctx, f.alice, f.aliceRoot, "RELATÓRIOS"); codeOf(err) != "name_conflict" || kindOf(err) != apperr.Conflict {
		t.Errorf("same name in other case and normalisation: %v", err)
	}
	if _, err := f.svc.CreateFolder(f.ctx, f.alice, f.aliceRoot, "a/b"); codeOf(err) != "invalid_name" {
		t.Errorf("slash: %v", err)
	}
	if _, err := f.svc.CreateFolder(f.ctx, f.bob, f.aliceRoot, "x"); kindOf(err) != apperr.NotFound {
		t.Errorf("in another user's space: %v", err)
	}
	want := []string{op(changes.NodeCreated, v.ID)}
	if got := f.opsAfter(t, head); !slices.Equal(got, want) {
		t.Errorf("change log = %v, want %v", got, want)
	}
}

func TestViewHasAncestorsAndLocationHasPath(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Documents")
	year := f.folder(t, f.alice, docs, "2023")

	v, err := f.svc.View(f.ctx, f.alice, year)
	if err != nil {
		t.Fatal(err)
	}
	want := []files.NodeRef{{ID: f.aliceRoot, Name: ""}, {ID: docs, Name: "Documents"}}
	if !reflect.DeepEqual(v.Ancestors, want) || v.Name != "2023" || v.Size != 0 || v.MIME != "" {
		t.Errorf("view = %+v", v)
	}
	path, anc, err := f.svc.Location(f.ctx, year)
	if err != nil || path != "/Documents/2023" || !slices.Equal(anc, []uuid.UUID{f.aliceRoot, docs}) {
		t.Errorf("Location = %q, %v, %v", path, anc, err)
	}
	if path, anc, err := f.svc.Location(f.ctx, f.aliceRoot); err != nil || path != "/" || len(anc) != 0 {
		t.Errorf("Location(root) = %q, %v, %v", path, anc, err)
	}
	if _, err := f.svc.View(f.ctx, f.bob, year); kindOf(err) != apperr.NotFound {
		t.Errorf("bob: %v", err)
	}
}

func TestEnsureFolder(t *testing.T) {
	f := newFixture(t)
	a, err := f.svc.EnsureFolder(f.ctx, f.aliceRoot, "Imports", f.alice.UserID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.svc.EnsureFolder(f.ctx, f.aliceRoot, "imports", f.alice.UserID)
	if err != nil || b.ID != a.ID || b.Name != "Imports" {
		t.Errorf("second call = %+v, %v; want the existing folder", b, err)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/files/`
Expected: FAIL de compilação (o pacote `files` não existe).

- [ ] **Step 3: Migração e consultas**

`server/internal/store/migrations/00012_files.sql` (a chave estrangeira `nodes.current_version_id` é adiada para o fim da transação: o nó nasce apontando para a versão que vem logo depois):

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE spaces (
    id                uuid PRIMARY KEY,
    kind              text NOT NULL CHECK (kind IN ('personal', 'shared')),
    owner_id          uuid NOT NULL REFERENCES users (id),
    name              text NOT NULL,
    metadata_language text NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX spaces_one_personal_per_owner ON spaces (owner_id) WHERE kind = 'personal';

CREATE TABLE space_members (
    space_id   uuid NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       text NOT NULL CHECK (role IN ('owner', 'editor', 'viewer')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (space_id, user_id)
);
CREATE INDEX space_members_user_id_idx ON space_members (user_id);

CREATE TABLE blobs (
    sha256      text PRIMARY KEY CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    size        bigint NOT NULL CHECK (size >= 0),
    storage_key text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE nodes (
    id                 uuid PRIMARY KEY,
    space_id           uuid NOT NULL REFERENCES spaces (id),
    parent_id          uuid REFERENCES nodes (id),
    kind               text NOT NULL CHECK (kind IN ('folder', 'file')),
    name               text NOT NULL,
    -- NFC + Unicode case folding of name; computed by files.NameKey.
    normalized_name    text NOT NULL,
    current_version_id uuid,
    created_by         uuid NOT NULL REFERENCES users (id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    trashed_at         timestamptz,
    -- The node whose trashing put this one in the trash; equal to id for the node the user trashed.
    trash_root_id      uuid,
    CHECK ((trashed_at IS NULL) = (trash_root_id IS NULL)),
    CHECK (kind = 'file' OR current_version_id IS NULL)
);
CREATE UNIQUE INDEX nodes_one_root_per_space ON nodes (space_id) WHERE parent_id IS NULL;
CREATE UNIQUE INDEX nodes_live_sibling_name ON nodes (parent_id, normalized_name) WHERE trashed_at IS NULL;
CREATE INDEX nodes_parent_id_idx ON nodes (parent_id);
CREATE INDEX nodes_space_live_files_idx ON nodes (space_id) WHERE kind = 'file' AND trashed_at IS NULL;
CREATE INDEX nodes_trash_root_idx ON nodes (trash_root_id) WHERE trash_root_id IS NOT NULL;

CREATE TABLE file_versions (
    id           uuid PRIMARY KEY,
    node_id      uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    version_no   integer NOT NULL,
    blob_sha256  text NOT NULL REFERENCES blobs (sha256),
    size         bigint NOT NULL,
    mime         text NOT NULL,
    client_mtime timestamptz,
    device       text NOT NULL DEFAULT '',
    -- Filled by later plans through files.SetMediaKind (probe) and files.SetCategory (analysis).
    media_kind   text CHECK (media_kind IN ('document', 'image', 'audio', 'video', 'archive', 'code', 'data', 'other')),
    category     text,
    created_by   uuid NOT NULL REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (node_id, version_no)
);
CREATE INDEX file_versions_blob_idx ON file_versions (blob_sha256);

ALTER TABLE nodes
    ADD CONSTRAINT nodes_current_version_fk FOREIGN KEY (current_version_id)
    REFERENCES file_versions (id) DEFERRABLE INITIALLY DEFERRED;

-- +goose Down
ALTER TABLE nodes DROP CONSTRAINT nodes_current_version_fk;
DROP TABLE file_versions;
DROP TABLE nodes;
DROP TABLE blobs;
DROP TABLE space_members;
DROP TABLE spaces;
```

`server/internal/store/queries/nodes.sql` (traz também as consultas de árvore, lixeira e listagem que as Tasks 10 e 11 usam; as colunas `k_kind`, `k_text` e `k_num` tornam ascendente toda ordenação, para um só predicado de cursor servir às três):

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: CreateSpace :exec
INSERT INTO spaces (id, kind, owner_id, name, metadata_language) VALUES ($1, $2, $3, $4, $5);

-- name: AddSpaceMember :exec
INSERT INTO space_members (space_id, user_id, role) VALUES ($1, $2, $3);

-- name: GetSpace :one
SELECT * FROM spaces WHERE id = $1;

-- name: GetPersonalSpaceID :one
SELECT id FROM spaces WHERE owner_id = $1 AND kind = 'personal';

-- name: LockSpace :one
-- Every transaction that changes a space's tree takes this lock first.
SELECT id FROM spaces WHERE id = $1 FOR UPDATE;

-- name: GetMemberRole :one
-- The role of an enabled user in a space.
SELECT m.role FROM space_members m
JOIN users u ON u.id = m.user_id
WHERE m.space_id = $1 AND m.user_id = $2 AND u.disabled_at IS NULL;

-- name: ListSpacesForUser :many
SELECT s.id, s.kind, s.name, s.metadata_language, m.role, r.id AS root_id
FROM space_members m
JOIN spaces s ON s.id = m.space_id
JOIN nodes r ON r.space_id = s.id AND r.parent_id IS NULL
WHERE m.user_id = $1
ORDER BY (s.kind = 'personal') DESC, s.name, s.id;

-- name: ListAccessibleSpaceIDs :many
SELECT space_id FROM space_members WHERE user_id = $1 ORDER BY space_id;

-- name: InsertNode :exec
INSERT INTO nodes (id, space_id, parent_id, kind, name, normalized_name, current_version_id, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GetNode :one
SELECT * FROM nodes WHERE id = $1;

-- name: GetSpaceRoot :one
SELECT * FROM nodes WHERE space_id = $1 AND parent_id IS NULL;

-- name: GetLiveChild :one
SELECT * FROM nodes WHERE parent_id = $1 AND normalized_name = $2 AND trashed_at IS NULL;

-- name: ListAncestors :many
-- The chain from the space root down to the node itself.
WITH RECURSIVE up AS (
    SELECT n.id, n.parent_id, n.name, n.trashed_at, 0 AS depth FROM nodes n WHERE n.id = $1
    UNION ALL
    SELECT p.id, p.parent_id, p.name, p.trashed_at, up.depth + 1 FROM nodes p JOIN up ON p.id = up.parent_id
)
SELECT id, name, trashed_at FROM up ORDER BY depth DESC;

-- name: RenameNode :exec
UPDATE nodes SET name = $2, normalized_name = $3, updated_at = now() WHERE id = $1;

-- name: MoveNode :exec
UPDATE nodes SET parent_id = $2, name = $3, normalized_name = $4, updated_at = now() WHERE id = $1;

-- name: TrashSubtree :many
-- Trashes a node and its live descendants. Descendants already in the trash keep their own root.
WITH RECURSIVE sub AS (
    SELECT n.id FROM nodes n WHERE n.id = sqlc.arg(root_id)
    UNION ALL
    SELECT c.id FROM nodes c JOIN sub ON c.parent_id = sub.id WHERE c.trashed_at IS NULL
)
UPDATE nodes SET trashed_at = now(), trash_root_id = sqlc.arg(root_id), updated_at = now()
WHERE id IN (SELECT id FROM sub) AND trashed_at IS NULL
RETURNING id;

-- name: RestoreTrashRoot :many
UPDATE nodes SET trashed_at = NULL, trash_root_id = NULL, updated_at = now()
WHERE trash_root_id = $1
RETURNING id;

-- name: ListTrash :many
-- Trash roots of the given spaces, newest first.
SELECT n.*, COALESCE(v.size, 0)::bigint AS size, COALESCE(v.mime, '')::text AS mime
FROM nodes n
LEFT JOIN file_versions v ON v.id = n.current_version_id
WHERE n.space_id = ANY(sqlc.arg(space_ids)::uuid[]) AND n.trash_root_id = n.id
  AND (NOT sqlc.arg(has_cursor)::boolean
       OR (n.trashed_at, n.id) < (sqlc.arg(cursor_at)::timestamptz, sqlc.arg(cursor_id)::uuid))
ORDER BY n.trashed_at DESC, n.id DESC
LIMIT sqlc.arg(page_limit);

-- name: ListExpiredTrashRoots :many
SELECT id, space_id FROM nodes
WHERE trash_root_id = id AND trashed_at < sqlc.arg(cutoff)
ORDER BY trashed_at
LIMIT sqlc.arg(page_limit);

-- name: ListSubtree :many
-- A node and all its descendants, parents before children. With live_only, trashed descendants
-- (and everything below them) are left out.
WITH RECURSIVE sub AS (
    SELECT n.id, n.parent_id, n.kind, n.name, n.normalized_name, n.current_version_id, 0 AS depth
    FROM nodes n WHERE n.id = sqlc.arg(root_id)
    UNION ALL
    SELECT c.id, c.parent_id, c.kind, c.name, c.normalized_name, c.current_version_id, sub.depth + 1
    FROM nodes c JOIN sub ON c.parent_id = sub.id
    WHERE NOT sqlc.arg(live_only)::boolean OR c.trashed_at IS NULL
)
SELECT sub.id, sub.parent_id, sub.kind, sub.name, sub.normalized_name,
       v.blob_sha256, v.size, v.mime, v.client_mtime
FROM sub
LEFT JOIN file_versions v ON v.id = sub.current_version_id
ORDER BY sub.depth, sub.id;

-- name: DeleteNodes :exec
DELETE FROM nodes WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: ListBlobsOfNodes :many
SELECT DISTINCT blob_sha256 FROM file_versions WHERE node_id = ANY(sqlc.arg(node_ids)::uuid[]);

-- name: ListChildren :many
-- Live children of a folder, folders first. sort is 'name', 'recent' or 'size'; the key columns
-- make every order ascending so that one keyset predicate serves all three.
WITH listed AS (
    SELECT n.*, COALESCE(v.size, 0)::bigint AS size, COALESCE(v.mime, '')::text AS mime,
           (CASE WHEN n.kind = 'folder' THEN 0 ELSE 1 END)::int AS k_kind,
           (CASE WHEN sqlc.arg(sort)::text = 'name' THEN n.normalized_name ELSE '' END)::text AS k_text,
           (CASE sqlc.arg(sort)::text
                WHEN 'recent' THEN -(extract(epoch FROM n.updated_at) * 1000000)::bigint
                WHEN 'size' THEN -COALESCE(v.size, 0)
                ELSE 0 END)::bigint AS k_num
    FROM nodes n
    LEFT JOIN file_versions v ON v.id = n.current_version_id
    WHERE n.parent_id = sqlc.arg(parent_id) AND n.trashed_at IS NULL
)
SELECT * FROM listed
WHERE NOT sqlc.arg(has_cursor)::boolean
   OR (k_kind, k_text, k_num, id) > (sqlc.arg(cursor_kind)::int, sqlc.arg(cursor_text)::text, sqlc.arg(cursor_num)::bigint, sqlc.arg(cursor_id)::uuid)
ORDER BY k_kind, k_text, k_num, id
LIMIT sqlc.arg(page_limit);

-- name: ListAncestorsOfNodes :many
-- For each start node, its chain from the space root down to the node itself (root first).
WITH RECURSIVE up AS (
    SELECT n.id AS start_id, n.id, n.parent_id, n.name, 0 AS depth
    FROM nodes n WHERE n.id = ANY(sqlc.arg(node_ids)::uuid[])
    UNION ALL
    SELECT up.start_id, p.id, p.parent_id, p.name, up.depth + 1
    FROM nodes p JOIN up ON p.id = up.parent_id
)
SELECT start_id, id, name FROM up ORDER BY start_id, depth DESC;
```

Run: `make server-generate`
Expected: `server/internal/store/db/nodes.sql.go` com `LockSpace`, `GetLiveChild`, `ListAncestors`, `ListAncestorsOfNodes`, `TrashSubtree`, `ListChildren` e as demais.

- [ ] **Step 4: Implement `types.go`, `names.go`, `service.go`, `spaces.go` and `nodes.go`**

```bash
cd server && go get golang.org/x/text@v0.44.0
```

Conforme as interfaces. Regras que valem para todo o pacote a partir daqui:

- `NameKey(n) = norm.NFC.String(cases.Fold().String(norm.NFC.String(n)))`, com `golang.org/x/text/unicode/norm` e `golang.org/x/text/cases`. A coluna `normalized_name` guarda sempre `NameKey(name)`; a raiz tem nome e chave vazios.
- Toda transação que muda a árvore de um espaço começa por `LockSpace` e termina com `changes.Append` (ou `AppendMany`). É a trava do espaço que torna "procurar irmão com o mesmo nome e inserir" atômico; o índice único `nodes_live_sibling_name` fica como rede de proteção (um 23505 ali vira `name_conflict`).
- `Authorize`: nó inexistente, espaço sem a participação do usuário (`GetMemberRole`) ou `need == AccessWrite` com papel `viewer` → `NotFound "node_not_found"`.
- Pai de uma pasta nova: precisa existir, estar vivo (na lixeira vale como inexistente: `node_not_found`) e ser pasta (`not_a_folder`).
- `View` monta `Ancestors` com `ListAncestors`, sem o próprio nó; `Size` e `MIME` vêm da versão atual (`GetCurrentVersion`).
- `CreatePersonalSpaceTx` usa só a `tx` recebida (`db.New(tx)`).

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go mod tidy && go test -race -count=1 ./internal/files/`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(files): add spaces, folders and Unicode-aware sibling names"
```

---


### Task 9: Arquivos e versões — `PutFile`, políticas de conflito e a guarda dos blobs

**Files:**
- Create: `server/internal/store/queries/versions.sql`
- Create: `server/internal/files/versions.go`, `server/internal/files/blobgate.go`
- Modify (gerado): `server/internal/store/db/`
- Test: `server/internal/files/fixture_test.go` (acréscimo), `server/internal/files/versions_test.go`

**Interfaces:**
- Consumes: tudo da Task 8; `blob.Store.Put`, `Stat`, `Open`, `Delete` (Task 6); `changes.Append` (Task 7).
- Produces:
  ```go
  package files

  type PutFileParams struct {
  	ParentID    uuid.UUID
  	Name        string
  	BlobSHA256  string // content already in the blob store
  	Size        int64
  	MIME        string // "" lets the service sniff it
  	ClientMTime *time.Time
  	CreatedBy   uuid.UUID
  	OnConflict  string // "version" | "rename" | "fail"; "" means "version"
  	Device      string // added: name of the sending device; may be empty
  }

  // PutFile creates a file, or a new version of the sibling with the same name, according to OnConflict.
  func (s *Service) PutFile(ctx context.Context, p PutFileParams) (Node, Version, error)
  // Added: PutFile inside the caller's transaction (the upload marks itself finished in the same one).
  func (s *Service) PutFileTx(ctx context.Context, tx pgx.Tx, p PutFileParams) (Node, Version, error)

  // OnVersionCreated registers a function called inside the transaction that makes a version current
  // (upload, import, copy, restoring an old version). P02 part B uses it to start the pipeline.
  func (s *Service) OnVersionCreated(fn func(ctx context.Context, tx pgx.Tx, n Node, v Version) error)

  func (s *Service) Version(ctx context.Context, versionID uuid.UUID) (Version, error)
  func (s *Service) CurrentVersion(ctx context.Context, nodeID uuid.UUID) (Version, error)

  // Added: a version as the API shows it.
  type VersionView struct {
  	Version
  	Device    string
  	CreatedBy uuid.UUID
  	Current   bool
  }

  // Added: GET /v1/files/{id}/versions, newest first.
  func (s *Service) Versions(ctx context.Context, p auth.Principal, nodeID uuid.UUID) ([]VersionView, error)
  // Added: POST /v1/files/{id}/versions/{version_id}/restore. The old content becomes a new version.
  func (s *Service) RestoreVersion(ctx context.Context, p auth.Principal, nodeID, versionID uuid.UUID) (Version, error)

  // PruneVersions keeps the newest keep versions of each file, at most limit deletions per call, and
  // deletes blobs that nothing references any more. Appends node_updated per file. P02 part B schedules it.
  func (s *Service) PruneVersions(ctx context.Context, keep, limit int) (pruned int, err error)

  // Added: blob reference safety (see "Pendências de interface").
  // ErrBlobMissing means a blob is registered but its content is gone from the store: put it again.
  var ErrBlobMissing = errors.New("files: blob content is missing from the store")
  // ClaimBlob, inside the caller's transaction and before it stores a reference to a blob, registers
  // the blob and locks its row until the transaction ends, so that no purge deletes it meanwhile.
  func (s *Service) ClaimBlob(ctx context.Context, tx pgx.Tx, sha256 string, size int64) error
  // ReleaseBlob deletes a blob when no file version references it and no BlobInUse check claims it.
  func (s *Service) ReleaseBlob(ctx context.Context, sha256 string) (deleted bool, err error)
  // BlobInUse registers a check that ReleaseBlob runs, in its transaction and under the blob's row
  // lock, before deleting a blob that no file version references. Plans that keep blob hashes in
  // their own tables register one (the voice-note audio of P05; P02 part B keeps its artifacts in
  // Postgres and needs none).
  func (s *Service) BlobInUse(fn func(ctx context.Context, tx pgx.Tx, sha256 string) (bool, error))
  ```
  Códigos de erro novos: `invalid_on_conflict` (422), `version_not_found` e `file_not_found` (404).

- [ ] **Step 1: Write the failing tests**

Acrescente a `server/internal/files/fixture_test.go`:

```go
// put stores content in the blob store and files it as name under parent.
func (f *fixture) put(t *testing.T, p auth.Principal, parent uuid.UUID, name, content, onConflict string) (files.Node, files.Version) {
	t.Helper()
	n, v, err := f.tryPut(p, parent, name, content, onConflict)
	if err != nil {
		t.Fatal(err)
	}
	return n, v
}

func (f *fixture) tryPut(p auth.Principal, parent uuid.UUID, name, content, onConflict string) (files.Node, files.Version, error) {
	sha, size, err := f.blobs.Put(f.ctx, strings.NewReader(content))
	if err != nil {
		return files.Node{}, files.Version{}, err
	}
	return f.svc.PutFile(f.ctx, files.PutFileParams{
		ParentID: parent, Name: name, BlobSHA256: sha, Size: size, CreatedBy: p.UserID, OnConflict: onConflict,
	})
}
```

`server/internal/files/versions_test.go`:

```go
package files_test

func TestPutFileCreatesVersionOne(t *testing.T) {
	f := newFixture(t)
	var hooked []string
	f.svc.OnVersionCreated(func(_ context.Context, _ pgx.Tx, n files.Node, v files.Version) error {
		hooked = append(hooked, fmt.Sprintf("%s v%d", n.Name, v.VersionNo))
		return nil
	})
	mtime := time.Date(2023, 5, 1, 10, 0, 0, 0, time.UTC)
	sha, size, err := f.blobs.Put(f.ctx, strings.NewReader("hello world"))
	if err != nil {
		t.Fatal(err)
	}
	head := f.head(t)
	n, v, err := f.svc.PutFile(f.ctx, files.PutFileParams{
		ParentID: f.aliceRoot, Name: "hello", BlobSHA256: sha, Size: size,
		ClientMTime: &mtime, CreatedBy: f.alice.UserID, Device: "Pixel 9",
	})
	if err != nil {
		t.Fatal(err)
	}
	if n.Kind != files.KindFile || *n.CurrentVersionID != v.ID || v.VersionNo != 1 || v.Size != 11 ||
		v.BlobSHA256 != sha || v.MIME != "text/plain; charset=utf-8" || !v.ClientMTime.Equal(mtime) {
		t.Errorf("node = %+v\nversion = %+v", n, v)
	}
	if strings.Join(hooked, ",") != "hello v1" {
		t.Errorf("OnVersionCreated saw %v", hooked)
	}
	if cur, err := f.svc.CurrentVersion(f.ctx, n.ID); err != nil || cur.ID != v.ID {
		t.Errorf("CurrentVersion = %+v, %v", cur, err)
	}
	vs, err := f.svc.Versions(f.ctx, f.alice, n.ID)
	if err != nil || len(vs) != 1 || vs[0].Device != "Pixel 9" || !vs[0].Current || vs[0].CreatedBy != f.alice.UserID {
		t.Errorf("Versions = %+v, %v", vs, err)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.NodeCreated, n.ID)}) {
		t.Errorf("change log = %v", got)
	}
}

func TestPutFileConflictPolicies(t *testing.T) {
	f := newFixture(t)
	orig, _ := f.put(t, f.alice, f.aliceRoot, "Relatório.PDF", "one", "")

	// version (the default): same node, next version, the stored name kept.
	n, v2 := f.put(t, f.alice, f.aliceRoot, decomposedRelatorio, "two", "version")
	if n.ID != orig.ID || v2.VersionNo != 2 || n.Name != "Relatório.PDF" || *n.CurrentVersionID != v2.ID {
		t.Errorf("version: node = %+v, version = %+v", n, v2)
	}
	// rename: a new node next to it, named after the incoming name.
	r, rv := f.put(t, f.alice, f.aliceRoot, decomposedRelatorio, "three", "rename")
	if r.ID == orig.ID || r.Name != "relatório (2).pdf" || rv.VersionNo != 1 {
		t.Errorf("rename: node = %+v, version = %+v", r, rv)
	}
	if r3, _ := f.put(t, f.alice, f.aliceRoot, "RELATÓRIO.pdf", "four", "rename"); r3.Name != "RELATÓRIO (3).pdf" {
		t.Errorf("second rename = %q", r3.Name)
	}
	// fail
	if _, _, err := f.tryPut(f.alice, f.aliceRoot, "relatório.pdf", "five", "fail"); codeOf(err) != "name_conflict" || kindOf(err) != apperr.Conflict {
		t.Errorf("fail: %v", err)
	}
	if _, _, err := f.tryPut(f.alice, f.aliceRoot, "x", "y", "replace"); codeOf(err) != "invalid_on_conflict" {
		t.Errorf("unknown policy: %v", err)
	}
	// A folder never gets versions.
	f.folder(t, f.alice, f.aliceRoot, "Docs")
	if _, _, err := f.tryPut(f.alice, f.aliceRoot, "docs", "z", "version"); codeOf(err) != "name_conflict" {
		t.Errorf("a folder has the name: %v", err)
	}
	if _, _, err := f.tryPut(f.alice, f.aliceRoot, "", "z", ""); codeOf(err) != "invalid_name" {
		t.Errorf("empty name: %v", err)
	}
}

func TestConcurrentPutFileSameName(t *testing.T) {
	f := newFixture(t)
	const n = 8
	run := func(name, policy string) ([]files.Node, []files.Version) {
		nodes, vers, errs := make([]files.Node, n), make([]files.Version, n), make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				nodes[i], vers[i], errs[i] = f.tryPut(f.alice, f.aliceRoot, name, fmt.Sprint("content ", i), policy)
			}()
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("%s: %v", policy, err)
			}
		}
		return nodes, vers
	}

	nodes, vers := run("same.txt", "version")
	numbers := map[int]bool{}
	for i := range n {
		if nodes[i].ID != nodes[0].ID {
			t.Errorf("version: two nodes for one name: %v and %v", nodes[0].ID, nodes[i].ID)
		}
		numbers[vers[i].VersionNo] = true
	}
	if len(numbers) != n {
		t.Errorf("version numbers = %v, want %d distinct", numbers, n)
	}

	nodes, _ = run("copy.txt", "rename")
	names := map[string]bool{}
	for _, nd := range nodes {
		names[nd.Name] = true
	}
	for _, want := range []string{"copy.txt", "copy (2).txt", "copy (8).txt"} {
		if !names[want] {
			t.Errorf("rename: names = %v, missing %q", names, want)
		}
	}
	if len(names) != n {
		t.Errorf("rename: %d distinct names, want %d", len(names), n)
	}
}

func TestPutFileReportsMissingBlob(t *testing.T) {
	f := newFixture(t)
	sha, size, _ := f.blobs.Put(f.ctx, strings.NewReader("gone"))
	if err := f.blobs.Delete(f.ctx, sha); err != nil {
		t.Fatal(err)
	}
	_, _, err := f.svc.PutFile(f.ctx, files.PutFileParams{ParentID: f.aliceRoot, Name: "gone.txt", BlobSHA256: sha, Size: size, CreatedBy: f.alice.UserID})
	if !errors.Is(err, files.ErrBlobMissing) {
		t.Errorf("PutFile with deleted content = %v, want ErrBlobMissing", err)
	}
	// The same check runs under the blob's row lock, which is what a purge holds while it deletes.
	sha, size, _ = f.blobs.Put(f.ctx, strings.NewReader("racing"))
	err = f.st.InTx(f.ctx, func(tx pgx.Tx, _ *db.Queries) error {
		if err := f.svc.ClaimBlob(f.ctx, tx, sha, size); err != nil {
			return err
		}
		return f.blobs.Delete(f.ctx, sha) // a purge that won the race
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = f.svc.PutFile(f.ctx, files.PutFileParams{ParentID: f.aliceRoot, Name: "racing.txt", BlobSHA256: sha, Size: size, CreatedBy: f.alice.UserID})
	if !errors.Is(err, files.ErrBlobMissing) {
		t.Errorf("PutFile over a registered blob whose content is gone = %v, want ErrBlobMissing", err)
	}
	if _, err := f.st.Queries().GetLiveChild(f.ctx, db.GetLiveChildParams{ParentID: &f.aliceRoot, NormalizedName: "racing.txt"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("no node may be left behind: %v", err)
	}
}

func TestVersionHookErrorRollsBack(t *testing.T) {
	f := newFixture(t)
	f.svc.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		return errors.New("pipeline down")
	})
	if _, _, err := f.tryPut(f.alice, f.aliceRoot, "a.txt", "x", ""); err == nil {
		t.Fatal("a failing hook must fail PutFile")
	}
	if _, err := f.st.Queries().GetLiveChild(f.ctx, db.GetLiveChildParams{ParentID: &f.aliceRoot, NormalizedName: "a.txt"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("the node must not exist: %v", err)
	}
}

func TestRestoreVersionAddsANewCurrentVersion(t *testing.T) {
	f := newFixture(t)
	n, v1 := f.put(t, f.alice, f.aliceRoot, "a.txt", "one", "")
	f.put(t, f.alice, f.aliceRoot, "a.txt", "two", "")
	hooked := 0
	f.svc.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		hooked++
		return nil
	})
	head := f.head(t)
	v3, err := f.svc.RestoreVersion(f.ctx, f.alice, n.ID, v1.ID)
	if err != nil || v3.VersionNo != 3 || v3.BlobSHA256 != v1.BlobSHA256 || hooked != 1 {
		t.Fatalf("RestoreVersion = %+v, %v (hook ran %d times)", v3, err, hooked)
	}
	if cur, _ := f.svc.CurrentVersion(f.ctx, n.ID); cur.ID != v3.ID {
		t.Errorf("current = %v, want %v", cur.ID, v3.ID)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.NodeUpdated, n.ID)}) {
		t.Errorf("change log = %v", got)
	}
	if _, err := f.svc.RestoreVersion(f.ctx, f.bob, n.ID, v1.ID); kindOf(err) != apperr.NotFound {
		t.Errorf("bob: %v", err)
	}
	_, other := f.put(t, f.alice, f.aliceRoot, "b.txt", "b", "")
	if _, err := f.svc.RestoreVersion(f.ctx, f.alice, n.ID, other.ID); codeOf(err) != "version_not_found" {
		t.Errorf("a version of another file: %v", err)
	}
}

func TestPruneVersionsKeepsTheNewestAndReleasesBlobs(t *testing.T) {
	f := newFixture(t)
	n, v1 := f.put(t, f.alice, f.aliceRoot, "a.txt", "one", "")
	f.put(t, f.alice, f.aliceRoot, "a.txt", "two", "")
	_, v3 := f.put(t, f.alice, f.aliceRoot, "a.txt", "three", "")
	_, shared := f.put(t, f.alice, f.aliceRoot, "b.txt", "two", "")
	head := f.head(t)

	pruned, err := f.svc.PruneVersions(f.ctx, 1, 100)
	if err != nil || pruned != 2 {
		t.Fatalf("PruneVersions = %d, %v; want 2", pruned, err)
	}
	if vs, _ := f.svc.Versions(f.ctx, f.alice, n.ID); len(vs) != 1 || vs[0].ID != v3.ID {
		t.Errorf("versions left = %+v, want only v3", vs)
	}
	if _, found, _ := f.blobs.Stat(f.ctx, v1.BlobSHA256); found {
		t.Error(`the content "one" is no longer used and must be deleted`)
	}
	if _, found, _ := f.blobs.Stat(f.ctx, shared.BlobSHA256); !found {
		t.Error(`the content "two" is still used by b.txt and must stay`)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.NodeUpdated, n.ID)}) {
		t.Errorf("change log = %v", got)
	}
	if again, err := f.svc.PruneVersions(f.ctx, 1, 100); err != nil || again != 0 {
		t.Errorf("second PruneVersions = %d, %v; want 0", again, err)
	}
}

func TestReleaseBlobAsksEveryGate(t *testing.T) {
	f := newFixture(t)
	f.put(t, f.alice, f.aliceRoot, "a.txt", "voice note", "")
	f.put(t, f.alice, f.aliceRoot, "a.txt", "newer", "")
	old := sha256Hex("voice note")

	var asked []string
	inUse := true
	f.svc.BlobInUse(func(_ context.Context, _ pgx.Tx, sha string) (bool, error) {
		asked = append(asked, "first")
		return false, nil
	})
	f.svc.BlobInUse(func(_ context.Context, _ pgx.Tx, sha string) (bool, error) {
		asked = append(asked, "second")
		return inUse && sha == old, nil // a voice note still plays this audio
	})
	if _, err := f.svc.PruneVersions(f.ctx, 1, 100); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := f.blobs.Stat(f.ctx, old); !found {
		t.Error("a gate reported the blob in use: it must stay")
	}
	if strings.Join(asked, ",") != "first,second" {
		t.Errorf("gates asked: %v, want first,second", asked)
	}
	inUse = false
	if deleted, err := f.svc.ReleaseBlob(f.ctx, old); err != nil || !deleted {
		t.Errorf("ReleaseBlob once no gate holds it = %v, %v; want deleted", deleted, err)
	}
	if _, found, _ := f.blobs.Stat(f.ctx, old); found {
		t.Error("the blob must be gone")
	}
	if deleted, err := f.svc.ReleaseBlob(f.ctx, old); err != nil || deleted {
		t.Errorf("ReleaseBlob again = %v, %v; want false, nil", deleted, err)
	}
}

func TestFilesAndFoldersShareTheNamespace(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Documents")
	file, v := f.put(t, f.alice, docs, "contract.pdf", "%PDF-1.7", "")
	if _, err := f.svc.CreateFolder(f.ctx, f.alice, file.ID, "inside"); codeOf(err) != "not_a_folder" {
		t.Errorf("a folder inside a file: %v", err)
	}
	if _, err := f.svc.CreateFolder(f.ctx, f.alice, docs, "CONTRACT.PDF"); codeOf(err) != "name_conflict" {
		t.Errorf("a folder named like a file: %v", err)
	}
	if _, err := f.svc.EnsureFolder(f.ctx, docs, "Contract.pdf", f.alice.UserID); codeOf(err) != "name_conflict" {
		t.Errorf("EnsureFolder over a file: %v", err)
	}
	view, err := f.svc.View(f.ctx, f.alice, file.ID)
	if err != nil || view.Size != 8 || view.MIME != "application/pdf" || *view.CurrentVersionID != v.ID || len(view.Ancestors) != 2 {
		t.Errorf("View = %+v, %v", view, err)
	}
	if path, _, err := f.svc.Location(f.ctx, file.ID); err != nil || path != "/Documents/contract.pdf" {
		t.Errorf("Location = %q, %v", path, err)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/files/`
Expected: FAIL de compilação (`files.PutFileParams` e os demais não existem).

- [ ] **Step 3: Consultas**

`server/internal/store/queries/versions.sql` (`UpsertBlob` com `DO UPDATE` trava a linha do blob mesmo quando ela já existe; é essa trava que a guarda usa):

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: UpsertBlob :exec
-- Registers the blob and takes its row lock, which the blob delete gate also takes.
INSERT INTO blobs (sha256, size, storage_key) VALUES ($1, $2, $3)
ON CONFLICT (sha256) DO UPDATE SET size = blobs.size;

-- name: LockBlob :one
SELECT sha256 FROM blobs WHERE sha256 = $1 FOR UPDATE;

-- name: BlobIsReferenced :one
SELECT EXISTS (SELECT 1 FROM file_versions WHERE blob_sha256 = $1);

-- name: DeleteBlob :exec
DELETE FROM blobs WHERE sha256 = $1;

-- name: InsertVersion :exec
INSERT INTO file_versions (id, node_id, version_no, blob_sha256, size, mime, client_mtime, device, created_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: NextVersionNo :one
SELECT (COALESCE(max(version_no), 0) + 1)::int FROM file_versions WHERE node_id = $1;

-- name: SetCurrentVersion :exec
UPDATE nodes SET current_version_id = $2, updated_at = now() WHERE id = $1;

-- name: GetVersion :one
SELECT * FROM file_versions WHERE id = $1;

-- name: GetCurrentVersion :one
SELECT v.* FROM file_versions v JOIN nodes n ON n.current_version_id = v.id WHERE n.id = $1;

-- name: ListVersions :many
SELECT * FROM file_versions WHERE node_id = $1 ORDER BY version_no DESC;

-- name: ListPrunableVersions :many
-- Versions beyond the newest keep of their file. The current version is always the newest.
SELECT id, node_id, blob_sha256 FROM (
    SELECT v.id, v.node_id, v.blob_sha256,
           row_number() OVER (PARTITION BY v.node_id ORDER BY v.version_no DESC) AS rn
    FROM file_versions v
) ranked
WHERE rn > sqlc.arg(keep)::int
ORDER BY node_id, id
LIMIT sqlc.arg(page_limit);

-- name: DeleteVersions :exec
DELETE FROM file_versions WHERE id = ANY(sqlc.arg(ids)::uuid[]);

-- name: SetVersionMediaKind :one
-- Sets a version's media kind and returns its node and space; changed is false when the version
-- already had that kind, so the caller logs nothing. prev is the row as it was before the update.
UPDATE file_versions v
SET media_kind = sqlc.arg(media_kind)::text
FROM file_versions prev
JOIN nodes n ON n.id = prev.node_id
WHERE v.id = sqlc.arg(id) AND prev.id = v.id
RETURNING n.id AS node_id, n.space_id, (prev.media_kind IS DISTINCT FROM sqlc.arg(media_kind)::text)::boolean AS changed;

-- name: SetVersionCategory :one
-- Sets a version's category (NULL clears it); same result as SetVersionMediaKind.
UPDATE file_versions v
SET category = sqlc.narg(category)::text
FROM file_versions prev
JOIN nodes n ON n.id = prev.node_id
WHERE v.id = sqlc.arg(id) AND prev.id = v.id
RETURNING n.id AS node_id, n.space_id, (prev.category IS DISTINCT FROM sqlc.narg(category)::text)::boolean AS changed;

-- name: ListUnreferencedBlobs :many
-- Blobs no file version uses any more, oldest first: left behind by a purge that stopped halfway.
SELECT b.sha256 FROM blobs b
WHERE NOT EXISTS (SELECT 1 FROM file_versions v WHERE v.blob_sha256 = b.sha256)
ORDER BY b.created_at
LIMIT sqlc.arg(page_limit);
```

Run: `make server-generate`
Expected: `server/internal/store/db/versions.sql.go` com `UpsertBlob`, `LockBlob`, `BlobIsReferenced`, `InsertVersion`, `ListPrunableVersions`, `ListUnreferencedBlobs`, `SetVersionMediaKind`, `SetVersionCategory` e as demais; as duas últimas devolvem `SetVersionMediaKindRow`/`SetVersionCategoryRow{NodeID, SpaceID uuid.UUID; Changed bool}`, e `SetVersionCategoryParams.Category` é `*string` (gerado assim com sqlc v1.31.1 em 2026-11-22, sobre as tabelas da Task 8).

- [ ] **Step 4: Implement `versions.go` and `blobgate.go`**

Conforme as interfaces. `PutFileTx`, nesta ordem:

1. Política vazia vira `version`; outra fora da lista → `invalid_on_conflict`. Nome por `CleanName`.
2. O pai precisa existir, estar vivo e ser pasta (`node_not_found`, `not_a_folder`). `LockSpace` do espaço do pai.
3. `ClaimBlob(tx, sha, size)`: `UpsertBlob` (chave de armazenamento = o próprio hash) e depois `blobs.Stat`; ausente → `ErrBlobMissing`.
4. MIME: o informado; senão `mime.TypeByExtension` da extensão em minúsculas; senão `http.DetectContentType` dos primeiros 512 bytes do blob.
5. Irmão vivo com a mesma `NameKey`: nenhum → nó novo (`InsertNode` já apontando para o id da versão, depois `InsertVersion` número 1) e `node_created`. Existe e é arquivo, com `version` → `NextVersionNo`, `InsertVersion`, `SetCurrentVersion` e `node_updated`; o nome guardado não muda. Com `rename` → o primeiro nome livre entre `base (2).ext`, `base (3).ext`… (a extensão é o que vem depois do último ponto, se o ponto não for o primeiro caractere; pasta e nome sem extensão recebem só ` (n)` no fim), e nó novo. Com `fail`, ou quando o irmão é pasta → `name_conflict`.
6. Os ganchos de `OnVersionCreated`, na ordem em que foram registrados; erro de um gancho desfaz tudo.
7. `changes.Append` por último.

`updated_at` do nó muda só com nome, pai, versão atual, lixeira e restauração; tags e favoritos não mexem nele.

`ReleaseBlob`, numa transação: `LockBlob` (sem linha → `false`); `BlobIsReferenced` → `false`; cada verificação de `BlobInUse`, na ordem → a primeira que disser `true` encerra com `false`; senão `DeleteBlob`, `blobs.Delete` do conteúdo **antes** do commit (ainda com a linha travada) e commit. Um `PutFile` concorrente com o mesmo conteúdo fica parado em `UpsertBlob` até o commit e depois vê o conteúdo ausente: recebe `ErrBlobMissing` e põe o conteúdo de novo, em vez de apontar para um arquivo apagado.

`PruneVersions`: `ListPrunableVersions`, agrupa por arquivo; para cada arquivo, numa transação, `LockSpace`, `DeleteVersions` e `node_updated`; depois do commit, `ReleaseBlob` de cada hash que saiu.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/files/`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(files): add file versions, conflict policies and safe blob release"
```

---


### Task 10: Árvore e lixeira — renomear, mover, copiar, lixeira, restauração e purga

**Files:**
- Create: `server/internal/files/tree.go`, `server/internal/files/trash.go`
- Test: `server/internal/files/tree_test.go`, `server/internal/files/trash_test.go`

**Interfaces:**
- Consumes: Tasks 8 e 9 (`Authorize`, `CleanName`, `NameKey`, a regra de nome livre de `PutFileTx`, `OnVersionCreated`, `ReleaseBlob`); `changes.Append`, `changes.AppendMany` (Task 7); as consultas `ListAncestors`, `MoveNode`, `RenameNode`, `ListSubtree`, `TrashSubtree`, `RestoreTrashRoot`, `ListExpiredTrashRoots`, `ListBlobsOfNodes`, `DeleteNodes` (Task 8) e `ListUnreferencedBlobs` (Task 9).
- Produces:
  ```go
  package files

  // Added: PATCH /v1/nodes/{id}. name, parentID or both; the destination must be a live folder of
  // the same space. Appends node_moved when the parent changes, node_updated for a rename alone.
  // For a folder there is one entry, for the folder: consumers expand it (contract §4.6).
  func (s *Service) Update(ctx context.Context, p auth.Principal, nodeID uuid.UUID, name *string, parentID *uuid.UUID) (NodeView, error)

  // Added: POST /v1/nodes/{id}/copy. Copies a file (a new node whose version 1 shares the blob) or a
  // folder with its live content. name "" keeps the source name; onConflict is "rename" (default) or
  // "fail". Runs OnVersionCreated for every copied file and appends node_created for every new node.
  func (s *Service) Copy(ctx context.Context, p auth.Principal, nodeID, parentID uuid.UUID, name, onConflict string) (NodeView, error)

  // Added: DELETE /v1/nodes/{id}. The node and its live descendants go to the trash with it as their
  // trash root; node_trashed for each of them.
  func (s *Service) Trash(ctx context.Context, p auth.Principal, nodeID uuid.UUID) error
  // Added: POST /v1/nodes/{id}/restore. Only a trash root comes back, with what went with it. Never
  // fails on a clash: a taken name becomes "name (n)", and a parent that is gone or still in the
  // trash is replaced by the space root. node_restored for each node.
  func (s *Service) Restore(ctx context.Context, p auth.Principal, nodeID uuid.UUID) (NodeView, error)
  // Added: DELETE /v1/trash/{id}. Deletes a trash root and everything below it, then releases blobs.
  func (s *Service) Purge(ctx context.Context, p auth.Principal, nodeID uuid.UUID) error

  // PurgeExpired permanently removes nodes trashed before cutoff, at most limit trash roots per call,
  // and deletes blobs that no version references any more (also those an interrupted purge left
  // behind). purged counts nodes, descendants included. P02 part B schedules it.
  func (s *Service) PurgeExpired(ctx context.Context, cutoff time.Time, limit int) (purged int, err error)
  ```
  Códigos de erro novos: `cannot_modify_root`, `nothing_to_change`, `move_into_itself`, `copy_into_itself` (422); `not_trashed` e `trashed_with_parent` (409).

- [ ] **Step 1: Write the failing tests**

`server/internal/files/tree_test.go`:

```go
package files_test

func TestRenameAndMove(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	archive := f.folder(t, f.alice, f.aliceRoot, "Archive")
	file, _ := f.put(t, f.alice, docs, "a.txt", "a", "")
	f.put(t, f.alice, docs, "b.txt", "b", "")
	head := f.head(t)

	upper := "A.txt" // only the case changes: the node does not clash with itself
	if v, err := f.svc.Update(f.ctx, f.alice, file.ID, &upper, nil); err != nil || v.Name != "A.txt" {
		t.Errorf("case-only rename = %+v, %v", v, err)
	}
	taken := "B.TXT"
	if _, err := f.svc.Update(f.ctx, f.alice, file.ID, &taken, nil); codeOf(err) != "name_conflict" {
		t.Errorf("rename onto a sibling: %v", err)
	}
	if v, err := f.svc.Update(f.ctx, f.alice, file.ID, nil, &archive); err != nil || *v.ParentID != archive {
		t.Errorf("move = %+v, %v", v, err)
	}
	both := "c.txt"
	if v, err := f.svc.Update(f.ctx, f.alice, file.ID, &both, &docs); err != nil || *v.ParentID != docs || v.Name != "c.txt" {
		t.Errorf("move and rename = %+v, %v", v, err)
	}
	want := []string{op(changes.NodeUpdated, file.ID), op(changes.NodeMoved, file.ID), op(changes.NodeMoved, file.ID)}
	if got := f.opsAfter(t, head); !slices.Equal(got, want) {
		t.Errorf("change log = %v, want %v", got, want)
	}

	if _, err := f.svc.Update(f.ctx, f.alice, f.aliceRoot, &both, nil); codeOf(err) != "cannot_modify_root" {
		t.Errorf("rename the root: %v", err)
	}
	if _, err := f.svc.Update(f.ctx, f.alice, file.ID, nil, nil); codeOf(err) != "nothing_to_change" {
		t.Errorf("empty update: %v", err)
	}
	if _, err := f.svc.Update(f.ctx, f.alice, file.ID, nil, &f.bobRoot); kindOf(err) != apperr.NotFound {
		t.Errorf("move into another user's space: %v", err)
	}
	other, _ := f.put(t, f.alice, docs, "d.txt", "d", "")
	if _, err := f.svc.Update(f.ctx, f.alice, file.ID, nil, &other.ID); codeOf(err) != "not_a_folder" {
		t.Errorf("move into a file: %v", err)
	}
	if _, err := f.svc.Update(f.ctx, f.bob, file.ID, &both, nil); kindOf(err) != apperr.NotFound {
		t.Errorf("bob renames alice's file: %v", err)
	}
}

func TestMoveFolderIntoItselfIsRefused(t *testing.T) {
	f := newFixture(t)
	a := f.folder(t, f.alice, f.aliceRoot, "A")
	b := f.folder(t, f.alice, a, "B")
	c := f.folder(t, f.alice, b, "C")
	for _, dest := range []uuid.UUID{a, b, c} {
		if _, err := f.svc.Update(f.ctx, f.alice, a, nil, &dest); codeOf(err) != "move_into_itself" {
			t.Errorf("move A into %v: %v, want move_into_itself", dest, err)
		}
	}
}

func liveNames(t *testing.T, f *fixture, root uuid.UUID) []string {
	t.Helper()
	rows, err := f.st.Queries().ListSubtree(f.ctx, db.ListSubtreeParams{RootID: root, LiveOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
	}
	sort.Strings(names)
	return names
}

func TestCopyFileAndFolder(t *testing.T) {
	f := newFixture(t)
	src := f.folder(t, f.alice, f.aliceRoot, "Src")
	sub := f.folder(t, f.alice, src, "Sub")
	a, av := f.put(t, f.alice, src, "a.txt", "aaa", "")
	f.put(t, f.alice, sub, "b.txt", "bbb", "")
	old, _ := f.put(t, f.alice, src, "old.txt", "old", "")
	if err := f.svc.Trash(f.ctx, f.alice, old.ID); err != nil {
		t.Fatal(err)
	}
	dst := f.folder(t, f.alice, f.aliceRoot, "Dst")
	hooked := 0
	f.svc.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		hooked++
		return nil
	})
	head := f.head(t)

	cp, err := f.svc.Copy(f.ctx, f.alice, src, dst, "", "")
	if err != nil || cp.Name != "Src" || *cp.ParentID != dst || cp.ID == src {
		t.Fatalf("Copy folder = %+v, %v", cp, err)
	}
	if got := liveNames(t, f, cp.ID); !slices.Equal(got, []string{"Src", "Sub", "a.txt", "b.txt"}) {
		t.Errorf("copied tree = %v; trashed content must not be copied", got)
	}
	if hooked != 2 {
		t.Errorf("OnVersionCreated ran %d times, want 2 (one per copied file)", hooked)
	}
	if got := f.opsAfter(t, head); len(got) != 4 {
		t.Errorf("change log = %v, want four node_created", got)
	}

	fc, err := f.svc.Copy(f.ctx, f.alice, a.ID, src, "", "")
	if err != nil || fc.Name != "a (2).txt" {
		t.Fatalf("copy next to the source = %+v, %v; want a (2).txt", fc, err)
	}
	if cv, _ := f.svc.CurrentVersion(f.ctx, fc.ID); cv.BlobSHA256 != av.BlobSHA256 || cv.VersionNo != 1 {
		t.Errorf("copied version = %+v; want the same content as version 1", cv)
	}
	if named, err := f.svc.Copy(f.ctx, f.alice, a.ID, dst, "renamed.txt", ""); err != nil || named.Name != "renamed.txt" {
		t.Errorf("copy with a new name = %+v, %v", named, err)
	}
	if _, err := f.svc.Copy(f.ctx, f.alice, a.ID, src, "", "fail"); codeOf(err) != "name_conflict" {
		t.Errorf("on_conflict fail: %v", err)
	}
	if _, err := f.svc.Copy(f.ctx, f.alice, a.ID, src, "", "version"); codeOf(err) != "invalid_on_conflict" {
		t.Errorf("on_conflict version is not for copies: %v", err)
	}
	if _, err := f.svc.Copy(f.ctx, f.alice, src, sub, "", ""); codeOf(err) != "copy_into_itself" {
		t.Errorf("copy a folder into itself: %v", err)
	}
	if _, err := f.svc.Copy(f.ctx, f.alice, a.ID, f.bobRoot, "", ""); kindOf(err) != apperr.NotFound {
		t.Errorf("copy into another user's space: %v", err)
	}
	if _, err := f.svc.Copy(f.ctx, f.bob, a.ID, f.bobRoot, "", ""); kindOf(err) != apperr.NotFound {
		t.Errorf("bob copies alice's file: %v", err)
	}
}
```

`server/internal/files/trash_test.go`:

```go
package files_test

func TestTrashAndRestoreSubtree(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	a, _ := f.put(t, f.alice, docs, "a.txt", "a", "")
	head := f.head(t)

	if err := f.svc.Trash(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.svc.Node(f.ctx, a.ID); n.TrashedAt == nil {
		t.Error("a.txt must go to the trash with its folder")
	}
	want := []string{op(changes.NodeTrashed, docs), op(changes.NodeTrashed, a.ID)}
	got := f.opsAfter(t, head)
	sort.Strings(got)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Errorf("change log = %v, want %v (one entry per trashed node)", got, want)
	}

	f.folder(t, f.alice, f.aliceRoot, "docs") // the name is free while the old one is in the trash
	r, err := f.svc.Restore(f.ctx, f.alice, docs)
	if err != nil || r.Name != "Docs (2)" || *r.ParentID != f.aliceRoot || r.TrashedAt != nil {
		t.Fatalf("Restore over a reused name = %+v, %v; want Docs (2)", r, err)
	}
	if n, _ := f.svc.Node(f.ctx, a.ID); n.TrashedAt != nil {
		t.Error("a.txt must come back with its folder")
	}

	if _, err := f.svc.Restore(f.ctx, f.alice, docs); codeOf(err) != "not_trashed" {
		t.Errorf("restore a live node: %v", err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, f.aliceRoot); codeOf(err) != "cannot_modify_root" {
		t.Errorf("trash the root: %v", err)
	}
	if err := f.svc.Trash(f.ctx, f.bob, docs); kindOf(err) != apperr.NotFound {
		t.Errorf("bob trashes alice's folder: %v", err)
	}
}

func TestRestoreIntoRootWhenTheFolderIsStillTrashed(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	a, _ := f.put(t, f.alice, docs, "a.txt", "a", "")
	b, _ := f.put(t, f.alice, docs, "b.txt", "b", "")
	if err := f.svc.Trash(f.ctx, f.alice, a.ID); err != nil { // a goes first, on its own
		t.Fatal(err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, docs); err != nil { // then the folder, taking b with it
		t.Fatal(err)
	}
	if _, err := f.svc.Restore(f.ctx, f.alice, b.ID); codeOf(err) != "trashed_with_parent" {
		t.Errorf("restore b alone: %v, want trashed_with_parent", err)
	}
	r, err := f.svc.Restore(f.ctx, f.alice, a.ID)
	if err != nil || *r.ParentID != f.aliceRoot || r.Name != "a.txt" {
		t.Fatalf("restore a while Docs is in the trash = %+v, %v; want it in the root", r, err)
	}
	if _, err := f.svc.Restore(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.svc.Node(f.ctx, b.ID); n.TrashedAt != nil {
		t.Error("b must come back with Docs")
	}
	if n, _ := f.svc.Node(f.ctx, a.ID); *n.ParentID != f.aliceRoot {
		t.Error("a stays where it was restored")
	}
}

func TestPurgeKeepsBlobSharedWithLiveFile(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	dup, dv := f.put(t, f.alice, docs, "copy.txt", "same bytes", "")
	only, ov := f.put(t, f.alice, docs, "only.txt", "only here", "")
	keep, kv := f.put(t, f.alice, f.aliceRoot, "keep.txt", "same bytes", "")
	if dv.BlobSHA256 != kv.BlobSHA256 {
		t.Fatal("equal content must share one blob")
	}
	if err := f.svc.Purge(f.ctx, f.alice, docs); codeOf(err) != "not_trashed" {
		t.Errorf("purge a live folder: %v", err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Purge(f.ctx, f.bob, docs); kindOf(err) != apperr.NotFound {
		t.Errorf("bob purges alice's folder: %v", err)
	}
	head := f.head(t)
	if err := f.svc.Purge(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Node(f.ctx, dup.ID); kindOf(err) != apperr.NotFound {
		t.Errorf("copy.txt must be gone: %v", err)
	}
	if _, found, _ := f.blobs.Stat(f.ctx, ov.BlobSHA256); found {
		t.Error("content used only by the purged files must be deleted")
	}
	rc, err := f.blobs.Open(f.ctx, kv.BlobSHA256)
	if err != nil {
		t.Fatalf("content shared with keep.txt must stay: %v", err)
	}
	body, _ := io.ReadAll(rc)
	rc.Close()
	if string(body) != "same bytes" {
		t.Errorf("keep.txt content = %q", body)
	}
	got := f.opsAfter(t, head)
	sort.Strings(got)
	want := []string{op(changes.NodePurged, docs), op(changes.NodePurged, dup.ID), op(changes.NodePurged, only.ID)}
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Errorf("change log = %v, want %v", got, want)
	}
	if err := f.svc.Purge(f.ctx, f.alice, keep.ID); codeOf(err) != "not_trashed" {
		t.Errorf("purge a live file: %v", err)
	}
}

func TestPurgeExpired(t *testing.T) {
	f := newFixture(t)
	old := f.folder(t, f.alice, f.aliceRoot, "Old")
	f.put(t, f.alice, old, "1.txt", "1", "")
	f.put(t, f.alice, old, "2.txt", "2", "")
	lone, _ := f.put(t, f.alice, f.aliceRoot, "lone.txt", "lone", "")
	if err := f.svc.Trash(f.ctx, f.alice, old); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, lone.ID); err != nil {
		t.Fatal(err)
	}
	// Nothing was trashed more than an hour ago.
	if n, err := f.svc.PurgeExpired(f.ctx, time.Now().Add(-time.Hour), 10); err != nil || n != 0 {
		t.Errorf("PurgeExpired(an hour ago) = %d, %v; want 0", n, err)
	}
	// One trash root per call: the folder goes first (it was trashed first), with its two files.
	if n, err := f.svc.PurgeExpired(f.ctx, time.Now().Add(time.Hour), 1); err != nil || n != 3 {
		t.Errorf("first call = %d, %v; want the 3 nodes of Old", n, err)
	}
	if n, err := f.svc.PurgeExpired(f.ctx, time.Now().Add(time.Hour), 10); err != nil || n != 1 {
		t.Errorf("second call = %d, %v; want lone.txt", n, err)
	}
	if n, err := f.svc.PurgeExpired(f.ctx, time.Now().Add(time.Hour), 10); err != nil || n != 0 {
		t.Errorf("third call = %d, %v; want 0", n, err)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/files/`
Expected: FAIL de compilação (`Update`, `Copy`, `Trash`, `Restore`, `Purge` e `PurgeExpired` não existem).

- [ ] **Step 3: Implement `tree.go` and `trash.go`**

Conforme as interfaces, sempre com `LockSpace` no início e o log de mudanças no fim da transação. O que elas não fixam:

- `Update`: a raiz não muda (`cannot_modify_root`); sem nome nem pai → `nothing_to_change`; destino que é o próprio nó ou um descendente dele (o nó aparece em `ListAncestors(destino)`) → `move_into_itself`; destino arquivo → `not_a_folder`; destino de outro espaço ou que o usuário não vê → `node_not_found`. Um irmão vivo com a mesma `NameKey` no destino, que não seja o próprio nó, dá `name_conflict`: renomear só a caixa (`a.txt` → `A.txt`) é permitido.
- `Copy`: `ListSubtree(raiz, live_only = true)` dá a origem já em ordem pais-antes-dos-filhos; cada nó ganha um id novo e o mesmo nome (os nomes já eram únicos entre irmãos vivos); só o nó de cima pode colidir no destino, e aí vale a política. Arquivos copiados ganham `InsertVersion` número 1 com o blob, o tamanho, o MIME e a data no cliente da versão atual da origem, e passam pelos ganchos de `OnVersionCreated`. Copiar uma pasta para dentro dela mesma ou de um descendente → `copy_into_itself`. Política `version` não existe para cópia: `invalid_on_conflict`.
- `Trash`: `TrashSubtree` devolve os ids marcados; `AppendMany(node_trashed)` com eles.
- `Restore`: nó vivo → `not_trashed`; nó na lixeira que não é raiz de lixeira (`trash_root_id <> id`) → `trashed_with_parent`. O destino é o pai, se ele existe e está vivo; senão a raiz do espaço (e então `MoveNode`). Nome tomado no destino → `RenameNode` para o primeiro `nome (n)` livre, antes de `RestoreTrashRoot`.
- `Purge` e `PurgeExpired`: `ListSubtree(raiz, live_only = false)` (inclui o que foi para a lixeira antes, por conta própria, e que ficaria órfão), `ListBlobsOfNodes`, `DeleteNodes` (as versões, tags e favoritos saem em cascata) e `AppendMany(node_purged)`, numa transação; depois do commit, `ReleaseBlob` de cada hash. `PurgeExpired` processa `ListExpiredTrashRoots(cutoff, limit)` raiz a raiz e, no fim, solta até `limit` blobs de `ListUnreferencedBlobs` (sobras de uma purga interrompida entre o commit e a remoção do conteúdo).

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/files/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(files): add rename, move, copy, trash, restore and purge"
```

---


### Task 11: Listagens, visão de arquivo, tags e favoritos

**Files:**
- Create: `server/internal/store/migrations/00013_tags_favorites.sql`, `server/internal/store/queries/tags.sql`
- Create: `server/internal/files/listing.go`, `view.go`, `tags.go`, `cursor.go`
- Modify: `server/internal/files/types.go` (`NodeView.File`)
- Modify (gerado): `server/internal/store/db/`
- Test: `server/internal/files/listing_test.go`, `view_test.go`, `tags_test.go`

**Interfaces:**
- Consumes: Tasks 8 a 10; `auth.ContentSigner.Token` (Task 3); as consultas `ListChildren`, `ListTrash`, `ListAncestorsOfNodes` (Task 8) e `SetVersionMediaKind`, `SetVersionCategory` (Task 9).
- Produces:
  ```go
  package files

  // Page is one page of a listing; NextCursor is "" on the last page.
  type Page[T any] struct {
  	Items      []T
  	NextCursor string
  }

  // Added: GET /v1/nodes/{id}/children. Live children, folders first; sort is "name" (default),
  // "recent" (newest change first) or "size" (largest first); limit 1 to 200, 0 means 50.
  // Each file of the page carries its FileView in NodeView.File, from one Hydrate call for the
  // whole page, so a folder listing shows what a file list needs (media kind, favorite, tags, and
  // the pipeline of P02 part B and the analysis of P05, which Hydrate fills).
  func (s *Service) Children(ctx context.Context, p auth.Principal, folderID uuid.UUID, sort string, limit int, cursor string) (Page[NodeView], error)

  // NodeView (Task 8) gains:
  //	File *FileView // set only by Children, and only for files
  // Added: GET /v1/trash. Trash roots of the principal's spaces, most recently trashed first.
  func (s *Service) Trashed(ctx context.Context, p auth.Principal, limit int, cursor string) (Page[NodeView], error)

  // Added.
  type ListFilesParams struct {
  	SpaceID       *uuid.UUID // nil: every space of the principal
  	MediaKind     string     // "" for any; else document | image | audio | video | archive | code | data | other
  	Category      string     // "" for any; a taxonomy key
  	Tag           string     // "" for any; compared by NameKey
  	FavoritesOnly bool
  	Sort          string // recent (default) | name | size
  	Limit         int    // 1 to 200; 0 means 50
  	Cursor        string
  }

  // Added: GET /v1/files. Live files, no AI involved.
  func (s *Service) ListFiles(ctx context.Context, p auth.Principal, lp ListFilesParams) (Page[FileView], error)

  // FileView is the Go form of the contract's File schema. Later plans add optional fields
  // (P02 part B: pipeline; P05: analysis) and fill them in Hydrate.
  type FileView struct {
  	ID          uuid.UUID
  	SpaceID     uuid.UUID
  	ParentID    uuid.UUID
  	Name        string
  	Path        string // "/Documents/2023/contract.pdf"
  	Size        int64
  	MIME        string
  	SHA256      string
  	VersionID   uuid.UUID
  	VersionNo   int
  	ClientMTime *time.Time
  	MediaKind   *string // nil until probe (P02 part B) calls SetMediaKind
  	Category    *string // nil until analysis (P05) calls SetCategory
  	CreatedBy   uuid.UUID
  	CreatedAt   time.Time
  	UpdatedAt   time.Time
  	Favorite    bool  // of the principal
  	Tags        []Tag // visible tags, by NameKey; rejected AI tags are left out
  	ContentURL  string // "/v1/files/<id>/content?t=<token>" for the current version and the principal
  }

  // Hydrate turns node ids into API-ready file views, in the same order, dropping ids the
  // principal cannot read or that are trashed or gone.
  func (s *Service) Hydrate(ctx context.Context, p auth.Principal, nodeIDs []uuid.UUID) ([]FileView, error)
  // Added: GET /v1/files/{id}; apperr.NotFound "file_not_found" for anything Hydrate drops.
  func (s *Service) File(ctx context.Context, p auth.Principal, nodeID uuid.UUID) (FileView, error)

  // Added: PUT /v1/files/{id}/tags (semantics in the contract's description of the route).
  func (s *Service) SetFileTags(ctx context.Context, p auth.Principal, nodeID uuid.UUID, tags []Tag) (FileView, error)
  // SetAITags replaces the node's AI tags with names, skipping rejected ones and names the user already applied.
  func (s *Service) SetAITags(ctx context.Context, nodeID uuid.UUID, names []string) error
  func (s *Service) Tags(ctx context.Context, nodeID uuid.UUID) ([]Tag, error) // all of them, rejected included
  func (s *Service) TopTags(ctx context.Context, spaceID uuid.UUID, limit int) ([]string, error)

  // Added.
  type TagCount struct {
  	Name  string
  	Files int64 // live files carrying the tag
  }

  // Added: POST /v1/tags and GET /v1/tags. spaceID nil means the personal space.
  func (s *Service) CreateTag(ctx context.Context, p auth.Principal, spaceID *uuid.UUID, name string) (tc TagCount, created bool, err error)
  func (s *Service) ListTags(ctx context.Context, p auth.Principal, spaceID *uuid.UUID, prefix string, limit int, cursor string) (Page[TagCount], error)

  // Added: PUT and DELETE /v1/files/{id}/favorite. favorite_changed only when the state changes.
  func (s *Service) SetFavorite(ctx context.Context, p auth.Principal, nodeID uuid.UUID, on bool) error
  func (s *Service) FavoritedBy(ctx context.Context, nodeID uuid.UUID) ([]uuid.UUID, error)

  // Where the listing filters read media kind and category (contract §4.5). They are columns of the
  // version; nothing in this plan fills them. When the value changes, each appends
  // changes.NodeUpdated for the version's node in the same transaction, so the index (P06), which
  // only follows the change log, sees it; setting the value the version already has logs nothing.
  // An unknown version is apperr.NotFound "version_not_found".
  func (s *Service) SetMediaKind(ctx context.Context, versionID uuid.UUID, kind string) error
  func (s *Service) SetCategory(ctx context.Context, versionID uuid.UUID, category *string) error
  ```
  Códigos de erro novos: `invalid_sort`, `invalid_limit`, `invalid_cursor`, `invalid_media_kind`, `invalid_tag`, `too_many_tags`, `not_a_file` (422); `space_not_found` (404).

- [ ] **Step 1: Write the failing tests**

`server/internal/files/listing_test.go`:

```go
package files_test

// childNames walks every page of a folder listing, limit items at a time.
func childNames(t *testing.T, f *fixture, p auth.Principal, folder uuid.UUID, sort string, limit int) []string {
	t.Helper()
	var names []string
	cursor := ""
	for range 20 {
		page, err := f.svc.Children(f.ctx, p, folder, sort, limit, cursor)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range page.Items {
			names = append(names, n.Name)
		}
		if page.NextCursor == "" {
			return names
		}
		cursor = page.NextCursor
	}
	t.Fatal("more than 20 pages")
	return nil
}

func TestChildrenSortsAndPages(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "docs")
	f.folder(t, f.alice, docs, "zeta")
	f.folder(t, f.alice, docs, "Alpha")
	f.put(t, f.alice, docs, "b.txt", "12345", "")
	f.put(t, f.alice, docs, "A.txt", "123", "")
	f.put(t, f.alice, docs, "c.txt", "1234567", "")
	gone, _ := f.put(t, f.alice, docs, "gone.txt", "x", "")
	if err := f.svc.Trash(f.ctx, f.alice, gone.ID); err != nil {
		t.Fatal(err)
	}

	cases := map[string][]string{
		"name":   {"Alpha", "zeta", "A.txt", "b.txt", "c.txt"}, // folders first, then by name without case
		"recent": {"Alpha", "zeta", "c.txt", "A.txt", "b.txt"}, // newest change first
		"size":   {"zeta", "Alpha", "c.txt", "b.txt", "A.txt"}, // largest first; folders tie and keep id order
		"":       {"Alpha", "zeta", "A.txt", "b.txt", "c.txt"}, // name is the default
	}
	for sort, want := range cases {
		for _, limit := range []int{2, 50} {
			if got := childNames(t, f, f.alice, docs, sort, limit); !slices.Equal(got, want) {
				t.Errorf("sort %q, limit %d: %v, want %v", sort, limit, got, want)
			}
		}
	}

	if _, err := f.svc.Children(f.ctx, f.alice, docs, "weird", 10, ""); codeOf(err) != "invalid_sort" {
		t.Errorf("unknown sort: %v", err)
	}
	if _, err := f.svc.Children(f.ctx, f.alice, docs, "name", 201, ""); codeOf(err) != "invalid_limit" {
		t.Errorf("limit 201: %v", err)
	}
	if _, err := f.svc.Children(f.ctx, f.alice, docs, "name", 10, "not-a-cursor"); codeOf(err) != "invalid_cursor" {
		t.Errorf("bad cursor: %v", err)
	}
	if _, err := f.svc.Children(f.ctx, f.bob, docs, "name", 10, ""); kindOf(err) != apperr.NotFound {
		t.Errorf("bob lists alice's folder: %v", err)
	}
	file, _ := f.put(t, f.alice, docs, "d.txt", "d", "")
	if _, err := f.svc.Children(f.ctx, f.alice, file.ID, "name", 10, ""); codeOf(err) != "not_a_folder" {
		t.Errorf("children of a file: %v", err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Children(f.ctx, f.alice, docs, "name", 10, ""); kindOf(err) != apperr.NotFound {
		t.Errorf("children of a trashed folder: %v", err)
	}
}

// A folder listing carries, for each file, the view a file list shows, as Hydrate builds it.
func TestChildrenCarryFileViews(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "docs")
	sub := f.folder(t, f.alice, docs, "sub")
	a, av := f.put(t, f.alice, docs, "a.pdf", "%PDF-1.7 aaaa", "")
	if err := f.svc.SetMediaKind(f.ctx, av.ID, "document"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetFavorite(f.ctx, f.alice, a.ID, true); err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.Children(f.ctx, f.alice, docs, "name", 50, "")
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("children = %+v, %v", page.Items, err)
	}
	if folder := page.Items[0]; folder.ID != sub || folder.File != nil {
		t.Errorf("a folder carries no file view: %+v", folder)
	}
	got := page.Items[1].File
	if got == nil || got.ID != a.ID || got.VersionID != av.ID || got.Path != "/docs/a.pdf" || got.MediaKind == nil ||
		*got.MediaKind != "document" || !got.Favorite || got.ContentURL == "" {
		t.Fatalf("file view = %+v", got)
	}
	views, err := f.svc.Hydrate(f.ctx, f.alice, []uuid.UUID{a.ID})
	if err != nil || len(views) != 1 || got.Size != views[0].Size || got.SHA256 != views[0].SHA256 || got.Name != views[0].Name {
		t.Errorf("listing view %+v differs from Hydrate's %+v (%v)", *got, views, err)
	}
}

func TestTrashedListsWhatTheUserTrashedNewestFirst(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	f.put(t, f.alice, docs, "inside.txt", "i", "")
	b, _ := f.put(t, f.alice, f.aliceRoot, "b.txt", "b", "")
	if err := f.svc.Trash(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, b.ID); err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.Trashed(f.ctx, f.alice, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, n := range page.Items {
		names = append(names, n.Name)
		if n.TrashedAt == nil {
			t.Errorf("%s has no trashed_at", n.Name)
		}
	}
	if !slices.Equal(names, []string{"b.txt", "Docs"}) || page.NextCursor != "" {
		t.Errorf("trash = %v (next %q), want [b.txt Docs]: content of a trashed folder is not listed", names, page.NextCursor)
	}
	if page, _ := f.svc.Trashed(f.ctx, f.bob, 50, ""); len(page.Items) != 0 {
		t.Errorf("bob's trash = %+v", page.Items)
	}
}

func fileNames(t *testing.T, f *fixture, p auth.Principal, lp files.ListFilesParams) []string {
	t.Helper()
	var names []string
	for range 20 {
		page, err := f.svc.ListFiles(f.ctx, p, lp)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range page.Items {
			names = append(names, v.Name)
		}
		if page.NextCursor == "" {
			return names
		}
		lp.Cursor = page.NextCursor
	}
	t.Fatal("more than 20 pages")
	return nil
}

func TestListFilesFiltersAndSorts(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	a, av := f.put(t, f.alice, docs, "a.pdf", "%PDF-1.7 aaaa", "")                     // 13 bytes
	_, bv := f.put(t, f.alice, f.aliceRoot, "b.png", "\x89PNG\r\n\x1a\n bbbbbbbb", "") // 17 bytes
	c, _ := f.put(t, f.alice, f.aliceRoot, "c.txt", "c", "")                           // 1 byte
	f.put(t, f.bob, f.bobRoot, "bob.txt", "bob", "")
	gone, _ := f.put(t, f.alice, f.aliceRoot, "gone.txt", "g", "")
	if err := f.svc.Trash(f.ctx, f.alice, gone.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetMediaKind(f.ctx, bv.ID, "image"); err != nil {
		t.Fatal(err)
	}
	finance := "finance"
	if err := f.svc.SetCategory(f.ctx, av.ID, &finance); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetFavorite(f.ctx, f.alice, c.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, a.ID, []files.Tag{{Name: "Aluguel"}}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		lp   files.ListFilesParams
		want []string
	}{
		{"recent is the default", files.ListFilesParams{}, []string{"c.txt", "b.png", "a.pdf"}},
		{"by name, one per page", files.ListFilesParams{Sort: "name", Limit: 1}, []string{"a.pdf", "b.png", "c.txt"}},
		{"by size", files.ListFilesParams{Sort: "size", Limit: 2}, []string{"b.png", "a.pdf", "c.txt"}},
		{"media kind", files.ListFilesParams{MediaKind: "image"}, []string{"b.png"}},
		{"media kind nobody has yet", files.ListFilesParams{MediaKind: "video"}, nil},
		{"category", files.ListFilesParams{Category: "finance"}, []string{"a.pdf"}},
		{"tag, any case", files.ListFilesParams{Tag: "ALUGUEL"}, []string{"a.pdf"}},
		{"favorites", files.ListFilesParams{FavoritesOnly: true}, []string{"c.txt"}},
	}
	for _, tc := range cases {
		if got := fileNames(t, f, f.alice, tc.lp); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	if got := fileNames(t, f, f.bob, files.ListFilesParams{}); !slices.Equal(got, []string{"bob.txt"}) {
		t.Errorf("bob sees %v", got)
	}
	if _, err := f.svc.ListFiles(f.ctx, f.alice, files.ListFilesParams{MediaKind: "sound"}); codeOf(err) != "invalid_media_kind" {
		t.Errorf("unknown media kind: %v", err)
	}
	bobSpace, _ := f.svc.PersonalSpace(f.ctx, f.bob.UserID)
	if _, err := f.svc.ListFiles(f.ctx, f.alice, files.ListFilesParams{SpaceID: &bobSpace}); kindOf(err) != apperr.NotFound {
		t.Errorf("alice lists bob's space: %v", err)
	}
	if err := f.svc.SetMediaKind(f.ctx, bv.ID, "sound"); err == nil {
		t.Error("SetMediaKind must refuse a kind outside the list")
	}
}

// The index (P06) follows only the change log: media kind and category must reach it.
func TestSetMediaKindAndCategoryLogTheChange(t *testing.T) {
	f := newFixture(t)
	n, v := f.put(t, f.alice, f.aliceRoot, "a.pdf", "%PDF-1.7 aaaa", "")
	head := f.head(t)
	if err := f.svc.SetMediaKind(f.ctx, v.ID, "document"); err != nil {
		t.Fatal(err)
	}
	finance := "finance"
	if err := f.svc.SetCategory(f.ctx, v.ID, &finance); err != nil {
		t.Fatal(err)
	}
	if got, want := f.opsAfter(t, head), []string{op(changes.NodeUpdated, n.ID), op(changes.NodeUpdated, n.ID)}; !slices.Equal(got, want) {
		t.Fatalf("change log = %v, want %v", got, want)
	}
	head = f.head(t)
	if err := f.svc.SetMediaKind(f.ctx, v.ID, "document"); err != nil { // probe and analyze may run twice
		t.Fatal(err)
	}
	if err := f.svc.SetCategory(f.ctx, v.ID, &finance); err != nil {
		t.Fatal(err)
	}
	if got := f.opsAfter(t, head); len(got) != 0 {
		t.Errorf("setting the same values logged %v", got)
	}
	if err := f.svc.SetCategory(f.ctx, v.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.NodeUpdated, n.ID)}) {
		t.Errorf("clearing the category logged %v", got)
	}
	unknown := uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000f7")
	if err := f.svc.SetMediaKind(f.ctx, unknown, "image"); codeOf(err) != "version_not_found" {
		t.Errorf("SetMediaKind of an unknown version: %v", err)
	}
	if err := f.svc.SetCategory(f.ctx, unknown, &finance); codeOf(err) != "version_not_found" {
		t.Errorf("SetCategory of an unknown version: %v", err)
	}
}
```

`server/internal/files/view_test.go`:

```go
package files_test

func TestFileViewAndHydrate(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Documents")
	mtime := time.Date(2023, 3, 4, 5, 6, 7, 0, time.UTC)
	sha, size, _ := f.blobs.Put(f.ctx, strings.NewReader("%PDF-1.7 contract"))
	a, av, err := f.svc.PutFile(f.ctx, files.PutFileParams{
		ParentID: docs, Name: "contract.pdf", BlobSHA256: sha, Size: size, ClientMTime: &mtime, CreatedBy: f.alice.UserID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetFavorite(f.ctx, f.alice, a.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, a.ID, []files.Tag{{Name: "Aluguel"}, {Name: "2023"}}); err != nil {
		t.Fatal(err)
	}

	v, err := f.svc.File(f.ctx, f.alice, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != "contract.pdf" || v.Path != "/Documents/contract.pdf" || v.ParentID != docs || v.Size != size ||
		v.MIME != "application/pdf" || v.SHA256 != sha || v.VersionID != av.ID || v.VersionNo != 1 ||
		!v.ClientMTime.Equal(mtime) || v.MediaKind != nil || v.Category != nil || !v.Favorite || v.CreatedBy != f.alice.UserID {
		t.Errorf("view = %+v", v)
	}
	wantTags := []files.Tag{{Name: "2023", Source: "user"}, {Name: "Aluguel", Source: "user"}}
	if !slices.Equal(v.Tags, wantTags) {
		t.Errorf("tags = %+v, want %+v", v.Tags, wantTags)
	}
	prefix := "/v1/files/" + a.ID.String() + "/content?t="
	if !strings.HasPrefix(v.ContentURL, prefix) {
		t.Fatalf("content URL = %q, want prefix %q", v.ContentURL, prefix)
	}
	p, version, err := f.signer.CallerForContent(httptest.NewRequest("GET", v.ContentURL, nil), a.ID)
	if err != nil || p.UserID != f.alice.UserID || version != av.ID {
		t.Errorf("the content URL token gives %+v, %v, %v", p, version, err)
	}

	b, _ := f.put(t, f.alice, f.aliceRoot, "b.txt", "b", "")
	bobs, _ := f.put(t, f.bob, f.bobRoot, "bob.txt", "bob", "")
	gone, _ := f.put(t, f.alice, f.aliceRoot, "gone.txt", "g", "")
	if err := f.svc.Trash(f.ctx, f.alice, gone.ID); err != nil {
		t.Fatal(err)
	}
	views, err := f.svc.Hydrate(f.ctx, f.alice, []uuid.UUID{b.ID, bobs.ID, a.ID, uuid.New(), gone.ID, docs})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, v := range views {
		names = append(names, v.Name)
	}
	if !slices.Equal(names, []string{"b.txt", "contract.pdf"}) {
		t.Errorf("Hydrate = %v; want the input order, without other users' files, trashed or unknown ids and folders", names)
	}
	if bv, _ := f.svc.File(f.ctx, f.bob, bobs.ID); bv.Favorite {
		t.Error("favorite is per user")
	}
	for _, id := range []uuid.UUID{docs, gone.ID, bobs.ID} {
		if _, err := f.svc.File(f.ctx, f.alice, id); codeOf(err) != "file_not_found" || kindOf(err) != apperr.NotFound {
			t.Errorf("File(%v) = %v, want not_found file_not_found", id, err)
		}
	}
}
```

`server/internal/files/tags_test.go`:

```go
package files_test

func TestSetFileTagsConfirmsRejectsAndKeepsAITags(t *testing.T) {
	f := newFixture(t)
	n, _ := f.put(t, f.alice, f.aliceRoot, "lease.pdf", "x", "")
	if err := f.svc.SetAITags(f.ctx, n.ID, []string{"Rent", "Contract", "2023"}); err != nil {
		t.Fatal(err)
	}
	head := f.head(t)

	// The user keeps Rent as the AI's, confirms contract, removes 2023 and adds Home.
	v, err := f.svc.SetFileTags(f.ctx, f.alice, n.ID, []files.Tag{{Name: "Rent", Source: "ai"}, {Name: "contract"}, {Name: "Home"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []files.Tag{{Name: "Contract", Source: "user"}, {Name: "Home", Source: "user"}, {Name: "Rent", Source: "ai"}}
	if !slices.Equal(v.Tags, want) {
		t.Errorf("visible tags = %+v, want %+v (the catalogue keeps its first spelling)", v.Tags, want)
	}
	all, _ := f.svc.Tags(f.ctx, n.ID)
	if !slices.Contains(all, files.Tag{Name: "2023", Source: "ai", Rejected: true}) {
		t.Errorf("all tags = %+v; the removed AI tag must stay as rejected", all)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.TagsChanged, n.ID)}) {
		t.Errorf("change log = %v", got)
	}

	// Re-analysis: 2023 stays rejected, Home stays the user's, Rent is dropped, Lease is new.
	if err := f.svc.SetAITags(f.ctx, n.ID, []string{"2023", "Lease", "home"}); err != nil {
		t.Fatal(err)
	}
	v, _ = f.svc.File(f.ctx, f.alice, n.ID)
	want = []files.Tag{{Name: "Contract", Source: "user"}, {Name: "Home", Source: "user"}, {Name: "Lease", Source: "ai"}}
	if !slices.Equal(v.Tags, want) {
		t.Errorf("after re-analysis = %+v, want %+v", v.Tags, want)
	}

	// A tag sent as "ai" that the AI never applied becomes the user's.
	v, err = f.svc.SetFileTags(f.ctx, f.alice, n.ID, []files.Tag{{Name: "Invented", Source: "ai"}})
	if err != nil || !slices.Equal(v.Tags, []files.Tag{{Name: "Invented", Source: "user"}}) {
		t.Errorf("tags = %+v, %v", v.Tags, err)
	}

	if _, err := f.svc.SetFileTags(f.ctx, f.alice, n.ID, []files.Tag{{Name: " "}}); codeOf(err) != "invalid_tag" {
		t.Errorf("blank tag: %v", err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, n.ID, []files.Tag{{Name: strings.Repeat("x", 65)}}); codeOf(err) != "invalid_tag" {
		t.Errorf("65-character tag: %v", err)
	}
	many := make([]files.Tag, 51)
	for i := range many {
		many[i] = files.Tag{Name: strings.Repeat("t", i+1)}
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, n.ID, many); codeOf(err) != "too_many_tags" {
		t.Errorf("51 tags: %v", err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.bob, n.ID, nil); kindOf(err) != apperr.NotFound {
		t.Errorf("bob tags alice's file: %v", err)
	}
}

func TestTagCatalogue(t *testing.T) {
	f := newFixture(t)
	a, _ := f.put(t, f.alice, f.aliceRoot, "a.txt", "a", "")
	b, _ := f.put(t, f.alice, f.aliceRoot, "b.txt", "b", "")
	tc, created, err := f.svc.CreateTag(f.ctx, f.alice, nil, "Aluguel")
	if err != nil || !created || tc != (files.TagCount{Name: "Aluguel", Files: 0}) {
		t.Errorf("CreateTag = %+v, %v, %v", tc, created, err)
	}
	if tc, created, err := f.svc.CreateTag(f.ctx, f.alice, nil, "ALUGUEL"); err != nil || created || tc.Name != "Aluguel" {
		t.Errorf("same tag again = %+v, %v, %v", tc, created, err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, a.ID, []files.Tag{{Name: "aluguel"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, b.ID, []files.Tag{{Name: "Aluguel"}, {Name: "Casa"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, b.ID); err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.ListTags(f.ctx, f.alice, nil, "", 50, "")
	want := []files.TagCount{{Name: "Aluguel", Files: 1}, {Name: "Casa", Files: 0}}
	if err != nil || !slices.Equal(page.Items, want) {
		t.Errorf("ListTags = %+v, %v; want %+v (trashed files do not count)", page.Items, err, want)
	}
	if page, _ := f.svc.ListTags(f.ctx, f.alice, nil, "c", 50, ""); len(page.Items) != 1 || page.Items[0].Name != "Casa" {
		t.Errorf("prefix c = %+v", page.Items)
	}
	if page, _ := f.svc.ListTags(f.ctx, f.alice, nil, "%", 50, ""); len(page.Items) != 0 {
		t.Errorf("a %% prefix must match literally: %+v", page.Items)
	}
	if page, _ := f.svc.ListTags(f.ctx, f.bob, nil, "", 50, ""); len(page.Items) != 0 {
		t.Errorf("bob's catalogue = %+v", page.Items)
	}
	if top, err := f.svc.TopTags(f.ctx, mustSpace(t, f), 1); err != nil || !slices.Equal(top, []string{"Aluguel"}) {
		t.Errorf("TopTags = %v, %v", top, err)
	}
}

func mustSpace(t *testing.T, f *fixture) uuid.UUID {
	t.Helper()
	id, err := f.svc.PersonalSpace(f.ctx, f.alice.UserID)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestFavorites(t *testing.T) {
	f := newFixture(t)
	a, _ := f.put(t, f.alice, f.aliceRoot, "a.txt", "a", "")
	head := f.head(t)
	for range 2 {
		if err := f.svc.SetFavorite(f.ctx, f.alice, a.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	if by, _ := f.svc.FavoritedBy(f.ctx, a.ID); !slices.Equal(by, []uuid.UUID{f.alice.UserID}) {
		t.Errorf("FavoritedBy = %v", by)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.FavoriteChanged, a.ID)}) {
		t.Errorf("change log = %v; marking twice changes once", got)
	}
	if err := f.svc.SetFavorite(f.ctx, f.bob, a.ID, true); kindOf(err) != apperr.NotFound {
		t.Errorf("bob: %v", err)
	}
	if err := f.svc.SetFavorite(f.ctx, f.alice, f.aliceRoot, true); codeOf(err) != "not_a_file" {
		t.Errorf("a folder: %v", err)
	}
	if err := f.svc.SetFavorite(f.ctx, f.alice, a.ID, false); err != nil {
		t.Fatal(err)
	}
	if by, _ := f.svc.FavoritedBy(f.ctx, a.ID); len(by) != 0 {
		t.Errorf("after removing: %v", by)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/files/`
Expected: FAIL de compilação (`Children`, `ListFiles`, `FileView`, `SetFileTags` e os demais não existem).

- [ ] **Step 3: Migração e consultas**

`server/internal/store/migrations/00013_tags_favorites.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE tags (
    id              uuid PRIMARY KEY,
    space_id        uuid NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    name            text NOT NULL,
    normalized_name text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (space_id, normalized_name)
);

CREATE TABLE node_tags (
    node_id    uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    tag_id     uuid NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    source     text NOT NULL CHECK (source IN ('user', 'ai')),
    -- An AI tag the user removed. The row stays so that re-analysis does not apply it again.
    rejected   boolean NOT NULL DEFAULT false,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (node_id, tag_id),
    CHECK (NOT rejected OR source = 'ai')
);
CREATE INDEX node_tags_tag_id_idx ON node_tags (tag_id);

CREATE TABLE favorites (
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    node_id    uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, node_id)
);
CREATE INDEX favorites_node_id_idx ON favorites (node_id);

-- +goose Down
DROP TABLE favorites;
DROP TABLE node_tags;
DROP TABLE tags;
```

`server/internal/store/queries/tags.sql` (traz `GetFileRows` e `ListFiles`, que também leem tags e favoritos):

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: UpsertTag :one
INSERT INTO tags (id, space_id, name, normalized_name) VALUES ($1, $2, $3, $4)
ON CONFLICT (space_id, normalized_name) DO UPDATE SET name = tags.name
RETURNING id, name, (xmax = 0)::boolean AS created;

-- name: ListNodeTags :many
SELECT t.id AS tag_id, t.name, t.normalized_name, nt.source, nt.rejected
FROM node_tags nt JOIN tags t ON t.id = nt.tag_id
WHERE nt.node_id = $1
ORDER BY t.normalized_name;

-- name: ListTagsOfNodes :many
-- Visible (not rejected) tags of several nodes, for file views.
SELECT nt.node_id, t.name, nt.source
FROM node_tags nt JOIN tags t ON t.id = nt.tag_id
WHERE nt.node_id = ANY(sqlc.arg(node_ids)::uuid[]) AND NOT nt.rejected
ORDER BY nt.node_id, t.normalized_name;

-- name: UpsertNodeTag :exec
INSERT INTO node_tags (node_id, tag_id, source) VALUES ($1, $2, $3)
ON CONFLICT (node_id, tag_id) DO UPDATE SET source = EXCLUDED.source, rejected = false, updated_at = now();

-- name: RejectNodeTag :exec
UPDATE node_tags SET rejected = true, updated_at = now() WHERE node_id = $1 AND tag_id = $2 AND source = 'ai';

-- name: DeleteNodeTag :exec
DELETE FROM node_tags WHERE node_id = $1 AND tag_id = $2;

-- name: ListTagCounts :many
-- The tag catalogue of a space with the number of live files carrying each tag.
SELECT t.name, t.normalized_name,
       (SELECT count(*) FROM node_tags nt JOIN nodes n ON n.id = nt.node_id
        WHERE nt.tag_id = t.id AND NOT nt.rejected AND n.trashed_at IS NULL)::bigint AS files
FROM tags t
WHERE t.space_id = sqlc.arg(space_id)
  AND t.normalized_name LIKE sqlc.arg(name_prefix)::text || '%'
  AND t.normalized_name > sqlc.arg(after_name)::text
ORDER BY t.normalized_name
LIMIT sqlc.arg(page_limit);

-- name: TopTags :many
SELECT t.name FROM tags t
JOIN node_tags nt ON nt.tag_id = t.id AND NOT nt.rejected
JOIN nodes n ON n.id = nt.node_id AND n.trashed_at IS NULL
WHERE t.space_id = $1
GROUP BY t.id, t.name, t.normalized_name
ORDER BY count(*) DESC, t.normalized_name
LIMIT $2;

-- name: AddFavorite :execrows
INSERT INTO favorites (user_id, node_id) VALUES ($1, $2) ON CONFLICT DO NOTHING;

-- name: RemoveFavorite :execrows
DELETE FROM favorites WHERE user_id = $1 AND node_id = $2;

-- name: ListFavoritedBy :many
SELECT user_id FROM favorites WHERE node_id = $1 ORDER BY user_id;

-- name: ListFavoritesAmong :many
SELECT node_id FROM favorites WHERE user_id = $1 AND node_id = ANY(sqlc.arg(node_ids)::uuid[]);

-- name: GetFileRows :many
-- Live files among the given ids that sit in one of the given spaces, with their current version.
SELECT n.id, n.space_id, n.parent_id, n.name, n.created_by, n.created_at, n.updated_at,
       v.id AS version_id, v.version_no, v.blob_sha256, v.size, v.mime, v.client_mtime, v.media_kind, v.category
FROM nodes n
JOIN file_versions v ON v.id = n.current_version_id
WHERE n.id = ANY(sqlc.arg(node_ids)::uuid[]) AND n.space_id = ANY(sqlc.arg(space_ids)::uuid[])
  AND n.kind = 'file' AND n.trashed_at IS NULL;

-- name: ListFiles :many
-- Live files of the given spaces with optional filters. sort is 'recent', 'name' or 'size'; as in
-- ListChildren the key columns make every order ascending.
WITH listed AS (
    SELECT n.id,
           (CASE WHEN sqlc.arg(sort)::text = 'name' THEN n.normalized_name ELSE '' END)::text AS k_text,
           (CASE sqlc.arg(sort)::text
                WHEN 'recent' THEN -(extract(epoch FROM n.updated_at) * 1000000)::bigint
                WHEN 'size' THEN -v.size
                ELSE 0 END)::bigint AS k_num
    FROM nodes n
    JOIN file_versions v ON v.id = n.current_version_id
    WHERE n.space_id = ANY(sqlc.arg(space_ids)::uuid[]) AND n.kind = 'file' AND n.trashed_at IS NULL
      AND (sqlc.narg(media_kind)::text IS NULL OR v.media_kind = sqlc.narg(media_kind))
      AND (sqlc.narg(category)::text IS NULL OR v.category = sqlc.narg(category))
      AND (sqlc.narg(tag)::text IS NULL OR EXISTS (
            SELECT 1 FROM node_tags nt JOIN tags t ON t.id = nt.tag_id
            WHERE nt.node_id = n.id AND NOT nt.rejected AND t.normalized_name = sqlc.narg(tag)))
      AND (NOT sqlc.arg(favorites_only)::boolean OR EXISTS (
            SELECT 1 FROM favorites f WHERE f.node_id = n.id AND f.user_id = sqlc.arg(user_id)))
)
SELECT id, k_text, k_num FROM listed
WHERE NOT sqlc.arg(has_cursor)::boolean
   OR (k_text, k_num, id) > (sqlc.arg(cursor_text)::text, sqlc.arg(cursor_num)::bigint, sqlc.arg(cursor_id)::uuid)
ORDER BY k_text, k_num, id
LIMIT sqlc.arg(page_limit);
```

Run: `make server-generate`
Expected: `server/internal/store/db/tags.sql.go` com `UpsertTag`, `ListNodeTags`, `ListTagsOfNodes`, `ListTagCounts`, `TopTags`, `AddFavorite`, `GetFileRows`, `ListFiles` e as demais.

- [ ] **Step 4: Implement `cursor.go`, `listing.go`, `view.go` and `tags.go`**

Conforme as interfaces. O que elas não fixam:

- Cursor: `base64.RawURLEncoding` de um JSON com a ordenação e as chaves da última linha (`k_kind`, `k_text`, `k_num`, `id` nas listagens de nós e arquivos; `trashed_at` e `id` na lixeira; o nome normalizado nas tags). Cursor ilegível, ou de outra ordenação, → `invalid_cursor`. Cada página busca `limit + 1` linhas para saber se há próxima.
- `ListFiles` com `SpaceID` de um espaço do qual o usuário não é membro → `space_not_found`; `MediaKind` fora da lista → `invalid_media_kind`; `Tag` passa por `NameKey`; os parâmetros vazios viram `NULL` (`sqlc.narg`).
- `Hydrate`: `AccessibleSpaces` do principal, `GetFileRows`, `ListTagsOfNodes`, `ListFavoritesAmong` e `ListAncestorsOfNodes` (uma consulta de cada para a página inteira); o caminho é `"/" + nomes dos ancestrais sem a raiz + nome`; `ContentURL` usa `signer.Token(p.UserID, nodeID, versionID)` com `url.QueryEscape` no token.
- `Children`: depois de montar a página, uma chamada a `Hydrate` com os ids dos filhos que são arquivos, na ordem da página, e cada arquivo recebe `File = &view`. É o mesmo caminho de `GET /v1/files/{id}`, então o que os planos seguintes acrescentam a `Hydrate` (o `pipeline` do P02 parte B, a `analysis` do P05) chega à listagem sem mudança aqui. `Trashed` e `View` não preenchem `File`.
- Tag: `TrimSpace`, NFC, de 1 a 64 caracteres, sem caractere de controle (`invalid_tag`); no máximo 50 por arquivo (`too_many_tags`); nomes repetidos (mesma `NameKey`) contam uma vez. O catálogo guarda a primeira grafia (`UpsertTag` não troca o nome).
- `SetFileTags`, numa transação com `LockSpace`: para cada tag pedida, `UpsertTag`; se o arquivo já tem essa tag como `ai` não rejeitada e ela veio com `source: ai`, fica `ai`; senão vira `user` (`UpsertNodeTag`). Das tags que o arquivo tinha e não vieram: `ai` não rejeitada → `RejectNodeTag`; `user` → `DeleteNodeTag`; `ai` rejeitada → fica. Grava `tags_changed`.
- `SetAITags`: nomes inválidos são ignorados (a saída de um modelo não derruba a análise); tag rejeitada ou do usuário fica como está; tag `ai` que não veio mais → `DeleteNodeTag` (não é rejeição: foi a IA que mudou de ideia); `tags_changed` só se algo mudou.
- Prefixo de `ListTags`: `NameKey` e escape de `\`, `%` e `_` antes do `LIKE`.
- `SetMediaKind` com tipo fora da lista devolve erro (não é rota da API). `SetMediaKind` e `SetCategory` rodam em `InTx`: `SetVersionMediaKind`/`SetVersionCategory` (Task 9); `pgx.ErrNoRows` → `version_not_found`; com `Changed`, `changes.Append(ctx, tx, row.SpaceID, row.NodeID, changes.NodeUpdated)` como último passo. Não travam o espaço: não mudam a árvore, e o `Append` já ordena o log.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/files/`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(files): add listings, file views, tags and favorites"
```

---


### Task 12: API de espaços, pastas, nós e lixeira

**Files:**
- Modify: `api/openapi.yaml`
- Create: `server/internal/httpapi/nodes.go`
- Modify: `server/internal/httpapi/api.go`, `server/internal/httpapi/server.go`, `server/internal/cli/wire.go`
- Modify (gerado): `server/internal/httpapi/gen/api.gen.go`
- Test: `server/internal/httpapi/testenv_test.go` (acréscimos), `server/internal/httpapi/nodes_test.go`, `server/internal/httpapi/contract_test.go`

**Interfaces:**
- Consumes: `files.Service` com `Spaces`, `View`, `CreateFolder`, `Update`, `Copy`, `Trash`, `Restore`, `Purge`, `Children`, `Trashed` e os tipos `NodeView`, `Space`, `Page` (Tasks 8 a 11); `blob.NewFS` (Task 6); `auth.NewContentSigner` (Task 3); `pageLimit`, `newTestEnv`, `decode`, `problemCode`, `checked` (Task 5).
- Produces:
  ```go
  package httpapi

  // New fields of Deps:
  	Files   *files.Service
  	Content *auth.ContentSigner // used by the content route (Task 14)
  	Blobs   blob.Store          // used by the content route (Task 14)

  // Nodes serves /v1/spaces, /v1/folders, /v1/nodes/* and /v1/trash.
  type Nodes struct{ Svc *files.Service }

  type API struct {
  	System
  	Auth
  	Admin
  	Nodes
  }
  ```
  ```go
  package cli

  // New fields of app, built in newApp: blobs at <SFM_DATA_DIR>/blobs, the content signer with
  // SFM_CONTENT_URL_TTL, and the file service, registered with auth.OnUserCreated.
  	blobs   *blob.FS
  	content *auth.ContentSigner
  	files   *files.Service
  ```
  Comportamento: `Node.size` e `Node.mime` vêm de `NodeView`; `ancestors` só em `GET /v1/nodes/{id}`. `parent_id` mal formado no corpo é erro do decodificador gerado (400 `bad_request`); um `{id}` que não é UUID também.

- [ ] **Step 1: Write the failing tests**

Em `server/internal/httpapi/testenv_test.go`: acrescente à struct `testEnv` os campos

```go
	blobs  *blob.FS
	files  *files.Service
	signer *auth.ContentSigner // the one Deps.Content gets (Task 14 signs tokens with it)
```

em `newTestEnv`, logo antes do laço `for _, o := range opts {`:

```go
	dataDir := t.TempDir()
	if e.blobs, err = blob.NewFS(filepath.Join(dataDir, "blobs")); err != nil {
		t.Fatal(err)
	}
	signer := auth.NewContentSigner(kr, 6*time.Hour)
	e.signer = signer
	e.files = files.NewService(st, e.blobs, signer)
	e.auth.OnUserCreated(e.files.CreatePersonalSpaceTx)
	d.Files, d.Content, d.Blobs = e.files, signer, e.blobs
```

e ao fim do arquivo:

```go
// root returns the root folder of the user's personal space.
func (e *testEnv) root(token string) uuid.UUID {
	e.t.Helper()
	page := decode[gen.SpacePage](e.t, e.call("GET", "/v1/spaces", token, nil), http.StatusOK)
	return page.Items[0].RootId
}

// mkdir creates a folder through the API and returns its id.
func (e *testEnv) mkdir(token string, parent uuid.UUID, name string) uuid.UUID {
	e.t.Helper()
	n := decode[gen.Node](e.t, e.call("POST", "/v1/folders", token, map[string]any{"parent_id": parent, "name": name}), http.StatusCreated)
	return n.Id
}

// putFile stores content and files it under parent for owner, as an upload would.
func (e *testEnv) putFile(owner, parent uuid.UUID, name, content string) uuid.UUID {
	e.t.Helper()
	sha, size, err := e.blobs.Put(context.Background(), bytes.NewReader([]byte(content)))
	if err != nil {
		e.t.Fatal(err)
	}
	n, _, err := e.files.PutFile(context.Background(), files.PutFileParams{
		ParentID: parent, Name: name, BlobSHA256: sha, Size: size, CreatedBy: owner,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return n.ID
}
```

`server/internal/httpapi/nodes_test.go`:

```go
package httpapi_test

func TestSpacesAndFolders(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	spaces := decode[gen.SpacePage](t, e.call("GET", "/v1/spaces", a.AccessToken, nil), 200)
	if len(spaces.Items) != 1 || spaces.Items[0].Kind != gen.Personal || spaces.Items[0].Role != gen.Owner ||
		spaces.Items[0].MetadataLanguage != "pt-BR" || spaces.NextCursor != nil {
		t.Fatalf("spaces = %+v", spaces)
	}
	root := spaces.Items[0].RootId
	docs := decode[gen.Node](t, e.call("POST", "/v1/folders", a.AccessToken, map[string]any{"parent_id": root, "name": "Docs"}), 201)
	if docs.Kind != gen.NodeKindFolder || docs.Name != "Docs" || *docs.ParentId != root || docs.Ancestors != nil || docs.TrashedAt != nil {
		t.Errorf("created = %+v", docs)
	}
	if code := problemCode(t, e.call("POST", "/v1/folders", a.AccessToken, map[string]any{"parent_id": root, "name": "DOCS"}), 409); code != "name_conflict" {
		t.Errorf("same name: code %q", code)
	}
	if code := problemCode(t, e.call("POST", "/v1/folders", a.AccessToken, map[string]any{"parent_id": root, "name": ".."}), 422); code != "invalid_name" {
		t.Errorf("name ..: code %q", code)
	}
	got := decode[gen.Node](t, e.call("GET", "/v1/nodes/"+docs.Id.String(), a.AccessToken, nil), 200)
	if got.Ancestors == nil || len(*got.Ancestors) != 1 || (*got.Ancestors)[0].Id != root {
		t.Errorf("GET node ancestors = %+v", got.Ancestors)
	}
	bob := e.addUser(a.AccessToken, "bob@example.com")
	if code := problemCode(t, e.call("GET", "/v1/nodes/"+docs.Id.String(), bob.AccessToken, nil), 404); code != "node_not_found" {
		t.Errorf("another user's folder: code %q", code)
	}
	if code := problemCode(t, e.call("GET", "/v1/nodes/not-a-uuid", a.AccessToken, nil), 400); code != "bad_request" {
		t.Errorf("malformed id: code %q", code)
	}
}

func childNames(t *testing.T, e *testEnv, token string, folder uuid.UUID, query string) ([]string, *string) {
	t.Helper()
	page := decode[gen.NodePage](t, e.call("GET", "/v1/nodes/"+folder.String()+"/children?"+query, token, nil), 200)
	var names []string
	for _, n := range page.Items {
		names = append(names, n.Name)
	}
	return names, page.NextCursor
}

func TestChildrenRoute(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	root := e.root(a.AccessToken)
	for _, n := range []string{"b", "a", "c"} {
		e.mkdir(a.AccessToken, root, n)
	}
	names, next := childNames(t, e, a.AccessToken, root, "limit=2")
	if !slices.Equal(names, []string{"a", "b"}) || next == nil {
		t.Fatalf("first page = %v, next %v", names, next)
	}
	names, next = childNames(t, e, a.AccessToken, root, "limit=2&cursor="+url.QueryEscape(*next))
	if !slices.Equal(names, []string{"c"}) || next != nil {
		t.Errorf("second page = %v, next %v", names, next)
	}
	if names, _ := childNames(t, e, a.AccessToken, root, "sort=recent"); !slices.Equal(names, []string{"c", "a", "b"}) {
		t.Errorf("recent = %v", names)
	}
	if code := problemCode(t, e.call("GET", "/v1/nodes/"+root.String()+"/children?sort=weird", a.AccessToken, nil), 422); code != "invalid_sort" {
		t.Errorf("unknown sort: code %q", code)
	}
	if code := problemCode(t, e.call("GET", "/v1/nodes/"+root.String()+"/children?limit=0", a.AccessToken, nil), 422); code != "invalid_limit" {
		t.Errorf("limit 0: code %q", code)
	}
}

func TestRenameMoveCopyTrashRestorePurgeRoutes(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	tok := a.AccessToken
	root := e.root(tok)
	docs := e.mkdir(tok, root, "Docs")
	archive := e.mkdir(tok, root, "Archive")

	if n := decode[gen.Node](t, e.call("PATCH", "/v1/nodes/"+docs.String(), tok, map[string]any{"name": "Documents"}), 200); n.Name != "Documents" {
		t.Errorf("rename = %+v", n)
	}
	if n := decode[gen.Node](t, e.call("PATCH", "/v1/nodes/"+docs.String(), tok, map[string]any{"parent_id": archive}), 200); *n.ParentId != archive {
		t.Errorf("move = %+v", n)
	}
	if code := problemCode(t, e.call("PATCH", "/v1/nodes/"+docs.String(), tok, map[string]any{}), 422); code != "nothing_to_change" {
		t.Errorf("empty patch: code %q", code)
	}
	if code := problemCode(t, e.call("PATCH", "/v1/nodes/"+archive.String(), tok, map[string]any{"parent_id": docs}), 422); code != "move_into_itself" {
		t.Errorf("move into a descendant: code %q", code)
	}

	cp := decode[gen.Node](t, e.call("POST", "/v1/nodes/"+docs.String()+"/copy", tok, map[string]any{"parent_id": root}), 201)
	if cp.Name != "Documents" || cp.Id == docs {
		t.Errorf("copy = %+v", cp)
	}
	if cp2 := decode[gen.Node](t, e.call("POST", "/v1/nodes/"+docs.String()+"/copy", tok, map[string]any{"parent_id": root}), 201); cp2.Name != "Documents (2)" {
		t.Errorf("second copy = %q, want Documents (2)", cp2.Name)
	}
	if code := problemCode(t, e.call("POST", "/v1/nodes/"+docs.String()+"/copy", tok, map[string]any{"parent_id": root, "on_conflict": "fail"}), 409); code != "name_conflict" {
		t.Errorf("copy with fail: code %q", code)
	}

	if rec := e.call("DELETE", "/v1/nodes/"+cp.Id.String(), tok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("trash = %d", rec.Code)
	}
	trash := decode[gen.NodePage](t, e.call("GET", "/v1/trash", tok, nil), 200)
	if len(trash.Items) != 1 || trash.Items[0].Id != cp.Id || trash.Items[0].TrashedAt == nil {
		t.Errorf("trash = %+v", trash)
	}
	if code := problemCode(t, e.call("GET", "/v1/nodes/"+cp.Id.String()+"/children", tok, nil), 404); code != "node_not_found" {
		t.Errorf("children of a trashed folder: code %q", code)
	}
	if r := decode[gen.Node](t, e.call("POST", "/v1/nodes/"+cp.Id.String()+"/restore", tok, nil), 200); r.TrashedAt != nil {
		t.Errorf("restored = %+v", r)
	}
	if code := problemCode(t, e.call("DELETE", "/v1/trash/"+cp.Id.String(), tok, nil), 409); code != "not_trashed" {
		t.Errorf("purge a live node: code %q", code)
	}
	e.call("DELETE", "/v1/nodes/"+cp.Id.String(), tok, nil)
	if rec := e.call("DELETE", "/v1/trash/"+cp.Id.String(), tok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("purge = %d", rec.Code)
	}
	if code := problemCode(t, e.call("GET", "/v1/nodes/"+cp.Id.String(), tok, nil), 404); code != "node_not_found" {
		t.Errorf("purged node: code %q", code)
	}
}
```

Acrescente a `server/internal/httpapi/contract_test.go` (P01), que confere cada resposta contra o contrato com `assertMatchesContract`:

```go
func TestNodeResponsesMatchContract(t *testing.T) {
	e := newTestEnv(t)
	tok := e.setup().AccessToken
	root := e.root(tok)
	e.checked("GET", "/v1/spaces", tok, nil)
	n := decode[gen.Node](t, e.checked("POST", "/v1/folders", tok, map[string]any{"parent_id": root, "name": "Docs"}), 201)
	id := n.Id.String()
	e.checked("POST", "/v1/folders", tok, map[string]any{"parent_id": root, "name": "docs"}) // 409
	e.checked("GET", "/v1/nodes/"+id, tok, nil)
	e.checked("GET", "/v1/nodes/"+root.String()+"/children", tok, nil)
	e.checked("PATCH", "/v1/nodes/"+id, tok, map[string]any{"name": "Documents"})
	e.checked("POST", "/v1/nodes/"+id+"/copy", tok, map[string]any{"parent_id": root})
	e.checked("DELETE", "/v1/nodes/"+id, tok, nil)
	e.checked("GET", "/v1/trash", tok, nil)
	e.checked("POST", "/v1/nodes/"+id+"/restore", tok, nil)
	e.checked("DELETE", "/v1/nodes/"+id, tok, nil)
	e.checked("DELETE", "/v1/trash/"+id, tok, nil)
	e.checked("GET", "/v1/nodes/"+id, tok, nil) // 404
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/httpapi/`
Expected: FAIL de compilação (`Deps.Files`, `gen.Node` e `gen.SpacePage` não existem).

- [ ] **Step 3: Acrescentar as rotas de nós ao contrato e gerar**

Em `api/openapi.yaml`, ao fim de `paths:`:

```yaml
  /v1/spaces:
    get:
      tags: [nodes]
      operationId: listSpaces
      summary: The spaces the signed-in user is a member of, the personal space first.
      responses:
        "200":
          description: Spaces.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/SpacePage" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/folders:
    post:
      tags: [nodes]
      operationId: createFolder
      summary: Create a folder.
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/CreateFolderRequest" }
      responses:
        "201":
          description: The new folder.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Node" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/nodes/{id}:
    parameters:
      - $ref: "#/components/parameters/Id"
    get:
      tags: [nodes]
      operationId: getNode
      summary: A folder or file, with its ancestors.
      responses:
        "200":
          description: The node.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Node" }
        default:
          $ref: "#/components/responses/Problem"
    patch:
      tags: [nodes]
      operationId: updateNode
      summary: Rename a node, move it to another folder of the same space, or both.
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/UpdateNodeRequest" }
      responses:
        "200":
          description: The updated node.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Node" }
        default:
          $ref: "#/components/responses/Problem"
    delete:
      tags: [nodes]
      operationId: trashNode
      summary: Move a node, and everything inside it, to the trash.
      responses:
        "204":
          description: Trashed.
        default:
          $ref: "#/components/responses/Problem"
  /v1/nodes/{id}/children:
    get:
      tags: [nodes]
      operationId: listNodeChildren
      summary: The live children of a folder, folders first.
      parameters:
        - $ref: "#/components/parameters/Id"
        - name: sort
          in: query
          schema: { $ref: "#/components/schemas/NodeSort" }
        - $ref: "#/components/parameters/Limit"
        - $ref: "#/components/parameters/Cursor"
      responses:
        "200":
          description: Children.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/NodePage" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/nodes/{id}/copy:
    post:
      tags: [nodes]
      operationId: copyNode
      summary: Copy a file, or a folder with its live content, into a folder of the same space.
      parameters:
        - $ref: "#/components/parameters/Id"
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/CopyNodeRequest" }
      responses:
        "201":
          description: The copy.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Node" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/nodes/{id}/restore:
    post:
      tags: [nodes]
      operationId: restoreNode
      summary: Take a node out of the trash, with everything that went there with it.
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "200":
          description: The restored node. Its name or parent may differ from before (see the description of Node).
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Node" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/trash:
    get:
      tags: [nodes]
      operationId: listTrash
      summary: What the user put in the trash, most recent first. Content of a trashed folder is not listed.
      parameters:
        - $ref: "#/components/parameters/Limit"
        - $ref: "#/components/parameters/Cursor"
      responses:
        "200":
          description: Trashed nodes.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/NodePage" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/trash/{id}:
    delete:
      tags: [nodes]
      operationId: purgeTrashedNode
      summary: Permanently delete a trashed node and everything inside it. Cannot be undone.
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "204":
          description: Deleted.
        default:
          $ref: "#/components/responses/Problem"
```

e ao fim de `components.schemas:`:

```yaml
    Space:
      type: object
      required: [id, kind, name, role, root_id, metadata_language]
      properties:
        id: { type: string, format: uuid }
        kind: { type: string, enum: [personal, shared] }
        name: { type: string }
        role: { type: string, enum: [owner, editor, viewer], description: The signed-in user's role in the space. }
        root_id: { type: string, format: uuid, description: The space's root folder. }
        metadata_language: { type: string, description: BCP 47 tag of the language AI metadata is written in. }
    SpacePage:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/Space" }
        next_cursor: { type: string, nullable: true }
    NodeKind:
      type: string
      enum: [folder, file]
    NodeSort:
      type: string
      enum: [name, recent, size]
      default: name
      description: name is A to Z, recent is newest change first, size is largest first.
    NodeRef:
      type: object
      required: [id, name]
      properties:
        id: { type: string, format: uuid }
        name: { type: string }
    Node:
      type: object
      description: >-
        A folder or a file. Restoring from the trash never fails on a name clash or a missing
        parent: the node comes back as "name (2)" when its name was taken, and in the space root
        when its folder is still in the trash.
      required: [id, space_id, parent_id, kind, name, size, mime, current_version_id, created_by, created_at, updated_at, trashed_at]
      properties:
        id: { type: string, format: uuid }
        space_id: { type: string, format: uuid }
        parent_id: { type: string, format: uuid, nullable: true, description: Null only for a space root. }
        kind: { $ref: "#/components/schemas/NodeKind" }
        name: { type: string, description: Empty for a space root. }
        size: { type: integer, format: int64, description: Bytes of the current version; 0 for folders. }
        mime: { type: string, description: Empty for folders. }
        current_version_id: { type: string, format: uuid, nullable: true }
        created_by: { type: string, format: uuid }
        created_at: { type: string, format: date-time }
        updated_at: { type: string, format: date-time }
        trashed_at: { type: string, format: date-time, nullable: true }
        ancestors:
          type: array
          description: From the space root to the parent. Present in GET /v1/nodes/{id} only.
          items: { $ref: "#/components/schemas/NodeRef" }
    NodePage:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/Node" }
        next_cursor: { type: string, nullable: true }
    CreateFolderRequest:
      type: object
      required: [parent_id, name]
      properties:
        parent_id: { type: string, format: uuid }
        name: { type: string }
    UpdateNodeRequest:
      type: object
      description: At least one field.
      properties:
        name: { type: string }
        parent_id: { type: string, format: uuid }
    CopyNodeRequest:
      type: object
      required: [parent_id]
      properties:
        parent_id: { type: string, format: uuid }
        name: { type: string, description: Defaults to the source name. }
        on_conflict:
          type: string
          enum: [rename, fail]
          default: rename
```

Run: `make server-generate`
Expected: o gerador roda; `go build ./...` falha por faltar `CopyNode` em `API`, até o passo seguinte.

- [ ] **Step 4: Implement `nodes.go` and wire the file service**

Conforme as interfaces. Cada handler chama `auth.Require`, depois o método de `files.Service` e converte `NodeView` em `gen.Node` (`ancestors` só em `GetNode`); `sort` e `on_conflict` ausentes viram `""`, que o serviço trata como o padrão. `ListNodeChildren` e `ListTrash` passam `limit` por `pageLimit` e devolvem `next_cursor: null` na última página. Em `wire.go`, `newApp` cria `blob.NewFS(filepath.Join(cfg.DataDir, "blobs"))`, `auth.NewContentSigner(keyring, cfg.ContentURLTTL)` e `files.NewService(store, blobs, content)`, e registra `auth.OnUserCreated(files.CreatePersonalSpaceTx)`; `deps` passa `Files`, `Content` e `Blobs`.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/httpapi/... ./internal/cli/`
Expected: `ok` nos três pacotes.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(api): add spaces, folders, node operations and trash routes"
```

---


### Task 13: API de arquivos — listagem, visão, versões, tags, favoritos e `server-info`

**Files:**
- Modify: `api/openapi.yaml`
- Create: `server/internal/httpapi/files.go`, `server/internal/httpapi/tags.go`
- Modify: `server/internal/httpapi/api.go`, `server/internal/httpapi/server.go`, `server/internal/httpapi/system.go`, `server/internal/httpapi/nodes.go` (`file` nos filhos), `server/internal/cli/wire.go`
- Modify (gerado): `server/internal/httpapi/gen/api.gen.go`
- Test: `server/internal/httpapi/testenv_test.go` (acréscimo), `server/internal/httpapi/files_test.go`, `server/internal/httpapi/contract_test.go`, `server/internal/cli/serve_test.go`

**Interfaces:**
- Consumes: `files.Service` com `ListFiles`, `File`, `Versions`, `RestoreVersion`, `SetFileTags`, `SetFavorite`, `CreateTag`, `ListTags` e os tipos `FileView`, `VersionView`, `TagCount`, `ListFilesParams`, e `NodeView.File`, que `Children` preenche (Tasks 9 a 11); `testEnv.putFile`, `root`, `mkdir` (Task 12); `serveEnv`, `getJSON`, `startServe` (Task 5 e P01).
- Produces:
  ```go
  package httpapi

  // New fields of Deps, copied into GET /v1/server-info (nil gives [] and {} as in P01):
  	Features []string
  	Limits   map[string]int64

  // Files serves /v1/files, /v1/files/{id} and the version routes.
  type Files struct{ Svc *files.Service }
  // Tags serves /v1/tags, /v1/files/{id}/tags and /v1/files/{id}/favorite.
  type Tags struct{ Svc *files.Service }

  type API struct {
  	System
  	Auth
  	Admin
  	Nodes
  	Files
  	Tags
  }
  ```
  - `serve` anuncia `features: ["files"]` e `limits: {"max_upload_bytes": cfg.MaxUploadBytes}` (contrato §4.13).
  - `POST /v1/tags` responde 201 quando cria e 200 quando a tag já existia.
  - Em `GET /v1/nodes/{id}/children`, cada arquivo traz `file`, o mesmo `File` de `GET /v1/files/{id}` (convertido por `toFile` a partir de `NodeView.File`); pastas e as outras rotas de nó não trazem o campo.

- [ ] **Step 1: Write the failing tests**

Em `server/internal/httpapi/testenv_test.go`, em `newTestEnv`, logo antes do laço `for _, o := range opts {`:

```go
	d.Features = []string{"files"}
	d.Limits = map[string]int64{"max_upload_bytes": 1 << 20}
```

`server/internal/httpapi/files_test.go`:

```go
package httpapi_test

func TestGetFileAndVersionsRoutes(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	docs := e.mkdir(a.AccessToken, e.root(a.AccessToken), "Docs")
	id := e.putFile(a.User.Id, docs, "contract.pdf", "%PDF-1.7 one")
	e.putFile(a.User.Id, docs, "contract.pdf", "%PDF-1.7 two")

	f := decode[gen.File](t, e.call("GET", "/v1/files/"+id.String(), a.AccessToken, nil), 200)
	if f.Name != "contract.pdf" || f.Path != "/Docs/contract.pdf" || f.VersionNo != 2 || f.Size != 12 ||
		f.Mime != "application/pdf" || f.MediaKind != nil || f.Category != nil || f.Favorite || len(f.Tags) != 0 ||
		!strings.HasPrefix(f.ContentUrl, "/v1/files/"+id.String()+"/content?t=") {
		t.Errorf("file = %+v", f)
	}
	vs := decode[gen.FileVersionPage](t, e.call("GET", "/v1/files/"+id.String()+"/versions", a.AccessToken, nil), 200)
	if len(vs.Items) != 2 || vs.Items[0].VersionNo != 2 || !vs.Items[0].Current || vs.Items[1].Current || vs.NextCursor != nil {
		t.Fatalf("versions = %+v", vs)
	}
	old := vs.Items[1]
	r := decode[gen.File](t, e.call("POST", "/v1/files/"+id.String()+"/versions/"+old.Id.String()+"/restore", a.AccessToken, nil), 200)
	if r.VersionNo != 3 || r.Sha256 != old.Sha256 {
		t.Errorf("restored = %+v", r)
	}
	if code := problemCode(t, e.call("GET", "/v1/files/"+docs.String(), a.AccessToken, nil), 404); code != "file_not_found" {
		t.Errorf("a folder as a file: code %q", code)
	}
	bob := e.addUser(a.AccessToken, "bob@example.com")
	if code := problemCode(t, e.call("GET", "/v1/files/"+id.String(), bob.AccessToken, nil), 404); code != "file_not_found" {
		t.Errorf("another user's file: code %q", code)
	}
}

func fileNames(t *testing.T, e *testEnv, token, query string) []string {
	t.Helper()
	page := decode[gen.FilePage](t, e.call("GET", "/v1/files?"+query, token, nil), 200)
	var names []string
	for _, f := range page.Items {
		names = append(names, f.Name)
	}
	return names
}

func TestListFilesTagsAndFavoritesRoutes(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	tok := a.AccessToken
	root := e.root(tok)
	pdf := e.putFile(a.User.Id, root, "a.pdf", "%PDF-1.7")
	e.putFile(a.User.Id, root, "b.png", "\x89PNG\r\n\x1a\n")
	txt := e.putFile(a.User.Id, root, "c.txt", "c")

	tagged := decode[gen.File](t, e.call("PUT", "/v1/files/"+pdf.String()+"/tags", tok, map[string]any{
		"tags": []map[string]any{{"name": "Aluguel"}, {"name": "2023"}},
	}), 200)
	if len(tagged.Tags) != 2 || tagged.Tags[0].Name != "2023" || tagged.Tags[1].Source != gen.TagSourceUser {
		t.Errorf("tags = %+v", tagged.Tags)
	}
	if rec := e.call("PUT", "/v1/files/"+txt.String()+"/favorite", tok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("favorite = %d", rec.Code)
	}
	if f := decode[gen.File](t, e.call("GET", "/v1/files/"+txt.String(), tok, nil), 200); !f.Favorite {
		t.Error("favorite not shown")
	}

	cases := map[string][]string{
		"":                 {"c.txt", "b.png", "a.pdf"},
		"sort=name":        {"a.pdf", "b.png", "c.txt"},
		"favorite=true":    {"c.txt"},
		"tag=aluguel":      {"a.pdf"},
		"media_kind=image": nil, // nothing is probed in this plan
	}
	for q, want := range cases {
		if got := fileNames(t, e, tok, q); !slices.Equal(got, want) {
			t.Errorf("GET /v1/files?%s = %v, want %v", q, got, want)
		}
	}
	if code := problemCode(t, e.call("GET", "/v1/files?media_kind=sound", tok, nil), 422); code != "invalid_media_kind" {
		t.Errorf("unknown media kind: code %q", code)
	}

	tags := decode[gen.TagCountPage](t, e.call("GET", "/v1/tags", tok, nil), 200)
	if len(tags.Items) != 2 || tags.Items[0] != (gen.TagCount{Name: "2023", Files: 1}) || tags.Items[1].Name != "Aluguel" {
		t.Errorf("catalogue = %+v", tags.Items)
	}
	if tc := decode[gen.TagCount](t, e.call("POST", "/v1/tags", tok, map[string]any{"name": "Casa"}), 201); tc != (gen.TagCount{Name: "Casa"}) {
		t.Errorf("new tag = %+v", tc)
	}
	if tc := decode[gen.TagCount](t, e.call("POST", "/v1/tags", tok, map[string]any{"name": "casa"}), 200); tc.Name != "Casa" {
		t.Errorf("existing tag = %+v", tc)
	}
	if page := decode[gen.TagCountPage](t, e.call("GET", "/v1/tags?q=c", tok, nil), 200); len(page.Items) != 1 || page.Items[0].Name != "Casa" {
		t.Errorf("prefix c = %+v", page.Items)
	}

	if rec := e.call("DELETE", "/v1/files/"+txt.String()+"/favorite", tok, nil); rec.Code != http.StatusNoContent {
		t.Errorf("unfavorite = %d", rec.Code)
	}
	bob := e.addUser(tok, "bob@example.com")
	if code := problemCode(t, e.call("PUT", "/v1/files/"+pdf.String()+"/favorite", bob.AccessToken, nil), 404); code != "node_not_found" {
		t.Errorf("bob favorites alice's file: code %q", code)
	}
}

// The apps list a folder in one call: each file entry carries what GET /v1/files/{id} returns.
func TestChildrenListingCarriesTheFile(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	tok := a.AccessToken
	root := e.root(tok)
	docs := e.mkdir(tok, root, "Docs")
	id := e.putFile(a.User.Id, root, "a.pdf", "%PDF-1.7 aaaa")
	if rec := e.call("PUT", "/v1/files/"+id.String()+"/favorite", tok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("favorite = %d", rec.Code)
	}
	page := decode[gen.NodePage](t, e.checked("GET", "/v1/nodes/"+root.String()+"/children", tok, nil), 200)
	if len(page.Items) != 2 || page.Items[0].Id != docs || page.Items[0].File != nil {
		t.Fatalf("children = %+v", page.Items)
	}
	want := decode[gen.File](t, e.call("GET", "/v1/files/"+id.String(), tok, nil), 200)
	f := page.Items[1].File
	if f == nil || f.Id != id || f.Name != want.Name || f.Path != want.Path || f.Size != want.Size || f.Sha256 != want.Sha256 ||
		f.VersionId != want.VersionId || f.Mime != want.Mime || !f.Favorite || !strings.HasPrefix(f.ContentUrl, "/v1/files/"+id.String()+"/content?t=") {
		t.Errorf("file in the listing = %+v, want %+v", f, want)
	}
	if n := decode[gen.Node](t, e.call("GET", "/v1/nodes/"+id.String(), tok, nil), 200); n.File != nil {
		t.Errorf("GET /v1/nodes/{id} must not carry file: %+v", n.File)
	}
}

func TestServerInfoAdvertisesFiles(t *testing.T) {
	e := newTestEnv(t)
	rec := e.checked("GET", "/v1/server-info", "", nil)
	info := decode[gen.ServerInfo](t, rec, 200)
	if !slices.Contains(info.Features, "files") || info.Limits["max_upload_bytes"] != 1<<20 {
		t.Errorf("server-info = %+v", info)
	}
}
```

Acrescente a `server/internal/httpapi/contract_test.go` (P01), que confere cada resposta contra o contrato com `assertMatchesContract`:

```go
func TestFileResponsesMatchContract(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	tok := a.AccessToken
	id := e.putFile(a.User.Id, e.root(tok), "a.pdf", "%PDF-1.7").String()
	e.checked("GET", "/v1/files", tok, nil)
	e.checked("GET", "/v1/files/"+id, tok, nil)
	vs := decode[gen.FileVersionPage](t, e.checked("GET", "/v1/files/"+id+"/versions", tok, nil), 200)
	e.checked("POST", "/v1/files/"+id+"/versions/"+vs.Items[0].Id.String()+"/restore", tok, nil)
	e.checked("PUT", "/v1/files/"+id+"/tags", tok, map[string]any{"tags": []map[string]any{{"name": "x", "source": "ai"}}})
	e.checked("PUT", "/v1/files/"+id+"/favorite", tok, nil)
	e.checked("DELETE", "/v1/files/"+id+"/favorite", tok, nil)
	e.checked("GET", "/v1/tags", tok, nil)
	e.checked("POST", "/v1/tags", tok, map[string]any{"name": "y"})
	e.checked("POST", "/v1/tags", tok, map[string]any{"name": "Y"})
	e.checked("GET", "/v1/files/"+id+"/versions", "", nil) // 401
}
```

Acrescente a `server/internal/cli/serve_test.go`:

```go
func TestServeAdvertisesFilesAndTheUploadLimit(t *testing.T) {
	env := serveEnv(t)
	env["SFM_MAX_UPLOAD_BYTES"] = "1048576"
	stop := startServe(t, env)
	defer stop()
	_, info := getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/v1/server-info")
	features, _ := info["features"].([]any)
	limits, _ := info["limits"].(map[string]any)
	if len(features) != 1 || features[0] != "files" || limits["max_upload_bytes"] != float64(1048576) {
		t.Errorf("server-info = %v", info)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/httpapi/ ./internal/cli/`
Expected: FAIL de compilação (`Deps.Features`, `gen.File` e `gen.TagCountPage` não existem).

- [ ] **Step 3: Acrescentar as rotas de arquivos ao contrato e gerar**

Em `api/openapi.yaml`, ao fim de `paths:`:

```yaml
  /v1/files:
    get:
      tags: [files]
      operationId: listFiles
      summary: Live files across folders, with structured filters. Served from the database, with no AI involved.
      parameters:
        - name: space_id
          in: query
          description: Defaults to every space the user is a member of.
          schema: { type: string, format: uuid }
        - name: media_kind
          in: query
          schema: { $ref: "#/components/schemas/MediaKind" }
        - name: category
          in: query
          description: Taxonomy key, for example finance.
          schema: { type: string }
        - name: tag
          in: query
          schema: { type: string }
        - name: favorite
          in: query
          description: true lists only the user's favorites.
          schema: { type: boolean }
        - name: sort
          in: query
          schema: { $ref: "#/components/schemas/FileSort" }
        - $ref: "#/components/parameters/Limit"
        - $ref: "#/components/parameters/Cursor"
      responses:
        "200":
          description: Files.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/FilePage" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/files/{id}:
    get:
      tags: [files]
      operationId: getFile
      summary: A file with its current version, tags and a signed content URL.
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "200":
          description: The file.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/File" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/files/{id}/versions:
    get:
      tags: [files]
      operationId: listFileVersions
      summary: The stored versions of a file, newest first.
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "200":
          description: Versions.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/FileVersionPage" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/files/{id}/versions/{version_id}/restore:
    post:
      tags: [files]
      operationId: restoreFileVersion
      summary: Make an old version current again. It is added as a new version; history is kept.
      parameters:
        - $ref: "#/components/parameters/Id"
        - name: version_id
          in: path
          required: true
          schema: { type: string, format: uuid }
      responses:
        "200":
          description: The file with its new current version.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/File" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/files/{id}/tags:
    put:
      tags: [tags]
      operationId: setFileTags
      summary: Replace the tags of a file.
      description: >-
        Send the tags the file should end up with. A tag sent with source "ai" stays an AI tag if
        the AI applied it; any other tag becomes a user tag, which is how an AI tag is confirmed.
        An AI tag left out is rejected and re-analysis will not apply it again.
      parameters:
        - $ref: "#/components/parameters/Id"
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/SetFileTagsRequest" }
      responses:
        "200":
          description: The file with its new tags.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/File" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/files/{id}/favorite:
    parameters:
      - $ref: "#/components/parameters/Id"
    put:
      tags: [tags]
      operationId: addFavorite
      summary: Mark a file as a favorite of the signed-in user.
      responses:
        "204":
          description: Marked.
        default:
          $ref: "#/components/responses/Problem"
    delete:
      tags: [tags]
      operationId: removeFavorite
      summary: Remove a file from the signed-in user's favorites.
      responses:
        "204":
          description: Removed.
        default:
          $ref: "#/components/responses/Problem"
  /v1/tags:
    get:
      tags: [tags]
      operationId: listTags
      summary: The tags of a space, A to Z, with how many live files carry each.
      parameters:
        - name: space_id
          in: query
          description: Defaults to the user's personal space.
          schema: { type: string, format: uuid }
        - name: q
          in: query
          description: Only tags starting with this text.
          schema: { type: string }
        - $ref: "#/components/parameters/Limit"
        - $ref: "#/components/parameters/Cursor"
      responses:
        "200":
          description: Tags.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/TagCountPage" }
        default:
          $ref: "#/components/responses/Problem"
    post:
      tags: [tags]
      operationId: createTag
      summary: Add a tag to a space's catalogue. Returns the existing tag when the name is taken.
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/CreateTagRequest" }
      responses:
        "200":
          description: The tag already existed.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/TagCount" }
        "201":
          description: The new tag.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/TagCount" }
        default:
          $ref: "#/components/responses/Problem"
```

e ao fim de `components.schemas:`:

```yaml
    MediaKind:
      type: string
      enum: [document, image, audio, video, archive, code, data, other]
    FileSort:
      type: string
      enum: [recent, name, size]
      default: recent
      description: recent is newest change first, name is A to Z, size is largest first.
    TagSource:
      type: string
      enum: [user, ai]
    Tag:
      type: object
      required: [name, source]
      properties:
        name: { type: string }
        source: { $ref: "#/components/schemas/TagSource" }
    TagInput:
      type: object
      required: [name]
      properties:
        name: { type: string }
        source: { $ref: "#/components/schemas/TagSource" }
    SetFileTagsRequest:
      type: object
      required: [tags]
      properties:
        tags:
          type: array
          maxItems: 50
          items: { $ref: "#/components/schemas/TagInput" }
    CreateTagRequest:
      type: object
      required: [name]
      properties:
        space_id: { type: string, format: uuid, description: Defaults to the user's personal space. }
        name: { type: string }
    TagCount:
      type: object
      required: [name, files]
      properties:
        name: { type: string }
        files: { type: integer, format: int64 }
    TagCountPage:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/TagCount" }
        next_cursor: { type: string, nullable: true }
    FileVersion:
      type: object
      required: [id, version_no, size, mime, sha256, client_mtime, device, created_by, created_at, current]
      properties:
        id: { type: string, format: uuid }
        version_no: { type: integer, format: int32 }
        size: { type: integer, format: int64 }
        mime: { type: string }
        sha256: { type: string }
        client_mtime: { type: string, format: date-time, nullable: true, description: The file's modification time on the device it came from. }
        device: { type: string, description: Name of the device that sent this version; may be empty. }
        created_by: { type: string, format: uuid }
        created_at: { type: string, format: date-time }
        current: { type: boolean }
    FileVersionPage:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/FileVersion" }
        next_cursor: { type: string, nullable: true }
    File:
      type: object
      required:
        - id
        - space_id
        - parent_id
        - name
        - path
        - size
        - mime
        - sha256
        - version_id
        - version_no
        - client_mtime
        - media_kind
        - category
        - created_by
        - created_at
        - updated_at
        - favorite
        - tags
        - content_url
      properties:
        id: { type: string, format: uuid }
        space_id: { type: string, format: uuid }
        parent_id: { type: string, format: uuid }
        name: { type: string }
        path: { type: string, example: /Documents/2023/contract.pdf }
        size: { type: integer, format: int64 }
        mime: { type: string }
        sha256: { type: string }
        version_id: { type: string, format: uuid }
        version_no: { type: integer, format: int32 }
        client_mtime: { type: string, format: date-time, nullable: true }
        media_kind:
          allOf: [{ $ref: "#/components/schemas/MediaKind" }]
          nullable: true
          description: Null until the file has been probed.
        category: { type: string, nullable: true, description: Taxonomy key. Null until the file has been analysed. }
        created_by: { type: string, format: uuid }
        created_at: { type: string, format: date-time }
        updated_at: { type: string, format: date-time }
        favorite: { type: boolean, description: Whether it is a favorite of the signed-in user. }
        tags:
          type: array
          items: { $ref: "#/components/schemas/Tag" }
        content_url:
          type: string
          description: >-
            Relative URL of the current version's content, carrying a token that is valid for
            this file, version and user for a limited time. Usable without an Authorization header.
    FilePage:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/File" }
        next_cursor: { type: string, nullable: true }
```

E no schema `Node` (Task 12): ao fim de `properties`, a propriedade opcional (fora de `required`)

```yaml
        file: { $ref: "#/components/schemas/File" }
```

e, ao fim da `description` de `Node`, a frase ` In GET /v1/nodes/{id}/children, each file also carries file, the same File that GET /v1/files/{id} returns; folders and the other node routes do not.`

Run: `make server-generate`
Expected: `gen.File`, `gen.FilePage`, `gen.FileVersionPage`, `gen.TagCountPage` e as constantes `gen.MediaKindImage`, `gen.FileSortName`, `gen.TagSourceAi` existem, e `gen.Node` ganha `File *File` com `json:"file,omitempty"`; `go build ./...` falha por faltar `AddFavorite` em `API`.

- [ ] **Step 4: Implement `files.go`, `tags.go`, the server-info fields and the wiring**

Conforme as interfaces. `toFile(files.FileView) gen.File` é a única conversão do schema `File` (os planos seguintes acrescentam campos ali). Em `nodes.go`, `ListNodeChildren` põe `File` em cada item cujo `NodeView.File` não é nil, com `toFile(*v.File)`; nenhuma outra rota de nó o preenche. `ListFiles` passa os filtros vazios como `""` e `favorite=true` como `FavoritesOnly`. `SetFileTags` converte `TagInput` em `files.Tag` (fonte ausente é `user`). Em `system.go`, `GetServerInfo` copia `Deps.Features` e `Deps.Limits` (fatias e mapas `nil` saem como `[]` e `{}`). Em `wire.go`, `deps` passa `Features: []string{"files"}` e `Limits: map[string]int64{"max_upload_bytes": cfg.MaxUploadBytes}`.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/httpapi/... ./internal/cli/`
Expected: `ok`; `TestServerInfo` do P01 continua passando (lá `Deps` não tem `Features` nem `Limits`).

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(api): add file listing, file views, versions, tags and favorites"
```

---


### Task 14: Conteúdo — `GET /v1/files/{id}/content` com `Range`, `ETag` e URL assinada

**Files:**
- Modify: `api/openapi.yaml`
- Create: `server/internal/httpapi/content.go`
- Modify: `server/internal/httpapi/server.go`
- Modify (gerado): `server/internal/httpapi/gen/api.gen.go` (só o contrato embutido)
- Test: `server/internal/httpapi/content_test.go`, `server/internal/httpapi/contract_test.go`

**Interfaces:**
- Consumes: `auth.ContentSigner.CallerForContent` (Task 3); `files.Service.File` e `Version` (Tasks 9 e 11); `blob.Store.Open` (Task 6); `Deps.Content`, `Deps.Blobs`, `testEnv.signer` (Task 12); `WriteError`, `WriteProblem` (Task 1 e P01).
- Produces:
  ```go
  package httpapi

  // contentHandler serves GET and HEAD /v1/files/{id}/content (a raw route: the generated
  // server does not know it). NewHandler registers it on the mux with the pattern
  // "GET /v1/files/{id}/content", which also answers HEAD.
  func contentHandler(d Deps) http.Handler
  ```
  ```go
  package httpapi_test // contract_test.go; the tus (Task 15) and SSE (Task 16) cases and P05 reuse it

  // assertMatchesFileContract validates a response of a raw route against api/openapi.yaml on disk:
  // the embedded contract keeps a raw path without its operation (contract §3.2).
  func assertMatchesFileContract(t *testing.T, req *http.Request, rec *httptest.ResponseRecorder)
  ```
  Comportamento, em ordem:
  1. `{id}` que não é UUID → 400 `bad_request`.
  2. Quem pede: `CallerForContent` (token de acesso ou `t` válido para esse nó); falha → 401 (ou 503, banco fora).
  3. O arquivo: `files.File` com esse principal; qualquer coisa que ele não enxergue (outro espaço, pasta, lixeira, inexistente) → 404 `file_not_found`.
  4. A versão: `?version=` se houver (UUID ilegível → 422 `invalid_version`); senão a do token `t`; senão a atual. Versão de outro arquivo, ou diferente da do token `t` → 404 `version_not_found`; um `t` cujo id não é versão nenhuma deste arquivo (o P05 assina o id de uma nota de voz nesse lugar) também.
  5. Cabeçalhos: `Content-Type` = MIME da versão (vazio → `application/octet-stream`); `ETag: "<sha256>"`; `Cache-Control: private, no-cache`; `X-Content-Type-Options: nosniff`; `Content-Security-Policy: sandbox`; `Content-Disposition` = `inline`, ou `attachment` com `?download=true`, montado por `mime.FormatMediaType` com o nome do arquivo.
  6. `http.ServeContent(w, r, "", versão.CreatedAt, blob)`: é ele que responde `Range` (206, 416 com `Content-Range: bytes */<tamanho>`, vários intervalos em `multipart/byteranges`), `If-Range`, `If-None-Match` (304) e `HEAD`.
  7. Blob registrado e ausente do disco: 500 `internal` e log de erro (é perda de dado, não é erro do cliente).

- [ ] **Step 1: Write the failing test**

`server/internal/httpapi/content_test.go`:

```go
package httpapi_test

// get sends a GET (or HEAD) with optional bearer token and extra headers.
func (e *testEnv) get(method, target, token string, header map[string]string) *httptest.ResponseRecorder {
	req := request(method, target, token, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

const pdfBody = "%PDF-1.7 0123456789"

func TestContentWithBearerRangeAndETag(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	id := e.putFile(a.User.Id, e.root(a.AccessToken), "relatório final.pdf", pdfBody)
	f := decode[gen.File](t, e.call("GET", "/v1/files/"+id.String(), a.AccessToken, nil), 200)
	path := "/v1/files/" + id.String() + "/content"

	rec := e.get("GET", path, a.AccessToken, nil)
	if rec.Code != 200 || rec.Body.String() != pdfBody {
		t.Fatalf("GET = %d %q", rec.Code, rec.Body.String())
	}
	h := rec.Header()
	if h.Get("Content-Type") != "application/pdf" || h.Get("ETag") != `"`+f.Sha256+`"` || h.Get("Accept-Ranges") != "bytes" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "private, no-cache" {
		t.Errorf("headers = %v", h)
	}
	if got := h.Get("Content-Disposition"); got != "inline; filename*=utf-8''relat%C3%B3rio%20final.pdf" {
		t.Errorf("Content-Disposition = %q", got)
	}
	if got := e.get("GET", path+"?download=true", a.AccessToken, nil).Header().Get("Content-Disposition"); got != "attachment; filename*=utf-8''relat%C3%B3rio%20final.pdf" {
		t.Errorf("download Content-Disposition = %q", got)
	}

	if r := e.get("GET", path, a.AccessToken, map[string]string{"Range": "bytes=0-4"}); r.Code != 206 || r.Body.String() != "%PDF-" ||
		r.Header().Get("Content-Range") != "bytes 0-4/19" {
		t.Errorf("Range = %d %q %q", r.Code, r.Body.String(), r.Header().Get("Content-Range"))
	}
	if r := e.get("GET", path, a.AccessToken, map[string]string{"Range": "bytes=100-"}); r.Code != http.StatusRequestedRangeNotSatisfiable ||
		r.Header().Get("Content-Range") != "bytes */19" {
		t.Errorf("Range past the end = %d %q", r.Code, r.Header().Get("Content-Range"))
	}
	if r := e.get("GET", path, a.AccessToken, map[string]string{"If-None-Match": `"` + f.Sha256 + `"`}); r.Code != http.StatusNotModified {
		t.Errorf("If-None-Match = %d", r.Code)
	}
	if r := e.get("HEAD", path, a.AccessToken, nil); r.Code != 200 || r.Body.Len() != 0 || r.Header().Get("Content-Length") != "19" {
		t.Errorf("HEAD = %d, body %d bytes, Content-Length %q", r.Code, r.Body.Len(), r.Header().Get("Content-Length"))
	}
}

func TestContentURLWorksWithoutBearerForItsVersionOnly(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	root := e.root(a.AccessToken)
	id := e.putFile(a.User.Id, root, "a.txt", "first")
	f1 := decode[gen.File](t, e.call("GET", "/v1/files/"+id.String(), a.AccessToken, nil), 200)
	e.putFile(a.User.Id, root, "a.txt", "second") // version 2

	if r := e.get("GET", f1.ContentUrl, "", nil); r.Code != 200 || r.Body.String() != "first" {
		t.Errorf("signed URL of version 1 = %d %q; it keeps serving the version it was issued for", r.Code, r.Body.String())
	}
	vs := decode[gen.FileVersionPage](t, e.call("GET", "/v1/files/"+id.String()+"/versions", a.AccessToken, nil), 200)
	if code := problemCode(t, e.get("GET", f1.ContentUrl+"&version="+vs.Items[0].Id.String(), "", nil), 404); code != "version_not_found" {
		t.Errorf("signed URL asked for another version: code %q", code)
	}
	if r := e.get("GET", "/v1/files/"+id.String()+"/content?version="+vs.Items[1].Id.String(), a.AccessToken, nil); r.Body.String() != "first" {
		t.Errorf("bearer with ?version = %q", r.Body.String())
	}
	if code := problemCode(t, e.get("GET", "/v1/files/"+id.String()+"/content", "", nil), 401); code != "unauthenticated" {
		t.Errorf("no credential: code %q", code)
	}
	other := e.putFile(a.User.Id, root, "b.txt", "b")
	if code := problemCode(t, e.get("GET", "/v1/files/"+other.String()+"/content?t="+f1.ContentUrl[len("/v1/files/"+id.String()+"/content?t="):], "", nil), 401); code != "unauthenticated" {
		t.Errorf("token of another file: code %q", code)
	}
	// A valid token for this node whose version slot holds another id (P05 signs voice-note ids there).
	notAVersion := e.signer.Token(a.User.Id, id, uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000e5"))
	if code := problemCode(t, e.get("GET", "/v1/files/"+id.String()+"/content?t="+notAVersion, "", nil), 404); code != "version_not_found" {
		t.Errorf("token whose id is not a version of the file: code %q", code)
	}
}

func TestContentIsHiddenFromOtherUsersAndAfterTrash(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	id := e.putFile(a.User.Id, e.root(a.AccessToken), "a.txt", "secret")
	f := decode[gen.File](t, e.call("GET", "/v1/files/"+id.String(), a.AccessToken, nil), 200)
	bob := e.addUser(a.AccessToken, "bob@example.com")
	if code := problemCode(t, e.get("GET", "/v1/files/"+id.String()+"/content", bob.AccessToken, nil), 404); code != "file_not_found" {
		t.Errorf("bob: code %q", code)
	}
	if rec := e.call("DELETE", "/v1/nodes/"+id.String(), a.AccessToken, nil); rec.Code != 204 {
		t.Fatal(rec.Code)
	}
	if code := problemCode(t, e.get("GET", f.ContentUrl, "", nil), 404); code != "file_not_found" {
		t.Errorf("trashed file through its signed URL: code %q", code)
	}
	e.call("POST", "/v1/nodes/"+id.String()+"/restore", a.AccessToken, nil)
	if r := e.get("GET", f.ContentUrl, "", nil); r.Code != 200 || r.Body.String() != "secret" {
		t.Errorf("restored file through its signed URL = %d %q", r.Code, r.Body.String())
	}
}
```

Acrescente a `server/internal/httpapi/contract_test.go` (P01) o auxiliar das rotas `raw`, que o `assertMatchesContract` do P01 não atende (o contrato embutido guarda o caminho `raw` sem a operação; ver "Fatos verificados"), e o caso de contrato desta rota:

```go
// assertMatchesFileContract validates a response of a raw route against api/openapi.yaml on disk:
// the embedded contract keeps a raw path without its operation (contract §3.2).
func assertMatchesFileContract(t *testing.T, req *http.Request, rec *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := openapi3.NewLoader().LoadFromFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spec.Servers = nil // match any host
	router, err := gorillamux.NewRouter(spec)
	if err != nil {
		t.Fatal(err)
	}
	route, params, err := router.FindRoute(req)
	if err != nil {
		t.Fatalf("route not in contract: %v", err)
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
		Status:                 rec.Code,
		Header:                 rec.Header(),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	in.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		t.Errorf("%s %s -> %d does not match the contract: %v", req.Method, req.URL.Path, rec.Code, err)
	}
}

func TestContentMatchesContract(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	id := e.putFile(a.User.Id, e.root(a.AccessToken), "a.pdf", pdfBody)
	path := "/v1/files/" + id.String() + "/content"
	cases := []struct {
		target, token, rangeHeader string
		status                     int
	}{
		{path, a.AccessToken, "", http.StatusOK},
		{path, a.AccessToken, "bytes=0-4", http.StatusPartialContent},
		{path, a.AccessToken, "bytes=100-", http.StatusRequestedRangeNotSatisfiable},
		{path, "", "", http.StatusUnauthorized},
		{"/v1/files/018f3b5e-7c1a-7000-8000-0000000000f6/content", a.AccessToken, "", http.StatusNotFound},
	}
	for _, tc := range cases {
		req := request("GET", tc.target, tc.token, nil)
		if tc.rangeHeader != "" {
			req.Header.Set("Range", tc.rangeHeader)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("GET %s (Range %q) = %d, want %d", tc.target, tc.rangeHeader, rec.Code, tc.status)
		}
		assertMatchesFileContract(t, req, rec)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test -run 'TestContent' ./internal/httpapi/`
Expected: FAIL: as requisições a `/v1/files/{id}/content` recebem 404 `not_found` (rota inexistente), e `TestContentMatchesContract` para em `route not in contract`.

- [ ] **Step 3: Acrescentar a rota ao contrato**

Em `api/openapi.yaml`, ao fim de `paths:` (a tag `raw` tira a operação do código gerado; o caminho fica no contrato embutido):

```yaml
  /v1/files/{id}/content:
    get:
      tags: [raw]
      operationId: getFileContent
      summary: The bytes of a file version. Supports Range, If-Range, If-None-Match and HEAD.
      description: >-
        Authenticated by the Authorization header or by the t token of a content_url. A t token
        only gives access to the version it was issued for.
      security:
        - bearerAuth: []
        - {}
      parameters:
        - $ref: "#/components/parameters/Id"
        - name: version
          in: query
          description: Version id. Defaults to the current version.
          schema: { type: string, format: uuid }
        - name: t
          in: query
          description: Token taken from a content_url.
          schema: { type: string }
        - name: download
          in: query
          description: true asks for Content-Disposition attachment instead of inline.
          schema: { type: boolean }
      responses:
        "200":
          description: The whole content.
          content:
            "*/*":
              schema: { type: string, format: binary }
        "206":
          description: The requested range.
          content:
            "*/*":
              schema: { type: string, format: binary }
        "304":
          description: Not modified.
        "416":
          description: Range not satisfiable.
        default:
          $ref: "#/components/responses/Problem"
```

Run: `make server-generate && cd server && go build ./...`
Expected: compila; nenhum método novo em `gen.StrictServerInterface`.

- [ ] **Step 4: Implement `content.go` and register it**

Conforme a interface. Em `NewHandler`, depois de `gen.HandlerWithOptions(...)` montar o mux, `mux.Handle("GET /v1/files/{id}/content", contentHandler(d))`. Os erros dos passos 1 a 4 saem por `WriteError`/`WriteProblem`, como em qualquer rota.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/httpapi/...`
Expected: `ok`; `TestGeneratedCodeMatchesContractPaths` do P01 continua passando (o caminho `raw` está no contrato embutido).

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(api): serve file content with Range, ETag and signed URLs"
```

---


### Task 15: Upload retomável (tus) com a URL como credencial

**Files:**
- Modify: `api/openapi.yaml`
- Create: `server/internal/store/migrations/00014_uploads.sql`, `server/internal/store/queries/uploads.sql`
- Create: `server/internal/upload/upload.go`, `server/internal/upload/tus.go`, `server/internal/upload/logbridge.go`
- Create: `server/internal/httpapi/uploads.go`
- Modify: `server/internal/httpapi/server.go`, `server/internal/httpapi/errors.go`, `server/internal/httpapi/middleware.go`, `server/internal/cli/wire.go`, `server/internal/cli/serve.go`
- Modify (gerado): `server/internal/store/db/`, `server/internal/httpapi/gen/api.gen.go` (só o contrato embutido)
- Test: `server/internal/upload/upload_test.go`, `server/internal/httpapi/uploads_test.go`, `server/internal/httpapi/testenv_test.go` (acréscimos)

**Interfaces:**
- Consumes: `files.Service.PutFileTx`, `Authorize`, `PersonalSpace`, `SpaceRoot`, `ErrBlobMissing` (Tasks 8 e 9); `blob.Adopter` (Task 6); `auth.Require`, `auth.Service.Session` (Tasks 3 e 4); `store.InTx` (Task 4); `httpapi.WriteError`, `StatusOf`, `NewProblem` (Task 1 e P01); `testEnv.get`, `mkdir`, `root` e `assertMatchesFileContract` (Tasks 12 e 14).
- Produces:
  ```go
  package upload

  type Config struct {
  	Dir     string        // unfinished uploads: <SFM_DATA_DIR>/uploads, on the same volume as the blobs
  	MaxSize int64         // SFM_MAX_UPLOAD_BYTES
  	TTL     time.Duration // SFM_UPLOAD_TTL
  }

  // Result is the file version a finished upload became.
  type Result struct {
  	NodeID    uuid.UUID
  	VersionID uuid.UUID
  	Size      int64
  }

  // Problem renders err the way the rest of the API renders errors, and logs its cause.
  // ctx is the request context (or the tus hook context, which keeps its values).
  type Problem func(ctx context.Context, err error) (status int, header http.Header, body []byte)

  type Service struct {
  	Now func() time.Time // time.Now unless a test replaces it
  	/* tusd handler, store, services */
  }

  func New(cfg Config, st *store.Store, fs *files.Service, blobs blob.Store, accounts *auth.Service, log *slog.Logger) (*Service, error)
  // Register mounts the tus routes on mux: POST and OPTIONS /v1/uploads, and
  // HEAD, PATCH and DELETE /v1/uploads/{upload_id}.
  func (s *Service) Register(mux *http.ServeMux, problem Problem)
  // Finish turns the finished upload behind secret into a file version, once: later and concurrent
  // calls return the same Result. apperr.Conflict "upload_incomplete" while bytes are missing;
  // apperr.NotFound "upload_not_found" for an unknown secret.
  func (s *Service) Finish(ctx context.Context, secret string) (Result, error)
  // Cleanup removes the data of finished, expired and orphaned uploads, and the records of expired
  // ones. removed counts records and orphaned data sets. serve runs it every hour.
  func (s *Service) Cleanup(ctx context.Context) (removed int, err error)
  // Collectors are sfm_uploads_finished_total{result="ok|failed"} and sfm_upload_bytes_total.
  func (s *Service) Collectors() []prometheus.Collector
  ```
  ```go
  package httpapi

  // New field of Deps:
  	Uploads *upload.Service

  // AccessLog (P01) now logs the route pattern in place of the path when the pattern has the
  // {upload_id} wildcard: that path segment is a credential.
  ```
  ```go
  package cli

  // New field of app, built in newApp with Dir <SFM_DATA_DIR>/uploads:
  	uploads *upload.Service

  // run starts what serve keeps doing in the background (here: Cleanup every hour) until ctx ends.
  func (a *app) run(ctx context.Context)
  ```
  Comportamento do protocolo:
  - `POST /v1/uploads` exige `Authorization`; os metadados (`Upload-Metadata`) aceitos são `name` (ou `filename`), `parent_id`, `space_id`, `client_mtime` (RFC 3339), `on_conflict` (`version`, `rename`, `fail`) e `content_type` (ou `filetype`). Sem `parent_id`, a raiz de `space_id`; sem os dois, a raiz do espaço pessoal. Erros: `invalid_name`, `invalid_parent_id`, `invalid_space_id`, `invalid_client_mtime`, `invalid_on_conflict` (422), `node_not_found`, `space_not_found` (404), `not_a_folder` (422), sempre como `problem+json`.
  - O id do upload é um segredo de 32 bytes aleatórios em `base64.RawURLEncoding`; a tabela guarda só o SHA-256 dele. `Location` volta relativo (`/v1/uploads/<segredo>`). `HEAD`, `PATCH` e `DELETE` não pedem `Authorization`.
  - O `PATCH` que completa o upload cria o arquivo e responde com `Sfm-File-Id` e `Sfm-Version-Id`. Um upload de tamanho zero termina no próprio `POST`, com os mesmos cabeçalhos no 201.
  - Depois de terminado, `HEAD` responde 200 com `Upload-Offset` = `Upload-Length` = tamanho e os dois cabeçalhos `Sfm-*`, e `PATCH` no deslocamento final responde 204 com os mesmos, mesmo depois que os dados temporários sumiram; `PATCH` em outro deslocamento → 409 `upload_finished`; `DELETE` → 409 `upload_finished`.
  - Se a conclusão falhar (`fail` com nome tomado, banco fora), o upload continua completo e pendente: o próximo `HEAD` ou `PATCH` final tenta concluir de novo e devolve o mesmo erro ou o arquivo.
  - Erros do próprio protocolo tus (versão, offset, tamanho acima do limite → 413) saem como o tusd os escreve, em texto.

- [ ] **Step 1: Write the failing tests**

`server/internal/upload/upload_test.go`:

```go
package upload_test

type env struct {
	ctx   context.Context
	files *files.Service
	svc   *upload.Service
	srv   *httptest.Server
	dir   string
	logs  *bytes.Buffer
	user  auth.Principal
}

// problem is a minimal upload.Problem: the status of the error kind and its code as the body.
func problem(_ context.Context, err error) (int, http.Header, []byte) {
	status := http.StatusInternalServerError
	var ae *apperr.Error
	if errors.As(err, &ae) {
		status = map[apperr.Kind]int{apperr.Unauthenticated: 401, apperr.NotFound: 404, apperr.Conflict: 409, apperr.Invalid: 422}[ae.Kind]
		return status, http.Header{"Content-Type": {"application/problem+json"}}, []byte(`{"code":"` + ae.Code + `"}`)
	}
	return status, http.Header{"Content-Type": {"application/problem+json"}}, []byte(`{"code":"internal"}`)
}

func newEnv(t *testing.T) *env {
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
	kr, _ := secrets.New(bytes.Repeat([]byte{3}, 32))
	dir := t.TempDir()
	blobs, err := blob.NewFS(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	fs := files.NewService(st, blobs, auth.NewContentSigner(kr, time.Hour))
	accounts := auth.NewService(st, auth.NewTokens(kr, 15*time.Minute), time.Hour)
	accounts.OnUserCreated(fs.CreatePersonalSpaceTx)
	is, err := accounts.CreateFirstAdmin(ctx, auth.NewUser{Email: "a@example.com", Name: "A", Password: "12345678"},
		auth.Device{Name: "Pixel 9", Platform: "android"})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{ctx: ctx, files: fs, dir: filepath.Join(dir, "uploads"), logs: &bytes.Buffer{},
		user: auth.Principal{UserID: is.User.ID, SessionID: is.Session.ID, Role: auth.RoleAdmin}}
	log := slog.New(slog.NewJSONHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.svc, err = upload.New(upload.Config{Dir: e.dir, MaxSize: 1 << 20, TTL: 168 * time.Hour}, st, fs, blobs, accounts, log)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	e.svc.Register(mux, problem)
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" { // what the authentication middleware does
			r = r.WithContext(auth.WithPrincipal(r.Context(), e.user))
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) do(t *testing.T, method, url string, header map[string]string, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+url, strings.NewReader(body))
	req.Header.Set("Tus-Resumable", "1.0.0")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := e.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	return resp
}

// start creates an upload of size bytes called name and returns its secret.
func (e *env) start(t *testing.T, name string, size int) string {
	t.Helper()
	res := e.do(t, "POST", "/v1/uploads", map[string]string{
		"Authorization": "Bearer x", "Upload-Length": strconv.Itoa(size),
		"Upload-Metadata": "name " + base64.StdEncoding.EncodeToString([]byte(name)),
	}, "")
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d", res.StatusCode)
	}
	return path.Base(res.Header.Get("Location"))
}

func (e *env) send(t *testing.T, secret string, offset int, chunk string) *http.Response {
	t.Helper()
	return e.do(t, "PATCH", "/v1/uploads/"+secret, map[string]string{
		"Upload-Offset": strconv.Itoa(offset), "Content-Type": "application/offset+octet-stream",
	}, chunk)
}

func TestFinalizeIsIdempotent(t *testing.T) {
	e := newEnv(t)
	var failing atomic.Bool
	failing.Store(true)
	e.files.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		if failing.Load() {
			return errors.New("pipeline unavailable")
		}
		return nil
	})
	secret := e.start(t, "a.txt", 5)
	if res := e.send(t, secret, 0, "hello"); res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("finishing with a failing hook = %d, want 500", res.StatusCode)
	}
	failing.Store(false)

	results := make([]upload.Result, 4)
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = e.svc.Finish(e.ctx, secret)
		}()
	}
	wg.Wait()
	for i := range results {
		if errs[i] != nil || results[i] != results[0] {
			t.Fatalf("Finish #%d = %+v, %v; want %+v for every call", i, results[i], errs[i], results[0])
		}
	}
	if results[0].Size != 5 {
		t.Errorf("size = %d", results[0].Size)
	}
	vs, err := e.files.Versions(e.ctx, e.user, results[0].NodeID)
	if err != nil || len(vs) != 1 {
		t.Errorf("versions = %d, %v; want exactly one", len(vs), err)
	}
	if h := e.do(t, "HEAD", "/v1/uploads/"+secret, nil, ""); h.Header.Get("Sfm-File-Id") != results[0].NodeID.String() {
		t.Errorf("HEAD = %d %v", h.StatusCode, h.Header)
	}
}

func TestFinishOfAnUnfinishedUploadIsAConflict(t *testing.T) {
	e := newEnv(t)
	secret := e.start(t, "a.txt", 10)
	e.send(t, secret, 0, "12345")
	if _, err := e.svc.Finish(e.ctx, secret); apperrCode(err) != "upload_incomplete" {
		t.Errorf("Finish = %v, want conflict upload_incomplete", err)
	}
	if _, err := e.svc.Finish(e.ctx, "unknown"); apperrCode(err) != "upload_not_found" {
		t.Errorf("Finish of an unknown secret = %v", err)
	}
}

func apperrCode(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func TestCleanupRemovesExpiredUploads(t *testing.T) {
	e := newEnv(t)
	unfinished := e.start(t, "u.txt", 10)
	e.send(t, unfinished, 0, "12345")
	finished := e.start(t, "f.txt", 3)
	res := e.send(t, finished, 0, "abc")
	fileID := res.Header.Get("Sfm-File-Id")

	// Within the TTL: only the leftover data of the finished upload goes.
	if _, err := e.svc.Cleanup(e.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, finished)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("data of a finished upload must go: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, unfinished)); err != nil {
		t.Errorf("an unfinished upload inside its TTL must stay: %v", err)
	}
	if h := e.do(t, "HEAD", "/v1/uploads/"+finished, nil, ""); h.Header.Get("Sfm-File-Id") != fileID {
		t.Errorf("the record of the finished upload must stay until it expires: %v", h.Header)
	}

	e.svc.Now = func() time.Time { return time.Now().Add(169 * time.Hour) }
	removed, err := e.svc.Cleanup(e.ctx)
	if err != nil || removed != 2 {
		t.Errorf("Cleanup after the TTL = %d, %v; want 2", removed, err)
	}
	for _, secret := range []string{unfinished, finished} {
		if h := e.do(t, "HEAD", "/v1/uploads/"+secret, nil, ""); h.StatusCode != 404 {
			t.Errorf("HEAD of an expired upload = %d", h.StatusCode)
		}
	}
	if entries, _ := os.ReadDir(e.dir); len(entries) != 0 {
		t.Errorf("upload directory still has %d entries", len(entries))
	}
	if _, err := e.files.File(e.ctx, e.user, uuid.MustParse(fileID)); err != nil {
		t.Errorf("the file itself stays: %v", err)
	}
}

func TestTusLogsHideTheSecret(t *testing.T) {
	e := newEnv(t)
	secret := e.start(t, "a.txt", 3)
	e.send(t, secret, 0, "abc")
	e.do(t, "HEAD", "/v1/uploads/"+secret, nil, "")
	if !strings.Contains(e.logs.String(), "UploadCreated") {
		t.Fatalf("the tus logs must reach the server's logger:\n%s", e.logs.String())
	}
	if strings.Contains(e.logs.String(), secret) {
		t.Errorf("the upload secret is in the logs:\n%s", e.logs.String())
	}
}
```

Em `server/internal/httpapi/testenv_test.go`: acrescente à struct `testEnv` o campo

```go
	uploads *upload.Service
```

em `newTestEnv`, logo antes do laço `for _, o := range opts {`:

```go
	e.uploads, err = upload.New(upload.Config{Dir: filepath.Join(dataDir, "uploads"), MaxSize: 1 << 20, TTL: 168 * time.Hour},
		st, e.files, e.blobs, e.auth, log)
	if err != nil {
		t.Fatal(err)
	}
	d.Uploads = e.uploads
```

e ao fim do arquivo:

```go
// server serves the handler on a real listener, for clients that stream (tus, SSE).
func (e *testEnv) server() *httptest.Server {
	srv := httptest.NewServer(e.h)
	e.t.Cleanup(srv.Close)
	return srv
}
```

`server/internal/httpapi/uploads_test.go`:

```go
package httpapi_test

func tusMeta(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+" "+base64.StdEncoding.EncodeToString([]byte(m[k])))
	}
	return strings.Join(parts, ",")
}

// tus sends one tus request to srv and returns the response with its body read.
func tus(t *testing.T, srv *httptest.Server, method, path string, header map[string]string, body string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Tus-Resumable", "1.0.0")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func create(t *testing.T, srv *httptest.Server, token string, length int, meta map[string]string) (*http.Response, string) {
	t.Helper()
	h := map[string]string{"Upload-Length": strconv.Itoa(length), "Upload-Metadata": tusMeta(meta)}
	if token != "" {
		h["Authorization"] = "Bearer " + token
	}
	return tus(t, srv, "POST", "/v1/uploads", h, "")
}

func patch(t *testing.T, srv *httptest.Server, loc string, offset int, chunk string) (*http.Response, string) {
	t.Helper()
	return tus(t, srv, "PATCH", loc, map[string]string{
		"Upload-Offset": strconv.Itoa(offset), "Content-Type": "application/offset+octet-stream",
	}, chunk)
}

// sendFile creates an upload and sends all of content in one PATCH; it returns the final response.
func sendFile(t *testing.T, srv *httptest.Server, token, content string, meta map[string]string) (*http.Response, string, string) {
	t.Helper()
	res, body := create(t, srv, token, len(content), meta)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d %s", res.StatusCode, body)
	}
	loc := res.Header.Get("Location")
	res, body = patch(t, srv, loc, 0, content)
	return res, body, loc
}

func TestUploadCreatesAFile(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	srv := e.server()
	docs := e.mkdir(a.AccessToken, e.root(a.AccessToken), "Docs")
	content := "hello, resumable world"

	res, body := create(t, srv, a.AccessToken, len(content), map[string]string{
		"name": "hello.txt", "parent_id": docs.String(), "client_mtime": "2023-05-01T10:00:00Z",
	})
	loc := res.Header.Get("Location")
	if res.StatusCode != http.StatusCreated || !strings.HasPrefix(loc, "/v1/uploads/") || len(loc) < len("/v1/uploads/")+43 {
		t.Fatalf("create = %d %q %s", res.StatusCode, loc, body)
	}
	// From here on the URL is the credential: no Authorization header.
	if r, _ := patch(t, srv, loc, 0, content[:5]); r.StatusCode != http.StatusNoContent || r.Header.Get("Upload-Offset") != "5" || r.Header.Get("Sfm-File-Id") != "" {
		t.Fatalf("first chunk = %d, offset %q", r.StatusCode, r.Header.Get("Upload-Offset"))
	}
	if h, _ := tus(t, srv, "HEAD", loc, nil, ""); h.Header.Get("Upload-Offset") != "5" || h.Header.Get("Upload-Length") != strconv.Itoa(len(content)) {
		t.Errorf("HEAD after the first chunk: offset %q, length %q", h.Header.Get("Upload-Offset"), h.Header.Get("Upload-Length"))
	}
	r, body := patch(t, srv, loc, 5, content[5:])
	id := r.Header.Get("Sfm-File-Id")
	if r.StatusCode != http.StatusNoContent || id == "" || r.Header.Get("Sfm-Version-Id") == "" {
		t.Fatalf("last chunk = %d, file %q: %s", r.StatusCode, id, body)
	}
	f := decode[gen.File](t, e.call("GET", "/v1/files/"+id, a.AccessToken, nil), 200)
	if f.Name != "hello.txt" || f.Path != "/Docs/hello.txt" || f.Size != int64(len(content)) || f.Mime != "text/plain; charset=utf-8" ||
		f.ClientMtime == nil || !f.ClientMtime.Equal(time.Date(2023, 5, 1, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("file = %+v", f)
	}
	vs := decode[gen.FileVersionPage](t, e.call("GET", "/v1/files/"+id+"/versions", a.AccessToken, nil), 200)
	if vs.Items[0].Device != "test" {
		t.Errorf("device = %q, want the name of the session that created the upload", vs.Items[0].Device)
	}
	if got := e.get("GET", f.ContentUrl, "", nil).Body.String(); got != content {
		t.Errorf("content = %q", got)
	}
}

func TestUploadNeedsABearerTokenToStart(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	srv := e.server()
	res, body := create(t, srv, "", 3, map[string]string{"name": "a.txt"})
	if res.StatusCode != 401 || res.Header.Get("Content-Type") != "application/problem+json" || !strings.Contains(body, `"code":"unauthenticated"`) {
		t.Errorf("create without a token = %d %q %s", res.StatusCode, res.Header.Get("Content-Type"), body)
	}
	if h, _ := tus(t, srv, "HEAD", "/v1/uploads/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", nil, ""); h.StatusCode != 404 {
		t.Errorf("HEAD of an unknown upload = %d", h.StatusCode)
	}
}

func TestUploadMetadataIsChecked(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	bob := e.addUser(a.AccessToken, "bob@example.com")
	bobsFolder := e.mkdir(bob.AccessToken, e.root(bob.AccessToken), "Mine")
	srv := e.server()
	cases := []struct {
		meta   map[string]string
		status int
		code   string
	}{
		{map[string]string{}, 422, "invalid_name"},
		{map[string]string{"name": "a/b"}, 422, "invalid_name"},
		{map[string]string{"name": "a.txt", "on_conflict": "replace"}, 422, "invalid_on_conflict"},
		{map[string]string{"name": "a.txt", "parent_id": "nope"}, 422, "invalid_parent_id"},
		{map[string]string{"name": "a.txt", "client_mtime": "yesterday"}, 422, "invalid_client_mtime"},
		{map[string]string{"name": "a.txt", "parent_id": bobsFolder.String()}, 404, "node_not_found"},
	}
	for _, tc := range cases {
		res, body := create(t, srv, a.AccessToken, 3, tc.meta)
		if res.StatusCode != tc.status || !strings.Contains(body, `"code":"`+tc.code+`"`) {
			t.Errorf("metadata %v: %d %s, want %d %s", tc.meta, res.StatusCode, body, tc.status, tc.code)
		}
	}
	if res, _ := create(t, srv, a.AccessToken, 1<<20+1, map[string]string{"name": "big.bin"}); res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("Upload-Length above the limit = %d, want 413", res.StatusCode)
	}
	if res, _ := create(t, srv, a.AccessToken, 3, map[string]string{"filename": "legacy.txt"}); res.StatusCode != http.StatusCreated {
		t.Errorf("filename instead of name = %d", res.StatusCode)
	}
}

func TestUploadConflictPolicies(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	srv := e.server()
	first, _, _ := sendFile(t, srv, a.AccessToken, "one", map[string]string{"name": "a.txt"})
	id := first.Header.Get("Sfm-File-Id")

	again, _, _ := sendFile(t, srv, a.AccessToken, "two", map[string]string{"name": "A.TXT"})
	if again.Header.Get("Sfm-File-Id") != id {
		t.Errorf("version (default): file %q, want %q", again.Header.Get("Sfm-File-Id"), id)
	}
	renamed, _, _ := sendFile(t, srv, a.AccessToken, "three", map[string]string{"name": "a.txt", "on_conflict": "rename"})
	if f := decode[gen.File](t, e.call("GET", "/v1/files/"+renamed.Header.Get("Sfm-File-Id"), a.AccessToken, nil), 200); f.Name != "a (2).txt" {
		t.Errorf("rename: %q", f.Name)
	}
	failed, body, loc := sendFile(t, srv, a.AccessToken, "four", map[string]string{"name": "a.txt", "on_conflict": "fail"})
	if failed.StatusCode != 409 || !strings.Contains(body, `"code":"name_conflict"`) {
		t.Errorf("fail: %d %s", failed.StatusCode, body)
	}
	if h, body := tus(t, srv, "HEAD", loc, nil, ""); h.StatusCode != 409 || !strings.Contains(body+h.Header.Get("Content-Type"), "problem") {
		t.Errorf("HEAD of the refused upload = %d; the same answer as the PATCH", h.StatusCode)
	}
	if d, _ := tus(t, srv, "DELETE", loc, nil, ""); d.StatusCode != http.StatusNoContent {
		t.Errorf("DELETE of the refused upload = %d", d.StatusCode)
	}
	if h, _ := tus(t, srv, "HEAD", loc, nil, ""); h.StatusCode != 404 {
		t.Errorf("HEAD after DELETE = %d", h.StatusCode)
	}
}

func TestRetryAfterCompletionGetsSameFile(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	srv := e.server()
	done, _, loc := sendFile(t, srv, a.AccessToken, "payload", map[string]string{"name": "p.txt"})
	id, vid := done.Header.Get("Sfm-File-Id"), done.Header.Get("Sfm-Version-Id")
	if id == "" {
		t.Fatal("no file")
	}
	if _, err := e.uploads.Cleanup(t.Context()); err != nil { // the temporary data of finished uploads goes away
		t.Fatal(err)
	}
	h, _ := tus(t, srv, "HEAD", loc, nil, "")
	if h.StatusCode != 200 || h.Header.Get("Upload-Offset") != "7" || h.Header.Get("Upload-Length") != "7" ||
		h.Header.Get("Sfm-File-Id") != id || h.Header.Get("Sfm-Version-Id") != vid {
		t.Errorf("HEAD after completion = %d %v", h.StatusCode, h.Header)
	}
	p, _ := patch(t, srv, loc, 7, "")
	if p.StatusCode != http.StatusNoContent || p.Header.Get("Sfm-File-Id") != id || p.Header.Get("Upload-Offset") != "7" {
		t.Errorf("repeated final PATCH = %d %v", p.StatusCode, p.Header)
	}
	if p, _ := patch(t, srv, loc, 0, "x"); p.StatusCode != http.StatusConflict {
		t.Errorf("PATCH at another offset = %d, want 409", p.StatusCode)
	}
	vs := decode[gen.FileVersionPage](t, e.call("GET", "/v1/files/"+id+"/versions", a.AccessToken, nil), 200)
	if len(vs.Items) != 1 {
		t.Errorf("versions = %d; retrying must not add versions", len(vs.Items))
	}
}

func TestEmptyFileUpload(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	srv := e.server()
	res, body := create(t, srv, a.AccessToken, 0, map[string]string{"name": "empty.txt"})
	if res.StatusCode != http.StatusCreated || res.Header.Get("Sfm-File-Id") == "" {
		t.Errorf("an empty upload is finished by its creation: %d %v %s", res.StatusCode, res.Header, body)
	}
}

func TestAccessLogHidesTheUploadSecret(t *testing.T) {
	var logs bytes.Buffer
	e := newTestEnv(t, func(d *httpapi.Deps) {
		d.Logger = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	a := e.setup()
	srv := e.server()
	_, _, loc := sendFile(t, srv, a.AccessToken, "abc", map[string]string{"name": "s.txt"})
	secret := strings.TrimPrefix(loc, "/v1/uploads/")
	if strings.Contains(logs.String(), secret) {
		t.Errorf("the upload secret is in the logs:\n%s", logs.String())
	}
	if !strings.Contains(logs.String(), `"path":"/v1/uploads/{upload_id}"`) {
		t.Errorf("the access log must show the route instead of the path:\n%s", logs.String())
	}
}

// The tus operations are raw: their contract cases read api/openapi.yaml (Task 14's helper).
func TestUploadRoutesMatchContract(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	srv := e.server()
	check := func(res *http.Response, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		maps.Copy(rec.Header(), res.Header)
		rec.WriteHeader(res.StatusCode)
		rec.WriteString(body)
		assertMatchesFileContract(t, res.Request, rec)
	}
	created, body := create(t, srv, a.AccessToken, 5, map[string]string{"name": "c.txt"})
	if created.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d %s", created.StatusCode, body)
	}
	check(created, body)
	check(patch(t, srv, created.Header.Get("Location"), 0, "hello")) // 204 with Sfm-File-Id
	check(create(t, srv, "", 5, map[string]string{"name": "d.txt"})) // 401 problem
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/upload/ ./internal/httpapi/`
Expected: FAIL de compilação (o pacote `upload` não existe).

- [ ] **Step 3: Migração, consultas e contrato**

`server/internal/store/migrations/00014_uploads.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
-- One row per tus upload. The upload URL is the credential: token_hash is the SHA-256 (hex) of
-- the random id in that URL, so the table alone cannot be used to resume somebody's upload.
CREATE TABLE uploads (
    id           uuid PRIMARY KEY,
    token_hash   text NOT NULL UNIQUE,
    user_id      uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    parent_id    uuid NOT NULL,
    name         text NOT NULL,
    mime         text NOT NULL DEFAULT '',
    client_mtime timestamptz,
    on_conflict  text NOT NULL CHECK (on_conflict IN ('version', 'rename', 'fail')),
    device       text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    -- Set together when the finished upload became a file version.
    completed_at timestamptz,
    node_id      uuid,
    version_id   uuid,
    size         bigint,
    CHECK ((completed_at IS NULL) = (node_id IS NULL)),
    CHECK ((completed_at IS NULL) = (version_id IS NULL)),
    CHECK ((completed_at IS NULL) = (size IS NULL))
);
CREATE INDEX uploads_expires_at_idx ON uploads (expires_at);

-- +goose Down
DROP TABLE uploads;
```

`server/internal/store/queries/uploads.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: CreateUpload :exec
INSERT INTO uploads (id, token_hash, user_id, parent_id, name, mime, client_mtime, on_conflict, device, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: GetUploadByToken :one
SELECT * FROM uploads WHERE token_hash = $1;

-- name: LockUploadByToken :one
SELECT * FROM uploads WHERE token_hash = $1 FOR UPDATE;

-- name: CompleteUpload :exec
UPDATE uploads SET completed_at = now(), node_id = $2, version_id = $3, size = $4 WHERE id = $1;

-- name: DeleteUpload :exec
DELETE FROM uploads WHERE id = $1;

-- name: DeleteExpiredUploads :execrows
DELETE FROM uploads WHERE expires_at < sqlc.arg(now);
```

Em `api/openapi.yaml`, ao fim de `paths:`:

```yaml
  /v1/uploads:
    post:
      tags: [raw]
      operationId: createUpload
      summary: Start a resumable upload (tus 1.0.0, creation extension).
      description: >-
        Needs the Authorization header. The Location of the reply is a relative URL holding a
        random secret: whoever has it can continue the upload, with no other credential, until
        the upload finishes or expires. Upload-Metadata keys: name (required; filename is
        accepted too), parent_id (target folder), space_id (when parent_id is absent, that
        space's root; with neither, the root of the personal space), client_mtime (RFC 3339),
        on_conflict (version, rename or fail; default version) and content_type (filetype is
        accepted too). Errors raised by the tus protocol itself are plain text, not problems.
      parameters:
        - { name: Tus-Resumable, in: header, required: true, schema: { type: string, enum: ["1.0.0"] } }
        - { name: Upload-Length, in: header, schema: { type: integer, format: int64 } }
        - { name: Upload-Defer-Length, in: header, schema: { type: integer, enum: [1] } }
        - { name: Upload-Metadata, in: header, required: true, schema: { type: string } }
      responses:
        "201":
          description: Upload created.
          headers:
            Location: { schema: { type: string } }
        default:
          $ref: "#/components/responses/Problem"
  /v1/uploads/{upload_id}:
    parameters:
      - name: upload_id
        in: path
        required: true
        schema: { type: string }
    head:
      tags: [raw]
      operationId: getUploadOffset
      summary: How many bytes of the upload the server has. No Authorization header needed.
      security: []
      responses:
        "200":
          description: >-
            Upload-Offset and Upload-Length. Once the upload has become a file, also Sfm-File-Id
            and Sfm-Version-Id.
        default:
          $ref: "#/components/responses/Problem"
    patch:
      tags: [raw]
      operationId: appendToUpload
      summary: Append bytes at Upload-Offset. The request that completes the upload creates the file.
      security: []
      requestBody:
        content:
          application/offset+octet-stream:
            schema: { type: string, format: binary }
      responses:
        "204":
          description: >-
            Bytes stored; Upload-Offset has the new offset. When the upload is complete the reply
            also has Sfm-File-Id and Sfm-Version-Id.
        default:
          $ref: "#/components/responses/Problem"
    delete:
      tags: [raw]
      operationId: cancelUpload
      summary: Abandon an unfinished upload and free its storage.
      security: []
      responses:
        "204":
          description: Upload removed.
        default:
          $ref: "#/components/responses/Problem"
```

Run: `make server-generate && cd server && go build ./internal/store/...`
Expected: `server/internal/store/db/uploads.sql.go` com `CreateUpload`, `GetUploadByToken`, `LockUploadByToken`, `CompleteUpload`, `DeleteUpload` e `DeleteExpiredUploads`; nenhum método novo em `gen.StrictServerInterface`.

- [ ] **Step 4: Implement the `upload` package**

```bash
cd server && go get github.com/tus/tusd/v2@v2.10.2
```

`logbridge.go`: um `golang.org/x/exp/slog.Handler` (o tipo que `handler.Config.Logger` exige; não é o `log/slog`) que repassa cada registro ao `log/slog.Handler` do servidor, descartando os atributos `id`, `path` e `url`, que carregam o segredo. `WithAttrs` filtra do mesmo jeito.

`tus.go` monta o tusd:

```go
store := filestore.New(cfg.Dir)        // github.com/tus/tusd/v2/pkg/filestore
composer := handler.NewStoreComposer() // github.com/tus/tusd/v2/pkg/handler
composer.UseCore(store)
composer.UseTerminater(store)
composer.UseLengthDeferrer(store)
composer.UseLocker(memorylocker.New()) // github.com/tus/tusd/v2/pkg/memorylocker
h, err := handler.NewUnroutedHandler(handler.Config{
	StoreComposer: composer, BasePath: "/v1/uploads/", MaxSize: cfg.MaxSize,
	DisableDownload: true, Cors: &handler.CorsConfig{Disable: true}, Logger: xslog.New(bridge),
	PreUploadCreateCallback: s.beforeCreate, PreFinishResponseCallback: s.beforeFinishResponse,
})
```

Sem `UseConcater`: as extensões anunciadas ficam `creation,creation-with-upload,termination,creation-defer-length`. `filelocker` não serve: trava por arquivo de PID, e num contêiner (sempre PID 1) uma queda deixa travas presas.

- `beforeCreate(ev)`: `auth.Require(ev.Context)`; valida os metadados; resolve a pasta (`Authorize` com `AccessWrite`, viva, pasta); gera o segredo; grava a linha (`token_hash` = SHA-256 hexadecimal do segredo, `device` = `accounts.Session(p.SessionID).DeviceName`, `expires_at` = `Now() + TTL`); devolve `FileInfoChanges{ID: segredo, MetaData: {"name": nome}}` (os metadados do cliente não ficam no disco). Um erro vira `handler.Error{ErrorCode, Message, HTTPResponse: {StatusCode, Body, Header}}` com o que `problem` produz.
- `beforeFinishResponse(ev)`: `Finish(ev.Context, ev.Upload.ID)`; sucesso → cabeçalhos `Sfm-File-Id` e `Sfm-Version-Id`; erro → `handler.Error` com o problema.
- `Register`: `POST /v1/uploads` passa por um `ResponseWriter` que reescreve `Location` para o caminho relativo e tem `Unwrap()`; ele embrulha **por fora** de `h.Middleware(h.PostFile)` (o tusd guarda o `ResponseWriter` que o `Middleware` recebe). `OPTIONS /v1/uploads` é `h.Middleware(http.NotFoundHandler())`. `HEAD`, `PATCH` e `DELETE /v1/uploads/{upload_id}` usam `http.StripPrefix("/v1/uploads/", h.Middleware(h.HeadFile))` e equivalentes, chamados pelos invólucros abaixo, que começam todos por `GetUploadByToken(sha256(r.PathValue("upload_id")))` (sem linha → 404 `upload_not_found`):
  - **HEAD:** linha concluída → responde ele mesmo 200 (`Tus-Resumable: 1.0.0`, `Cache-Control: no-store`, `Upload-Offset`, `Upload-Length`, `Sfm-*`). Senão roda o `HeadFile` do tusd num `ResponseWriter` que só guarda status e cabeçalhos; se ele disse 200 com `Upload-Offset` igual a `Upload-Length`, chama `Finish` e responde como concluído (ou o problema); senão copia a resposta guardada.
  - **PATCH:** linha concluída → 204 com os cabeçalhos de concluído se `Upload-Offset` é o tamanho, 409 `upload_finished` se não. Senão chama o `PatchFile` do tusd por um `ResponseWriter` (com `Unwrap()`) que, ao receber `WriteHeader(204)` sem `Sfm-File-Id` já posto, chama `Finish`: se o upload estava completo (é o retorno antecipado do tusd para um `PATCH` repetido no fim), acrescenta os cabeçalhos; se não (`upload_incomplete`), deixa passar o 204 de um pedaço comum.
  - **DELETE:** linha concluída → 409 `upload_finished`; senão `DelFile` do tusd e, se ele respondeu 204, `DeleteUpload`.

`upload.go`:

- `Finish`, numa transação (`InTx`): `LockUploadByToken` (sem linha → `upload_not_found`); concluída → devolve o `Result` gravado; senão `GetUpload(secret).GetInfo` do tusd, e se `SizeIsDeferred` ou `Offset != Size` → `upload_incomplete`; `blob.Adopter.Adopt(info.Storage["Path"])` (o arquivo vira blob por hard link, sem cópia; um `blob.Store` sem `Adopter` recebe `Put` do arquivo aberto); a pasta de destino é a gravada, se o usuário ainda escreve nela e ela está viva, senão a raiz do espaço pessoal dele; `PutFileTx` com `OnConflict`, nome, MIME, `ClientMTime` e `Device` da linha; `ErrBlobMissing` → `Adopt` de novo e uma segunda tentativa; `CompleteUpload`; commit. Conta as métricas.
- `Cleanup`: percorre `cfg.Dir`; para cada `<segredo>.info`, procura a linha pelo hash do segredo: sem linha (órfão, conta 1), concluída, ou vencida (`expires_at < Now()`) → `Terminate` do tusd (apaga `<segredo>` e `<segredo>.info`); depois `DeleteExpiredUploads(Now())` e soma as linhas. Os dados de um upload concluído não custam espaço extra até lá: o blob é o mesmo inode.

- [ ] **Step 5: Wire the uploads**

`httpapi/uploads.go`: `renderError(ctx context.Context, err error) (int, http.Header, []byte)`, que tem a assinatura de `upload.Problem` e faz o que `WriteError` faz (status por `StatusOf`, corpo de `NewProblem(ctx, ...)`, `WWW-Authenticate: Bearer` para 401, causa no logger de `ctx`) sem escrever; `WriteError` (Task 1) passa a ser `renderError(r.Context(), err)` seguido da escrita, para as duas saídas nunca divergirem. O contexto de um gancho do tusd guarda os valores do contexto da requisição, então o logger e o id da requisição chegam lá. Em `NewHandler`, `if d.Uploads != nil { d.Uploads.Register(mux, renderError) }`. Em `middleware.go`, `AccessLog` passa a registrar `path` como o padrão sem o método (`/v1/uploads/{upload_id}`) quando `r.Pattern` contém `{upload_id}`. Em `wire.go`, `newApp` cria `upload.New(upload.Config{Dir: filepath.Join(cfg.DataDir, "uploads"), MaxSize: cfg.MaxUploadBytes, TTL: cfg.UploadTTL}, ...)`; `deps` passa `Uploads` e, quando `reg` não é `nil`, faz `reg.Registerer().MustRegister(a.uploads.Collectors()...)` (contrato §3.1); `run` chama `Cleanup` a cada hora e registra erros em log. Em `serve.go`, `go app.run(ctx)` antes de começar a servir.

- [ ] **Step 6: Run tests to verify they pass**

Run: `cd server && go mod tidy && go test -race -count=1 ./internal/upload/ ./internal/httpapi/... ./internal/cli/`
Expected: `ok` nos quatro pacotes.

- [ ] **Step 7: Commit**

```bash
git add -A
git commit -s -m "feat(upload): add resumable tus uploads whose URL is the credential"
```

---


### Task 16: Eventos por SSE — `GET /v1/events`

**Files:**
- Modify: `api/openapi.yaml`
- Create: `server/internal/httpapi/events.go`
- Modify: `server/internal/httpapi/server.go`, `server/internal/cli/wire.go`
- Modify (gerado): `server/internal/httpapi/gen/api.gen.go` (só o contrato embutido)
- Test: `server/internal/httpapi/events_test.go`, `server/internal/httpapi/testenv_test.go` (acréscimos)

**Interfaces:**
- Consumes: `events.Hub` com `NewHub`, `Run`, `WaitListening`, `Subscribe`, `Collectors` e `Subscription` (Task 7); `files.Service.AccessibleSpaces` (Task 8); `auth.Require`, `auth.Service.SessionActive` (Tasks 3 e 4); `assertMatchesFileContract` (Task 14); `testEnv.server` (Task 15).
- Produces:
  ```go
  package httpapi

  // New fields of Deps:
  	Events    *events.Hub
  	Heartbeat time.Duration // interval of the SSE comment line; zero means 25s

  // eventsHandler serves GET /v1/events (a raw route).
  func eventsHandler(d Deps) http.Handler
  ```
  ```go
  package cli

  // New field of app, built in newApp with NewHub(store.Pool(), log); run starts hub.Run and
  // the hub's collectors go to the metrics registry:
  	hub *events.Hub
  ```
  Comportamento:
  - Sem principal → 401 `problem+json` (ou 503 com o banco fora), antes de qualquer byte do fluxo.
  - Inscreve o usuário com `AccessibleSpaces`, e só então escreve os cabeçalhos (`Content-Type: text/event-stream`, `Cache-Control: no-cache`, `X-Accel-Buffering: no`), a linha `: connected` e uma linha em branco, e dá `Flush`.
  - Cada mensagem vira `event: <tipo>\ndata: <json>\n\n`, com `Flush` em seguida.
  - A cada `Heartbeat`: `SessionActive(p.SessionID)`; sessão revogada ou vencida encerra o fluxo; senão `: ping\n\n`. Erro de banco nessa checagem não encerra (o próximo batimento tenta de novo).
  - A inscrição fechada pelo hub (cliente lento) ou o fim do contexto da requisição encerram o fluxo e fecham a inscrição.

- [ ] **Step 1: Write the failing tests**

Em `server/internal/httpapi/testenv_test.go`: acrescente à struct `testEnv` o campo

```go
	hub *events.Hub
```

e em `newTestEnv`, logo antes do laço `for _, o := range opts {`:

```go
	e.hub = events.NewHub(st.Pool(), log)
	hubCtx, stopHub := context.WithCancel(ctx)
	hubDone := make(chan struct{})
	go func() {
		_ = e.hub.Run(hubCtx)
		close(hubDone)
	}()
	t.Cleanup(func() { stopHub(); <-hubDone })
	waitCtx, cancelWait := context.WithTimeout(ctx, 10*time.Second)
	defer cancelWait()
	if err := e.hub.WaitListening(waitCtx); err != nil {
		t.Fatal(err)
	}
	d.Events = e.hub
```

`server/internal/httpapi/events_test.go`:

```go
package httpapi_test

type stream struct {
	lines chan string
	resp  *http.Response
}

// openStream connects to /v1/events and waits for the ": connected" comment.
func openStream(t *testing.T, srv *httptest.Server, token string) *stream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" ||
		resp.Header.Get("Cache-Control") != "no-cache" || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("stream = %d %v", resp.StatusCode, resp.Header)
	}
	s := &stream{lines: make(chan string, 100), resp: resp}
	go func() {
		defer close(s.lines)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			s.lines <- sc.Text()
		}
	}()
	if l := s.line(t); l != ": connected" {
		t.Fatalf("first line = %q", l)
	}
	s.line(t) // the blank line after the comment
	return s
}

// line returns the next line, or "<closed>" when the server ended the stream.
func (s *stream) line(t *testing.T) string {
	t.Helper()
	select {
	case l, ok := <-s.lines:
		if !ok {
			return "<closed>"
		}
		return l
	case <-time.After(5 * time.Second):
		t.Fatal("no line within 5 s")
		return ""
	}
}

// event skips heartbeats and returns the next event's name and data.
func (s *stream) event(t *testing.T) (name, data string) {
	t.Helper()
	for {
		l := s.line(t)
		switch {
		case l == "<closed>":
			t.Fatal("stream closed")
		case strings.HasPrefix(l, "event: "):
			name = strings.TrimPrefix(l, "event: ")
		case strings.HasPrefix(l, "data: "):
			data = strings.TrimPrefix(l, "data: ")
		case l == "" && name != "":
			return name, data
		}
	}
}

func TestEventsNeedASession(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	req := request("GET", "/v1/events", "", nil)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if code := problemCode(t, rec, 401); code != "unauthenticated" {
		t.Errorf("code = %q", code)
	}
	// The contract case of this raw route (Task 14's helper). Only the refusal is checked: kin-openapi
	// has no decoder for text/event-stream, so a 200 stream cannot go through ValidateResponse.
	assertMatchesFileContract(t, req, rec)
}

func TestEventsStreamNodeChanges(t *testing.T) {
	// With the metrics middleware in the chain, as serve runs it: flushing must get through it.
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Heartbeat = time.Hour; d.Metrics = metrics.New() })
	a := e.setup()
	srv := e.server()
	s := openStream(t, srv, a.AccessToken)
	id := e.mkdir(a.AccessToken, e.root(a.AccessToken), "Docs")
	name, data := s.event(t)
	if name != "node.changed" || !strings.Contains(data, `"node_id":"`+id.String()+`"`) || !strings.Contains(data, `"op":"node_created"`) {
		t.Errorf("event %q %s", name, data)
	}
}

func TestEventsOnlyReachMembers(t *testing.T) {
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Heartbeat = 200 * time.Millisecond })
	a := e.setup()
	bob := e.addUser(a.AccessToken, "bob@example.com")
	srv := e.server()
	s := openStream(t, srv, bob.AccessToken)
	e.mkdir(a.AccessToken, e.root(a.AccessToken), "Private")
	for range 3 { // three heartbeats and nothing else
		if l := s.line(t); l != ": ping" {
			t.Fatalf("bob received %q", l)
		}
		if l := s.line(t); l != "" {
			t.Fatalf("after the heartbeat: %q", l)
		}
	}
}

func TestEventsEndWhenTheSessionIsRevoked(t *testing.T) {
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Heartbeat = 100 * time.Millisecond })
	a := e.setup()
	other := e.login("admin@example.com", adminPassword)
	srv := e.server()
	s := openStream(t, srv, other.AccessToken)
	if rec := e.call("DELETE", "/v1/me/sessions/"+other.Session.Id.String(), a.AccessToken, nil); rec.Code != 204 {
		t.Fatal(rec.Code)
	}
	deadline := time.After(3 * time.Second)
	for {
		select {
		case l, ok := <-s.lines:
			if !ok {
				return // the server ended the stream
			}
			if l != ": ping" && l != "" {
				t.Fatalf("unexpected line %q", l)
			}
		case <-deadline:
			t.Fatal("the stream of a revoked session is still open")
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test -run 'TestEvents' ./internal/httpapi/`
Expected: FAIL de compilação (`Deps.Events` e `Deps.Heartbeat` não existem).

- [ ] **Step 3: Acrescentar a rota ao contrato**

Em `api/openapi.yaml`, ao fim de `paths:`:

```yaml
  /v1/events:
    get:
      tags: [raw]
      operationId: streamEvents
      summary: Server-sent events for the signed-in user.
      description: >-
        Events: node.changed (space_id, node_id, op, seq), plus the ones later features add.
        A comment line is sent every 25 seconds as a heartbeat. The stream ends when the session
        is revoked, or when the client is too slow to keep up; reconnect and reload what is shown.
      responses:
        "200":
          description: The event stream.
          content:
            text/event-stream:
              schema: { type: string }
        default:
          $ref: "#/components/responses/Problem"
```

Run: `make server-generate && cd server && go build ./...`
Expected: compila.

- [ ] **Step 4: Implement `events.go` and wire the hub**

Conforme as interfaces. Em `NewHandler`, `if d.Events != nil { mux.Handle("GET /v1/events", eventsHandler(d)) }`. O fluxo escreve por `http.NewResponseController(w).Flush()`, que atravessa os invólucros do P01 porque todos têm `Unwrap()` (o de `AccessLog`, P01 Task 4, e o do middleware de métricas, P01 Task 8); `TestEventsStreamNodeChanges` roda com as métricas ligadas, como o `serve`, e prende isso. Em `wire.go`, `newApp` cria o hub e `run` faz `go hub.Run(ctx)`; `deps` passa `Events` e, quando `reg` não é `nil`, faz `reg.Registerer().MustRegister(a.hub.Collectors()...)`.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/httpapi/... ./internal/cli/`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(api): stream node changes to clients over server-sent events"
```

---


### Task 17: `sfm admin user create`

**Files:**
- Create: `server/internal/cli/admin.go`
- Modify: `server/internal/cli/cli.go`
- Test: `server/internal/cli/admin_test.go`

**Interfaces:**
- Consumes: `newApp` e `app.auth` (Task 5, com `files` desde a Task 12, para o usuário ganhar o espaço pessoal); `auth.Service.CreateUser`, `auth.NewUser` (Task 4); `config.Load`, `store.Open`, `store.Migrate` (P01); os auxiliares `run`, `freeAddr`, `getJSON`, `startServe`, `testSecretKey` e `postJSON` (P01 e Task 5).
- Produces:
  ```go
  package cli

  // stdin is where the admin commands read secrets from; tests replace it.
  var stdin io.Reader = os.Stdin

  // runAdmin executes "sfm admin <subcommand>". Exit codes as in Run.
  func runAdmin(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int
  ```
  Comando: `sfm admin user create --email <e-mail> --name <nome> [--role admin|user] [--locale <BCP 47>]`, com a senha lida da primeira linha da entrada padrão (nunca de um argumento, que aparece em `ps`). Papel padrão `user`, idioma padrão `en`. Carrega a configuração, abre o banco com `DBConnectTimeout`, migra se `SFM_AUTO_MIGRATE` (como o `serve`), monta o `app` e chama `CreateUser`.
  - Sucesso → stdout `created user <id> <e-mail> (<papel>)`; código 0.
  - Flag que falta ou subcomando desconhecido → stderr com o uso (`Usage: sfm admin user create --email <email> --name <name> [--role admin|user] [--locale <tag>]`, e `--email is required` quando for o caso); código 2.
  - Erro de validação ou conflito → stderr `sfm: <code>: <detail>`; código 1.
  - O uso geral de `sfm` (`--help`) passa a listar `admin user create`. É assim que uma instalação automatizada cria o primeiro admin sem passar por `POST /v1/setup`; P02 parte B acrescenta `admin import` ao mesmo despacho.

- [ ] **Step 1: Write the failing test**

`server/internal/cli/admin_test.go`:

```go
package cli

// withStdin makes the admin commands read s as their standard input.
func withStdin(t *testing.T, s string) {
	t.Helper()
	stdin = strings.NewReader(s)
	t.Cleanup(func() { stdin = os.Stdin })
}

func TestAdminUserCreate(t *testing.T) {
	env := map[string]string{
		"SFM_DATABASE_URL": pgtest.NewDatabase(t), "SFM_SECRET_KEY": testSecretKey, "SFM_DATA_DIR": t.TempDir(),
	}
	withStdin(t, "correct horse battery staple\n")
	code, out, errs := run(t, context.Background(), env,
		"admin", "user", "create", "--email", "Root@Example.com", "--name", "Root", "--role", "admin")
	if code != 0 || !strings.HasPrefix(out, "created user ") || !strings.Contains(out, "root@example.com (admin)") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errs)
	}

	env["SFM_HTTP_ADDR"] = freeAddr(t)
	stop := startServe(t, env)
	defer stop()
	base := "http://" + env["SFM_HTTP_ADDR"]
	if code, body := getJSON(t, base+"/v1/setup"); code != 200 || body["needed"] != false {
		t.Errorf("setup status = %d %v; a user created by the CLI ends the setup", code, body)
	}
	status, s := postJSON(t, base+"/v1/auth/login", "",
		`{"email":"root@example.com","password":"correct horse battery staple","device_name":"t","platform":"cli"}`)
	if status != 200 || s["access_token"] == "" {
		t.Errorf("login = %d %v", status, s)
	}
}

func TestAdminUserCreateErrors(t *testing.T) {
	env := map[string]string{
		"SFM_DATABASE_URL": pgtest.NewDatabase(t), "SFM_SECRET_KEY": testSecretKey, "SFM_DATA_DIR": t.TempDir(),
	}
	if code, _, errs := run(t, context.Background(), env, "admin", "user", "create", "--name", "X"); code != 2 || !strings.Contains(errs, "--email is required") {
		t.Errorf("without --email: code = %d, stderr = %q", code, errs)
	}
	if code, _, errs := run(t, context.Background(), env, "admin", "frobnicate"); code != 2 || !strings.Contains(errs, "Usage: sfm admin") {
		t.Errorf("unknown admin command: code = %d, stderr = %q", code, errs)
	}
	withStdin(t, "short\n")
	if code, _, errs := run(t, context.Background(), env, "admin", "user", "create", "--email", "a@example.com", "--name", "A"); code != 1 || !strings.Contains(errs, "sfm: invalid_password: ") {
		t.Errorf("short password: code = %d, stderr = %q", code, errs)
	}
	for i, want := range []int{0, 1} {
		withStdin(t, "12345678\n")
		code, _, errs := run(t, context.Background(), env, "admin", "user", "create", "--email", "b@example.com", "--name", "B")
		if code != want || (want == 1 && !strings.Contains(errs, "sfm: email_taken: ")) {
			t.Errorf("create #%d: code = %d, stderr = %q", i+1, code, errs)
		}
	}
	if code, out, _ := run(t, context.Background(), nil, "--help"); code != 0 || !strings.Contains(out, "admin user create") {
		t.Errorf("the usage text must list the admin command: %q", out)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test -run 'TestAdmin' ./internal/cli/`
Expected: FAIL de compilação (`stdin` não existe).

- [ ] **Step 3: Implement `admin.go`**

Conforme a interface: `flag.NewFlagSet("user create", flag.ContinueOnError)` com a saída em `stderr`; a senha é `bufio.NewReader(stdin).ReadString('\n')` sem o fim de linha. Em `cli.go`, o `switch` de `Run` ganha `case "admin": return runAdmin(ctx, args[1:], getenv, stdout, stderr)` e o texto de uso a linha `  admin user create   create a user (password on standard input)`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd server && go test -race -count=1 ./internal/cli/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(cli): add sfm admin user create"
```

---


### Task 18: Fumaça de ponta a ponta e `make ci`

**Files:**
- Modify: `infra/scripts/smoke.sh`, `README.md`
- Test: `infra/scripts/smoke.sh`

**Interfaces:**
- Consumes: a pilha de desenvolvimento com a chave e o volume `data` (Task 2); todas as rotas deste plano; `make ci` (P01, Task 10).
- Produces:
  - Os passos 9 a 20 do `smoke.sh`. Eles deixam para os planos seguintes as variáveis de shell `token` (token de acesso do admin, válido por 15 min), `root_id`, `folder_id` e `file_id`, e os auxiliares `authed`, `code_of` e `header_of`.
  - `make ci` verde com o P02 parte A inteiro.

- [ ] **Step 1: Write the failing test**

Em `infra/scripts/smoke.sh`, logo antes de `echo "SMOKE PASS"`, acrescente:

```bash
# --- P02 part A. Later steps may use: $token (the admin's access token), $root_id, $folder_id, $file_id.
command -v jq >/dev/null || fail "jq is required"
authed() { curl -fsS -H "Authorization: Bearer $token" "$@"; }
code_of() { curl -s -o /dev/null -w '%{http_code}' "$@" || true; }
header_of() { tr -d '\r' | awk -v h="$1" 'tolower($1) == tolower(h) ":" { print $2 }'; }

echo "9. server-info announces files; setup is required"
curl -fsS "$api/v1/server-info" | jq -e '(.features | index("files")) != null and .limits.max_upload_bytes == 53687091200' >/dev/null \
  || fail "server-info features or limits"
curl -fsS "$api/v1/setup" | jq -e '.needed == true' >/dev/null || fail "setup status"

echo "10. first admin; a second setup is refused"
admin_email="admin@smoke.test"
admin_password="smoke-$RANDOM-$RANDOM-$RANDOM"
setup_body="{\"email\":\"$admin_email\",\"name\":\"Smoke\",\"password\":\"$admin_password\",\"device_name\":\"smoke\",\"platform\":\"cli\"}"
token="$(curl -fsS -H 'Content-Type: application/json' -d "$setup_body" "$api/v1/setup" | jq -r .access_token)"
[ -n "$token" ] && [ "$token" != null ] || fail "setup"
[ "$(code_of -H 'Content-Type: application/json' -d "$setup_body" "$api/v1/setup")" = 409 ] || fail "second setup"

echo "11. the token works and is required"
authed "$api/v1/me" | jq -e --arg e "$admin_email" '.email == $e and .role == "admin"' >/dev/null || fail "/v1/me"
[ "$(code_of "$api/v1/me")" = 401 ] || fail "/v1/me without a token"

echo "12. personal space"
root_id="$(authed "$api/v1/spaces" | jq -r '.items[0].root_id')"
[ -n "$root_id" ] && [ "$root_id" != null ] || fail "no personal space"

echo "13. folder"
folder_id="$(authed -H 'Content-Type: application/json' -d "{\"parent_id\":\"$root_id\",\"name\":\"Smoke\"}" "$api/v1/folders" | jq -r .id)"
[ -n "$folder_id" ] && [ "$folder_id" != null ] || fail "create folder"

echo "14. resumable upload"
content="smoke test content $RANDOM"
len=${#content}
meta="name $(printf 'smoke.txt' | base64),parent_id $(printf '%s' "$folder_id" | base64)"
loc="$(curl -fsS -o /dev/null -D - -X POST -H "Authorization: Bearer $token" -H 'Tus-Resumable: 1.0.0' \
  -H "Upload-Length: $len" -H "Upload-Metadata: $meta" "$api/v1/uploads" | header_of Location)"
[ -n "$loc" ] || fail "upload creation"
file_id="$(printf '%s' "$content" | curl -fsS -o /dev/null -D - -X PATCH -H 'Tus-Resumable: 1.0.0' -H 'Upload-Offset: 0' \
  -H 'Content-Type: application/offset+octet-stream' --data-binary @- "$api$loc" | header_of Sfm-File-Id)"
[ -n "$file_id" ] || fail "the upload did not become a file"

echo "15. retrying the finished upload returns the same file"
again="$(curl -fsS -o /dev/null -D - -X PATCH -H 'Tus-Resumable: 1.0.0' -H "Upload-Offset: $len" \
  -H 'Content-Type: application/offset+octet-stream' --data-binary '' "$api$loc" | header_of Sfm-File-Id)"
[ "$again" = "$file_id" ] || fail "retry gave '$again', want $file_id"

echo "16. signed content URL and Range"
content_url="$(authed "$api/v1/files/$file_id" | jq -r .content_url)"
[ "$(curl -fsS "$api$content_url")" = "$content" ] || fail "content through the signed URL"
[ "$(curl -fsS -H 'Range: bytes=0-4' "$api$content_url")" = "${content:0:5}" ] || fail "Range"

echo "17. content survives a restart (data volume)"
dc restart server >/dev/null && wait_status "$api/readyz" 200 30 || fail "server did not come back"
[ "$(curl -fsS "$api$content_url")" = "$content" ] || fail "content lost after a restart"

echo "18. trash and restore"
[ "$(code_of -X DELETE -H "Authorization: Bearer $token" "$api/v1/nodes/$file_id")" = 204 ] || fail "trash"
authed "$api/v1/trash" | jq -e --arg id "$file_id" 'any(.items[]; .id == $id)' >/dev/null || fail "not in the trash"
authed -X POST "$api/v1/nodes/$file_id/restore" | jq -e '.trashed_at == null' >/dev/null || fail "restore"

echo "19. events stream"
events="$(mktemp)"
curl -sN -H "Authorization: Bearer $token" "$api/v1/events" >"$events" &
sse=$!
for _ in $(seq 20); do grep -q '^: connected' "$events" && break; sleep 0.5; done
authed -H 'Content-Type: application/json' -d "{\"parent_id\":\"$root_id\",\"name\":\"Events\"}" "$api/v1/folders" >/dev/null \
  || fail "folder for the events step"
for _ in $(seq 20); do grep -q '^event: node.changed' "$events" && break; sleep 0.5; done
kill "$sse" 2>/dev/null || true
grep -q '^event: node.changed' "$events" || { rm -f "$events"; fail "no node.changed event"; }
rm -f "$events"

echo "20. logout ends a session (another one: \$token stays valid for later steps)"
login_body="{\"email\":\"$admin_email\",\"password\":\"$admin_password\",\"device_name\":\"smoke-2\",\"platform\":\"cli\"}"
other="$(curl -fsS -H 'Content-Type: application/json' -d "$login_body" "$api/v1/auth/login" | jq -r .access_token)"
[ "$(code_of -X POST -H "Authorization: Bearer $other" "$api/v1/auth/logout")" = 204 ] || fail "logout"
[ "$(code_of -H "Authorization: Bearer $other" "$api/v1/me")" = 401 ] || fail "token still valid after logout"
```

- [ ] **Step 2: Run test to verify it passes, or see what fails**

Run: `make smoke`
Expected: os passos 1 a 20 passam e a última linha é `SMOKE PASS`. Se um passo falhar, a mensagem `SMOKE FAIL: <motivo>` e as últimas linhas do log do `server` dizem qual tarefa revisitar; o passo 15 é a prova de ponta a ponta do item 1 do Review Focus.

- [ ] **Step 3: Documentar o primeiro acesso no `README.md`**

Na seção "Quick start", depois de `make dev-up`: o servidor começa sem usuários; o primeiro admin vem de `POST /v1/setup` (o app faz isso na primeira conexão) ou de `docker compose -f infra/compose/docker-compose.yml --env-file infra/compose/.env exec server sfm admin user create --email <e-mail> --name <nome> --role admin`, que lê a senha da entrada padrão.

- [ ] **Step 4: Run the full local gate**

Run: `git add -A && make ci`
Expected: código de saída 0. `server-check-generated` sem diferenças, `server-lint` e `server-license-check` sem achados (tusd é MIT; `golang.org/x/crypto`, `x/exp`, `x/text` e `x/time` são BSD-3-Clause), `server-test` com `ok` em todos os pacotes, e `SMOKE PASS` no fim.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "test(infra): extend the smoke test to accounts, uploads, content and events"
```

---


## Pendências de interface

O que este plano precisou e o contrato não dá, ou onde ele diverge do contrato. Tudo é acréscimo; nenhuma assinatura do §4 mudou.

1. **Onde moram tipo de mídia e categoria.** Resolvido: o contrato §4.5 traz `files.SetMediaKind` (chamado pelo `probe` do P02 parte B) e `files.SetCategory` (chamado pelo P05, na análise e na correção à mão), com as assinaturas da Task 11. As listagens filtram por `file_versions.media_kind` e `file_versions.category` da versão atual, nulos aqui. Quando o valor muda, os dois gravam `node_updated` do nó da versão na própria transação (`TestSetMediaKindAndCategoryLogTheChange`, Task 11): o índice do P06 só acompanha o log `changes`, e sem isso ficaria com o tipo vazio ou a categoria velha. Pedido ao contrato: dizer isso no comentário de §4.5 e acrescentar "media kind, category" ao comentário de `NodeUpdated` em §4.6.
2. **Guarda dos blobs** (`files.ClaimBlob`, `files.ReleaseBlob`, `files.BlobInUse`, `files.ErrBlobMissing`, Task 9). Resolvido: está no contrato §4.5 com estas assinaturas. Quem guarda hashes de blob nas próprias tabelas (o áudio das notas de voz no P05; o P02 parte B guarda os artefatos no Postgres e não precisa, contrato §4.9) chama `ClaimBlob` na transação que grava a referência, registra um `BlobInUse` que consulta a sua tabela e chama `ReleaseBlob` em vez de `blob.Store.Delete` quando solta a referência.
3. **Chaves estrangeiras para `nodes` e `file_versions` em outros planos.** Resolvido: o contrato §3.3 exige `ON DELETE CASCADE`, e o P02 parte B (`pipeline_runs`, `artifacts`, `imports`, `import_entries`) e o P05 (`analyses`, `notes`, `chunks`) o seguem; sem isso `Purge`, `PurgeExpired` e `PruneVersions` falhariam com violação de chave estrangeira.
4. **`PutFileParams.Device`** (campo novo, ainda fora do contrato). `files.PutFileTx` está no contrato §4.5 (resolvido). O importador do P02 parte B usa `PutFile`.
5. **Tipos de visão** `files.NodeView`, `files.NodeRef`, `files.Space`, `files.VersionView`, `files.TagCount` e `files.Page[T]`, mais os métodos das rotas (`View`, `CreateFolder`, `Update`, `Copy`, `Trash`, `Restore`, `Purge`, `Children`, `Trashed`, `ListFiles`, `File`, `Versions`, `RestoreVersion`, `SetFileTags`, `CreateTag`, `ListTags`, `SetFavorite`, `Spaces`, `CreatePersonalSpaceTx`). As structs `Node` e `Version` do contrato ficaram como estão: o que a API mostra a mais (tamanho, MIME, ancestrais, dispositivo, autor, versão atual) mora nas visões.
6. **`auth`** ganhou `WithFailure` (o 503 em vez de 401 com o banco fora), o serviço de contas inteiro (`auth.Service`, `User`, `Session`, `Device`, `NewUser`, `Issued`, `UserChanges`, `MeChanges`, `RefreshGrace`), `Tokens` e os construtores `NewTokens` e `NewContentSigner`, nenhum no contrato. O gancho `auth.Service.OnUserCreated` é como `files` dá o espaço pessoal a cada usuário sem um pacote importar o outro em círculo.
7. **Log de mudanças.** Resolvido: o contrato §4.6 já registra `changes.AppendMany` e a regra de uma entrada por nó para lixeira, restauração, purga e cópia (a purga precisa: depois dela não há como expandir a pasta); mover e renomear continuam com uma entrada só para a pasta.
8. **`events.Hub`.** `NewHub(pool, log)` e `Run` estão no contrato §4.7 (resolvido). Continuam acréscimos `WaitListening`, `Subscribe`, `Subscription`, `Message`, `Channel`, `SubscriberBuffer` e `Collectors`. Todo processo que publica (o `worker` do P02 parte B) roda `Run`, porque é ele que envia o `pg_notify`.
9. **Rotas públicas e rotas com URL assinada.** Resolvido: o §3.2 agora lista `GET` e `POST /v1/setup` e as operações tus `HEAD`, `PATCH` e `DELETE` em `/v1/uploads/{upload_id}` (a URL é a credencial) como públicas (`security: []`), e dá a `GET /v1/files/{id}/content` (token de acesso ou `t`) a forma `security: [{bearerAuth: []}, {}]` com o parâmetro de consulta `t`, a mesma da miniatura do P02 parte B e do áudio das notas do P05.
10. **Rotas e schemas além da spec e do §4.13:** `PATCH /v1/me` (nome, idioma e troca de senha) não está no §8.3 da spec; o §4.13 lista `/v1/me` sem métodos. `GET /v1/setup` responde `{"needed": bool}` como o §4.13 pede. Schemas acrescentados: `UserRole`, `Platform`, `UserPage`, `SessionPage`, `AuthSession`, `SetupStatus` e os corpos de requisição; `SpacePage`, `NodeKind`, `NodeSort`, `NodeRef`; `MediaKind`, `FileSort`, `TagSource`, `TagInput`, `TagCount`, `TagCountPage`, `FileVersionPage`.
11. **`httpapi`:** `WriteError(w, r, err)` e `ClientIP(r)` têm as assinaturas do contrato (§3.2; resolvido). As rotas `raw` deste plano (conteúdo, tus, SSE) têm o caso de contrato lido de `api/openapi.yaml` em disco, como o §3.2 corrigido pede, pelo auxiliar de teste `assertMatchesFileContract` (Task 14), que o P05 reusa. Acréscimos: `WithLogger(ctx, log)`, porque `WriteError` não recebe logger e o tira do contexto (o `NewHandler` o põe lá; quem chamar `WriteError` fora da cadeia cai em `slog.Default()`); `ResolveClientIP(trusted)`, o middleware que calcula `ClientIP`; `Deps.TrustedProxies []netip.Prefix`. O `AccessLog` do P01 ganhou o atributo `client_ip` e passou a esconder o segmento `{upload_id}`; ninguém mais mexe no pacote `metrics` (coletores entram por `Registerer()`).
12. **`config.Secret` e `config.Proxies`** são tipos novos no pacote do P01, os dois `string` para `Config` continuar comparável com `==` (os testes do P01 comparam assim). P04 lê `cfg.SecretKey` por `[]byte(...)` para o seu `secrets.Keyring`, ou usa o `app.keyring` da raiz de composição; `cfg.TrustedProxies.Prefixes()` dá a lista de `SFM_TRUSTED_PROXIES`.
13. **Raiz de composição.** Resolvido: o contrato §3.3 fixa `cli.newApp(cfg, st, log)`; `(*app).run` (Task 5, crescendo até a Task 16) é acréscimo. O P02 parte B monta `serve`, `worker` e `admin import` a partir dela (`newBackground`, Task 13 dele).
14. **"Admin inicial" por variável** (spec §15.1): o contrato não tem a variável. O plano cobre o caso com `POST /v1/setup` e com `sfm admin user create`, que lê a senha da entrada padrão.
15. **Limpeza de uploads vencidos.** Resolvido pelo P02 parte B: aqui ela roda num `ticker` de hora em hora dentro de `app.run`, e a Task 13 dele a troca pela tarefa `uploads-cleanup` de `Queue.Every`, deixando o `run` só com o `hub.Run`.
16. **`file` nos filhos de uma pasta** (pedido do P08; spec §14.2 e §14.3). `GET /v1/nodes/{id}/children` traz, em cada arquivo, a propriedade opcional `file` do schema `Node`: o mesmo `File` de `GET /v1/files/{id}`, montado por `Hydrate` uma vez por página (`NodeView.File`, Tasks 11 e 13). Assim o `pipeline` do P02 parte B e a `analysis` do P05, que entram por `Hydrate` e `toFile`, aparecem na listagem sem mudança neles. Pastas e as outras rotas de nó (`GET /v1/nodes/{id}`, criar, mover, copiar, restaurar, lixeira) não trazem o campo. Os planos dos apps (P08, P09) leem `item.file` em vez de buscar arquivo por arquivo. Pedido ao contrato: citar a propriedade em §4.5, ao lado de `FileView`.
17. **Datas das pastas enviadas do desktop** (spec §14.2; pedido opcional do P08, não feito). `CreateFolderRequest` não tem data do cliente e `nodes` não tem coluna para ela, então uma pasta enviada do desktop nasce com a data do servidor. Fazer pede uma coluna `nodes.client_mtime` (migração `00012`), o campo em `NodeView` e no schema `Node`, `client_mtime` opcional em `CreateFolderRequest` e um parâmetro novo em `files.Service.CreateFolder` (oito chamadas nos testes deste plano); o importador do P02 parte B, que cria pastas por `EnsureFolder`, perderia as datas do mesmo jeito. Fica para uma revisão do P02 parte A antes do P08.

## Fora do escopo

- Fila de jobs, `worker`, `probe`, miniaturas, o agendamento de `PurgeExpired` e `PruneVersions` e `sfm admin import`: P02 parte B.
- Qualquer IA, análise, notas, Qdrant ou busca: P04 em diante. `SetAITags` existe e é testado, mas nada neste plano o chama.
- Interface e rotas para espaços compartilhados (convidar, papéis de `editor` e `viewer`): o modelo de dados está pronto, a v1 só expõe o espaço pessoal (spec §3, não-objetivos).
- Excluir usuário (só desativar), recuperação de senha por e-mail e verificação de e-mail.
- Calcular o hash durante o upload: o `PATCH` final de um arquivo grande espera o SHA-256 do arquivo inteiro; se a conexão cair nesse meio-tempo, o `HEAD` seguinte devolve o arquivo pronto.
- Driver S3 para blobs e limpeza de linhas antigas de `sessions` revogadas ou vencidas.
- Push e pull request: o plano termina com o branch `p02a-accounts-files` local e `make ci` verde.
