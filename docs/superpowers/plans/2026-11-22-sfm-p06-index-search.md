# SFM P06 — Índice e busca — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Tornar todo arquivo do SFM encontrável pelo significado e pelo nome: um índice no Qdrant que só o pacote `index` escreve, mantido em sincronia a partir do log `changes`, sempre reconstruível do Postgres, e a busca (`POST /v1/search`, `GET /v1/suggest`, `GET /v1/files/{id}/similar`) com embedding, recuperação híbrida, rerank e modo degradado declarado, mais a administração do índice.

**Architecture:** `lexical` transforma texto em termos e no vetor esparso (tokenizador próprio, índice por hash, frequência saturada; o Qdrant aplica o IDF). `index` é o único escritor do Qdrant: cada alvo de índice é um par de coleções físicas com modelo de embedding congelado, estado e cursor próprios; o sincronizador lê `changes` em ordem para cada alvo que não está em retirada e materializa o estado do Postgres (payload e vetor esparso na hora); o job `index_backfill` completa os vetores densos e refaz cartões em lote; o job `reindex` preenche um alvo novo a partir do Postgres e a manutenção troca os aliases de forma atômica quando as condições da spec valem; um verificador periódico compara Postgres e Qdrant. `search` só lê: entendimento opcional da consulta em paralelo, embedding com cache curto, duas pré-buscas com fusão RRF, rerank com o nome do arquivo, corte calibrado, agrupamento por arquivo, hidratação por `files.Hydrate` e páginas sobre um conjunto de candidatos guardado em memória. A sugestão por nome é uma consulta de trigramas no Postgres.

**Tech Stack:** Go 1.27 · Qdrant 1.19.2 (imagem `qdrant/qdrant:v1.19.2`, Apache-2.0) · `github.com/qdrant/go-client` v1.20.2 (Apache-2.0; traz `google.golang.org/grpc` v1.85.0, Apache-2.0, e `google.golang.org/protobuf` v1.36.12, BSD-3-Clause) · `golang.org/x/text` v0.44.0 (BSD-3-Clause; só `unicode/norm`) · `github.com/testcontainers/testcontainers-go/modules/qdrant` v0.45.0 (MIT; só em teste) · PostgreSQL 18 com as extensões `pg_trgm` e `unaccent` (contrib, licença PostgreSQL; rodam no servidor de banco e não são ligadas ao binário) · e as do P01, sem mudança de versão: pgx v5.13.0, sqlc v1.31.1, goose v3.30.1, oapi-codegen v2.9.0, kin-openapi v0.153.0, google/uuid v1.6.0, testcontainers-go v0.45.0, e o `prometheus/client_golang` que o P01 já usa.

**Spec:** `docs/superpowers/specs/2026-11-22-sfm-design.md` — este plano implementa a linha P06 do §19: todo o §12 (coleções e payload, tipos de chunk, vetor esparso, sincronização e reindexação), §13.1, §13.2, §13.3 e §13.5 (regra da busca, pipeline, modo degradado, parecidos; o §13.4 é do P07), §5.3, as tabelas `index_targets` e `index_points` do §8.2 e, do §8.3, a linha "Busca" menos `/v1/ask` e a parte de índice da linha "Admin". Contrato entre planos: `docs/superpowers/plans/2026-11-22-sfm-plan-contract.md`; este plano é dono de `lexical`, `index`, `search`, `testutil/qdranttest`, das migrações `00050`–`00059`, das rotas e schemas de busca do §4.13, do evento `index.progress`, dos jobs `index_backfill` e `reindex`, do serviço `qdrant` do Compose, de `sfm admin reindex` e do recurso `search`.

## Global Constraints

Valem todas as do P01 (licença Apache-2.0 e cabeçalho SPDX de duas linhas em todo arquivo-fonte; dependências só Apache-2.0, MIT, BSD, ISC, Zlib ou MPL-2.0; inglês em tudo que vai para o repositório; Conventional Commits com `git commit -s`; módulo `github.com/syvoray/sfm/server`; `api/openapi.yaml` em OpenAPI 3.0.3 como fonte única; código gerado versionado e nunca editado à mão; JSON em `snake_case`; erros em `application/problem+json`; datas em RFC 3339 UTC; UUIDv7 gerado no servidor; configuração só por `SFM_*`; sem telemetria). Mais as deste plano:

- Trabalho no branch `p06-index-search`, criado a partir de `main` com P01, P02 (partes A e B), P04 e P05 integrados.
- **Um só escritor.** Só o pacote `index` escreve no Qdrant. `search`, `httpapi`, `cli` e o pipeline nunca chamam `Upsert`, `SetPayload`, `UpdateVectors`, `Delete*`, `CreateCollection` nem `UpdateAliases`.
- **Qdrant sempre reconstruível.** Cada ponto é função do Postgres. Nada lido do Qdrant é gravado no Postgres, exceto a cópia de vetores densos entre alvos do mesmo modelo, que só acontece quando o texto vetorizado é idêntico (mesmo `content_hash`).
- **Regra da busca (spec §13.1).** Toda busca vetorial passa por `search.Service`, que gera o vetor da consulta com a função `embed` e reordena com a função `rerank`. Nenhum parâmetro, de cliente ou de servidor, pula uma das duas. Quando uma falta, a resposta leva o aviso em `degraded` ou, com `SFM_SEARCH_STRICT=true`, vira 503.
- **Autorização.** Toda consulta ao Qdrant filtra `space_id` pelos espaços que o usuário pode ler e `trashed = false`; todo resultado passa por `files.Hydrate` antes de sair. Quem não pode ler um arquivo recebe `apperr.NotFound`.
- O código nunca cita um modelo: fala com `ai.Service` por função (`embed`, `rerank`, `chat`).
- Constantes de enum geradas pelo oapi-codegen mudam de nome quando outro plano acrescenta um enum com o mesmo valor. Este plano nunca cita uma: converte com `gen.DegradedCode(s)`, `gen.IndexTargetState(s)` e semelhantes.
- Nenhuma coluna que o Go deste plano lê ou grava é anulável: o "nenhum" de um UUID é `uuid.Nil`. Assim o código gerado é o mesmo com ou sem `emit_pointers_for_null_types` no `sqlc.yaml`.
- Valores da spec, usados como padrão: prefixo `sfm`; pré-busca densa e esparsa de 100 cada; 64 candidatos para o rerank (no máximo `RerankMaxDocs` do reranker); até 3 trechos por arquivo; prazo de 1,5 s para o entendimento da consulta; distância cosseno; quantização escalar int8 por padrão.
- Migrações deste plano: `00050_index.sql` e `00051_suggest.sql`. Consultas sqlc em `internal/store/queries/index.sql`, `index_nodes.sql` e `search.sql`. As tabelas `nodes` e `file_versions` do P02 são lidas, nunca escritas; `index_points` não tem chave estrangeira para `nodes` (ver "Pendências de interface").
- Variáveis deste plano (contrato §3.6): `SFM_QDRANT_URL`, `SFM_QDRANT_API_KEY`, `SFM_QDRANT_TLS`, `SFM_QDRANT_PREFIX`, `SFM_SEARCH_STRICT`, `SFM_SEARCH_RERANK_CANDIDATES`, `SFM_EMBED_DIMENSIONS`.
- Métricas só por `metrics.Registry.Registerer()` (P01).
- O serviço `qdrant` do Compose roda com `QDRANT__TELEMETRY_DISABLED=true`: o Qdrant envia estatísticas de uso por padrão, e o projeto não tem telemetria.
- Versões fixadas: as da seção Tech Stack, resolvidas em 2026-11-22. Só use outra se a fixada não compilar, e registre o motivo na mensagem do commit.

## Review Focus

Falhas que a spec implica e que mais provavelmente mordem quem usa. Cada linha aponta o teste que a prende.

1. **Consulta sem nenhum termo útil** (`o que é?`, `???`, só emoji). Esperado: nada de 500. O vetor esparso vazio não vai ao Qdrant; a busca segue só pelo denso; sem embedding, a resposta é vazia e traz o aviso. Testes: `TestEmptyVector` (Task 3), `TestSearchQueryWithoutTerms` (Task 15).
2. **Qdrant fora do ar.** Esperado: `POST /v1/search` e `/similar` respondem 503 `index_unavailable`, nunca 500; `GET /v1/suggest`, upload e navegação seguem; o sincronizador não avança o cursor e retoma sozinho, sem perder mudança. Testes: `TestDialDoesNotContactTheServer` (Task 2), `TestSyncKeepsCursorWhenQdrantIsDown` (Task 10), `TestSearchQdrantDownIs503` (Task 15), o último passo do P06 no `smoke.sh` (Task 22).
3. **Sugestão com `%`, `_` ou `\`** (`100%_real.txt`, `IMG_2034`). Esperado: casam literalmente; `%` sozinho não lista todos os arquivos. Teste: `TestSuggestEscapesWildcards` (Task 18).
4. **Nome ou texto extraído com UTF-8 inválido.** O cliente do Qdrant entra em pânico em `NewValueMap` com uma string assim. Esperado: o arquivo é indexado com `U+FFFD` no lugar e o sincronizador segue. Testes: `TestPayloadSanitizesInvalidUTF8` (Task 6), `TestReconcileSanitizesInvalidUTF8` (Task 9).
5. **Cursor de página reaproveitado por outro usuário, adulterado ou vencido.** Esperado: 422 `cursor_invalid`, nunca resultados de outra pessoa. Testes: `TestCursorFromAnotherUserIsInvalid` e `TestTamperedCursorIsInvalid` (Task 16).

Outras bordas que os testes das tarefas já cobrem: arquivo de outro espaço ou na lixeira nunca aparece (Task 15), pasta renomeada com descendentes (Task 10), renomeação no meio de um embedding em lote (Task 11), um nó que falha sempre não trava o índice (Task 10), troca de modelo de embedding durante o uso (Task 13).

## Fatos verificados em 2026-11-22

Rodados nesta máquina (Go 1.27.0, darwin/arm64), em pastas descartáveis com as versões fixadas. O Docker desta máquina parou de responder no meio do trabalho: nada abaixo dependeu de um contêiner, e tudo o que precisa de um vai para "A verificar no início".

- **Versões resolvidas.** `go get github.com/qdrant/go-client@v1.20.2` resolve `google.golang.org/grpc v1.85.0` e `google.golang.org/protobuf v1.36.12`; `golang.org/x/text v0.44.0`; `github.com/testcontainers/testcontainers-go v0.45.0` e `.../modules/qdrant v0.45.0`.
- **Licenças**, lidas do `LICENSE` de cada módulo no cache: go-client e grpc Apache-2.0; protobuf e x/text BSD-3-Clause; `testcontainers-go/modules/qdrant` MIT.
- **Nomes do cliente do Qdrant.** Um programa que usa todos os nomes do go-client citados neste plano compila (`go vet`) contra a v1.20.2: `Config{Host, Port, APIKey, UseTLS, SkipCompatibilityCheck, PoolSize, Logger}`, `NewVectorsConfigMap`, `VectorParams{Size, Distance, OnDisk}`, `NewSparseVectorsConfig`, `SparseVectorParams{Modifier: Modifier_Idf.Enum()}`, `NewQuantizationScalar`, `NewQuantizationBinary`, `CreateFieldIndexCollection` com `NewPayloadIndexParamsUUID(&UuidIndexParams{IsTenant})`, `GetCollectionInfo` e os getters usados nos testes, `CollectionExists`, `UpdateAliases` com `NewAliasDelete`/`NewAliasCreate`, `Upsert` com `NewVectorsMap`, `NewVectorDense`, `NewVectorSparse`, `OverwritePayload`, `SetPayload`, `UpdateVectors`, `DeleteVectors` com `VectorsSelector`, `Delete` com `NewPointsSelectorFilter`, `UpdateBatch` com `NewPointsUpdateSetPayload`, `ScrollAndOffset`, `Get` com `NewWithVectorsInclude`, `Count`, `NewHasVector`, `NewHasID`, `NewMatch`, `NewMatchBool`, `NewMatchKeywords`, `NewDatetimeRange`, `Query` com `PrefetchQuery{Query, Using, Filter, Limit, Params}`, `NewQueryDense`, `NewQuerySparse`, `NewQueryFusion(Fusion_RRF)`, `SearchParams{Quantization: &QuantizationSearchParams{Rescore, Oversampling}}`, `TryValueMap`. O cliente 1.20 também tem campos `Memory` ao lado de `OnDisk` e `AlwaysRam`; o plano não os usa, porque o servidor fixado é o 1.19.
- **Auxiliar `qdranttest`.** A versão da Task 1 compila (`go vet`) contra testcontainers-go v0.45.0 com `tcqdrant.Run`, `testcontainers.WithWaitStrategyAndDeadline`, `wait.ForListeningPort("6334/tcp")` e `GRPCEndpoint`; a execução, que precisa do Docker, é o Step 7 da Task 1.
- **Cliente sem servidor.** `qdrant.NewClient` com `SkipCompatibilityCheck: true` volta na hora, sem contatar a porta; `HealthCheck` numa porta fechada dá `codes.Unavailable`. Com `APIKey` e sem TLS, o cliente registra avisos com `without TLS` (três linhas com o pool padrão) e nunca a chave, nem no log nem no erro. `NewValueMap` entra em pânico com uma string de UTF-8 inválido; `TryValueMap` devolve o erro `invalid UTF-8 in string: ...`; a mesma string passada por `strings.ToValidUTF8(s, "�")` é aceita.
- **`lexical`.** Os testes da Task 3, com o texto idêntico ao do plano, passam contra a implementação descrita lá (`go test -v`: `TestTokenize`, `TestFold`, `TestTermIndexIsFNV1a32`, `TestDocumentSaturatesTermFrequency`, `TestQueryWeighsEachTermOnce`, `TestEmptyVector`).
- **Valores fixos dos testes.** `uuid.NewSHA1(7f6b3f4e-2a1c-4d6e-9b0a-5c3e8d1f2a47, 018f3b5e-7c1a-7000-8000-000000000001[:])` é `fd8cd84f-af8c-5b67-a088-b31e66c20d0a` (versão 5); os 32 primeiros dígitos do SHA-256 de `abc` são `ba7816bf8f01cfea414140de5dae2223`.
- **sqlc v1.31.1** gera, a partir das migrações deste plano e de substitutos das tabelas `settings`, `nodes` e `file_versions`, as consultas das Tasks 4, 7, 13 e 18 com os tipos listados nelas: nenhum ponteiro, `timestamptz` como `time.Time`, `uuid` como `uuid.UUID`, arrays como fatias, `VersionLabels` com duas `string`. Um `unnest` com vários argumentos é recusado com `function unnest(unknown, unknown, unknown) does not exist`; por isso as consultas usam um `unnest` por coluna. O sqlc analisa o SQL com o parser do Postgres, então a sintaxe de `00051_suggest.sql` (função com corpo `RETURN`, índice GIN com `gin_trgm_ops`, operador `<%`) foi aceita; o comportamento no servidor fica para V2.
- **oapi-codegen v2.9.0** gera, dos fragmentos das Tasks 19 e 20 (com `File`, `FilePage`, `Locator` e `Problem` substitutos), os tipos, as constantes de enum, os objetos de requisição e resposta e os métodos de `StrictServerInterface` citados nessas tarefas.
- **Compose.** `docker compose config -q` (só lê o arquivo, não fala com o daemon) aceita o serviço `qdrant` da Task 22 com o volume e as dependências.
- **Revisão de coerência (2026-11-22).** `TestEmbedInputFitsTheChunkerBudget` (Task 11), como está escrito, passou numa pasta descartável contra uma implementação de `EmbedInput` que segue a Task 11 e o `EstimateTokens` do P05 (um token a cada três bytes). `TestOperationTagsAreDeclared` (Task 19), com kin-openapi v0.153.0, falha com `GET /v1/admin/index uses the tag "index", missing from the top-level tags` num contrato sem a etiqueta e passa com ela. `TestSearchCapsTheCandidatesAtTheRerankerLimit` (Task 16) precisa do Qdrant e não rodou.

## A verificar no início

A Task 1 roda estes comandos, da raiz do repositório, antes de qualquer código. O que divergir do esperado vai para "Pendências de interface", com o ajuste que as tarefas seguintes farão. Os contêineres descartáveis usam o prefixo `sfm-v-` e são removidos no fim de cada item.

**V1. Qdrant 1.19.2 em execução** (o que a brief pede para rodar e o Docker não deixou). Pela API REST, sem código:

```bash
docker run -d --rm --name sfm-v-qdrant -p 127.0.0.1:16333:6333 -e QDRANT__TELEMETRY_DISABLED=true qdrant/qdrant:v1.19.2
Q=http://127.0.0.1:16333; J='Content-Type: application/json'
sleep 5; curl -s $Q/ | jq -r .version                                                     # 1.19.2
docker logs sfm-v-qdrant 2>&1 | grep -i telemetry                                         # a line saying reporting is disabled
for c in v w; do curl -s -X PUT $Q/collections/$c -H "$J" -d '{
  "vectors": {"dense": {"size": 4, "distance": "Cosine", "on_disk": true}},
  "sparse_vectors": {"lex": {"modifier": "idf"}}, "on_disk_payload": true,
  "quantization_config": {"scalar": {"type": "int8", "quantile": 0.99, "always_ram": true}}}' | jq -r .status; done   # ok ok
for i in 1 2; do curl -s -X PUT "$Q/collections/v/index?wait=true" -H "$J" \
  -d '{"field_name": "space_id", "field_schema": {"type": "uuid", "is_tenant": true}}' | jq -r .status; done          # ok ok (idempotent)
curl -s $Q/collections/v | jq -c '.result.payload_schema.space_id'                        # {"data_type":"uuid","params":{"type":"uuid","is_tenant":true},...}
S='"space_id": "018f3b5e-7c1a-7000-8000-0000000000aa", "trashed": false'
curl -s -X PUT "$Q/collections/v/points?wait=true" -H "$J" -d '{"points": [
  {"id": "018f3b5e-7c1a-7000-8000-000000000001", "vector": {"lex": {"indices": [1, 7], "values": [1, 1]}}, "payload": {'"$S"', "node_id": "n1"}},
  {"id": "018f3b5e-7c1a-7000-8000-000000000002", "vector": {}, "payload": {'"$S"', "node_id": "n2"}}]}' | jq -r .status   # ok (a point without any vector; see Task 8)
curl -s -X PUT "$Q/collections/v/points/vectors?wait=true" -H "$J" \
  -d '{"points": [{"id": "018f3b5e-7c1a-7000-8000-000000000001", "vector": {"dense": [1, 0, 0, 0]}}]}' | jq -r .status    # ok
F='{"must": [{"key": "space_id", "match": {"any": ["018f3b5e-7c1a-7000-8000-0000000000aa"]}}, {"key": "trashed", "match": {"value": false}}]}'
curl -s -X POST $Q/collections/v/points/query -H "$J" -d '{"prefetch": [
  {"query": [1, 0, 0, 0], "using": "dense", "limit": 100, "filter": '"$F"', "params": {"quantization": {"rescore": true, "oversampling": 2.0}}},
  {"query": {"indices": [1], "values": [1]}, "using": "lex", "limit": 100, "filter": '"$F"'}],
  "query": {"fusion": "rrf"}, "limit": 10, "with_payload": true}' | jq -c '[.result.points[].payload.node_id]'          # ["n1"]
curl -s -X POST "$Q/collections/v/points/payload?wait=true" -H "$J" \
  -d '{"payload": {"trashed": true}, "filter": {"must": [{"key": "node_id", "match": {"value": "n2"}}]}}' | jq -r .status  # ok
curl -s -X POST $Q/collections/v/points/scroll -H "$J" -d '{"with_vector": true, "limit": 10}' \
  | jq -c '[.result.points[] | {id, v: (.vector | keys)}]'                                # n1 with dense and lex, n2 with none
curl -s -X POST "$Q/collections/v/points/delete?wait=true" -H "$J" \
  -d '{"filter": {"must": [{"key": "node_id", "match": {"value": "n2"}}]}}' | jq -r .status                              # ok
curl -s -X POST $Q/collections/aliases -H "$J" -d '{"actions": [{"create_alias": {"collection_name": "v", "alias_name": "a"}}]}' | jq -r .status   # ok
curl -s -X POST $Q/collections/aliases -H "$J" -d '{"actions": [{"delete_alias": {"alias_name": "a"}},
  {"create_alias": {"collection_name": "w", "alias_name": "a"}}]}' | jq -r .status          # ok
curl -s $Q/aliases | jq -c '.result.aliases'                                              # [{"alias_name":"a","collection_name":"w"}]
docker rm -f sfm-v-qdrant
```

Se o ponto sem vetor nenhum for recusado, a Task 8 usa o recurso que ela descreve. Qualquer outra divergência para a tarefa que usa aquele comportamento (Tasks 5, 8, 15 e 18).

**V2. `pg_trgm`, `unaccent` e a função `sfm_fold` no Postgres 18:**

```bash
docker run -d --rm --name sfm-v-pg -e POSTGRES_PASSWORD=v postgres:18
sleep 5; docker exec -i sfm-v-pg psql -U postgres -v ON_ERROR_STOP=1 -At <<'SQL'
CREATE EXTENSION pg_trgm; CREATE EXTENSION unaccent;
CREATE FUNCTION sfm_fold(text) RETURNS text LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT
    RETURN lower(public.unaccent('public.unaccent'::regdictionary, $1));
CREATE TABLE nodes (id serial PRIMARY KEY, name text NOT NULL);
CREATE INDEX nodes_name_fold_trgm_idx ON nodes USING gin (sfm_fold(name) gin_trgm_ops);
INSERT INTO nodes (name) VALUES ('Relatório Fiscal 2023.pdf'), ('100%_real.txt'), ('IMG_2034.jpg'),
    ('contrato-aluguel.pdf'), ('notas da reunião.md');
SELECT string_agg(name, '|') FROM nodes WHERE sfm_fold(name) LIKE '%' || sfm_fold('RELATORIO') || '%';  -- Relatório Fiscal 2023.pdf
SELECT string_agg(name, '|') FROM nodes WHERE sfm_fold(name) LIKE '%' || sfm_fold('100\%') || '%';      -- 100%_real.txt
SELECT string_agg(name, '|') FROM nodes WHERE sfm_fold(name) LIKE '%' || sfm_fold('\_') || '%';         -- 100%_real.txt|IMG_2034.jpg
SELECT string_agg(name, '|') FROM nodes WHERE sfm_fold('aluguell') <% sfm_fold(name);                   -- contrato-aluguel.pdf
SELECT string_agg(name, '|') FROM nodes WHERE sfm_fold('fiscall') <% sfm_fold(name);                    -- Relatório Fiscal 2023.pdf
SELECT count(*) FROM nodes WHERE sfm_fold('%') <% sfm_fold(name);                                       -- 0
SET enable_seqscan = off;
EXPLAIN (costs off) SELECT id FROM nodes WHERE sfm_fold(name) LIKE '%relat%';                           -- Bitmap Index Scan on nodes_name_fold_trgm_idx
SQL
docker rm -f sfm-v-pg
```

Se uma das buscas com erro de digitação não achar o arquivo, mude o exemplo no teste da Task 18 para um que passe aqui; não mude o limiar.

Os itens V3 a V11 foram resolvidos na revisão de coerência, com os planos donos prontos: cada um diz o que ficou decidido, e as tarefas já usam isso. V12 e V13 ficam resolvidos em parte; o que resta conferir está neles.

**V3. Interfaces do P02 parte A.** Resolvido: as nove assinaturas de `files.Service` do contrato §4.5 (P02 parte A, Tasks 8 a 11); `FileView` com `ID uuid.UUID`, `MediaKind *string` e `Category *string` (Task 11); as seis operações de nó e `AppendMany`, `ReadAfter` e `Head` em `changes` (Task 7); `file_versions.media_kind` e `category` como `text` anulável (Task 8). As chaves estrangeiras de `nodes` e `file_versions` são `ON DELETE CASCADE` (contrato §3.3).

**V4. Documento `Probe` do pipeline.** Resolvido: o P02 parte B (Task 6) define `Probe` como o contrato §4.9, com `MediaKind`, `MIME`, `Extension` (`string`), `Pages`, `Width`, `Height` (`*int`), `DurationMS` (`*int64`), `Latitude`, `Longitude` (`*float64`) e `CapturedAt` (`*time.Time`).

**V5. Análise e taxonomia do P05.** Resolvido: o P05 (Task 8) dá `Analysis` com os campos do contrato §4.11, `(*analysis.Store).Get(ctx, nodeID) (Analysis, bool, error)` e `(*analysis.Store).Taxonomy(ctx) ([]Category, error)`, com `Category{Key, Label, Description}`.

**V6. Notas e chunks do P05, execuções e artefatos do P02 parte B.** Resolvido: `notes.Note` e `(*notes.Service).ForNode` (P05 Task 9), `(*pipeline.Chunks).ForNode` e `ByIDs` (P05 Task 3), `(*pipeline.Runs).Get` e `(*pipeline.Artifacts).Get` (P02 parte B, Task 6) têm as assinaturas de `NotesReader`, `ChunksReader`, `RunsReader` e `ArtifactsReader` da Task 7. O id de um chunk é derivado do trecho (`pipeline.ChunkID`, UUIDv5; contrato §4.11), não UUIDv7: nada neste plano presume ids ordenados no tempo. Toda gravação do P05 em chunks, análise ou notas acrescenta `ChunksChanged`, `AnalysisChanged` ou `NotesChanged`, e o sincronizador (Task 10) reconcilia o nó para qualquer operação que não seja renomeação ou movimentação de pasta.

**V7. IA do P04.** Resolvido: as assinaturas do contrato §4.10 e `fakeai.NewService`, `Script` e `Down` (P04 Tasks 13, 16 e 18). `Limits(ai.RoleRerank).RerankMaxDocs` vale 30 com o adaptador `rerank-llm`, ou menos quando o perfil diz, e o `rerank.max_docs` do perfil ou do preset (64) com `rerank-http`; `TestLimitsReflectTheProfile` (P04 Task 16) prende os casos. A Task 15 usa esse valor como limite dos candidatos.

**V8. Jobs e eventos do P02.** Resolvido: `(*jobs.Queue).Register`, `Enqueue` e `Every`, `jobs.Park`, `PriorityNormal` e `PriorityBackfill` (P02 parte B, Tasks 3 e 5) e `(*events.Hub).Publish` (P02 parte A, Task 7) têm as assinaturas do contrato, então `*jobs.Queue` satisfaz `index.Queue` e `*events.Hub` satisfaz `index.Publisher`.

**V9. `httpapi`.** Resolvido: `API` embute as áreas em `server/internal/httpapi/api.go` (P02 parte A, Task 1), `Deps` tem `Features` e `toFile(files.FileView) gen.File` é a conversão única do schema `File` (P02 parte A, Task 13). As Tasks 19 e 20 acrescentam ali `Search`, `IndexAdmin`, `Deps.Search` e `Deps.Index`.

**V10. Métricas do P01.** Resolvido: `func (r *Registry) Registerer() prometheus.Registerer` (P01 Task 8; contrato §3.1), com o client_golang v1.25.0 no `go.mod`.

**V11. `sfm admin`.** Resolvido: `runAdmin(ctx, args, getenv, stdout, stderr) int` em `server/internal/cli/admin.go` despacha por `case "user"` (P02 parte A, Task 17) e `case "import"` (P02 parte B, Task 13); o caso `reindex` segue o mesmo formato, inclusive para abrir o banco.

**V12. Raiz de composição** (Task 22). Resolvido em parte: `app` guarda `files` e `hub` (P02 parte A, Tasks 12 e 16) e `ai` (P04 Task 21); `newBackground(a *app, log *slog.Logger) *background` (P02 parte B, Task 13) é chamado logo depois de `newApp` pelo `serve`, pelo `worker` e pelo `admin import`, e guarda `queue`, `runs` e `arts` em `background`, não em `app`; o `worker` chama `b.queue.Run(ctx)`; o hub é `events.NewHub(pool, log)`. Resolvido também o resto pelo plano terminado do P05 (Task 20): ele guarda em `background` os campos `b.analyses` (`*analysis.Store`), `b.notes` (`*notes.Service`), `b.chunks` (`*pipeline.Chunks`) e `b.ingest` (`*pipeline.Ingest`), e registra `a.ai.SetPendingWork(b.ingest.PendingWork)` em `newBackground`. A Task 22 usa esses nomes; confira com `grep -n 'b.analyses\|b.notes\|b.chunks\|SetPendingWork' server/internal/cli/background.go`.

**V13. Fumaça** (Task 22). Resolvido: o `smoke.sh` tem `$api`, `dc` (o Compose do projeto `sfm-smoke`) e `fail` (P01 Task 9), o token de acesso do admin em `$token`, e o arquivo `smoke.txt`, com id em `$file_id` e conteúdo `smoke test content <número>` em `$content` (P02 parte A, Task 18). A Task 22 usa esses nomes e procura a palavra `content`.

## Mapa de arquivos

```
server/go.mod  go.sum                                                    Task 1 (crescem nas Tasks 2 e 3)
server/internal/testutil/qdranttest/qdranttest.go  qdranttest_test.go    Task 1
server/internal/config/config.go  config_test.go              (modify)   Task 2
server/internal/index/dial.go  dial_test.go                              Task 2
server/internal/lexical/tokenize.go  stopwords.go  sparse.go  lexical_test.go   Task 3
server/internal/store/migrations/00050_index.sql                         Task 4
server/internal/store/queries/index.sql                                  Task 4 (cresce na Task 13)
server/internal/index/target.go  catalog.go  catalog_test.go             Task 4
server/internal/index/schema.go  writer.go  schema_test.go               Task 5
server/internal/index/doc.go  card.go  payload.go  doc_test.go           Task 6
server/internal/store/queries/index_nodes.sql                            Task 7
server/internal/index/source.go  source_test.go                          Task 7
server/internal/index/indextest/source.go  nodes.go                      Task 7
server/internal/index/points.go  points_test.go                          Task 8
server/internal/index/reconcile.go  lock.go  reconcile_test.go           Task 9
server/internal/index/indextest/env.go                                   Task 9
server/internal/index/sync.go  sync_test.go                              Task 10
server/internal/index/indextest/changes.go                               Task 10
server/internal/index/backfill.go  backfill_test.go                      Task 11
server/internal/index/manager.go  canary.go  manager_test.go             Task 12
server/internal/index/reindex.go  status.go  reindex_test.go             Task 13
server/internal/index/verify.go  verify_test.go                          Task 14
server/internal/search/types.go  service.go  filters.go  cache.go  retrieve.go   Task 15
server/internal/search/retrieve_test.go  cache_test.go  fakes_test.go    Task 15
server/internal/index/indextest/corpus.go                                Task 15
server/internal/search/rank.go  page.go  passages.go  rank_test.go  page_test.go  search_test.go   Task 16
server/internal/search/understand.go  understand_test.go  understand_parse_test.go   Task 17
server/internal/store/migrations/00051_suggest.sql                       Task 18
server/internal/store/queries/search.sql                                 Task 18
server/internal/search/suggest.go  similar.go  suggest_test.go  similar_test.go   Task 18
api/openapi.yaml                                              (modify)   Tasks 19 e 20
server/internal/search/api.go  api_test.go                               Task 19
server/internal/httpapi/search.go  search_convert.go  search_convert_test.go  search_test.go   Task 19
server/internal/httpapi/<arquivo com API e Deps>              (modify)   Tasks 19 e 20
server/internal/httpapi/index_admin.go  index_admin_test.go              Task 20
server/internal/cli/admin_reindex.go  admin_reindex_test.go  admin.go (modify)   Task 20
server/internal/search/metrics.go  metrics_test.go                       Task 21
server/internal/index/metrics.go  metrics_test.go                        Task 21
server/internal/cli/index_wire.go  index_wire_test.go                    Task 22
server/internal/cli/<app e newApp>  worker.go  serve_test.go  (modify)   Task 22
infra/compose/docker-compose.yml  infra/scripts/smoke.sh  README.md (modify)   Task 22
server/internal/store/db/   server/internal/httpapi/gen/api.gen.go   (gerados; mudam nas Tasks 4, 7, 13, 18, 19, 20)
```

Convenções dos blocos abaixo:

- Nos testes os `import` são omitidos; tudo é biblioteca padrão (`testing`), sem framework de asserção. `uuid` é `github.com/google/uuid`; `db` é `github.com/syvoray/sfm/server/internal/store/db`; `gen` é `github.com/syvoray/sfm/server/internal/httpapi/gen`; `qdrant` é `github.com/qdrant/go-client/qdrant`.
- Testes que dizem `package index_test` ou `package search_test` são pacotes de teste externos; eles importam `index/indextest` sem ciclo.
- Depois de mexer em `api/openapi.yaml`, numa migração ou numa consulta, rode `make server-generate` e inclua o código gerado no mesmo commit.
- Fragmentos YAML trazem a indentação com que entram no arquivo: caminhos com dois espaços, sob `paths:`; schemas com quatro, sob `components.schemas:`.
- Um teste que precisa de contêiner pula sozinho com `SFM_TEST_NO_DOCKER=1` (é o que `pgtest` e `qdranttest` fazem).

---

### Task 1: Verificações iniciais, dependências e `qdranttest`

**Files:**
- Modify: `server/go.mod`, `server/go.sum`
- Create: `server/internal/testutil/qdranttest/qdranttest.go`
- Test: `server/internal/testutil/qdranttest/qdranttest_test.go`

**Interfaces:**
- Consumes: `pgtest.NewDatabase` (P01) só nas verificações; o resto do contrato é conferido no Step 2.
- Produces:
  ```go
  package qdranttest

  // Image is the Qdrant version the project pins (the owner runs 1.19.2).
  const Image = "qdrant/qdrant:v1.19.2"

  // Addr returns host:port of the gRPC endpoint of a Qdrant container shared by the whole test
  // binary and started on first use. The test is skipped when SFM_TEST_NO_DOCKER=1.
  func Addr(t testing.TB) string

  // New returns a client for the shared container and a collection prefix unique to the test
  // ("t" and 12 hex digits). Aliases and collections whose names start with the prefix are deleted
  // when the test ends.
  func New(t testing.TB) (*qdrant.Client, string)
  ```

- [ ] **Step 1: Branch de trabalho**

```bash
git switch main && git switch -c p06-index-search
```

Expected: `git branch --show-current` imprime `p06-index-search`.

- [ ] **Step 2: Rodar "A verificar no início"**

Rode os comandos que restam na seção "A verificar no início" (V1, V2 e o de V12; os outros itens já estão resolvidos) e compare com o esperado. O que divergir vai para "Pendências de interface" deste plano antes de qualquer código, com o ajuste que as tarefas seguintes farão.

- [ ] **Step 3: Fixar as dependências novas**

```bash
cd server
go get github.com/qdrant/go-client@v1.20.2 golang.org/x/text@v0.44.0 \
       github.com/testcontainers/testcontainers-go/modules/qdrant@v0.45.0
```

Expected: `go list -m github.com/qdrant/go-client google.golang.org/grpc` imprime `github.com/qdrant/go-client v1.20.2` e `google.golang.org/grpc v1.85.0`.

- [ ] **Step 4: Write the failing test**

`server/internal/testutil/qdranttest/qdranttest_test.go`:

```go
package qdranttest_test

func TestNewGivesAWorkingClientAndCleansUp(t *testing.T) {
	ctx := context.Background()
	var prefix string
	t.Run("use", func(t *testing.T) {
		c, p := qdranttest.New(t)
		prefix = p
		hc, err := c.HealthCheck(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if hc.GetVersion() != "1.19.2" {
			t.Errorf("server version = %q, want 1.19.2", hc.GetVersion())
		}
		if err := c.CreateCollection(ctx, &qdrant.CreateCollection{
			CollectionName:      p + "_x",
			SparseVectorsConfig: qdrant.NewSparseVectorsConfig(map[string]*qdrant.SparseVectorParams{"lex": {}}),
		}); err != nil {
			t.Fatal(err)
		}
		if err := c.CreateAlias(ctx, p+"_alias", p+"_x"); err != nil {
			t.Fatal(err)
		}
	})

	c, other := qdranttest.New(t)
	if other == prefix || !regexp.MustCompile(`^t[0-9a-f]{12}$`).MatchString(other) {
		t.Fatalf("prefixes %q and %q: want two distinct t+12 hex digits", prefix, other)
	}
	names, err := c.ListCollections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if strings.HasPrefix(n, prefix) {
			t.Errorf("collection %s survived its test", n)
		}
	}
	aliases, err := c.ListAliases(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range aliases {
		if strings.HasPrefix(a.GetAliasName(), prefix) {
			t.Errorf("alias %s survived its test", a.GetAliasName())
		}
	}
}
```

- [ ] **Step 5: Run test to verify it fails**

Run: `cd server && go test ./internal/testutil/qdranttest/`
Expected: FAIL de compilação (`qdranttest.New` não existe).

- [ ] **Step 6: Implement `qdranttest.go`**

Um contêiner por binário de teste (`sync.Once`), com `tcqdrant.Run(ctx, Image, testcontainers.WithWaitStrategyAndDeadline(90*time.Second, wait.ForListeningPort("6334/tcp")))` (a espera padrão do módulo dá 5 s por porta, curta demais numa máquina carregada) e `ctr.GRPCEndpoint(ctx)`. Se o host do endpoint for `localhost`, troque por `127.0.0.1`, para a conexão gRPC não tentar `::1` antes (o Docker publica a porta em IPv4). `New` cria o cliente com `qdrant.Config{Host, Port, SkipCompatibilityCheck: true, PoolSize: 1}` e registra em `t.Cleanup`, com 30 s de prazo: apagar os aliases do prefixo (`ListAliases` + `DeleteAlias`), depois as coleções (`ListCollections` + `DeleteCollection`), depois `Close`. O prefixo é `"t" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]`.

- [ ] **Step 7: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/testutil/qdranttest/`
Expected: `ok` (a primeira execução baixa a imagem `qdrant/qdrant:v1.19.2`).

- [ ] **Step 8: Commit**

```bash
git add -A
git commit -s -m "test(server): add a shared Qdrant container helper for tests"
```

---

### Task 2: Configuração e conexão com o Qdrant

**Files:**
- Modify: `server/internal/config/config.go`, `server/internal/config/config_test.go`
- Create: `server/internal/index/dial.go`
- Test: `server/internal/index/dial_test.go`

**Interfaces:**
- Consumes: `config.Load`, `config.Error` (P01); `qdranttest.Addr` (Task 1).
- Produces:
  ```go
  package config

  type Config struct {
  	// ... the fields of P01 to P05 ...
  	QdrantHost             string // SFM_QDRANT_URL                default "qdrant:6334": host:port, http://host:port or https://host:port
  	QdrantPort             int    //   (port of SFM_QDRANT_URL, 1 to 65535)
  	QdrantTLS              bool   // SFM_QDRANT_TLS                default false; also true with an https:// URL
  	QdrantAPIKey           string // SFM_QDRANT_API_KEY            default ""; never logged, never in an error
  	QdrantPrefix           string // SFM_QDRANT_PREFIX             default "sfm"; ^[a-z][a-z0-9_]{0,31}$
  	SearchStrict           bool   // SFM_SEARCH_STRICT             default false
  	SearchRerankCandidates int    // SFM_SEARCH_RERANK_CANDIDATES  default 64; 1 to 256
  	EmbedDimensions        int    // SFM_EMBED_DIMENSIONS          default 0 (the model's own); 0 or 32 to 8192
  }
  ```
  ```go
  package index

  // Dial builds the Qdrant client from the configuration without contacting the server, so a
  // Qdrant that is down never stops a process from starting. Calls fail later with
  // codes.Unavailable. The API key goes only into the request metadata.
  func Dial(cfg config.Config, logger *slog.Logger) (*qdrant.Client, error)
  ```

- [ ] **Step 1: Write the failing tests**

Em `server/internal/config/config_test.go`, acrescente ao `want` de `TestLoadDefaults` os campos `QdrantHost: "qdrant", QdrantPort: 6334, QdrantPrefix: "sfm", SearchRerankCandidates: 64` (os demais deste plano ficam no valor zero) e os testes:

```go
func TestLoadQdrantAndSearch(t *testing.T) {
	cases := []struct {
		url, tlsVar string
		host        string
		port        int
		tls         bool
	}{
		{"qdrant:6334", "", "qdrant", 6334, false},
		{"qdrant.example.net:6334", "true", "qdrant.example.net", 6334, true},
		{"http://10.0.0.5:7334", "false", "10.0.0.5", 7334, false},
		{"https://qdrant.example.net:6334", "", "qdrant.example.net", 6334, true},
		{"[::1]:6334", "", "::1", 6334, false},
	}
	for _, tc := range cases {
		m := map[string]string{
			"SFM_DATABASE_URL": validDB, "SFM_QDRANT_URL": tc.url, "SFM_QDRANT_API_KEY": "k3y-must-not-leak",
			"SFM_QDRANT_PREFIX": "sfm_dev", "SFM_SEARCH_STRICT": "true",
			"SFM_SEARCH_RERANK_CANDIDATES": "30", "SFM_EMBED_DIMENSIONS": "1024",
		}
		if tc.tlsVar != "" {
			m["SFM_QDRANT_TLS"] = tc.tlsVar
		}
		got, err := config.Load(env(m))
		if err != nil {
			t.Fatalf("%s: %v", tc.url, err)
		}
		if got.QdrantHost != tc.host || got.QdrantPort != tc.port || got.QdrantTLS != tc.tls {
			t.Errorf("%s: host %q port %d tls %v", tc.url, got.QdrantHost, got.QdrantPort, got.QdrantTLS)
		}
		if got.QdrantAPIKey != "k3y-must-not-leak" || got.QdrantPrefix != "sfm_dev" || !got.SearchStrict ||
			got.SearchRerankCandidates != 30 || got.EmbedDimensions != 1024 {
			t.Errorf("%s: got %+v", tc.url, got)
		}
	}
}

func TestLoadRejectsBadQdrantAndSearchValues(t *testing.T) {
	cases := []struct{ key, val string }{
		{"SFM_QDRANT_URL", "qdrant"},
		{"SFM_QDRANT_URL", "ftp://qdrant:6334"},
		{"SFM_QDRANT_URL", "qdrant:0"},
		{"SFM_QDRANT_URL", "qdrant:70000"},
		{"SFM_QDRANT_URL", "https://qdrant:6334/path"},
		{"SFM_QDRANT_TLS", "maybe"},
		{"SFM_QDRANT_PREFIX", "SFM"},
		{"SFM_QDRANT_PREFIX", "1sfm"},
		{"SFM_QDRANT_PREFIX", "sfm-dev"},
		{"SFM_QDRANT_PREFIX", strings.Repeat("a", 33)},
		{"SFM_SEARCH_STRICT", "maybe"},
		{"SFM_SEARCH_RERANK_CANDIDATES", "0"},
		{"SFM_SEARCH_RERANK_CANDIDATES", "257"},
		{"SFM_SEARCH_RERANK_CANDIDATES", "many"},
		{"SFM_EMBED_DIMENSIONS", "-1"},
		{"SFM_EMBED_DIMENSIONS", "16"},
		{"SFM_EMBED_DIMENSIONS", "9000"},
	}
	for _, tc := range cases {
		m := map[string]string{"SFM_DATABASE_URL": validDB, "SFM_QDRANT_API_KEY": "k3y-must-not-leak"}
		m[tc.key] = tc.val
		_, err := config.Load(env(m))
		var ce *config.Error
		if !errors.As(err, &ce) || ce.Var != tc.key {
			t.Errorf("%s=%q: err = %v, want a config.Error for %s", tc.key, tc.val, err, tc.key)
			continue
		}
		if strings.Contains(err.Error(), "k3y-must-not-leak") {
			t.Errorf("%s=%q: the error leaks the API key: %v", tc.key, tc.val, err)
		}
	}
}

func TestLoadRejectsPlainURLWithTLS(t *testing.T) {
	_, err := config.Load(env(map[string]string{
		"SFM_DATABASE_URL": validDB, "SFM_QDRANT_URL": "http://qdrant:6334", "SFM_QDRANT_TLS": "true",
	}))
	var ce *config.Error
	if !errors.As(err, &ce) || ce.Var != "SFM_QDRANT_TLS" {
		t.Errorf("err = %v, want a config.Error for SFM_QDRANT_TLS (http:// says no TLS)", err)
	}
}
```

`server/internal/index/dial_test.go`:

```go
package index_test

func qdrantConfig(t *testing.T, addr string) config.Config {
	t.Helper()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(port)
	return config.Config{QdrantHost: host, QdrantPort: p}
}

func TestDialDoesNotContactTheServer(t *testing.T) {
	start := time.Now()
	c, err := index.Dial(qdrantConfig(t, "127.0.0.1:1"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil || c == nil {
		t.Fatalf("Dial = %v, %v", c, err)
	}
	defer c.Close()
	if d := time.Since(start); d > time.Second {
		t.Errorf("Dial took %v; it must not wait for the server", d)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := c.HealthCheck(ctx); status.Code(err) != codes.Unavailable {
		t.Errorf("HealthCheck on a closed port: %v, want codes.Unavailable", err)
	}
}

func TestDialReachesQdrant(t *testing.T) {
	c, err := index.Dial(qdrantConfig(t, qdranttest.Addr(t)), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	hc, err := c.HealthCheck(context.Background())
	if err != nil || hc.GetVersion() != "1.19.2" {
		t.Errorf("HealthCheck = %v, %v", hc, err)
	}
}

func TestDialNeverLogsTheAPIKey(t *testing.T) {
	var logs bytes.Buffer
	cfg := qdrantConfig(t, "127.0.0.1:1")
	cfg.QdrantAPIKey = "k3y-must-not-leak"
	c, err := index.Dial(cfg, slog.New(slog.NewJSONHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = c.HealthCheck(ctx)
	if strings.Contains(logs.String()+fmt.Sprint(err), "k3y-must-not-leak") {
		t.Errorf("the API key leaked:\n%s\n%v", logs.String(), err)
	}
	if !strings.Contains(logs.String(), "without TLS") {
		t.Errorf("a key over plaintext must be warned about:\n%s", logs.String())
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/config/ ./internal/index/`
Expected: FAIL de compilação (`QdrantHost` e `index.Dial` não existem).

- [ ] **Step 3: Implement the configuration and `Dial`**

Em `config.go`, `SFM_QDRANT_URL` é lido assim: com prefixo `http://` ou `https://`, `url.Parse` e nada além de esquema, host e porta (caminho, consulta ou usuário são erro); sem prefixo, `net.SplitHostPort`. A porta passa por `strconv.Atoi` e precisa estar entre 1 e 65535. `QdrantTLS` é `SFM_QDRANT_TLS` (lido com `strconv.ParseBool`) ou um URL `https://`; `SFM_QDRANT_TLS=true` com um URL `http://` é um erro de `SFM_QDRANT_TLS`. O `Reason` dos erros nunca repete o valor de `SFM_QDRANT_API_KEY`.

`Dial` é `qdrant.NewClient(&qdrant.Config{Host: cfg.QdrantHost, Port: cfg.QdrantPort, APIKey: cfg.QdrantAPIKey, UseTLS: cfg.QdrantTLS, SkipCompatibilityCheck: true, Logger: logger})`. Sem a verificação de compatibilidade, nada é contatado na construção (Fatos verificados); a versão do servidor é registrada pelo gerente do índice (Task 12).

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test -count=1 ./internal/config/ ./internal/index/`
Expected: `ok` nos dois pacotes.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(server): add Qdrant and search configuration"
```

---

### Task 3: `lexical` — tokenizador e vetor esparso

**Files:**
- Create: `server/internal/lexical/tokenize.go`, `server/internal/lexical/stopwords.go`, `server/internal/lexical/sparse.go`
- Test: `server/internal/lexical/lexical_test.go`

**Interfaces:**
- Consumes: `golang.org/x/text/unicode/norm` (Task 1).
- Produces:
  ```go
  package lexical

  // Version identifies the tokenizer, the stopword lists, the term hashing and the weights. It is
  // part of the index fingerprint: bump it whenever any of them changes.
  const Version = 1

  // K1 is the term-frequency saturation: a term seen tf times weighs tf*(K1+1)/(tf+K1).
  const K1 = 1.2

  // Vector is a sparse vector with strictly increasing indices.
  type Vector struct {
  	Indices []uint32
  	Values  []float32
  }

  // Empty reports whether the vector has no dimension. Such a vector never goes to Qdrant.
  func (v Vector) Empty() bool

  // Fold lowercases and strips diacritics after NFKD: "Relatório" becomes "relatorio".
  func Fold(s string) string

  // Tokenize returns the terms of s in order of appearance, duplicates included.
  func Tokenize(s string) []string

  // TermIndex maps a term to its dimension: FNV-1a, 32 bits, over the term's UTF-8 bytes.
  func TermIndex(term string) uint32

  // Document is the vector of an indexed text: saturated term frequency per dimension (terms that
  // collide on a dimension add up). Qdrant applies the IDF (modifier idf).
  func Document(text string) Vector

  // Query is the vector of a query: weight 1 for each distinct dimension.
  func Query(text string) Vector
  ```

- [ ] **Step 1: Write the failing test**

`server/internal/lexical/lexical_test.go`:

```go
package lexical_test

func TestTokenize(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"IMG_2034-final.v2.pdf", []string{"img", "2034", "final", "v2", "pdf"}},
		{"IMG2034.JPG", []string{"img2034", "img", "2034", "jpg"}},
		{"contratoAluguel", []string{"contratoaluguel", "contrato", "aluguel"}},
		{"HTMLParser", []string{"htmlparser", "html", "parser"}},
		{"2023-11-22 Relatório Fiscal.PDF", []string{"2023", "11", "22", "relatorio", "fiscal", "pdf"}},
		{"Onde falo do reajuste do aluguel em 2023?", []string{"falo", "reajuste", "aluguel", "2023"}},
		{"the quick brown fox is not in the box", []string{"quick", "brown", "fox", "box"}},
		{"Cláusula 5ª — Do reajuste…", []string{"clausula", "5a", "reajuste"}},
		{"ﬁnal ﬂuxo", []string{"final", "fluxo"}},
		{"São João / AÇÃO", []string{"joao", "acao"}},
		{strings.Repeat("x", 64) + " " + strings.Repeat("y", 65) + " ok", []string{strings.Repeat("x", 64), "ok"}},
	}
	for _, tc := range cases {
		if got := lexical.Tokenize(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Tokenize(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, in := range []string{"", "o que é", "  -- // ..  "} {
		if got := lexical.Tokenize(in); len(got) != 0 {
			t.Errorf("Tokenize(%q) = %q, want no terms", in, got)
		}
	}
}

func TestFold(t *testing.T) {
	if got := lexical.Fold("Relatório AÇÃO Ñandú"); got != "relatorio acao nandu" {
		t.Errorf("Fold = %q", got)
	}
}

func TestTermIndexIsFNV1a32(t *testing.T) {
	for term, want := range map[string]uint32{"img": 2229740804, "aluguel": 4234011758, "reajuste": 768270968} {
		if got := lexical.TermIndex(term); got != want {
			t.Errorf("TermIndex(%q) = %d, want %d", term, got, want)
		}
	}
}

func TestDocumentSaturatesTermFrequency(t *testing.T) {
	got := lexical.Document("Aluguel ALUGUEL aluguél reajuste")
	want := lexical.Vector{Indices: []uint32{768270968, 4234011758}, Values: []float32{1, 1.5714285}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Document = %+v, want %+v", got, want)
	}
	if v := lexical.Document(strings.Repeat("aluguel ", 1000)); v.Values[0] >= lexical.K1+1 {
		t.Errorf("weight %v is not below K1+1", v.Values[0])
	}
}

func TestQueryWeighsEachTermOnce(t *testing.T) {
	got := lexical.Query("aluguel aluguel reajuste do")
	want := lexical.Vector{Indices: []uint32{768270968, 4234011758}, Values: []float32{1, 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Query = %+v, want %+v", got, want)
	}
}

func TestEmptyVector(t *testing.T) {
	for _, s := range []string{"", "o que é", "the of and", "??? !!!"} {
		if v := lexical.Document(s); !v.Empty() || len(v.Values) != 0 {
			t.Errorf("Document(%q) = %+v, want empty", s, v)
		}
		if v := lexical.Query(s); !v.Empty() {
			t.Errorf("Query(%q) = %+v, want empty", s, v)
		}
	}
	if lexical.Document("pdf").Empty() {
		t.Error("a vector with a term must not be empty")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/lexical/`
Expected: FAIL de compilação (pacote inexistente).

- [ ] **Step 3: Implement `lexical`**

`stopwords.go`, listas exatas, já dobradas (sem acento, minúsculas):

```go
const stopwordsPT = `a ao aos aquela aquelas aquele aqueles aquilo as ate com como da das de dela dele deles depois do dos e ela elas ele eles em entre era essa essas esse esses esta estao estas este estes foi ha isso isto ja la lhe mais mas me mesmo meu minha muito na nao nas nem no nos num numa o onde os ou para pela pelas pelo pelos por porque pra qual quais quando que quem sao se sem ser seu sua so sob sobre tambem te tem um uma umas uns voce`

const stopwordsEN = `a about an and are as at be been but by can could did do does for from had has have he her here him his how i if in into is it its my no not of on or our she so than that the their them then there these they this those to was we were what when where which who why will with without would you your`
```

`tokenize.go`: `Fold` é `strings.ToLower` do texto em `norm.NFKD` sem as runas de `unicode.Mn`. `Tokenize` percorre o texto sem marcas (ainda com maiúsculas, que marcam as fronteiras), junta letras e dígitos (`unicode.IsLetter || unicode.IsDigit`) numa palavra e, a cada separador, emite a palavra inteira em minúsculas e, se ela se parte em mais de um pedaço, cada pedaço com 2 runas ou mais. Um termo é descartado se tiver mais de 64 runas ou estiver nas listas. As fronteiras dentro de uma palavra:

```go
// splitWord cuts a run of letters and digits where a letter meets a digit, where a lower-case
// letter is followed by an upper-case one ("contratoAluguel"), and before the last capital of an
// acronym that is followed by a lower-case letter ("HTMLParser" gives "HTML", "Parser").
func splitWord(w []rune) [][]rune {
	var parts [][]rune
	start := 0
	for i := 1; i < len(w); i++ {
		prev, cur := w[i-1], w[i]
		cut := unicode.IsDigit(prev) != unicode.IsDigit(cur) ||
			(unicode.IsLower(prev) && unicode.IsUpper(cur)) ||
			(unicode.IsUpper(prev) && unicode.IsUpper(cur) && i+1 < len(w) && unicode.IsLower(w[i+1]))
		if cut {
			parts = append(parts, w[start:i])
			start = i
		}
	}
	return append(parts, w[start:])
}
```

`sparse.go`: `TermIndex` com `hash/fnv` (`fnv.New32a`); `Document` e `Query` contam os termos por dimensão, ordenam os índices e aplicam o peso. Sem termos, `Indices` e `Values` são fatias vazias.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/lexical/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(lexical): add the tokenizer and the sparse vector"
```

---

### Task 4: Tabelas `index_targets` e `index_points` e o catálogo de alvos

**Files:**
- Create: `server/internal/store/migrations/00050_index.sql`, `server/internal/store/queries/index.sql`
- Create (gerado): `server/internal/store/db/index.sql.go` e mudanças em `models.go`
- Create: `server/internal/index/target.go`, `server/internal/index/catalog.go`
- Test: `server/internal/index/catalog_test.go`

**Interfaces:**
- Consumes: `store.Migrate`, `store.Open`, `(*store.Store).Queries`, `pgtest.NewDatabase` (P01).
- Produces:
  - As consultas geradas, com estes nomes e tipos (nenhum anulável): `NextIndexTargetGeneration(ctx) (int64, error)`; `InsertIndexTarget(ctx, InsertIndexTargetParams{ID, Generation, State, Fingerprint, SchemaVersion int32, TokenizerVersion int32, EmbedModelID, EmbedFamily, EmbedDimension int32, EmbedFormatVersion, Quantization, FilesCollection, ChunksCollection, Canary []byte, CursorSeq, CopyFromID})`; `ListIndexTargets(ctx) ([]ListIndexTargetsRow, error)` (as colunas da tabela menos `canary`, com `ActivatedAt time.Time`); `GetIndexTargetCanary(ctx, id) ([]byte, error)`; `SetIndexTargetCanary`; `SetIndexTargetModelCheck(ctx, {EmbedModelID, DenseBlocked, ID})`; `AdvanceIndexTargetCursor(ctx, {CursorSeq, ID})`; `SetIndexTargetFill(ctx, {FillAfter, Filled, ID})`; `SetIndexTargetVerifyAfter`; `RefreshIndexTargetStats(ctx, id) (RefreshIndexTargetStatsRow{PointsTotal, PointsDense}, error)`; `SetIndexTargetState(ctx, {State, ID})`; `DeleteIndexTarget`; `LockIndexTarget(ctx, key int64)`; `ListIndexPointsForNode(ctx, {TargetID, NodeID}) ([]ListIndexPointsForNodeRow{PointID, Kind, ContentHash, DenseHash, AppliedSeq}, error)`; `InsertIndexPoints(ctx, {TargetID, PointIds, NodeID, Kinds, ContentHashes, DenseHashes, Tokens []int32, Priority int16, AppliedSeq})`; `UpdateIndexPointContent(ctx, {ContentHash, TokensEst, Priority, AppliedSeq, TargetID, PointID})`; `SetIndexPointsSeq(ctx, {AppliedSeq, TargetID, NodeIds})`; `DeleteIndexPoints(ctx, {TargetID, PointIds})`; `DeleteIndexPointsForNode(ctx, {TargetID, NodeID})`; `ListDenseWork(ctx, {TargetID, MaxRows int32}) ([]ListDenseWorkRow{PointID, NodeID, Kind, ContentHash}, error)`; `MarkDenseDone(ctx, {TargetID, PointIds, ContentHashes}) ([]uuid.UUID, error)`; `ResetDense(ctx, {TargetID, PointIds})`; `MarkCardsStale(ctx, {TargetID, NodeIds})`; `ClearCardStale(ctx, {TargetID, NodeID})`; `ListStaleCards(ctx, {TargetID, MaxRows}) ([]uuid.UUID, error)`; `CountIndexPoints(ctx, targetID) (CountIndexPointsRow{Total, Dense, DenseWork, StaleCards, Cards, Tokens}, error)`; `ListIndexPointsForNodes(ctx, {TargetID, NodeIds}) ([]ListIndexPointsForNodesRow{PointID, NodeID, Kind, DenseState, AppliedSeq}, error)`; `ListCardNodesAfter(ctx, {TargetID, After, MaxRows}) ([]uuid.UUID, error)`; `DeleteIndexPointsBatch(ctx, {TargetID, MaxRows}) (int64, error)`.
  ```go
  package index

  type State string

  const (
  	StateBuilding State = "building"
  	StateActive   State = "active"
  	StateRetiring State = "retiring"
  )

  // Model is the embedding model frozen in a target. ID is uuid.Nil in a sparse-only target.
  type Model struct {
  	ID            uuid.UUID
  	Family        string
  	Dimension     int
  	FormatVersion string
  }

  // Target is one pair of physical collections with its own model, state and cursor (spec §12.4).
  type Target struct {
  	ID               uuid.UUID
  	Generation       int64
  	State            State
  	Fingerprint      string
  	Model            Model
  	Quantization     string // scalar | binary | none
  	FilesCollection  string
  	ChunksCollection string
  	DenseBlocked     bool      // the canary check failed: no dense vector is written
  	CursorSeq        int64     // last change applied
  	CopyFromID       uuid.UUID // target whose dense vectors are reused when the text is the same
  	FillAfter        uuid.UUID // last node filled from Postgres
  	Filled           bool
  	VerifyAfter      uuid.UUID // last node the verifier checked
  	PointsTotal      int64
  	PointsDense      int64
  	CreatedAt        time.Time
  	ActivatedAt      time.Time // equals CreatedAt until the target is activated
  }

  func (t Target) HasModel() bool // Model.ID != uuid.Nil
  // Coverage is the fraction of points with a dense vector: 0 for a sparse-only target, 1 for a
  // target with a model and no points.
  func (t Target) Coverage() float64

  // View is what search needs to know about the index right now.
  type View struct {
  	Ready       bool  // there is an active target
  	Model       Model // of the active target
  	Quantized   bool
  	Coverage    float64
  	Reindexing  bool // a target is being built
  	FilesAlias  string
  	ChunksAlias string
  }

  // Aliases returns the alias names of the files and chunks collections for a prefix.
  func Aliases(prefix string) (files, chunks string) // "<prefix>_files", "<prefix>_chunks"

  // Catalog reads index_targets. It is safe for concurrent use.
  type Catalog struct{ /* queries, prefix, clock, cached view */ }

  // NewCatalog uses now as its clock; nil means time.Now.
  func NewCatalog(q *db.Queries, prefix string, now func() time.Time) *Catalog
  func (c *Catalog) List(ctx context.Context) ([]Target, error) // generation order
  // View returns the view computed less than two seconds ago, or a new one when fresh is true.
  func (c *Catalog) View(ctx context.Context, fresh bool) (View, error)
  ```

- [ ] **Step 1: Write the failing test**

`server/internal/index/catalog_test.go`:

```go
package index_test

func migratedStore(t *testing.T) *store.Store {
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

func targetParams(gen int64, state string, model uuid.UUID) db.InsertIndexTargetParams {
	return db.InsertIndexTargetParams{
		ID: uuid.Must(uuid.NewV7()), Generation: gen, State: state, Fingerprint: "fp",
		SchemaVersion: 1, TokenizerVersion: 1, EmbedModelID: model, EmbedFamily: "fam",
		EmbedDimension: 64, EmbedFormatVersion: "v1", Quantization: "scalar",
		FilesCollection: fmt.Sprintf("f_%d", gen), ChunksCollection: fmt.Sprintf("c_%d", gen), Canary: []byte(`[]`),
	}
}

func addTarget(t *testing.T, q *db.Queries, state string, model uuid.UUID) uuid.UUID {
	t.Helper()
	gen, err := q.NextIndexTargetGeneration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := targetParams(gen, state, model)
	if err := q.InsertIndexTarget(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func TestAtMostOneActiveAndOneBuildingTarget(t *testing.T) {
	ctx := context.Background()
	q := migratedStore(t).Queries()
	addTarget(t, q, "active", uuid.Nil)
	addTarget(t, q, "building", uuid.Nil)
	addTarget(t, q, "retiring", uuid.Nil)
	addTarget(t, q, "retiring", uuid.Nil)
	for _, state := range []string{"active", "building"} {
		gen, _ := q.NextIndexTargetGeneration(ctx)
		err := q.InsertIndexTarget(ctx, targetParams(gen, state, uuid.Nil))
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "23505" {
			t.Errorf("second %s target: err = %v, want unique violation 23505", state, err)
		}
	}
}

func TestDenseWorkFollowsHashes(t *testing.T) {
	ctx := context.Background()
	q := migratedStore(t).Queries()
	target := addTarget(t, q, "active", uuid.New())
	node := uuid.New()
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	if err := q.InsertIndexPoints(ctx, db.InsertIndexPointsParams{
		TargetID: target, NodeID: node, Priority: 50, AppliedSeq: 7,
		PointIds: []uuid.UUID{a, b, c}, Kinds: []string{"card", "content", "content"},
		ContentHashes: []string{"ha", "hb", "hc"}, DenseHashes: []string{"", "hb", ""}, Tokens: []int32{10, 20, 30},
	}); err != nil {
		t.Fatal(err)
	}
	if err := q.UpdateIndexPointContent(ctx, db.UpdateIndexPointContentParams{
		TargetID: target, PointID: c, ContentHash: "hc", TokensEst: 30, Priority: 10, AppliedSeq: 7,
	}); err != nil {
		t.Fatal(err)
	}
	work, err := q.ListDenseWork(ctx, db.ListDenseWorkParams{TargetID: target, MaxRows: 10})
	if err != nil || len(work) != 2 || work[0].PointID != a || work[1].PointID != c {
		t.Fatalf("work = %+v, %v; want a (priority 50) then c (priority 10)", work, err)
	}
	n, _ := q.CountIndexPoints(ctx, target)
	if n.Total != 3 || n.Dense != 1 || n.DenseWork != 2 || n.Cards != 1 || n.Tokens != 60 {
		t.Errorf("counts = %+v", n)
	}

	// The text of a changes while its vector is being computed: only c gets marked.
	if err := q.UpdateIndexPointContent(ctx, db.UpdateIndexPointContentParams{
		TargetID: target, PointID: a, ContentHash: "ha2", TokensEst: 10, Priority: 50, AppliedSeq: 8,
	}); err != nil {
		t.Fatal(err)
	}
	done, err := q.MarkDenseDone(ctx, db.MarkDenseDoneParams{
		TargetID: target, PointIds: []uuid.UUID{a, c}, ContentHashes: []string{"ha", "hc"},
	})
	if err != nil || len(done) != 1 || done[0] != c {
		t.Errorf("MarkDenseDone = %v, %v; want only c", done, err)
	}
	stats, err := q.RefreshIndexTargetStats(ctx, target)
	if err != nil || stats.PointsTotal != 3 || stats.PointsDense != 2 {
		t.Errorf("stats = %+v, %v", stats, err)
	}
}

func TestCatalogListAndView(t *testing.T) {
	ctx := context.Background()
	q := migratedStore(t).Queries()
	clock := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	cat := index.NewCatalog(q, "sfm", func() time.Time { return clock })

	v, err := cat.View(ctx, false)
	if err != nil || v.Ready || v.FilesAlias != "sfm_files" || v.ChunksAlias != "sfm_chunks" {
		t.Fatalf("empty view = %+v, %v", v, err)
	}
	model := uuid.New()
	active := addTarget(t, q, "active", model)
	if err := q.InsertIndexPoints(ctx, db.InsertIndexPointsParams{
		TargetID: active, NodeID: uuid.New(), Priority: 50, AppliedSeq: 1,
		PointIds: []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()},
		Kinds:    []string{"card", "content", "content", "content"}, ContentHashes: []string{"1", "2", "3", "4"},
		DenseHashes: []string{"1", "2", "3", ""}, Tokens: []int32{1, 1, 1, 1},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.RefreshIndexTargetStats(ctx, active); err != nil {
		t.Fatal(err)
	}
	if v, _ = cat.View(ctx, false); v.Ready {
		t.Errorf("a view younger than 2s must come from the cache: %+v", v)
	}
	clock = clock.Add(3 * time.Second)
	v, _ = cat.View(ctx, false)
	if !v.Ready || v.Model.ID != model || v.Model.Dimension != 64 || !v.Quantized || v.Coverage != 0.75 || v.Reindexing {
		t.Errorf("view = %+v", v)
	}
	addTarget(t, q, "building", uuid.New())
	if v, _ = cat.View(ctx, true); !v.Reindexing {
		t.Errorf("a building target must show as reindexing: %+v", v)
	}

	ts, err := cat.List(ctx)
	if err != nil || len(ts) != 2 || ts[0].ID != active || ts[0].State != index.StateActive || ts[1].State != index.StateBuilding {
		t.Fatalf("List = %+v, %v", ts, err)
	}
	if ts[0].Filled || ts[0].CopyFromID != uuid.Nil || ts[0].Coverage() != 0.75 || !ts[0].HasModel() {
		t.Errorf("active target = %+v", ts[0])
	}
	if c := (index.Target{PointsTotal: 4}).Coverage(); c != 0 {
		t.Errorf("sparse-only coverage = %v, want 0", c)
	}
	if c := (index.Target{Model: index.Model{ID: model}}).Coverage(); c != 1 {
		t.Errorf("empty target coverage = %v, want 1", c)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/index/`
Expected: FAIL de compilação (`db.InsertIndexTargetParams` e `index.NewCatalog` não existem).

- [ ] **Step 3: Criar a migração e as consultas**

`server/internal/store/migrations/00050_index.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE SEQUENCE index_target_generation;

-- One row per pair of physical Qdrant collections (spec §12.4). uuid.Nil stands for "none" in
-- embed_model_id, copy_from_id, fill_after and verify_after, so that no column the Go code reads
-- is nullable.
CREATE TABLE index_targets (
    id                   uuid PRIMARY KEY,
    generation           bigint NOT NULL UNIQUE,
    state                text NOT NULL CHECK (state IN ('building', 'active', 'retiring')),
    fingerprint          text NOT NULL,
    schema_version       integer NOT NULL,
    tokenizer_version    integer NOT NULL,
    embed_model_id       uuid NOT NULL,
    embed_family         text NOT NULL,
    embed_dimension      integer NOT NULL,
    embed_format_version text NOT NULL,
    quantization         text NOT NULL CHECK (quantization IN ('scalar', 'binary', 'none')),
    files_collection     text NOT NULL UNIQUE,
    chunks_collection    text NOT NULL UNIQUE,
    canary               jsonb NOT NULL DEFAULT '[]',
    canary_checked_at    timestamptz,
    dense_blocked        boolean NOT NULL DEFAULT false,
    cursor_seq           bigint NOT NULL DEFAULT 0,
    copy_from_id         uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    fill_after           uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    filled               boolean NOT NULL DEFAULT false,
    verify_after         uuid NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    points_total         bigint NOT NULL DEFAULT 0,
    points_dense         bigint NOT NULL DEFAULT 0,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    activated_at         timestamptz,
    retired_at           timestamptz
);

CREATE UNIQUE INDEX index_targets_one_active ON index_targets (state) WHERE state = 'active';
CREATE UNIQUE INDEX index_targets_one_building ON index_targets (state) WHERE state = 'building';

-- One row per target and chunk point. The card row also stands for the file point of its node.
-- dense_hash is the content_hash the stored dense vector was computed from ('' = none), so
-- dense_hash <> content_hash means "needs a dense vector".
CREATE TABLE index_points (
    target_id    uuid NOT NULL REFERENCES index_targets (id) ON DELETE CASCADE,
    point_id     uuid NOT NULL,
    node_id      uuid NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('card', 'content', 'transcript', 'visual', 'note')),
    content_hash text NOT NULL,
    dense_hash   text NOT NULL DEFAULT '',
    dense_state  text NOT NULL GENERATED ALWAYS AS (CASE WHEN dense_hash = '' THEN 'pending' ELSE 'done' END) STORED,
    tokens_est   integer NOT NULL,
    priority     smallint NOT NULL,
    applied_seq  bigint NOT NULL,
    card_stale   boolean NOT NULL DEFAULT false,
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (target_id, point_id)
);

CREATE INDEX index_points_node ON index_points (target_id, node_id);
CREATE INDEX index_points_dense_work ON index_points (target_id, priority DESC, updated_at)
    WHERE dense_hash <> content_hash;
CREATE INDEX index_points_card_stale ON index_points (target_id, node_id) WHERE card_stale;

-- +goose Down
DROP TABLE index_points;
DROP TABLE index_targets;
DROP SEQUENCE index_target_generation;
```

`server/internal/store/queries/index.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: NextIndexTargetGeneration :one
SELECT nextval('index_target_generation')::bigint AS generation;

-- name: InsertIndexTarget :exec
INSERT INTO index_targets (
    id, generation, state, fingerprint, schema_version, tokenizer_version,
    embed_model_id, embed_family, embed_dimension, embed_format_version,
    quantization, files_collection, chunks_collection, canary, cursor_seq, copy_from_id, activated_at
) VALUES (
    @id, @generation, @state, @fingerprint, @schema_version, @tokenizer_version,
    @embed_model_id, @embed_family, @embed_dimension, @embed_format_version,
    @quantization, @files_collection, @chunks_collection, @canary, @cursor_seq, @copy_from_id,
    CASE WHEN @state::text = 'active' THEN now() END
);

-- The table holds a handful of rows; every reader lists it. The canary is read on its own.
-- name: ListIndexTargets :many
SELECT id, generation, state, fingerprint, schema_version, tokenizer_version,
       embed_model_id, embed_family, embed_dimension, embed_format_version,
       quantization, files_collection, chunks_collection, dense_blocked, cursor_seq,
       copy_from_id, fill_after, filled, verify_after, points_total, points_dense,
       created_at, coalesce(activated_at, created_at)::timestamptz AS activated_at
FROM index_targets
ORDER BY generation;

-- name: GetIndexTargetCanary :one
SELECT canary FROM index_targets WHERE id = @id;

-- name: SetIndexTargetCanary :exec
UPDATE index_targets SET canary = @canary, canary_checked_at = now(), updated_at = now() WHERE id = @id;

-- name: SetIndexTargetModelCheck :exec
UPDATE index_targets
SET embed_model_id = @embed_model_id, dense_blocked = @dense_blocked, canary_checked_at = now(), updated_at = now()
WHERE id = @id;

-- name: AdvanceIndexTargetCursor :exec
UPDATE index_targets SET cursor_seq = @cursor_seq, updated_at = now()
WHERE id = @id AND cursor_seq < @cursor_seq;

-- name: SetIndexTargetFill :exec
UPDATE index_targets SET fill_after = @fill_after, filled = @filled, updated_at = now() WHERE id = @id;

-- name: SetIndexTargetVerifyAfter :exec
UPDATE index_targets SET verify_after = @verify_after WHERE id = @id;

-- name: RefreshIndexTargetStats :one
UPDATE index_targets t
SET points_total = s.total, points_dense = s.dense, updated_at = now()
FROM (
    SELECT count(*) AS total, count(*) FILTER (WHERE p.dense_state = 'done') AS dense
    FROM index_points p WHERE p.target_id = @id
) s
WHERE t.id = @id
RETURNING t.points_total, t.points_dense;

-- name: SetIndexTargetState :exec
UPDATE index_targets
SET state = @state,
    activated_at = CASE WHEN @state::text = 'active' THEN now() ELSE activated_at END,
    retired_at = CASE WHEN @state::text = 'retiring' THEN now() ELSE retired_at END,
    updated_at = now()
WHERE id = @id;

-- name: DeleteIndexTarget :exec
DELETE FROM index_targets WHERE id = @id;

-- name: LockIndexTarget :exec
SELECT pg_advisory_xact_lock(@key::bigint);

-- name: ListIndexPointsForNode :many
SELECT point_id, kind, content_hash, dense_hash, applied_seq
FROM index_points
WHERE target_id = @target_id AND node_id = @node_id;

-- name: InsertIndexPoints :exec
INSERT INTO index_points (target_id, point_id, node_id, kind, content_hash, dense_hash, tokens_est, priority, applied_seq)
SELECT @target_id::uuid, unnest(@point_ids::uuid[]), @node_id::uuid, unnest(@kinds::text[]),
       unnest(@content_hashes::text[]), unnest(@dense_hashes::text[]), unnest(@tokens::integer[]),
       @priority::smallint, @applied_seq::bigint
ON CONFLICT (target_id, point_id) DO UPDATE
SET node_id = EXCLUDED.node_id, kind = EXCLUDED.kind, content_hash = EXCLUDED.content_hash,
    dense_hash = EXCLUDED.dense_hash, tokens_est = EXCLUDED.tokens_est, priority = EXCLUDED.priority,
    applied_seq = EXCLUDED.applied_seq, card_stale = false, updated_at = now();

-- The text of an existing point changed. Its dense vector, if any, stays until the backfill replaces it.
-- name: UpdateIndexPointContent :exec
UPDATE index_points
SET content_hash = @content_hash, tokens_est = @tokens_est, priority = @priority, applied_seq = @applied_seq,
    card_stale = false, updated_at = now()
WHERE target_id = @target_id AND point_id = @point_id;

-- name: SetIndexPointsSeq :exec
UPDATE index_points SET applied_seq = @applied_seq
WHERE target_id = @target_id AND node_id = ANY(@node_ids::uuid[]) AND applied_seq < @applied_seq;

-- name: DeleteIndexPoints :exec
DELETE FROM index_points WHERE target_id = @target_id AND point_id = ANY(@point_ids::uuid[]);

-- name: DeleteIndexPointsForNode :exec
DELETE FROM index_points WHERE target_id = @target_id AND node_id = @node_id;

-- name: ListDenseWork :many
SELECT point_id, node_id, kind, content_hash
FROM index_points
WHERE target_id = @target_id AND dense_hash <> content_hash
ORDER BY priority DESC, updated_at, point_id
LIMIT @max_rows;

-- Only points whose text is still the one that was embedded are marked.
-- name: MarkDenseDone :many
UPDATE index_points p
SET dense_hash = p.content_hash, updated_at = now()
FROM (SELECT unnest(@point_ids::uuid[]) AS point_id, unnest(@content_hashes::text[]) AS content_hash) u
WHERE p.target_id = @target_id AND p.point_id = u.point_id AND p.content_hash = u.content_hash
RETURNING p.point_id;

-- name: ResetDense :exec
UPDATE index_points SET dense_hash = '', updated_at = now()
WHERE target_id = @target_id AND point_id = ANY(@point_ids::uuid[]);

-- name: MarkCardsStale :exec
UPDATE index_points SET card_stale = true
WHERE target_id = @target_id AND kind = 'card' AND node_id = ANY(@node_ids::uuid[]);

-- name: ClearCardStale :exec
UPDATE index_points SET card_stale = false
WHERE target_id = @target_id AND node_id = @node_id AND card_stale;

-- name: ListStaleCards :many
SELECT node_id FROM index_points
WHERE target_id = @target_id AND card_stale
ORDER BY node_id
LIMIT @max_rows;

-- name: CountIndexPoints :one
SELECT count(*) AS total,
       count(*) FILTER (WHERE dense_state = 'done') AS dense,
       count(*) FILTER (WHERE dense_hash <> content_hash) AS dense_work,
       count(*) FILTER (WHERE card_stale) AS stale_cards,
       count(*) FILTER (WHERE kind = 'card') AS cards,
       coalesce(sum(tokens_est), 0)::bigint AS tokens
FROM index_points
WHERE target_id = @target_id;

-- name: ListIndexPointsForNodes :many
SELECT point_id, node_id, kind, dense_state, applied_seq
FROM index_points
WHERE target_id = @target_id AND node_id = ANY(@node_ids::uuid[]);

-- name: ListCardNodesAfter :many
SELECT node_id FROM index_points
WHERE target_id = @target_id AND kind = 'card' AND node_id > @after
ORDER BY node_id
LIMIT @max_rows;

-- name: DeleteIndexPointsBatch :execrows
DELETE FROM index_points d
USING (SELECT p.point_id FROM index_points p WHERE p.target_id = @target_id LIMIT @max_rows) s
WHERE d.target_id = @target_id AND d.point_id = s.point_id;
```

Rode `make server-generate`. sqlc não aceita `unnest` com vários argumentos (`function unnest(unknown, unknown, ...) does not exist`); por isso as consultas usam vários `unnest` de um argumento no `SELECT`, que o Postgres percorre em paralelo.

- [ ] **Step 4: Implement `target.go` and `catalog.go`**

Conforme as interfaces. `List` converte `ListIndexTargetsRow` em `Target` (`int32` viram `int`). `View` usa o alvo `active` e o `building` da lista; `Quantized` é `Quantization != "none"`; o cache guarda a última `View` e o instante em que foi feita, sob um `sync.Mutex`.

- [ ] **Step 5: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/index/`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(index): add index targets, index points and the target catalog"
```

---

### Task 5: Impressão digital, nomes e criação das coleções

**Files:**
- Create: `server/internal/index/schema.go`, `server/internal/index/writer.go`
- Test: `server/internal/index/schema_test.go`

**Interfaces:**
- Consumes: `Target`, `Model`, `Aliases` (Task 4); `lexical.Version` (Task 3); `ai.EmbedModel` (P04); `qdranttest.New` (Task 1).
- Produces:
  ```go
  package index

  // SchemaVersion changes when the collections, the payload or the card text change shape.
  const SchemaVersion = 1

  const (
  	VectorCard  = "card"  // dense vector of the files collection
  	VectorDense = "dense" // dense vector of the chunks collection
  	VectorLex   = "lex"   // sparse vector of both collections
  )

  // Fingerprint identifies what makes stored vectors comparable (spec §12.4): model family,
  // dimension and query/document format, plus SchemaVersion and lexical.Version. The model id is
  // left out, so the same model on another runtime keeps the fingerprint. 64 lowercase hex digits.
  func Fingerprint(m Model) string

  // CollectionNames returns "<prefix>_files_<first 12 hex of the fingerprint>_g<generation>" and the
  // same with "chunks".
  func CollectionNames(prefix, fingerprint string, generation int64) (files, chunks string)

  // TargetDimension is the vector size of a new target: the model's, or configured when it is
  // smaller (SFM_EMBED_DIMENSIONS, Matryoshka reduction; spec §9.8). 0 means the model's.
  func TargetDimension(m ai.EmbedModel, configured int) int

  // Reduce truncates v to dim and L2-normalises the result. v is returned as is when len(v) <= dim.
  func Reduce(v []float32, dim int) []float32

  // FilesIndexes and ChunksIndexes are the payload indexes of each collection.
  var FilesIndexes, ChunksIndexes map[string]qdrant.FieldType

  // Writer is the only code that writes to Qdrant.
  type Writer struct{ /* client */ }

  func NewWriter(c *qdrant.Client) *Writer
  // CreateCollections creates both collections of t, unless they exist: the named dense vector
  // (cosine, original on disk) when t has a model, the sparse "lex" vector with the IDF modifier,
  // quantization per t.Quantization kept in RAM, payload on disk, and the payload indexes with
  // space_id as tenant.
  func (w *Writer) CreateCollections(ctx context.Context, t Target) error
  // DropCollections deletes both collections of t; a missing one is not an error.
  func (w *Writer) DropCollections(ctx context.Context, t Target) error
  // PointAliases points both aliases of prefix at t's collections in one atomic operation.
  func (w *Writer) PointAliases(ctx context.Context, prefix string, t Target) error
  ```
  Campos indexados (iguais nas duas coleções, salvo indicação): `space_id` (UUID, `is_tenant`), `node_id`, `folder_id` e `ancestors` (UUID); `media_kind`, `category`, `doc_type`, `language`, `mime`, `extension` e `tags` (keyword); `trashed` e `has_notes` (bool); `created_at`, `updated_at` e `captured_at` (datetime); `seq` (integer). Só em chunks: `kind` (keyword). Só em files: `favorited_by` e `owner_id` (UUID).

- [ ] **Step 1: Write the failing test**

`server/internal/index/schema_test.go`:

```go
package index_test

func testTarget(prefix string, gen int64, dim int, quantization string) index.Target {
	m := index.Model{ID: uuid.New(), Family: "fake-embed", Dimension: dim, FormatVersion: "1"}
	if dim == 0 {
		m = index.Model{}
	}
	fp := index.Fingerprint(m)
	files, chunks := index.CollectionNames(prefix, fp, gen)
	return index.Target{ID: uuid.Must(uuid.NewV7()), Generation: gen, State: index.StateActive, Fingerprint: fp,
		Model: m, Quantization: quantization, FilesCollection: files, ChunksCollection: chunks}
}

func TestFingerprint(t *testing.T) {
	m := index.Model{ID: uuid.New(), Family: "qwen3-embedding-8b", Dimension: 4096, FormatVersion: "1"}
	fp := index.Fingerprint(m)
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(fp) {
		t.Fatalf("fingerprint %q", fp)
	}
	moved := m
	moved.ID = uuid.New()
	if index.Fingerprint(moved) != fp {
		t.Error("the same model on another runtime must keep the fingerprint")
	}
	for name, change := range map[string]func(*index.Model){
		"family":    func(m *index.Model) { m.Family = "other-embed" },
		"dimension": func(m *index.Model) { m.Dimension = 1024 },
		"format":    func(m *index.Model) { m.FormatVersion = "2" },
	} {
		c := m
		change(&c)
		if index.Fingerprint(c) == fp {
			t.Errorf("changing the %s must change the fingerprint", name)
		}
	}
	if index.Fingerprint(index.Model{}) == fp {
		t.Error("a sparse-only target has its own fingerprint")
	}
}

func TestCollectionNamesAndAliases(t *testing.T) {
	f, c := index.CollectionNames("sfm", "0123456789abcdef0123", 7)
	if f != "sfm_files_0123456789ab_g7" || c != "sfm_chunks_0123456789ab_g7" {
		t.Errorf("names = %q, %q", f, c)
	}
	if af, ac := index.Aliases("sfm"); af != "sfm_files" || ac != "sfm_chunks" {
		t.Errorf("aliases = %q, %q", af, ac)
	}
}

func TestTargetDimensionAndReduce(t *testing.T) {
	m := ai.EmbedModel{Dimension: 4096}
	for configured, want := range map[int]int{0: 4096, 1024: 1024, 8192: 4096} {
		if got := index.TargetDimension(m, configured); got != want {
			t.Errorf("TargetDimension(4096, %d) = %d, want %d", configured, got, want)
		}
	}
	if got := index.Reduce([]float32{3, 4, 12}, 2); !reflect.DeepEqual(got, []float32{0.6, 0.8}) {
		t.Errorf("Reduce = %v, want [0.6 0.8]", got)
	}
	if got := index.Reduce([]float32{1, 0}, 2); !reflect.DeepEqual(got, []float32{1, 0}) {
		t.Errorf("Reduce of a vector already at size = %v", got)
	}
}

func TestCreateCollectionsWithModel(t *testing.T) {
	ctx := context.Background()
	c, prefix := qdranttest.New(t)
	w := index.NewWriter(c)
	tg := testTarget(prefix, 1, 8, "scalar")
	for i := 0; i < 2; i++ { // the second call finds the collections and leaves them alone
		if err := w.CreateCollections(ctx, tg); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	for coll, dense := range map[string]string{tg.FilesCollection: index.VectorCard, tg.ChunksCollection: index.VectorDense} {
		info, err := c.GetCollectionInfo(ctx, coll)
		if err != nil {
			t.Fatal(err)
		}
		p := info.GetConfig().GetParams()
		v := p.GetVectorsConfig().GetParamsMap().GetMap()[dense]
		if v.GetSize() != 8 || v.GetDistance() != qdrant.Distance_Cosine || !v.GetOnDisk() {
			t.Errorf("%s: dense vector %q = %v", coll, dense, v)
		}
		if lex := p.GetSparseVectorsConfig().GetMap()[index.VectorLex]; lex.GetModifier() != qdrant.Modifier_Idf {
			t.Errorf("%s: lex = %v, want the IDF modifier", coll, lex)
		}
		if !p.GetOnDiskPayload() {
			t.Errorf("%s: payload must be on disk", coll)
		}
		if s := info.GetConfig().GetQuantizationConfig().GetScalar(); s.GetType() != qdrant.QuantizationType_Int8 || !s.GetAlwaysRam() {
			t.Errorf("%s: quantization = %v", coll, info.GetConfig().GetQuantizationConfig())
		}
		schema := info.GetPayloadSchema()
		if sp := schema["space_id"]; sp.GetDataType() != qdrant.PayloadSchemaType_Uuid || !sp.GetParams().GetUuidIndexParams().GetIsTenant() {
			t.Errorf("%s: space_id index = %v, want a tenant UUID index", coll, sp)
		}
		want := index.ChunksIndexes
		if coll == tg.FilesCollection {
			want = index.FilesIndexes
		}
		for field := range want {
			if schema[field] == nil {
				t.Errorf("%s: no payload index on %s", coll, field)
			}
		}
	}
}

func TestCreateCollectionsSparseOnlyAndQuantization(t *testing.T) {
	ctx := context.Background()
	c, prefix := qdranttest.New(t)
	w := index.NewWriter(c)

	sparse := testTarget(prefix, 1, 0, "scalar")
	if err := w.CreateCollections(ctx, sparse); err != nil {
		t.Fatal(err)
	}
	info, _ := c.GetCollectionInfo(ctx, sparse.ChunksCollection)
	if m := info.GetConfig().GetParams().GetVectorsConfig().GetParamsMap().GetMap(); len(m) != 0 {
		t.Errorf("a sparse-only target has no dense vector: %v", m)
	}
	if info.GetConfig().GetParams().GetSparseVectorsConfig().GetMap()[index.VectorLex] == nil {
		t.Error("a sparse-only target still has lex")
	}

	binary := testTarget(prefix, 2, 8, "binary")
	none := testTarget(prefix, 3, 8, "none")
	for _, tg := range []index.Target{binary, none} {
		if err := w.CreateCollections(ctx, tg); err != nil {
			t.Fatal(err)
		}
	}
	if info, _ := c.GetCollectionInfo(ctx, binary.ChunksCollection); info.GetConfig().GetQuantizationConfig().GetBinary() == nil {
		t.Errorf("binary quantization = %v", info.GetConfig().GetQuantizationConfig())
	}
	if info, _ := c.GetCollectionInfo(ctx, none.ChunksCollection); info.GetConfig().GetQuantizationConfig() != nil {
		t.Errorf("no quantization expected, got %v", info.GetConfig().GetQuantizationConfig())
	}
}

func TestPointAliasesSwitchesBothAtOnce(t *testing.T) {
	ctx := context.Background()
	c, prefix := qdranttest.New(t)
	w := index.NewWriter(c)
	a, b := testTarget(prefix, 1, 8, "scalar"), testTarget(prefix, 2, 8, "scalar")
	for _, tg := range []index.Target{a, b} {
		if err := w.CreateCollections(ctx, tg); err != nil {
			t.Fatal(err)
		}
	}
	aliasesOf := func() map[string]string {
		all, err := c.ListAliases(ctx)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		for _, al := range all {
			m[al.GetAliasName()] = al.GetCollectionName()
		}
		return m
	}
	files, chunks := index.Aliases(prefix)
	for _, tg := range []index.Target{a, b} {
		if err := w.PointAliases(ctx, prefix, tg); err != nil {
			t.Fatal(err)
		}
		if got := aliasesOf(); got[files] != tg.FilesCollection || got[chunks] != tg.ChunksCollection {
			t.Errorf("after pointing at generation %d: %v", tg.Generation, got)
		}
	}
	for i := 0; i < 2; i++ {
		if err := w.DropCollections(ctx, a); err != nil {
			t.Fatalf("drop %d: %v", i+1, err)
		}
	}
	if ok, _ := c.CollectionExists(ctx, a.ChunksCollection); ok {
		t.Error("the dropped collection still exists")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/index/ -run 'Fingerprint|CollectionNames|TargetDimension|CreateCollections|PointAliases'`
Expected: FAIL de compilação (`index.Fingerprint` não existe).

- [ ] **Step 3: Implement `schema.go` and `writer.go`**

`Fingerprint` é o SHA-256 em hexadecimal de `fmt.Sprintf("sfm-index\x00%s\x00%d\x00%s\x00%d\x00%d", m.Family, m.Dimension, m.FormatVersion, SchemaVersion, lexical.Version)`. `Reduce` copia os `dim` primeiros valores e divide pela norma L2 (norma 0 devolve a cópia como está).

`CreateCollections`, para cada coleção: `CollectionExists`; se não existe, `CreateCollection` com `VectorsConfig: qdrant.NewVectorsConfigMap(map[string]*qdrant.VectorParams{<card|dense>: {Size, Distance: qdrant.Distance_Cosine, OnDisk: ptr(true)}})` só quando o alvo tem modelo; `SparseVectorsConfig: qdrant.NewSparseVectorsConfig(map[string]*qdrant.SparseVectorParams{"lex": {Modifier: qdrant.Modifier_Idf.Enum()}})`; `OnDiskPayload: ptr(true)`; `QuantizationConfig` conforme `t.Quantization`: `scalar` é `qdrant.NewQuantizationScalar(&qdrant.ScalarQuantization{Type: qdrant.QuantizationType_Int8, Quantile: ptr(float32(0.99)), AlwaysRam: ptr(true)})`, `binary` é `qdrant.NewQuantizationBinary(&qdrant.BinaryQuantization{AlwaysRam: ptr(true)})`, `none` não manda nada. Os campos `Memory` do cliente 1.20 não são usados: o servidor fixado é 1.19. Depois, `GetCollectionInfo(...).GetPayloadSchema()` e um `CreateFieldIndex(..., Wait: ptr(true))` para cada campo de `FilesIndexes` ou `ChunksIndexes` que ainda não está no esquema (assim uma criação interrompida se completa na próxima chamada); o de `space_id` com `qdrant.NewPayloadIndexParamsUUID(&qdrant.UuidIndexParams{IsTenant: ptr(true)})`.

`DropCollections` ignora `codes.NotFound`. `PointAliases` lê `ListAliases` e faz um único `UpdateAliases` com, para cada um dos dois aliases, `qdrant.NewAliasDelete(alias)` (só se ele já existe) seguido de `qdrant.NewAliasCreate(alias, coleção)`: a troca dos dois é uma operação só.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/index/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(index): create the files and chunks collections, fingerprints and aliases"
```

---

### Task 6: Documento do arquivo, cartão e payloads

**Files:**
- Create: `server/internal/index/doc.go`, `server/internal/index/card.go`, `server/internal/index/payload.go`
- Test: `server/internal/index/doc_test.go`

**Interfaces:**
- Consumes: `files.Version`, `files.Tag` (P02); `pipeline.Probe`, `pipeline.Run`, `pipeline.StageInfo`, `pipeline.Chunk`, `pipeline.Locator` (P02/P05); `analysis.Analysis`, `analysis.Entities`, `analysis.KeyDate`, `analysis.Amount` (P05); `notes.Note` (P05); `Model` (Task 4); `SchemaVersion` (Task 5).
- Produces:
  ```go
  package index

  // CardNamespace makes the card point id of a node (contract §4.11). Never change it.
  var CardNamespace = uuid.MustParse("7f6b3f4e-2a1c-4d6e-9b0a-5c3e8d1f2a47")

  // CardPointID is uuid.NewSHA1(CardNamespace, nodeID[:]).
  func CardPointID(nodeID uuid.UUID) uuid.UUID

  // FileDoc is everything the index stores about one node, read from Postgres.
  type FileDoc struct {
  	NodeID      uuid.UUID
  	SpaceID     uuid.UUID
  	Folder      bool // only NodeID, SpaceID, Folder, Path, Ancestors and Trashed are set for a folder
  	ParentID    uuid.UUID
  	Ancestors   []uuid.UUID // from the space root to the parent (files.Location)
  	Path        string      // display path, e.g. "/Documents/2023/contract.pdf"
  	Name        string
  	OwnerID     uuid.UUID
  	CreatedAt   time.Time
  	UpdatedAt   time.Time
  	TrashedAt   *time.Time
  	Trashed     bool // the node or one of its ancestors is in the trash
  	Version     files.Version
  	MediaKind   string // file_versions.media_kind of the current version; "" until the probe sets it
  	Category    string // file_versions.category of the current version; "" until the analysis sets it
  	Probe       *pipeline.Probe
  	Run         *pipeline.Run
  	Tags        []files.Tag
  	FavoritedBy []uuid.UUID
  	Analysis    *analysis.Analysis
  	Notes       []notes.Note
  	Chunks      []pipeline.Chunk // chunks of the current version and of the notes
  }

  // CardMaxRunes caps the card text.
  const CardMaxRunes = 16000

  // CardText is the text of the file's card (spec §12.2): name, path, title, summary, category,
  // tags (not rejected, sorted), entities and notes (oldest first). Lines without a value are left out.
  func CardText(d FileDoc) string
  // ChunkText is what a chunk point is embedded and tokenized from: the section title and the text.
  func ChunkText(c pipeline.Chunk) string
  // ContentHash is the first 32 hex digits of the SHA-256 of text.
  func ContentHash(text string) string
  // EstimateTokens is (runes+3)/4, for cost estimates.
  func EstimateTokens(text string) int

  // FilePayload is the payload of the file point: every metadata field of spec §12.1.
  func FilePayload(d FileDoc, card string, m Model, seq int64) map[string]any
  // ChunkFields are the file fields copied into every chunk point of the node.
  func ChunkFields(d FileDoc, seq int64) map[string]any
  // ChunkPayload is ChunkFields plus the chunk's own fields.
  func ChunkPayload(d FileDoc, c pipeline.Chunk, seq int64) map[string]any
  // CardChunkPayload is ChunkFields plus kind "card", ordinal 0, the card text and an empty locator.
  func CardChunkPayload(d FileDoc, card string, seq int64) map[string]any
  // PayloadValues converts a payload for the Qdrant client, replacing invalid UTF-8 with U+FFFD.
  // The client's NewValueMap panics on invalid UTF-8; this never does.
  func PayloadValues(m map[string]any) (map[string]*qdrant.Value, error)
  ```
  Chaves de `ChunkFields`: `space_id`, `node_id`, `name`, `title`, `extension`, `mime`, `media_kind`, `path`, `folder_id`, `ancestors`, `category`, `doc_type`, `language`, `tags`, `trashed`, `has_notes`, `created_at`, `updated_at`, `captured_at` (só se conhecida), `seq`. `FilePayload` acrescenta `size`, `sha256`, `version_id`, `version_no`, `client_mtime` e `trashed_at` (só se houver), `owner_id`, `favorited_by`, `tags_user`, `tags_ai`, `summary`, `entities`, `key_dates`, `amounts`, `sensitivity`, `suggested_name`, `duration_ms`, `width`, `height`, `pages` e `location` (só se houver), `notes_count`, `pipeline_status` e `pipeline_stages` (só com execução), `analysis_model`, `embed_model`, `embed_dimension`, `schema_version`, `card_text`. `ChunkPayload` acrescenta a `ChunkFields`: `kind`, `ordinal`, `heading`, `text`, `locator` e, conforme a origem, `version_id` ou `note_id`. Tipos: UUID e data como `string` (data em RFC 3339 UTC), inteiros como `int64`, números como `float64`, listas de texto como `[]string` (vazia, nunca `nil`), objetos como `map[string]any`, listas de objetos como `[]map[string]any`. A extensão vem do `Probe` e, sem ele, do nome. `media_kind` e `category` vêm de `FileDoc.MediaKind` e `FileDoc.Category` (colunas de `file_versions` do P02 parte A) e ficam fora do payload enquanto vazias; a linha `Category:` do cartão usa `FileDoc.Category`.

- [ ] **Step 1: Write the failing test**

`server/internal/index/doc_test.go`:

```go
package index_test

func ptr[T any](v T) *T { return &v }

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func sampleDoc() index.FileDoc {
	return index.FileDoc{
		NodeID:    uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000001"),
		SpaceID:   uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000aa"),
		ParentID:  uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000a1"),
		Ancestors: []uuid.UUID{uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000a0"), uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000a1")},
		Path:      "/Documentos/2023/contrato-aluguel.pdf",
		Name:      "contrato-aluguel.pdf",
		OwnerID:   uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000b1"),
		CreatedAt: at("2026-11-01T10:00:00Z"),
		UpdatedAt: at("2026-11-02T11:00:00Z"),
		Version: files.Version{ID: uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000c1"), VersionNo: 3,
			BlobSHA256: "ab12", Size: 1234, MIME: "application/pdf", ClientMTime: ptr(at("2023-03-01T08:00:00Z"))},
		MediaKind: "document", Category: "legal",
		Probe:     &pipeline.Probe{MediaKind: "document", MIME: "application/pdf", Extension: "pdf", Pages: ptr(12)},
		Run: &pipeline.Run{Status: "ready", Stages: map[string]pipeline.StageInfo{
			"probe": {State: pipeline.Done}, "analyze": {State: pipeline.Done}}},
		Tags: []files.Tag{{Name: "aluguel", Source: "user"}, {Name: "reajuste", Source: "ai"},
			{Name: "2023", Source: "user"}, {Name: "multa", Source: "ai", Rejected: true}},
		FavoritedBy: []uuid.UUID{uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000b2")},
		Analysis: &analysis.Analysis{
			Title: "Contrato de locação", Summary: "Contrato de locação do apartamento com reajuste anual pelo IGP-M.",
			Category: "legal", DocType: "contract", Language: "pt-BR",
			Entities: analysis.Entities{People: []string{"Maria Souza"}, Organizations: []string{"Imobiliária Central"},
				Places: []string{"São Paulo"}},
			KeyDates:    []analysis.KeyDate{{Date: "2023-03-01", Label: "start"}},
			Amounts:     []analysis.Amount{{Value: 2500, Currency: "BRL", Label: "rent"}},
			Sensitivity: "financial", Model: "chat-model",
		},
		Notes: []notes.Note{
			{ID: uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000d2"), Kind: "text",
				Text: "lembrar de renegociar o reajuste em março", CreatedAt: at("2026-11-03T09:00:00Z")},
			{ID: uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000d1"), Kind: "voice",
				Text: "esse é o contrato do apartamento", CreatedAt: at("2026-11-02T09:00:00Z")},
		},
	}
}

const wantCard = "contrato-aluguel.pdf\n" +
	"/Documentos/2023/contrato-aluguel.pdf\n" +
	"Title: Contrato de locação\n" +
	"Summary: Contrato de locação do apartamento com reajuste anual pelo IGP-M.\n" +
	"Category: legal\n" +
	"Tags: 2023, aluguel, reajuste\n" +
	"People: Maria Souza\n" +
	"Organizations: Imobiliária Central\n" +
	"Places: São Paulo\n" +
	"Notes:\n" +
	"esse é o contrato do apartamento\n" +
	"lembrar de renegociar o reajuste em março"

func TestCardPointIDIsFixed(t *testing.T) {
	n := uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000001")
	if got := index.CardPointID(n); got != uuid.MustParse("fd8cd84f-af8c-5b67-a088-b31e66c20d0a") {
		t.Errorf("CardPointID = %s; the namespace or the derivation changed", got)
	}
}

func TestCardText(t *testing.T) {
	if got := index.CardText(sampleDoc()); got != wantCard {
		t.Errorf("CardText:\n%s\nwant:\n%s", got, wantCard)
	}
	bare := index.FileDoc{Name: "IMG_2034.JPG", Path: "/Fotos/IMG_2034.JPG"}
	if got := index.CardText(bare); got != "IMG_2034.JPG\n/Fotos/IMG_2034.JPG" {
		t.Errorf("card without analysis = %q", got)
	}
	long := index.FileDoc{Name: "x.txt", Path: "/x.txt", Notes: []notes.Note{{Text: strings.Repeat("á", 20000)}}}
	card := index.CardText(long)
	if n := utf8.RuneCountInString(card); n != index.CardMaxRunes || !strings.HasPrefix(card, "x.txt\n/x.txt\nNotes:\n") {
		t.Errorf("capped card: %d runes, starts %q", n, card[:20])
	}
}

func TestChunkTextHashAndTokens(t *testing.T) {
	if got := index.ChunkText(pipeline.Chunk{Heading: "Cláusula 5", Text: "Do reajuste"}); got != "Cláusula 5\nDo reajuste" {
		t.Errorf("ChunkText = %q", got)
	}
	if got := index.ChunkText(pipeline.Chunk{Text: "só texto"}); got != "só texto" {
		t.Errorf("ChunkText without heading = %q", got)
	}
	if got := index.ContentHash("abc"); got != "ba7816bf8f01cfea414140de5dae2223" {
		t.Errorf("ContentHash = %q", got)
	}
	for in, want := range map[string]int{"": 0, "abcd": 1, "abcde": 2} {
		if got := index.EstimateTokens(in); got != want {
			t.Errorf("EstimateTokens(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestFilePayload(t *testing.T) {
	d := sampleDoc()
	m := index.Model{ID: uuid.New(), Family: "fake-embed", Dimension: 64, FormatVersion: "1"}
	p := index.FilePayload(d, wantCard, m, 42)
	want := map[string]any{
		"space_id": "018f3b5e-7c1a-7000-8000-0000000000aa", "node_id": "018f3b5e-7c1a-7000-8000-000000000001",
		"name": "contrato-aluguel.pdf", "title": "Contrato de locação", "extension": "pdf",
		"mime": "application/pdf", "media_kind": "document", "path": "/Documentos/2023/contrato-aluguel.pdf",
		"folder_id": "018f3b5e-7c1a-7000-8000-0000000000a1",
		"ancestors": []string{"018f3b5e-7c1a-7000-8000-0000000000a0", "018f3b5e-7c1a-7000-8000-0000000000a1"},
		"category":  "legal", "doc_type": "contract", "language": "pt-BR",
		"tags": []string{"2023", "aluguel", "reajuste"}, "tags_user": []string{"2023", "aluguel"}, "tags_ai": []string{"reajuste"},
		"trashed": false, "has_notes": true, "notes_count": int64(2),
		"created_at": "2026-11-01T10:00:00Z", "updated_at": "2026-11-02T11:00:00Z", "client_mtime": "2023-03-01T08:00:00Z",
		"size": int64(1234), "sha256": "ab12", "version_id": "018f3b5e-7c1a-7000-8000-0000000000c1", "version_no": int64(3),
		"owner_id": "018f3b5e-7c1a-7000-8000-0000000000b1", "favorited_by": []string{"018f3b5e-7c1a-7000-8000-0000000000b2"},
		"summary": "Contrato de locação do apartamento com reajuste anual pelo IGP-M.",
		"entities": map[string]any{"people": []string{"Maria Souza"}, "organizations": []string{"Imobiliária Central"},
			"places": []string{"São Paulo"}, "products": []string{}},
		"key_dates":      []map[string]any{{"date": "2023-03-01", "label": "start"}},
		"amounts":        []map[string]any{{"value": 2500.0, "currency": "BRL", "label": "rent"}},
		"sensitivity":    "financial", "pages": int64(12),
		"pipeline_status": "ready", "pipeline_stages": map[string]any{"probe": "done", "analyze": "done"},
		"analysis_model":  "chat-model", "embed_model": "fake-embed", "embed_dimension": int64(64),
		"schema_version":  int64(index.SchemaVersion), "card_text": wantCard, "seq": int64(42),
	}
	for k, v := range want {
		if !reflect.DeepEqual(p[k], v) {
			t.Errorf("%s = %#v, want %#v", k, p[k], v)
		}
	}
	for _, k := range []string{"trashed_at", "captured_at", "location", "duration_ms", "width", "height", "suggested_name"} {
		if _, ok := p[k]; ok {
			t.Errorf("%s must be absent when unknown: %#v", k, p[k])
		}
	}
	unlabeled := sampleDoc()
	unlabeled.MediaKind, unlabeled.Category = "", ""
	for k, v := range index.FilePayload(unlabeled, wantCard, m, 42) {
		if k == "media_kind" || k == "category" {
			t.Errorf("%s must be absent until it is known: %#v", k, v)
		}
	}
	d.Probe.Latitude, d.Probe.Longitude = ptr(-23.5), ptr(-46.6)
	if loc := index.FilePayload(d, wantCard, m, 42)["location"]; !reflect.DeepEqual(loc, map[string]any{"lat": -23.5, "lon": -46.6}) {
		t.Errorf("location = %#v", loc)
	}
	if _, err := index.PayloadValues(p); err != nil {
		t.Errorf("PayloadValues: %v", err)
	}
}

func TestChunkPayloads(t *testing.T) {
	d := sampleDoc()
	fields := index.ChunkFields(d, 42)
	c := pipeline.Chunk{ID: uuid.New(), NodeID: d.NodeID, VersionID: &d.Version.ID, Kind: pipeline.ChunkContent,
		Ordinal: 2, Heading: "Cláusula 5", Text: "Do reajuste anual", Locator: pipeline.Locator{Page: ptr(3)}}
	p := index.ChunkPayload(d, c, 42)
	for k, v := range fields {
		if !reflect.DeepEqual(p[k], v) {
			t.Errorf("%s = %#v, want the file's %#v", k, p[k], v)
		}
	}
	own := map[string]any{"kind": "content", "ordinal": int64(2), "heading": "Cláusula 5", "text": "Do reajuste anual",
		"locator": map[string]any{"page": int64(3)}, "version_id": d.Version.ID.String()}
	for k, v := range own {
		if !reflect.DeepEqual(p[k], v) {
			t.Errorf("%s = %#v, want %#v", k, p[k], v)
		}
	}
	for _, k := range []string{"summary", "card_text", "favorited_by", "note_id"} {
		if _, ok := p[k]; ok {
			t.Errorf("a chunk point must not carry %s", k)
		}
	}
	card := index.CardChunkPayload(d, wantCard, 42)
	if card["kind"] != "card" || card["text"] != wantCard || card["ordinal"] != int64(0) ||
		!reflect.DeepEqual(card["locator"], map[string]any{}) || card["name"] != "contrato-aluguel.pdf" {
		t.Errorf("card chunk payload = %#v", card)
	}
}

func TestPayloadSanitizesInvalidUTF8(t *testing.T) {
	d := sampleDoc()
	d.Name = "bad\xffname.pdf"
	c := pipeline.Chunk{ID: uuid.New(), Kind: pipeline.ChunkContent, Text: "texto\xfe quebrado"}
	p := index.ChunkPayload(d, c, 1)
	if p["name"] != "bad�name.pdf" || p["text"] != "texto� quebrado" {
		t.Errorf("name = %q, text = %q", p["name"], p["text"])
	}
	if _, err := index.PayloadValues(p); err != nil {
		t.Errorf("PayloadValues: %v", err)
	}
	if _, err := index.PayloadValues(map[string]any{"x": "raw\xff"}); err != nil {
		t.Errorf("PayloadValues must clean strings itself: %v", err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/index/ -run 'Card|Chunk|Payload'`
Expected: FAIL de compilação (`index.FileDoc` não existe).

- [ ] **Step 3: Implement `doc.go`, `card.go` and `payload.go`**

Conforme as interfaces. Toda string que entra num payload ou no cartão passa por `strings.ToValidUTF8(s, "�")`. `CardText` monta as linhas na ordem do teste, junta com `"\n"` e corta em `CardMaxRunes` runas. `PayloadValues` percorre o mapa (inclusive listas e mapas aninhados), limpa as strings e chama `qdrant.TryValueMap`, que devolve erro em vez de entrar em pânico. Nas datas, `t.UTC().Format(time.RFC3339)`. `pipeline_stages` mapeia cada estágio para `string(info.State)`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/index/ -run 'Card|Chunk|Payload'`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(index): build the file card and the file and chunk payloads"
```

---

### Task 7: Fonte de verdade (`Source`), consultas sobre `nodes` e os substitutos de teste

**Files:**
- Create: `server/internal/store/queries/index_nodes.sql`
- Create (gerado): `server/internal/store/db/index_nodes.sql.go`
- Create: `server/internal/index/source.go`
- Create: `server/internal/index/indextest/source.go`, `server/internal/index/indextest/nodes.go`
- Test: `server/internal/index/source_test.go`, `server/internal/index/indextest/source_test.go`

**Interfaces:**
- Consumes: `files.Node`, `files.Version`, `files.Tag`, `files.KindFolder` (P02); `apperr.Error`, `apperr.NotFound` (P02); `analysis.Analysis` (P05); `notes.Note` (P05); `pipeline.Run`, `pipeline.Probe`, `pipeline.Chunk` (P02/P05); `FileDoc` (Task 6); `pgtest.NewDatabase`, `store.Migrate` (P01).
- Produces:
  - Consultas geradas (só leitura, sobre as tabelas `nodes` e `file_versions` do P02): `ListFileNodesAfter(ctx, {After, MaxRows}) ([]uuid.UUID, error)`, `CountFileNodes(ctx) (int64, error)`, `ExistingNodes(ctx, ids []uuid.UUID) ([]uuid.UUID, error)`, `EffectiveTrashed(ctx, nodeID uuid.UUID) (bool, error)`, `ListSubtreeFiles(ctx, folderID uuid.UUID) ([]ListSubtreeFilesRow{ID, RelIds []uuid.UUID, RelNames []string, Trashed bool}, error)`, `VersionLabels(ctx, versionID uuid.UUID) (VersionLabelsRow{MediaKind string, Category string}, error)`.
  ```go
  package index

  // ErrGone reports a node that no longer exists.
  var ErrGone = errors.New("index: the node is gone")

  // SubtreeFile is a file below a folder, as seen from that folder.
  type SubtreeFile struct {
  	NodeID   uuid.UUID
  	RelIDs   []uuid.UUID // folders strictly below the folder, down to the file's parent
  	RelNames []string    // names from just below the folder down to the file itself
  	Trashed  bool        // the file or a folder of RelIDs is in the trash
  }

  // Source reads what the index materialises.
  type Source interface {
  	FileDoc(ctx context.Context, nodeID uuid.UUID) (FileDoc, error) // ErrGone when the node does not exist
  	Subtree(ctx context.Context, folderID uuid.UUID) ([]SubtreeFile, error)
  	FileNodesAfter(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) // every file, trashed too, id order
  	CountFileNodes(ctx context.Context) (int64, error)
  	ExistingNodes(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error)
  	ChunksByIDs(ctx context.Context, ids []uuid.UUID) ([]pipeline.Chunk, error)
  }

  // The readers NewSource needs. *files.Service, *analysis.Store, *notes.Service, *pipeline.Runs,
  // *pipeline.Artifacts and *pipeline.Chunks satisfy them with the contract's signatures.
  type FilesReader interface {
  	Node(ctx context.Context, nodeID uuid.UUID) (files.Node, error)
  	CurrentVersion(ctx context.Context, nodeID uuid.UUID) (files.Version, error)
  	Location(ctx context.Context, nodeID uuid.UUID) (path string, ancestors []uuid.UUID, err error)
  	Tags(ctx context.Context, nodeID uuid.UUID) ([]files.Tag, error)
  	FavoritedBy(ctx context.Context, nodeID uuid.UUID) ([]uuid.UUID, error)
  }
  type AnalysisReader interface {
  	Get(ctx context.Context, nodeID uuid.UUID) (analysis.Analysis, bool, error)
  }
  type NotesReader interface {
  	ForNode(ctx context.Context, nodeID uuid.UUID) ([]notes.Note, error)
  }
  type RunsReader interface {
  	Get(ctx context.Context, versionID uuid.UUID) (pipeline.Run, bool, error)
  }
  type ArtifactsReader interface {
  	Get(ctx context.Context, versionID uuid.UUID, kind string, out any) (found bool, err error)
  }
  type ChunksReader interface {
  	ForNode(ctx context.Context, nodeID uuid.UUID) ([]pipeline.Chunk, error)
  	ByIDs(ctx context.Context, ids []uuid.UUID) ([]pipeline.Chunk, error)
  }

  type SourceDeps struct {
  	Files     FilesReader
  	Analyses  AnalysisReader
  	Notes     NotesReader
  	Runs      RunsReader
  	Artifacts ArtifactsReader
  	Chunks    ChunksReader
  	Queries   *db.Queries // index_nodes.sql
  }

  func NewSource(d SourceDeps) Source
  ```
  ```go
  package indextest

  // FakeSource is an in-memory index.Source, safe for concurrent use. Like files.Location, it
  // derives a node's Path, Ancestors and Trashed from its stored parent folder when there is one.
  type FakeSource struct{ /* ... */ }

  func NewFakeSource() *FakeSource
  func (s *FakeSource) Put(d index.FileDoc)              // a file or (d.Folder) a folder; replaces
  func (s *FakeSource) Get(id uuid.UUID) index.FileDoc   // the stored document, for a test to change and Put back
  func (s *FakeSource) Remove(id uuid.UUID)
  func (s *FakeSource) FailFor(id uuid.UUID, err error)  // FileDoc returns err for that node; nil clears it
  // ... plus the six methods of index.Source.

  // NodeTable stands in for P02's nodes and file_versions tables: tables with only the columns the
  // index reads (nodes: id, space_id, parent_id, kind, name, trashed_at; file_versions: id, node_id,
  // media_kind, category) in schema p06_standin of a migrated database.
  // Queries() runs with search_path p06_standin,public, so index_nodes.sql and search.sql run
  // unchanged against rows the test controls.
  type NodeTable struct{ /* pool */ }

  func NewNodeTable(t testing.TB) *NodeTable
  func (n *NodeTable) Queries() *db.Queries
  func (n *NodeTable) Folder(t testing.TB, space, parent uuid.UUID, name string) uuid.UUID // parent uuid.Nil: a space root
  func (n *NodeTable) File(t testing.TB, space, parent uuid.UUID, name string) uuid.UUID
  func (n *NodeTable) Trash(t testing.TB, id uuid.UUID)
  // Labels stores the media kind and category of a version ("" stores NULL).
  func (n *NodeTable) Labels(t testing.TB, versionID, nodeID uuid.UUID, mediaKind, category string)
  ```

- [ ] **Step 1: Write the failing tests**

`server/internal/index/source_test.go`:

```go
package index_test

type fakeFilesReader struct {
	node      files.Node
	version   files.Version
	path      string
	ancestors []uuid.UUID
	missing   bool
}

func (f fakeFilesReader) Node(_ context.Context, id uuid.UUID) (files.Node, error) {
	if f.missing {
		return files.Node{}, apperr.New(apperr.NotFound, "not_found", "no such node")
	}
	return f.node, nil
}
func (f fakeFilesReader) CurrentVersion(context.Context, uuid.UUID) (files.Version, error) { return f.version, nil }
func (f fakeFilesReader) Location(context.Context, uuid.UUID) (string, []uuid.UUID, error) {
	return f.path, f.ancestors, nil
}
func (f fakeFilesReader) Tags(context.Context, uuid.UUID) ([]files.Tag, error) {
	return []files.Tag{{Name: "aluguel", Source: "user"}}, nil
}
func (f fakeFilesReader) FavoritedBy(context.Context, uuid.UUID) ([]uuid.UUID, error) { return nil, nil }

type fakeAnalyses struct{ a *analysis.Analysis }

func (f fakeAnalyses) Get(context.Context, uuid.UUID) (analysis.Analysis, bool, error) {
	if f.a == nil {
		return analysis.Analysis{}, false, nil
	}
	return *f.a, true, nil
}

type fakeNotes struct{ n []notes.Note }

func (f fakeNotes) ForNode(context.Context, uuid.UUID) ([]notes.Note, error) { return f.n, nil }

type fakeRuns struct{}

func (fakeRuns) Get(_ context.Context, v uuid.UUID) (pipeline.Run, bool, error) {
	return pipeline.Run{VersionID: v, Status: "partial"}, true, nil
}

type fakeArtifacts struct{ probe *pipeline.Probe }

func (f fakeArtifacts) Get(_ context.Context, _ uuid.UUID, kind string, out any) (bool, error) {
	if kind != "probe" || f.probe == nil {
		return false, nil
	}
	b, _ := json.Marshal(f.probe)
	return true, json.Unmarshal(b, out)
}

type fakeChunks struct{ c []pipeline.Chunk }

func (f fakeChunks) ForNode(context.Context, uuid.UUID) ([]pipeline.Chunk, error) { return f.c, nil }
func (f fakeChunks) ByIDs(_ context.Context, ids []uuid.UUID) ([]pipeline.Chunk, error) {
	var out []pipeline.Chunk
	for _, c := range f.c {
		if slices.Contains(ids, c.ID) {
			out = append(out, c)
		}
	}
	return out, nil
}

func TestSourceAssemblesFileDoc(t *testing.T) {
	ctx := context.Background()
	nt := indextest.NewNodeTable(t)
	space := uuid.New()
	root := nt.Folder(t, space, uuid.Nil, "")
	docs := nt.Folder(t, space, root, "Documentos")
	file := nt.File(t, space, docs, "contrato.pdf")
	nt.Trash(t, docs)

	current, old, note := uuid.New(), uuid.New(), uuid.New()
	nt.Labels(t, current, file, "document", "legal")
	chunks := []pipeline.Chunk{
		{ID: uuid.New(), NodeID: file, VersionID: &current, Kind: pipeline.ChunkContent, Text: "atual"},
		{ID: uuid.New(), NodeID: file, VersionID: &old, Kind: pipeline.ChunkContent, Text: "versão antiga"},
		{ID: uuid.New(), NodeID: file, NoteID: &note, Kind: pipeline.ChunkNote, Text: "nota"},
	}
	src := index.NewSource(index.SourceDeps{
		Files: fakeFilesReader{
			node:    files.Node{ID: file, SpaceID: space, ParentID: &docs, Kind: files.KindFile, Name: "contrato.pdf"},
			version: files.Version{ID: current, NodeID: file, VersionNo: 2, MIME: "application/pdf"},
			path:    "/Documentos/contrato.pdf", ancestors: []uuid.UUID{root, docs},
		},
		Analyses:  fakeAnalyses{a: &analysis.Analysis{Title: "Contrato"}},
		Notes:     fakeNotes{n: []notes.Note{{ID: note, Text: "nota"}}},
		Runs:      fakeRuns{},
		Artifacts: fakeArtifacts{probe: &pipeline.Probe{MediaKind: "document", Extension: "pdf"}},
		Chunks:    fakeChunks{c: chunks},
		Queries:   nt.Queries(),
	})
	d, err := src.FileDoc(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if d.Folder || d.SpaceID != space || d.ParentID != docs || d.Path != "/Documentos/contrato.pdf" ||
		!slices.Equal(d.Ancestors, []uuid.UUID{root, docs}) || d.Name != "contrato.pdf" {
		t.Errorf("node fields = %+v", d)
	}
	if !d.Trashed {
		t.Error("a file inside a folder in the trash is trashed")
	}
	if d.Version.ID != current || d.Probe == nil || d.Probe.MediaKind != "document" || d.Run == nil ||
		d.Run.Status != "partial" || d.Analysis == nil || d.Analysis.Title != "Contrato" ||
		len(d.Tags) != 1 || len(d.Notes) != 1 {
		t.Errorf("sources = %+v", d)
	}
	if d.MediaKind != "document" || d.Category != "legal" {
		t.Errorf("labels = %q, %q; want the current version's file_versions columns", d.MediaKind, d.Category)
	}
	if len(d.Chunks) != 2 || d.Chunks[0].Text != "atual" || d.Chunks[1].Text != "nota" {
		t.Errorf("chunks = %+v; want the current version's and the note's only", d.Chunks)
	}
}

func TestSourceMissingNodeIsGone(t *testing.T) {
	src := index.NewSource(index.SourceDeps{Files: fakeFilesReader{missing: true}, Queries: indextest.NewNodeTable(t).Queries()})
	if _, err := src.FileDoc(context.Background(), uuid.New()); !errors.Is(err, index.ErrGone) {
		t.Errorf("err = %v, want index.ErrGone", err)
	}
}

func TestSourceFolderDoc(t *testing.T) {
	nt := indextest.NewNodeTable(t)
	space := uuid.New()
	root := nt.Folder(t, space, uuid.Nil, "")
	f := nt.Folder(t, space, root, "Fotos")
	src := index.NewSource(index.SourceDeps{
		Files:   fakeFilesReader{node: files.Node{ID: f, SpaceID: space, ParentID: &root, Kind: files.KindFolder, Name: "Fotos"}, path: "/Fotos", ancestors: []uuid.UUID{root}},
		Queries: nt.Queries(),
	})
	d, err := src.FileDoc(context.Background(), f)
	if err != nil || !d.Folder || d.Path != "/Fotos" || !slices.Equal(d.Ancestors, []uuid.UUID{root}) || d.Trashed {
		t.Errorf("folder doc = %+v, %v", d, err)
	}
}

func TestNodeQueries(t *testing.T) {
	ctx := context.Background()
	nt := indextest.NewNodeTable(t)
	q := nt.Queries()
	space, other := uuid.New(), uuid.New()
	root := nt.Folder(t, space, uuid.Nil, "")
	a := nt.Folder(t, space, root, "A")
	b := nt.Folder(t, space, a, "B")
	f1 := nt.File(t, space, a, "f1.txt")
	f2 := nt.File(t, space, b, "f2.txt")
	f3 := nt.File(t, space, root, "f3.txt")
	g := nt.File(t, other, nt.Folder(t, other, uuid.Nil, ""), "g.txt")
	nt.Trash(t, b)

	sub, err := q.ListSubtreeFiles(ctx, a)
	if err != nil || len(sub) != 2 {
		t.Fatalf("subtree = %+v, %v", sub, err)
	}
	if sub[0].ID != f1 || len(sub[0].RelIds) != 0 || !slices.Equal(sub[0].RelNames, []string{"f1.txt"}) || sub[0].Trashed {
		t.Errorf("f1 = %+v", sub[0])
	}
	if sub[1].ID != f2 || !slices.Equal(sub[1].RelIds, []uuid.UUID{b}) || !slices.Equal(sub[1].RelNames, []string{"B", "f2.txt"}) || !sub[1].Trashed {
		t.Errorf("f2 = %+v", sub[1])
	}
	for id, want := range map[uuid.UUID]bool{f1: false, f2: true, b: true, f3: false} {
		if got, err := q.EffectiveTrashed(ctx, id); err != nil || got != want {
			t.Errorf("EffectiveTrashed = %v, %v; want %v", got, err, want)
		}
	}
	all, _ := q.ListFileNodesAfter(ctx, db.ListFileNodesAfterParams{After: uuid.Nil, MaxRows: 10})
	if !slices.Equal(all, []uuid.UUID{f1, f2, f3, g}) {
		t.Errorf("files = %v", all)
	}
	page, _ := q.ListFileNodesAfter(ctx, db.ListFileNodesAfterParams{After: f1, MaxRows: 2})
	if !slices.Equal(page, []uuid.UUID{f2, f3}) {
		t.Errorf("page after f1 = %v", page)
	}
	if n, _ := q.CountFileNodes(ctx); n != 4 {
		t.Errorf("CountFileNodes = %d", n)
	}
	if got, _ := q.ExistingNodes(ctx, []uuid.UUID{f1, uuid.New()}); !slices.Equal(got, []uuid.UUID{f1}) {
		t.Errorf("ExistingNodes = %v", got)
	}
}
```

`server/internal/index/indextest/source_test.go`:

```go
package indextest_test

func TestFakeSourceDerivesLocationFromFolders(t *testing.T) {
	ctx := context.Background()
	s := indextest.NewFakeSource()
	space, root, a, f := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	s.Put(index.FileDoc{NodeID: root, SpaceID: space, Folder: true})
	s.Put(index.FileDoc{NodeID: a, SpaceID: space, Folder: true, ParentID: root, Name: "A"})
	s.Put(index.FileDoc{NodeID: f, SpaceID: space, ParentID: a, Name: "f.txt"})
	d, err := s.FileDoc(ctx, f)
	if err != nil || d.Path != "/A/f.txt" || !slices.Equal(d.Ancestors, []uuid.UUID{root, a}) {
		t.Fatalf("doc = %+v, %v", d, err)
	}
	folder := s.Get(a)
	folder.Name = "Renamed"
	folder.TrashedAt = ptr(time.Now())
	s.Put(folder)
	if d, _ = s.FileDoc(ctx, f); d.Path != "/Renamed/f.txt" || !d.Trashed {
		t.Errorf("after renaming and trashing A: %+v", d)
	}
	sub, _ := s.Subtree(ctx, root)
	if len(sub) != 1 || sub[0].NodeID != f || !slices.Equal(sub[0].RelIDs, []uuid.UUID{a}) ||
		!slices.Equal(sub[0].RelNames, []string{"Renamed", "f.txt"}) || !sub[0].Trashed {
		t.Errorf("subtree = %+v", sub)
	}
	s.Remove(f)
	if _, err := s.FileDoc(ctx, f); !errors.Is(err, index.ErrGone) {
		t.Errorf("removed node: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/index/...`
Expected: FAIL de compilação (`index.NewSource` e o pacote `indextest` não existem).

- [ ] **Step 3: Criar as consultas sobre `nodes`**

`server/internal/store/queries/index_nodes.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- Read-only queries on the nodes table of P02 (columns id, space_id, parent_id, kind, name, trashed_at).

-- name: ListFileNodesAfter :many
SELECT id FROM nodes WHERE kind = 'file' AND id > @after ORDER BY id LIMIT @max_rows;

-- name: CountFileNodes :one
SELECT count(*) FROM nodes WHERE kind = 'file';

-- name: ExistingNodes :many
SELECT id FROM nodes WHERE id = ANY(@ids::uuid[]);

-- True when the node or any of its ancestors is in the trash.
-- name: EffectiveTrashed :one
WITH RECURSIVE up AS (
    SELECT n.id, n.parent_id, n.trashed_at FROM nodes n WHERE n.id = @node_id
    UNION ALL
    SELECT p.id, p.parent_id, p.trashed_at FROM nodes p JOIN up ON p.id = up.parent_id
)
SELECT coalesce(bool_or(up.trashed_at IS NOT NULL), false)::boolean AS trashed FROM up;

-- Every file below a folder. rel_ids are the folders strictly below the folder down to the file's
-- parent; rel_names the names from just below the folder down to the file itself; trashed whether
-- the file or one of the rel_ids folders is in the trash.
-- name: ListSubtreeFiles :many
WITH RECURSIVE down AS (
    SELECT c.id, c.kind, ARRAY[]::uuid[] AS rel_ids, ARRAY[c.name]::text[] AS rel_names,
           (c.trashed_at IS NOT NULL) AS trashed
    FROM nodes c WHERE c.parent_id = @folder_id::uuid
    UNION ALL
    SELECT c.id, c.kind, d.rel_ids || d.id, d.rel_names || c.name, d.trashed OR c.trashed_at IS NOT NULL
    FROM nodes c JOIN down d ON c.parent_id = d.id
    WHERE d.kind = 'folder'
)
SELECT down.id, down.rel_ids::uuid[] AS rel_ids, down.rel_names::text[] AS rel_names, down.trashed::boolean AS trashed
FROM down
WHERE down.kind = 'file'
ORDER BY down.id;

-- media_kind and category of a version (P02 part A columns, filled by the probe and the analysis); '' while unknown.
-- name: VersionLabels :one
SELECT coalesce(v.media_kind, '')::text AS media_kind, coalesce(v.category, '')::text AS category
FROM file_versions v
WHERE v.id = @version_id;
```

Rode `make server-generate`.

- [ ] **Step 4: Implement `source.go`, `indextest/source.go` and `indextest/nodes.go`**

`NewSource(...).FileDoc`: `Files.Node`; um erro com `apperr.Error` de `Kind` `apperr.NotFound` vira `ErrGone` (com `%w`). Pasta: `Location` e `EffectiveTrashed`, e só os campos de pasta. Arquivo: `CurrentVersion` (`NotFound` também vira `ErrGone`), `VersionLabels` da versão (`pgx.ErrNoRows` deixa os dois vazios), `Location`, `EffectiveTrashed`, `Tags`, `FavoritedBy`, `Analyses.Get`, `Notes.ForNode`, `Artifacts.Get(version, "probe", &p)`, `Runs.Get(version)` e `Chunks.ForNode`, mantendo só os chunks com `VersionID` igual à versão atual ou com `NoteID` (spec §8.2: só a versão atual é indexada). `ParentID` nil vira `uuid.Nil`. Os demais métodos chamam as consultas geradas ou `Chunks.ByIDs`.

`NewNodeTable`: `pgtest.NewDatabase(t)`, `store.Migrate`, e numa conexão `pgx.Connect`: `CREATE SCHEMA p06_standin`, `CREATE TABLE p06_standin.nodes (id uuid PRIMARY KEY, space_id uuid NOT NULL, parent_id uuid, kind text NOT NULL, name text NOT NULL, trashed_at timestamptz)` e `CREATE TABLE p06_standin.file_versions (id uuid PRIMARY KEY, node_id uuid NOT NULL, media_kind text, category text)`. Depois um `pgxpool.New` com o mesmo DSN acrescido de `&search_path=p06_standin,public` (o pgx manda parâmetros desconhecidos da URL como parâmetros de sessão); `Queries()` é `db.New(pool)`. `Folder` e `File` inserem com `uuid.NewV7()` (ids crescentes na ordem de criação, o que o teste de ordem usa); `Trash` grava `trashed_at = now()`. O pool fecha em `t.Cleanup`.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -count=1 ./internal/index/...`
Expected: `ok` em `internal/index` e em `internal/index/indextest`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(index): read the indexed state of a node from Postgres"
```

---

### Task 8: Operações de pontos no Qdrant (`Writer`)

**Files:**
- Create: `server/internal/index/points.go`
- Test: `server/internal/index/points_test.go`

**Interfaces:**
- Consumes: `Writer`, `NewWriter`, `CreateCollections`, `VectorCard`, `VectorDense`, `VectorLex` (Task 5); `PayloadValues` (Task 6); `lexical.Vector` (Task 3); `testTarget` (teste da Task 5); `qdranttest.New` (Task 1).
- Produces:
  ```go
  package index

  // Point is one point to write. A nil Dense or an empty Lex leaves that vector out.
  type Point struct {
  	ID      uuid.UUID
  	Dense   []float32
  	Lex     lexical.Vector
  	Payload map[string]any
  }

  // Every write waits until Qdrant applied it (wait=true).

  // Upsert writes whole points: their vectors and payload replace what the points had.
  func (w *Writer) Upsert(ctx context.Context, collection, denseName string, points []Point) error
  // OverwritePayload replaces the payload of one point and keeps its vectors.
  func (w *Writer) OverwritePayload(ctx context.Context, collection string, id uuid.UUID, payload map[string]any) error
  // SetPayload merges fields into the payload of one point.
  func (w *Writer) SetPayload(ctx context.Context, collection string, id uuid.UUID, fields map[string]any) error
  // SetPayloadByNodes merges fields into every point of each node (filter node_id), 256 nodes per request.
  func (w *Writer) SetPayloadByNodes(ctx context.Context, collection string, fields map[uuid.UUID]map[string]any) error
  // SetLex replaces the sparse vector of one point; an empty vector removes it.
  func (w *Writer) SetLex(ctx context.Context, collection string, id uuid.UUID, lex lexical.Vector) error
  // SetDense sets the dense vector of points and keeps everything else.
  func (w *Writer) SetDense(ctx context.Context, collection, denseName string, vectors map[uuid.UUID][]float32) error
  // Delete removes points by id.
  func (w *Writer) Delete(ctx context.Context, collection string, ids []uuid.UUID) error
  // DeleteNode removes the points of a node and of every node below it (node_id or ancestors) and
  // returns the node ids those points belonged to.
  func (w *Writer) DeleteNode(ctx context.Context, collection string, nodeID uuid.UUID) ([]uuid.UUID, error)
  // Dense reads stored dense vectors; points without one are absent from the map.
  func (w *Writer) Dense(ctx context.Context, collection, denseName string, ids []uuid.UUID) (map[uuid.UUID][]float32, error)
  ```

- [ ] **Step 1: Write the failing test**

`server/internal/index/points_test.go`:

```go
package index_test

func newChunks(t *testing.T) (*qdrant.Client, *index.Writer, string) {
	t.Helper()
	c, prefix := qdranttest.New(t)
	w := index.NewWriter(c)
	tg := testTarget(prefix, 1, 4, "scalar")
	if err := w.CreateCollections(context.Background(), tg); err != nil {
		t.Fatal(err)
	}
	return c, w, tg.ChunksCollection
}

func pointPayload(node uuid.UUID, ancestors ...uuid.UUID) map[string]any {
	anc := []string{}
	for _, a := range ancestors {
		anc = append(anc, a.String())
	}
	return map[string]any{"node_id": node.String(), "space_id": uuid.Nil.String(), "ancestors": anc, "trashed": false}
}

func vectorsOf(t *testing.T, c *qdrant.Client, coll string, id uuid.UUID) (dense []float32, lex []uint32, payload map[string]*qdrant.Value) {
	t.Helper()
	got, err := c.Get(context.Background(), &qdrant.GetPoints{CollectionName: coll, Ids: []*qdrant.PointId{qdrant.NewID(id.String())},
		WithPayload: qdrant.NewWithPayload(true), WithVectors: qdrant.NewWithVectors(true)})
	if err != nil || len(got) != 1 {
		t.Fatalf("Get %s: %v (%d points)", id, err, len(got))
	}
	vm := got[0].GetVectors().GetVectors().GetVectors()
	return vm[index.VectorDense].GetDense().GetData(), vm[index.VectorLex].GetSparse().GetIndices(), got[0].GetPayload()
}

func TestUpsertSparseOnlyThenDense(t *testing.T) {
	ctx := context.Background()
	c, w, coll := newChunks(t)
	p, node := uuid.New(), uuid.New()
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{
		{ID: p, Lex: lexical.Document("reajuste do aluguel"), Payload: pointPayload(node)},
	}); err != nil {
		t.Fatal(err)
	}
	n, err := c.Count(ctx, &qdrant.CountPoints{CollectionName: coll, Exact: ptr(true),
		Filter: &qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewHasVector(index.VectorDense)}}})
	if err != nil || n != 0 {
		t.Fatalf("points with a dense vector = %d, %v; want 0", n, err)
	}
	if err := w.SetDense(ctx, coll, index.VectorDense, map[uuid.UUID][]float32{p: {1, 0, 0, 0}}); err != nil {
		t.Fatal(err)
	}
	dense, lex, payload := vectorsOf(t, c, coll, p)
	if len(dense) != 4 || len(lex) != 2 || payload["node_id"].GetStringValue() != node.String() {
		t.Errorf("after SetDense: dense %v, lex %v, payload %v", dense, lex, payload)
	}
}

func TestPointWithoutAnyVector(t *testing.T) {
	ctx := context.Background()
	c, w, coll := newChunks(t)
	p := uuid.New()
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{{ID: p, Lex: lexical.Document("o que é"), Payload: pointPayload(uuid.New())}}); err != nil {
		t.Fatalf("a point whose text has no term must still be stored: %v", err)
	}
	if err := w.SetLex(ctx, coll, p, lexical.Document("contrato")); err != nil {
		t.Fatal(err)
	}
	if _, lex, _ := vectorsOf(t, c, coll, p); len(lex) != 1 {
		t.Errorf("lex = %v", lex)
	}
	if err := w.SetLex(ctx, coll, p, lexical.Vector{}); err != nil {
		t.Fatal(err)
	}
	if _, lex, _ := vectorsOf(t, c, coll, p); len(lex) != 0 {
		t.Errorf("an empty lex vector must remove the stored one: %v", lex)
	}
}

func TestPayloadUpdatesKeepVectorsButUpsertReplacesThem(t *testing.T) {
	ctx := context.Background()
	c, w, coll := newChunks(t)
	p, node := uuid.New(), uuid.New()
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{
		{ID: p, Dense: []float32{0, 1, 0, 0}, Lex: lexical.Document("aluguel"), Payload: pointPayload(node)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.OverwritePayload(ctx, coll, p, map[string]any{"node_id": node.String(), "name": "novo.pdf"}); err != nil {
		t.Fatal(err)
	}
	if err := w.SetPayload(ctx, coll, p, map[string]any{"trashed": true}); err != nil {
		t.Fatal(err)
	}
	if err := w.SetLex(ctx, coll, p, lexical.Document("aluguel reajuste")); err != nil {
		t.Fatal(err)
	}
	dense, lex, payload := vectorsOf(t, c, coll, p)
	if len(dense) != 4 || len(lex) != 2 {
		t.Errorf("payload and lex updates must keep the dense vector: dense %v, lex %v", dense, lex)
	}
	if payload["name"].GetStringValue() != "novo.pdf" || !payload["trashed"].GetBoolValue() || payload["ancestors"] != nil {
		t.Errorf("payload = %v; want overwritten, then merged", payload)
	}
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{{ID: p, Lex: lexical.Document("aluguel"), Payload: pointPayload(node)}}); err != nil {
		t.Fatal(err)
	}
	if dense, _, _ := vectorsOf(t, c, coll, p); len(dense) != 0 {
		t.Errorf("Upsert replaces the vectors, so the index never upserts an existing point: dense %v", dense)
	}
}

func TestSetPayloadByNodes(t *testing.T) {
	ctx := context.Background()
	c, w, coll := newChunks(t)
	n1, n2 := uuid.New(), uuid.New()
	var pts []index.Point
	for _, n := range []uuid.UUID{n1, n1, n1, n2} {
		pts = append(pts, index.Point{ID: uuid.New(), Lex: lexical.Document("x"), Payload: pointPayload(n)})
	}
	if err := w.Upsert(ctx, coll, index.VectorDense, pts); err != nil {
		t.Fatal(err)
	}
	if err := w.SetPayloadByNodes(ctx, coll, map[uuid.UUID]map[string]any{
		n1: {"trashed": true}, n2: {"path": "/x"},
	}); err != nil {
		t.Fatal(err)
	}
	count := func(f *qdrant.Filter) uint64 {
		n, err := c.Count(ctx, &qdrant.CountPoints{CollectionName: coll, Exact: ptr(true), Filter: f})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(&qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatchBool("trashed", true)}}); n != 3 {
		t.Errorf("trashed points = %d, want 3", n)
	}
	if n := count(&qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatch("node_id", n2.String()), qdrant.NewMatchBool("trashed", false)}}); n != 1 {
		t.Errorf("n2 must keep trashed=false and gain path: %d", n)
	}
}

func TestDeleteNodeRemovesSubtree(t *testing.T) {
	ctx := context.Background()
	c, w, coll := newChunks(t)
	folder, sub := uuid.New(), uuid.New()
	child, grandchild, other := uuid.New(), uuid.New(), uuid.New()
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{
		{ID: uuid.New(), Lex: lexical.Document("a"), Payload: pointPayload(child, folder)},
		{ID: uuid.New(), Lex: lexical.Document("b"), Payload: pointPayload(grandchild, folder, sub)},
		{ID: uuid.New(), Lex: lexical.Document("c"), Payload: pointPayload(other)},
	}); err != nil {
		t.Fatal(err)
	}
	nodes, err := w.DeleteNode(ctx, coll, folder)
	slices.SortFunc(nodes, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	want := []uuid.UUID{child, grandchild}
	slices.SortFunc(want, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	if err != nil || !slices.Equal(nodes, want) {
		t.Errorf("DeleteNode = %v, %v; want %v", nodes, err, want)
	}
	if n, _ := c.Count(ctx, &qdrant.CountPoints{CollectionName: coll, Exact: ptr(true)}); n != 1 {
		t.Errorf("points left = %d, want only the other node's", n)
	}
}

func TestDenseReadsStoredVectors(t *testing.T) {
	ctx := context.Background()
	_, w, coll := newChunks(t)
	with, without := uuid.New(), uuid.New()
	if err := w.Upsert(ctx, coll, index.VectorDense, []index.Point{
		{ID: with, Dense: []float32{0, 0, 1, 0}, Lex: lexical.Document("a"), Payload: pointPayload(uuid.New())},
		{ID: without, Lex: lexical.Document("b"), Payload: pointPayload(uuid.New())},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := w.Dense(ctx, coll, index.VectorDense, []uuid.UUID{with, without, uuid.New()})
	if err != nil || len(got) != 1 || !slices.Equal(got[with], []float32{0, 0, 1, 0}) {
		t.Errorf("Dense = %v, %v", got, err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/index/ -run 'Upsert|WithoutAnyVector|PayloadUpdates|SetPayloadByNodes|DeleteNode|DenseReads'`
Expected: FAIL de compilação (`index.Point` não existe).

- [ ] **Step 3: Implement `points.go`**

Conforme as interfaces, sempre com `Wait: ptr(true)` e payloads convertidos por `PayloadValues`. `Upsert` manda lotes de 128 pontos; o mapa de vetores leva só o que existe. Um ponto sem vetor nenhum (texto sem termo, alvo sem modelo) vai com `qdrant.NewVectorsMap` vazio; se o Qdrant fixado recusar isso (item de "A verificar no início"), mande nesse caso o vetor esparso `{0: 0}`, que não pesa em nenhuma busca, e registre a escolha no commit. `SetLex` vazio é `DeleteVectors` com `Vectors: &qdrant.VectorsSelector{Names: []string{VectorLex}}`; não vazio, `UpdateVectors`. `SetDense` é um `UpdateVectors` com um `qdrant.PointVectors` por ponto (o `Vectors` traz só o vetor denso, os outros ficam). `SetPayloadByNodes` é `UpdateBatch` com uma `qdrant.NewPointsUpdateSetPayload` por nó, selecionada por `qdrant.NewPointsSelectorFilter(&qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatch("node_id", id)}})`. `DeleteNode` usa o filtro `Should: [node_id = X, ancestors = X]`: primeiro `ScrollAndOffset` com `WithPayload: qdrant.NewWithPayloadInclude("node_id")`, páginas de 1000, para juntar os nós; depois `Delete` com `qdrant.NewPointsSelectorFilter` do mesmo filtro. `Dense` é um `Get` com `WithVectors: qdrant.NewWithVectorsInclude(denseName)`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/index/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(index): write, update and delete points in Qdrant"
```

---

### Task 9: Reconciliação de um arquivo

**Files:**
- Create: `server/internal/index/reconcile.go`, `server/internal/index/lock.go`
- Create: `server/internal/index/indextest/env.go`
- Test: `server/internal/index/reconcile_test.go`

**Interfaces:**
- Consumes: `(*store.Store).InTx` (P02, contrato §3.3); `Catalog`, `Target`, `Model`, as consultas de `index.sql` (Task 4); `CollectionNames`, `Fingerprint`, `Writer.CreateCollections` (Task 5); `CardText`, `ChunkText`, `ContentHash`, `EstimateTokens`, `CardPointID`, `FilePayload`, `ChunkFields`, `ChunkPayload`, `CardChunkPayload` (Task 6); `Source`, `ErrGone`, `FakeSource` (Task 7); `Point` e as operações do `Writer` (Task 8); `lexical.Document` (Task 3).
- Produces:
  ```go
  package index

  // Priorities of dense work (index_points.priority): the backfill serves higher first.
  const (
  	PriorityNormal int16 = 50 // the node itself changed
  	PriorityLow    int16 = 10 // folder moves, fills, reindexing
  )

  // WithTargetLock runs fn in a transaction holding the target's advisory lock (key: FNV-64a of
  // "sfm:index:" + id), so the syncer, the fill, the backfill and the verifier never write the
  // same target at once. Embedding happens outside the lock.
  func WithTargetLock(ctx context.Context, st *store.Store, targetID uuid.UUID, fn func(tx pgx.Tx, q *db.Queries) error) error

  type SyncerDeps struct {
  	Store   *store.Store
  	Writer  *Writer
  	Source  Source
  	Catalog *Catalog
  	Logger  *slog.Logger
  }

  type Syncer struct{ /* ... */ }

  func NewSyncer(d SyncerDeps) *Syncer

  // Reconcile makes target t hold the current Postgres state of one file: file point, card and
  // chunks, with payload and lex vectors at once. Dense vectors are copied from the target
  // t.CopyFromID when the embedded text is identical, otherwise left for the backfill (denseWork).
  // A node that is gone loses its points, and so do the nodes below it. A folder is a no-op.
  // q belongs to a transaction that holds the target lock.
  func (s *Syncer) Reconcile(ctx context.Context, q *db.Queries, t Target, nodeID uuid.UUID, seq int64, priority int16) (denseWork bool, err error)
  ```
  ```go
  package indextest

  // Env is a migrated database, a Qdrant prefix of its own, a FakeSource with a space root, and the
  // index parts built on them.
  type Env struct {
  	Store   *store.Store
  	Qdrant  *qdrant.Client
  	Prefix  string
  	Writer  *index.Writer
  	Catalog *index.Catalog
  	Syncer  *index.Syncer
  	Source  *FakeSource
  	Space   uuid.UUID
  	Root    uuid.UUID // the space root, a folder stored in Source
  }

  type TargetSpec struct {
  	State    index.State
  	Model    index.Model // zero value: a sparse-only target
  	CopyFrom uuid.UUID
  	Cursor   int64
  }

  func NewEnv(t testing.TB) *Env
  // AddTarget inserts the row and creates the collections of a new target.
  func (e *Env) AddTarget(t testing.TB, s TargetSpec) index.Target
  // AddFolder and AddFile store nodes under parent (uuid.Nil: the space root). AddFile gives the
  // file one content chunk per text, of the current version.
  func (e *Env) AddFolder(t testing.TB, parent uuid.UUID, name string) uuid.UUID
  func (e *Env) AddFile(t testing.TB, parent uuid.UUID, name string, texts ...string) index.FileDoc
  // Reconcile runs Syncer.Reconcile under the target lock.
  func (e *Env) Reconcile(t testing.TB, tg index.Target, nodeID uuid.UUID, seq int64) (denseWork bool)
  // Points returns the payloads of a collection's points whose node_id is nodeID, by point id.
  func (e *Env) Points(t testing.TB, collection string, nodeID uuid.UUID) map[uuid.UUID]map[string]*qdrant.Value
  // HasDense reports whether a point has the named dense vector.
  func (e *Env) HasDense(t testing.TB, collection, denseName string, id uuid.UUID) bool
  // Rows returns the index_points rows of a node, by point id.
  func (e *Env) Rows(t testing.TB, target, nodeID uuid.UUID) map[uuid.UUID]db.ListIndexPointsForNodeRow
  // MarkAllDense gives every point of a node a dense vector (all ones) and marks it done, as the
  // backfill would.
  func (e *Env) MarkAllDense(t testing.TB, tg index.Target, nodeID uuid.UUID)
  ```

- [ ] **Step 1: Write the failing test**

`server/internal/index/reconcile_test.go`:

```go
package index_test

var testModel = index.Model{ID: uuid.MustParse("018f3b5e-7c1a-7000-8000-00000000e001"), Family: "fake-embed", Dimension: 4, FormatVersion: "1"}

func TestReconcileNewFile(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "contrato-aluguel.pdf", "reajuste anual do aluguel", "multa por atraso")
	if work := e.Reconcile(t, tg, d.NodeID, 5); !work {
		t.Error("a new file leaves dense work")
	}
	chunks := e.Points(t, tg.ChunksCollection, d.NodeID)
	if len(chunks) != 3 {
		t.Fatalf("chunk points = %d, want card + 2", len(chunks))
	}
	card := chunks[index.CardPointID(d.NodeID)]
	if card["kind"].GetStringValue() != "card" || card["seq"].GetIntegerValue() != 5 || card["trashed"].GetBoolValue() {
		t.Errorf("card payload = %v", card)
	}
	file := e.Points(t, tg.FilesCollection, d.NodeID)[d.NodeID]
	if file["name"].GetStringValue() != "contrato-aluguel.pdf" || file["card_text"].GetStringValue() != index.CardText(d) {
		t.Errorf("file payload = %v", file)
	}
	for id := range chunks {
		if e.HasDense(t, tg.ChunksCollection, index.VectorDense, id) {
			t.Errorf("point %s got a dense vector from the syncer", id)
		}
	}
	rows := e.Rows(t, tg.ID, d.NodeID)
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	for id, r := range rows {
		if r.DenseHash != "" || r.AppliedSeq != 5 || r.ContentHash == "" {
			t.Errorf("row %s = %+v", id, r)
		}
	}
}

func TestReconcileRenameKeepsDenseVectors(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "contrato-aluguel.pdf", "reajuste anual do aluguel")
	e.Reconcile(t, tg, d.NodeID, 5)
	e.MarkAllDense(t, tg, d.NodeID)
	before := e.Rows(t, tg.ID, d.NodeID)

	d = e.Source.Get(d.NodeID)
	d.Name = "contrato-2023.pdf"
	e.Source.Put(d)
	if work := e.Reconcile(t, tg, d.NodeID, 6); !work {
		t.Error("a renamed card needs a new dense vector")
	}
	cardID := index.CardPointID(d.NodeID)
	for id, p := range e.Points(t, tg.ChunksCollection, d.NodeID) {
		if p["name"].GetStringValue() != "contrato-2023.pdf" || p["seq"].GetIntegerValue() != 6 {
			t.Errorf("point %s payload = %v", id, p)
		}
	}
	if !e.HasDense(t, tg.ChunksCollection, index.VectorDense, cardID) || !e.HasDense(t, tg.FilesCollection, index.VectorCard, d.NodeID) {
		t.Error("the old card vector must stay until the backfill replaces it")
	}
	after := e.Rows(t, tg.ID, d.NodeID)
	if c := after[cardID]; c.ContentHash == before[cardID].ContentHash || c.DenseHash != before[cardID].DenseHash {
		t.Errorf("card row = %+v; want a new content hash and the old dense hash", c)
	}
	for id, r := range after {
		if id != cardID && (r.DenseHash != r.ContentHash || r.AppliedSeq != 6) {
			t.Errorf("content row %s = %+v; a rename must not touch its vector", id, r)
		}
	}
}

func TestReconcileDropsRemovedChunks(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "notas.txt", "primeiro trecho", "segundo trecho")
	e.Reconcile(t, tg, d.NodeID, 1)
	d = e.Source.Get(d.NodeID)
	d.Chunks = d.Chunks[:1]
	e.Source.Put(d)
	e.Reconcile(t, tg, d.NodeID, 2)
	if n, r := len(e.Points(t, tg.ChunksCollection, d.NodeID)), len(e.Rows(t, tg.ID, d.NodeID)); n != 2 || r != 2 {
		t.Errorf("points = %d, rows = %d; want card + 1", n, r)
	}
}

func TestReconcileTrashedFile(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "velho.txt", "texto")
	d.TrashedAt = ptr(time.Now())
	e.Source.Put(d)
	e.Reconcile(t, tg, d.NodeID, 3)
	for id, p := range e.Points(t, tg.ChunksCollection, d.NodeID) {
		if !p["trashed"].GetBoolValue() {
			t.Errorf("point %s is not marked trashed", id)
		}
	}
	if f := e.Points(t, tg.FilesCollection, d.NodeID)[d.NodeID]; f["trashed_at"] == nil {
		t.Errorf("file payload without trashed_at: %v", f)
	}
}

func TestReconcileGoneDeletesPointsAndRows(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	folder := e.AddFolder(t, uuid.Nil, "Antigos")
	inside := e.AddFile(t, folder, "a.txt", "um")
	alone := e.AddFile(t, uuid.Nil, "b.txt", "dois")
	for _, n := range []uuid.UUID{inside.NodeID, alone.NodeID} {
		e.Reconcile(t, tg, n, 1)
	}
	e.Source.Remove(alone.NodeID)
	e.Reconcile(t, tg, alone.NodeID, 2)
	e.Source.Remove(inside.NodeID)
	e.Source.Remove(folder)
	e.Reconcile(t, tg, folder, 3) // a purged folder takes the points of what was below it
	for _, n := range []uuid.UUID{inside.NodeID, alone.NodeID} {
		if p, r := e.Points(t, tg.ChunksCollection, n), e.Rows(t, tg.ID, n); len(p) != 0 || len(r) != 0 {
			t.Errorf("node %s: %d points and %d rows left", n, len(p), len(r))
		}
		if p := e.Points(t, tg.FilesCollection, n); len(p) != 0 {
			t.Errorf("node %s: file point left", n)
		}
	}
}

func TestReconcileCopiesDenseFromSameModel(t *testing.T) {
	e := indextest.NewEnv(t)
	active := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "contrato.pdf", "reajuste")
	e.Reconcile(t, active, d.NodeID, 1)
	e.MarkAllDense(t, active, d.NodeID)
	building := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding, Model: testModel, CopyFrom: active.ID})
	if work := e.Reconcile(t, building, d.NodeID, 1); work {
		t.Error("vectors of identical texts are copied, not recomputed")
	}
	for id, r := range e.Rows(t, building.ID, d.NodeID) {
		if r.DenseHash != r.ContentHash || !e.HasDense(t, building.ChunksCollection, index.VectorDense, id) {
			t.Errorf("point %s was not copied: %+v", id, r)
		}
	}
	if !e.HasDense(t, building.FilesCollection, index.VectorCard, d.NodeID) {
		t.Error("the file point did not get the card vector")
	}
}

func TestReconcileSanitizesInvalidUTF8(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "bad\xffname.txt", "texto\xfe quebrado")
	e.Reconcile(t, tg, d.NodeID, 1)
	if f := e.Points(t, tg.FilesCollection, d.NodeID)[d.NodeID]; f["name"].GetStringValue() != "bad�name.txt" {
		t.Errorf("name = %q", f["name"].GetStringValue())
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/index/ -run Reconcile`
Expected: FAIL de compilação (`indextest.NewEnv` e `index.NewSyncer` não existem).

- [ ] **Step 3: Implement `lock.go`, `reconcile.go` and `indextest/env.go`**

`Reconcile` é o algoritmo central do índice; a ordem abaixo é a que os testes exigem:

```
doc, err := Source.FileDoc(node)
if errors.Is(err, ErrGone):
    for coll in (files, chunks): gone += Writer.DeleteNode(coll, node)     // node and everything below it
    DeleteIndexPointsForNode for node and for every id in gone; return (false, nil)
if err != nil: return err
if doc.Folder: return (false, nil)

card := CardText(doc)
desired := card point (CardPointID(node), "card", card) + one per doc.Chunks (c.ID, string(c.Kind), ChunkText(c))
rows := ListIndexPointsForNode(t, node)
src := the target t.CopyFromID, when it is listed by Catalog and is not retiring
copied := for new points whose text has the same ContentHash as src's row and src's row is dense:
          Writer.Dense(src.ChunksCollection, VectorDense, ids)

new points      -> Upsert into chunks (lex = lexical.Document(text), Dense = copied[id], payload =
                   CardChunkPayload or ChunkPayload); the card also as the file point in files
                   (id = node, Dense = copied[card id], payload = FilePayload)
changed text    -> SetLex and SetPayload of the point's own fields ("text" for the card); for the
                   card also SetLex of the file point; UpdateIndexPointContent(priority)
every file      -> OverwritePayload of the file point with FilePayload (when it was not new);
                   SetPayloadByNodes(chunks, {node: ChunkFields(doc, seq)})
not desired     -> Writer.Delete(chunks, ids) and DeleteIndexPoints
rows            -> InsertIndexPoints for the new ones (dense_hash = content_hash when copied, else ""),
                   SetIndexPointsSeq(node, seq), ClearCardStale(node)
denseWork = t.HasModel() && (a new point was not copied || a text changed)
```

Num alvo sem modelo nada é copiado e `denseWork` é sempre falso. `FilePayload` recebe `t.Model`.

`indextest.NewEnv`: `pgtest.NewDatabase`, `store.Migrate`, `store.Open`, `qdranttest.New`, `index.NewWriter`, `index.NewCatalog(st.Queries(), prefix, nil)`, `index.NewSyncer`, uma `FakeSource` com a raiz do espaço (`Folder: true`, `Path` vazio). `AddTarget` usa `NextIndexTargetGeneration`, `Fingerprint`, `CollectionNames(e.Prefix, ...)`, `InsertIndexTarget` (com `CursorSeq` e `CopyFromID` do `TargetSpec`) e `Writer.CreateCollections`, e devolve o alvo lido de `Catalog.List`. `AddFile` grava um `FileDoc` com `SpaceID: e.Space`, `Version{ID: uuid.NewV7, VersionNo: 1, MIME: "text/plain"}`, `MediaKind: "document"`, `Probe{MediaKind: "document", Extension: <do nome>}` e chunks `content` com `VersionID` dessa versão, e devolve o documento como `Source.FileDoc` o vê (com `Path` e `Ancestors` derivados). `MarkAllDense` usa `Writer.SetDense` (nas duas coleções para o cartão) e `MarkDenseDone` com os hashes das linhas.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/index/...`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(index): reconcile one file into an index target"
```

---

### Task 10: Sincronizador: log em ordem, um cursor por alvo e pastas

**Files:**
- Create: `server/internal/index/sync.go`, `server/internal/index/indextest/changes.go`
- Modify: `server/internal/index/reconcile.go` (campos novos de `SyncerDeps`), `server/internal/index/indextest/env.go` (campo `Changes`)
- Test: `server/internal/index/sync_test.go`

**Interfaces:**
- Consumes: `changes.Entry`, `changes.Op` e as constantes de operação, `changes.ReadAfter`, `changes.Head` (P02); `Syncer`, `Reconcile`, `WithTargetLock`, `PriorityNormal`, `PriorityLow` (Task 9); `Source.Subtree`, `SubtreeFile` (Task 7); `Writer.SetPayloadByNodes` (Task 8); `MarkCardsStale`, `SetIndexPointsSeq`, `AdvanceIndexTargetCursor`, `Catalog.List` (Task 4); `indextest.Env` (Task 9).
- Produces:
  ```go
  package index

  // ChangeLog is how the index reads the change log.
  type ChangeLog interface {
  	ReadAfter(ctx context.Context, q db.DBTX, afterSeq int64, limit int) ([]changes.Entry, error)
  	Head(ctx context.Context, q db.DBTX) (int64, error)
  }

  // Changes is the ChangeLog of the changes package.
  type Changes struct{}

  func (Changes) ReadAfter(ctx context.Context, q db.DBTX, afterSeq int64, limit int) ([]changes.Entry, error)
  func (Changes) Head(ctx context.Context, q db.DBTX) (int64, error)

  // SyncerDeps gains:
  //	Changes     ChangeLog
  //	OnDenseWork func(targetID uuid.UUID) // after a commit that left dense work or stale cards

  // SyncOnce applies, to each target that is not retiring, the changes after its cursor, at most
  // limit per target, and advances the cursor in the same transaction as the writes. A folder that
  // was renamed or moved (NodeUpdated, NodeMoved) updates ancestors, path and trashed of every file
  // below it at once and marks their cards stale. Trash, restore, purge and copy need no expansion:
  // P02 part A appends one entry per affected node (changes.AppendMany). A node whose error will not go away by retrying (a
  // document Qdrant rejects, a node whose data cannot be read) is logged and skipped; any other
  // error stops that target's batch and leaves its cursor where it was. A failing target does not
  // stop the others: the errors of all targets are returned joined (errors.Join).
  func (s *Syncer) SyncOnce(ctx context.Context, limit int) (applied int, err error)
  ```
  ```go
  package indextest

  // FakeChanges is an in-memory index.ChangeLog; seqs start at 1.
  type FakeChanges struct{ /* ... */ }

  func NewFakeChanges() *FakeChanges
  func (c *FakeChanges) Append(space, node uuid.UUID, op changes.Op) int64
  func (c *FakeChanges) ReadAfter(ctx context.Context, q db.DBTX, afterSeq int64, limit int) ([]changes.Entry, error)
  func (c *FakeChanges) Head(ctx context.Context, q db.DBTX) (int64, error)

  // Env gains Changes *FakeChanges, wired into Env.Syncer.
  ```

- [ ] **Step 1: Write the failing test**

`server/internal/index/sync_test.go`:

```go
package index_test

func cursorOf(t *testing.T, e *indextest.Env, id uuid.UUID) int64 {
	t.Helper()
	ts, err := e.Catalog.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, tg := range ts {
		if tg.ID == id {
			return tg.CursorSeq
		}
	}
	t.Fatalf("target %s not found", id)
	return 0
}

func TestSyncOnceAppliesInOrderAndAdvancesCursor(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	a := e.AddFile(t, uuid.Nil, "a.txt", "primeiro")
	b := e.AddFile(t, uuid.Nil, "b.txt", "segundo")
	e.Changes.Append(e.Space, a.NodeID, changes.NodeCreated)
	e.Changes.Append(e.Space, b.NodeID, changes.NodeCreated)
	d := e.Source.Get(a.NodeID)
	d.Name = "a-renomeado.txt"
	e.Source.Put(d)
	last := e.Changes.Append(e.Space, a.NodeID, changes.NodeUpdated)

	applied, err := e.Syncer.SyncOnce(ctx, 500)
	if err != nil || applied != 3 {
		t.Fatalf("SyncOnce = %d, %v", applied, err)
	}
	if c := cursorOf(t, e, tg.ID); c != last {
		t.Errorf("cursor = %d, want %d", c, last)
	}
	if f := e.Points(t, tg.FilesCollection, a.NodeID)[a.NodeID]; f["name"].GetStringValue() != "a-renomeado.txt" || f["seq"].GetIntegerValue() != last {
		t.Errorf("a = %v", f)
	}
	if len(e.Points(t, tg.ChunksCollection, b.NodeID)) != 2 {
		t.Error("b was not indexed")
	}
	if applied, err := e.Syncer.SyncOnce(ctx, 500); err != nil || applied != 0 {
		t.Errorf("second SyncOnce = %d, %v; want nothing left", applied, err)
	}
}

func TestSyncOnceFeedsEveryLiveTargetFromItsOwnCursor(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	a := e.AddFile(t, uuid.Nil, "a.txt", "um")
	first := e.Changes.Append(e.Space, a.NodeID, changes.NodeCreated)
	active := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	building := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding, Model: testModel, Cursor: first})
	retiring := e.AddTarget(t, indextest.TargetSpec{State: index.StateRetiring, Model: testModel})
	b := e.AddFile(t, uuid.Nil, "b.txt", "dois")
	second := e.Changes.Append(e.Space, b.NodeID, changes.NodeCreated)

	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if len(e.Points(t, active.ChunksCollection, a.NodeID)) == 0 || len(e.Points(t, active.ChunksCollection, b.NodeID)) == 0 {
		t.Error("the active target must get both changes")
	}
	if len(e.Points(t, building.ChunksCollection, a.NodeID)) != 0 || len(e.Points(t, building.ChunksCollection, b.NodeID)) == 0 {
		t.Error("the building target starts after its own cursor")
	}
	if cursorOf(t, e, active.ID) != second || cursorOf(t, e, building.ID) != second {
		t.Error("both live cursors must reach the head")
	}
	if cursorOf(t, e, retiring.ID) != 0 || len(e.Points(t, retiring.ChunksCollection, b.NodeID)) != 0 {
		t.Error("a retiring target is never written")
	}
}

func TestFolderMoveUpdatesDescendantsAtOnce(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	docs := e.AddFolder(t, uuid.Nil, "Documentos")
	archive := e.AddFolder(t, uuid.Nil, "Arquivo")
	year := e.AddFolder(t, docs, "2023")
	f1 := e.AddFile(t, docs, "f1.txt", "um")
	f2 := e.AddFile(t, year, "f2.txt", "dois")
	for _, n := range []uuid.UUID{f1.NodeID, f2.NodeID} {
		e.Changes.Append(e.Space, n, changes.NodeCreated)
	}
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}

	moved := e.Source.Get(docs)
	moved.ParentID = archive
	e.Source.Put(moved)
	e.Changes.Append(e.Space, docs, changes.NodeMoved)
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	want := map[uuid.UUID]struct {
		path      string
		ancestors []string
	}{
		f1.NodeID: {"/Arquivo/Documentos/f1.txt", []string{e.Root.String(), archive.String(), docs.String()}},
		f2.NodeID: {"/Arquivo/Documentos/2023/f2.txt", []string{e.Root.String(), archive.String(), docs.String(), year.String()}},
	}
	for node, w := range want {
		for _, coll := range []string{tg.FilesCollection, tg.ChunksCollection} {
			for id, p := range e.Points(t, coll, node) {
				var anc []string
				for _, v := range p["ancestors"].GetListValue().GetValues() {
					anc = append(anc, v.GetStringValue())
				}
				if p["path"].GetStringValue() != w.path || !slices.Equal(anc, w.ancestors) || p["trashed"].GetBoolValue() {
					t.Errorf("%s point %s: path %q, ancestors %v, trashed %v", coll, id, p["path"].GetStringValue(), anc, p["trashed"].GetBoolValue())
				}
			}
		}
	}
	stale, _ := e.Store.Queries().ListStaleCards(ctx, db.ListStaleCardsParams{TargetID: tg.ID, MaxRows: 10})
	if len(stale) != 2 {
		t.Errorf("stale cards = %v; both cards must be rebuilt later, at low priority", stale)
	}
}

func TestTrashArrivesNodeByNode(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	docs := e.AddFolder(t, uuid.Nil, "Documentos")
	f1 := e.AddFile(t, docs, "f1.txt", "um")
	f2 := e.AddFile(t, docs, "f2.txt", "dois")
	for _, n := range []uuid.UUID{f1.NodeID, f2.NodeID} {
		e.Changes.Append(e.Space, n, changes.NodeCreated)
	}
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	folder := e.Source.Get(docs)
	folder.TrashedAt = ptr(time.Now())
	e.Source.Put(folder)
	for _, n := range []uuid.UUID{docs, f1.NodeID, f2.NodeID} { // what changes.AppendMany writes for a trashed folder
		e.Changes.Append(e.Space, n, changes.NodeTrashed)
	}
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	for _, n := range []uuid.UUID{f1.NodeID, f2.NodeID} {
		for id, p := range e.Points(t, tg.ChunksCollection, n) {
			if !p["trashed"].GetBoolValue() {
				t.Errorf("point %s of %s is not trashed", id, n)
			}
		}
	}
	if stale, _ := e.Store.Queries().ListStaleCards(ctx, db.ListStaleCardsParams{TargetID: tg.ID, MaxRows: 10}); len(stale) != 0 {
		t.Errorf("trash changes no card: %v", stale)
	}
}

func TestSyncKeepsCursorWhenQdrantIsDown(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	a := e.AddFile(t, uuid.Nil, "a.txt", "um")
	seq := e.Changes.Append(e.Space, a.NodeID, changes.NodeCreated)

	dead, err := qdrant.NewClient(&qdrant.Config{Host: "127.0.0.1", Port: 1, SkipCompatibilityCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	defer dead.Close()
	down := index.NewSyncer(index.SyncerDeps{Store: e.Store, Writer: index.NewWriter(dead), Source: e.Source,
		Changes: e.Changes, Catalog: e.Catalog, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if _, err := down.SyncOnce(ctx, 500); err == nil {
		t.Fatal("SyncOnce with Qdrant down must fail")
	}
	if c := cursorOf(t, e, tg.ID); c != 0 {
		t.Fatalf("cursor moved to %d while Qdrant was down", c)
	}
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil || cursorOf(t, e, tg.ID) != seq {
		t.Errorf("after Qdrant is back: %v, cursor %d", err, cursorOf(t, e, tg.ID))
	}
}

func TestSyncOneBrokenTargetDoesNotHoldBackTheOthers(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	lost := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	building := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding, Model: testModel})
	if err := e.Writer.DropCollections(ctx, lost); err != nil { // as after restoring a backup into an empty Qdrant
		t.Fatal(err)
	}
	a := e.AddFile(t, uuid.Nil, "a.txt", "um")
	seq := e.Changes.Append(e.Space, a.NodeID, changes.NodeCreated)
	if _, err := e.Syncer.SyncOnce(ctx, 500); err == nil {
		t.Error("the target without collections must report its error")
	}
	if l, b := cursorOf(t, e, lost.ID), cursorOf(t, e, building.ID); l != 0 || b != seq {
		t.Errorf("cursors: lost %d, building %d; want 0 and %d", l, b, seq)
	}
}

func TestSyncSkipsANodeThatAlwaysFails(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	bad := e.AddFile(t, uuid.Nil, "bad.txt", "x")
	good := e.AddFile(t, uuid.Nil, "good.txt", "y")
	e.Source.FailFor(bad.NodeID, errors.New("analysis document cannot be decoded"))
	e.Changes.Append(e.Space, bad.NodeID, changes.NodeCreated)
	last := e.Changes.Append(e.Space, good.NodeID, changes.NodeCreated)

	var logs bytes.Buffer
	s := index.NewSyncer(index.SyncerDeps{Store: e.Store, Writer: e.Writer, Source: e.Source, Changes: e.Changes,
		Catalog: e.Catalog, Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	if _, err := s.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if cursorOf(t, e, tg.ID) != last || len(e.Points(t, tg.ChunksCollection, good.NodeID)) == 0 {
		t.Error("one broken node must not hold back the others")
	}
	if !strings.Contains(logs.String(), bad.NodeID.String()) {
		t.Errorf("the skipped node must be logged: %s", logs.String())
	}
}

func TestSyncReportsDenseWork(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	sparse := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding})
	a := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Changes.Append(e.Space, a.NodeID, changes.NodeCreated)
	var got []uuid.UUID
	s := index.NewSyncer(index.SyncerDeps{Store: e.Store, Writer: e.Writer, Source: e.Source, Changes: e.Changes,
		Catalog: e.Catalog, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnDenseWork: func(id uuid.UUID) { got = append(got, id) }})
	if _, err := s.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []uuid.UUID{tg.ID}) || slices.Contains(got, sparse.ID) {
		t.Errorf("OnDenseWork = %v; want only the target with a model", got)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/index/ -run 'Sync|Folder'`
Expected: FAIL de compilação (`SyncOnce`, `FakeChanges` e `SyncerDeps.Changes` não existem).

- [ ] **Step 3: Implement `sync.go` and `indextest/changes.go`**

Para cada alvo de `Catalog.List` com estado diferente de `retiring`, numa única `WithTargetLock`: `Changes.ReadAfter(ctx, tx, t.CursorSeq, limit)`; agrupe as entradas por nó (o `seq` de cada nó é o maior visto; a ordem de processamento é a da primeira aparição). Para cada nó: se alguma operação for `NodeUpdated` ou `NodeMoved` e `Source.FileDoc` disser que é pasta, expanda; senão `Reconcile(..., PriorityNormal)`. Lixeira, restauração, expurgo e cópia chegam com uma entrada por nó afetado (`changes.AppendMany`, P02 parte A), e cada nó se reconcilia sozinho; `Reconcile` de uma pasta não faz nada. A expansão de uma pasta `F`:

```
for f in Source.Subtree(F):
    fields[f.NodeID] = {"ancestors": F.Ancestors + F.NodeID + f.RelIDs (as strings),
                        "path": F.Path + "/" + strings.Join(f.RelNames, "/"),
                        "trashed": F.Trashed || f.Trashed, "seq": seq}
Writer.SetPayloadByNodes(files, fields); Writer.SetPayloadByNodes(chunks, fields)
MarkCardsStale(t, ids); SetIndexPointsSeq(t, ids, seq)      // cards are rebuilt by the backfill (Task 11)
```

No fim do alvo, `AdvanceIndexTargetCursor` com o último `seq` lido e commit; depois do commit, `OnDenseWork(t.ID)` se algum `Reconcile` devolveu `denseWork` ou alguma pasta marcou cartões. Erro de um nó: se `skippable(err)`, registre em `Error` com `node_id` e siga; senão o lote desse alvo para (a transação é desfeita e o cursor fica) e o laço passa ao próximo alvo; no fim, `SyncOnce` devolve os erros juntos com `errors.Join`. `skippable` é falso para erros de contexto, para `*pgconn.PgError`, `*pgconn.ConnectError` e `pgconn.Timeout`, e para erros gRPC com código diferente de `InvalidArgument`, `FailedPrecondition` e `OutOfRange`; é verdadeiro para qualquer outro erro (o documento do nó não pôde ser lido ou montado). `Changes` chama as funções do pacote `changes`. `Env` cria `FakeChanges` e a passa ao `Syncer`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/index/...`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(index): sync every live index target from the change log"
```

---

### Task 11: Vetores densos pendentes e cartões velhos

**Files:**
- Create: `server/internal/index/backfill.go`
- Test: `server/internal/index/backfill_test.go`

**Interfaces:**
- Consumes: `ai.EmbedModel`, `ai.EmbedDocument`, `ai.Limits`, `ai.RoleEmbed`, `ai.RoleStatus`, `ai.ParkReason`, `ai.ErrUnavailable` (P04); `fakeai.NewService`, `(*fakeai.Server).Down` (P04); `pipeline.EstimateTokens`, `pipeline.EmbedMarginTokens` (32) e `pipeline.MinChunkTokens` (16) do fatiador do P05 (Task 14: um token a cada três bytes de UTF-8, e o texto de um chunk cabe em `EmbedMaxInputTokens - EmbedMarginTokens`); `Syncer.Reconcile`, `WithTargetLock`, `PriorityLow` (Task 9); `ListDenseWork`, `MarkDenseDone`, `ListStaleCards`, `RefreshIndexTargetStats`, `Catalog.List` (Task 4); `Writer.SetDense` (Task 8); `Reduce` (Task 5); `CardText`, `ChunkText`, `ContentHash` (Task 6); `Source.FileDoc`, `Source.ChunksByIDs` (Task 7); `indextest.Env` (Tasks 9 e 10).
- Produces:
  ```go
  package index

  // EmbedFallbackTokens is the input budget when the embedding model's limit is unknown.
  const EmbedFallbackTokens = 8000

  // EmbedInput is the part of text that is sent to an embedding model whose input limit is
  // maxTokens (0 when unknown). It uses the budget of P05's chunker: at most
  // 3*max(pipeline.MinChunkTokens, maxTokens-pipeline.EmbedMarginTokens) bytes, or
  // 3*EmbedFallbackTokens bytes when maxTokens is 0, cut back to a rune boundary. A chunk made for
  // the bound model comes out whole; one made for a model that accepted more tokens is cut instead
  // of failing the batch (P05, "Pendências de interface" 6).
  func EmbedInput(text string, maxTokens int) string

  // AI is what the index needs from the AI layer. *ai.Service satisfies it.
  type AI interface {
  	EmbedModel(ctx context.Context) (ai.EmbedModel, bool)
  	Embed(ctx context.Context, model uuid.UUID, kind ai.EmbedKind, texts []string, background bool) ([][]float32, error)
  	Limits(role ai.Role) (ai.Limits, bool)
  	Subscribe(fn func(ai.RoleStatus))
  }

  // ModelOf converts the AI layer's description of a model.
  func ModelOf(m ai.EmbedModel) Model

  // DenseDeferred reports whether the active target t must not get dense vectors now: a target is
  // being built with another model (it does not copy from t), so new content waits for it instead of
  // being paid for twice (spec §12.4).
  func DenseDeferred(t Target, all []Target) bool

  type BackfillDeps struct {
  	Store   *store.Store
  	Writer  *Writer
  	Source  Source
  	Syncer  *Syncer
  	Catalog *Catalog
  	AI      AI
  	Logger  *slog.Logger
  }

  type Backfill struct{ /* ... */ }

  func NewBackfill(d BackfillDeps) *Backfill

  // RunOnce works on one target until no work is left or budget has passed (always at least one
  // batch): it rebuilds stale cards with Reconcile at PriorityLow, then embeds the points whose dense
  // vector is missing or outdated, highest priority first, 32 texts per call to AI.Embed (background
  // work). A vector is written only if its text is still the one that was embedded. Retiring,
  // sparse-only, blocked (DenseBlocked) and deferred targets get no embedding. It refreshes the
  // target's coverage before returning. err is the embedding error when the model failed.
  func (b *Backfill) RunOnce(ctx context.Context, targetID uuid.UUID, budget time.Duration) (more bool, err error)
  ```

- [ ] **Step 1: Write the failing test**

`server/internal/index/backfill_test.go`:

```go
package index_test

// countingAI counts the texts sent to Embed and can run a hook before answering.
type countingAI struct {
	index.AI
	mu     sync.Mutex
	texts  int
	before func()
}

func (c *countingAI) Embed(ctx context.Context, model uuid.UUID, kind ai.EmbedKind, texts []string, bg bool) ([][]float32, error) {
	c.mu.Lock()
	c.texts += len(texts)
	hook := c.before
	c.before = nil
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	return c.AI.Embed(ctx, model, kind, texts, bg)
}

func (c *countingAI) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.texts
}

func backfillEnv(t *testing.T) (*indextest.Env, *countingAI, *fakeai.Server, index.Target, *index.Backfill) {
	t.Helper()
	e := indextest.NewEnv(t)
	svc, fake := fakeai.NewService(t, e.Store)
	em, ok := svc.EmbedModel(context.Background())
	if !ok {
		t.Fatal("fakeai binds an embedding model")
	}
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: index.ModelOf(em)})
	counter := &countingAI{AI: svc}
	b := index.NewBackfill(index.BackfillDeps{Store: e.Store, Writer: e.Writer, Source: e.Source, Syncer: e.Syncer,
		Catalog: e.Catalog, AI: counter, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	return e, counter, fake, tg, b
}

func targetByID(t *testing.T, e *indextest.Env, id uuid.UUID) index.Target {
	t.Helper()
	ts, _ := e.Catalog.List(context.Background())
	for _, tg := range ts {
		if tg.ID == id {
			return tg
		}
	}
	t.Fatalf("target %s not found", id)
	return index.Target{}
}

func TestBackfillFillsMissingDenseVectors(t *testing.T) {
	ctx := context.Background()
	e, counter, _, tg, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "contrato.pdf", "reajuste anual", "multa por atraso")
	e.Reconcile(t, tg, d.NodeID, 1)
	more, err := b.RunOnce(ctx, tg.ID, time.Minute)
	if err != nil || more {
		t.Fatalf("RunOnce = %v, %v", more, err)
	}
	if counter.count() != 3 {
		t.Errorf("texts embedded = %d, want card + 2 chunks", counter.count())
	}
	for id, r := range e.Rows(t, tg.ID, d.NodeID) {
		if r.DenseHash != r.ContentHash || !e.HasDense(t, tg.ChunksCollection, index.VectorDense, id) {
			t.Errorf("point %s has no dense vector: %+v", id, r)
		}
	}
	if !e.HasDense(t, tg.FilesCollection, index.VectorCard, d.NodeID) {
		t.Error("the file point did not get the card vector")
	}
	if c := targetByID(t, e, tg.ID).Coverage(); c != 1 {
		t.Errorf("coverage = %v, want 1", c)
	}
}

func TestBackfillReembedsOnlyTheRenamedCard(t *testing.T) {
	ctx := context.Background()
	e, counter, _, tg, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "contrato.pdf", "reajuste anual", "multa por atraso")
	e.Reconcile(t, tg, d.NodeID, 1)
	if _, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	d = e.Source.Get(d.NodeID)
	d.Name = "contrato-2023.pdf"
	e.Source.Put(d)
	e.Reconcile(t, tg, d.NodeID, 2)
	before := counter.count()
	if _, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if n := counter.count() - before; n != 1 {
		t.Errorf("a rename re-embedded %d texts, want only the card", n)
	}
}

func TestBackfillRebuildsStaleCards(t *testing.T) {
	ctx := context.Background()
	e, _, _, tg, b := backfillEnv(t)
	docs := e.AddFolder(t, uuid.Nil, "Documentos")
	f := e.AddFile(t, docs, "f.txt", "texto")
	e.Changes.Append(e.Space, f.NodeID, changes.NodeCreated)
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	folder := e.Source.Get(docs)
	folder.Name = "Contratos"
	e.Source.Put(folder)
	e.Changes.Append(e.Space, docs, changes.NodeUpdated)
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if _, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	card := e.Points(t, tg.FilesCollection, f.NodeID)[f.NodeID]["card_text"].GetStringValue()
	if !strings.Contains(card, "/Contratos/f.txt") {
		t.Errorf("card text was not rebuilt: %q", card)
	}
	if stale, _ := e.Store.Queries().ListStaleCards(ctx, db.ListStaleCardsParams{TargetID: tg.ID, MaxRows: 10}); len(stale) != 0 {
		t.Errorf("stale cards left: %v", stale)
	}
	for id, r := range e.Rows(t, tg.ID, f.NodeID) {
		if r.DenseHash != r.ContentHash {
			t.Errorf("point %s still needs a vector", id)
		}
	}
}

func TestBackfillStopsWhenTheModelIsDown(t *testing.T) {
	ctx := context.Background()
	e, _, fake, tg, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Reconcile(t, tg, d.NodeID, 1)
	fake.Down(ai.RoleEmbed, true)
	more, err := b.RunOnce(ctx, tg.ID, time.Minute)
	if _, ok := ai.ParkReason(ai.RoleEmbed, err); !ok || !more {
		t.Fatalf("RunOnce with the model down = %v, %v; want work left and a parkable error", more, err)
	}
	for _, r := range e.Rows(t, tg.ID, d.NodeID) {
		if r.DenseHash != "" {
			t.Errorf("nothing may be marked while the model is down: %+v", r)
		}
	}
	fake.Down(ai.RoleEmbed, false)
	if more, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil || more {
		t.Errorf("after the model is back: %v, %v", more, err)
	}
}

func TestBackfillSkipsTargetsThatMustNotEmbed(t *testing.T) {
	ctx := context.Background()
	e, counter, _, active, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	sparse := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding})
	for _, tg := range []index.Target{active, sparse} {
		e.Reconcile(t, tg, d.NodeID, 1)
	}
	if _, err := b.RunOnce(ctx, sparse.ID, time.Minute); err != nil || counter.count() != 0 {
		t.Errorf("sparse-only target: %v, %d texts", err, counter.count())
	}
	if err := e.Store.Queries().SetIndexTargetModelCheck(ctx, db.SetIndexTargetModelCheckParams{
		ID: active.ID, EmbedModelID: active.Model.ID, DenseBlocked: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.RunOnce(ctx, active.ID, time.Minute); err != nil || counter.count() != 0 {
		t.Errorf("blocked target: %v, %d texts", err, counter.count())
	}
}

func TestBackfillDoesNotMarkATextThatChangedMeanwhile(t *testing.T) {
	ctx := context.Background()
	e, counter, _, tg, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Reconcile(t, tg, d.NodeID, 1)
	counter.before = func() { // the user renames the file while its card is being embedded
		doc := e.Source.Get(d.NodeID)
		doc.Name = "b.txt"
		e.Source.Put(doc)
		e.Reconcile(t, tg, d.NodeID, 2)
	}
	if _, err := b.RunOnce(ctx, tg.ID, 0); err != nil {
		t.Fatal(err)
	}
	card := e.Rows(t, tg.ID, d.NodeID)[index.CardPointID(d.NodeID)]
	if card.DenseHash == card.ContentHash {
		t.Error("the vector of the old name was recorded as the vector of the new one")
	}
}

// A chunk is cut for the embedding model bound when it was made (P05). After a switch to a model that
// accepts fewer tokens, the input is cut to the chunker's budget for the new limit, never sent whole.
func TestEmbedInputFitsTheChunkerBudget(t *testing.T) {
	text := strings.Repeat("é", 100) // 200 bytes
	if got := index.EmbedInput(text, 0); got != text {
		t.Errorf("unknown limit cut a short text to %d bytes", len(got))
	}
	if got := index.EmbedInput(text, 8192); got != text {
		t.Errorf("a large limit cut the text to %d bytes", len(got))
	}
	got := index.EmbedInput(text, 49) // 3*(49-32) = 51 bytes, back to 50 at a rune boundary
	if got != strings.Repeat("é", 25) {
		t.Errorf("EmbedInput(_, 49) = %d bytes %q", len(got), got)
	}
	if n := pipeline.EstimateTokens(got); n > 49-pipeline.EmbedMarginTokens {
		t.Errorf("the cut input is estimated at %d tokens, over the chunker's budget", n)
	}
	if got := index.EmbedInput(strings.Repeat("x", 300), 20); len(got) != 3*pipeline.MinChunkTokens {
		t.Errorf("a limit under the margin keeps MinChunkTokens: %d bytes", len(got))
	}
	if got := index.EmbedInput(strings.Repeat("日本語", 20000), 0); len(got) != 3*index.EmbedFallbackTokens || !utf8.ValidString(got) {
		t.Errorf("unknown limit: %d bytes, want %d", len(got), 3*index.EmbedFallbackTokens)
	}
}

func TestDenseDeferred(t *testing.T) {
	m1 := index.Model{ID: uuid.New(), Family: "a", Dimension: 4}
	m2 := index.Model{ID: uuid.New(), Family: "b", Dimension: 8}
	active := index.Target{ID: uuid.New(), State: index.StateActive, Model: m1}
	other := index.Target{ID: uuid.New(), State: index.StateBuilding, Model: m2}
	copying := index.Target{ID: uuid.New(), State: index.StateBuilding, Model: m1, CopyFromID: active.ID}
	if !index.DenseDeferred(active, []index.Target{active, other}) {
		t.Error("a target built with another model defers the active target's vectors")
	}
	if index.DenseDeferred(active, []index.Target{active, copying}) || index.DenseDeferred(active, []index.Target{active}) {
		t.Error("nothing to defer when the new target copies from the active one or there is none")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/index/ -run 'Backfill|DenseDeferred|EmbedInput'`
Expected: FAIL de compilação (`index.NewBackfill`, `index.ModelOf` e `index.EmbedInput` não existem).

- [ ] **Step 3: Implement `backfill.go`**

```
t := target from Catalog.List; if retiring: return (false, nil)
stale cards: ListStaleCards(t, 64); for each node: WithTargetLock -> Syncer.Reconcile(t, node, t.CursorSeq, PriorityLow)
if !t.HasModel() || t.DenseBlocked || DenseDeferred(t, all): refresh stats; return (more stale cards?, nil)
loop until no work or budget passed (at least once):
    rows := ListDenseWork(t, 32)
    texts: card rows -> CardText(Source.FileDoc(node)); other rows -> ChunkText of Source.ChunksByIDs
           (a row whose current text no longer has the row's ContentHash, or whose node is gone, is skipped:
           the next Reconcile brings it up to date)
    vectors := AI.Embed(ctx, t.Model.ID, ai.EmbedDocument, inputs, true); on error refresh stats and return (true, err)
    each vector: Reduce(v, t.Model.Dimension)
    WithTargetLock: ids := MarkDenseDone(t, ids, hashes); Writer.SetDense(chunks, VectorDense, those);
                    for card rows among them also Writer.SetDense(files, VectorCard, {node: v})
refresh stats (RefreshIndexTargetStats); more := a ListDenseWork or ListStaleCards row is left
```

A entrada do embedding é `EmbedInput(texto, l.EmbedMaxInputTokens)`, com `l, _ := AI.Limits(ai.RoleEmbed)` lido uma vez por lote (0 quando desconhecido); o hash é sempre o do texto inteiro. `EmbedInput` corta em bytes, não em runas, porque é assim que o fatiador do P05 mede (`pipeline.EstimateTokens`): cortar em runas deixaria um texto chinês três vezes acima do limite. `DenseDeferred(t, all)` é verdadeiro quando `t` está ativo e existe em `all` um alvo `building` com `CopyFromID != t.ID`. `ModelOf` copia `ID`, `Family`, `Dimension` e `FormatVersion`.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/index/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(index): fill missing dense vectors and rebuild stale cards"
```

---

### Task 12: Gerente do índice: alvo inicial, vetores-canário e jobs

**Files:**
- Create: `server/internal/index/manager.go`, `server/internal/index/canary.go`
- Test: `server/internal/index/manager_test.go`

**Interfaces:**
- Consumes: `jobs.Handler`, `jobs.KindOptions`, `jobs.EnqueueParams`, `jobs.Park`, `jobs.PriorityNormal`, `jobs.PriorityBackfill` (P02); `events.Event` (P02); `ai.EmbedModel`, `ai.RoleStatus`, `ai.RoleEmbed`, `ai.EmbedDocument`, `ai.ParkReason` (P04); `Catalog`, consultas de `index.sql` (Task 4); `Fingerprint`, `CollectionNames`, `TargetDimension`, `Writer.CreateCollections`, `Writer.PointAliases` (Task 5); `Syncer`, `SyncerDeps` (Tasks 9 e 10); `AI`, `ModelOf`, `Backfill` (Task 11); `indextest.Env`, `fakeai.NewService`.
- Produces:
  ```go
  package index

  const (
  	JobBackfill = "index_backfill" // payload {"target_id": "..."}; one per target (UniqueKey = target id)
  	JobReindex  = "reindex"        // payload {"target_id": "..."}; fills a target from Postgres (Task 13)
  )

  // Publisher is the part of *events.Hub the index uses.
  type Publisher interface{ Publish(e events.Event) }

  // Queue is the part of *jobs.Queue the index uses.
  type Queue interface {
  	Register(kind string, h jobs.Handler, opts jobs.KindOptions)
  	Enqueue(ctx context.Context, p jobs.EnqueueParams) (uuid.UUID, error)
  	Every(name string, interval time.Duration, fn func(ctx context.Context) error)
  }

  type Deps struct {
  	Store   *store.Store
  	Qdrant  *qdrant.Client
  	AI      AI
  	Source  Source
  	Changes ChangeLog
  	Events  Publisher
  	Logger  *slog.Logger
  }

  type Config struct {
  	Prefix          string // SFM_QDRANT_PREFIX
  	EmbedDimensions int    // SFM_EMBED_DIMENSIONS
  }

  type Manager struct{ /* ... */ }

  func NewManager(d Deps, c Config) *Manager
  func (m *Manager) Catalog() *Catalog
  func (m *Manager) Syncer() *Syncer
  func (m *Manager) Backfill() *Backfill

  // EnsureActive returns the active target, creating the first one when there is none: with the
  // bound embedding model (dimension per TargetDimension), or sparse-only when no model is bound.
  // The aliases point at it at once and the reindex job fills it from Postgres.
  func (m *Manager) EnsureActive(ctx context.Context) (Target, error)

  // CanaryPhrases are embedded (as documents) for every target with a model.
  var CanaryPhrases = []string{
  	"The quarterly electricity invoice is overdue and must be paid by Friday.",
  	"Contrato de locação do apartamento com reajuste anual pelo IGP-M.",
  	"A child plays with a red ball on a sandy beach at sunset.",
  	"Receita de bolo de cenoura com cobertura de chocolate.",
  	"Meeting notes: migrate the database before the product launch.",
  }

  // CanaryMinSimilarity is the cosine similarity every canary phrase must keep. The same model on
  // another runtime or quantisation stays above it; another model falls far below.
  const CanaryMinSimilarity = 0.95

  // CanaryMatches reports whether got has as many vectors as want, of the same sizes, each with
  // cosine similarity of at least CanaryMinSimilarity with its counterpart.
  func CanaryMatches(want, got [][]float32) bool

  // CheckCanary runs, for every live target with a model whose fingerprint equals that of the bound
  // embedding model: a target without canary vectors stores them; matching vectors make the target
  // adopt the bound model's id (same model, new runtime) and clear DenseBlocked; different vectors set
  // DenseBlocked, which stops every dense write to the target until a reindex.
  func (m *Manager) CheckCanary(ctx context.Context) error

  // Start ensures the active target, checks the canary, logs the Qdrant server version, registers the
  // jobs JobBackfill and JobReindex and the loops "index_sync" (1 s), "index_maintain" (10 s) and
  // "index_verify" (10 min) on q, enqueues JobReindex for every live target not yet filled, and
  // subscribes to the AI layer so that a change in the embed role (model, connection, or the model
  // coming back) schedules a canary check in the next maintenance tick (Task 13). When Qdrant or the
  // model cannot be reached, Start logs a warning and still registers everything: each maintenance
  // tick retries, so a worker may start before Qdrant does. Start fails only when Postgres does.
  func (m *Manager) Start(ctx context.Context, q Queue) error
  ```
  Opções dos jobs: `JobBackfill` e `JobReindex` com `KindOptions{Concurrency: 1, Timeout: 2 * time.Minute, MaxAttempts: 10}`. O handler de `JobBackfill` chama `Backfill.RunOnce(ctx, id, 45*time.Second)`; com erro, `ai.ParkReason(ai.RoleEmbed, err)` decide entre `jobs.Park(reason)` e devolver o erro; com trabalho restante, enfileira de novo (`RunAt` daqui a 1 s). O `Syncer` do gerente tem `OnDenseWork` ligado a esse enfileiramento (`Priority: jobs.PriorityNormal`, `UniqueKey: id.String()`).

- [ ] **Step 1: Write the failing test**

`server/internal/index/manager_test.go`:

```go
package index_test

// swapAI wraps the fake AI service. It can report another embedding model (or none) and negate the
// vectors it returns, which is what a different model behind the same name looks like. It counts the
// texts it embeds.
type swapAI struct {
	index.AI
	mu      sync.Mutex
	model   *ai.EmbedModel
	noModel bool
	negate  bool
	texts   int
	subs    []func(ai.RoleStatus)
}

func (s *swapAI) EmbedModel(ctx context.Context) (ai.EmbedModel, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.noModel {
		return ai.EmbedModel{}, false
	}
	if s.model != nil {
		return *s.model, true
	}
	return s.AI.EmbedModel(ctx)
}

func (s *swapAI) Embed(ctx context.Context, _ uuid.UUID, kind ai.EmbedKind, texts []string, bg bool) ([][]float32, error) {
	inner, _ := s.AI.EmbedModel(ctx) // the fake knows only its own model id
	vs, err := s.AI.Embed(ctx, inner.ID, kind, texts, bg)
	s.mu.Lock()
	negate := s.negate
	s.texts += len(texts)
	s.mu.Unlock()
	for _, v := range vs {
		for i := range v {
			if negate {
				v[i] = -v[i]
			}
		}
	}
	return vs, err
}

func (s *swapAI) Subscribe(fn func(ai.RoleStatus)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subs = append(s.subs, fn)
}

func (s *swapAI) embedded() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.texts
}

func (s *swapAI) set(f func(*swapAI)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s)
}

type recorder struct {
	mu     sync.Mutex
	events []events.Event
}

func (r *recorder) Publish(e events.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

type fakeQueue struct {
	mu       sync.Mutex
	kinds    []string
	loops    map[string]time.Duration
	enqueued []jobs.EnqueueParams
}

func (q *fakeQueue) Register(kind string, _ jobs.Handler, _ jobs.KindOptions) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.kinds = append(q.kinds, kind)
}
func (q *fakeQueue) Enqueue(_ context.Context, p jobs.EnqueueParams) (uuid.UUID, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.enqueued = append(q.enqueued, p)
	return uuid.New(), nil
}
func (q *fakeQueue) Every(name string, interval time.Duration, _ func(context.Context) error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.loops == nil {
		q.loops = map[string]time.Duration{}
	}
	q.loops[name] = interval
}

func newManager(t *testing.T) (*indextest.Env, *swapAI, *index.Manager) {
	t.Helper()
	e := indextest.NewEnv(t)
	svc, _ := fakeai.NewService(t, e.Store)
	sa := &swapAI{AI: svc}
	m := index.NewManager(index.Deps{Store: e.Store, Qdrant: e.Qdrant, AI: sa, Source: e.Source, Changes: e.Changes,
		Events: &recorder{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, index.Config{Prefix: e.Prefix})
	return e, sa, m
}

func TestEnsureActiveCreatesTheFirstTarget(t *testing.T) {
	ctx := context.Background()
	e, sa, m := newManager(t)
	tg, err := m.EnsureActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	em, _ := sa.EmbedModel(ctx)
	if tg.State != index.StateActive || tg.Model != index.ModelOf(em) || tg.Filled || tg.Fingerprint != index.Fingerprint(index.ModelOf(em)) {
		t.Errorf("first target = %+v", tg)
	}
	files, chunks := index.Aliases(e.Prefix)
	aliases, _ := e.Qdrant.ListAliases(ctx)
	got := map[string]string{}
	for _, a := range aliases {
		got[a.GetAliasName()] = a.GetCollectionName()
	}
	if got[files] != tg.FilesCollection || got[chunks] != tg.ChunksCollection {
		t.Errorf("aliases = %v", got)
	}
	raw, _ := e.Store.Queries().GetIndexTargetCanary(ctx, tg.ID)
	var canary [][]float32
	if err := json.Unmarshal(raw, &canary); err != nil || len(canary) != len(index.CanaryPhrases) || len(canary[0]) != em.Dimension {
		t.Errorf("canary = %d vectors, %v", len(canary), err)
	}
	if again, err := m.EnsureActive(ctx); err != nil || again.ID != tg.ID {
		t.Errorf("second EnsureActive = %v, %v; want the same target", again.ID, err)
	}
}

func TestEnsureActiveWithoutModelIsSparseOnly(t *testing.T) {
	_, sa, m := newManager(t)
	sa.set(func(s *swapAI) { s.noModel = true })
	tg, err := m.EnsureActive(context.Background())
	if err != nil || tg.HasModel() || tg.Fingerprint != index.Fingerprint(index.Model{}) {
		t.Errorf("target without a model = %+v, %v", tg, err)
	}
}

func TestCanaryAdoptsTheSameModelOnAnotherRuntime(t *testing.T) {
	ctx := context.Background()
	_, sa, m := newManager(t)
	tg, _ := m.EnsureActive(ctx)
	moved, _ := sa.EmbedModel(ctx)
	moved.ID = uuid.New() // same family, dimension and format: another runtime
	sa.set(func(s *swapAI) { s.model = &moved })
	if err := m.CheckCanary(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if ts[0].ID != tg.ID || ts[0].Model.ID != moved.ID || ts[0].DenseBlocked {
		t.Errorf("after the move: %+v", ts[0])
	}
}

func TestCanaryMismatchBlocksDenseWrites(t *testing.T) {
	ctx := context.Background()
	_, sa, m := newManager(t)
	tg, _ := m.EnsureActive(ctx)
	impostor, _ := sa.EmbedModel(ctx)
	impostor.ID = uuid.New()
	sa.set(func(s *swapAI) { s.model, s.negate = &impostor, true })
	if err := m.CheckCanary(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if !ts[0].DenseBlocked || ts[0].Model.ID != tg.Model.ID {
		t.Errorf("a different model behind the same name must block dense writes and keep the old id: %+v", ts[0])
	}
}

func TestCanaryMatches(t *testing.T) {
	a := [][]float32{{1, 0, 0}, {0, 1, 0}}
	near := [][]float32{{0.999, 0.03, 0}, {0.02, 1, 0.01}}
	if !index.CanaryMatches(a, a) || !index.CanaryMatches(a, near) {
		t.Error("identical or nearly identical vectors must match")
	}
	for name, got := range map[string][][]float32{
		"orthogonal": {{0, 0, 1}, {0, 1, 0}},
		"fewer":      {{1, 0, 0}},
		"other size": {{1, 0}, {0, 1}},
	} {
		if index.CanaryMatches(a, got) {
			t.Errorf("%s vectors must not match", name)
		}
	}
}

func TestStartRegistersJobsAndLoops(t *testing.T) {
	ctx := context.Background()
	_, sa, m := newManager(t)
	q := &fakeQueue{}
	if err := m.Start(ctx, q); err != nil {
		t.Fatal(err)
	}
	slices.Sort(q.kinds)
	if !slices.Equal(q.kinds, []string{index.JobBackfill, index.JobReindex}) { // "index_backfill" < "reindex"
		t.Errorf("job kinds = %v", q.kinds)
	}
	want := map[string]time.Duration{"index_sync": time.Second, "index_maintain": 10 * time.Second, "index_verify": 10 * time.Minute}
	if !maps.Equal(q.loops, want) {
		t.Errorf("loops = %v", q.loops)
	}
	if len(q.enqueued) != 1 || q.enqueued[0].Kind != index.JobReindex {
		t.Errorf("enqueued = %+v; the new active target must be filled", q.enqueued)
	}
	if len(sa.subs) != 1 {
		t.Errorf("Start must subscribe to the AI layer once, got %d", len(sa.subs))
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/index/ -run 'EnsureActive|Canary|StartRegisters'`
Expected: FAIL de compilação (`index.NewManager` não existe).

- [ ] **Step 3: Implement `manager.go` and `canary.go`**

`NewManager` monta `Catalog` (`NewCatalog(st.Queries(), c.Prefix, nil)`), `Writer`, `Syncer` (com `Changes` e `OnDenseWork` ligado ao enfileiramento de `JobBackfill`) e `Backfill`. A criação de um alvo, compartilhada com a Task 13:

```
model, ok := AI.EmbedModel(ctx); m := ModelOf(model) with Dimension = TargetDimension(model, cfg.EmbedDimensions), or Model{} when !ok
gen := NextIndexTargetGeneration; files, chunks := CollectionNames(prefix, Fingerprint(m), gen)
canary := "[]", or json of AI.Embed(m.ID, EmbedDocument, CanaryPhrases, true) reduced to m.Dimension when that call works
InsertIndexTarget(state, cursor = Changes.Head, copy_from); Writer.CreateCollections; on failure DeleteIndexTarget and return the error
```

`EnsureActive` faz isso com estado `active` só quando `Catalog.List` não tem alvo ativo, dentro de `WithTargetLock(uuid.Nil)` para dois workers não criarem dois; depois `Writer.PointAliases`. `CanaryMatches` usa cosseno em `float64`. `Start` registra a versão do Qdrant (`HealthCheck`, prazo de 5 s; falha só vira `Warn`), e a assinatura em `AI.Subscribe` só marca um `atomic.Bool` quando `RoleStatus.Role == ai.RoleEmbed` e o modelo, o provedor ou a disponibilidade mudaram desde o último aviso. O laço `index_sync` chama `Syncer.SyncOnce(ctx, 500)` até não aplicar nada ou passar 10 s.

- [ ] **Step 4: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/index/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(index): create the first index target and check canary vectors"
```

---

### Task 13: Reindexação, troca atômica, reindexação automática e estado

**Files:**
- Create: `server/internal/index/reindex.go`, `server/internal/index/status.go`
- Modify: `server/internal/store/queries/index.sql` (duas consultas no fim), `server/internal/index/manager.go` (handler de `JobReindex`, laço `index_maintain`)
- Test: `server/internal/index/reindex_test.go`

**Interfaces:**
- Consumes: `apperr.New`, `apperr.Conflict` (P02); `events.Event` (P02); tudo da Task 12 (`Manager`, criação de alvo, `CheckCanary`, `swapAI`, `recorder`, `fakeQueue`, `newManager`); `Syncer.Reconcile`, `WithTargetLock`, `PriorityLow` (Task 9); `Backfill.RunOnce`, `DenseDeferred` (Task 11); `Writer.PointAliases`, `Writer.DropCollections` (Task 5); `CountIndexPoints`, `DeleteIndexPointsBatch`, `SetIndexTargetState`, `SetIndexTargetFill`, `RefreshIndexTargetStats` (Task 4); `EstimateTokens` (Task 6).
- Produces:
  - Consultas: `PutReindexRequest(ctx, value []byte) error` e `TakeReindexRequest(ctx) ([][]byte, error)` (chave `index.reindex_request` da tabela `settings` do P01).
  ```go
  package index

  type ReindexOptions struct {
  	// Quantization of the new target: scalar, binary or none; "" keeps the active target's
  	// (scalar when there is none).
  	Quantization string `json:"quantization,omitempty"`
  }

  // RequestReindex records a request that the next Maintain of a worker carries out. It never talks
  // to Qdrant and never fails because of the state of the index; "sfm admin reindex" uses it. A
  // request that finds a rebuild in progress (a building target, or an active target not yet
  // filled) is satisfied by it and dropped.
  func RequestReindex(ctx context.Context, q *db.Queries, o ReindexOptions) error

  // RequestReindex is RequestReindex after checking that no target is being built
  // (apperr.Conflict "reindex_running").
  func (m *Manager) RequestReindex(ctx context.Context, o ReindexOptions) error

  // StartReindex creates a building target for the bound embedding model (sparse-only without one).
  // It copies dense vectors from the active target when both have the same family, dimension and
  // format and the active target is not blocked. Its cursor starts at the head of the change log and
  // JobReindex fills it. apperr.Conflict "reindex_running" when a target is already being built.
  // When the active target's collections are gone (a backup restored into an empty Qdrant), the new
  // target replaces it at once: it is created active, the aliases point at it, it copies nothing
  // and it fills like the first target.
  func (m *Manager) StartReindex(ctx context.Context, o ReindexOptions) (Target, error)

  // Fill reconciles the next files of Postgres (Source.FileNodesAfter, 200 at a time, id order) into
  // the target at PriorityLow until all are done or budget has passed; done reports the end.
  func (m *Manager) Fill(ctx context.Context, targetID uuid.UUID, budget time.Duration) (done bool, err error)

  // Maintain is one maintenance tick, in this order: EnsureActive when there is no active target;
  // repair lost targets (a building target whose
  // collections are gone is retired; an active one is replaced at once by the building target when
  // that one still has its collections, or by a new target); carry out a reindex request; run a
  // pending canary check; start a reindex when a bound embedding model has another fingerprint than
  // the active target (abandoning a building target of a third fingerprint); switch the aliases to
  // the building target once its fill is done, its cursor reached the active one's and it has no
  // dense work nor stale card left (no dense condition for a sparse-only target); delete retiring
  // targets (collections, rows); refresh coverage; publish index.progress; enqueue JobReindex and
  // JobBackfill where work is left. A collection is gone only when Qdrant answers that it does not
  // exist; an error from Qdrant ends the tick with nothing changed.
  func (m *Manager) Maintain(ctx context.Context) error

  type Estimate struct {
  	Points int64 // points a full re-embedding computes
  	Tokens int64
  	Calls  int64 // embedding calls, 32 texts each
  }

  type TargetStatus struct {
  	Target
  	Coverage  float64
  	CursorLag int64 // head of the change log minus the target's cursor
  }

  type Status struct {
  	State           string // ready | reindexing | backfilling | unavailable
  	Coverage        float64
  	ReindexRequired string // "" | embed_model_changed | canary_mismatch | collections_missing
  	Targets         []TargetStatus
  	Estimate        Estimate
  }

  // Status describes the index for the admin; Estimate is what a full reindex would embed now.
  func (m *Manager) Status(ctx context.Context) (Status, error)
  ```
  Evento `index.progress` (contrato §4.7), para todos os fluxos autenticados (`UserID` e `SpaceID` nulos), com `Data` `map[string]any{"state": "reindexing"|"backfilling"|"ready", "coverage": float64, "done": int64, "total": int64}`: na reindexação, pontos com vetor denso e pontos do alvo novo; no preenchimento de vetores, os do alvo ativo; publicado a cada `Maintain` enquanto há trabalho e uma vez quando ele acaba.

- [ ] **Step 1: Write the failing test**

`server/internal/index/reindex_test.go`:

```go
package index_test

func filledActive(t *testing.T) (*indextest.Env, *swapAI, *index.Manager, index.Target) {
	t.Helper()
	ctx := context.Background()
	e, sa, m := newManager(t)
	a, err := m.EnsureActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"contrato.pdf", "ferias.jpg"} {
		d := e.AddFile(t, uuid.Nil, name, "texto de "+name)
		e.Changes.Append(e.Space, d.NodeID, changes.NodeCreated)
	}
	if done, err := m.Fill(ctx, a.ID, time.Minute); err != nil || !done {
		t.Fatalf("Fill = %v, %v", done, err)
	}
	if _, err := m.Backfill().RunOnce(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	return e, sa, m, targetByID(t, e, a.ID)
}

func states(t *testing.T, m *index.Manager) map[uuid.UUID]index.State {
	t.Helper()
	ts, err := m.Catalog().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[uuid.UUID]index.State{}
	for _, tg := range ts {
		out[tg.ID] = tg.State
	}
	return out
}

func TestReindexWithTheSameModelCopiesAndSwaps(t *testing.T) {
	ctx := context.Background()
	e, sa, m, a := filledActive(t)
	b, err := m.StartReindex(ctx, index.ReindexOptions{})
	if err != nil || b.State != index.StateBuilding || b.CopyFromID != a.ID || b.Quantization != a.Quantization {
		t.Fatalf("StartReindex = %+v, %v", b, err)
	}
	if done, err := m.Fill(ctx, b.ID, time.Minute); err != nil || !done {
		t.Fatal(done, err)
	}
	before := sa.embedded()
	if _, err := m.Backfill().RunOnce(ctx, b.ID, time.Minute); err != nil || sa.embedded() != before {
		t.Errorf("same model: %d texts re-embedded, want 0 (%v)", sa.embedded()-before, err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := states(t, m); len(got) != 1 || got[b.ID] != index.StateActive {
		t.Errorf("targets after the swap = %v; want only the new one, active", got)
	}
	files, _ := index.Aliases(e.Prefix)
	aliases, _ := e.Qdrant.ListAliases(ctx)
	for _, al := range aliases {
		if al.GetAliasName() == files && al.GetCollectionName() != b.FilesCollection {
			t.Errorf("alias %s -> %s", files, al.GetCollectionName())
		}
	}
	if ok, _ := e.Qdrant.CollectionExists(ctx, a.ChunksCollection); ok {
		t.Error("the retired target's collections must be deleted")
	}
}

func TestSwapWaitsForFillCursorAndDenseWork(t *testing.T) {
	ctx := context.Background()
	e, sa, m, a := filledActive(t)
	other := ai.EmbedModel{ID: uuid.New(), Family: "other-embed", Dimension: a.Model.Dimension, FormatVersion: "1"}
	sa.set(func(s *swapAI) { s.model = &other })
	b, err := m.StartReindex(ctx, index.ReindexOptions{})
	if err != nil || b.CopyFromID != uuid.Nil {
		t.Fatalf("StartReindex = %+v, %v", b, err)
	}
	q := e.Store.Queries()
	stillBuilding := func(step string) {
		t.Helper()
		if err := m.Maintain(ctx); err != nil {
			t.Fatal(err)
		}
		if states(t, m)[b.ID] != index.StateBuilding {
			t.Fatalf("%s: swapped too early", step)
		}
	}
	stillBuilding("not filled")
	if _, err := m.Fill(ctx, b.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	stillBuilding("dense work left")
	if _, err := m.Backfill().RunOnce(ctx, b.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := q.AdvanceIndexTargetCursor(ctx, db.AdvanceIndexTargetCursorParams{ID: a.ID, CursorSeq: 100}); err != nil {
		t.Fatal(err)
	}
	stillBuilding("cursor behind")
	if err := q.AdvanceIndexTargetCursor(ctx, db.AdvanceIndexTargetCursorParams{ID: b.ID, CursorSeq: 100}); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if states(t, m)[b.ID] != index.StateActive {
		t.Error("all three conditions hold: the aliases must switch")
	}
}

func TestModelChangeStartsAReindexAndDefersTheActiveTarget(t *testing.T) {
	ctx := context.Background()
	e, sa, m, a := filledActive(t)
	other := ai.EmbedModel{ID: uuid.New(), Family: "other-embed", Dimension: 32, FormatVersion: "1"}
	sa.set(func(s *swapAI) { s.model = &other })
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if len(ts) != 2 || ts[1].State != index.StateBuilding || ts[1].Fingerprint != index.Fingerprint(index.ModelOf(other)) {
		t.Fatalf("targets = %+v; a new model must start a reindex", ts)
	}
	if !index.DenseDeferred(ts[0], ts) {
		t.Error("the active target must not pay for vectors of the old model meanwhile")
	}
	d := e.AddFile(t, uuid.Nil, "novo.txt", "conteúdo novo")
	e.Changes.Append(e.Space, d.NodeID, changes.NodeCreated)
	if _, err := m.Syncer().SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	before := sa.embedded()
	if _, err := m.Backfill().RunOnce(ctx, a.ID, time.Minute); err != nil || sa.embedded() != before {
		t.Errorf("the deferred active target embedded %d texts (%v)", sa.embedded()-before, err)
	}
}

func TestFirstEmbeddingModelIsAReindex(t *testing.T) {
	ctx := context.Background()
	e, sa, m := newManager(t)
	sa.set(func(s *swapAI) { s.noModel = true })
	a, _ := m.EnsureActive(ctx)
	e.AddFile(t, uuid.Nil, "a.txt", "um")
	if _, err := m.Fill(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil || len(states(t, m)) != 1 {
		t.Fatalf("without a model nothing changes: %v %v", states(t, m), err)
	}
	sa.set(func(s *swapAI) { s.noModel = false })
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	b := ts[len(ts)-1]
	if b.State != index.StateBuilding || !b.HasModel() {
		t.Fatalf("configuring the first model must start a reindex: %+v", ts)
	}
	if _, err := m.Fill(ctx, b.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Backfill().RunOnce(ctx, b.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := states(t, m); len(got) != 1 || got[b.ID] != index.StateActive {
		t.Errorf("targets = %v", got)
	}
}

func TestNoModelKeepsTheActiveTarget(t *testing.T) {
	ctx := context.Background()
	_, sa, m, a := filledActive(t)
	sa.set(func(s *swapAI) { s.noModel = true })
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := states(t, m); len(got) != 1 || got[a.ID] != index.StateActive {
		t.Errorf("unbinding the embed role must not throw the dense vectors away: %v", got)
	}
}

func TestReindexRequestAndConflict(t *testing.T) {
	ctx := context.Background()
	e, _, m, _ := filledActive(t)
	if err := index.RequestReindex(ctx, e.Store.Queries(), index.ReindexOptions{Quantization: "binary"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if len(ts) != 2 || ts[1].State != index.StateBuilding || ts[1].Quantization != "binary" {
		t.Fatalf("targets = %+v", ts)
	}
	var ae *apperr.Error
	if err := m.RequestReindex(ctx, index.ReindexOptions{}); !errors.As(err, &ae) || ae.Kind != apperr.Conflict || ae.Code != "reindex_running" {
		t.Errorf("RequestReindex while building = %v", err)
	}
	if _, err := m.StartReindex(ctx, index.ReindexOptions{}); !errors.As(err, &ae) || ae.Code != "reindex_running" {
		t.Errorf("StartReindex while building = %v", err)
	}
	if err := index.RequestReindex(ctx, e.Store.Queries(), index.ReindexOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil || len(states(t, m)) != 2 {
		t.Errorf("a request while a reindex runs is satisfied by it: %v, %v", states(t, m), err)
	}
}

func TestRestoreIntoAnEmptyQdrantRebuildsAtOnce(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	for _, coll := range []string{a.FilesCollection, a.ChunksCollection} { // Postgres restored, Qdrant empty
		if err := e.Qdrant.DeleteCollection(ctx, coll); err != nil {
			t.Fatal(err)
		}
	}
	if st, err := m.Status(ctx); err != nil || st.ReindexRequired != "collections_missing" {
		t.Errorf("status before the repair = %+v, %v", st, err)
	}
	if err := index.RequestReindex(ctx, e.Store.Queries(), index.ReindexOptions{}); err != nil { // sfm admin reindex
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if len(ts) != 1 || ts[0].ID == a.ID || ts[0].State != index.StateActive || ts[0].Filled || ts[0].CopyFromID != uuid.Nil {
		t.Fatalf("targets = %+v; want one new active target, not yet filled", ts)
	}
	c := ts[0]
	files, chunks := index.Aliases(e.Prefix)
	aliases, _ := e.Qdrant.ListAliases(ctx)
	got := map[string]string{}
	for _, al := range aliases {
		got[al.GetAliasName()] = al.GetCollectionName()
	}
	if got[files] != c.FilesCollection || got[chunks] != c.ChunksCollection {
		t.Errorf("aliases = %v", got)
	}
	if err := m.Maintain(ctx); err != nil || len(states(t, m)) != 1 {
		t.Errorf("the request was satisfied by the rebuild; no second target: %v, %v", states(t, m), err)
	}
	if done, err := m.Fill(ctx, c.ID, time.Minute); err != nil || !done {
		t.Fatal(done, err)
	}
	if _, err := m.Backfill().RunOnce(ctx, c.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if st, _ := m.Status(ctx); st.State != "ready" || st.Coverage != 1 || st.ReindexRequired != "" {
		t.Errorf("after the rebuild: %+v", st)
	}
}

func TestMaintainWithQdrantDownChangesNothing(t *testing.T) {
	ctx := context.Background()
	e, sa, m, a := filledActive(t)
	dead, err := qdrant.NewClient(&qdrant.Config{Host: "127.0.0.1", Port: 1, SkipCompatibilityCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	defer dead.Close()
	down := index.NewManager(index.Deps{Store: e.Store, Qdrant: dead, AI: sa, Source: e.Source, Changes: e.Changes,
		Events: &recorder{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, index.Config{Prefix: e.Prefix})
	if err := down.Maintain(ctx); err == nil {
		t.Error("Maintain must report that Qdrant is unreachable")
	}
	if got := states(t, m); len(got) != 1 || got[a.ID] != index.StateActive {
		t.Errorf("an unreachable Qdrant is not a lost index: %v", got)
	}
}

func TestStatusAndEstimate(t *testing.T) {
	ctx := context.Background()
	e, sa, m := newManager(t)
	a, _ := m.EnsureActive(ctx)
	var tokens int64
	for _, name := range []string{"a.txt", "b.txt"} {
		d := e.AddFile(t, uuid.Nil, name, "texto de "+name)
		tokens += int64(index.EstimateTokens(index.CardText(d)) + index.EstimateTokens(index.ChunkText(d.Chunks[0])))
	}
	if _, err := m.Fill(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := m.Status(ctx)
	if err != nil || st.State != "backfilling" || st.Coverage != 0 || st.ReindexRequired != "" {
		t.Errorf("before the backfill: %+v, %v", st, err)
	}
	if st.Estimate != (index.Estimate{Points: 4, Tokens: tokens, Calls: 1}) {
		t.Errorf("estimate = %+v, want 4 points, %d tokens, 1 call", st.Estimate, tokens)
	}
	if _, err := m.Backfill().RunOnce(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if st, _ = m.Status(ctx); st.State != "ready" || st.Coverage != 1 || len(st.Targets) != 1 {
		t.Errorf("after the backfill: %+v", st)
	}
	other := ai.EmbedModel{ID: uuid.New(), Family: "other-embed", Dimension: 32, FormatVersion: "1"}
	sa.set(func(s *swapAI) { s.model = &other })
	if st, _ = m.Status(ctx); st.ReindexRequired != "embed_model_changed" {
		t.Errorf("a new model not yet reindexed: %+v", st)
	}
}

func TestMaintainPublishesProgress(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	svc, _ := fakeai.NewService(t, e.Store)
	rec := &recorder{}
	m := index.NewManager(index.Deps{Store: e.Store, Qdrant: e.Qdrant, AI: &swapAI{AI: svc}, Source: e.Source,
		Changes: e.Changes, Events: rec, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, index.Config{Prefix: e.Prefix})
	a, _ := m.EnsureActive(ctx)
	e.AddFile(t, uuid.Nil, "a.txt", "um")
	if _, err := m.Fill(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.events) == 0 {
		t.Fatal("no index.progress event")
	}
	ev := rec.events[len(rec.events)-1]
	data, _ := ev.Data.(map[string]any)
	if ev.Type != "index.progress" || ev.UserID != nil || ev.SpaceID != nil || data["state"] != "backfilling" ||
		data["done"] != int64(0) || data["total"] != int64(2) {
		t.Errorf("event = %+v", ev)
	}
}

func TestEmbedRoleChangeTriggersCanaryCheck(t *testing.T) {
	ctx := context.Background()
	_, sa, m := newManager(t)
	if err := m.Start(ctx, &fakeQueue{}); err != nil {
		t.Fatal(err)
	}
	impostor, _ := sa.EmbedModel(ctx)
	impostor.ID = uuid.New()
	sa.set(func(s *swapAI) { s.model, s.negate = &impostor, true })
	sa.subs[0](ai.RoleStatus{Role: ai.RoleEmbed, Bound: true, Available: true, Provider: "elsewhere", Model: "same-name"})
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if !ts[0].DenseBlocked {
		t.Error("a change in the embed role must run the canary check at the next maintenance tick")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/index/ -run 'Reindex|Swap|ModelChange|FirstEmbedding|NoModel|Status|Progress|EmbedRole|Restore|QdrantDown'`
Expected: FAIL de compilação (`StartReindex`, `Fill`, `Maintain`, `Status` não existem).

- [ ] **Step 3: Acrescentar as consultas do pedido de reindexação**

No fim de `server/internal/store/queries/index.sql`:

```sql
-- name: PutReindexRequest :exec
INSERT INTO settings (key, value) VALUES ('index.reindex_request', @value)
ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now();

-- name: TakeReindexRequest :many
DELETE FROM settings WHERE key = 'index.reindex_request' RETURNING value;
```

Rode `make server-generate`.

- [ ] **Step 4: Implement `reindex.go` and `status.go`, and wire `Maintain` and the fill job**

`StartReindex` e `EnsureActive` (Task 12) compartilham a criação de alvo; o estado aqui é `building` e `copy_from` é o ativo quando `Model` (família, dimensão e formato) é igual e o ativo não está bloqueado. A troca, dentro de `WithTargetLock(uuid.Nil)`: `Writer.PointAliases(prefix, B)` primeiro, depois, numa transação, `SetIndexTargetState(A, "retiring")` e `SetIndexTargetState(B, "active")` nessa ordem (o índice único parcial só aceita um ativo). Se o processo cair entre as duas, o próximo `Maintain` refaz a troca, que é idempotente. A retirada: `Writer.DropCollections`, `DeleteIndexPointsBatch` de 10000 em 10000 até devolver 0, `DeleteIndexTarget`. "Coleções sumidas" é `CollectionExists` falso em qualquer uma das duas; um erro nessa chamada encerra o `Maintain` sem mudar nada. A substituição imediata de um alvo ativo perdido segue a ordem da troca (aliases primeiro, depois os estados, numa transação), com o alvo novo criado já no estado `building` e promovido na mesma transação em que o perdido vira `retiring`. Um pedido de reindexação (`TakeReindexRequest`) é descartado quando há um alvo `building` ou o ativo não está preenchido (`Filled` falso); senão vira `StartReindex` com as opções do pedido. `Estimate` sai de `CountIndexPoints` do alvo ativo (`Calls` arredondado para cima, 32 textos por chamada). O handler de `JobReindex` chama `Fill(ctx, id, 45*time.Second)` e, se não terminou, enfileira de novo com `Priority: jobs.PriorityBackfill` e `UniqueKey: id.String()`. O laço `index_maintain` chama `Maintain`. A fila é a que `Start` recebeu; sem `Start` (nos testes), `Maintain` não enfileira nada.

- [ ] **Step 5: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/index/...`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(index): reindex into a new target and switch aliases atomically"
```

---

### Task 14: Verificador periódico

**Files:**
- Create: `server/internal/index/verify.go`
- Modify: `server/internal/index/manager.go` (laço `index_verify`)
- Test: `server/internal/index/verify_test.go`

**Interfaces:**
- Consumes: `Manager`, `filledActive`, `newManager` (Tasks 12 e 13); `Syncer.Reconcile`, `WithTargetLock`, `PriorityLow` (Task 9); `Source.FileNodesAfter`, `Source.ExistingNodes` (Task 7); `ListIndexPointsForNodes`, `ListCardNodesAfter`, `DeleteIndexPoints`, `ResetDense`, `SetIndexTargetVerifyAfter` (Task 4); `Writer.Delete` (Task 8).
- Produces:
  ```go
  package index

  // Verify compares Postgres and Qdrant for each live, filled target, maxNodes file nodes at a time
  // after the target's VerifyAfter (wrapping around at the end), and repairs what differs (spec §12.4):
  //   - a file without a card row, or a point or file point missing from Qdrant: its rows are
  //     dropped and the node is reconciled, so the points are written again (dense pending);
  //   - a point whose payload seq is older than its row's applied_seq: the node is reconciled;
  //   - a point of the node that no row knows: deleted;
  //   - a row marked dense whose point has no dense vector: back to pending (ResetDense);
  //   - card rows of nodes that no longer exist: the node is reconciled, which deletes it.
  func (m *Manager) Verify(ctx context.Context, maxNodes int) error
  ```
  O laço `index_verify` (10 min, Task 12) chama `Verify(ctx, 500)`.

- [ ] **Step 1: Write the failing test**

`server/internal/index/verify_test.go`:

```go
package index_test

func firstFile(t *testing.T, e *indextest.Env) index.FileDoc {
	t.Helper()
	ids, err := e.Source.FileNodesAfter(context.Background(), uuid.Nil, 1)
	if err != nil || len(ids) == 0 {
		t.Fatal("no file", err)
	}
	return e.Source.Get(ids[0])
}

func TestVerifyRestoresMissingPoints(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	d := firstFile(t, e)
	chunk := d.Chunks[0].ID
	if err := e.Writer.Delete(ctx, a.ChunksCollection, []uuid.UUID{chunk}); err != nil {
		t.Fatal(err)
	}
	if err := e.Writer.Delete(ctx, a.FilesCollection, []uuid.UUID{d.NodeID}); err != nil {
		t.Fatal(err)
	}
	if err := m.Verify(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.Points(t, a.ChunksCollection, d.NodeID)[chunk]; !ok {
		t.Error("the missing chunk point was not written again")
	}
	if len(e.Points(t, a.FilesCollection, d.NodeID)) != 1 {
		t.Error("the missing file point was not written again")
	}
	if r := e.Rows(t, a.ID, d.NodeID)[chunk]; r.DenseHash != "" {
		t.Errorf("a rewritten point waits for its vector: %+v", r)
	}
}

func TestVerifyRefreshesAnOldSeq(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	d := firstFile(t, e)
	if err := e.Writer.SetPayload(ctx, a.ChunksCollection, d.Chunks[0].ID, map[string]any{"seq": int64(-1)}); err != nil {
		t.Fatal(err)
	}
	if err := m.Verify(ctx, 500); err != nil {
		t.Fatal(err)
	}
	want := e.Rows(t, a.ID, d.NodeID)[d.Chunks[0].ID].AppliedSeq
	if got := e.Points(t, a.ChunksCollection, d.NodeID)[d.Chunks[0].ID]["seq"].GetIntegerValue(); got != want {
		t.Errorf("seq = %d, want %d", got, want)
	}
}

func TestVerifyResetsALostDenseVector(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	d := firstFile(t, e)
	if _, err := e.Qdrant.DeleteVectors(ctx, &qdrant.DeletePointVectors{CollectionName: a.ChunksCollection, Wait: ptr(true),
		PointsSelector: qdrant.NewPointsSelector(qdrant.NewID(d.Chunks[0].ID.String())),
		Vectors:        &qdrant.VectorsSelector{Names: []string{index.VectorDense}}}); err != nil {
		t.Fatal(err)
	}
	if err := m.Verify(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.Store.Queries().CountIndexPoints(ctx, a.ID); n.DenseWork != 1 {
		t.Errorf("dense work = %d, want the point whose vector was lost", n.DenseWork)
	}
}

func TestVerifyDeletesOrphans(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	d := firstFile(t, e)
	stray := uuid.New()
	if err := e.Writer.Upsert(ctx, a.ChunksCollection, index.VectorDense, []index.Point{
		{ID: stray, Lex: lexical.Document("perdido"), Payload: index.ChunkFields(d, 1)},
	}); err != nil {
		t.Fatal(err)
	}
	gone := e.AddFile(t, uuid.Nil, "apagado.txt", "sumiu")
	e.Reconcile(t, a, gone.NodeID, 1)
	e.Source.Remove(gone.NodeID) // purged without a change reaching the index
	if err := m.Verify(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.Points(t, a.ChunksCollection, d.NodeID)[stray]; ok {
		t.Error("a point no row knows must be deleted")
	}
	if len(e.Points(t, a.ChunksCollection, gone.NodeID)) != 0 || len(e.Rows(t, a.ID, gone.NodeID)) != 0 {
		t.Error("the points of a node that no longer exists must be deleted")
	}
}

func TestVerifyIndexesANeverIndexedFile(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	missed := e.AddFile(t, uuid.Nil, "esquecido.txt", "nunca indexado")
	for i := 0; i < 4; i++ { // one node per page: it takes a few passes, wrapping around
		if err := m.Verify(ctx, 1); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.Rows(t, a.ID, missed.NodeID)) != 2 {
		t.Error("a file that never reached the index must be indexed")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `cd server && go test ./internal/index/ -run Verify`
Expected: FAIL de compilação (`Verify` não existe).

- [ ] **Step 3: Implement `verify.go`**

Para cada alvo vivo e preenchido:

```
ids  := Source.FileNodesAfter(t.VerifyAfter, maxNodes); next := last of ids, or uuid.Nil when len(ids) < maxNodes
gone := ListCardNodesAfter(t, t.VerifyAfter, maxNodes) minus Source.ExistingNodes(...)
rows := ListIndexPointsForNodes(t, ids)
seen := ScrollAndOffset(chunks, filter node_id in ids (qdrant.NewMatchKeywords), payload node_id and seq)
noDense := ScrollAndOffset(chunks, same filter plus MustNot qdrant.NewHasVector(VectorDense)), only for a target with a model
files := Get(files, ids that have a card row)
redo  := nodes of ids without a card row; nodes with a row missing from seen or whose seen seq < applied_seq;
         nodes with a card row missing from files; plus gone
WithTargetLock: DeleteIndexPoints(rows of missing points, and the card row of a missing file point);
                Writer.Delete(chunks, points in seen with no row);
                ResetDense(rows with dense_state 'done' whose point is in noDense);
                Reconcile(node, t.CursorSeq, PriorityLow) for each node of redo; SetIndexTargetVerifyAfter(next)
```

- [ ] **Step 4: Run test to verify it passes**

Run: `cd server && go test -count=1 ./internal/index/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(index): verify Qdrant against Postgres and repair the differences"
```

---

### Task 15: Busca: consulta, embedding e recuperação híbrida

**Files:**
- Create: `server/internal/search/types.go`, `service.go`, `filters.go`, `cache.go`, `retrieve.go`
- Create: `server/internal/index/indextest/corpus.go`
- Test: `server/internal/search/cache_test.go`, `server/internal/search/fakes_test.go`, `server/internal/search/retrieve_test.go`

**Interfaces:**
- Consumes: `auth.Principal`, `apperr` (P02); `files.Access`, `files.AccessRead`, `files.Node`, `files.FileView` (P02); `ai.EmbedQuery`, `ai.Limits`, `ai.RerankResult`, `ai.ChatRequest`, `ai.ChatResponse`, `ai.RoleStatus`, `ai.RoleEmbed` (P04); `pipeline.Locator` (P05); `index.View`, `index.Catalog.View`, `index.Reduce`, `index.VectorDense`, `index.VectorLex` (Tasks 4 e 5); `lexical.Query`, `lexical.Fold` (Task 3); `indextest.Env` e o `Manager` (Tasks 9 a 13).
- Produces:
  ```go
  package search

  // Contract types (§4.12), with two additions recorded in "Pendências de interface":
  // Request.SkipUnderstanding and Hit.File.
  type DateRange struct {
  	Field string // "created_at" | "updated_at" | "captured_at"
  	From  *time.Time // inclusive
  	To    *time.Time // exclusive
  }
  type Filters struct {
  	FolderID   *uuid.UUID // the folder and everything below it
  	MediaKinds []string   // any of
  	Categories []string   // any of
  	Tags       []string   // all of
  	MIME       []string   // any of
  	Language   string
  	HasNotes   *bool
  	Date       *DateRange
  }
  type Request struct {
  	Query             string
  	SpaceIDs          []uuid.UUID // empty means every space the principal can read
  	Filters           Filters
  	Limit             int // files, default 20, at most 50
  	Cursor            string
  	SkipUnderstanding bool // the user removed an inferred filter: do not infer again
  }
  type Degraded struct {
  	Code     string   // rerank_unavailable | embed_unavailable | reindexing | dense_incomplete
  	Coverage *float64 // set for dense_incomplete
  }
  type Match struct {
  	ChunkID uuid.UUID
  	Kind    string // card | content | transcript | visual | note
  	Text    string
  	Locator pipeline.Locator
  	Score   float64
  }
  type Hit struct {
  	NodeID  uuid.UUID
  	Score   float64
  	Matches []Match // best first, at most 3
  	File    files.FileView
  }
  type Result struct {
  	Hits       []Hit
  	Applied    Filters
  	Inferred   Filters
  	Degraded   []Degraded
  	Timings    map[string]time.Duration // "understand", "embed", "retrieve", "rerank", "hydrate", "total"
  	NextCursor string
  }
  type Passage struct {
  	NodeID   uuid.UUID
  	ChunkID  uuid.UUID
  	FileName string
  	Title    string
  	Kind     string
  	Text     string
  	Locator  pipeline.Locator
  	Score    float64
  }

  const (
  	DegradedRerank     = "rerank_unavailable"
  	DegradedEmbed      = "embed_unavailable"
  	DegradedReindexing = "reindexing"
  	DegradedDense      = "dense_incomplete"
  )

  // DenseIncompleteBelow: under this coverage the dense side is reported as incomplete. Points written
  // in the last seconds always lack a vector; a strict server must not refuse every search for them.
  const DenseIncompleteBelow = 0.98

  // AI is what search needs from the AI layer. *ai.Service satisfies it.
  type AI interface {
  	Embed(ctx context.Context, model uuid.UUID, kind ai.EmbedKind, texts []string, background bool) ([][]float32, error)
  	Rerank(ctx context.Context, query string, docs []string) (ai.RerankResult, error)
  	Chat(ctx context.Context, role ai.Role, req ai.ChatRequest) (ai.ChatResponse, error)
  	Limits(role ai.Role) (ai.Limits, bool)
  	Status(role ai.Role) ai.RoleStatus
  	QueryUnderstandingEnabled() bool
  }

  // Files is what search needs from files. *files.Service satisfies it.
  type Files interface {
  	AccessibleSpaces(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
  	Authorize(ctx context.Context, p auth.Principal, nodeID uuid.UUID, need files.Access) (files.Node, error)
  	TopTags(ctx context.Context, spaceID uuid.UUID, limit int) ([]string, error)
  	Hydrate(ctx context.Context, p auth.Principal, nodeIDs []uuid.UUID) ([]files.FileView, error)
  }

  // Index is the read side of the index. *index.Catalog satisfies it.
  type Index interface {
  	View(ctx context.Context, fresh bool) (index.View, error)
  }

  type Deps struct {
  	Qdrant  *qdrant.Client // read only: Query, Get, Scroll
  	Index   Index
  	AI      AI
  	Files   Files
  	Queries *db.Queries // search.sql (Task 18)
  	Logger  *slog.Logger
  }

  type Options struct {
  	Strict            bool          // SFM_SEARCH_STRICT
  	RerankCandidates  int           // SFM_SEARCH_RERANK_CANDIDATES; 64 when 0
  	UnderstandTimeout time.Duration // 1.5 s when 0
  	Now               func() time.Time
  }

  type Service struct{ /* ... */ }

  func New(d Deps, o Options) *Service

  // Search runs the pipeline of spec §13.2. Errors: apperr.Invalid "query_empty" (blank query),
  // apperr.Unavailable "index_unavailable" (no active target, or Qdrant failed).
  func (s *Service) Search(ctx context.Context, p auth.Principal, req Request) (Result, error)
  ```
  Nesta tarefa `Search` faz: espaços legíveis (interseção com `SpaceIDs`), vetor da consulta com cache, recuperação, agrupamento por arquivo (até 3 trechos, na ordem da fusão) e hidratação, e devolve só a primeira página. Rerank, corte, cursor e modo estrito chegam na Task 16; o entendimento da consulta, na Task 17.
  ```go
  package indextest

  // Corpus is a small index built with the real index package over a FakeSource and the fake AI:
  // an active target with the fake embedding model, two spaces with their roots.
  type Corpus struct {
  	*Env
  	AI         *ai.Service
  	Fake       *fakeai.Server
  	Manager    *index.Manager
  	Active     index.Target
  	OtherSpace uuid.UUID
  	OtherRoot  uuid.UUID
  }

  type CorpusFile struct {
  	Space     uuid.UUID // uuid.Nil: Env.Space
  	Parent    uuid.UUID // uuid.Nil: the space's root
  	Name      string
  	MediaKind string // "document" when empty
  	Category  string
  	Tags      []string
  	Texts     []string // one content chunk each
  	Trashed   bool
  	CreatedAt time.Time // zero: now
  	NoDense   bool      // leave the dense vectors for later (coverage below 1)
  }

  func NewCorpus(t testing.TB) *Corpus
  // Add stores the file, syncs it into the active target and, unless NoDense, computes its vectors.
  func (c *Corpus) Add(t testing.TB, f CorpusFile) index.FileDoc
  // Folder stores a folder (space uuid.Nil: Env.Space; parent uuid.Nil: the space's root).
  func (c *Corpus) Folder(t testing.TB, space, parent uuid.UUID, name string) uuid.UUID
  ```

- [ ] **Step 1: Write the failing tests**

`server/internal/search/cache_test.go`:

```go
package search

func TestTTLCache(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	c := newTTLCache[string, int](2, time.Minute, func() time.Time { return now })
	c.Put("a", 1)
	c.Put("b", 2)
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Errorf("a = %v, %v", v, ok)
	}
	c.Put("c", 3) // full: the oldest entry goes
	if _, ok := c.Get("a"); ok {
		t.Error("a must have been evicted")
	}
	now = now.Add(2 * time.Minute)
	if _, ok := c.Get("b"); ok {
		t.Error("b must have expired")
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); c.Put(strconv.Itoa(i), i); c.Get(strconv.Itoa(i)) }()
	}
	wg.Wait()
}
```

`server/internal/search/fakes_test.go`:

```go
package search_test

// fakeFiles grants each user some spaces; Hydrate returns a view per readable, visible node.
type fakeFiles struct {
	mu     sync.Mutex
	spaces map[uuid.UUID][]uuid.UUID // user -> spaces
	nodes  map[uuid.UUID]uuid.UUID   // node -> space
	hidden map[uuid.UUID]bool        // nodes Hydrate drops (gone, or no longer readable)
	tags   []string
}

func (f *fakeFiles) AccessibleSpaces(_ context.Context, user uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.spaces[user], nil
}

func (f *fakeFiles) Authorize(_ context.Context, p auth.Principal, id uuid.UUID, _ files.Access) (files.Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sp, ok := f.nodes[id]; ok && slices.Contains(f.spaces[p.UserID], sp) && !f.hidden[id] {
		return files.Node{ID: id, SpaceID: sp, Kind: files.KindFile}, nil
	}
	return files.Node{}, apperr.New(apperr.NotFound, "not_found", "no such file")
}

func (f *fakeFiles) TopTags(context.Context, uuid.UUID, int) ([]string, error) { return f.tags, nil }

func (f *fakeFiles) Hydrate(_ context.Context, p auth.Principal, ids []uuid.UUID) ([]files.FileView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []files.FileView
	for _, id := range ids {
		if sp, ok := f.nodes[id]; ok && slices.Contains(f.spaces[p.UserID], sp) && !f.hidden[id] {
			out = append(out, files.FileView{ID: id})
		}
	}
	return out, nil
}

// world is a corpus, the search service over it and one user who reads the corpus's first space.
type world struct {
	*indextest.Corpus
	files *fakeFiles
	user  auth.Principal
	svc   *search.Service
}

func newWorld(t *testing.T, opts search.Options) *world {
	t.Helper()
	c := indextest.NewCorpus(t)
	user := auth.Principal{UserID: uuid.New(), Role: auth.RoleUser}
	ff := &fakeFiles{spaces: map[uuid.UUID][]uuid.UUID{user.UserID: {c.Space}}, nodes: map[uuid.UUID]uuid.UUID{}, hidden: map[uuid.UUID]bool{}}
	w := &world{Corpus: c, files: ff, user: user}
	w.svc = w.service(opts, c.Qdrant)
	return w
}

func (w *world) service(opts search.Options, qc *qdrant.Client) *search.Service {
	return search.New(search.Deps{Qdrant: qc, Index: index.NewCatalog(w.Store.Queries(), w.Prefix, nil), AI: w.AI,
		Files: w.files, Queries: w.Store.Queries(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, opts)
}

func (w *world) add(t *testing.T, f indextest.CorpusFile) uuid.UUID {
	t.Helper()
	d := w.Add(t, f)
	w.files.mu.Lock()
	w.files.nodes[d.NodeID] = d.SpaceID
	w.files.mu.Unlock()
	return d.NodeID
}

func ids(hits []search.Hit) []uuid.UUID {
	var out []uuid.UUID
	for _, h := range hits {
		out = append(out, h.NodeID)
	}
	return out
}

func hasCode(ds []search.Degraded, code string) bool {
	return slices.ContainsFunc(ds, func(d search.Degraded) bool { return d.Code == code })
}
```

`server/internal/search/retrieve_test.go`:

```go
package search_test

func TestSearchFindsByContentAndByName(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	// Plain lowercase words: the fake reranker's tokenization is not part of the contract.
	contrato := w.add(t, indextest.CorpusFile{Name: "contrato-aluguel.pdf", Texts: []string{"clausula cinco o reajuste anual do aluguel sera pelo indice geral"}})
	ferias := w.add(t, indextest.CorpusFile{Name: "ferias-praia.jpg", MediaKind: "image", Texts: []string{"fotos de ferias na praia ao por do sol"}})
	for query, want := range map[string]uuid.UUID{"reajuste aluguel": contrato, "indice geral": contrato, "ferias praia": ferias} {
		res, err := w.svc.Search(ctx, w.user, search.Request{Query: query})
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		if len(res.Hits) == 0 || res.Hits[0].NodeID != want {
			t.Errorf("%q: hits %v, want %s first", query, ids(res.Hits), want)
			continue
		}
		if res.Hits[0].File.ID != want || len(res.Hits[0].Matches) == 0 {
			t.Errorf("%q: hit = %+v", query, res.Hits[0])
		}
	}
}

func TestSearchOnlyReturnsReadableLiveFiles(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	mine := w.add(t, indextest.CorpusFile{Name: "orcamento.txt", Texts: []string{"orcamento da reforma"}})
	other := w.add(t, indextest.CorpusFile{Space: w.OtherSpace, Name: "orcamento-alheio.txt", Texts: []string{"orcamento da reforma"}})
	trashed := w.add(t, indextest.CorpusFile{Name: "orcamento-velho.txt", Texts: []string{"orcamento da reforma"}, Trashed: true})
	hidden := w.add(t, indextest.CorpusFile{Name: "orcamento-sumido.txt", Texts: []string{"orcamento da reforma"}})
	w.files.hidden[hidden] = true
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "orcamento reforma"})
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(res.Hits); !slices.Equal(got, []uuid.UUID{mine}) {
		t.Errorf("hits = %v; want only %s (other space %s, trashed %s, hidden %s)", got, mine, other, trashed, hidden)
	}
	res, _ = w.svc.Search(ctx, w.user, search.Request{Query: "orcamento reforma", SpaceIDs: []uuid.UUID{w.OtherSpace}})
	if len(res.Hits) != 0 {
		t.Errorf("asking for a space one cannot read gives nothing: %v", ids(res.Hits))
	}
}

func TestSearchFilters(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	docs := w.Folder(t, uuid.Nil, uuid.Nil, "Documentos")
	year := w.Folder(t, uuid.Nil, docs, "2023")
	inside := w.add(t, indextest.CorpusFile{Parent: year, Name: "a.txt", Texts: []string{"vistoria do imovel"},
		CreatedAt: time.Date(2023, 5, 1, 0, 0, 0, 0, time.UTC)})
	video := w.add(t, indextest.CorpusFile{Name: "vistoria.mp4", MediaKind: "video", Texts: []string{"vistoria do imovel"},
		CreatedAt: time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)})
	cases := []struct {
		name string
		f    search.Filters
		want []uuid.UUID
	}{
		{"folder at any depth", search.Filters{FolderID: &docs}, []uuid.UUID{inside}},
		{"media kind", search.Filters{MediaKinds: []string{"video"}}, []uuid.UUID{video}},
		{"date range", search.Filters{Date: &search.DateRange{Field: "created_at",
			From: ptr(time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)), To: ptr(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))}}, []uuid.UUID{inside}},
	}
	for _, tc := range cases {
		res, err := w.svc.Search(ctx, w.user, search.Request{Query: "vistoria imovel", Filters: tc.f})
		if err != nil || !slices.Equal(ids(res.Hits), tc.want) {
			t.Errorf("%s: hits %v, %v; want %v", tc.name, ids(res.Hits), err, tc.want)
		}
	}
}

func TestSearchWithoutEmbedding(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	doc := w.add(t, indextest.CorpusFile{Name: "contrato.pdf", Texts: []string{"reajuste anual"}})
	w.Fake.Down(ai.RoleEmbed, true)
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "reajuste"})
	if err != nil || !hasCode(res.Degraded, search.DegradedEmbed) {
		t.Fatalf("Search = %+v, %v; want the embed_unavailable notice", res.Degraded, err)
	}
	if !slices.Contains(ids(res.Hits), doc) {
		t.Error("the sparse side alone must still find the file by its terms")
	}
}

func TestSearchQueryWithoutTerms(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"qualquer coisa"}})
	for _, q := range []string{"o que é?", "???", "🙂🙂"} {
		if _, err := w.svc.Search(ctx, w.user, search.Request{Query: q}); err != nil {
			t.Errorf("%q: %v", q, err)
		}
	}
	w.Fake.Down(ai.RoleEmbed, true)
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "o que é?"})
	if err != nil || len(res.Hits) != 0 || !hasCode(res.Degraded, search.DegradedEmbed) {
		t.Errorf("no terms and no embedding: %+v, %v; want an empty result with the notice", res, err)
	}
}

func TestSearchReportsIncompleteDenseCoverage(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"um"}})
	w.add(t, indextest.CorpusFile{Name: "b.txt", Texts: []string{"dois"}, NoDense: true})
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "um"})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(res.Degraded, func(d search.Degraded) bool { return d.Code == search.DegradedDense })
	if i < 0 || res.Degraded[i].Coverage == nil || *res.Degraded[i].Coverage != 0.5 {
		t.Errorf("degraded = %+v; want dense_incomplete with coverage 0.5", res.Degraded)
	}
}

func TestSearchDuringReindexWithoutTheOldModel(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"um"}})
	if _, err := w.Manager.StartReindex(ctx, index.ReindexOptions{}); err != nil {
		t.Fatal(err)
	}
	w.Fake.Down(ai.RoleEmbed, true)
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "um"})
	if err != nil || !hasCode(res.Degraded, search.DegradedReindexing) || hasCode(res.Degraded, search.DegradedEmbed) {
		t.Errorf("degraded = %+v, %v; want reindexing", res.Degraded, err)
	}
}

func TestSearchQdrantDownIs503(t *testing.T) {
	w := newWorld(t, search.Options{})
	dead, _ := qdrant.NewClient(&qdrant.Config{Host: "127.0.0.1", Port: 1, SkipCompatibilityCheck: true})
	defer dead.Close()
	_, err := w.service(search.Options{}, dead).Search(context.Background(), w.user, search.Request{Query: "um"})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Kind != apperr.Unavailable || ae.Code != "index_unavailable" {
		t.Errorf("err = %v, want 503 index_unavailable", err)
	}
}

func TestSearchErrors(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	var ae *apperr.Error
	if _, err := w.svc.Search(ctx, w.user, search.Request{Query: "   "}); !errors.As(err, &ae) || ae.Kind != apperr.Invalid || ae.Code != "query_empty" {
		t.Errorf("blank query: %v", err)
	}
	e := indextest.NewEnv(t) // no target at all
	svc := search.New(search.Deps{Qdrant: e.Qdrant, Index: e.Catalog, AI: w.AI, Files: w.files, Queries: e.Store.Queries(),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, search.Options{})
	if _, err := svc.Search(ctx, w.user, search.Request{Query: "um"}); !errors.As(err, &ae) || ae.Code != "index_unavailable" {
		t.Errorf("no active target: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/search/`
Expected: FAIL de compilação (pacote `search` e `indextest.NewCorpus` não existem).

- [ ] **Step 3: Implement the service, the filters, the cache, the retrieval and the corpus**

`cache.go`: `newTTLCache[K comparable, V any](size int, ttl time.Duration, now func() time.Time)` com `Get` e `Put`, mapa e lista na ordem de inserção sob um `sync.Mutex`. O cache de vetores de consulta guarda até 1000 entradas por 5 min, com chave `modelID + "\x00" + dimensão + "\x00" + texto normalizado` (`lexical.Fold` e espaços colapsados).

`filters.go`: o filtro Qdrant de toda consulta tem em `Must`: `qdrant.NewMatchKeywords("space_id", <espaços>...)`, `qdrant.NewMatchBool("trashed", false)` e, conforme `Filters`: `qdrant.NewMatch("ancestors", folder)`, `NewMatchKeywords` para `media_kind`, `category` e `mime`, um `NewMatch("tags", tag)` por tag, `NewMatch("language", l)`, `NewMatchBool("has_notes", b)` e `qdrant.NewDatetimeRange(field, &qdrant.DatetimeRange{Gte: from, Lt: to})` com `timestamppb.New`. Sem espaço legível, a busca devolve um resultado vazio sem consultar o Qdrant.

`retrieve.go`, a ordem dos passos:

```
view := Index.View(ctx, false); !view.Ready -> apperr.Unavailable "index_unavailable"
vec: when view.Model.ID != uuid.Nil: cache, else AI.Embed(view.Model.ID, ai.EmbedQuery, [query], false), then
     index.Reduce(v, view.Model.Dimension); on error or without a model: notice "reindexing" when
     view.Reindexing, else "embed_unavailable"
dense_incomplete with view.Coverage when vec != nil and view.Coverage < DenseIncompleteBelow
a vector with norm 0 or a value that is not finite counts as no vector, without a notice
lex := lexical.Query(query)
prefetch dense: {Query: NewQueryDense(vec), Using: "dense", Filter, Limit: 100,
                 Params: &qdrant.SearchParams{Quantization: &qdrant.QuantizationSearchParams{Rescore: ptr(true), Oversampling: ptr(2.0)}} when view.Quantized}
prefetch sparse: {Query: NewQuerySparse(lex.Indices, lex.Values), Using: "lex", Filter, Limit: 100}, only when !lex.Empty()
both -> Query{CollectionName: view.ChunksAlias, Prefetch: both, Query: qdrant.NewQueryFusion(qdrant.Fusion_RRF), Limit: candidates}
one  -> that query directly, with Filter and Limit: candidates; none -> no candidates
WithPayload: qdrant.NewWithPayloadInclude("node_id", "kind", "text", "name", "title", "locator")
codes.InvalidArgument (vector size of another target, right after a swap): View(ctx, true) and one retry
other Qdrant error -> apperr.Wrap(apperr.Unavailable, "index_unavailable", "the search index is unavailable", err)
```

`candidates` é `Options.RerankCandidates` (64), limitado por `Limits(ai.RoleRerank).RerankMaxDocs` quando ele é maior que zero. Os candidatos viram `Hit`s agrupados por `node_id` na ordem da fusão (a nota do arquivo é a do melhor trecho, até 3 trechos). A hidratação chama `Files.Hydrate` com os ids na ordem e põe cada `files.FileView` no seu `Hit` pelo campo `ID` da vista; o que `Hydrate` não devolve sai do resultado. O único lugar que lê um campo de `files.FileView` é essa função.

`indextest/corpus.go`: `NewCorpus` = `NewEnv` + `fakeai.NewService(t, e.Store)` + `index.NewManager` (prefixo do `Env`) + `EnsureActive`, e uma raiz para `OtherSpace` na `FakeSource`. `Add` grava o documento (com `MediaKind`, `document` quando vazio, `Category`, `Tags` de origem `user`, `CreatedAt`, `TrashedAt` quando `Trashed`), acrescenta `changes.NodeCreated`, roda `Manager.Syncer().SyncOnce` e, sem `NoDense`, `Manager.Backfill().RunOnce`; com `NoDense`, só atualiza a cobertura (`RefreshIndexTargetStats`).

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test -count=1 -race ./internal/search/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(search): add hybrid retrieval with query embedding and degraded notices"
```

---

### Task 16: Rerank, corte, páginas, modo estrito e trechos para o Perguntar

**Files:**
- Create: `server/internal/search/rank.go`, `server/internal/search/page.go`, `server/internal/search/passages.go`
- Modify: `server/internal/search/retrieve.go` (a ordem final do pipeline)
- Test: `server/internal/search/rank_test.go`, `server/internal/search/page_test.go`, `server/internal/search/search_test.go`

**Interfaces:**
- Consumes: `ai.RerankResult` e `Limits(ai.RoleRerank).RerankMaxDocs` (P04, contrato §4.10: 30 com `rerank-llm`); `Service`, `Hit`, `Match`, `Degraded`, as constantes `Degraded*`, `ttlCache`, a recuperação, o limite de candidatos e a hidratação (Task 15); `world`, `fakeFiles`, `ids`, `hasCode` (testes da Task 15).
- Produces:
  ```go
  package search

  // Passages runs the same pipeline as Search without query understanding and without pages, and
  // returns the best passages across files, best first, at most limit (spec §13.4, for P07).
  func (s *Service) Passages(ctx context.Context, p auth.Principal, query string, spaceIDs []uuid.UUID, filters Filters, limit int) ([]Passage, []Degraded, error)
  ```
  Comportamento novo de `Search`, na ordem do §13.2: recuperação → rerank → corte → agrupamento → páginas.
  - Rerank: `AI.Rerank(ctx, query, docs)`, com cada documento `<title, ou name quando não há título>\n<text>`. A ordem final é a do reranker; trechos com nota abaixo de `RerankResult.Cutoff` saem. Se o rerank falha: ordem da fusão, sem corte, aviso `rerank_unavailable`.
  - Agrupamento: a nota do arquivo é a do seu melhor trecho; até 3 trechos por arquivo, melhores primeiro; arquivos por nota.
  - Páginas: a primeira página guarda todos os arquivos agrupados (o conjunto de candidatos) por 10 min, até 1000 conjuntos, junto com o usuário, os filtros e os avisos. `NextCursor` é `base64url` sem preenchimento de `{"p":"<id do conjunto>","o":<posição>}`; vazio quando não há mais. Uma página hidrata a partir da posição até juntar `Limit` arquivos visíveis ou acabar o conjunto. Cursor ilegível, conjunto vencido ou de outro usuário, ou posição negativa: `apperr.Invalid` `cursor_invalid`. Páginas por cursor não refazem embedding, recuperação nem rerank.
  - Modo estrito: com `Options.Strict` e algum aviso, `Search` e `Passages` devolvem `apperr.Unavailable` `search_degraded`.
  - `Timings`: na primeira página `embed`, `retrieve`, `rerank`, `hydrate` e `total` (e `understand`, Task 17); nas seguintes, `hydrate` e `total`.

- [ ] **Step 1: Write the failing tests**

`server/internal/search/rank_test.go`:

```go
package search

func TestGroupKeepsThreeBestMatchesPerFile(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	c := func(node uuid.UUID, score float64) candidate { return candidate{ChunkID: uuid.New(), NodeID: node, Score: score} }
	hits := group([]candidate{c(a, 0.9), c(b, 0.85), c(a, 0.2), c(a, 0.8), c(a, 0.5), c(a, 0.1)})
	if len(hits) != 2 || hits[0].NodeID != a || hits[0].Score != 0.9 || hits[1].NodeID != b {
		t.Fatalf("hits = %+v", hits)
	}
	var scores []float64
	for _, m := range hits[0].Matches {
		scores = append(scores, m.Score)
	}
	if !slices.Equal(scores, []float64{0.9, 0.8, 0.5}) {
		t.Errorf("matches of a = %v, want the three best, best first", scores)
	}
}
```

`server/internal/search/page_test.go`:

```go
package search

func TestCursorRoundTrip(t *testing.T) {
	c := encodeCursor("0f1e2d3c4b5a69788796a5b4c3d2e1f0", 40)
	id, off, err := decodeCursor(c)
	if err != nil || id != "0f1e2d3c4b5a69788796a5b4c3d2e1f0" || off != 40 {
		t.Errorf("decode = %q, %d, %v", id, off, err)
	}
	for _, bad := range []string{"", "not base64!", base64.RawURLEncoding.EncodeToString([]byte(`{"p":"x","o":-1}`))} {
		if _, _, err := decodeCursor(bad); err == nil {
			t.Errorf("decodeCursor(%q) must fail", bad)
		}
	}
}
```

`server/internal/search/search_test.go`:

```go
package search_test

func TestSearchUsesTheRerankOrder(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	weak := w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"budget budget budget budget budget"}})
	strong := w.add(t, indextest.CorpusFile{Name: "kitchen-renovation.txt", Texts: []string{"budget for the kitchen renovation"}})
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "budget kitchen renovation"})
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(res.Hits); len(got) != 2 || got[0] != strong || got[1] != weak {
		t.Fatalf("hits = %v; want the reranker's order", got)
	}
	if res.Hits[0].Score != 1 || math.Abs(res.Hits[1].Score-1.0/3) > 1e-9 {
		t.Errorf("scores = %v, %v; want the reranker's (1 and 1/3 with the fake)", res.Hits[0].Score, res.Hits[1].Score)
	}
}

func TestSearchCutOffAndRerankOutage(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	match := w.add(t, indextest.CorpusFile{Name: "kitchen.txt", Texts: []string{"budget for the kitchen renovation"}})
	unrelated := w.add(t, indextest.CorpusFile{Name: "beach.txt", Texts: []string{"holiday photos at the beach"}})
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "budget kitchen renovation"})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{match}) {
		t.Fatalf("hits = %v, %v; the unrelated file is below the calibrated cut-off", ids(res.Hits), err)
	}
	w.Fake.Down(ai.RoleRerank, true)
	res, err = w.svc.Search(ctx, w.user, search.Request{Query: "budget kitchen renovation"})
	if err != nil || !hasCode(res.Degraded, search.DegradedRerank) || !slices.Contains(ids(res.Hits), unrelated) {
		t.Errorf("without rerank: %v, %+v, %v; want fusion order with no cut-off and the notice", ids(res.Hits), res.Degraded, err)
	}
}

// rerankCap is the AI layer with a reranker that scores at most max documents per call, as P04 reports
// for rerank-llm (30); it records the size of every Rerank call.
type rerankCap struct {
	search.AI
	max   int
	mu    sync.Mutex
	sizes []int
}

func (r *rerankCap) Limits(role ai.Role) (ai.Limits, bool) {
	if role == ai.RoleRerank {
		return ai.Limits{RerankMaxDocs: r.max}, true
	}
	return r.AI.Limits(role)
}

func (r *rerankCap) Rerank(ctx context.Context, query string, docs []string) (ai.RerankResult, error) {
	r.mu.Lock()
	r.sizes = append(r.sizes, len(docs))
	r.mu.Unlock()
	return r.AI.Rerank(ctx, query, docs)
}

// Spec §13.2: the rerank candidates are SFM_SEARCH_RERANK_CANDIDATES, capped by what the bound reranker
// scores per call (Limits(ai.RoleRerank).RerankMaxDocs, contract §4.10).
func TestSearchCapsTheCandidatesAtTheRerankerLimit(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	for i := range 5 {
		w.add(t, indextest.CorpusFile{Name: fmt.Sprintf("orcamento-%d.txt", i), Texts: []string{"orcamento da reforma"}})
	}
	capped := &rerankCap{AI: w.AI, max: 3}
	svc := search.New(search.Deps{Qdrant: w.Qdrant, Index: index.NewCatalog(w.Store.Queries(), w.Prefix, nil), AI: capped,
		Files: w.files, Queries: w.Store.Queries(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, search.Options{})
	res, err := svc.Search(ctx, w.user, search.Request{Query: "orcamento reforma"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(capped.sizes, []int{3}) || len(res.Hits) == 0 || len(res.Hits) > 3 {
		t.Errorf("rerank calls %v, %d hits; want one call with the 3 candidates the reranker accepts", capped.sizes, len(res.Hits))
	}
}

func TestSearchPagesThroughThePool(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	for _, month := range []string{"janeiro", "fevereiro", "marco", "abril", "maio"} {
		w.add(t, indextest.CorpusFile{Name: month + ".txt", Texts: []string{"relatorio mensal de " + month}})
	}
	seen := map[uuid.UUID]bool{}
	var sizes []int
	req := search.Request{Query: "relatorio mensal", Limit: 2}
	for page := 0; page < 5; page++ {
		res, err := w.svc.Search(ctx, w.user, req)
		if err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, len(res.Hits))
		for _, h := range res.Hits {
			if seen[h.NodeID] {
				t.Errorf("file %s came twice", h.NodeID)
			}
			seen[h.NodeID] = true
		}
		if page > 0 {
			if _, ok := res.Timings["embed"]; ok || res.Timings["hydrate"] == 0 && res.Timings["total"] == 0 {
				t.Errorf("a cursor page must only hydrate: %v", res.Timings)
			}
		}
		if res.NextCursor == "" {
			break
		}
		req = search.Request{Cursor: res.NextCursor, Limit: 2}
	}
	if !slices.Equal(sizes, []int{2, 2, 1}) || len(seen) != 5 {
		t.Errorf("pages = %v, files = %d", sizes, len(seen))
	}
}

func TestSearchFillsAPageWhenHydrationDropsHits(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	for _, n := range []string{"a", "b", "c", "d"} {
		w.add(t, indextest.CorpusFile{Name: n + ".txt", Texts: []string{"nota fiscal " + n}})
	}
	all, _ := w.svc.Search(ctx, w.user, search.Request{Query: "nota fiscal", Limit: 4})
	if len(all.Hits) != 4 {
		t.Fatalf("hits = %d", len(all.Hits))
	}
	w.files.hidden[all.Hits[1].NodeID] = true
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "nota fiscal", Limit: 2})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{all.Hits[0].NodeID, all.Hits[2].NodeID}) {
		t.Errorf("hits = %v, %v; the page must be filled from the rest of the pool", ids(res.Hits), err)
	}
}

func TestCursorFromAnotherUserIsInvalid(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	for _, n := range []string{"a", "b", "c"} {
		w.add(t, indextest.CorpusFile{Name: n + ".txt", Texts: []string{"extrato bancario " + n}})
	}
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "extrato bancario", Limit: 1})
	if err != nil || res.NextCursor == "" {
		t.Fatalf("first page: %v, cursor %q", err, res.NextCursor)
	}
	intruder := auth.Principal{UserID: uuid.New(), Role: auth.RoleUser}
	w.files.spaces[intruder.UserID] = []uuid.UUID{w.Space}
	_, err = w.svc.Search(ctx, intruder, search.Request{Cursor: res.NextCursor})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Kind != apperr.Invalid || ae.Code != "cursor_invalid" {
		t.Errorf("another user's cursor: %v", err)
	}
}

func TestTamperedCursorIsInvalid(t *testing.T) {
	w := newWorld(t, search.Options{})
	forged := base64.RawURLEncoding.EncodeToString([]byte(`{"p":"ffffffffffffffffffffffffffffffff","o":0}`))
	for _, c := range []string{"garbage", forged} {
		_, err := w.svc.Search(context.Background(), w.user, search.Request{Cursor: c})
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != "cursor_invalid" {
			t.Errorf("cursor %q: %v", c, err)
		}
	}
}

func TestStrictModeTurnsDegradationInto503(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{Strict: true})
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"budget"}})
	if _, err := w.svc.Search(ctx, w.user, search.Request{Query: "budget"}); err != nil {
		t.Fatalf("nothing is degraded yet: %v", err)
	}
	w.Fake.Down(ai.RoleRerank, true)
	var ae *apperr.Error
	if _, err := w.svc.Search(ctx, w.user, search.Request{Query: "budget"}); !errors.As(err, &ae) || ae.Kind != apperr.Unavailable || ae.Code != "search_degraded" {
		t.Errorf("Search: %v", err)
	}
	if _, _, err := w.svc.Passages(ctx, w.user, "budget", nil, search.Filters{}, 5); !errors.As(err, &ae) || ae.Code != "search_degraded" {
		t.Errorf("Passages: %v", err)
	}
}

func TestPassagesReturnsTheBestPassagesAcrossFiles(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	a := w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"budget kitchen renovation plan", "kitchen tiles budget", "renovation"}})
	w.add(t, indextest.CorpusFile{Name: "beach.txt", Texts: []string{"holiday photos"}})
	hidden := w.add(t, indextest.CorpusFile{Name: "copy.txt", Texts: []string{"budget kitchen renovation plan"}})
	w.files.hidden[hidden] = true
	ps, degraded, err := w.svc.Passages(ctx, w.user, "budget kitchen renovation", nil, search.Filters{}, 2)
	if err != nil || len(degraded) != 0 || len(ps) != 2 {
		t.Fatalf("Passages = %+v, %+v, %v", ps, degraded, err)
	}
	for i, p := range ps {
		if p.NodeID != a || p.FileName != "a.txt" || p.Kind != "content" || (i > 0 && p.Score > ps[i-1].Score) {
			t.Errorf("passage %d = %+v", i, p)
		}
	}
}

func TestFirstPageTimings(t *testing.T) {
	w := newWorld(t, search.Options{})
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"budget"}})
	res, err := w.svc.Search(context.Background(), w.user, search.Request{Query: "budget"})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"embed", "retrieve", "rerank", "hydrate", "total"} {
		if _, ok := res.Timings[k]; !ok {
			t.Errorf("timing %q missing: %v", k, res.Timings)
		}
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/search/`
Expected: FAIL de compilação (`group`, `encodeCursor`, `Passages` não existem).

- [ ] **Step 3: Implement `rank.go`, `page.go` and `passages.go`**

`candidate` (já usado pela recuperação) tem `ChunkID`, `NodeID`, `Kind`, `Text`, `Name`, `Title`, `Locator`, `Score`. `group` preserva, entre notas iguais, a ordem de chegada. O id do conjunto são 16 bytes de `crypto/rand` em hexadecimal; o conjunto vive num `ttlCache[string, *pool]` (1000, 10 min). `Passages`: espaços como em `Search`, recuperação, rerank e corte, hidratação dos nós distintos (o que `Hydrate` não devolve sai), e os `limit` melhores trechos, com `FileName` = `name` e `Title` = `title` do payload.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test -count=1 -race ./internal/search/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(search): rerank, calibrated cut-off, grouping, pages and strict mode"
```

---

### Task 17: Entendimento da consulta

**Files:**
- Create: `server/internal/search/understand.go`
- Modify: `server/internal/search/service.go` (`Deps.Taxonomy`), `server/internal/search/retrieve.go` (o entendimento roda em paralelo ao embedding)
- Test: `server/internal/search/understand_parse_test.go` (pacote interno), `server/internal/search/understand_test.go`

**Interfaces:**
- Consumes: `ai.ChatRequest`, `ai.Message`, `ai.Part`, `ai.UseQuery`, `ai.RoleChat` (P04); `analysis.Category` e `(*analysis.Store).Taxonomy` (P05, ver "A verificar no início"); `Files.TopTags` (P02); `lexical.Fold` (Task 3); `Service`, `Filters`, `Result.Applied`, `Result.Inferred`, `Result.Timings` (Tasks 15 e 16); `world`, `ids` (testes da Task 15).
- Produces:
  ```go
  package search

  // Taxonomy gives the category keys query understanding may infer. *analysis.Store satisfies it.
  type Taxonomy interface {
  	Taxonomy(ctx context.Context) ([]analysis.Category, error)
  }

  // Deps gains:
  //	Taxonomy Taxonomy // nil: no category is inferred

  // MediaKinds are the values of media_kind.
  var MediaKinds = []string{"document", "image", "audio", "video", "archive", "code", "data", "other"}
  ```
  Funções internas que o teste interno usa:
  ```go
  // understandSchema is the JSON Schema of the reply. categories and tags are offered as enums and
  // left out when empty; additionalProperties is false.
  func understandSchema(categories, tags []string) json.RawMessage
  // parseUnderstanding keeps only valid values: known media kinds and categories, known tags (matched
  // with lexical.Fold, returned as known), dates YYYY-MM-DD between 1900-01-01 and now plus one year,
  // with from before to. The date field is captured_at, created_at or updated_at (created_at when
  // absent). Anything else is dropped and a field with no valid value stays nil; it never fails.
  func parseUnderstanding(raw json.RawMessage, categories, tags []string, now time.Time) Filters
  // merge returns the filters to apply (an explicit field wins over an inferred one) and the inferred
  // fields that were actually applied.
  func merge(explicit, inferred Filters) (applied, used Filters)
  ```
  Comportamento de `Search` na primeira página: quando `AI.QueryUnderstandingEnabled()` e `!req.SkipUnderstanding`, o entendimento começa antes do embedding, numa goroutine com prazo `Options.UnderstandTimeout` (1,5 s). Ele lê as tags conhecidas (`Files.TopTags`, 50 por espaço legível, no máximo 100 ao todo) e as categorias (`Taxonomy`), e chama `AI.Chat(ctx, ai.RoleChat, ...)` com `Use: ai.UseQuery`, o prompt do Step 3, a consulta como mensagem do usuário e `understandSchema`. A recuperação espera o embedding e o entendimento; se o prazo vence ou a chamada falha, segue sem filtros inferidos, sem aviso. `Timings["understand"]` é o tempo esperado. As páginas seguintes devolvem o `Applied` e o `Inferred` da primeira.

- [ ] **Step 1: Write the failing tests**

`server/internal/search/understand_parse_test.go`:

```go
package search

func TestParseUnderstanding(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	cats := []string{"legal", "finance"}
	tags := []string{"Aluguel", "Férias 2023"}
	raw := json.RawMessage(`{"media_kinds":["image","hologram"],"categories":["legal","astrology"],
		"tags":["aluguel","ferias 2023","unknown"],"date_field":"captured_at","date_from":"2023-01-01","date_to":"2024-01-01"}`)
	from, to := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	want := Filters{MediaKinds: []string{"image"}, Categories: []string{"legal"}, Tags: []string{"Aluguel", "Férias 2023"},
		Date: &DateRange{Field: "captured_at", From: &from, To: &to}}
	if got := parseUnderstanding(raw, cats, tags, now); !reflect.DeepEqual(got, want) {
		t.Errorf("parseUnderstanding = %+v, want %+v", got, want)
	}
	open := parseUnderstanding(json.RawMessage(`{"date_from":"2023-05-01"}`), nil, nil, now)
	if open.Date == nil || open.Date.Field != "created_at" || open.Date.To != nil {
		t.Errorf("open range = %+v", open.Date)
	}
	for _, bad := range []string{
		`{"date_from":"2024-01-01","date_to":"2023-01-01"}`,
		`{"date_from":"1800-01-01"}`,
		`{"date_from":"2031-01-01"}`,
		`{"date_from":"22/11/2026"}`,
		`{"date_field":"deleted_at","date_from":"2023-01-01"}`,
		`{"media_kinds":["hologram"]}`,
		`not json`,
	} {
		if f := parseUnderstanding(json.RawMessage(bad), cats, tags, now); !reflect.DeepEqual(f, Filters{}) {
			t.Errorf("%s: got %+v, want nothing", bad, f)
		}
	}
}

func TestMergeKeepsExplicitFilters(t *testing.T) {
	folder := uuid.New()
	explicit := Filters{FolderID: &folder, MediaKinds: []string{"document"}}
	inferred := Filters{MediaKinds: []string{"image"}, Tags: []string{"aluguel"}}
	applied, used := merge(explicit, inferred)
	if !reflect.DeepEqual(applied, Filters{FolderID: &folder, MediaKinds: []string{"document"}, Tags: []string{"aluguel"}}) {
		t.Errorf("applied = %+v", applied)
	}
	if !reflect.DeepEqual(used, Filters{Tags: []string{"aluguel"}}) {
		t.Errorf("used = %+v", used)
	}
}

func TestUnderstandSchema(t *testing.T) {
	type schema struct {
		Properties map[string]struct {
			Items struct {
				Enum []string `json:"enum"`
			} `json:"items"`
		} `json:"properties"`
		AdditionalProperties bool `json:"additionalProperties"`
	}
	var full, bare schema
	if err := json.Unmarshal(understandSchema([]string{"legal"}, []string{"aluguel"}), &full); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(full.Properties["media_kinds"].Items.Enum, MediaKinds) || full.AdditionalProperties ||
		!slices.Equal(full.Properties["categories"].Items.Enum, []string{"legal"}) ||
		!slices.Equal(full.Properties["tags"].Items.Enum, []string{"aluguel"}) {
		t.Errorf("schema = %+v", full)
	}
	if err := json.Unmarshal(understandSchema(nil, nil), &bare); err != nil {
		t.Fatal(err)
	}
	if _, ok := bare.Properties["categories"]; ok {
		t.Error("no categories known: the property must be left out")
	}
	if _, ok := bare.Properties["tags"]; ok {
		t.Error("no tags known: the property must be left out")
	}
}
```

`server/internal/search/understand_test.go`:

```go
package search_test

// switchAI turns query understanding on or off, counts chat calls and can hold each one until its deadline.
type switchAI struct {
	search.AI
	on    bool
	stall bool
	chats atomic.Int32
}

func (s *switchAI) QueryUnderstandingEnabled() bool { return s.on }

func (s *switchAI) Chat(ctx context.Context, role ai.Role, req ai.ChatRequest) (ai.ChatResponse, error) {
	s.chats.Add(1)
	if s.stall {
		<-ctx.Done()
		return ai.ChatResponse{}, ctx.Err()
	}
	return s.AI.Chat(ctx, role, req)
}

func (w *world) withAI(a search.AI, opts search.Options) *search.Service {
	return search.New(search.Deps{Qdrant: w.Qdrant, Index: index.NewCatalog(w.Store.Queries(), w.Prefix, nil), AI: a,
		Files: w.files, Queries: w.Store.Queries(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, opts)
}

func TestUnderstandingAppliesInferredFilters(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	photo := w.add(t, indextest.CorpusFile{Name: "praia.jpg", MediaKind: "image", Texts: []string{"ferias na praia"}})
	w.add(t, indextest.CorpusFile{Name: "praia.txt", Texts: []string{"ferias na praia"}})
	w.Fake.Script("only-images", `{"media_kinds":["image"]}`)
	res, err := w.withAI(&switchAI{AI: w.AI, on: true}, search.Options{}).Search(ctx, w.user,
		search.Request{Query: "ferias praia FAKE:only-images"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids(res.Hits), []uuid.UUID{photo}) || !slices.Equal(res.Inferred.MediaKinds, []string{"image"}) ||
		!slices.Equal(res.Applied.MediaKinds, []string{"image"}) {
		t.Errorf("hits %v, inferred %+v, applied %+v", ids(res.Hits), res.Inferred, res.Applied)
	}
	if _, ok := res.Timings["understand"]; !ok {
		t.Errorf("timings = %v", res.Timings)
	}
}

func TestUnderstandingYieldsToExplicitFiltersAndSwitches(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	doc := w.add(t, indextest.CorpusFile{Name: "praia.txt", Texts: []string{"ferias na praia"}})
	w.Fake.Script("only-images", `{"media_kinds":["image"]}`)
	on := &switchAI{AI: w.AI, on: true}
	res, err := w.withAI(on, search.Options{}).Search(ctx, w.user, search.Request{Query: "ferias praia FAKE:only-images",
		Filters: search.Filters{MediaKinds: []string{"document"}}})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{doc}) || len(res.Inferred.MediaKinds) != 0 {
		t.Errorf("explicit filter: hits %v, inferred %+v, %v", ids(res.Hits), res.Inferred, err)
	}
	res, err = w.withAI(on, search.Options{}).Search(ctx, w.user, search.Request{Query: "ferias praia FAKE:only-images", SkipUnderstanding: true})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{doc}) || len(res.Inferred.MediaKinds) != 0 || on.chats.Load() != 1 {
		t.Errorf("skipped: hits %v, inferred %+v, %d chats, %v", ids(res.Hits), res.Inferred, on.chats.Load(), err)
	}
	off := &switchAI{AI: w.AI}
	if _, err := w.withAI(off, search.Options{}).Search(ctx, w.user, search.Request{Query: "ferias praia"}); err != nil || off.chats.Load() != 0 {
		t.Errorf("switch off: %d chat calls, %v", off.chats.Load(), err)
	}
}

func TestUnderstandingDeadline(t *testing.T) {
	w := newWorld(t, search.Options{})
	doc := w.add(t, indextest.CorpusFile{Name: "praia.txt", Texts: []string{"ferias na praia"}})
	slow := &switchAI{AI: w.AI, on: true, stall: true}
	start := time.Now()
	res, err := w.withAI(slow, search.Options{UnderstandTimeout: 200 * time.Millisecond}).Search(context.Background(), w.user,
		search.Request{Query: "ferias praia"})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{doc}) || len(res.Degraded) != 0 {
		t.Errorf("hits %v, degraded %+v, %v; a late answer is simply ignored", ids(res.Hits), res.Degraded, err)
	}
	if d := time.Since(start); d > 2*time.Second || slow.chats.Load() != 1 {
		t.Errorf("a stalled chat held the search for %v (%d calls)", d, slow.chats.Load())
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/search/ -run 'Understand|Merge'`
Expected: FAIL de compilação (`parseUnderstanding` e `Deps.Taxonomy` não existem).

- [ ] **Step 3: Implement `understand.go` and run it in parallel**

O prompt de sistema (o `%s` é a data de hoje em `2006-01-02`):

```go
const understandPrompt = `You turn a search query over a personal file library into filters.
Today is %s. Fill a field only when the query states it plainly:
- media_kinds: the kinds of file asked for ("photos" is image, "videos" is video, "spreadsheets" is data).
- categories and tags: only values from the lists in the schema.
- date_from and date_to (YYYY-MM-DD, date_to exclusive) for a period such as "in 2023" or "last month";
  date_field is captured_at when the query is about when a photo or video was taken, otherwise created_at.
Leave everything else out. Never guess.`
```

O esquema tem as propriedades `media_kinds`, `categories` e `tags` (arrays de strings com `enum`), `date_field` (`enum`), `date_from` e `date_to` (strings). As tags são comparadas por `lexical.Fold` e devolvidas na grafia conhecida. Uma resposta com `JSON` vazio ou inválido não infere nada.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test -count=1 -race ./internal/search/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(search): infer filters from the query within a deadline"
```

---

### Task 18: Sugestão por nome e arquivos parecidos

**Files:**
- Create: `server/internal/store/migrations/00051_suggest.sql`, `server/internal/store/queries/search.sql`
- Create (gerado): `server/internal/store/db/search.sql.go`
- Create: `server/internal/search/suggest.go`, `server/internal/search/similar.go`
- Test: `server/internal/search/suggest_test.go`, `server/internal/search/similar_test.go`

**Interfaces:**
- Consumes: `Files.AccessibleSpaces`, `Files.Authorize`, `Files.Hydrate`, `files.AccessRead` (P02); `indextest.NewNodeTable` (Task 7); a recuperação, o rerank, o corte, os avisos e o modo estrito de `Service` (Tasks 15 e 16); `index.VectorCard`, `index.VectorLex` (Task 5); `fakeFiles`, `world`, `ids`, `hasCode` (testes da Task 15).
- Produces:
  - Consultas: `SuggestFilesBySubstring(ctx, {SpaceIds []uuid.UUID, Pattern string, MaxRows int32}) ([]uuid.UUID, error)` e `SuggestFilesBySimilarity(ctx, {SpaceIds, Query string, MaxRows}) ([]uuid.UUID, error)`; a função SQL `sfm_fold(text)`.
  ```go
  package search

  // Suggest returns up to limit files whose names contain q, accents and case ignored, names that start
  // with q first; when there are fewer, the closest names by trigram word similarity complete the list
  // (small typos). %, _ and \ in q are literal. apperr.Invalid "query_empty" for a blank q.
  func (s *Service) Suggest(ctx context.Context, p auth.Principal, q string, limit int) ([]files.FileView, error)

  // Similar returns files like nodeID (spec §13.5): the neighbours of its stored card vector in the files
  // collection, in the spaces the caller reads and outside the trash, reranked with its card text as the
  // query and cut off like Search. Without a stored card vector it uses the card's sparse vector, with
  // embed_unavailable (sparse-only target) or dense_incomplete. The hits carry no matches.
  // apperr.NotFound when the caller cannot read the file; a file not yet indexed has no similar files.
  func (s *Service) Similar(ctx context.Context, p auth.Principal, nodeID uuid.UUID, limit int) (Result, error)
  ```

- [ ] **Step 1: Write the failing tests**

`server/internal/search/suggest_test.go`:

```go
package search_test

type suggestFixture struct {
	svc   *search.Service
	files *fakeFiles
	user  auth.Principal
	nodes *indextest.NodeTable
	space uuid.UUID
	root  uuid.UUID
}

func newSuggestFixture(t *testing.T) *suggestFixture {
	t.Helper()
	nt := indextest.NewNodeTable(t)
	space := uuid.New()
	user := auth.Principal{UserID: uuid.New(), Role: auth.RoleUser}
	ff := &fakeFiles{spaces: map[uuid.UUID][]uuid.UUID{user.UserID: {space}}, nodes: map[uuid.UUID]uuid.UUID{}, hidden: map[uuid.UUID]bool{}}
	svc := search.New(search.Deps{Files: ff, Queries: nt.Queries(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, search.Options{})
	return &suggestFixture{svc: svc, files: ff, user: user, nodes: nt, space: space, root: nt.Folder(t, space, uuid.Nil, "")}
}

func (f *suggestFixture) add(t *testing.T, name string) uuid.UUID {
	id := f.nodes.File(t, f.space, f.root, name)
	f.files.nodes[id] = f.space
	return id
}

func viewIDs(vs []files.FileView) []uuid.UUID {
	var out []uuid.UUID
	for _, v := range vs {
		out = append(out, v.ID)
	}
	return out
}

func TestSuggest(t *testing.T) {
	ctx := context.Background()
	f := newSuggestFixture(t)
	relatorio := f.add(t, "Relatório Fiscal 2023.pdf")
	notas := f.add(t, "notas da reunião.md")
	antigo := f.add(t, "2023 relatorio antigo.txt")
	contrato := f.add(t, "contrato-aluguel.pdf")
	f.nodes.Trash(t, f.add(t, "relatorio-lixo.pdf"))
	other := uuid.New()
	f.nodes.File(t, other, f.nodes.Folder(t, other, uuid.Nil, ""), "relatorio alheio.pdf")

	got, err := f.svc.Suggest(ctx, f.user, "RELATORIO", 8)
	if err != nil || !slices.Equal(viewIDs(got), []uuid.UUID{relatorio, antigo}) {
		t.Errorf("RELATORIO = %v, %v; want the prefix match first, nothing trashed or from another space", viewIDs(got), err)
	}
	for q, want := range map[string]uuid.UUID{"reuniao": notas, "aluguell": contrato, "fiscall": relatorio} {
		if got, err := f.svc.Suggest(ctx, f.user, q, 8); err != nil || len(got) == 0 || got[0].ID != want {
			t.Errorf("%q = %v, %v; want %s first", q, viewIDs(got), err, want)
		}
	}
	if got, _ := f.svc.Suggest(ctx, f.user, "relatorio", 1); len(got) != 1 {
		t.Errorf("limit 1 = %v", viewIDs(got))
	}
	var ae *apperr.Error
	if _, err := f.svc.Suggest(ctx, f.user, "   ", 8); !errors.As(err, &ae) || ae.Code != "query_empty" {
		t.Errorf("blank query: %v", err)
	}
}

func TestSuggestEscapesWildcards(t *testing.T) {
	ctx := context.Background()
	f := newSuggestFixture(t)
	pct := f.add(t, "100%_real.txt")
	img := f.add(t, "IMG_2034.jpg")
	f.add(t, "IMGX2034.jpg")
	f.add(t, "notas.txt")
	if got, _ := f.svc.Suggest(ctx, f.user, "%", 8); !slices.Equal(viewIDs(got), []uuid.UUID{pct}) {
		t.Errorf("%% = %v; want only the name that has a %%", viewIDs(got))
	}
	if got, _ := f.svc.Suggest(ctx, f.user, "_", 8); !slices.Equal(viewIDs(got), []uuid.UUID{img, pct}) {
		t.Errorf("_ = %v; want only the names that have an underscore", viewIDs(got))
	}
	if got, _ := f.svc.Suggest(ctx, f.user, `\`, 8); len(got) != 0 {
		t.Errorf(`\ = %v; no name has a backslash`, viewIDs(got))
	}
	if got, _ := f.svc.Suggest(ctx, f.user, "img_2034", 8); len(got) == 0 || got[0].ID != img {
		t.Errorf("img_2034 = %v", viewIDs(got))
	}
}
```

`server/internal/search/similar_test.go`:

```go
package search_test

func TestSimilar(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	recipe := func(name, text string, space uuid.UUID, noDense bool) uuid.UUID {
		return w.add(t, indextest.CorpusFile{Space: space, Name: name, Category: "receitas", Tags: []string{"bolo"},
			Texts: []string{text}, NoDense: noDense})
	}
	cenoura := recipe("receita-bolo-cenoura.txt", "bolo de cenoura com chocolate", uuid.Nil, false)
	laranja := recipe("receita-bolo-laranja.txt", "bolo de laranja", uuid.Nil, false)
	contrato := w.add(t, indextest.CorpusFile{Name: "contrato.pdf", Texts: []string{"reajuste anual"}})
	alheio := recipe("receita-bolo-milho.txt", "bolo de milho", w.OtherSpace, false)

	res, err := w.svc.Similar(ctx, w.user, cenoura, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := ids(res.Hits)
	if !slices.Equal(got, []uuid.UUID{laranja}) || len(res.Hits[0].Matches) != 0 || res.Hits[0].File.ID != laranja {
		t.Errorf("similar to cenoura = %v; want laranja only (not itself, not %s below the cut-off, not %s of another space)",
			got, contrato, alheio)
	}
	fresh := recipe("receita-bolo-fuba.txt", "bolo de fuba", uuid.Nil, true)
	res, err = w.svc.Similar(ctx, w.user, fresh, 10)
	if err != nil || !hasCode(res.Degraded, search.DegradedDense) || !slices.Contains(ids(res.Hits), cenoura) {
		t.Errorf("without a card vector yet: %v, %+v, %v", ids(res.Hits), res.Degraded, err)
	}
	var ae *apperr.Error
	if _, err := w.svc.Similar(ctx, w.user, alheio, 10); !errors.As(err, &ae) || ae.Kind != apperr.NotFound {
		t.Errorf("a file of another space: %v", err)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/search/ -run 'Suggest|Similar'`
Expected: FAIL de compilação (`Suggest` e `Similar` não existem).

- [ ] **Step 3: Criar a migração e as consultas**

`server/internal/store/migrations/00051_suggest.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE EXTENSION IF NOT EXISTS unaccent;

-- unaccent(regdictionary, text) is only STABLE, so an index cannot use it. This wrapper pins the
-- dictionary and its schema, which makes the result depend on nothing but the argument.
CREATE FUNCTION sfm_fold(text) RETURNS text
    LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT
    RETURN lower(public.unaccent('public.unaccent'::regdictionary, $1));

CREATE INDEX nodes_name_fold_trgm_idx ON nodes USING gin (sfm_fold(name) gin_trgm_ops);

-- +goose Down
DROP INDEX nodes_name_fold_trgm_idx;
DROP FUNCTION sfm_fold(text);
```

O `Down` não remove as extensões: outro objeto pode depender delas.

`server/internal/store/queries/search.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- Names that contain the text, accents and case ignored; names that start with it come first.
-- pattern is the text with \, % and _ escaped by the caller.
-- name: SuggestFilesBySubstring :many
SELECT n.id
FROM nodes n
WHERE n.space_id = ANY(sqlc.arg(space_ids)::uuid[])
  AND n.kind = 'file'
  AND n.trashed_at IS NULL
  AND sfm_fold(n.name) LIKE '%' || sfm_fold(sqlc.arg(pattern)::text) || '%'
ORDER BY (sfm_fold(n.name) LIKE sfm_fold(sqlc.arg(pattern)::text) || '%') DESC, length(n.name), n.name
LIMIT sqlc.arg(max_rows);

-- The closest names by trigram word similarity (pg_trgm.word_similarity_threshold, 0.6 by default).
-- name: SuggestFilesBySimilarity :many
SELECT n.id
FROM nodes n
WHERE n.space_id = ANY(sqlc.arg(space_ids)::uuid[])
  AND n.kind = 'file'
  AND n.trashed_at IS NULL
  AND sfm_fold(sqlc.arg(query)::text) <% sfm_fold(n.name)
ORDER BY word_similarity(sfm_fold(sqlc.arg(query)::text), sfm_fold(n.name)) DESC, length(n.name), n.name
LIMIT sqlc.arg(max_rows);
```

Rode `make server-generate`. A sugestão só olha o próprio arquivo: um arquivo dentro de uma pasta na lixeira ainda aparece até a lixeira ser esvaziada, e o `Hydrate` decide o que o usuário vê.

- [ ] **Step 4: Implement `suggest.go` and `similar.go`**

`Suggest`: `strings.TrimSpace`; espaços legíveis (`AccessibleSpaces`); `pattern` troca `\` por `\\`, depois `%` por `\%` e `_` por `\_`; a consulta por substring pede `limit`; se vierem menos, a por semelhança pede `limit` e completa a lista sem repetir; `Hydrate` na ordem final. Um texto sem letra nem dígito não tem trigramas e não acha nada por semelhança, o que impede `%` de listar tudo.

`Similar`, na ordem:

```
Files.Authorize(p, node, files.AccessRead)                       // NotFound passes through
view := Index.View; !view.Ready -> 503 index_unavailable
pt := Get(view.FilesAlias, id node, payload card_text, vectors card and lex); no point -> empty Result
card vector  -> Query{Query: NewQueryDense(card), Using: "card"}
no card      -> Query{Query: NewQuerySparse(stored lex)}; notice embed_unavailable when view.Model.ID is uuid.Nil,
                else dense_incomplete with view.Coverage
filter: the readable spaces, trashed = false, MustNot qdrant.NewHasID(node); Limit: candidates; payload node_id, card_text
rerank: query = the file's card_text, docs = the candidates' card_text; cut-off as in Search;
        failure -> fusion order, rerank_unavailable
Hydrate the best `limit` (default 10, at most 50) in order; strict mode and timings as in Search
```

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -count=1 -race ./internal/search/`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(search): add name suggestions with trigrams and similar files"
```

---

### Task 19: Rotas de busca no contrato e no `httpapi`

**Files:**
- Modify: `api/openapi.yaml` (a etiqueta `search`, três caminhos e sete schemas)
- Create (gerado): mudanças em `server/internal/httpapi/gen/api.gen.go`
- Create: `server/internal/search/api.go`, `server/internal/search/api_test.go`
- Create: `server/internal/httpapi/search.go`, `server/internal/httpapi/search_convert.go`, `server/internal/httpapi/search_convert_test.go` (pacote interno), `server/internal/httpapi/search_test.go`
- Modify: o arquivo de `httpapi` com `type API struct` e `type Deps struct` (V-item 9)
- Modify: `server/internal/httpapi/gen/spec_test.go` (P01; `TestOperationTagsAreDeclared`)

**Interfaces:**
- Consumes: `auth.Require` (P02); `apperr` (P02); `files.FileView` e `toFile(files.FileView) gen.File`, a conversão única do schema `File` (P02 parte A); `newTestEnv`, `(*testEnv).setup`, `checked`, `call`, `decode` e `assertMatchesContract` (testes do `httpapi`, P01 e P02 parte A); `Service.Search`, `Suggest`, `Similar`, `Filters`, `Result` (Tasks 15 a 18); `indextest.NewCorpus` (Task 15).
- Produces:
  ```go
  package search

  // FiltersFromAPI converts the contract's SearchFilters into Filters, trimming strings and
  // validating values: known media kinds, non-empty categories, tags and MIME types, a known date field
  // and from before to. apperr.Invalid "filters_invalid" otherwise. P07 uses it for questions.
  func FiltersFromAPI(f gen.SearchFilters) (Filters, error)

  // FiltersToAPI is the reverse; empty fields are left out.
  func FiltersToAPI(f Filters) gen.SearchFilters
  ```
  ```go
  package httpapi

  // Deps gains:
  //	Search *search.Service // nil: the search routes answer 503 search_unavailable

  // Search serves searchFiles, suggestFiles and listSimilarFiles. Files are converted with toFile.
  type Search struct {
  	Service *search.Service
  }

  func (h Search) SearchFiles(ctx context.Context, req gen.SearchFilesRequestObject) (gen.SearchFilesResponseObject, error)
  func (h Search) SuggestFiles(ctx context.Context, req gen.SuggestFilesRequestObject) (gen.SuggestFilesResponseObject, error)
  func (h Search) ListSimilarFiles(ctx context.Context, req gen.ListSimilarFilesRequestObject) (gen.ListSimilarFilesResponseObject, error)

  // searchResponse converts a result. Lists are never null, timings are whole milliseconds and an
  // empty NextCursor is null.
  func searchResponse(res search.Result, file func(files.FileView) gen.File) gen.SearchResponse
  ```
  Nomes gerados (verificados com oapi-codegen 2.9.0, ver "Fatos verificados"): `gen.SearchFilters{Categories *[]string; Date *SearchDateRange; FolderId *openapi_types.UUID; HasNotes *bool; Language *string; MediaKinds *[]SearchFiltersMediaKinds; Mime *[]string; Tags *[]string}`, `gen.SearchDateRange{Field SearchDateRangeField; From, To *time.Time}`, `gen.SearchRequest{Cursor *string; Filters *SearchFilters; Limit *int; Query string; SpaceIds *[]openapi_types.UUID; Understand *bool}`, `gen.SearchResponse{AppliedFilters SearchFilters; Degraded []Degraded; Hits []SearchHit; InferredFilters SearchFilters; NextCursor *string; TimingsMs map[string]int64}`, `gen.SearchHit{File File; Matches []SearchMatch; Score float64}`, `gen.SearchMatch{ChunkId openapi_types.UUID; Kind SearchMatchKind; Locator Locator; Score float64; Text string}`, `gen.Degraded{Code DegradedCode; Coverage *float64}`, `gen.SuggestFilesParams{Q string; Limit *int}`, `gen.ListSimilarFilesParams{Limit *int}`, e as respostas `gen.SearchFiles200JSONResponse`, `gen.SuggestFiles200JSONResponse` (de `FilePage`) e `gen.ListSimilarFiles200JSONResponse`.

- [ ] **Step 1: Acrescentar o contrato**

Em `api/openapi.yaml`, na lista `tags` do topo (a do P02 parte A, Task 1), declare a etiqueta que as três operações usam:

```yaml
  - name: search
    description: Semantic search, suggestions by name and similar files.
```

Sob `paths:`:

```yaml
  /v1/search:
    post:
      tags: [search]
      operationId: searchFiles
      summary: Semantic search over the caller's files. Always embeds the query and reranks; degrades with a notice when a role is down.
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/SearchRequest" }
      responses:
        "200":
          description: Files that match, best first, with the passages that matched.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/SearchResponse" }
        "422":
          $ref: "#/components/responses/Problem"
        "503":
          $ref: "#/components/responses/Problem"
        default:
          $ref: "#/components/responses/Problem"
  /v1/suggest:
    get:
      tags: [search]
      operationId: suggestFiles
      summary: Instant suggestions by file name. Accents and case are ignored and small typos tolerated.
      parameters:
        - name: q
          in: query
          required: true
          schema: { type: string, minLength: 1, maxLength: 200 }
        - name: limit
          in: query
          required: false
          schema: { type: integer, minimum: 1, maximum: 20, default: 8 }
      responses:
        "200":
          description: Files whose names match, names that start with the text first. next_cursor is always null.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/FilePage" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/files/{id}/similar:
    get:
      tags: [search]
      operationId: listSimilarFiles
      summary: Files similar to this one, by the stored card vector, reranked with the card text.
      parameters:
        - name: id
          in: path
          required: true
          schema: { type: string, format: uuid }
        - name: limit
          in: query
          required: false
          schema: { type: integer, minimum: 1, maximum: 50, default: 10 }
      responses:
        "200":
          description: Similar files, best first.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/SearchResponse" }
        "404":
          $ref: "#/components/responses/Problem"
        "503":
          $ref: "#/components/responses/Problem"
        default:
          $ref: "#/components/responses/Problem"
```

Sob `components.schemas:`:

```yaml
    SearchDateRange:
      type: object
      required: [field]
      properties:
        field: { type: string, enum: [created_at, updated_at, captured_at] }
        from: { type: string, format: date-time }
        to: { type: string, format: date-time }
    SearchFilters:
      type: object
      properties:
        folder_id:
          type: string
          format: uuid
          description: Only files inside this folder, at any depth.
        media_kinds:
          type: array
          maxItems: 8
          items: { type: string, enum: [document, image, audio, video, archive, code, data, other] }
        categories:
          type: array
          maxItems: 20
          items: { type: string, minLength: 1, maxLength: 64 }
        tags:
          type: array
          maxItems: 20
          items: { type: string, minLength: 1, maxLength: 100 }
        mime:
          type: array
          maxItems: 20
          items: { type: string, minLength: 1, maxLength: 255 }
        language: { type: string, minLength: 2, maxLength: 35 }
        has_notes: { type: boolean }
        date: { $ref: "#/components/schemas/SearchDateRange" }
    SearchRequest:
      type: object
      required: [query]
      properties:
        query: { type: string, minLength: 1, maxLength: 1000 }
        space_ids:
          type: array
          maxItems: 50
          description: Spaces to search. Omitted or empty means every space the caller can read.
          items: { type: string, format: uuid }
        filters: { $ref: "#/components/schemas/SearchFilters" }
        understand:
          type: boolean
          default: true
          description: Let the server infer filters from the query. Send false after the user removes an inferred filter.
        limit: { type: integer, minimum: 1, maximum: 50, default: 20 }
        cursor:
          type: string
          maxLength: 512
          description: next_cursor of the previous page. The other fields are ignored when it is present.
    SearchMatch:
      type: object
      required: [chunk_id, kind, text, locator, score]
      properties:
        chunk_id: { type: string, format: uuid }
        kind: { type: string, enum: [card, content, transcript, visual, note] }
        text: { type: string }
        locator: { $ref: "#/components/schemas/Locator" }
        score: { type: number, format: double }
    SearchHit:
      type: object
      required: [file, score, matches]
      properties:
        file: { $ref: "#/components/schemas/File" }
        score: { type: number, format: double }
        matches:
          type: array
          maxItems: 3
          items: { $ref: "#/components/schemas/SearchMatch" }
    Degraded:
      type: object
      required: [code]
      properties:
        code: { type: string, enum: [rerank_unavailable, embed_unavailable, reindexing, dense_incomplete] }
        coverage:
          type: number
          format: double
          minimum: 0
          maximum: 1
          description: Fraction of points that have a dense vector. Only with dense_incomplete.
    SearchResponse:
      type: object
      required: [hits, applied_filters, inferred_filters, degraded, timings_ms, next_cursor]
      properties:
        hits:
          type: array
          items: { $ref: "#/components/schemas/SearchHit" }
        applied_filters: { $ref: "#/components/schemas/SearchFilters" }
        inferred_filters: { $ref: "#/components/schemas/SearchFilters" }
        degraded:
          type: array
          items: { $ref: "#/components/schemas/Degraded" }
        timings_ms:
          type: object
          additionalProperties: { type: integer, format: int64 }
        next_cursor: { type: string, nullable: true }
```

Rode `make server-generate`. Expected: os nomes listados em Interfaces aparecem em `gen/api.gen.go`; a compilação de `httpapi` quebra até o Step 5, porque `API` ainda não implementa as três operações.

- [ ] **Step 2: Write the failing tests**

`server/internal/search/api_test.go`:

```go
package search_test

func TestFiltersFromAPI(t *testing.T) {
	folder := uuid.New()
	from, to := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	kinds := []gen.SearchFiltersMediaKinds{gen.SearchFiltersMediaKinds("image"), gen.SearchFiltersMediaKinds("video")}
	got, err := search.FiltersFromAPI(gen.SearchFilters{
		FolderId: &folder, MediaKinds: &kinds, Categories: &[]string{"legal"}, Tags: &[]string{" aluguel "},
		Mime: &[]string{"application/pdf"}, Language: ptr("pt-BR"), HasNotes: ptr(true),
		Date: &gen.SearchDateRange{Field: gen.SearchDateRangeField("captured_at"), From: &from, To: &to},
	})
	want := search.Filters{FolderID: &folder, MediaKinds: []string{"image", "video"}, Categories: []string{"legal"},
		Tags: []string{"aluguel"}, MIME: []string{"application/pdf"}, Language: "pt-BR", HasNotes: ptr(true),
		Date: &search.DateRange{Field: "captured_at", From: &from, To: &to}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("FiltersFromAPI = %+v, %v", got, err)
	}
	if back, err := search.FiltersFromAPI(search.FiltersToAPI(want)); err != nil || !reflect.DeepEqual(back, want) {
		t.Errorf("round trip = %+v, %v", back, err)
	}
	if got, err := search.FiltersFromAPI(gen.SearchFilters{}); err != nil || !reflect.DeepEqual(got, search.Filters{}) {
		t.Errorf("empty filters = %+v, %v", got, err)
	}
	if api := search.FiltersToAPI(search.Filters{}); !reflect.DeepEqual(api, gen.SearchFilters{}) {
		t.Errorf("FiltersToAPI of nothing = %+v", api)
	}
	bad := []gen.SearchFilters{
		{MediaKinds: &[]gen.SearchFiltersMediaKinds{"hologram"}},
		{Tags: &[]string{"  "}},
		{Date: &gen.SearchDateRange{Field: "deleted_at", From: &from}},
		{Date: &gen.SearchDateRange{Field: "created_at", From: &to, To: &from}},
	}
	for i, f := range bad {
		var ae *apperr.Error
		if _, err := search.FiltersFromAPI(f); !errors.As(err, &ae) || ae.Kind != apperr.Invalid || ae.Code != "filters_invalid" {
			t.Errorf("case %d: %v", i, err)
		}
	}
}
```

Acrescente a `server/internal/httpapi/gen/spec_test.go` (P01, com `loadContract`, que lê `api/openapi.yaml` do disco):

```go
// Every tag an operation uses is declared in the top-level tag list.
func TestOperationTagsAreDeclared(t *testing.T) {
	spec := loadContract(t)
	declared := map[string]bool{}
	for _, tag := range spec.Tags {
		declared[tag.Name] = true
	}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			for _, tag := range op.Tags {
				if !declared[tag] {
					t.Errorf("%s %s uses the tag %q, missing from the top-level tags", method, path, tag)
				}
			}
		}
	}
}
```

`server/internal/httpapi/search_convert_test.go`:

```go
package httpapi

func TestSearchResponseConversion(t *testing.T) {
	coverage, page := 0.5, 3
	node, chunk := uuid.New(), uuid.New()
	res := search.Result{
		Hits: []search.Hit{{NodeID: node, Score: 0.9, File: files.FileView{ID: node},
			Matches: []search.Match{{ChunkID: chunk, Kind: "content", Text: "reajuste", Locator: pipeline.Locator{Page: &page}, Score: 0.9}}}},
		Applied:  search.Filters{Tags: []string{"aluguel"}},
		Degraded: []search.Degraded{{Code: search.DegradedDense, Coverage: &coverage}},
		Timings:  map[string]time.Duration{"total": 12500 * time.Microsecond},
	}
	b, err := json.Marshal(searchResponse(res, func(v files.FileView) gen.File { return gen.File{Id: v.ID} }))
	if err != nil {
		t.Fatal(err)
	}
	const prefix = `{"applied_filters":{"tags":["aluguel"]},"degraded":[{"code":"dense_incomplete","coverage":0.5}],"hits":[{"file":{`
	if !strings.HasPrefix(string(b), prefix) {
		t.Errorf("json = %s", b)
	}
	for _, part := range []string{
		fmt.Sprintf(`"id":"%s"`, node),
		fmt.Sprintf(`"matches":[{"chunk_id":"%s","kind":"content","locator":{"page":3},"score":0.9,"text":"reajuste"}]`, chunk),
		`"inferred_filters":{}`, `"next_cursor":null`, `"timings_ms":{"total":12}`,
	} {
		if !strings.Contains(string(b), part) {
			t.Errorf("json lacks %s: %s", part, b)
		}
	}
	empty, _ := json.Marshal(searchResponse(search.Result{}, nil))
	if string(empty) != `{"applied_filters":{},"degraded":[],"hits":[],"inferred_filters":{},"next_cursor":null,"timings_ms":{}}` {
		t.Errorf("empty result = %s", empty)
	}
}
```

`server/internal/httpapi/search_test.go`:

```go
package httpapi_test

// searchFiles stands in for *files.Service: every user reads the corpus space, no file can be authorized
// and Hydrate shows nothing, so the responses carry no File (P02 tests the File schema).
type searchFiles struct{ space uuid.UUID }

func (f searchFiles) AccessibleSpaces(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return []uuid.UUID{f.space}, nil
}
func (searchFiles) Authorize(context.Context, auth.Principal, uuid.UUID, files.Access) (files.Node, error) {
	return files.Node{}, apperr.New(apperr.NotFound, "not_found", "no such file")
}
func (searchFiles) TopTags(context.Context, uuid.UUID, int) ([]string, error) { return nil, nil }
func (searchFiles) Hydrate(context.Context, auth.Principal, []uuid.UUID) ([]files.FileView, error) {
	return nil, nil
}

func newSearchEnv(t *testing.T) (*testEnv, string) {
	t.Helper()
	c := indextest.NewCorpus(t)
	c.Add(t, indextest.CorpusFile{Name: "contrato.pdf", Texts: []string{"reajuste anual"}})
	svc := search.New(search.Deps{Qdrant: c.Qdrant, Index: c.Catalog, AI: c.AI, Files: searchFiles{space: c.Space},
		Queries: c.Store.Queries(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, search.Options{})
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Search = svc })
	return e, e.setup().AccessToken
}

func TestSearchRoutesMatchTheContract(t *testing.T) {
	e, token := newSearchEnv(t)
	res := decode[gen.SearchResponse](t, e.checked("POST", "/v1/search", token, map[string]any{
		"query": "reajuste", "filters": map[string]any{"media_kinds": []string{"document"}}}), http.StatusOK)
	if res.NextCursor != nil || res.Hits == nil || res.AppliedFilters.MediaKinds == nil || res.Degraded == nil {
		t.Errorf("search = %+v", res)
	}
	if _, ok := res.TimingsMs["total"]; !ok {
		t.Errorf("timings = %v", res.TimingsMs)
	}
	page := decode[gen.FilePage](t, e.checked("GET", "/v1/suggest?q=contrato", token, nil), http.StatusOK)
	if page.Items == nil || page.NextCursor != nil {
		t.Errorf("suggest = %+v", page)
	}
	if rec := e.checked("GET", "/v1/files/"+uuid.NewString()+"/similar", token, nil); rec.Code != http.StatusNotFound {
		t.Errorf("similar to an unknown file: %d %s", rec.Code, rec.Body)
	}
	rec := e.checked("POST", "/v1/search", token, map[string]any{"query": "x", "filters": map[string]any{"media_kinds": []string{"hologram"}}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "filters_invalid") {
		t.Errorf("bad filter: %d %s", rec.Code, rec.Body)
	}
	if rec := e.call("POST", "/v1/search", "", map[string]any{"query": "x"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", rec.Code)
	}
}

func TestSearchRoutesWithoutAService(t *testing.T) {
	e := newTestEnv(t)
	if rec := e.checked("POST", "/v1/search", e.setup().AccessToken, map[string]any{"query": "x"}); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("search without a service: %d %s", rec.Code, rec.Body)
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `cd server && go test ./internal/search/ ./internal/httpapi/...`
Expected: FAIL de compilação (`search.FiltersFromAPI`, `Deps.Search` e as três operações de `API` não existem). `TestOperationTagsAreDeclared` já passa, porque o Step 1 declarou `search`; tirando a declaração, ele falha com `uses the tag "search", missing from the top-level tags`.

- [ ] **Step 4: Implement `api.go`**

Conforme as interfaces: `FiltersFromAPI` copia cada campo presente, aplica `strings.TrimSpace` aos textos, confere `MediaKinds` contra `search.MediaKinds` e `Date.Field` contra os três campos, e exige `From` antes de `To` quando os dois existem. Uma lista presente e vazia vira `nil`.

- [ ] **Step 5: Implement the handlers**

`search.go`: cada handler começa com `auth.Require(ctx)`; com `Service` nil, `apperr.New(apperr.Unavailable, "search_unavailable", "search is not configured")`. `SearchFiles` converte o corpo (`Filters` por `search.FiltersFromAPI` quando presente, `SpaceIds`, `Limit` e `Cursor` desreferenciados, `SkipUnderstanding` = `Understand != nil && !*Understand`). `SuggestFiles` usa `limit` 8 por padrão e devolve `gen.SuggestFiles200JSONResponse{Items: ..., NextCursor: nil}` com `Items` nunca nulo. `ListSimilarFiles` usa `limit` 10 por padrão. `search_convert.go` tem `searchResponse`: `Locator` copiado campo a campo de `pipeline.Locator`, `TimingsMs` em milissegundos inteiros (`d.Milliseconds()`), `Degraded` com `gen.DegradedCode(d.Code)`, `Kind` com `gen.SearchMatchKind(m.Kind)`.

Em `httpapi`: `API` embute `Search`; `NewHandler` preenche `Search{Service: d.Search}`; os handlers chamam `searchResponse(res, toFile)` e convertem as sugestões com `toFile`. O recurso `search` de `features` entra na raiz de composição (Task 22), como o `files` do P02 parte A entra em `Deps.Features`. Em `contract_test.go`, os casos novos são os de `search_test.go`, que já validam cada resposta com `checked`.

- [ ] **Step 6: Run tests to verify they pass**

Run: `cd server && go test -count=1 ./internal/search/ ./internal/httpapi/...`
Expected: `ok` nos pacotes.

- [ ] **Step 7: Commit**

```bash
git add -A
git commit -s -m "feat(api): add search, suggestion and similar-file routes"
```

---

### Task 20: Administração do índice e `sfm admin reindex`

**Files:**
- Modify: `api/openapi.yaml` (a etiqueta `index`, dois caminhos e quatro schemas)
- Create: `server/internal/httpapi/index_admin.go`, `server/internal/httpapi/index_admin_test.go`
- Create: `server/internal/cli/admin_reindex.go`, `server/internal/cli/admin_reindex_test.go` (pacote interno)
- Modify: o arquivo de `httpapi` com `API` e `Deps`; `server/internal/cli/admin.go` (despacho de `reindex`, V-item 11)

**Interfaces:**
- Consumes: `auth.RequireAdmin` (P02); `newTestEnv`, `setup`, `addUser`, `checked`, `decode` (testes do `httpapi`, P02 parte A); `index.Status`, `index.TargetStatus`, `index.Estimate`, `index.ReindexOptions`, `index.RequestReindex`, `(*index.Manager).Status`, `(*index.Manager).RequestReindex` (Task 13); `store.Open`, `store.Migrate`, `pgtest.NewDatabase` (P01).
- Produces:
  ```go
  package httpapi

  // IndexService is what the index admin routes need. *index.Manager satisfies it.
  type IndexService interface {
  	Status(ctx context.Context) (index.Status, error)
  	RequestReindex(ctx context.Context, o index.ReindexOptions) error
  }

  // Deps gains:
  //	Index IndexService // nil: the index admin routes answer 503 index_unavailable

  // IndexAdmin serves getIndexStatus and startReindex, for admins only.
  type IndexAdmin struct{ Index IndexService }

  func (h IndexAdmin) GetIndexStatus(ctx context.Context, req gen.GetIndexStatusRequestObject) (gen.GetIndexStatusResponseObject, error)
  // StartReindex records the request and answers 202 with the status; the worker starts the reindex
  // within one maintenance tick (10 s). 409 reindex_running while a target is being built.
  func (h IndexAdmin) StartReindex(ctx context.Context, req gen.StartReindexRequestObject) (gen.StartReindexResponseObject, error)
  ```
  ```go
  package cli

  // adminReindex is "sfm admin reindex": it takes no arguments, never asks for confirmation and only
  // writes the request to Postgres (index.RequestReindex), so it works whatever the state of Qdrant,
  // also after a backup restore into an empty Qdrant. Exit 0 on success, 2 on any argument, 1 on error.
  func adminReindex(ctx context.Context, st *store.Store, args []string, stdout, stderr io.Writer) int
  ```

- [ ] **Step 1: Acrescentar o contrato**

Em `api/openapi.yaml`, na lista `tags` do topo, declare a etiqueta das duas operações (`TestOperationTagsAreDeclared`, da Task 19, falha sem ela):

```yaml
  - name: index
    description: Administration of the search index and of reindexing.
```

Sob `paths:`:

```yaml
  /v1/admin/index:
    get:
      tags: [index]
      operationId: getIndexStatus
      summary: State of the search index, its targets, coverage and the cost of a full re-embedding. Admins only.
      responses:
        "200":
          description: Index status.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/IndexStatus" }
        default:
          $ref: "#/components/responses/Problem"
  /v1/admin/index/reindex:
    post:
      tags: [index]
      operationId: startReindex
      summary: Build a new index target from Postgres and switch to it when it is complete. Admins only.
      requestBody:
        required: false
        content:
          application/json:
            schema: { $ref: "#/components/schemas/ReindexRequest" }
      responses:
        "202":
          description: The reindex was requested; a worker starts it within seconds.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/IndexStatus" }
        "409":
          $ref: "#/components/responses/Problem"
        default:
          $ref: "#/components/responses/Problem"
```

Sob `components.schemas:`:

```yaml
    IndexEstimate:
      type: object
      required: [points, tokens, calls]
      properties:
        points: { type: integer, format: int64 }
        tokens: { type: integer, format: int64 }
        calls: { type: integer, format: int64 }
    IndexTarget:
      type: object
      required: [id, state, fingerprint, dimension, quantization, coverage, points, dense_points, cursor_lag, filled, dense_blocked, created_at]
      properties:
        id: { type: string, format: uuid }
        state: { type: string, enum: [building, active, retiring] }
        fingerprint: { type: string }
        embed_model:
          type: string
          description: Model family of the target. Absent for a sparse-only target.
        dimension: { type: integer }
        quantization: { type: string, enum: [scalar, binary, none] }
        coverage: { type: number, format: double, minimum: 0, maximum: 1 }
        points: { type: integer, format: int64 }
        dense_points: { type: integer, format: int64 }
        cursor_lag: { type: integer, format: int64 }
        filled: { type: boolean }
        dense_blocked: { type: boolean }
        created_at: { type: string, format: date-time }
        activated_at: { type: string, format: date-time }
    IndexStatus:
      type: object
      required: [state, coverage, targets, estimate]
      properties:
        state: { type: string, enum: [ready, reindexing, backfilling, unavailable] }
        coverage: { type: number, format: double, minimum: 0, maximum: 1 }
        reindex_required:
          type: string
          enum: [embed_model_changed, canary_mismatch, collections_missing]
          description: Present when a reindex is needed and has not started.
        targets:
          type: array
          items: { $ref: "#/components/schemas/IndexTarget" }
        estimate: { $ref: "#/components/schemas/IndexEstimate" }
    ReindexRequest:
      type: object
      properties:
        quantization:
          type: string
          enum: [scalar, binary, none]
          description: Quantization of the new target. Omitted, the active target's (scalar when there is none).
```

Rode `make server-generate`. Expected: `gen.IndexStatus{Coverage float64; Estimate IndexEstimate; ReindexRequired *IndexStatusReindexRequired; State IndexStatusState; Targets []IndexTarget}`, `gen.IndexTarget{ActivatedAt *time.Time; Coverage float64; CreatedAt time.Time; CursorLag int64; DenseBlocked bool; DensePoints int64; Dimension int; EmbedModel *string; Filled bool; Fingerprint string; Id openapi_types.UUID; Points int64; Quantization IndexTargetQuantization; State IndexTargetState}`, `gen.IndexEstimate{Calls, Points, Tokens int64}`, `gen.ReindexRequest{Quantization *ReindexRequestQuantization}`, `gen.GetIndexStatus200JSONResponse` e `gen.StartReindex202JSONResponse`.

- [ ] **Step 2: Write the failing tests**

`server/internal/httpapi/index_admin_test.go`:

```go
package httpapi_test

type fakeIndexAdmin struct {
	status    index.Status
	requested []index.ReindexOptions
	err       error
}

func (f *fakeIndexAdmin) Status(context.Context) (index.Status, error) { return f.status, nil }
func (f *fakeIndexAdmin) RequestReindex(_ context.Context, o index.ReindexOptions) error {
	if f.err != nil {
		return f.err
	}
	f.requested = append(f.requested, o)
	return nil
}

func TestIndexAdminRoutes(t *testing.T) {
	created := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	fake := &fakeIndexAdmin{status: index.Status{State: "backfilling", Coverage: 0.5,
		Targets: []index.TargetStatus{
			{Target: index.Target{ID: uuid.New(), State: index.StateActive, Fingerprint: "ab12", Quantization: "scalar",
				Model: index.Model{ID: uuid.New(), Family: "fake-embed", Dimension: 64}, PointsTotal: 4, PointsDense: 2,
				Filled: true, CreatedAt: created, ActivatedAt: created}, Coverage: 0.5, CursorLag: 3},
			{Target: index.Target{ID: uuid.New(), State: index.StateBuilding, Fingerprint: "cd34", Quantization: "binary",
				CreatedAt: created, ActivatedAt: created}},
		},
		Estimate: index.Estimate{Points: 4, Tokens: 40, Calls: 1}}}
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Index = fake })
	admin := e.setup()

	st := decode[gen.IndexStatus](t, e.checked("GET", "/v1/admin/index", admin.AccessToken, nil), http.StatusOK)
	if st.State != "backfilling" || st.Coverage != 0.5 || st.ReindexRequired != nil || st.Estimate.Calls != 1 || len(st.Targets) != 2 {
		t.Fatalf("status = %+v", st)
	}
	active, building := st.Targets[0], st.Targets[1]
	if active.EmbedModel == nil || *active.EmbedModel != "fake-embed" || active.Dimension != 64 || active.DensePoints != 2 ||
		active.CursorLag != 3 || active.ActivatedAt == nil || !active.Filled {
		t.Errorf("active target = %+v", active)
	}
	if building.EmbedModel != nil || building.ActivatedAt != nil || building.Quantization != "binary" {
		t.Errorf("sparse-only building target = %+v", building)
	}

	decode[gen.IndexStatus](t, e.checked("POST", "/v1/admin/index/reindex", admin.AccessToken, map[string]any{"quantization": "binary"}), http.StatusAccepted)
	decode[gen.IndexStatus](t, e.checked("POST", "/v1/admin/index/reindex", admin.AccessToken, nil), http.StatusAccepted)
	if len(fake.requested) != 2 || fake.requested[0].Quantization != "binary" || fake.requested[1].Quantization != "" {
		t.Errorf("requests = %+v", fake.requested)
	}
	if rec := e.checked("POST", "/v1/admin/index/reindex", admin.AccessToken, map[string]any{"quantization": "fp4"}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown quantization: %d %s", rec.Code, rec.Body)
	}
	fake.err = apperr.New(apperr.Conflict, "reindex_running", "a reindex is already running")
	if rec := e.checked("POST", "/v1/admin/index/reindex", admin.AccessToken, nil); rec.Code != http.StatusConflict {
		t.Errorf("while building: %d %s", rec.Code, rec.Body)
	}
	user := e.addUser(admin.AccessToken, "ana@example.com")
	if rec := e.checked("GET", "/v1/admin/index", user.AccessToken, nil); rec.Code != http.StatusForbidden {
		t.Errorf("a plain user: %d", rec.Code)
	}
}
```

`server/internal/cli/admin_reindex_test.go`:

```go
package cli

func TestAdminReindexOnlyRecordsARequest(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var out, errOut bytes.Buffer
	if code := adminReindex(ctx, st, nil, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "reindex requested") {
		t.Errorf("stdout = %q", out.String())
	}
	reqs, err := st.Queries().TakeReindexRequest(ctx)
	if err != nil || len(reqs) != 1 {
		t.Errorf("requests = %d, %v", len(reqs), err)
	}
	out.Reset()
	if code := adminReindex(ctx, st, []string{"--yes"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "takes no arguments") {
		t.Errorf("with an argument: exit %d, stderr %q", code, errOut.String())
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `cd server && go test ./internal/httpapi/... ./internal/cli/`
Expected: FAIL de compilação (`Deps.Index`, as operações de índice e `adminReindex` não existem).

- [ ] **Step 4: Implement the handlers and the command**

`index_admin.go`: os dois handlers começam com `auth.RequireAdmin(ctx)`. `StartReindex` aceita corpo ausente; `quantization` fora de `scalar`, `binary` e `none` é `apperr.Invalid` `quantization_invalid`; depois `RequestReindex` e `Status`. A conversão: `EmbedModel` só quando `Model.ID != uuid.Nil`; `ActivatedAt` só para os estados `active` e `retiring`; `Points` e `DensePoints` de `PointsTotal` e `PointsDense`; `ReindexRequired` só quando não vazio. `API` embute `IndexAdmin`; `NewHandler` preenche `IndexAdmin{Index: d.Index}`.

`admin_reindex.go`: com argumento, `sfm admin reindex takes no arguments` em `stderr` e saída 2; senão `index.RequestReindex(ctx, st.Queries(), index.ReindexOptions{})` e, em `stdout`, `reindex requested; a worker starts it within 10 seconds (GET /v1/admin/index shows the progress)`. Em `admin.go`, o caso `reindex` abre o banco como os outros subcomandos (V-item 11) e chama `adminReindex`. O texto de uso de `sfm admin` ganha a linha `reindex    rebuild the search index from the database`.

- [ ] **Step 5: Run tests to verify they pass**

Run: `cd server && go test -count=1 ./internal/httpapi/... ./internal/cli/`
Expected: `ok`.

- [ ] **Step 6: Commit**

```bash
git add -A
git commit -s -m "feat(api): add index status and reindex for admins, and sfm admin reindex"
```

---

### Task 21: Métricas da busca e do índice

**Files:**
- Create: `server/internal/search/metrics.go`, `server/internal/search/metrics_test.go`
- Create: `server/internal/index/metrics.go`, `server/internal/index/metrics_test.go`
- Modify: `server/internal/search/service.go` (`Options.Metrics`)

**Interfaces:**
- Consumes: `github.com/prometheus/client_golang` (já do P01; `prometheus` e `prometheus/testutil`); `Service`, `Result.Timings`, `Result.Degraded` (Tasks 15 a 17); `Manager`, `Catalog`, `ChangeLog.Head` (Tasks 4, 10 e 12); `world`, `newManager` (testes das Tasks 15 e 12).
- Produces:
  ```go
  package search

  // Metrics records search outcomes. A nil *Metrics records nothing.
  type Metrics struct{ /* ... */ }

  // NewMetrics registers on reg (P01's metrics.Registry.Registerer()):
  //   sfm_search_stage_seconds   histogram, label stage, "Time spent in each stage of a search."
  //                              One observation per stage present in Result.Timings of a first page.
  //   sfm_search_degraded_total  counter, label code, "Searches answered with a degraded notice, by notice."
  func NewMetrics(reg prometheus.Registerer) (*Metrics, error)

  // Options gains:
  //	Metrics *Metrics
  ```
  ```go
  package index

  // Collector reports, at each scrape, one series per target (labels generation and state), read
  // from Postgres only:
  //   sfm_index_points      gauge, "Points of an index target."
  //   sfm_index_coverage    gauge, "Fraction of the points of an index target that have a dense vector."
  //   sfm_index_cursor_lag  gauge, "Changes not yet applied to an index target."
  // A scrape that cannot read Postgres reports an invalid metric instead of failing the others.
  func (m *Manager) Collector() prometheus.Collector
  ```

- [ ] **Step 1: Write the failing tests**

`server/internal/search/metrics_test.go`:

```go
package search_test

func TestSearchRecordsMetrics(t *testing.T) {
	reg := prometheus.NewRegistry()
	m, err := search.NewMetrics(reg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := search.NewMetrics(reg); err == nil {
		t.Error("registering twice on one registry must fail")
	}
	w := newWorld(t, search.Options{})
	svc := w.service(search.Options{Metrics: m}, w.Qdrant)
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"budget"}})
	w.Fake.Down(ai.RoleRerank, true)
	if _, err := svc.Search(context.Background(), w.user, search.Request{Query: "budget"}); err != nil {
		t.Fatal(err)
	}
	const want = `
# HELP sfm_search_degraded_total Searches answered with a degraded notice, by notice.
# TYPE sfm_search_degraded_total counter
sfm_search_degraded_total{code="rerank_unavailable"} 1
`
	if err := testutil.GatherAndCompare(reg, strings.NewReader(want), "sfm_search_degraded_total"); err != nil {
		t.Error(err)
	}
	if n, err := testutil.GatherAndCount(reg, "sfm_search_stage_seconds"); err != nil || n < 5 {
		t.Errorf("stage series = %d, %v; want embed, retrieve, rerank, hydrate and total at least", n, err)
	}
}
```

`server/internal/index/metrics_test.go`:

```go
package index_test

func TestCollectorReportsTargets(t *testing.T) {
	ctx := context.Background()
	e, _, m := newManager(t)
	a, err := m.EnsureActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Changes.Append(e.Space, d.NodeID, changes.NodeCreated)
	e.Changes.Append(e.Space, d.NodeID, changes.NodeUpdated)
	if _, err := m.Fill(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.Queries().RefreshIndexTargetStats(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(m.Collector())
	want := fmt.Sprintf(`
# HELP sfm_index_coverage Fraction of the points of an index target that have a dense vector.
# TYPE sfm_index_coverage gauge
sfm_index_coverage{generation="%[1]d",state="active"} 0
# HELP sfm_index_cursor_lag Changes not yet applied to an index target.
# TYPE sfm_index_cursor_lag gauge
sfm_index_cursor_lag{generation="%[1]d",state="active"} 2
# HELP sfm_index_points Points of an index target.
# TYPE sfm_index_points gauge
sfm_index_points{generation="%[1]d",state="active"} 2
`, a.Generation)
	if err := testutil.GatherAndCompare(reg, strings.NewReader(want), "sfm_index_coverage", "sfm_index_cursor_lag", "sfm_index_points"); err != nil {
		t.Error(err)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/search/ ./internal/index/ -run 'Metrics|Collector'`
Expected: FAIL de compilação (`search.NewMetrics` e `Manager.Collector` não existem).

- [ ] **Step 3: Implement the metrics**

`NewMetrics` cria um `prometheus.HistogramVec` com os buckets `prometheus.ExponentialBuckets(0.005, 2, 12)` e um `CounterVec`, e devolve o erro do primeiro `Register` que falhar. `Search` registra, só na primeira página, cada etapa de `Timings` e cada `Degraded`. `Collector` implementa `Describe` e `Collect`: `Collect` lista os alvos (`Catalog.List`), lê o topo do log (`ChangeLog.Head`) e manda `prometheus.MustNewConstMetric` por alvo e métrica; erro de leitura vira `prometheus.NewInvalidMetric`. A cobertura é `Target.Coverage()` e a defasagem, `head - CursorSeq` (nunca negativa).

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test -count=1 ./internal/search/ ./internal/index/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(server): add search and index metrics"
```

---

### Task 22: Montagem, Compose, fumaça e verificação final

**Files:**
- Create: `server/internal/cli/index_wire.go`, `server/internal/cli/index_wire_test.go` (pacote interno)
- Modify: `server/internal/cli/wire.go` (`app`, `deps`; P02 parte A), `server/internal/cli/background.go` (`newBackground`), `worker.go` e o caminho `--with-worker` de `serve` (P02 parte B), `server/internal/cli/serve_test.go`
- Modify: `infra/compose/docker-compose.yml`, `infra/scripts/smoke.sh`, `README.md`

**Interfaces:**
- Consumes: `app` (com `files`, `hub` e, do P04, `ai`), `newApp`, `(*app).deps(log *slog.Logger, instanceID uuid.UUID, reg *metrics.Registry) httpapi.Deps` em `internal/cli/wire.go` (P02 parte A, Tasks 5, 12, 13 e 16); `newBackground(a *app, log *slog.Logger) *background`, com `b.queue`, `b.runs` e `b.arts`, chamado logo depois de `newApp` pelo `serve`, pelo `worker` e pelo `admin import`, e o ponto em que o worker chama `b.queue.Run(ctx)` (P02 parte B, Task 13); os leitores do P05 que a Task 20 dele guarda em `background`, `b.analyses` (`*analysis.Store`), `b.notes` (`*notes.Service`) e `b.chunks` (`*pipeline.Chunks`), e `b.ingest.PendingWork`, que ela registra com `a.ai.SetPendingWork` (V-item 12); `ai.PendingWork` e `ai.RoleEmbed` (P04, contrato §4.10); `events.NewHub(pool *pgxpool.Pool, log *slog.Logger) *events.Hub` (P02 parte A, Task 7); `index.Dial`, `index.NewManager`, `(*Manager).Start`, `(*Manager).Collector` (Tasks 2, 12 e 21); `search.New`, `search.NewMetrics` (Tasks 15 e 21); `serveEnv`, `startServe` e `getJSON` (testes de `cli`, P01 e P02 parte A).
- Produces:
  ```go
  package cli

  // indexParts is the index wiring every process shares.
  type indexParts struct {
  	qdrant   *qdrant.Client
  	manager  *index.Manager
  	taxonomy search.Taxonomy // P05's *analysis.Store, set in newBackground
  }

  // pendingWithEmbeds extends the ingestion's backlog counter (P05) with the embedding work: for
  // ai.RoleEmbed it reports what a full reindex would embed now (index.Status.Estimate), because
  // binding an embedding model, first time or a new one, starts a reindex (spec §12.4). Other roles
  // are answered by base; rerank stays at zero, as search reranks only interactively.
  func pendingWithEmbeds(base ai.PendingWork, status func(context.Context) (index.Status, error)) ai.PendingWork

  // newIndexParts dials Qdrant without contacting it and builds the index manager over the readers of
  // P02, P04 and P05. It never fails because Qdrant is down.
  func newIndexParts(cfg config.Config, log *slog.Logger, st *store.Store, src index.SourceDeps, ai index.AI, hub *events.Hub) (*indexParts, error)

  // searchService builds the search service and registers its metrics and the index collector on reg.
  func (p *indexParts) searchService(cfg config.Config, log *slog.Logger, st *store.Store, fs search.Files, ai search.AI,
  	tax search.Taxonomy, reg prometheus.Registerer) (*search.Service, error)
  ```
  `app` ganha o campo `index *indexParts`, montado em `newBackground`, depois dos leitores do P05: `Runs` e `Artifacts` são de `background` (`b.runs`, `b.arts`), que só existe depois de `newApp`. Todo processo que serve a API ou roda a fila chama `newBackground` antes de `deps` (P02 parte B), então `deps` já encontra `a.index` e acrescenta `Search`, `Index` (o `*index.Manager`) e `"search"` em `Features`. O worker chama `a.index.manager.Start(ctx, b.queue)` antes de `b.queue.Run`; `serve` sem `--with-worker` não chama `Start`. O fechamento do processo fecha o cliente do Qdrant.

- [ ] **Step 1: Write the failing tests**

`server/internal/cli/index_wire_test.go`:

```go
package cli

func TestIndexPartsDoNotNeedQdrantToStart(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc, _ := fakeai.NewService(t, st)
	cfg := config.Config{QdrantHost: "127.0.0.1", QdrantPort: 1, QdrantPrefix: "sfm", SearchRerankCandidates: 64}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	parts, err := newIndexParts(cfg, log, st, index.SourceDeps{Queries: st.Queries()}, svc, events.NewHub(st.Pool(), log))
	if err != nil {
		t.Fatalf("newIndexParts with Qdrant down: %v", err)
	}
	defer parts.qdrant.Close()
	reg := prometheus.NewRegistry()
	if _, err := parts.searchService(cfg, log, st, nil, svc, nil, reg); err != nil {
		t.Fatal(err)
	}
	if _, err := parts.searchService(cfg, log, st, nil, svc, nil, reg); err == nil {
		t.Error("a second registration of the same metrics must fail")
	}
}

func TestPendingWorkAddsTheEmbeddingBacklog(t *testing.T) {
	base := func(_ context.Context, r ai.Role) (int64, float64, error) {
		if r == ai.RoleChat {
			return 7, 7000, nil
		}
		return 0, 0, nil
	}
	status := func(context.Context) (index.Status, error) {
		return index.Status{Estimate: index.Estimate{Points: 640, Tokens: 256000, Calls: 20}}, nil
	}
	pw := pendingWithEmbeds(base, status)
	if calls, units, err := pw(context.Background(), ai.RoleEmbed); err != nil || calls != 20 || units != 256000 {
		t.Errorf("embed = (%d, %v, %v), want the reindex estimate (20, 256000, nil)", calls, units, err)
	}
	if calls, units, _ := pw(context.Background(), ai.RoleChat); calls != 7 || units != 7000 {
		t.Errorf("chat = (%d, %v), want the ingestion's (7, 7000)", calls, units)
	}
	if calls, units, _ := pw(context.Background(), ai.RoleRerank); calls != 0 || units != 0 {
		t.Errorf("rerank = (%d, %v), want (0, 0)", calls, units)
	}
	broken := pendingWithEmbeds(base, func(context.Context) (index.Status, error) { return index.Status{}, errors.New("db down") })
	if _, _, err := broken(context.Background(), ai.RoleEmbed); err == nil {
		t.Error("an index status error must reach the estimate")
	}
}
```

Em `server/internal/cli/serve_test.go`, em `TestServeAdvertisesFilesAndTheUploadLimit` (P02 parte A, Task 13), que sobe `serve` com `startServe`, lê `GET /v1/server-info` com `getJSON` num `map[string]any` e já tem `features, _ := info["features"].([]any)` (o P04, Task 21, trocou a comparação exata da lista por uma de pertinência), acrescente:

```go
	if !slices.Contains(features, any("search")) {
		t.Errorf("features = %v, want search", features)
	}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/cli/`
Expected: FAIL de compilação (`newIndexParts` não existe).

- [ ] **Step 3: Implement `index_wire.go` and wire `newApp`, `deps` and the worker**

`newIndexParts`: `index.Dial(cfg, log)`, depois `index.NewManager(index.Deps{Store, Qdrant, AI: ai, Source: index.NewSource(src), Changes: index.Changes{}, Events: hub, Logger}, index.Config{Prefix: cfg.QdrantPrefix, EmbedDimensions: cfg.EmbedDimensions})`. `searchService`: `search.NewMetrics(reg)`, `reg.Register(p.manager.Collector())`, e `search.New(search.Deps{Qdrant: p.qdrant, Index: p.manager.Catalog(), AI: ai, Files: fs, Queries: st.Queries(), Taxonomy: tax, Logger: log}, search.Options{Strict: cfg.SearchStrict, RerankCandidates: cfg.SearchRerankCandidates, Metrics: m})`. Em `deps`, um erro de `searchService` só pode vir de registrar as métricas duas vezes, um erro de programação: `panic`.

Em `newBackground`, depois da montagem do P05: `a.index, err = newIndexParts(a.cfg, log, a.store, index.SourceDeps{...}, a.ai, a.hub)`, em que `index.SourceDeps` recebe `Files: a.files`, `Runs: b.runs`, `Artifacts: b.arts`, `Analyses: b.analyses`, `Notes: b.notes`, `Chunks: b.chunks` e `Queries: a.store.Queries()`. Um erro aqui só pode vir de configuração que `config.Load` já barrou; como `newBackground` não devolve erro (P02 parte B), é erro de programação: `panic`, como o do Tika no P05. Logo depois: `a.index.taxonomy = b.analyses` e `a.ai.SetPendingWork(pendingWithEmbeds(b.ingest.PendingWork, a.index.manager.Status))`, que substitui o registro do P05 por um que também conta os embeddings. Em `deps`, `p.searchService(...)` recebe `p.taxonomy`. `pendingWithEmbeds`: para `ai.RoleEmbed`, `st, err := status(ctx)` e devolve `st.Estimate.Calls`, `float64(st.Estimate.Tokens)` e `err`; para `ai.RoleRerank`, `(0, 0, nil)`; para as demais, `base(ctx, role)`.

- [ ] **Step 4: Compose**

Em `infra/compose/docker-compose.yml`, o serviço novo, o volume e a dependência de `server` e `worker` (a sintaxe longa de `depends_on`, como as dependências que já existem):

```yaml
  qdrant:
    image: qdrant/qdrant:v1.19.2
    restart: unless-stopped
    environment:
      QDRANT__TELEMETRY_DISABLED: "true"
    volumes:
      - qdrant:/qdrant/storage
```

```yaml
      qdrant:
        condition: service_started
```

```yaml
  qdrant: {}
```

O Qdrant não publica porta no host; o `server` e o `worker` usam o padrão `SFM_QDRANT_URL=qdrant:6334`. A imagem não traz `curl`, por isso o serviço não tem `healthcheck`: o servidor tolera um Qdrant que ainda não subiu (Task 12).

Run: `docker compose -f infra/compose/docker-compose.yml config -q`
Expected: saída vazia e código 0.

- [ ] **Step 5: Fumaça**

Antes de `echo "SMOKE PASS"`, com os nomes do `smoke.sh` (V-item 13: `$api`, `dc` e `fail` do P01; `$token`, `$file_id` e `$content` do arquivo `smoke.txt` do P02 parte A), trocando `<N+1>` a `<N+6>` pelos números seguintes ao último passo (`grep -n '^echo "[0-9]' infra/scripts/smoke.sh | tail -1`). `search_query` e `search_file` ficam definidos para os passos do P07:

```bash
search_query="content"  # a word of $content ("smoke test content <number>")
search_file="smoke.txt" # the file the P02 part A steps uploaded, id $file_id
p06_get() { curl -fsS -H "Authorization: Bearer $token" "$api$1"; }
p06_post() { curl -sS -o /tmp/p06.json -w '%{http_code}' -H "Authorization: Bearer $token" \
  -H 'Content-Type: application/json' -d "$2" "$api$1"; }
p06_wait() { local deadline=$((SECONDS + $1)); shift; until "$@"; do (( SECONDS < deadline )) || return 1; sleep 2; done; }
p06_found() {
  [ "$(p06_post /v1/search "{\"query\":\"$search_query\"}")" = 200 ] &&
    jq -e --arg id "$file_id" '[.hits[].file.id] | index($id) != null' /tmp/p06.json >/dev/null
}

echo "<N+1>. server-info announces search"
p06_get /v1/server-info | jq -e '.features | index("search") != null' >/dev/null || fail "search feature"

echo "<N+2>. search finds the uploaded file"
p06_wait 180 p06_found || fail "search did not find $search_file"

echo "<N+3>. suggestion by name"
p06_get "/v1/suggest?q=${search_file:0:4}" | jq -e --arg id "$file_id" '[.items[].id] | index($id) != null' >/dev/null ||
  fail "suggest did not offer $search_file"

echo "<N+4>. similar files"
p06_get "/v1/files/$file_id/similar" | jq -e '.hits | type == "array"' >/dev/null || fail "similar files"

echo "<N+5>. sfm admin reindex rebuilds the index"
before=$(p06_get /v1/admin/index | jq -r '.targets[] | select(.state == "active") | .id')
dc exec -T server sfm admin reindex </dev/null || fail "sfm admin reindex"
p06_rebuilt() {
  p06_get /v1/admin/index | jq -e --arg old "$before" \
    '.state == "ready" and (.targets | length == 1) and .targets[0].id != $old' >/dev/null
}
p06_wait 300 p06_rebuilt || fail "the reindex did not finish"
p06_wait 60 p06_found || fail "search after the reindex"

echo "<N+6>. search answers 503 while Qdrant is down, suggestions keep working"
dc stop qdrant >/dev/null
code=$(p06_post /v1/search '{"query":"anything"}')
[ "$code" = 503 ] && jq -e '.code == "index_unavailable"' /tmp/p06.json >/dev/null || fail "search with Qdrant down: $code"
p06_get "/v1/suggest?q=${search_file:0:4}" >/dev/null || fail "suggest with Qdrant down"
dc start qdrant >/dev/null
p06_wait 60 p06_found || fail "search after Qdrant came back"
```

`dc` é o Compose do projeto isolado da fumaça (`sfm-smoke`); um `docker compose -f ...` sem ele mexeria noutra pilha.

- [ ] **Step 6: README**

Na seção de configuração do `README.md`, as variáveis do P06 com os padrões do contrato (§3.6), e este parágrafo:

```markdown
### Search index

The search index lives in Qdrant and is always rebuilt from Postgres, so backups only need Postgres.
After restoring a backup, run `sfm admin reindex` (no arguments, no prompt): a worker rebuilds the index
within seconds, and search works again while it fills. `GET /v1/admin/index` shows the progress and what
a full re-embedding would cost.
```

- [ ] **Step 7: Run everything**

Run: `cd server && go mod tidy && go test -count=1 -race ./...`
Expected: `ok` em todos os pacotes; `go.mod` só muda pelas dependências da Task 1.

Run: `make ci`
Expected: verde (geração sem diferença, lint, licenças, testes).

Run: `bash infra/scripts/smoke.sh`
Expected: todos os passos, inclusive os seis novos, terminam sem erro, e a última linha é `SMOKE PASS`.

- [ ] **Step 8: Commit**

```bash
git add -A
git commit -s -m "feat(server): wire the index and search, and add Qdrant to Compose"
```

---

## Pendências de interface

O que este plano precisou e o contrato não dá, ou onde divergiu, com o motivo.

1. **`search.Request.SkipUnderstanding bool`** (contrato §4.12). É o campo `understand: false` de `SearchRequest`: depois que o usuário remove um chip de filtro inferido, a busca seguinte não pode inferir o mesmo filtro de novo. Resolvido: o contrato §4.12 já traz o campo.
2. **`search.Hit.File files.FileView`** (contrato §4.12). `Search` já hidrata para descartar o que o usuário não vê e para completar a página; guardar a vista evita uma segunda hidratação no handler. Resolvido: o contrato §4.12 já traz o campo.
3. **API de `search` além do contrato:** `Service.Suggest`, `Service.Similar`, `FiltersToAPI`, `Metrics` e `NewMetrics`, `MediaKinds`, e as dependências `Deps.Taxonomy` (satisfeita por `(*analysis.Store).Taxonomy` do P05, que o contrato §4.11 agora lista) e `Options`. `FiltersFromAPI` recebe `gen.SearchFilters` por valor, como no contrato; o P07 passa `search.FiltersFromAPI` ao handler de `/v1/ask`, que a chama com `*f` só quando o corpo traz `filters`.
4. **Schemas e rotas.** `SearchDateRange`, `IndexTarget`, `IndexEstimate` e `ReindexRequest` já estão na tabela do §4.13 (resolvido). `IndexStatus.reindex_required` aceita `collections_missing` (Postgres restaurado sobre um Qdrant vazio). `GET /v1/suggest` responde `FilePage` com `next_cursor` sempre nulo e `limit` de 1 a 20 (padrão 8), não de 1 a 200: é sugestão enquanto se digita, não listagem. O cursor de `POST /v1/search` vai no corpo.
5. **Leitura direta de tabelas do P02.** `index_nodes.sql` e `search.sql` leem `nodes` (`id`, `space_id`, `parent_id`, `kind`, `name`, `trashed_at`) e `file_versions` (`id`, `media_kind`, `category`), só para leitura; `00051_suggest.sql` cria a função `sfm_fold` e um índice GIN em `nodes`. Os percursos de árvore em lote (descendentes de uma pasta, ids de arquivos em ordem, lixeira efetiva) não existem em `files.Service`. Se o P02 renomear uma dessas colunas, `make server-generate` falha, o que é detectado antes de qualquer execução.
6. **Sem chave estrangeira em `index_points.node_id`.** O coordenador pediu `ON DELETE CASCADE` nas chaves para `nodes` e `file_versions`; este plano não tem nenhuma, de propósito. As linhas de um nó expurgado precisam sobreviver até o sincronizador apagar os pontos dele no Qdrant, e o verificador acha pontos órfãos por elas. O expurgo do P02 não é afetado.
7. **Media kind e categoria** vêm das colunas de `file_versions` (P02 parte A), não do documento `probe` nem da análise: são o que `ListFiles` filtra, e assim a busca e a listagem concordam. Mas `files.SetMediaKind` e `files.SetCategory` não gravam em `changes` (P02 parte A, "quem chama registra a própria operação"), e o índice só relê as colunas quando chega outra operação do nó: o `probe` (P02 parte B) não registra nenhuma, e o `analyze` (P05) grava `analysis_changed` antes de chamar `SetCategory`. Pedido ao P02 parte B e ao P05 (revisão de coerência): registrar uma operação do nó (`node_updated`) depois de mudar a coluna, ou mudar a coluna antes da transação que registra a operação; sem isso, um arquivo em que nenhum estágio do P05 grava mudança (uma foto com as funções de IA desligadas, por exemplo) fica no índice sem `media_kind`, e uma categoria nova pode ficar velha até a próxima mudança do arquivo.
8. **Mudanças em pastas.** O P02 parte A grava uma entrada por nó afetado na lixeira, na restauração, no expurgo e na cópia (`changes.AppendMany`). O sincronizador só expande renomeação e movimentação de pasta, que chegam como uma entrada da pasta.
9. **Recurso `search`.** Entra em `Deps.Features` na raiz de composição (`app.deps`, em `internal/cli/wire.go`), do mesmo jeito que o `files` do P02 parte A. Resolvido com o P07, que acrescenta `ask` logo depois, no mesmo `deps`.
10. **Candidatos do rerank.** Resolvido: o padrão de 30 candidatos com `rerank-llm` (spec §13.2) sai de `Limits(ai.RoleRerank).RerankMaxDocs`, que o P04 informa como 30 (ou menos, pelo perfil) para um reranker desse tipo (contrato §4.10; P04 Task 16, `TestLimitsReflectTheProfile`).
11. **`sfm admin reindex`** só grava um pedido no Postgres; um worker o executa no próximo ciclo de manutenção (10 s). Um pedido que encontra uma reconstrução em curso é satisfeito por ela. Depois de restaurar um backup sobre um Qdrant vazio, o alvo novo vira ativo na hora e a busca volta enquanto ele se preenche (Task 13).
12. **Fatos que dependem de contêiner** (Qdrant 1.19.2 em execução e `pg_trgm` no Postgres 18) não puderam ser executados aqui: o Docker desta máquina parou de responder. Estão em V1 e V2, com o comando e a saída esperada, e os testes das Tasks 5, 8, 15 e 18 os repetem.
13. **Limite de entrada do embedding** (pedido do P05, "Pendências de interface" 6). Os chunks são cortados para o modelo ligado na hora do `chunk`; se depois o admin liga um modelo que aceita menos tokens, o índice corta a entrada com `EmbedInput` (Task 11), pelo mesmo orçamento do fatiador (`pipeline.EstimateTokens`, `EmbedMarginTokens`), em vez de mandar o trecho inteiro. O trecho guardado e o vetor esparso continuam inteiros; quem quiser o texto todo no vetor denso refaz os trechos (`POST /v1/files/{id}/reanalyze` com `scope: all`, P05).
14. **Estimativa de tokens.** `index.EstimateTokens` ((runas+3)/4, Task 6) só estima o custo de uma reindexação para o admin; não mede prompt de chat. O único prompt de chat deste plano, o do entendimento da consulta, é curto (a consulta e as listas de categorias e tags) e não é encaixado em janela: o teto da resposta fica com o P04 (`ai.EstimatePrompt`), como no contrato §4.10.

## Fora do escopo

- `POST /v1/ask` e o §13.4 (P07), que usam `Passages` e `FiltersFromAPI` daqui.
- Perfil de produção, chave de API e TLS do Qdrant em produção, backup e restauração (P11). As variáveis `SFM_QDRANT_API_KEY` e `SFM_QDRANT_TLS` existem aqui; o Compose de produção é do P11.
- Telas de busca dos apps (P08 e P09).
- Qdrant distribuído (shards, réplicas) e snapshots do Qdrant: o índice é sempre reconstruído a partir do Postgres.
- Pastas como resultado de busca: só arquivos viram pontos; pastas aparecem como filtro (`folder_id`) e no caminho.
- Buscas salvas, histórico de consultas e sugestão de consultas; `/v1/suggest` só sugere nomes de arquivo.
