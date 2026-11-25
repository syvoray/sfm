# SFM — Contrato entre planos

Este documento fixa o que um plano pode presumir sobre os outros. A spec (`docs/superpowers/specs/2026-11-22-sfm-design.md`) diz **o que** o SFM faz; este contrato diz **quem é dono de quê** e **as assinaturas exatas** de tudo que cruza a fronteira entre planos. Todo plano P02–P11 obedece a ele.

Regra de uso: se um plano precisa de algo de outro plano que não está aqui, ele não inventa no terreno alheio. Usa o que existe, e registra a falta na seção "Pendências de interface" no fim do próprio plano.

## 1. Planos e arquivos

| Plano | Arquivo | Depende de |
|---|---|---|
| P01 Fundação | `2026-11-22-sfm-p01-foundation.md` | — |
| P02 Contas e arquivos, parte A | `2026-11-22-sfm-p02a-accounts-files.md` | P01 |
| P02 Contas e arquivos, parte B: fila, worker e `probe` | `2026-11-22-sfm-p02b-worker-probe.md` | P02 parte A |
| P03 Kit de IA local | `2026-11-22-sfm-p03-local-ai-kit.md` | P01 |
| P04 Camada de IA aberta | `2026-11-22-sfm-p04-ai-layer.md` | P02 |
| P05 Ingestão | `2026-11-22-sfm-p05-ingestion.md` | P04 |
| P06 Índice e busca | `2026-11-22-sfm-p06-index-search.md` | P05 |
| P07 Perguntar | `2026-11-22-sfm-p07-ask.md` | P06 |
| P08 Apps: fundação | `2026-11-22-sfm-p08-apps-foundation.md` | P02 |
| P09 Apps: IA | `2026-11-22-sfm-p09-apps-ai.md` | P06, P07, P08 |
| P10 Apps: plataformas | `2026-11-22-sfm-p10-apps-platforms.md` | P08 |
| P11 Produção | `2026-11-22-sfm-p11-production.md` | P06 |

Todos em `docs/superpowers/plans/`.

## 2. Formato de um plano

O formato é o da skill `writing-plans` (cabeçalho, Global Constraints, Review Focus, tarefas com Files / Interfaces / passos com checkbox). O plano P01 é o exemplo a seguir em nível de detalhe. Além disso:

- **Idioma.** Prosa em português do Brasil. Rótulos estruturais em inglês, como no P01 (`Task N`, `Files`, `Create`/`Modify`/`Test`, `Interfaces`, `Consumes`/`Produces`, `Step N`, `Run`, `Expected`). Tudo que vai para o repositório (código, comentários, mensagens de commit, textos de README) em inglês.
- **Cabeçalho.** `Goal`, `Architecture`, `Tech Stack` (com versões exatas), `Spec` (as seções que o plano implementa), `Global Constraints` (as do P01, mais as próprias), `Review Focus` (cinco falhas prováveis, cada uma com o teste que a prende).
- **"Fatos verificados em <data>".** Só entra o que foi de fato executado numa pasta descartável: versão resolvida, nome gerado, comportamento de biblioteca. É o que dá confiança aos nomes e comandos do plano.
- **"A verificar no início".** Toda suposição que não pôde ser executada, com o comando exato que a confirma. A primeira tarefa do plano roda esses comandos antes de qualquer código.
- **Testes como código**, com os valores exatos; implementação só como assinatura, salvo algoritmo que a assinatura e o teste não determinam.
- **Cada tarefa termina em commit** (`git commit -s`, Conventional Commits). O plano termina com `make ci` verde e o `smoke.sh` estendido com os passos novos.
- **Branch** `pNN-<slug>`, criado a partir de `main` com o plano anterior já integrado.
- **"Pendências de interface"** no fim: o que o plano precisou e este contrato não dá, ou onde teve de divergir, com o motivo.
- **"Fora do escopo"** no fim.

## 3. Convenções do servidor

### 3.1 Pacotes Go e donos

Módulo `github.com/syvoray/sfm/server`, tudo sob `internal/`.

| Pacote | Dono | Quem mais mexe |
|---|---|---|
| `config`, `logging`, `buildinfo`, `metrics`, `cli`, `store`, `httpapi`, `testutil/pgtest` | P01 | todo plano acrescenta campos em `config.Config` e em `httpapi.Deps`; `cli` ganha comandos em P02, P04 e P06; cada plano registra as próprias métricas por `metrics.Registry.Registerer()` (P01, Task 8) |
| `apperr`, `secrets`, `auth`, `blob`, `files`, `upload`, `changes`, `events` | P02 parte A | — |
| `jobs`, `pipeline` (execuções, artefatos, `probe`), `thumbs`, `toolrun`, `importer`, `testutil/exttool`, `testutil/filestest`, `testutil/samples` | P02 parte B | `pipeline` ganha estágios em P05; `toolrun` (execução de ffmpeg e poppler com limite de tempo, memória e saída) e `testutil/samples` (imagens, PDFs e mídia gerados para testes) são reutilizados pelo P05 |
| `ai` (com `ai/adapters` e `ai/catalog`), `fakeai` | P04 | — |
| `extract`, `analysis`, `notes`, estágios de IA em `pipeline` | P05 | — |
| `lexical`, `index`, `search`, `testutil/qdranttest` | P06 | `search` ganha o Perguntar em P07 |

### 3.2 HTTP e OpenAPI

- **Composição dos handlers.** O P02, na primeira tarefa, troca o tipo único do P01 por uma composição: `httpapi.API` é uma struct que embute uma struct por área (`System`, `Auth`, `Nodes`, `Files`, …). Cada plano acrescenta o arquivo `httpapi/<area>.go` com a sua struct e a embute em `API`. `API` precisa satisfazer `gen.StrictServerInterface` inteira, então rota declarada e não implementada quebra a compilação.
- **Erros.** Handlers devolvem `error`; nunca escrevem o problema à mão. O `ResponseErrorHandlerFunc` converte `*apperr.Error` em `problem+json` (§4.1). Todo erro que não é `*apperr.Error` vira 500 `internal`, com o original só no log.
- **Toda operação declara** `default: { $ref: "#/components/responses/Problem" }`, exceto `GET /healthz` e `GET /readyz`, cujas respostas são fixas (P01).
- **Autenticação no contrato.** `components.securitySchemes.bearerAuth` (`type: http`, `scheme: bearer`) e `security: [{ bearerAuth: [] }]` global. Rotas públicas declaram `security: []`: as de sistema, `GET` e `POST /v1/setup`, `POST /v1/auth/login`, `POST /v1/auth/refresh`, e as operações tus `HEAD`, `PATCH` e `DELETE` em `/v1/uploads/{id}` (a URL do upload é a credencial). Rotas que aceitam o token de acesso **ou** uma URL assinada (conteúdo, miniatura, áudio de nota) declaram `security: [{ bearerAuth: [] }, {}]` e o parâmetro de consulta `t`.
- **Nomes.** `operationId` em lowerCamel começando por verbo (`listNodeChildren`, `createFolder`). Schemas em PascalCase. Campos JSON em `snake_case`. Uma tag por área.
- **Paginação.** Parâmetros `limit` (1 a 200, padrão 50) e `cursor` (opaco). Resposta `{ "items": [...], "next_cursor": string | null }`. O schema da página chama-se `<Item>Page`. Duas listas são curtas por natureza e vêm numa página única, sem `limit` nem `cursor` e com `next_cursor` sempre `null`: as versões de um arquivo (no máximo `SFM_VERSION_KEEP`) e as sessões do próprio usuário (`GET /v1/me/sessions`).
- **Rotas fora do modo strict** (tus, SSE, conteúdo com `Range`, `/v1/ask`): levam a tag `raw` no contrato, ficam fora da geração por `output-options: { exclude-tags: [raw] }` na configuração do oapi-codegen, e são registradas à mão no mux. Verificado em 2026-11-22 com oapi-codegen 2.9.0: a operação some do código gerado; no contrato embutido (`gen.GetSpec()`) o caminho continua, mas vazio, sem a operação. Por isso o teste de contrato de uma rota `raw` carrega `api/openapi.yaml` do disco em vez de usar o contrato embutido.
- **Erros em rotas `raw`.** Rotas fora do modo strict escrevem erros com `httpapi.WriteError(w http.ResponseWriter, r *http.Request, err error)`, exportada pelo P02 parte A, que aplica o mesmo mapeamento de `apperr` do modo strict.
- **IP do cliente.** `httpapi.ClientIP(r *http.Request) string` (P02 parte A) usa `X-Forwarded-For` só quando a conexão vem de um endereço listado em `SFM_TRUSTED_PROXIES`; senão usa o endereço da conexão. Limite de taxa e logs usam essa função.
- **Teste de contrato.** Toda rota nova gerada ganha um caso em `contract_test.go` usando `assertMatchesContract` (P01, Task 5).
- **Fragmentos de contrato no plano.** O plano traz o YAML exato de cada caminho e schema que acrescenta a `api/openapi.yaml`.

### 3.3 Banco

- Tabelas no plural em `snake_case`, com os nomes do §8.2 da spec. Chave `id uuid` gerada em Go (UUIDv7). Chaves estrangeiras `<entidade>_id`. `created_at` e `updated_at` em `timestamptz`. Enumerações como `text` com `CHECK`. Documentos como `jsonb`.
- **Faixas de migração** (o goose aceita buracos na numeração):

  | Plano | Faixa |
  |---|---|
  | P01 | `00001` |
  | P02 | `00010`–`00029` |
  | P04 | `00030`–`00039` |
  | P05 | `00040`–`00049` |
  | P06 | `00050`–`00059` |
  | P07 | `00060`–`00069` |
  | P11 | `00070`–`00079` |

- Chaves estrangeiras para `nodes` e `file_versions` usam `ON DELETE CASCADE`, para que a purga de um nó limpe tudo que pende dele. Duas colunas guardam um id de nó sem chave estrangeira, de propósito: `jobs.node_id` (a fila também carrega trabalho sem arquivo, e um job cujo nó sumiu termina sem fazer nada) e `index_points.node_id` (a linha precisa sobreviver à purga até o sincronizador apagar os pontos no Qdrant).
- Consultas sqlc em `internal/store/queries/<area>.sql`; código gerado em `internal/store/db`.
- `cli.newApp(cfg, st, log)` (P02 parte A) é a raiz de composição: `serve` e `worker` montam os serviços a partir dela, e cada plano acrescenta ali os seus.
- Transação: `func (s *store.Store) InTx(ctx context.Context, fn func(tx pgx.Tx, q *db.Queries) error) error`, acrescentada pelo P02.

### 3.4 Testes

- Biblioteca padrão, sem framework de asserção. Integração com Postgres por `pgtest.NewDatabase(t)`; com Qdrant por `qdranttest` (P06); com IA por `fakeai` (P04). Nenhum teste do CI fala com GPU nem com provedor real.
- Suíte ao vivo opcional atrás da tag de build `live` e de variáveis de ambiente; nunca roda no CI.
- **Ferramentas externas.** Teste que precisa de `ffmpeg`, `ffprobe`, `pdftotext`, `pdftoppm` ou `pdfinfo` começa com `exttool.Require(t, "ffmpeg", ...)` (pacote `testutil/exttool`, do P02 parte B). Ele pula o teste se a ferramenta não existe na máquina, a menos que `SFM_TEST_REQUIRE_TOOLS=1`, caso em que falha. O workflow do CI instala `ffmpeg` e `poppler-utils` e define essa variável.
- **Arquivos de exemplo** para testes são gerados no próprio teste ou por um gerador versionado (ffmpeg com fontes sintéticas para áudio e vídeo; um PDF mínimo escrito à mão), nunca baixados.

  ```go
  package exttool

  // Require skips the test when any of the named programs is missing from PATH, or fails it
  // when SFM_TEST_REQUIRE_TOOLS=1.
  func Require(t testing.TB, programs ...string)
  ```

### 3.5 Compose e fumaça

`sfm worker` também lê `SFM_METRICS_ADDR` e, quando ele está definido, serve `GET /metrics` e `GET /healthz` nesse endereço (P02 parte B), para que o Compose possa checar a saúde do worker. O `/healthz` do worker responde 503 quando o último batimento da fila chegou ao banco há mais de um minuto, e o health check do Compose usa `["CMD", "/usr/local/bin/sfm", "healthcheck", "--metrics"]`.

Serviços do `infra/compose/docker-compose.yml` por plano: P01 `postgres` e `server`; P02 parte A acrescenta o volume `data` (montado em `SFM_DATA_DIR`); P02 parte B acrescenta `worker` (mesma imagem, comando `worker`, mesmo volume) e põe `ffmpeg` e `poppler-utils` na imagem; P04 acrescenta `fakeai` (só no arquivo de desenvolvimento); P05 acrescenta `tika`; P06 acrescenta `qdrant`; P11 cria o perfil de produção. Cada plano acrescenta passos numerados ao `infra/scripts/smoke.sh`.

### 3.6 Variáveis de configuração por plano

| Plano | Variáveis (padrão) |
|---|---|
| P01 | `SFM_HTTP_ADDR` (`:8080`), `SFM_METRICS_ADDR` (vazio), `SFM_DATABASE_URL`, `SFM_DB_CONNECT_TIMEOUT` (`30s`), `SFM_AUTO_MIGRATE` (`true`), `SFM_LOG_LEVEL` (`info`), `SFM_LOG_FORMAT` (`json`), `SFM_SHUTDOWN_TIMEOUT` (`15s`) |
| P02 | `SFM_SECRET_KEY` (obrigatória; 32 bytes em base64), `SFM_TRUSTED_PROXIES` (vazio; lista de IPs ou CIDRs), `SFM_DATA_DIR` (`/var/lib/sfm`), `SFM_MAX_UPLOAD_BYTES` (`53687091200`), `SFM_ACCESS_TOKEN_TTL` (`15m`), `SFM_REFRESH_TOKEN_TTL` (`1440h`), `SFM_CONTENT_URL_TTL` (`6h`), `SFM_UPLOAD_TTL` (`168h`), `SFM_TRASH_RETENTION` (`720h`), `SFM_VERSION_KEEP` (`10`); da parte B: `SFM_PROBE_CONCURRENCY` (`2`), `SFM_TOOL_TIMEOUT` (`2m`), `SFM_TOOL_MEMORY_MB` (`2048`; `0` desliga o limite) |
| P04 | `SFM_AI_EXTERNAL` (`allow`; ou `deny`), `SFM_AI_LOCAL_HOSTS` (vazio), `SFM_AI_BOOTSTRAP_FILE` (vazio), `SFM_AI_HEALTH_INTERVAL` (`15s`) |
| P05 | `SFM_TIKA_URL` (`http://tika:9998`), `SFM_VISION_MAX_PDF_PAGES` (`50`), `SFM_MEDIA_MAX_ANALYZED` (`4h`), `SFM_NOTE_MAX_DURATION` (`10m`) |
| P06 | `SFM_QDRANT_URL` (`qdrant:6334`, gRPC), `SFM_QDRANT_API_KEY` (vazio), `SFM_QDRANT_TLS` (`false`), `SFM_QDRANT_PREFIX` (`sfm`), `SFM_SEARCH_STRICT` (`false`), `SFM_SEARCH_RERANK_CANDIDATES` (`64`), `SFM_EMBED_DIMENSIONS` (`0`, a nativa do modelo) |

## 4. Interfaces entre planos do servidor

As assinaturas abaixo são obrigatórias. O plano dono pode acrescentar o que quiser por dentro; não pode mudar estas sem registrar em "Pendências de interface".

### 4.1 `apperr` (P02)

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
func (e *Error) Error() string
func (e *Error) Unwrap() error
```

Quem não tem acesso a um recurso recebe `NotFound`, nunca `Forbidden`, para não revelar que ele existe. `Forbidden` fica para "você está autenticado mas esta ação é só de admin".

### 4.2 `secrets` (P02)

```go
package secrets

// Keyring derives purpose-specific keys from SFM_SECRET_KEY with HKDF-SHA256.
type Keyring struct{ /* ... */ }

func New(master []byte) (*Keyring, error) // error when shorter than 32 bytes
func (k *Keyring) Derive(purpose string, n int) []byte
func (k *Keyring) Seal(purpose string, plaintext []byte) ([]byte, error) // AES-256-GCM, nonce prepended
func (k *Keyring) Open(purpose string, sealed []byte) ([]byte, error)
```

Propósitos em uso: `access-token`, `refresh-token`, `content-url` (P02) e `ai-credentials` (P04).

### 4.3 `auth` (P02)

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
```

Um middleware do P02, antes do mux, lê `Authorization: Bearer`, valida e põe o `Principal` no contexto. Ele não rejeita nada: quem exige autenticação é o handler, chamando `auth.Require`.

URLs assinadas de conteúdo (spec §8.3), usadas pela rota de conteúdo (P02 parte A) e pela de miniatura (P02 parte B):

```go
// ContentSigner issues and checks the `t` query token of content and thumbnail URLs.
// It is built from secrets.Keyring (purpose "content-url") and SFM_CONTENT_URL_TTL.
type ContentSigner struct{ /* ... */ }

// Token authorizes one user to read one version of one node until the TTL passes.
func (c *ContentSigner) Token(userID, nodeID, versionID uuid.UUID) string

// CallerForContent resolves who is asking for a node's content or thumbnail: the bearer principal
// when there is one; otherwise the user of a valid `t` token issued for that node. versionID is the
// version the token was issued for, or uuid.Nil with a bearer principal. apperr.Unauthenticated otherwise.
func (c *ContentSigner) CallerForContent(r *http.Request, nodeID uuid.UUID) (p Principal, versionID uuid.UUID, err error)
```

### 4.4 `blob` (P02)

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
```

### 4.5 `files` (P02)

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

type Service struct{ /* ... */ }

// Authorize returns the node when the principal may access it, apperr.NotFound otherwise.
func (s *Service) Authorize(ctx context.Context, p auth.Principal, nodeID uuid.UUID, need Access) (Node, error)

// The methods below do not check authorization; they are for internal callers (pipeline, index).
func (s *Service) Node(ctx context.Context, nodeID uuid.UUID) (Node, error)
func (s *Service) Version(ctx context.Context, versionID uuid.UUID) (Version, error)
func (s *Service) CurrentVersion(ctx context.Context, nodeID uuid.UUID) (Version, error)
// Location returns the display path ("/Documents/2023/contract.pdf") and the ancestor ids from the space root to the parent.
func (s *Service) Location(ctx context.Context, nodeID uuid.UUID) (path string, ancestors []uuid.UUID, err error)
func (s *Service) AccessibleSpaces(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
func (s *Service) FavoritedBy(ctx context.Context, nodeID uuid.UUID) ([]uuid.UUID, error)
func (s *Service) Tags(ctx context.Context, nodeID uuid.UUID) ([]Tag, error)
func (s *Service) TopTags(ctx context.Context, spaceID uuid.UUID, limit int) ([]string, error)
func (s *Service) MetadataLanguage(ctx context.Context, spaceID uuid.UUID) (string, error) // BCP 47, e.g. "pt-BR"

// SetAITags replaces the node's AI tags with names, skipping rejected ones and names the user already applied.
func (s *Service) SetAITags(ctx context.Context, nodeID uuid.UUID, names []string) error

// Hydrate turns node ids into API-ready file views, in the same order, dropping ids the
// principal cannot read or that are trashed or gone.
func (s *Service) Hydrate(ctx context.Context, p auth.Principal, nodeIDs []uuid.UUID) ([]FileView, error)

// --- write side used by other plans ---

func (s *Service) PersonalSpace(ctx context.Context, userID uuid.UUID) (spaceID uuid.UUID, err error)
func (s *Service) SpaceRoot(ctx context.Context, spaceID uuid.UUID) (Node, error)
// EnsureFolder returns the live folder called name under parentID, creating it when absent.
func (s *Service) EnsureFolder(ctx context.Context, parentID uuid.UUID, name string, createdBy uuid.UUID) (Node, error)

type PutFileParams struct {
	ParentID    uuid.UUID
	Name        string
	BlobSHA256  string // content already in the blob store
	Size        int64
	MIME        string // "" lets the service sniff it
	ClientMTime *time.Time
	CreatedBy   uuid.UUID
	OnConflict  string // "version" | "rename" | "fail"
}

// PutFile creates a file, or a new version of the sibling with the same name, according to OnConflict.
func (s *Service) PutFile(ctx context.Context, p PutFileParams) (Node, Version, error)

// OnVersionCreated registers a function called inside the transaction that makes a version current
// (upload, import, restoring an old version). P02 part B uses it to start the pipeline.
func (s *Service) OnVersionCreated(fn func(ctx context.Context, tx pgx.Tx, n Node, v Version) error)

// PurgeExpired permanently removes nodes trashed before cutoff, at most limit per call, and
// deletes blobs that no version references any more. PruneVersions keeps the newest keep versions
// of each file. Both append to the change log. P02 part B schedules them.
func (s *Service) PurgeExpired(ctx context.Context, cutoff time.Time, limit int) (purged int, err error)
func (s *Service) PruneVersions(ctx context.Context, keep, limit int) (pruned int, err error)

// PutFileTx is PutFile inside a caller's transaction.
func (s *Service) PutFileTx(ctx context.Context, tx pgx.Tx, p PutFileParams) (Node, Version, error)

// Media kind and category are columns on file_versions, so listings can filter on them.
// probe (P02 part B) sets the media kind; analyze (P05) sets the category. Both append
// changes.NodeUpdated in the same transaction when the value changes, so the index follows.
func (s *Service) SetMediaKind(ctx context.Context, versionID uuid.UUID, kind string) error
func (s *Service) SetCategory(ctx context.Context, versionID uuid.UUID, category *string) error

// Blob guard. Any table that stores a blob hash claims it in the same transaction and registers
// a BlobInUse hook, so purge never deletes content that something still references.
var ErrBlobMissing = errors.New("files: blob content is missing from the store")

func (s *Service) ClaimBlob(ctx context.Context, tx pgx.Tx, sha256 string, size int64) error
func (s *Service) ReleaseBlob(ctx context.Context, sha256 string) (deleted bool, err error)
func (s *Service) BlobInUse(fn func(ctx context.Context, tx pgx.Tx, sha256 string) (bool, error))
```

`FileView` é a forma em Go do schema `File` do contrato, e o P02 parte A a define, junto com `Hydrate` e o handler de `GET /v1/files/{id}`. Na listagem de uma pasta (`GET /v1/nodes/{id}/children`), cada entrada de arquivo traz o campo opcional `file` com esse mesmo `File`, montado com um `Hydrate` por página, para que os apps mostrem estado, tags, favorito e categoria sem uma chamada por arquivo. Planos posteriores acrescentam campos opcionais a `File` e modificam esses dois pontos para preenchê-los: o P02 parte B acrescenta `pipeline`; o P05, `analysis`. Acrescentar é permitido, renomear não.

### 4.6 `changes` (P02)

```go
package changes

type Op string

const (
	NodeCreated     Op = "node_created"
	NodeUpdated     Op = "node_updated" // rename, new current version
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
func ReadAfter(ctx context.Context, q db.DBTX, afterSeq int64, limit int) ([]Entry, error)
func Head(ctx context.Context, q db.DBTX) (int64, error)
```

Para uma pasta movida ou renomeada, o P02 grava uma entrada para a pasta. Quem consome (o índice, no P06) é que expande para os descendentes. Lixeira, restauração, purga e cópia gravam uma entrada por nó afetado (`changes.AppendMany`), sem expansão do lado de quem consome.

### 4.7 `events` (P02)

```go
package events

type Event struct {
	Type    string     // SSE event name
	UserID  *uuid.UUID // deliver to this user only
	SpaceID *uuid.UUID // else deliver to the members of this space
	Data    any        // JSON payload; with both ids nil the event goes to every authenticated stream
}

type Hub struct{ /* ... */ }

// NewHub delivers through Postgres LISTEN/NOTIFY, so an event published by any process (server or
// worker) reaches the SSE streams of every process. A trigger turns each `changes` row into a
// node.changed notification. Every process that publishes or streams runs Run.
func NewHub(pool *pgxpool.Pool, log *slog.Logger) *Hub
func (h *Hub) Run(ctx context.Context) error
func (h *Hub) Publish(e Event)
```

| Evento | Dados | Quem publica |
|---|---|---|
| `node.changed` | `space_id`, `node_id`, `op`, `seq` | P02 |
| `pipeline.progress` | `node_id`, `version_id`, `status`, `stages` | P02 (`pipeline.Runs`) |
| `note.updated` | `node_id`, `note_id`, `transcript_status` | P05 |
| `ai.status` | `roles` (a mesma forma de `GET /v1/ai/status`) | P04 |
| `index.progress` | `state`, `coverage`, `done`, `total` | P06 |

### 4.8 `jobs` (P02)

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

// A Handler returns nil on success. Park(reason) parks the job without consuming an attempt
// until Release(reason). RetryAfter reschedules it and consumes an attempt. Any other error is
// retried with exponential backoff until MaxAttempts, then the job is marked failed.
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
	Payload   any       // JSON-encoded
	Priority  int       // one of the Priority constants
	RunAt     time.Time // zero means now
	UniqueKey string    // at most one queued or parked job per (Kind, UniqueKey); enqueueing again moves RunAt and keeps the higher priority, which is how debouncing works
	NodeID    *uuid.UUID
}

type Queue struct{ /* ... */ }

func (q *Queue) Register(kind string, h Handler, opts KindOptions)
func (q *Queue) Enqueue(ctx context.Context, p EnqueueParams) (uuid.UUID, error)
func (q *Queue) EnqueueTx(ctx context.Context, tx pgx.Tx, p EnqueueParams) (uuid.UUID, error)
func (q *Queue) Release(ctx context.Context, reason string) (released int, err error)
// Every runs fn at the given interval on exactly one worker at a time (Postgres advisory lock).
func (q *Queue) Every(name string, interval time.Duration, fn func(ctx context.Context) error)
func (q *Queue) Run(ctx context.Context) error // blocks until ctx is done
```

Entrega pelo menos uma vez (P02 parte B): o batimento de um worker renova só os jobs que aquele processo está executando. Uma linha `running` que ninguém executa (o worker morreu, não conseguiu gravar o desfecho ou perdeu a resposta do `ClaimJobs`) é retomada depois de `StaleAfter` (1 min) por qualquer worker: por `(Kind, UniqueKey)`, o job mais novo volta à fila e os demais terminam como substituídos; havendo já um job `queued` ou `parked` com a chave, todos terminam. A tentativa gasta continua gasta. Todo handler é, portanto, idempotente.

Motivos de espera (`Park`), como texto: `model:<role>` (função configurada e fora do ar), `nomodel:<role>` (função sem modelo), `budget:<role>` (orçamento esgotado). O P04 chama `Release` quando o estado de uma função muda.

Tipos de job e donos: `probe`, `import` (P02 parte B, que também agenda `files.PurgeExpired` e `files.PruneVersions` com `Every`); `extract_text`, `transcribe`, `describe`, `analyze`, `chunk`, `note_transcribe` (P05); `index_backfill`, `reindex` (P06).

### 4.9 `pipeline`: execuções e artefatos (P02), estágios de IA (P05)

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

type Runs struct{ /* ... */ }

// Start creates the run for a new version with only the probe stage pending.
func (r *Runs) Start(ctx context.Context, tx pgx.Tx, nodeID, versionID uuid.UUID) error
// AddStages registers further stages for a run (P05 calls it after probe, with the stages that apply to the media kind).
func (r *Runs) AddStages(ctx context.Context, versionID uuid.UUID, stages map[string]StageState) error
// SetStage updates one stage, recomputes Status (spec §10) and publishes pipeline.progress.
func (r *Runs) SetStage(ctx context.Context, versionID uuid.UUID, stage string, state StageState, reason string) error
func (r *Runs) Get(ctx context.Context, versionID uuid.UUID) (Run, bool, error)

type Artifacts struct{ /* ... */ }

// Put stores a JSON document for (version, kind), replacing any previous one. Large documents are
// kept gzip-compressed in Postgres, so artifacts need no blob guard and cascade with their version.
func (a *Artifacts) Put(ctx context.Context, versionID uuid.UUID, kind string, doc any) error
func (a *Artifacts) Get(ctx context.Context, versionID uuid.UUID, kind string, out any) (found bool, err error)

// AfterProbe lets a later plan react when probe finishes; P05 registers the function that plans the AI stages.
func (r *Runs) AfterProbe(fn func(ctx context.Context, nodeID, versionID uuid.UUID, p Probe) error)
```

Artefatos e suas formas:

```go
// kind "probe" — written by P02. Probe.UnmarshalJSON gives back the Go types JSON loses for the
// typed Extra keys: orientation, frames, sample_rate, channels and rotation as int, bit_rate as
// int64, probe_errors as []string. A plan that adds a typed Extra key adds it there; any other key
// comes back as encoding/json decodes it (float64, string, bool, []any, map[string]any).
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

// kind "text" — written by P05
type TextDoc struct {
	Pages     []TextPage
	Truncated bool
}
type TextPage struct {
	Page        int // 1-based; 1 for formats without pages
	Text        string
	NeedsVision bool // no text layer; sent to describe
}

// kind "transcript" — written by P05
type Transcript struct {
	Language string
	Segments []TranscriptSegment
}
type TranscriptSegment struct {
	StartMS int64
	EndMS   int64
	Text    string
}

// kind "visual" — written by P05
type Visual struct {
	Items []VisualItem
}
type VisualItem struct {
	Page        *int   // images and scanned pages
	StartMS     *int64 // video windows
	EndMS       *int64
	Caption     string
	Description string
	VisibleText string
	Objects     []string
}
```

### 4.10 `ai` e `fakeai` (P04)

```go
package ai

type Role string

const (
	RoleChat   Role = "chat"
	RoleVision Role = "vision"
	RoleASR    Role = "asr"
	RoleEmbed  Role = "embed"
	RoleRerank Role = "rerank"
)

// Use selects the per-use settings of a role (spec §9.8).
type Use string

const (
	UseAnalyze       Use = "analyze"        // chat
	UseQuery         Use = "query"          // chat, query understanding
	UseAsk           Use = "ask"            // chat
	UseDescribeImage Use = "describe_image" // vision
	UseDescribeVideo Use = "describe_video" // vision
)

var (
	ErrNoModel     = errors.New("ai: the role has no model")              // not configured
	ErrUnavailable = errors.New("ai: the role's model is unavailable")    // configured, unhealthy
	ErrBudget      = errors.New("ai: the daily budget is exhausted")      // background work only
	ErrInvalidOutput = errors.New("ai: the model output did not validate") // after the repair attempts
	// ErrPromptTooLong: after capping, fewer than MinOutputTokens remain for the answer; no request is sent.
	ErrPromptTooLong = errors.New("ai: the prompt leaves no room for the answer in the model's context window")
)

// MinOutputTokens is the smallest answer budget Chat and ChatStream accept after capping.
const MinOutputTokens = 64

// PendingWork reports how much background work waits for a role; the pipeline (P05) registers it
// through Service.SetPendingWork so the estimate shown before binding a role counts real calls.
type PendingWork func(ctx context.Context, role Role) (calls int64, units float64, err error)

// ParkReason maps the three availability errors to the jobs.Park reason for role ("model:vision",
// "nomodel:asr", "budget:chat"). ok is false for any other error.
func ParkReason(role Role, err error) (reason string, ok bool)

type Part struct { // exactly one field set
	Text      string
	ImageJPEG []byte
	AudioWAV  []byte
}

type Message struct {
	Role  string // "user" | "assistant"
	Parts []Part
}

type ChatRequest struct {
	Use        Use
	System     string
	Messages   []Message
	Schema     json.RawMessage // optional JSON Schema; the reply is validated against it and returned in ChatResponse.JSON
	Background bool            // pipeline work: counts against the ingestion budget
}

type Usage struct {
	InputTokens  int
	OutputTokens int
	AudioSeconds float64
	Documents    int
}

type ChatResponse struct {
	Text  string
	JSON  json.RawMessage
	Model string
	Usage Usage
}

type Limits struct {
	ContextTokens       int
	MaxOutputTokens     int
	MaxImages           int // per request
	MaxImageEdge        int // pixels, longest side
	EmbedMaxInputTokens int
	RerankMaxDocs       int
	ASRMaxClipSeconds   int
}

type EmbedKind string

const (
	EmbedQuery    EmbedKind = "query"
	EmbedDocument EmbedKind = "document"
)

// EmbedModel identifies an embedding model for the index fingerprint (spec §12.4).
type EmbedModel struct {
	ID            uuid.UUID // ai_models row
	Family        string    // catalog family, or the provider's model name when unknown to the catalog
	Dimension     int       // after any configured reduction
	FormatVersion string    // changes when the query/document formatting changes
}

type RerankResult struct {
	Scores []float64 // Scores[i] belongs to docs[i]
	Cutoff float64   // the calibrated relevance cut-off of the bound reranker
}

type RoleStatus struct {
	Role      Role
	Bound     bool
	Available bool
	Locality  string // "local" | "external" | ""
	Provider  string // display label of the connection
	Model     string
	Reason    string // why it is unavailable, when it is
}

type Service struct{ /* ... */ }

// role is RoleChat or RoleVision. Both cap the requested output to what the model's context
// window leaves after the prompt (and to the per-use maximum).
func (s *Service) Chat(ctx context.Context, role Role, req ChatRequest) (ChatResponse, error)
// ChatStream calls onDelta with answer text only (reasoning blocks already removed, spec §9.8),
// sequentially on the calling goroutine, and never after it returns.
func (s *Service) ChatStream(ctx context.Context, role Role, req ChatRequest, onDelta func(text string)) (ChatResponse, error)

func (s *Service) EmbedModel(ctx context.Context) (EmbedModel, bool)
func (s *Service) EmbedModelByID(ctx context.Context, id uuid.UUID) (EmbedModel, bool)
// Embed returns L2-normalised vectors already reduced to the model's configured dimension.
// model is an ai_models id, so that an index target can keep using the model it was built with.
func (s *Service) Embed(ctx context.Context, model uuid.UUID, kind EmbedKind, texts []string, background bool) ([][]float32, error)

func (s *Service) Rerank(ctx context.Context, query string, docs []string) (RerankResult, error)

// Transcribe takes a mono 16 kHz WAV file no longer than Limits(RoleASR).ASRMaxClipSeconds.
func (s *Service) Transcribe(ctx context.Context, wavPath, languageHint string, background bool) (text, language string, err error)

// Limits reports the bound model's limits. For a reranker bound through the rerank-llm adapter,
// RerankMaxDocs is 30 unless the model's profile says less (spec §13.2); search uses it as the
// number of rerank candidates.
func (s *Service) Limits(role Role) (Limits, bool)
func (s *Service) Status(role Role) RoleStatus
func (s *Service) Statuses() []RoleStatus
func (s *Service) QueryUnderstandingEnabled() bool
// SetPendingWork registers the pipeline's backlog counter (P05 calls it at wiring time).
func (s *Service) SetPendingWork(fn PendingWork)
// Subscribe registers a callback for changes in a role's binding or availability.
func (s *Service) Subscribe(fn func(RoleStatus))
```

```go
package fakeai

// Server is an in-process, deterministic implementation of the protocols the adapters speak.
//   - chat: when the prompt contains "FAKE:<name>" the reply is the script registered under that
//     name; otherwise, with a schema, a minimal valid instance of it; otherwise the last user text.
//   - embeddings: hashed bag-of-words vectors, so texts sharing words are close; 64 dimensions.
//   - rerank: fraction of query terms present in the document, in [0, 1]; cut-off 0.2.
//   - transcription: the text registered for the audio's SHA-256, or "fake transcript".
type Server struct{ /* ... */ }

func New() *Server
func (s *Server) URL() string
func (s *Server) Close()
func (s *Server) Script(name, reply string)
func (s *Server) ScriptAudio(wavSHA256, text string)
func (s *Server) Down(role ai.Role, down bool) // simulate an outage of one role

// NewService returns an ai.Service with all five roles bound to a fresh Server, for tests of other packages.
func NewService(t testing.TB, st *store.Store) (*ai.Service, *Server)
```

O comando `sfm fakeai --addr :9099` sobe o mesmo servidor para a pilha de desenvolvimento.

### 4.11 `analysis`, `notes` e chunks (P05)

```go
package analysis

type Entities struct {
	People        []string
	Organizations []string
	Places        []string
	Products      []string
}

type Analysis struct {
	NodeID        uuid.UUID
	VersionID     uuid.UUID
	Title         string
	Summary       string
	Category      string // taxonomy key
	DocType       string
	Language      string
	Entities      Entities
	KeyDates      []KeyDate // {Date string (YYYY-MM-DD); Label string}
	Amounts       []Amount  // {Value float64; Currency string; Label string}
	Sensitivity   string    // none | personal | financial | health | credentials
	SuggestedName string
	Model         string
	UpdatedAt     time.Time
}

// Category is one entry of the editable taxonomy (spec §10). Key is the stable key the model
// chooses ("finance", "legal"...); P05 adds whatever else it needs, such as display labels.
type Category struct {
	Key string
	// ...
}

type Store struct{ /* ... */ }

func (s *Store) Get(ctx context.Context, nodeID uuid.UUID) (Analysis, bool, error)
// Taxonomy returns the current taxonomy, in display order. analyze uses it, and so does query
// understanding in search (P06).
func (s *Store) Taxonomy(ctx context.Context) ([]Category, error)
```

```go
package notes

type Note struct {
	ID               uuid.UUID
	NodeID           uuid.UUID
	AuthorID         uuid.UUID
	Kind             string // "text" | "voice"
	Text             string // the text, or the transcript (user-corrected when edited)
	TranscriptStatus string // "" for text; pending | done | failed | no_model for voice
	DurationMS       *int64
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

type Service struct{ /* ... */ }

func (s *Service) ForNode(ctx context.Context, nodeID uuid.UUID) ([]Note, error)
```

```go
package pipeline // chunks live next to the pipeline that produces them

type ChunkKind string

const (
	ChunkContent    ChunkKind = "content"
	ChunkTranscript ChunkKind = "transcript"
	ChunkVisual     ChunkKind = "visual"
	ChunkNote       ChunkKind = "note"
)

type Locator struct {
	Page    *int       `json:"page,omitempty"`
	StartMS *int64     `json:"start_ms,omitempty"`
	EndMS   *int64     `json:"end_ms,omitempty"`
	NoteID  *uuid.UUID `json:"note_id,omitempty"`
}

type Chunk struct {
	ID        uuid.UUID
	NodeID    uuid.UUID
	VersionID *uuid.UUID
	NoteID    *uuid.UUID
	Kind      ChunkKind
	Ordinal   int
	Heading   string // section title; embedded together with Text
	Text      string
	Locator   Locator
}

type Chunks struct{ /* ... */ }

func (c *Chunks) ForNode(ctx context.Context, nodeID uuid.UUID) ([]Chunk, error)
func (c *Chunks) ByIDs(ctx context.Context, ids []uuid.UUID) ([]Chunk, error)
// Page iterates every chunk in id order, for index backfills.
func (c *Chunks) Page(ctx context.Context, afterID uuid.UUID, limit int) ([]Chunk, error)
func (c *Chunks) Count(ctx context.Context) (int64, error)
```

Exceção à regra de UUIDv7: o id de um chunk é derivado do conteúdo do trecho (UUID determinístico), para que refazer os trechos de um arquivo que não mudou mantenha os mesmos ids e, portanto, os mesmos pontos no Qdrant. A análise (`analyses`) tem uma linha por arquivo, não por versão, para que as correções do usuário sobrevivam a uma versão nova.

O cartão do arquivo **não** é uma linha de `chunks`. Ele depende de nome, caminho, tags e análise, que mudam sem a versão mudar; por isso o P06 o monta na hora de sincronizar, a partir de `files`, `analysis` e `notes`. O ponto do cartão em `sfm_chunks` tem id `uuid.NewSHA1(index.CardNamespace, nodeID[:])`, e o ponto do arquivo em `sfm_files` tem id igual ao do nó.

Sempre que o P05 grava ou apaga chunks de um nó, grava `changes.ChunksChanged` na mesma transação; ao gravar uma análise, `changes.AnalysisChanged`; ao mexer em notas, `changes.NotesChanged`.

### 4.12 `search` (P06) e Perguntar (P07)

```go
package search

type DateRange struct {
	Field string // "created_at" | "updated_at" | "captured_at"
	From  *time.Time
	To    *time.Time
}

type Filters struct {
	FolderID   *uuid.UUID
	MediaKinds []string
	Categories []string
	Tags       []string
	MIME       []string
	Language   string
	HasNotes   *bool
	Date       *DateRange
}

type Request struct {
	Query             string
	SpaceIDs          []uuid.UUID // empty means every space the principal can read
	Filters           Filters
	SkipUnderstanding bool // the user removed an inferred filter chip: do not infer again
	Limit             int  // files, default 20
	Cursor            string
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
	File    files.FileView // already hydrated, so handlers do not hydrate twice
	Score   float64
	Matches []Match // best first, at most 3
}

type Result struct {
	Hits       []Hit
	Applied    Filters // what was actually applied, inferred filters included
	Inferred   Filters // the subset that came from query understanding
	Degraded   []Degraded
	Timings    map[string]time.Duration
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

// FiltersFromAPI converts the contract's SearchFilters schema (generated type) into Filters,
// validating it; apperr.Invalid on a bad value. P07 uses it for the filters of a question.
func FiltersFromAPI(f gen.SearchFilters) (Filters, error)

type Service struct{ /* ... */ }

func (s *Service) Search(ctx context.Context, p auth.Principal, req Request) (Result, error)
// Passages runs the same pipeline and returns the best passages across files, for Ask.
func (s *Service) Passages(ctx context.Context, p auth.Principal, query string, spaceIDs []uuid.UUID, filters Filters, limit int) ([]Passage, []Degraded, error)
```

`POST /v1/ask` (P07) responde em SSE com estes eventos, nesta ordem: `sources` (a lista numerada de trechos que o modelo vai receber), zero ou mais `delta` (`{ "text": "..." }`), e por fim `done` ou `error` (um problema). O `done` é `{ "outcome": "answered" | "no_sources", "usage": { "input_tokens", "output_tokens" }, "degraded": [...], "citations": [...] }`, em que `citations` lista, em ordem crescente e sem repetição, os números de fonte que a resposta cita e que existem; o cliente só transforma em link os números dessa lista.

`sfm admin reindex` (P06) não recebe argumentos, nunca pede confirmação no terminal e funciona mesmo quando as coleções do alvo ativo não existem (por exemplo, depois de restaurar um backup, que não inclui o índice).

### 4.13 Rotas por plano

| Plano | Rotas (spec §8.3) |
|---|---|
| P01 | `/healthz`, `/readyz`, `/v1/server-info` |
| P02 parte A | `POST /v1/setup`, `GET /v1/setup` (público; `{ "needed": true }` enquanto não existe nenhum usuário), `/v1/auth/*`, `/v1/me`, sessões, `/v1/spaces`, `/v1/nodes/*`, `/v1/folders`, `/v1/files` (listagem), `GET /v1/files/{id}`, conteúdo, versões, tags, favoritos, lixeira, `/v1/uploads` (tus), `/v1/events`, admin de usuários |
| P02 parte B | miniatura (`GET /v1/files/{id}/thumbnail`), admin da fila; acrescenta `pipeline` ao schema `File` |
| P04 | `/v1/ai/status`, `/v1/admin/ai/*` |
| P05 | `/v1/files/{id}/text`, `/transcript`, `/reanalyze`, `PATCH /v1/files/{id}/analysis`, notas, admin da taxonomia; acrescenta `analysis` ao schema `File` |
| P06 | `/v1/search`, `/v1/suggest`, `/v1/files/{id}/similar`, admin do índice e da reindexação |
| P07 | `/v1/ask` |

O P02 acrescenta ao `ServerInfo` os limites (`limits.max_upload_bytes`) e cada plano acrescenta o seu nome a `features` quando a função fica disponível: `files` (P02), `ai` (P04), `ingestion` (P05), `search` (P06), `ask` (P07).

Schemas do contrato e donos. Um plano referencia o schema de outro por `$ref`, pelo nome; não o redefine.

| Plano | Schemas |
|---|---|
| P01 | `Problem`, `Health`, `ServerInfo` |
| P02 parte A | `User`, `Session`, `Space`, `Node`, `File`, `FileVersion`, `Tag`, e as páginas `NodePage`, `FilePage` |
| P02 parte B | `PipelineStatus`, `QueueStats` |
| P04 | `AiRoleStatus`, `AiPreset`, `AiConnection`, `AiModel`, `AiRoleBinding`, `AiProbe`, `AiUsage` |
| P05 | `Analysis`, `Note`, `Locator`, `Transcript`, `Taxonomy`, `FileReanalyzeRequest`, `ReanalyzeRequest`, `ReanalyzeEstimate` |
| P06 | `SearchRequest`, `SearchFilters`, `SearchDateRange`, `SearchResponse`, `SearchHit`, `SearchMatch`, `Degraded`, `IndexStatus`, `IndexTarget`, `IndexEstimate`, `ReindexRequest` |
| P07 | `AskRequest`, `AskSource`, `AskSourcesEvent`, `AskDeltaEvent`, `AskUsage`, `AskDoneEvent` |

`Locator` no contrato tem os mesmos campos de `pipeline.Locator` (`page`, `start_ms`, `end_ms`, `note_id`). `SearchHit` contém um `File` e a lista de `SearchMatch`.

### 4.14 Acréscimos finais de API

Fixados na revisão final, para fechar lacunas da spec que nenhum plano cobria:

- **`File.notes_count`** (P05): inteiro ≥ 0, opcional no schema, preenchido por `toFile`/`Hydrate` com quantas notas o arquivo tem.
- **`ServerInfo.limits.note_max_duration_ms`** (P05): a duração máxima de uma nota de voz, de `SFM_NOTE_MAX_DURATION`. O app para a gravação nesse limite.
- **`POST /v1/admin/reanalyze`** (P05; só admin; tag `insights`; `operationId: reanalyzeFiles`): corpo `ReanalyzeRequest { space_id?: uuid, category?: string, dry_run?: boolean }`, com `dry_run` opcional e padrão `true`. Com `dry_run` verdadeiro ou ausente, responde 200 com `ReanalyzeEstimate { files: integer, calls: integer, input_tokens: integer, external: boolean, queued?: integer }`, sem enfileirar nada. Só com `dry_run: false` responde 202 com o mesmo corpo mais `queued` e enfileira `analyze`, com prioridade de fundo, para cada arquivo vivo que casa com o filtro; as correções do usuário continuam valendo (spec §10). O app sempre pede a estimativa e a confirmação antes de mandar sem `dry_run` (spec §9.6). É o caminho depois de trocar o modelo de chat ou editar a taxonomia.
- **`sfm admin import`** (P02 parte B): antes de copiar, imprime quantos arquivos e bytes vai importar, por tipo de mídia; com `--dry-run`, só imprime.

## 5. Infra

- **P03** é dono de `infra/models/` inteiro e do workflow `.github/workflows/infra.yml` (validação dos Compose e lint dos scripts, spec §15.4), e não toca em `server/`. Ele não presume acesso aos hosts: a primeira tarefa é o inventário, rodado por SSH com chave. Os arquivos por host ficam fora do git.
- **P11** é dono do perfil de produção em `infra/compose/prod/`, de `infra/scripts/backup.sh` e `restore.sh`, e de `docs/hosting/`. Como roda por último no servidor, pode ajustar o estágio de build de `server/Dockerfile` e o job `image` de `.github/workflows/server.yml`.
- **Releases.** O workflow do P11 cria a release do GitHub numa tag de versão e publica a imagem do servidor. Os workflows de release dos apps (P10) só anexam artefatos a essa release; não a criam.
- Portas padrão das funções de IA locais: `chat` 8000, `embed` 8001, `rerank` 8002, `asr` 8003.

## 6. Apps

### 6.1 Estrutura e donos

Workspace Dart com raiz em `apps/`:

```
apps/
  pubspec.yaml             raiz do workspace
  .fvmrc                   versão fixada do Flutter
  analysis_options.yaml    lints compartilhados
  shared/sfm_api/          cliente da API
  shared/sfm_core/         domínio, sessão, repositórios, transferências, cache
  shared/sfm_ui/           sistema de design
  shared/sfm_app/          telas, rotas, traduções, runSfm
  shared/sfm_platform/     código de plataforma compartilhado entre os projetos (P10)
  android/  ios/  macos/  windows/  linux/     um app Flutter por plataforma
```

Nomes dos projetos de plataforma: `sfm_android`, `sfm_ios`, `sfm_macos`, `sfm_windows`, `sfm_linux`. Id do app: `com.syvoray.sfm`. Nome exibido: `SFM`.

| Plano | Dono de |
|---|---|
| P08 | O workspace, os lints, `sfm_api`, `sfm_core`, `sfm_ui`, `sfm_app` com tudo que depende só da API do P02 (conectar, criar o primeiro admin, entrar, início, navegador de pastas, detalhe do arquivo com prévias, favoritos, lixeira, envios, ajustes, admin de usuários), o projeto `apps/android` em forma mínima (seletor de arquivos e transferências em primeiro plano), os alvos `make apps-*` e o workflow `apps` com análise, testes e build de Android. |
| P09 | Tudo que depende das APIs de P04 a P07, acrescentado aos pacotes compartilhados: indicador de origem da IA, assistente e administração da IA, uso e orçamento, estado do pipeline, insights, tags da IA, notas de texto e de voz, busca, Perguntar, parecidos, e as telas de admin da fila, do índice e da taxonomia. |
| P10 | Os projetos `ios`, `macos`, `windows` e `linux`; completar o `android`; a implementação de `PlatformServices` em cada um; empacotamento, assinatura por segredos do CI e workflows de release por plataforma. |

Regra: nenhum código de tela vive num projeto de plataforma. O projeto de plataforma tem o `main.dart`, a implementação de `PlatformServices`, o diretório nativo e a configuração.

### 6.2 Interfaces entre os planos dos apps

```dart
// package:sfm_core/platform.dart — P08 define, P10 implementa em cada plataforma, P09 usa.

enum SfmPlatform { android, ios, macos, windows, linux }

class PlatformCapabilities {
  const PlatformCapabilities({
    required this.dragAndDrop,
    required this.folderUpload,
    required this.backgroundTransfers,
    required this.shareIntake,
    required this.revealInFileManager,
    required this.saveAs,
  });
  final bool dragAndDrop;
  final bool folderUpload;
  final bool backgroundTransfers;
  final bool shareIntake;
  final bool revealInFileManager;
  final bool saveAs;
}

abstract interface class PlatformServices {
  SfmPlatform get platform;
  PlatformCapabilities get capabilities;

  /// Files or text shared into the app, at launch or while it runs.
  Stream<List<IncomingShare>> get incomingShares;

  Future<List<PickedFile>> pickFiles({bool allowMultiple = true});

  /// Null when the platform cannot pick folders or the user cancelled.
  Future<PickedFolder?> pickFolder();

  /// Desktop "save as". Null on platforms without it or when cancelled.
  Future<String?> pickSaveLocation(String suggestedName);

  Future<void> openWith(String localPath);
  Future<void> revealInFileManager(String localPath);

  BackgroundTransfers get backgroundTransfers;

  /// Asks for the microphone when needed. False when the user refused.
  Future<bool> ensureMicrophonePermission();

  Future<void> notify(SfmNotification notification);
}

abstract interface class BackgroundTransfers {
  /// Uploads and downloads that keep going when the app is suspended, where the system allows it.
  Future<void> enqueueUpload(UploadTask task);
  Future<void> enqueueDownload(DownloadTask task);
  Stream<TransferUpdate> get updates;
  Future<void> cancel(String taskId);
}
```

```dart
// package:sfm_app/sfm_app.dart — P08
Future<void> runSfm(PlatformServices services);
```

Tipos de `sfm_core` que cruzam a fronteira entre o P08 e o P10 (o P10 já foi escrito com estas formas; o P08 as adota):

```dart
class PickedFile { const PickedFile({required String path, required String name, required int size, required DateTime modified, String? mimeType, bool temporary = false}); } // temporary: a copy the platform made for the pick (Android's picker), deleted by the TransferManager once its upload is done or canceled (P08 final review)
class PickedFolderEntry { const PickedFolderEntry({required String relativePath, required bool isDirectory, required int size, required DateTime modified}); }
class PickedFolder { const PickedFolder({required String path, required String name, required List<PickedFolderEntry> entries, required int skipped}); }
// IncomingShare has three forms: a file (PickedFile), a folder (PickedFolder) or text (String).
class UploadTask { const UploadTask({required String id, required String localPath, required Uri uploadUrl, required int size, required int offset, required String displayName}); }
class DownloadTask { const DownloadTask({required String id, required Uri url, required String destinationPath, required String displayName}); }
enum TransferState { queued, running, completed, failed, canceled }
class TransferUpdate { const TransferUpdate({required String taskId, required TransferState state, required int bytesDone, required int bytesTotal, String? errorCode, String? fileId}); }
class SfmNotification { const SfmNotification({required String id, required String title, required String body}); }
```

Fluxo de envio: o P08 cria o upload tus (`POST /v1/uploads` com o token de acesso e os metadados) e entrega a URL devolvida e o deslocamento a `BackgroundTransfers`; dali em diante só a URL é usada, sem `Authorization`. O `PATCH` que conclui o upload, e um `HEAD` num upload concluído, devolvem `Sfm-File-Id` e `Sfm-Version-Id` (P02 parte A). No desktop `backgroundTransfers` é falso: o que não terminou é retomado na abertura seguinte, a partir do deslocamento que o servidor informa.

O `main.dart` de cada plataforma é só `void main() => runSfm(<Plataforma>PlatformServices());`, com a classe em `apps/<plataforma>/lib/<plataforma>_platform_services.dart`. O P08 entrega em `sfm_core` um `FakePlatformServices` para testes e, em `apps/android/lib`, o `AndroidPlatformServices` mínimo; o P10 o completa.

**Modelos de domínio** ficam em `sfm_core` com o prefixo `Sfm` (`SfmNode`, `SfmFile`, `SfmSpace`, `SfmUser`, `SfmTag`, e no P09 `SfmAnalysis`, `SfmNote`, `SfmSearchHit`…). O código gerado do contrato fica em `sfm_api/lib/src/generated/`, é versionado, e só `sfm_api` e os mapeadores de `sfm_core` o enxergam. Isso também evita a colisão do schema `File` com `dart:io`.

**Fachada da API** (`package:sfm_api/sfm_api.dart`): a classe `SfmApi`, com um grupo por área (`auth`, `nodes`, `files`, `tags`, `admin` no P08; `ai`, `notes`, `search`, `ask` no P09), mais `TusUploader` e `EventStream`.

**Provedores Riverpod**, pelo nome:

| Plano | Provedores |
|---|---|
| P08 | `platformServicesProvider`, `serverConnectionProvider`, `sessionControllerProvider`, `apiProvider`, `eventStreamProvider`, `nodesRepositoryProvider`, `filesRepositoryProvider`, `tagsRepositoryProvider`, `transferManagerProvider`, `localCacheProvider`, `settingsControllerProvider`, `serverInfoProvider` |
| P09 | `aiStatusProvider`, `aiAdminRepositoryProvider`, `analysisRepositoryProvider`, `notesRepositoryProvider`, `searchRepositoryProvider`, `askControllerProvider`, `pipelineStatusProvider` |

**Rotas** (go_router):

| Plano | Rotas |
|---|---|
| P08 | `/connect`, `/setup`, `/login`, `/home`, `/browse/:nodeId`, `/file/:nodeId` (parâmetros `tab`, `page`, `t` em milissegundos), `/favorites`, `/trash`, `/transfers`, `/settings`, `/admin/users` |
| P09 | `/search` (parâmetro `q`), `/ask`, `/admin/ai`, `/admin/ai/setup`, `/admin/usage`, `/admin/queue`, `/admin/index`, `/admin/taxonomy` |

**Pontos de extensão** que o P08 deixa prontos, para o P09 acrescentar sem reestruturar. Cada um é um provedor que devolve uma lista e que o P09 estende:

```dart
// package:sfm_app/extension_points.dart — P08

class FileDetailTab {
  const FileDetailTab({required this.id, required this.label, required this.builder});
  final String id;                                   // 'preview', 'details', 'versions' (P08); 'insights', 'notes' (P09)
  final String Function(BuildContext) label;
  final Widget Function(BuildContext, SfmFile) builder;
}
final fileDetailTabsProvider = Provider<List<FileDetailTab>>(...);

/// Small widgets shown on a file tile or row: category chip, pipeline state (P09).
final fileBadgeBuildersProvider = Provider<List<Widget? Function(BuildContext, SfmFile)>>(...);

/// Widgets shown in the shell's status area: the AI origin indicator (P09).
final shellStatusBuildersProvider = Provider<List<WidgetBuilder>>(...);

class AdminSection {
  const AdminSection({required this.route, required this.label, required this.icon});
  final String route;
  final String Function(BuildContext) label;
  final IconData icon;
}
final adminSectionsProvider = Provider<List<AdminSection>>(...);

/// What the home search field does on submit. P08: opens a screen saying search needs the
/// server's search feature. P09: opens /search.
final searchSubmitHandlerProvider = Provider<void Function(BuildContext, String query)>(...);
```

O P08 decide o que mostrar com base em `features` de `GET /v1/server-info`: um servidor sem `search` ou sem `ai` não mostra as entradas correspondentes.

### 6.3 Sistema de design (P08; o P09 acrescenta componentes)

- `SfmTokens` (cores, espaçamento em múltiplos de 4, raios, escala tipográfica, durações) e `SfmTheme.light()` / `SfmTheme.dark()`, sobre Material 3.
- Larguras: até 599 barra inferior e telas empilhadas; de 600 a 1199 trilho lateral; a partir de 1200 barra lateral; lista e detalhe lado a lado a partir de 900.
- Componentes do P08: `SfmAdaptiveScaffold`, `SfmBreadcrumbs`, `SfmFileTile`, `SfmFileRow`, `SfmThumbnail`, `SfmChip`, `SfmStatusBadge`, `SfmSearchField`, `SfmBanner`, `SfmEmptyState`, `SfmErrorView`, `SfmCommandPalette`.
- Componentes do P09: `SfmAiOriginBadge`, `SfmAudioRecorder`, `SfmWaveform`, `SfmTranscriptView`, `SfmCitationChip`, `SfmStreamedText`.
- O P08 entrega uma galeria dos componentes nos dois temas e imagens de referência das telas principais, para o dono reagir à identidade visual.

### 6.4 Convenções dos apps

- Estado com Riverpod, rotas com go_router, HTTP com dio, cache local com drift, tokens no armazenamento seguro do sistema. Versões exatas e licenças são resolvidas e registradas no P08; o P09 e o P10 usam as mesmas.
- Traduções com `flutter gen-l10n`, arquivos ARB para `en` e `pt` (português do Brasil). Nenhum texto de interface fora dos ARB.
- Testes: unitários e de widget com `flutter_test`; imagens de referência para `sfm_ui`; testes de integração no emulador Android contra um servidor falso em Dart que o P08 entrega em `sfm_api` (`package:sfm_api/testing.dart`) e que o P09 estende.
- O Flutter não está instalado na máquina de desenvolvimento. A primeira tarefa do P08 é instalá-lo e fixar a versão; nada nos planos dos apps pôde ser executado, então tudo que importa vai em "A verificar no início".
- HTTP sem TLS é aceito em rede local, com aviso visível (spec §16).
- Alvos `make`: `apps-bootstrap`, `apps-generate`, `apps-analyze`, `apps-test`, `apps-build-android` (P08); os de build e empacotamento das outras plataformas (P10).
