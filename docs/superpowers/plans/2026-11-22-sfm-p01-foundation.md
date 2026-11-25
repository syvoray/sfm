# SFM P01 — Fundação do monorepo e esqueleto do servidor — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Deixar o monorepo do SFM pronto para receber funcionalidades: convenções, CI, contrato OpenAPI inicial e um servidor Go que sobe com Postgres, migra o banco e responde `/healthz`, `/readyz` e `/v1/server-info`.

**Architecture:** Um binário `sfm` em Go com subcomandos. HTTP com `net/http` da biblioteca padrão e tipos e interface de servidor gerados do contrato OpenAPI (oapi-codegen, modo strict). Postgres com pgx e consultas geradas por sqlc; migrações goose embutidas no binário. Ferramentas Go fixadas em `server/tools.mod`. Pilha de desenvolvimento em Docker Compose.

**Tech Stack:** Go 1.27 · oapi-codegen v2.9.0 · oapi-codegen/runtime v1.9.1 · kin-openapi v0.153.0 · sqlc v1.31.1 · goose v3.30.1 · pgx v5.13.0 · testcontainers-go v0.45.0 · google/uuid v1.6.0 · prometheus/client_golang v1.25.0 · golangci-lint v2.15.0 · actionlint v1.7.12 · go-licenses v2.0.1 · PostgreSQL 18 · Docker Compose v5 · GitHub Actions (`actions/checkout@v7`, `actions/setup-go@v7`)

**Spec:** `docs/superpowers/specs/2026-11-22-sfm-design.md` — este plano implementa a linha P01 do §19 e as partes de §7, §8.1, §8.3 (rotas de Sistema), §15.1, §15.4, §16, §17 e §18 que ela exige.

## Global Constraints

- Licença Apache-2.0. Todo arquivo-fonte começa com o cabeçalho de duas linhas da Task 1 (na sintaxe de comentário do arquivo).
- Dependências permitidas: Apache-2.0, MIT, BSD, ISC, Zlib, MPL-2.0. Nada GPL ou AGPL ligado ao código.
- Código, identificadores, comentários, mensagens de commit, README e API em inglês.
- Commits no formato Conventional Commits, sempre com `-s` (DCO).
- Módulo Go `github.com/syvoray/sfm/server`; binário `sfm`; Go 1.27.
- `api/openapi.yaml` (OpenAPI 3.0.3) é a fonte única do contrato. Código gerado é versionado e nunca editado à mão.
- API em JSON com campos `snake_case`; erros em `application/problem+json`; datas em RFC 3339 UTC.
- Identificadores são UUIDv7 gerados no servidor (`uuid.NewV7()`).
- Configuração só por variáveis `SFM_*`. Segredos nunca aparecem em log nem em mensagem de erro.
- Sem telemetria. Neste plano o servidor só faz chamadas de saída para o Postgres.
- Versões fixadas: as da seção Tech Stack, resolvidas em 2026-11-22. Só use outra se a fixada não compilar, e registre o motivo na mensagem do commit.
- Trabalho no branch `p01-foundation`, criado a partir do commit inicial em `main`.

## Review Focus

Falhas que a spec implica e que mais provavelmente mordem quem usa. Cada linha aponta o teste que a prende.

1. **Postgres fora do ar na subida ou durante a execução.** Esperado: `serve` tenta conectar até `SFM_DB_CONNECT_TIMEOUT` e sai com erro claro e código 1; em execução, `/readyz` responde 503 e `/healthz` continua 200. Testes: `TestOpenFailsWithClearErrorWhenUnreachable` e `TestReadyReflectsDatabaseState` (Task 6), `TestServeUnreachableDatabaseExits1` (Task 7), passos 7 e 8 do `smoke.sh` (Task 9).
2. **Configuração ausente ou inválida.** Esperado: uma linha de erro que nomeia a variável, código de saída 2, e a senha da URL do banco nunca impressa. Testes: `TestLoadRejectsBadValues` (Task 3), `TestServeWithoutDatabaseURLExits2` (Task 7).
3. **Rota ou método desconhecido.** Esperado: `problem+json` 404 ou 405 com `request_id`, nunca o texto padrão do Go. Testes: `TestUnknownRouteIsProblem404`, `TestWrongMethodIsProblem405` (Task 5).
4. **Pânico dentro de um handler.** Esperado: 500 em `problem+json` sem detalhes do pânico na resposta; o servidor continua atendendo. Teste: `TestRecoverAnswers500AndKeepsServing` (Task 4).
5. **Duas instâncias subindo ao mesmo tempo.** Esperado: as migrações rodam uma vez só e nenhuma instância falha. Teste: `TestMigrateConcurrentCallsApplyOnce` (Task 6).

## Fatos verificados em 2026-11-22

Testados nesta máquina, num diretório descartável, com Go 1.27:

- `go get -tool -modfile=tools.mod <pkg>@<versão>` seguido de `go tool -modfile=tools.mod <nome>` funciona para oapi-codegen, sqlc, golangci-lint e go-licenses, os quatro no mesmo `tools.mod`. A primeira execução compila a ferramenta (até ~15 s).
- **actionlint não pode entrar nesse `tools.mod`:** junto das outras ferramentas ele deixa de compilar, por conflito de versão de uma biblioteca YAML. Ele roda isolado com `go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12`, e nessa forma aprova os dois workflows da Task 10.
- O arquivo gerado pelo oapi-codegen começa com `//go:build go1.22`; a linha `// Code generated ... DO NOT EDIT.` é a quinta. Nos arquivos do sqlc ela é a primeira.
- O `docker-compose.yml` da Task 9 passa em `docker compose config -q`, e o `.golangci.yml` da Task 10 é aceito pelo golangci-lint 2.15.0.
- O contrato da Task 2 gera, no pacote `gen`: `Health{Status HealthStatus}` com as constantes `Ok` e `Ready`; `Problem{Code string; Detail *string; RequestId *string; Status int32; Title string; Type string}`; `ServerInfo{ApiVersion ServerInfoApiVersion; Commit string; Features []string; InstanceId openapi_types.UUID; Limits map[string]int64; MinClientVersion string; Name string; Version string}` com a constante `V1`; `StrictServerInterface` com `GetHealthz`, `GetReadyz`, `GetServerInfo`; as respostas `GetHealthz200JSONResponse`, `GetReadyz200JSONResponse`, `GetReadyz503ApplicationProblemPlusJSONResponse{ProblemApplicationProblemPlusJSONResponse}`, `GetServerInfo200JSONResponse`, `GetServerInfodefaultApplicationProblemPlusJSONResponse{Body Problem; StatusCode int}`; `NewStrictHandlerWithOptions(ssi, middlewares, StrictHTTPServerOptions{RequestErrorHandlerFunc, ResponseErrorHandlerFunc})`; `HandlerWithOptions(si, StdHTTPServerOptions{BaseRouter, ErrorHandlerFunc})`; `GetSpec()`.
- `openapi3filter.ValidateResponse` do kin-openapi valida corpos `application/problem+json` e rejeita status não declarado quando `Options.IncludeResponseStatus` é `true`.
- `(*http.ServeMux).Handler(r)` devolve padrão vazio tanto para 404 quanto para 405; no 405 o handler devolvido já define `Allow` (por exemplo `GET, HEAD`). Depois de `mux.ServeHTTP(w, r)`, um middleware externo que recebeu o mesmo `*http.Request` lê `r.Pattern` (por exemplo `GET /v1/items/{id}`).
- sqlc com a configuração da Task 6 gera `db.New(DBTX) *Queries`, `(*Queries).GetSetting(ctx, key string) ([]byte, error)` e `(*Queries).InsertSettingIfAbsent(ctx, InsertSettingIfAbsentParams) error`.
- goose: `goose.NewProvider(goose.DialectPostgres, *sql.DB, fs.FS, opts...)`, `(*Provider).Up(ctx) ([]*MigrationResult, error)`, `(*Provider).Status(ctx) ([]*MigrationStatus, error)`, `goose.WithSessionLocker(locker)` e `lock.NewPostgresSessionLocker()`. Rodado contra um Postgres real com a migração da Task 6: num banco novo, `Status` devolve a migração 1 (`00001_settings.sql`) como pendente, sem erro; dois `Up` simultâneos com o lock de sessão aplicam 1 e 0 migrações, sem erro, e quem perde a corrida espera cerca de 5 s pelo lock.
- testcontainers: `postgres.Run(ctx, "postgres:18", postgres.WithDatabase, postgres.WithUsername, postgres.WithPassword, postgres.BasicWaitStrategies())` e `(*PostgresContainer).ConnectionString(ctx, "sslmode=disable")`.
- `go tool -modfile=tools.mod go-licenses check ./... --ignore <prefixo do próprio módulo> --allowed_licenses=<lista>` sai com 0 e sem saída quando tudo é permitido, e com 1 e uma linha `Not allowed license '<id>' found for library '<pacote>'` por violação. Só olha dependências que entram no binário, não as de teste.
- A imagem `postgres:18` usa o volume em `/var/lib/postgresql` (não mais em `/var/lib/postgresql/data`).
- As imagens `golang:1.27-trixie`, `debian:trixie-slim` e `postgres:18` existem.
- `https://www.apache.org/licenses/LICENSE-2.0.txt` tem 202 linhas e SHA-256 `cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30`.
- Nesta máquina há `jq` e GNU Make 3.81; não há `shellcheck` (ele roda no CI).

## Mapa de arquivos

```
LICENSE  NOTICE  README.md  CONTRIBUTING.md  SECURITY.md      Task 1
.gitignore  .editorconfig  Makefile                            Task 1 (Makefile cresce nas Tasks 2, 9, 10)
scripts/check-license-headers.sh                               Task 1
scripts/tests/check-license-headers.test.sh                    Task 1
apps/README.md  infra/README.md                                Task 1
api/openapi.yaml                                               Task 2
server/go.mod  go.sum  tools.mod  tools.sum                    Task 2 (crescem depois)
server/Makefile                                                Task 2 (cresce nas Tasks 6, 7, 10)
server/internal/httpapi/oapi-codegen.yaml                      Task 2
server/internal/httpapi/gen/api.gen.go        (gerado)         Task 2
server/internal/httpapi/gen/spec_test.go                       Task 2
server/internal/buildinfo/buildinfo.go                         Task 3
server/internal/config/config.go  config_test.go               Task 3
server/internal/logging/logging.go  logging_test.go            Task 3
server/internal/httpapi/problem.go  problem_test.go            Task 4
server/internal/httpapi/middleware.go  middleware_test.go      Task 4
server/internal/httpapi/helpers_test.go                        Task 4
server/internal/httpapi/server.go  system.go                   Task 5
server/internal/httpapi/system_test.go  contract_test.go       Task 5
server/internal/testutil/pgtest/pgtest.go                      Task 6
server/sqlc.yaml                                               Task 6
server/internal/store/migrations/00001_settings.sql            Task 6
server/internal/store/queries/settings.sql                     Task 6
server/internal/store/db/                     (gerado)         Task 6
server/internal/store/store.go  migrate.go  instance.go        Task 6
server/internal/store/store_test.go  migrate_test.go  instance_test.go   Task 6
server/cmd/sfm/main.go                                         Task 7
server/internal/cli/cli.go  serve.go  migrate.go  healthcheck.go  cli_test.go  serve_test.go   Task 7
server/internal/metrics/metrics.go  metrics_test.go            Task 8
server/Dockerfile  server/.dockerignore                        Task 9
infra/compose/docker-compose.yml  infra/compose/.env.example   Task 9
infra/scripts/smoke.sh                                         Task 9
server/.golangci.yml                                           Task 10
.github/workflows/server.yml  .github/workflows/repo.yml       Task 10
```

Nos blocos de teste abaixo os `import` são omitidos; todos os testes são da biblioteca padrão (`testing`), sem framework de asserção.

---

### Task 1: Base do repositório e verificador de cabeçalho de licença

**Files:**
- Create: `LICENSE`, `NOTICE`, `README.md`, `CONTRIBUTING.md`, `SECURITY.md`, `.gitignore`, `.editorconfig`, `Makefile`, `apps/README.md`, `infra/README.md`
- Create: `scripts/check-license-headers.sh`
- Test: `scripts/tests/check-license-headers.test.sh`

**Interfaces:**
- Consumes: nada.
- Produces:
  - O cabeçalho que todo arquivo-fonte deste plano carrega (com `//`, `#` ou `--` conforme a linguagem; em scripts, logo depois do shebang):
    ```
    // SPDX-License-Identifier: Apache-2.0
    // Copyright 2026 The Syvoray File Master Authors
    ```
  - `scripts/check-license-headers.sh [DIR]` (DIR padrão `.`): examina os arquivos rastreados pelo git em DIR cujo nome casa com `*.go`, `*.dart`, `*.sh`, `*.sql`, `*.yaml`, `*.yml`, `Dockerfile`, `Dockerfile.*`, `Makefile`, `*.mk`. Um arquivo passa se alguma das 10 primeiras linhas contém `SPDX-License-Identifier: Apache-2.0` ou `Code generated`. Para cada arquivo reprovado imprime em stderr `missing SPDX header: <caminho relativo a DIR>`. Sai com 1 se houver algum, 0 se não.
  - `make check-headers` na raiz: roda o teste do verificador e depois o verificador no repositório.

- [ ] **Step 1: Commit inicial e branch de trabalho**

O repositório já foi criado com `git init -b main` e só tem `docs/` sem commit.

```bash
git add docs/
git commit -s -m "docs: add SFM design spec and implementation plans"
git switch -c p01-foundation
```

Expected: `git log --oneline | wc -l` imprime `1`; `git branch --show-current` imprime `p01-foundation`.

- [ ] **Step 2: Write the failing test**

`scripts/tests/check-license-headers.test.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

checker="$(cd "$(dirname "$0")/.." && pwd)/check-license-headers.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
cd "$tmp"
git init -q

printf '// SPDX-License-Identifier: Apache-2.0\npackage a\n' > good.go
printf 'package a\n' > bad.go
printf '//go:build go1.22\n\n// Package a.\n//\n// Code generated by x. DO NOT EDIT.\npackage a\n' > gen.go
printf '#!/usr/bin/env bash\n# SPDX-License-Identifier: Apache-2.0\n' > ok.sh
printf 'no header needed\n' > notes.txt
mkdir sub && printf 'services: {}\n' > sub/compose.yml
git add -A

fail() { echo "FAIL: $1" >&2; exit 1; }

set +e
out="$(bash "$checker" . 2>&1)"
code=$?
set -e

[ "$code" -eq 1 ] || fail "expected exit 1 when a header is missing, got $code"
grep -qx 'missing SPDX header: bad.go' <<<"$out" || fail "bad.go not reported: $out"
grep -qx 'missing SPDX header: sub/compose.yml' <<<"$out" || fail "sub/compose.yml not reported: $out"
for f in good.go gen.go ok.sh notes.txt; do
  if grep -q "$f" <<<"$out"; then fail "$f must not be reported: $out"; fi
done

git rm -q --cached bad.go sub/compose.yml
bash "$checker" . || fail "expected exit 0 when every covered tracked file has a header"
echo "PASS"
```

- [ ] **Step 3: Run test to verify it fails**

Run: `bash scripts/tests/check-license-headers.test.sh`
Expected: FAIL com `expected exit 1 when a header is missing, got 127` (o verificador ainda não existe).

- [ ] **Step 4: Implement `scripts/check-license-headers.sh`**

Conforme a interface acima. Liste os arquivos com `git -C "$dir" ls-files -z` e leia as 10 primeiras linhas de cada um com `head -n 10`.

- [ ] **Step 5: Run test to verify it passes**

Run: `bash scripts/tests/check-license-headers.test.sh`
Expected: última linha `PASS`, código de saída 0.

- [ ] **Step 6: Criar `LICENSE` e `NOTICE`**

```bash
curl -fsSL https://www.apache.org/licenses/LICENSE-2.0.txt -o LICENSE
shasum -a 256 LICENSE && wc -l LICENSE
```

Expected: `cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30  LICENSE` e `202 LICENSE`.

`NOTICE`, conteúdo exato:

```
Syvoray File Master
Copyright 2026 The Syvoray File Master Authors

This product is licensed under the Apache License, Version 2.0.
```

- [ ] **Step 7: Criar os demais arquivos da raiz**

Todos em inglês. O que cada um precisa conter:

- `README.md`: título `Syvoray File Master (SFM)`; a frase "Self-hosted file manager that understands your files with the AI you choose: local models or your own provider keys."; a linha "Status: early development. Not ready for production use."; uma seção "Repository layout" com uma tabela de uma linha para `api/`, `server/`, `apps/`, `infra/` e `docs/`; uma seção "License" apontando para `LICENSE`.
- `CONTRIBUTING.md`: pré-requisitos (Go 1.27, Docker com Compose v2 ou superior, GNU Make); idioma inglês; Conventional Commits com `git commit -s` e link para `https://developercertificate.org/`; a regra do cabeçalho SPDX e `make check-headers`; a regra de que código gerado é versionado e nunca editado à mão; a lista de licenças de dependência permitidas (a de Global Constraints); `make ci` como verificação antes de abrir um pull request.
- `SECURITY.md`: vulnerabilidades são relatadas em privado pelo GitHub (aba Security → Report a vulnerability), nunca em issue pública; versão suportada: o último commit de `main`, até a 1.0.
- `.gitignore`: `.env`, `.env.*`, `!.env.example`, `/server/bin/`, `*.test`, `coverage.out`, `.DS_Store`, `.idea/`, `.vscode/`, `infra/models/hosts/*.env`, `!infra/models/hosts/example.env`.
- `.editorconfig`: `root = true`; para `*`: `charset = utf-8`, `end_of_line = lf`, `insert_final_newline = true`, `trim_trailing_whitespace = true`, `indent_style = space`, `indent_size = 2`; para `*.go` e `Makefile`: `indent_style = tab`.
- `apps/README.md` e `infra/README.md`: três a cinco linhas cada dizendo o que vai morar ali (conforme §7, §14.1 e §15 da spec) e que o conteúdo chega em planos posteriores.

- [ ] **Step 8: Criar o `Makefile` da raiz e rodar a verificação**

```make
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors

.PHONY: check-headers

check-headers:
	bash scripts/tests/check-license-headers.test.sh
	bash scripts/check-license-headers.sh .
```

Run: `git add -A && make check-headers`
Expected: `PASS` e código de saída 0.

- [ ] **Step 9: Commit**

```bash
git add -A
git commit -s -m "chore: add repository foundation and license header check"
```

---

### Task 2: Contrato OpenAPI e código gerado

**Files:**
- Create: `api/openapi.yaml`
- Create: `server/go.mod`, `server/tools.mod` (e os `go.sum`, `tools.sum` resultantes)
- Create: `server/internal/httpapi/oapi-codegen.yaml`
- Create (gerado): `server/internal/httpapi/gen/api.gen.go`
- Create: `server/Makefile`
- Modify: `Makefile`
- Test: `server/internal/httpapi/gen/spec_test.go`

**Interfaces:**
- Consumes: cabeçalho SPDX (Task 1).
- Produces:
  - O pacote gerado `github.com/syvoray/sfm/server/internal/httpapi/gen`, com os nomes listados em "Fatos verificados".
  - `make -C server generate` (regenera a partir de `api/openapi.yaml`) e `make -C server test`.
  - Alvos `server-generate` e `server-test` na raiz.

- [ ] **Step 1: Criar o módulo e fixar o gerador**

```bash
mkdir -p server && cd server
go mod init github.com/syvoray/sfm/server
printf 'module github.com/syvoray/sfm/server/tools\n\ngo 1.27\n' > tools.mod
go get -tool -modfile=tools.mod github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0
```

Expected: `grep -c '^tool' tools.mod` imprime `1`; existe `tools.sum`.

- [ ] **Step 2: Write the failing test**

`server/internal/httpapi/gen/spec_test.go`:

```go
package gen_test

// loadContract reads the contract file itself. The copy embedded in the generated code is not
// byte-identical: the generator rewrites operation ids (getHealthz becomes GetHealthz).
func loadContract(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../api/openapi.yaml")
	if err != nil {
		t.Fatalf("load contract: %v", err)
	}
	return doc
}

func TestContractIsValidAndDeclaresSystemRoutes(t *testing.T) {
	spec := loadContract(t)
	if err := spec.Validate(context.Background()); err != nil {
		t.Fatalf("contract is invalid: %v", err)
	}
	if spec.OpenAPI != "3.0.3" {
		t.Errorf("openapi = %q, want 3.0.3", spec.OpenAPI)
	}
	want := map[string]string{
		"/healthz":        "getHealthz",
		"/readyz":         "getReadyz",
		"/v1/server-info": "getServerInfo",
	}
	for path, opID := range want {
		item := spec.Paths.Find(path)
		if item == nil || item.Get == nil {
			t.Errorf("GET %s is missing", path)
			continue
		}
		if item.Get.OperationID != opID {
			t.Errorf("%s operationId = %q, want %q", path, item.Get.OperationID, opID)
		}
	}
	problem := spec.Components.Schemas["Problem"].Value
	for _, f := range []string{"type", "title", "status", "code"} {
		if !slices.Contains(problem.Required, f) {
			t.Errorf("Problem.%s must be required", f)
		}
	}
}

// The generated code must come from the current contract: same set of paths.
func TestGeneratedCodeMatchesContractPaths(t *testing.T) {
	embedded, err := gen.GetSpec()
	if err != nil {
		t.Fatalf("GetSpec: %v", err)
	}
	contract := loadContract(t)
	for path := range contract.Paths.Map() {
		if embedded.Paths.Find(path) == nil {
			t.Errorf("path %s is in the contract but not in the generated code: run make server-generate", path)
		}
	}
	if got, want := len(embedded.Paths.Map()), len(contract.Paths.Map()); got != want {
		t.Errorf("generated code has %d paths, contract has %d: run make server-generate", got, want)
	}
}
```

- [ ] **Step 3: Run test to verify it fails**

Run: `cd server && go test ./internal/httpapi/gen/`
Expected: FAIL de compilação, porque o pacote `gen` ainda não existe.

- [ ] **Step 4: Criar `api/openapi.yaml`**

Conteúdo exato:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
openapi: 3.0.3
info:
  title: Syvoray File Master API
  version: 0.1.0
  license:
    name: Apache-2.0
    url: https://www.apache.org/licenses/LICENSE-2.0
servers:
  - url: http://localhost:8080
tags:
  - name: system
paths:
  /healthz:
    get:
      tags: [system]
      operationId: getHealthz
      summary: Liveness probe. Always 200 while the process is running.
      responses:
        "200":
          description: The process is alive.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Health" }
  /readyz:
    get:
      tags: [system]
      operationId: getReadyz
      summary: Readiness probe. 200 only when the database is reachable.
      responses:
        "200":
          description: Ready to serve.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/Health" }
        "503":
          $ref: "#/components/responses/Problem"
  /v1/server-info:
    get:
      tags: [system]
      operationId: getServerInfo
      summary: Server identity, version and capabilities. No authentication.
      responses:
        "200":
          description: Server information.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/ServerInfo" }
        default:
          $ref: "#/components/responses/Problem"
components:
  responses:
    Problem:
      description: Error, as RFC 9457 problem details.
      content:
        application/problem+json:
          schema: { $ref: "#/components/schemas/Problem" }
  schemas:
    Health:
      type: object
      required: [status]
      properties:
        status:
          type: string
          enum: [ok, ready]
    ServerInfo:
      type: object
      required: [name, version, commit, api_version, instance_id, min_client_version, features, limits]
      properties:
        name: { type: string, example: Syvoray File Master }
        version: { type: string, example: 0.1.0 }
        commit: { type: string }
        api_version: { type: string, enum: [v1] }
        instance_id: { type: string, format: uuid }
        min_client_version: { type: string, example: 0.1.0 }
        features:
          type: array
          items: { type: string }
        limits:
          type: object
          additionalProperties: { type: integer, format: int64 }
    Problem:
      type: object
      required: [type, title, status, code]
      properties:
        type: { type: string, example: about:blank }
        title: { type: string }
        status: { type: integer, format: int32 }
        detail: { type: string }
        code:
          type: string
          description: Stable machine-readable error code.
        request_id: { type: string }
```

- [ ] **Step 5: Criar a configuração do gerador e o `server/Makefile`**

`server/internal/httpapi/oapi-codegen.yaml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
package: gen
output: internal/httpapi/gen/api.gen.go
generate:
  std-http-server: true
  strict-server: true
  models: true
  embedded-spec: true
```

`server/Makefile`:

```make
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors

GO_TOOL := go tool -modfile=tools.mod

.PHONY: generate test

generate:
	$(GO_TOOL) oapi-codegen -config internal/httpapi/oapi-codegen.yaml ../api/openapi.yaml

test:
	go test -race -count=1 ./...
```

Acrescente ao `Makefile` da raiz:

```make
.PHONY: server-generate server-test

server-generate server-test: server-%:
	$(MAKE) -C server $*
```

- [ ] **Step 6: Gerar e fixar as dependências de execução**

```bash
make server-generate
cd server && go get github.com/oapi-codegen/runtime@v1.9.1 github.com/getkin/kin-openapi@v0.153.0 && go mod tidy
```

Expected: `grep -m1 'Code generated' server/internal/httpapi/gen/api.gen.go` imprime `// Code generated by github.com/oapi-codegen/oapi-codegen/v2 version v2.9.0 DO NOT EDIT.`

- [ ] **Step 7: Run test to verify it passes**

Run: `make server-test`
Expected: `ok  github.com/syvoray/sfm/server/internal/httpapi/gen`.

- [ ] **Step 8: Verificar cabeçalhos e commit**

Run: `git add -A && make check-headers`
Expected: código de saída 0 (o arquivo gerado é isento pela linha `Code generated`).

```bash
git commit -s -m "feat(api): add initial OpenAPI contract and generated server types"
```

---

### Task 3: Configuração, informação de build e logging

**Files:**
- Create: `server/internal/buildinfo/buildinfo.go`
- Create: `server/internal/config/config.go`, `server/internal/logging/logging.go`
- Test: `server/internal/config/config_test.go`, `server/internal/logging/logging_test.go`

**Interfaces:**
- Consumes: nada.
- Produces:
  ```go
  package buildinfo

  // Set at build time with -ldflags "-X .../buildinfo.Version=... -X .../buildinfo.Commit=...".
  var (
  	Version = "dev"
  	Commit  = "unknown"
  )

  const (
  	Name             = "Syvoray File Master"
  	APIVersion       = "v1"
  	MinClientVersion = "0.1.0"
  )
  ```
  ```go
  package config

  type Config struct {
  	HTTPAddr         string        // SFM_HTTP_ADDR           default ":8080"
  	MetricsAddr      string        // SFM_METRICS_ADDR        default ""  (metrics listener disabled)
  	DatabaseURL      string        // SFM_DATABASE_URL        required; scheme postgres or postgresql
  	DBConnectTimeout time.Duration // SFM_DB_CONNECT_TIMEOUT  default 30s; must be > 0
  	AutoMigrate      bool          // SFM_AUTO_MIGRATE        default true
  	LogLevel         slog.Level    // SFM_LOG_LEVEL           debug|info|warn|error; default info
  	LogFormat        string        // SFM_LOG_FORMAT          json|text; default json
  	ShutdownTimeout  time.Duration // SFM_SHUTDOWN_TIMEOUT    default 15s; must be > 0
  }

  // Error reports one invalid or missing variable.
  // Error() is "invalid configuration: <Var>: <Reason>" and never contains the variable's value.
  type Error struct{ Var, Reason string }

  func Load(getenv func(string) string) (Config, error)

  // RedactedDatabaseURL returns DatabaseURL with the password replaced by "REDACTED",
  // or "<redacted>" when the URL cannot be parsed.
  func (c Config) RedactedDatabaseURL() string
  ```
  ```go
  package logging

  // New returns a logger writing to w. format is "json" or "text".
  func New(w io.Writer, level slog.Level, format string) *slog.Logger
  ```

- [ ] **Step 1: Write the failing tests**

`server/internal/config/config_test.go`:

```go
package config_test

const validDB = "postgres://sfm:hunter2@db:5432/sfm?sslmode=disable"

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	got, err := config.Load(env(map[string]string{"SFM_DATABASE_URL": validDB}))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Config{
		HTTPAddr: ":8080", MetricsAddr: "", DatabaseURL: validDB,
		DBConnectTimeout: 30 * time.Second, AutoMigrate: true,
		LogLevel: slog.LevelInfo, LogFormat: "json", ShutdownTimeout: 15 * time.Second,
	}
	if got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestLoadOverrides(t *testing.T) {
	got, err := config.Load(env(map[string]string{
		"SFM_DATABASE_URL": validDB, "SFM_HTTP_ADDR": "127.0.0.1:9000", "SFM_METRICS_ADDR": ":9090",
		"SFM_DB_CONNECT_TIMEOUT": "5s", "SFM_AUTO_MIGRATE": "false",
		"SFM_LOG_LEVEL": "debug", "SFM_LOG_FORMAT": "text", "SFM_SHUTDOWN_TIMEOUT": "1m",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Config{
		HTTPAddr: "127.0.0.1:9000", MetricsAddr: ":9090", DatabaseURL: validDB,
		DBConnectTimeout: 5 * time.Second, AutoMigrate: false,
		LogLevel: slog.LevelDebug, LogFormat: "text", ShutdownTimeout: time.Minute,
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
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := map[string]string{"SFM_DATABASE_URL": validDB}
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
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("error leaks the database password: %v", err)
			}
		})
	}
}

func TestRedactedDatabaseURL(t *testing.T) {
	got := config.Config{DatabaseURL: validDB}.RedactedDatabaseURL()
	if want := "postgres://sfm:REDACTED@db:5432/sfm?sslmode=disable"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := (config.Config{DatabaseURL: "::not a url::"}).RedactedDatabaseURL(); got != "<redacted>" {
		t.Errorf("unparsable URL: got %q, want <redacted>", got)
	}
}
```

`server/internal/logging/logging_test.go`:

```go
package logging_test

func TestJSONLoggerHonoursLevel(t *testing.T) {
	var buf bytes.Buffer
	log := logging.New(&buf, slog.LevelInfo, "json")
	log.Debug("hidden")
	log.Info("hello", "k", "v")

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("got %d lines, want 1: %q", len(lines), buf.String())
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	if rec["msg"] != "hello" || rec["level"] != "INFO" || rec["k"] != "v" {
		t.Errorf("record = %v", rec)
	}
}

func TestTextLogger(t *testing.T) {
	var buf bytes.Buffer
	logging.New(&buf, slog.LevelInfo, "text").Info("hello")
	if !strings.Contains(buf.String(), "msg=hello") {
		t.Errorf("output = %q", buf.String())
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/config/ ./internal/logging/`
Expected: FAIL de compilação (pacotes inexistentes).

- [ ] **Step 3: Implement `buildinfo`, `config` and `logging`**

Conforme as interfaces. Endereços são validados com `net.SplitHostPort`; booleanos com `strconv.ParseBool`; durações com `time.ParseDuration`. O `Reason` de uma URL de banco inválida descreve o problema sem citar a URL.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test ./internal/config/ ./internal/logging/`
Expected: `ok` nos dois pacotes.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(server): add configuration loading, build info and logging"
```

---

### Task 4: Erros `problem+json` e middlewares HTTP

**Files:**
- Create: `server/internal/httpapi/problem.go`, `server/internal/httpapi/middleware.go`
- Test: `server/internal/httpapi/problem_test.go`, `server/internal/httpapi/middleware_test.go`, `server/internal/httpapi/helpers_test.go`

**Interfaces:**
- Consumes: `gen.Problem` (Task 2).
- Produces:
  ```go
  package httpapi

  const (
  	CodeBadRequest       = "bad_request"
  	CodeNotFound         = "not_found"
  	CodeMethodNotAllowed = "method_not_allowed"
  	CodeNotReady         = "not_ready"
  	CodeInternal         = "internal"
  )

  // NewProblem builds the problem body: type "about:blank", title http.StatusText(status),
  // detail omitted when empty, request_id taken from ctx (omitted when absent).
  func NewProblem(ctx context.Context, status int, code, detail string) gen.Problem

  // WriteProblem writes NewProblem as application/problem+json with the given status.
  func WriteProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string)

  func RequestIDFrom(ctx context.Context) string

  // RequestID keeps an inbound X-Request-Id that matches ^[A-Za-z0-9._-]{1,64}$ and otherwise
  // generates a UUIDv7. The id is stored in the context and echoed in the response header.
  func RequestID(next http.Handler) http.Handler

  // Recover turns a panic into a 500 problem (code "internal", no detail) and logs the panic
  // value and stack at Error level. It re-panics http.ErrAbortHandler.
  func Recover(log *slog.Logger) func(http.Handler) http.Handler

  // AccessLog writes one record per request with: method, path, route (r.Pattern), status, bytes,
  // duration_ms, request_id, remote_addr. Level Info, except /healthz and /readyz at Debug.
  // Its ResponseWriter wrapper implements Unwrap() so http.ResponseController keeps working.
  func AccessLog(log *slog.Logger) func(http.Handler) http.Handler
  ```
  Auxiliares de teste em `helpers_test.go` (pacote `httpapi_test`), reusados na Task 5:
  ```go
  func do(h http.Handler, method, target string, header map[string]string) *httptest.ResponseRecorder
  // decodeProblem fails the test unless Content-Type is exactly "application/problem+json".
  func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) map[string]any
  // assertJSONEqual compares two JSON documents by value, ignoring key order and whitespace.
  func assertJSONEqual(t *testing.T, got, want string)
  ```

- [ ] **Step 1: Write the failing tests**

`server/internal/httpapi/problem_test.go`:

```go
package httpapi_test

func TestWriteProblemShape(t *testing.T) {
	h := httpapi.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpapi.WriteProblem(w, r, http.StatusNotFound, httpapi.CodeNotFound, "no such route")
	}))
	rec := do(h, "GET", "/x", map[string]string{"X-Request-Id": "req-1"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	got := decodeProblem(t, rec)
	want := map[string]any{
		"type": "about:blank", "title": "Not Found", "status": float64(404),
		"code": "not_found", "detail": "no such route", "request_id": "req-1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestWriteProblemOmitsEmptyDetail(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpapi.WriteProblem(w, r, http.StatusInternalServerError, httpapi.CodeInternal, "")
	})
	got := decodeProblem(t, do(h, "GET", "/x", nil))
	if _, ok := got["detail"]; ok {
		t.Errorf("detail must be omitted when empty: %v", got)
	}
	if _, ok := got["request_id"]; ok {
		t.Errorf("request_id must be omitted when the context has none: %v", got)
	}
}
```

`server/internal/httpapi/middleware_test.go`:

```go
package httpapi_test

func echoID() http.Handler {
	return httpapi.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, httpapi.RequestIDFrom(r.Context()))
	}))
}

func TestRequestIDKeepsValidInbound(t *testing.T) {
	rec := do(echoID(), "GET", "/", map[string]string{"X-Request-Id": "abc-123_X.y"})
	if got := rec.Header().Get("X-Request-Id"); got != "abc-123_X.y" {
		t.Errorf("response header = %q", got)
	}
	if rec.Body.String() != "abc-123_X.y" {
		t.Errorf("context id = %q", rec.Body.String())
	}
}

func TestRequestIDReplacesInvalidInbound(t *testing.T) {
	for _, in := range []string{"", strings.Repeat("a", 65), "has space", "pct%0Aenc", "semi;colon"} {
		rec := do(echoID(), "GET", "/", map[string]string{"X-Request-Id": in})
		got := rec.Header().Get("X-Request-Id")
		id, err := uuid.Parse(got)
		if err != nil || id.Version() != 7 {
			t.Errorf("inbound %q: response id %q is not a UUIDv7", in, got)
		}
		if rec.Body.String() != got {
			t.Errorf("inbound %q: context id %q differs from header %q", in, rec.Body.String(), got)
		}
	}
}

func TestRecoverAnswers500AndKeepsServing(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("boom-secret") })
	mux.HandleFunc("GET /ok", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := httpapi.RequestID(httpapi.Recover(log)(mux))

	rec := do(h, "GET", "/boom", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if p := decodeProblem(t, rec); p["code"] != "internal" {
		t.Errorf("code = %v, want internal", p["code"])
	}
	if body := rec.Body.String(); strings.Contains(body, "boom-secret") || strings.Contains(body, "goroutine") {
		t.Errorf("response leaks panic details: %s", body)
	}
	if !strings.Contains(logs.String(), "boom-secret") {
		t.Errorf("panic value was not logged: %s", logs.String())
	}
	if rec := do(h, "GET", "/ok", nil); rec.Code != http.StatusNoContent {
		t.Errorf("server stopped serving after a panic: %d", rec.Code)
	}
}

func TestRecoverRepanicsAbortHandler(t *testing.T) {
	h := httpapi.Recover(slog.New(slog.NewTextHandler(io.Discard, nil)))(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer func() {
		if r := recover(); r != http.ErrAbortHandler {
			t.Errorf("recovered %v, want http.ErrAbortHandler", r)
		}
	}()
	do(h, "GET", "/", nil)
}

func TestAccessLogRecord(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	h := httpapi.RequestID(httpapi.AccessLog(log)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "nope")
	})))
	do(h, "GET", "/teapot", nil)

	var rec map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &rec); err != nil {
		t.Fatalf("want exactly one JSON record, got %q: %v", logs.String(), err)
	}
	if rec["method"] != "GET" || rec["path"] != "/teapot" || rec["status"] != float64(418) || rec["bytes"] != float64(4) {
		t.Errorf("record = %v", rec)
	}
	if id, _ := rec["request_id"].(string); id == "" {
		t.Errorf("request_id missing: %v", rec)
	}
	if _, ok := rec["duration_ms"]; !ok {
		t.Errorf("duration_ms missing: %v", rec)
	}
}

func TestAccessLogDemotesProbes(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo}))
	h := httpapi.AccessLog(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	do(h, "GET", "/healthz", nil)
	do(h, "GET", "/readyz", nil)
	if logs.Len() != 0 {
		t.Errorf("probe requests must not be logged at Info: %s", logs.String())
	}
}

func TestAccessLogWriterSupportsFlush(t *testing.T) {
	h := httpapi.AccessLog(slog.New(slog.NewTextHandler(io.Discard, nil)))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Errorf("Flush through the wrapper: %v", err)
			}
		}))
	do(h, "GET", "/stream", nil)
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/httpapi/`
Expected: FAIL de compilação (`httpapi.WriteProblem` e os demais não existem).

- [ ] **Step 3: Implement `helpers_test.go`, `problem.go` and `middleware.go`**

Conforme as interfaces. `go get github.com/google/uuid@v1.6.0`. O corpo do problema é sempre um `gen.Problem` serializado, para nunca divergir do contrato.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test -race ./internal/httpapi/`
Expected: `ok`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(server): add problem+json errors and HTTP middlewares"
```

---

### Task 5: Rotas de sistema, 404/405 no contrato e teste de contrato

**Files:**
- Create: `server/internal/httpapi/server.go`, `server/internal/httpapi/system.go`
- Test: `server/internal/httpapi/system_test.go`, `server/internal/httpapi/contract_test.go`

**Interfaces:**
- Consumes: `gen.StrictServerInterface`, `gen.NewStrictHandlerWithOptions`, `gen.HandlerWithOptions`, os tipos de resposta gerados (Task 2); `buildinfo` (Task 3); `NewProblem`, `WriteProblem`, `RequestID`, `AccessLog`, `Recover` (Task 4).
- Produces:
  ```go
  package httpapi

  // ReadyChecker reports whether the server's dependencies are usable. *store.Store implements it (Task 6).
  type ReadyChecker interface {
  	Ready(ctx context.Context) error
  }

  type Deps struct {
  	Logger     *slog.Logger
  	Ready      ReadyChecker
  	InstanceID uuid.UUID
  }

  // NewHandler returns the complete API handler: generated routes on a ServeMux, wrapped,
  // outermost first, by RequestID, AccessLog, Recover and the 404/405 problem fallback.
  func NewHandler(d Deps) http.Handler
  ```
  Comportamento:
  - `GET /healthz` → 200 `{"status":"ok"}`.
  - `GET /readyz` → 200 `{"status":"ready"}` se `Ready` devolve `nil`; senão 503 problem com `code` `not_ready` e `detail` `database unavailable`. O erro original é registrado em log no nível Warn e nunca vai na resposta.
  - `GET /v1/server-info` → 200 com `name`, `version`, `commit` de `buildinfo`, `api_version` `v1`, `instance_id`, `min_client_version`, `features` `[]` e `limits` `{}` (lista e objeto vazios, nunca `null`).
  - Caminho desconhecido → 404 problem `not_found`. Método errado num caminho conhecido → 405 problem `method_not_allowed`, preservando o cabeçalho `Allow`.
  - Erros da camada gerada (`ErrorHandlerFunc`, `RequestErrorHandlerFunc`) → 400 problem `bad_request`; `ResponseErrorHandlerFunc` → 500 problem `internal`.

- [ ] **Step 1: Write the failing tests**

`server/internal/httpapi/system_test.go`:

```go
package httpapi_test

type fakeReady struct{ err error }

func (f fakeReady) Ready(context.Context) error { return f.err }

func newTestHandler(ready error) http.Handler {
	return httpapi.NewHandler(httpapi.Deps{
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Ready:      fakeReady{err: ready},
		InstanceID: uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000001"),
	})
}

func TestHealthz(t *testing.T) {
	rec := do(newTestHandler(nil), "GET", "/healthz", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status = %d, content-type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	assertJSONEqual(t, rec.Body.String(), `{"status":"ok"}`)
}

func TestReadyzReady(t *testing.T) {
	rec := do(newTestHandler(nil), "GET", "/readyz", nil)
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	assertJSONEqual(t, rec.Body.String(), `{"status":"ready"}`)
}

func TestReadyzNotReadyHidesDriverError(t *testing.T) {
	h := newTestHandler(errors.New("dial tcp 10.0.0.5:5432: connect: connection refused"))
	rec := do(h, "GET", "/readyz", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	p := decodeProblem(t, rec)
	if p["code"] != "not_ready" || p["detail"] != "database unavailable" {
		t.Errorf("problem = %v", p)
	}
	if strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Errorf("response leaks the driver error: %s", rec.Body.String())
	}
}

func TestServerInfo(t *testing.T) {
	defer func(v, c string) { buildinfo.Version, buildinfo.Commit = v, c }(buildinfo.Version, buildinfo.Commit)
	buildinfo.Version, buildinfo.Commit = "1.2.3", "abc1234"

	rec := do(newTestHandler(nil), "GET", "/v1/server-info", nil)
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	assertJSONEqual(t, rec.Body.String(), `{
		"name": "Syvoray File Master", "version": "1.2.3", "commit": "abc1234",
		"api_version": "v1", "instance_id": "018f3b5e-7c1a-7000-8000-000000000001",
		"min_client_version": "0.1.0", "features": [], "limits": {}
	}`)
}

func TestUnknownRouteIsProblem404(t *testing.T) {
	rec := do(newTestHandler(nil), "GET", "/nope", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	p := decodeProblem(t, rec)
	if p["code"] != "not_found" {
		t.Errorf("code = %v", p["code"])
	}
	if id := rec.Header().Get("X-Request-Id"); id == "" || p["request_id"] != id {
		t.Errorf("request_id = %v, header = %q", p["request_id"], id)
	}
}

func TestWrongMethodIsProblem405(t *testing.T) {
	rec := do(newTestHandler(nil), "POST", "/healthz", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); !strings.Contains(allow, "GET") {
		t.Errorf("Allow = %q, want it to contain GET", allow)
	}
	if p := decodeProblem(t, rec); p["code"] != "method_not_allowed" {
		t.Errorf("code = %v", p["code"])
	}
}
```

`server/internal/httpapi/contract_test.go`:

```go
package httpapi_test

// assertMatchesContract validates a recorded response against the embedded OpenAPI contract.
func assertMatchesContract(t *testing.T, req *http.Request, rec *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := gen.GetSpec()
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
	out := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
		Status:                 rec.Code,
		Header:                 rec.Header(),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	out.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), out); err != nil {
		t.Errorf("%s %s -> %d does not match the contract: %v", req.Method, req.URL.Path, rec.Code, err)
	}
}

func TestResponsesMatchContract(t *testing.T) {
	cases := []struct {
		name, path string
		ready      error
	}{
		{"healthz", "/healthz", nil},
		{"readyz ready", "/readyz", nil},
		{"readyz not ready", "/readyz", errors.New("down")},
		{"server-info", "/v1/server-info", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tc.path, nil)
			rec := httptest.NewRecorder()
			newTestHandler(tc.ready).ServeHTTP(rec, req)
			assertMatchesContract(t, req, rec)
		})
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go get github.com/getkin/kin-openapi/routers/gorillamux@v0.153.0 && go test ./internal/httpapi/`
Expected: FAIL de compilação (`httpapi.NewHandler` e `httpapi.Deps` não existem).

- [ ] **Step 3: Implement `system.go` and `server.go`**

`system.go`: um tipo não exportado que implementa `gen.StrictServerInterface` com o comportamento acima.

`server.go`: `NewHandler` e o fallback de 404/405. O fallback é o único algoritmo que as assinaturas não determinam:

```go
// withProblemFallback serves matched routes through the mux and turns the mux's built-in
// 404 and 405 text responses into problem+json.
func withProblemFallback(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern != "" {
			// Not h.ServeHTTP: only mux.ServeHTTP sets path values and r.Pattern on the request.
			mux.ServeHTTP(w, r)
			return
		}
		probe := &statusProbe{header: http.Header{}}
		h.ServeHTTP(probe, r) // the mux's own not-found or method-not-allowed handler
		if probe.status == http.StatusMethodNotAllowed {
			w.Header().Set("Allow", probe.header.Get("Allow"))
			WriteProblem(w, r, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "")
			return
		}
		WriteProblem(w, r, http.StatusNotFound, CodeNotFound, "")
	})
}
```

`statusProbe` é um `http.ResponseWriter` que só guarda status e cabeçalhos e descarta o corpo.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go mod tidy && go test -race ./internal/httpapi/...`
Expected: `ok` em `internal/httpapi` e em `internal/httpapi/gen`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(server): serve system routes and contract-conformant 404/405"
```

---

### Task 6: Postgres — conexão, migrações e identidade da instância

**Files:**
- Create: `server/internal/testutil/pgtest/pgtest.go`
- Create: `server/sqlc.yaml`, `server/internal/store/migrations/00001_settings.sql`, `server/internal/store/queries/settings.sql`
- Create (gerado): `server/internal/store/db/`
- Create: `server/internal/store/store.go`, `server/internal/store/migrate.go`, `server/internal/store/instance.go`
- Modify: `server/Makefile` (alvo `generate`), `server/tools.mod`
- Test: `server/internal/store/store_test.go`, `server/internal/store/migrate_test.go`, `server/internal/store/instance_test.go`

**Interfaces:**
- Consumes: nada das tarefas anteriores além do módulo.
- Produces:
  ```go
  package pgtest

  // NewDatabase returns the DSN of a new, empty database on a PostgreSQL 18 container that is
  // shared by the whole test binary and started on first use. The database is dropped when the
  // test ends. The test is skipped when SFM_TEST_NO_DOCKER=1.
  func NewDatabase(t testing.TB) string
  ```
  ```go
  package store

  type Store struct{ /* pgxpool.Pool and db.Queries */ }

  // Open connects and pings, retrying every second until connectTimeout elapses.
  // The returned error never contains the password from databaseURL.
  func Open(ctx context.Context, databaseURL string, connectTimeout time.Duration) (*Store, error)
  func (s *Store) Close()
  func (s *Store) Ready(ctx context.Context) error // ping with a 2s timeout; implements httpapi.ReadyChecker
  func (s *Store) Queries() *db.Queries

  // Migrate applies pending embedded migrations under a Postgres session lock, so concurrent
  // callers are safe. It returns how many migrations this call applied.
  func Migrate(ctx context.Context, databaseURL string) (applied int, err error)

  type MigrationState struct {
  	Version int64
  	Name    string // base file name, e.g. "00001_settings.sql"
  	Applied bool
  }
  func Status(ctx context.Context, databaseURL string) ([]MigrationState, error)

  // EnsureInstanceID returns the server's stable identity, creating it on first call.
  // It is stored in settings under key "instance_id" as a JSON string. Safe under concurrency.
  func (s *Store) EnsureInstanceID(ctx context.Context) (uuid.UUID, error)
  ```

- [ ] **Step 1: Fixar o sqlc e as bibliotecas**

```bash
cd server
go get -tool -modfile=tools.mod github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1
go get github.com/jackc/pgx/v5@v5.13.0 github.com/pressly/goose/v3@v3.30.1 \
       github.com/testcontainers/testcontainers-go/modules/postgres@v0.45.0
```

Expected: `go tool -modfile=tools.mod sqlc version` imprime `v1.31.1`.

- [ ] **Step 2: Write the failing tests**

`server/internal/store/migrate_test.go`:

```go
package store_test

func TestMigrateAppliesAllAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)

	applied, err := store.Migrate(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	states, err := store.Status(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if applied < 1 || applied != len(states) {
		t.Errorf("applied = %d, want all %d migrations", applied, len(states))
	}
	for _, s := range states {
		if !s.Applied {
			t.Errorf("%s is still pending", s.Name)
		}
	}
	if states[0].Version != 1 || states[0].Name != "00001_settings.sql" {
		t.Errorf("first migration = %+v", states[0])
	}
	if again, err := store.Migrate(ctx, dsn); err != nil || again != 0 {
		t.Errorf("second Migrate = (%d, %v), want (0, nil)", again, err)
	}
}

func TestStatusOnFreshDatabaseIsAllPending(t *testing.T) {
	states, err := store.Status(context.Background(), pgtest.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(states) < 1 || states[0].Applied {
		t.Errorf("states = %+v, want at least one pending migration", states)
	}
}

func TestMigrateConcurrentCallsApplyOnce(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)

	var wg sync.WaitGroup
	results := make([]int, 2)
	errs := make([]error, 2)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = store.Migrate(ctx, dsn)
		}()
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("Migrate #%d: %v", i, err)
		}
	}
	states, _ := store.Status(ctx, dsn)
	if total := results[0] + results[1]; total != len(states) {
		t.Errorf("migrations applied %d times in total, want %d", total, len(states))
	}
}
```

`server/internal/store/store_test.go`:

```go
package store_test

func openMigrated(t *testing.T) (*store.Store, string) {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, dsn
}

func TestOpenFailsWithClearErrorWhenUnreachable(t *testing.T) {
	start := time.Now()
	_, err := store.Open(context.Background(), "postgres://sfm:hunter2@127.0.0.1:1/sfm?sslmode=disable", 2*time.Second)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("want an error for an unreachable database")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error leaks the password: %v", err)
	}
	if elapsed < 1500*time.Millisecond || elapsed > 8*time.Second {
		t.Errorf("gave up after %v, want about the 2s connect timeout", elapsed)
	}
}

func TestReadyReflectsDatabaseState(t *testing.T) {
	s, _ := openMigrated(t)
	if err := s.Ready(context.Background()); err != nil {
		t.Errorf("Ready on a live database: %v", err)
	}
	s.Close()
	if err := s.Ready(context.Background()); err == nil {
		t.Error("Ready after Close must fail")
	}
}
```

`server/internal/store/instance_test.go`:

```go
package store_test

func TestEnsureInstanceIDIsStable(t *testing.T) {
	ctx := context.Background()
	s, dsn := openMigrated(t)

	first, err := s.EnsureInstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if first.Version() != 7 {
		t.Errorf("instance id %s is not a UUIDv7", first)
	}
	if second, _ := s.EnsureInstanceID(ctx); second != first {
		t.Errorf("second call = %s, want %s", second, first)
	}

	other, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if got, _ := other.EnsureInstanceID(ctx); got != first {
		t.Errorf("another connection sees %s, want %s", got, first)
	}
}

func TestEnsureInstanceIDConcurrent(t *testing.T) {
	ctx := context.Background()
	s, _ := openMigrated(t)

	ids := make([]uuid.UUID, 8)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids[i], _ = s.EnsureInstanceID(ctx)
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id == uuid.Nil || id != ids[0] {
			t.Fatalf("concurrent callers disagree: %v", ids)
		}
	}
}
```

- [ ] **Step 3: Run tests to verify they fail**

Run: `cd server && go test ./internal/store/`
Expected: FAIL de compilação (`store` e `pgtest` não existem).

- [ ] **Step 4: Criar a migração, as consultas e a configuração do sqlc**

`server/internal/store/migrations/00001_settings.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE settings (
    key        text PRIMARY KEY,
    value      jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE settings;
```

`server/internal/store/queries/settings.sql`:

```sql
-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- name: GetSetting :one
SELECT value FROM settings WHERE key = $1;

-- name: InsertSettingIfAbsent :exec
INSERT INTO settings (key, value) VALUES ($1, $2) ON CONFLICT (key) DO NOTHING;
```

`server/sqlc.yaml`:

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
        overrides:
          - db_type: "uuid"
            go_type: "github.com/google/uuid.UUID"
          - db_type: "timestamptz"
            go_type: "time.Time"
```

Acrescente ao alvo `generate` do `server/Makefile` a linha `$(GO_TOOL) sqlc generate` e rode `make server-generate`.

Expected: existem `server/internal/store/db/db.go`, `models.go` e `settings.sql.go`, cada um começando com `// Code generated by sqlc. DO NOT EDIT.`

- [ ] **Step 5: Implement `pgtest`, `store.go`, `migrate.go` and `instance.go`**

Conforme as interfaces e os fatos verificados. Pontos que as assinaturas não fixam:

- `pgtest`: um contêiner por binário de teste (`sync.Once`), iniciado com usuário, senha e banco `sfm`. Cada chamada cria um banco de nome único e registra a remoção com `t.Cleanup` (`DROP DATABASE ... WITH (FORCE)`).
- `migrate.go`: migrações embutidas com `//go:embed migrations/*.sql`; goose recebe um `*sql.DB` aberto com o driver `pgx` (`github.com/jackc/pgx/v5/stdlib`) e a opção `goose.WithSessionLocker`.
- `instance.go`: `InsertSettingIfAbsent` com um UUIDv7 novo, depois `GetSetting`. O valor que estiver no banco é o que vale.
- Erros de `Open` passam por uma função que remove a senha da mensagem.

- [ ] **Step 6: Run tests to verify they pass**

Run: `cd server && go mod tidy && go test -race -count=1 ./internal/store/`
Expected: `ok` (a primeira execução baixa a imagem `postgres:18`).

- [ ] **Step 7: Commit**

```bash
git add -A
git commit -s -m "feat(server): add Postgres store, embedded migrations and instance identity"
```

---

### Task 7: Linha de comando — `serve`, `migrate`, `healthcheck`, `version`

**Files:**
- Create: `server/cmd/sfm/main.go`
- Create: `server/internal/cli/cli.go`, `serve.go`, `migrate.go`, `healthcheck.go`
- Modify: `server/Makefile` (alvo `build`), `Makefile` (alvo `server-build`)
- Test: `server/internal/cli/cli_test.go`, `server/internal/cli/serve_test.go`

**Interfaces:**
- Consumes: `config.Load`, `config.Error`, `Config.RedactedDatabaseURL`, `logging.New`, `buildinfo` (Task 3); `httpapi.NewHandler`, `httpapi.Deps` (Task 5); `store.Open`, `store.Migrate`, `store.Status`, `(*Store).EnsureInstanceID`, `(*Store).Ready`, `pgtest.NewDatabase` (Task 6).
- Produces:
  ```go
  package cli

  // Run executes the sfm command line and returns the process exit code:
  // 0 success, 1 runtime failure, 2 usage or configuration error.
  // Logs go to stdout; usage and errors go to stderr prefixed with "sfm: ".
  func Run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int

  // runHTTP serves srv until ctx is cancelled, then shuts it down gracefully within shutdownTimeout.
  // It returns nil on a clean shutdown.
  func runHTTP(ctx context.Context, srv *http.Server, ln net.Listener, shutdownTimeout time.Duration) error
  ```
  Comandos:
  - `sfm version` → stdout `sfm <Version> (<Commit>)`; código 0.
  - `sfm migrate up` → stdout `applied <N> migration(s)`. `sfm migrate status` → uma linha por migração: `<versão>\t<arquivo>\t<applied|pending>`.
  - `sfm serve` → carrega a configuração; conecta ao banco (`store.Open` com `DBConnectTimeout`); se `AutoMigrate`, migra; garante o `instance_id`; escuta em `HTTPAddr`; registra `listening` com `addr` e `database connected` com a URL redigida. Quando `ctx` é cancelado, encerra com `runHTTP` e devolve 0.
  - `sfm healthcheck` → `GET http://<host>:<porta>/healthz` com tempo máximo de 2 s, onde host e porta vêm de `SFM_HTTP_ADDR` (padrão `:8080`; host vazio, `0.0.0.0` ou `::` vira `127.0.0.1`). Código 0 se a resposta for 200, senão 1. Não exige `SFM_DATABASE_URL`.
  - Sem argumentos ou comando desconhecido → uso em stderr; código 2. `-h`, `--help` ou `help` → uso em stdout; código 0.
  - Erro de configuração → stderr `sfm: invalid configuration: <VAR>: <motivo>`; código 2.
  
  Primeira linha do texto de uso: `Usage: sfm <command>`.
  
  `cmd/sfm/main.go` só cria o contexto com `signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)` e chama `os.Exit(cli.Run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr))`.

- [ ] **Step 1: Write the failing tests**

`server/internal/cli/cli_test.go`:

```go
package cli

func run(t *testing.T, ctx context.Context, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = Run(ctx, args, func(k string) string { return env[k] }, &out, &errb)
	return code, out.String(), errb.String()
}

// freeAddr returns a loopback address whose port was free a moment ago.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func TestVersion(t *testing.T) {
	code, out, _ := run(t, context.Background(), nil, "version")
	if code != 0 || out != "sfm dev (unknown)\n" {
		t.Errorf("code = %d, stdout = %q", code, out)
	}
}

func TestNoCommandAndUnknownCommandExit2(t *testing.T) {
	for _, args := range [][]string{nil, {"frobnicate"}} {
		code, out, errs := run(t, context.Background(), nil, args...)
		if code != 2 || out != "" || !strings.Contains(errs, "Usage: sfm <command>") {
			t.Errorf("args %v: code = %d, stdout = %q, stderr = %q", args, code, out, errs)
		}
	}
	if _, _, errs := run(t, context.Background(), nil, "frobnicate"); !strings.Contains(errs, `unknown command "frobnicate"`) {
		t.Errorf("stderr = %q", errs)
	}
}

func TestHelpExits0OnStdout(t *testing.T) {
	code, out, errs := run(t, context.Background(), nil, "--help")
	if code != 0 || !strings.HasPrefix(out, "Usage: sfm <command>") || errs != "" {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, out, errs)
	}
}

func TestServeWithoutDatabaseURLExits2(t *testing.T) {
	code, _, errs := run(t, context.Background(), map[string]string{}, "serve")
	if code != 2 || !strings.Contains(errs, "sfm: invalid configuration: SFM_DATABASE_URL: ") {
		t.Errorf("code = %d, stderr = %q", code, errs)
	}
}

func TestServeUnreachableDatabaseExits1(t *testing.T) {
	start := time.Now()
	code, out, errs := run(t, context.Background(), map[string]string{
		"SFM_DATABASE_URL":       "postgres://sfm:hunter2@127.0.0.1:1/sfm?sslmode=disable",
		"SFM_DB_CONNECT_TIMEOUT": "2s",
		"SFM_HTTP_ADDR":          freeAddr(t),
	}, "serve")
	if code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if time.Since(start) > 10*time.Second {
		t.Errorf("took %v to give up", time.Since(start))
	}
	if strings.Contains(out+errs, "hunter2") {
		t.Errorf("output leaks the password:\n%s\n%s", out, errs)
	}
}

func TestMigrateUpAndStatus(t *testing.T) {
	env := map[string]string{"SFM_DATABASE_URL": pgtest.NewDatabase(t)}
	if _, out, _ := run(t, context.Background(), env, "migrate", "status"); !strings.Contains(out, "1\t00001_settings.sql\tpending\n") {
		t.Errorf("status before up = %q", out)
	}
	if code, out, errs := run(t, context.Background(), env, "migrate", "up"); code != 0 || !strings.HasPrefix(out, "applied ") {
		t.Errorf("up: code = %d, stdout = %q, stderr = %q", code, out, errs)
	}
	if _, out, _ := run(t, context.Background(), env, "migrate", "status"); !strings.Contains(out, "1\t00001_settings.sql\tapplied\n") {
		t.Errorf("status after up = %q", out)
	}
}

func TestHealthcheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	// No SFM_DATABASE_URL on purpose: the health check must not need it.
	if code, _, errs := run(t, context.Background(), map[string]string{"SFM_HTTP_ADDR": addr}, "healthcheck"); code != 0 {
		t.Errorf("healthy server: code = %d, stderr = %q", code, errs)
	}
	if code, _, _ := run(t, context.Background(), map[string]string{"SFM_HTTP_ADDR": freeAddr(t)}, "healthcheck"); code != 1 {
		t.Errorf("nothing listening: code = %d, want 1", code)
	}
}
```

`server/internal/cli/serve_test.go`:

```go
package cli

func getJSON(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		return 0, nil
	}
	defer resp.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

// startServe runs "sfm serve" in the background and waits until /readyz answers 200.
func startServe(t *testing.T, env map[string]string) (stop func() int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		code, _, _ := run(t, ctx, env, "serve")
		done <- code
	}()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if code, _ := getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/readyz"); code == 200 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("server did not become ready in 15s")
		}
		time.Sleep(50 * time.Millisecond)
	}
	return func() int {
		cancel()
		select {
		case code := <-done:
			return code
		case <-time.After(10 * time.Second):
			t.Fatal("serve did not stop within 10s of cancellation")
			return -1
		}
	}
}

func TestServeEndToEnd(t *testing.T) {
	env := map[string]string{"SFM_DATABASE_URL": pgtest.NewDatabase(t), "SFM_HTTP_ADDR": freeAddr(t)}

	stop := startServe(t, env)
	code, info := getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/v1/server-info")
	if code != 200 || info["api_version"] != "v1" {
		t.Fatalf("server-info: %d %v", code, info)
	}
	first, _ := info["instance_id"].(string)
	if id, err := uuid.Parse(first); err != nil || id.Version() != 7 {
		t.Fatalf("instance_id %q is not a UUIDv7", first)
	}
	if code := stop(); code != 0 {
		t.Errorf("exit code after cancellation = %d, want 0", code)
	}

	// Auto-migration ran on first start; a restart on the same database keeps the identity.
	env["SFM_HTTP_ADDR"] = freeAddr(t)
	stop = startServe(t, env)
	_, info = getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/v1/server-info")
	if info["instance_id"] != first {
		t.Errorf("instance_id changed across restarts: %v, want %s", info["instance_id"], first)
	}
	stop()
}

func TestServeLogsRedactedDatabaseURL(t *testing.T) {
	dsn := pgtest.NewDatabase(t)
	env := map[string]string{"SFM_DATABASE_URL": dsn, "SFM_HTTP_ADDR": freeAddr(t)}
	ctx, cancel := context.WithCancel(context.Background())
	var out, errb bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- Run(ctx, []string{"serve"}, func(k string) string { return env[k] }, &out, &errb) }()
	for i := 0; i < 300; i++ {
		if code, _ := getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/readyz"); code == 200 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
	if !strings.Contains(out.String(), "REDACTED") || strings.Contains(out.String(), ":sfm@") {
		t.Errorf("startup log must show the redacted URL and never the password:\n%s", out.String())
	}
}

func TestRunHTTPDrainsInFlightRequests(t *testing.T) {
	started := make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(300 * time.Millisecond)
		_, _ = io.WriteString(w, "done")
	})}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- runHTTP(ctx, srv, ln, 5*time.Second) }()

	body := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			body <- "error: " + err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		body <- string(b)
	}()

	<-started
	cancel() // shutdown begins while the request is in flight
	if got := <-body; got != "done" {
		t.Errorf("in-flight request got %q, want it to complete with \"done\"", got)
	}
	if err := <-served; err != nil {
		t.Errorf("runHTTP = %v, want nil on a clean shutdown", err)
	}
}
```

O `pgtest` usa usuário e senha `sfm`, por isso `:sfm@` no teste de log é a senha em claro.

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go test ./internal/cli/`
Expected: FAIL de compilação (`Run` e `runHTTP` não existem).

- [ ] **Step 3: Implement `cli` and `cmd/sfm/main.go`**

Conforme a interface. Despacho de comandos com `switch` sobre `args[0]`, sem biblioteca de CLI. Acrescente ao `server/Makefile`:

```make
VERSION ?= dev
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
LDFLAGS := -X github.com/syvoray/sfm/server/internal/buildinfo.Version=$(VERSION) \
           -X github.com/syvoray/sfm/server/internal/buildinfo.Commit=$(COMMIT)

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/sfm ./cmd/sfm
```

Inclua `build` em `.PHONY` e `server-build` na regra de delegação da raiz.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go test -race -count=1 ./internal/cli/`
Expected: `ok`.

Run: `make server-build && server/bin/sfm version`
Expected: `sfm dev (<hash curto do commit>)`.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(server): add sfm command line with serve, migrate and healthcheck"
```

---

### Task 8: Métricas Prometheus

**Files:**
- Create: `server/internal/metrics/metrics.go`
- Modify: `server/internal/httpapi/server.go` (campo `Metrics` em `Deps` e o middleware na cadeia), `server/internal/cli/serve.go` (listener de métricas)
- Test: `server/internal/metrics/metrics_test.go`, `server/internal/cli/serve_test.go` (um teste novo)

**Interfaces:**
- Consumes: `httpapi.Deps`, `httpapi.NewHandler` (Task 5); `cli.runHTTP`, `config.Config.MetricsAddr` (Tasks 3 e 7).
- Produces:
  ```go
  package metrics

  type Registry struct{ /* prometheus.Registry and collectors */ }

  // New registers the Go and process collectors and the gauge sfm_build_info{version,commit} = 1.
  func New() *Registry

  // Handler serves this registry in the Prometheus text format.
  func (r *Registry) Handler() http.Handler

  // Registerer is where other packages register their own collectors.
  func (r *Registry) Registerer() prometheus.Registerer

  // HTTPMiddleware records:
  //   sfm_http_requests_total{method,route,status}        counter
  //   sfm_http_request_duration_seconds{method,route}     histogram, default buckets
  // route is r.Pattern without the method prefix (e.g. "/v1/server-info"), read after the next
  // handler returns, or "unmatched" when the mux matched nothing. Never the raw path.
  // Its ResponseWriter wrapper implements Unwrap() so http.ResponseController (Flush, write
  // deadlines) keeps working; server-sent events depend on it.
  func (r *Registry) HTTPMiddleware() func(http.Handler) http.Handler
  ```
  - `httpapi.Deps` ganha `Metrics *metrics.Registry`. Com `nil`, nada muda. Com um valor, a cadeia fica, de fora para dentro: RequestID → AccessLog → métricas → Recover → fallback. O middleware de métricas precisa receber o mesmo `*http.Request` que chega ao mux, então nenhum middleware entre ele e o mux pode trocar a requisição.
  - `sfm serve`: se `MetricsAddr` não é vazio, sobe um segundo servidor HTTP nesse endereço que só responde `GET /metrics`. O listener principal nunca expõe `/metrics`.

- [ ] **Step 1: Write the failing tests**

`server/internal/metrics/metrics_test.go`:

```go
package metrics_test

func scrape(t *testing.T, r *metrics.Registry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec.Body.String()
}

func TestBuildInfo(t *testing.T) {
	if out := scrape(t, metrics.New()); !strings.Contains(out, `sfm_build_info{commit="unknown",version="dev"} 1`) {
		t.Errorf("sfm_build_info missing:\n%s", out)
	}
}

func TestHTTPMiddlewareLabelsByRoutePattern(t *testing.T) {
	reg := metrics.New()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/items/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	h := reg.HTTPMiddleware()(mux)

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/items/42", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/items/43", nil))

	out := scrape(t, reg)
	if !strings.Contains(out, `sfm_http_requests_total{method="GET",route="/v1/items/{id}",status="202"} 2`) {
		t.Errorf("counter by route pattern missing:\n%s", out)
	}
	if !strings.Contains(out, `sfm_http_request_duration_seconds_count{method="GET",route="/v1/items/{id}"} 2`) {
		t.Errorf("duration histogram missing:\n%s", out)
	}
}

func TestUnmatchedRequestsShareOneLabel(t *testing.T) {
	reg := metrics.New()
	h := reg.HTTPMiddleware()(http.NewServeMux())
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/a1", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/a2", nil))

	out := scrape(t, reg)
	if !strings.Contains(out, `sfm_http_requests_total{method="GET",route="unmatched",status="404"} 2`) {
		t.Errorf("unmatched requests must share one series:\n%s", out)
	}
	if strings.Contains(out, "/a1") {
		t.Errorf("raw path leaked into a label:\n%s", out)
	}
}

func TestHTTPMiddlewareWriterSupportsFlush(t *testing.T) {
	h := metrics.New().HTTPMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("Flush through the wrapper: %v", err)
		}
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/stream", nil))
}

func TestRegistererExposesCustomCollectors(t *testing.T) {
	reg := metrics.New()
	c := prometheus.NewCounter(prometheus.CounterOpts{Name: "sfm_test_events_total", Help: "test"})
	reg.Registerer().MustRegister(c)
	c.Inc()
	if out := scrape(t, reg); !strings.Contains(out, "sfm_test_events_total 1") {
		t.Errorf("custom collector missing:\n%s", out)
	}
}
```

Acrescente a `server/internal/cli/serve_test.go`:

```go
func TestMetricsListenerIsSeparate(t *testing.T) {
	env := map[string]string{
		"SFM_DATABASE_URL": pgtest.NewDatabase(t),
		"SFM_HTTP_ADDR":    freeAddr(t),
		"SFM_METRICS_ADDR": freeAddr(t),
	}
	stop := startServe(t, env)
	defer stop()

	getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/healthz")

	resp, err := http.Get("http://" + env["SFM_METRICS_ADDR"] + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	out := string(b)
	if resp.StatusCode != 200 || !strings.Contains(out, "sfm_build_info") ||
		!strings.Contains(out, `sfm_http_requests_total{method="GET",route="/healthz",status="200"}`) {
		t.Errorf("metrics listener: %d\n%s", resp.StatusCode, out)
	}

	if code, body := getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/metrics"); code != 404 || body["code"] != "not_found" {
		t.Errorf("/metrics on the API listener: %d %v, want a 404 problem", code, body)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `cd server && go get github.com/prometheus/client_golang@v1.25.0 && go test ./internal/metrics/ ./internal/cli/`
Expected: FAIL de compilação em `metrics`; em `cli`, `TestMetricsListenerIsSeparate` falha por conexão recusada.

- [ ] **Step 3: Implement `metrics` and wire it into `httpapi` and `serve`**

Conforme a interface. O servidor de métricas também é encerrado por `runHTTP`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `cd server && go mod tidy && go test -race -count=1 ./...`
Expected: `ok` em todos os pacotes.

- [ ] **Step 5: Commit**

```bash
git add -A
git commit -s -m "feat(server): expose Prometheus metrics on a separate listener"
```

---

### Task 9: Imagem Docker, Compose de desenvolvimento e teste de fumaça

**Files:**
- Create: `server/Dockerfile`, `server/.dockerignore`
- Create: `infra/compose/docker-compose.yml`, `infra/compose/.env.example`
- Modify: `Makefile`, `README.md`
- Test: `infra/scripts/smoke.sh`

**Interfaces:**
- Consumes: o binário `sfm` com `serve` e `healthcheck` (Task 7); `SFM_METRICS_ADDR` (Task 8).
- Produces:
  - Imagem do servidor: usuário sem privilégios (uid 10001), porta 8080, `ENTRYPOINT ["/usr/local/bin/sfm"]`, `CMD ["serve"]`, `HEALTHCHECK` com `sfm healthcheck`.
  - Projeto Compose `sfm` com os serviços `postgres` e `server`.
  - `make dev-up`, `make dev-down`, `make compose-config`, `make smoke`.
  - `infra/scripts/smoke.sh [--keep]`: sobe a pilha num projeto isolado (`sfm-smoke`, portas 18080 e 19090), verifica e derruba com os volumes, a menos de `--keep`. Última linha em caso de sucesso: `SMOKE PASS`.

- [ ] **Step 1: Write the failing test**

`infra/scripts/smoke.sh`:

```bash
#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# End-to-end smoke test of the development stack. Usage: smoke.sh [--keep]
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
keep="${1:-}"
envfile="$(mktemp)"
cat >"$envfile" <<EOF
SFM_POSTGRES_PASSWORD=smoke$RANDOM$RANDOM
SFM_HTTP_PORT=18080
SFM_METRICS_PORT=19090
EOF
api="http://127.0.0.1:18080"

dc() { docker compose -p sfm-smoke -f "$root/infra/compose/docker-compose.yml" --env-file "$envfile" "$@"; }
finish() {
  if [ "$keep" != "--keep" ]; then dc down -v --remove-orphans >/dev/null 2>&1 || true; fi
  rm -f "$envfile"
}
trap finish EXIT
fail() { echo "SMOKE FAIL: $1" >&2; dc logs --tail 40 server >&2 || true; exit 1; }
status() { curl -s -o /dev/null -w '%{http_code}' "$1" || true; }
wait_status() { # url wanted seconds
  for _ in $(seq "$3"); do [ "$(status "$1")" = "$2" ] && return 0; sleep 1; done
  return 1
}
instance_id() { curl -fsS "$api/v1/server-info" | grep -oE '"instance_id":"[0-9a-f-]{36}"'; }

echo "1. stack starts and becomes healthy"
dc up -d --build --wait || fail "compose up"

echo "2. liveness"
[ "$(curl -fsS "$api/healthz")" = '{"status":"ok"}' ] || fail "/healthz body"

echo "3. readiness"
[ "$(status "$api/readyz")" = 200 ] || fail "/readyz is not 200"

echo "4. server-info"
curl -fsS "$api/v1/server-info" | grep -q '"api_version":"v1"' || fail "api_version"
first="$(instance_id)" || fail "instance_id is not a UUID"

echo "5. identity survives a restart"
dc restart server >/dev/null && wait_status "$api/readyz" 200 30 || fail "server did not come back"
[ "$(instance_id)" = "$first" ] || fail "instance_id changed after restart"

echo "6. metrics on their own port only"
curl -fsS http://127.0.0.1:19090/metrics | grep -q '^sfm_build_info' || fail "metrics"
[ "$(status "$api/metrics")" = 404 ] || fail "/metrics must not be served on the API port"

echo "7. database down: not ready, still alive"
dc stop postgres >/dev/null
wait_status "$api/readyz" 503 15 || fail "/readyz did not turn 503"
curl -s "$api/readyz" | grep -q '"code":"not_ready"' || fail "/readyz problem code"
[ "$(status "$api/healthz")" = 200 ] || fail "/healthz must stay 200 without the database"

echo "8. database back: ready again without restarting the server"
dc start postgres >/dev/null
wait_status "$api/readyz" 200 30 || fail "/readyz did not recover"

echo "SMOKE PASS"
```

- [ ] **Step 2: Run test to verify it fails**

Run: `bash infra/scripts/smoke.sh`
Expected: `SMOKE FAIL: compose up` (o arquivo Compose ainda não existe).

- [ ] **Step 3: Criar o `Dockerfile` e o `.dockerignore`**

`server/Dockerfile`:

```dockerfile
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
FROM golang:1.27-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG COMMIT=unknown
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X github.com/syvoray/sfm/server/internal/buildinfo.Version=${VERSION} -X github.com/syvoray/sfm/server/internal/buildinfo.Commit=${COMMIT}" \
    -o /out/sfm ./cmd/sfm

FROM debian:trixie-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --system --uid 10001 --no-create-home --shell /usr/sbin/nologin sfm
COPY --from=build /out/sfm /usr/local/bin/sfm
USER 10001
EXPOSE 8080
HEALTHCHECK --interval=10s --timeout=3s --start-period=20s --retries=3 CMD ["/usr/local/bin/sfm", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/sfm"]
CMD ["serve"]
```

`server/.dockerignore`: `bin/`, `.git`, `**/*.test`, `coverage.out`.

- [ ] **Step 4: Criar o Compose e o exemplo de ambiente**

`infra/compose/docker-compose.yml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: sfm

services:
  postgres:
    image: postgres:18
    environment:
      POSTGRES_USER: sfm
      POSTGRES_DB: sfm
      POSTGRES_PASSWORD: ${SFM_POSTGRES_PASSWORD:?set SFM_POSTGRES_PASSWORD}
    volumes:
      # PostgreSQL 18 images keep data under /var/lib/postgresql/18, so the volume mounts here.
      - pgdata:/var/lib/postgresql
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U sfm -d sfm"]
      interval: 5s
      timeout: 3s
      retries: 20
    restart: unless-stopped

  server:
    build:
      context: ../../server
      args:
        VERSION: ${SFM_VERSION:-dev}
        COMMIT: ${SFM_COMMIT:-unknown}
    environment:
      SFM_DATABASE_URL: postgres://sfm:${SFM_POSTGRES_PASSWORD}@postgres:5432/sfm?sslmode=disable
      SFM_HTTP_ADDR: ":8080"
      SFM_METRICS_ADDR: ":9090"
    ports:
      - "${SFM_HTTP_PORT:-8080}:8080"
      - "127.0.0.1:${SFM_METRICS_PORT:-9090}:9090"
    depends_on:
      postgres:
        condition: service_healthy
    restart: unless-stopped

volumes:
  pgdata:
```

`infra/compose/.env.example`:

```
# Copy to .env and change the password. Use only letters, digits, - and _ (it goes into a URL).
SFM_POSTGRES_PASSWORD=change-me
SFM_HTTP_PORT=8080
SFM_METRICS_PORT=9090
```

- [ ] **Step 5: Acrescentar os alvos ao `Makefile` da raiz e o início rápido ao README**

```make
COMPOSE := docker compose -f infra/compose/docker-compose.yml

.PHONY: compose-config dev-up dev-down smoke

compose-config:
	$(COMPOSE) --env-file infra/compose/.env.example config -q

dev-up:
	@test -f infra/compose/.env || cp infra/compose/.env.example infra/compose/.env
	$(COMPOSE) --env-file infra/compose/.env up -d --build --wait

dev-down:
	$(COMPOSE) --env-file infra/compose/.env down

smoke:
	bash infra/scripts/smoke.sh
```

No `README.md`, uma seção "Quick start" com `make dev-up`, `curl http://localhost:8080/v1/server-info` e `make dev-down`.

- [ ] **Step 6: Run test to verify it passes**

Run: `make compose-config && make smoke`
Expected: `compose-config` sai com 0; a última linha de `smoke` é `SMOKE PASS`.

- [ ] **Step 7: Commit**

```bash
git add -A && make check-headers
git commit -s -m "feat(infra): add server image, development compose stack and smoke test"
```

---

### Task 10: Lint e integração contínua

**Files:**
- Create: `server/.golangci.yml`
- Create: `.github/workflows/server.yml`, `.github/workflows/repo.yml`
- Modify: `server/Makefile` (alvos `lint`, `check-generated`, `license-check`), `Makefile` (alvos `server-lint`, `server-check-generated`, `server-license-check`, `shellcheck`, `actionlint`, `ci`), `server/tools.mod`, `CONTRIBUTING.md`

**Interfaces:**
- Consumes: todos os alvos `make` das tarefas anteriores.
- Produces:
  - `make -C server lint`: `go vet ./...` e depois golangci-lint.
  - `make -C server check-generated`: regenera e falha, com a mensagem `generated code is out of date: run 'make server-generate' and commit`, se `git status --porcelain -- . ../api` não for vazio.
  - `make -C server license-check`: falha se alguma dependência que entra no binário tiver licença fora da lista de Global Constraints.
  - `make ci` na raiz, nesta ordem: `check-headers`, `server-check-generated`, `server-lint`, `server-license-check`, `server-test`, `compose-config`, `actionlint`, `smoke`.
  - `make shellcheck` (roda no CI; localmente só se a ferramenta existir).
  - Workflows `server` e `repo`.

- [ ] **Step 1: Fixar as ferramentas**

```bash
cd server
go get -tool -modfile=tools.mod github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
go get -tool -modfile=tools.mod github.com/google/go-licenses/v2@v2.0.1
```

Expected: `go tool -modfile=tools.mod golangci-lint version` menciona `2.15.0`; `awk '/^tool \(/,/^\)/' tools.mod | grep -c github.com` imprime `4` (oapi-codegen, sqlc, golangci-lint, go-licenses). O actionlint fica fora do `tools.mod` de propósito (ver "Fatos verificados").

- [ ] **Step 2: Criar a configuração do linter e os alvos**

`server/.golangci.yml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
version: "2"
linters:
  default: standard
  enable:
    - bodyclose
    - errorlint
    - misspell
formatters:
  enable:
    - gofmt
    - goimports
```

No `server/Makefile`:

```make
lint:
	go vet ./...
	$(GO_TOOL) golangci-lint run

check-generated: generate
	@test -z "$$(git status --porcelain -- . ../api)" || { \
	  git status --short -- . ../api; \
	  echo "generated code is out of date: run 'make server-generate' and commit"; exit 1; }

ALLOWED_LICENSES := Apache-2.0,MIT,BSD-2-Clause,BSD-3-Clause,ISC,Zlib,MPL-2.0

license-check:
	$(GO_TOOL) go-licenses check ./... --ignore github.com/syvoray/sfm --allowed_licenses=$(ALLOWED_LICENSES)
```

No `Makefile` da raiz, acrescente `server-lint`, `server-check-generated` e `server-license-check` à regra de delegação e:

```make
.PHONY: shellcheck actionlint ci

shellcheck:
	shellcheck scripts/*.sh scripts/tests/*.sh infra/scripts/*.sh

actionlint:
	go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12 .github/workflows/*.yml

ci: check-headers server-check-generated server-lint server-license-check server-test compose-config actionlint smoke
```

- [ ] **Step 3: Run the linter and the license check, and fix what they report**

Run: `make server-lint`
Expected: código de saída 0. Corrija no código o que for apontado; não desligue linters nem acrescente `//nolint` sem justificar na mesma linha.

Run: `make server-license-check`
Expected: código de saída 0 e nenhuma saída. Uma linha `Not allowed license` significa trocar a dependência, não ampliar a lista.

- [ ] **Step 4: Criar os workflows**

`.github/workflows/server.yml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: server
on:
  push:
    branches: [main]
    paths: ["server/**", "api/**", ".github/workflows/server.yml"]
  pull_request:
    paths: ["server/**", "api/**", ".github/workflows/server.yml"]
permissions:
  contents: read
jobs:
  check:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: server/go.mod
          cache-dependency-path: |
            server/go.sum
            server/tools.sum
      - run: make server-check-generated
      - run: make server-lint
      - run: make server-license-check
      - run: make server-test
  image:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - run: docker build -t sfm-server:ci server
```

`.github/workflows/repo.yml`:

```yaml
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
name: repo
on:
  push:
    branches: [main]
  pull_request:
permissions:
  contents: read
jobs:
  checks:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: server/go.mod
          cache-dependency-path: |
            server/go.sum
            server/tools.sum
      - run: make check-headers
      - run: make shellcheck
      - run: make compose-config
      - run: make actionlint
  smoke:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - run: make smoke
```

- [ ] **Step 5: Run the full local gate**

Run: `git add -A && make ci`
Expected: código de saída 0; `actionlint` sem achados; última linha `SMOKE PASS`.

- [ ] **Step 6: Atualizar o `CONTRIBUTING.md` e commit**

Acrescente a lista dos alvos `make` e o que cada um faz, e a nota de que `shellcheck` roda no CI.

```bash
git add -A
git commit -s -m "ci: add lint configuration and GitHub Actions workflows"
```

---

## Fora do escopo deste plano

- Autenticação, arquivos, fila e worker: P02.
- Qualquer chamada de IA, Qdrant ou Tika: P03 em diante.
- Apps Flutter: P08 em diante. `apps/` e `infra/models/` ficam só com um README.
- `CODE_OF_CONDUCT.md`: depende de um contato para denúncias (spec §21, item 7).
- Publicação de imagens e automação de release: P11.
- Push e pull request: o plano termina com o branch `p01-foundation` local e `make ci` verde. Publicar é decisão do dono do repositório.
