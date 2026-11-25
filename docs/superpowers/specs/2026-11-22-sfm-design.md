# Syvoray File Master (SFM) — Design

- **Data:** 2026-11-22 (revisão 2: camada de IA aberta a qualquer provedor; correções de duas revisões independentes)
- **Status:** documento de design. As decisões de implementação estão reunidas no §20.
- **Licença do projeto:** Apache-2.0

## 1. Resumo

O SFM é um gerenciador de arquivos auto-hospedado. Um servidor guarda todos os arquivos, e uma IA escolhida por quem hospeda lê, ouve e assiste cada arquivo para classificá-lo e torná-lo encontrável pelo significado, não só pelo nome ou pela pasta. Em qualquer arquivo o usuário pode explicar do que se trata, digitando ou gravando áudio, e essa explicação passa a fazer parte do que a busca conhece.

A IA é aberta: cada função pode ser atendida por um modelo local (vLLM, llama.cpp, Ollama, LM Studio) ou por um provedor em nuvem com a chave do próprio dono do servidor (OpenRouter, OpenAI e os demais). Nenhuma função exige um fornecedor específico, e o SFM funciona como gerenciador de arquivos mesmo sem IA nenhuma.

Há apps para Android, iOS, Windows, macOS e Linux. Tudo é open source, num único repositório com projetos separados.

## 2. Requisitos e decisões de design

**Requisitos iniciais**

1. App de gestão de arquivos para Android e iOS, e também Windows, macOS e Linux, com um servidor que armazena tudo.
2. Executar modelos de IA em hosts locais e permitir trocar os modelos usados em tempo de execução.
   A configuração de referência usa Qwen3.8-27B no vLLM para avaliação, classificação e busca.
3. Todos os metadados dos arquivos sempre guardados no Qdrant.
4. O usuário pode gravar áudio ou digitar uma explicação sobre cada arquivo.
5. Arquivos de áudio e vídeo são analisados pelo modelo e os dados semânticos também vão para o Qdrant.
6. Toda busca no Qdrant usa o Qwen3-Embedding-8B e o Qwen3-Reranker-8B.
7. Apps de cada plataforma, servidor e infra em projetos separados, no mesmo repositório.
8. Frontend moderno em tudo.
9. Open source sob Apache-2.0. Nome: Syvoray File Master, sigla SFM.
10. **(complemento)** Quem hospeda escolhe a IA. Pode configurar um provedor como OpenRouter ou
    OpenAI, ou operar vLLM, llama.cpp, Ollama ou LM Studio. A escolha de modelos é feita por função.
11. **(complemento)** Os modelos podem ser distribuídos entre máquinas com GPUs de fabricantes
    diferentes. O §15.2 apresenta uma topologia de exemplo para dimensionar esses hosts.

**Configuração de referência.** Os itens 2, 6 e 10 definem a receita Qwen3.8-27B,
Qwen3-Embedding-8B e Qwen3-Reranker-8B. Em qualquer instalação, toda busca vetorial usa
o modelo de embedding e o reranker que o administrador configurou.

O §20 reúne as decisões sobre linguagem, bibliotecas, modelo de dados, API, pipeline e
divisão em etapas.

O objetivo é encontrar e organizar arquivos sem depender de lembrar o nome ou a pasta,
com a IA escolhida por quem hospeda, inclusive em hardware próprio.

## 3. Objetivos, não-objetivos e anti-objetivos

### Objetivos da v1

- **G1. Gestão de arquivos:** espaços, pastas, upload retomável, download, prévia, renomear, mover, copiar, lixeira com restauração, versões, favoritos, tags, e importação em massa de uma coleção que já existe.
- **G2. Entendimento por IA de cada arquivo:** categoria, tipo de documento, tags, resumo, entidades, idioma e datas relevantes. Para áudio e vídeo: transcrição com tempo e descrição do que aparece na imagem.
- **G3. Anotações por arquivo:** notas digitadas e notas de voz gravadas no app e transcritas.
- **G4. Busca semântica:** toda consulta passa pelo modelo de embedding, pelo Qdrant e pelo reranker. O resultado mostra o trecho que casou e onde ele está (página ou minuto).
- **G5. Perguntar aos arquivos:** resposta em linguagem natural com citações dos arquivos de origem.
- **G6. Apps** para Android, iOS, Windows, macOS e Linux com interface moderna e adaptativa.
- **G7. IA aberta:** cada função de IA pode ser ligada, em tempo de execução, a um provedor em nuvem ou a um runtime local. O servidor testa sozinho se o modelo escolhido dá conta da função.
- **G8. Infra auto-hospedável:** a pilha do SFM sobe com um comando; há receitas prontas para os runtimes locais e para GPUs NVIDIA, AMD, Intel e Apple Silicon.
- **G9. Projeto open source saudável:** monorepo organizado, contrato de API único, CI, testes que rodam sem GPU e sem chave de provedor.

### Não-objetivos da v1

- Sincronização bidirecional de pastas no desktop (estilo Dropbox) e integração com Finder, Explorer ou app Arquivos do iOS.
- Cliente web.
- Edição de documentos e colaboração em tempo real.
- Criptografia ponta a ponta. Ela impediria a análise no servidor. A proteção em repouso fica por conta do disco ou volume.
- Links públicos e compartilhamento com pessoas de fora do servidor.
- Interface para espaços compartilhados entre usuários. O modelo de dados já nasce pronto para isso; a v1 expõe só o espaço pessoal.
- Backup automático do rolo da câmera.
- Transcodificação de vídeo para streaming adaptativo (HLS). O vídeo é servido como está, com suporte a `Range`.
- Descrição de áudio que não é fala (música, ruídos).
- **Orquestração ativa de modelos:** o SFM não manda carregar nem descarregar modelos nos hosts. Ele convive com um modelo ausente (§9.6) e há um script para subir e derrubar (§15.2). Runtimes que carregam sob demanda (Ollama, LM Studio, llama.cpp em modo roteador) já cobrem esse caso sozinhos.
- Cadeia de reserva entre provedores (tentar local e cair para nuvem) e política de IA por espaço. Na v1 cada função tem um único modelo e a política é do servidor inteiro.
- Modelos rodando dentro dos apps.

### Anti-objetivos (fracasso mesmo que funcione)

- **Dado saindo da rede sem decisão explícita de quem hospeda.** Sem telemetria. O servidor só fala com os provedores de IA que o admin configurou, e ligar uma função a um provedor externo exige confirmação e fica visível para todos os usuários (§9.7).
- **Dependência de fornecedor.** Nenhuma função do produto pode exigir um provedor, um runtime ou um modelo específico.
- Busca vetorial em que o servidor escolhe pular o embedding ou o rerank.
- IA movendo, renomeando ou apagando arquivos por conta própria. Metadados gerados pela IA (categoria, tags, resumo) são aplicados automaticamente, mas sempre marcados como da IA e reversíveis; mudança de nome ou de lugar é só sugestão.
- Perda de arquivos. Blobs e Postgres são a verdade; o Qdrant precisa ser sempre reconstruível a partir deles.
- Gestão de arquivos travada quando a IA está fora do ar ou não foi configurada. Upload, navegação e download funcionam sem IA.
- Conta de provedor estourando sem aviso (§9.6).
- Cinco apps divergindo em funcionalidade ou aparência.

## 4. Restrições e ambientes de referência

A topologia de exemplo usa dois hosts de inferência. Os endereços do bloco
`192.0.2.0/24` são reservados para documentação pelo RFC 5737. Substitua-os pelos
endereços da instalação ao configurar o kit.

| Ambiente | Uso de referência |
|---|---|
| `ai-host-a` (`192.0.2.10`) | Host com uma ou mais GPUs para chat, visão, rerank e transcrição. |
| `ai-host-b` (`192.0.2.20`) | Host de inferência para embeddings e outras funções que couberem nele. |
| Estação de desenvolvimento | Go e Docker Compose para o servidor, Flutter e SDKs para os apps. Builds locais de iOS e macOS exigem Xcode. Uma estação com Apple Silicon também pode testar runtimes locais. |

O desenho precisa acomodar diferentes fabricantes de GPU, capacidades de memória e
runtimes. As versões das ferramentas são fixadas nos planos de implementação.

Fatos que moldam o desenho:

- **Qwen3.8-27B** (Apache-2.0, agosto de 2026): modelo denso de 27B que entende texto, imagem e vídeo. Contexto nativo de 262.144 tokens. Raciocínio ligado por padrão, desligável por requisição. Existe checkpoint oficial FP8 e há conversões GGUF com projetor de visão. **Não tem entrada de áudio documentada.**
- **Qwen3-Embedding-8B:** vetores de 4096 dimensões, redutíveis por Matryoshka (32 a 4096), contexto de 32K, sensível a instrução na consulta.
- **Qwen3-Reranker-8B:** servido pelo vLLM em `/v1/rerank` com configuração própria.
- **Protocolos de fato.** Quase todos os provedores e runtimes falam o protocolo da OpenAI para chat (com imagem), embeddings e transcrição. Rerank não tem padrão da OpenAI; o formato de fato é o de Cohere/Jina (`query` + `documents` → `results` com `index` e `relevance_score`), que vLLM, llama.cpp e OpenRouter também atendem. Ollama e LM Studio não têm rota de rerank; LM Studio também não tem de transcrição, e o Ollama passou a documentar `/v1/audio/transcriptions` (confirmado na documentação em 2026-11-22; o teste de capacidade decide se o modelo carregado atende).
- **vLLM fora de NVIDIA.** A AMD publica imagens `rocm/vllm` para GPUs compatíveis.
  A Intel publica `intel/llm-scaler-vllm` para a linha Arc Pro. O kit valida o suporte
  de cada variante nos dispositivos usados. Um processo por modelo.
- **Qdrant 1.19:** Query API com `prefetch` e fusão (RRF), vetores esparsos com modificador IDF, índice de payload com `is_tenant`, aliases de coleção, pontos com vetor nomeado ausente, chave de API.

Outras restrições:

- A licença Apache-2.0 limita dependências. Código ligado ao servidor ou aos apps: Apache-2.0, MIT, BSD, ISC, Zlib ou MPL-2.0 sem modificação. LGPL só por ligação dinâmica (GTK, GLib, libsecret e bibliotecas de mídia que os apps de desktop usam). GPL e AGPL nunca ligados ao código; ferramentas GPL (ffmpeg em build GPL, poppler) só como processos separados dentro de contêiner.
- Os modelos entram e saem. O sistema precisa conviver com uma função de IA indisponível por horas, ou nunca configurada.
- Credenciais de hosts e de provedores nunca entram no repositório.

## 5. Abordagens consideradas

### 5.1 Apps

| Abordagem | Como fica | Troca |
|---|---|---|
| **A. Flutter com pacotes compartilhados e um projeto fino por plataforma (escolhida)** | Um kit de UI para os cinco alvos, compilado nativo. Quase todo o código vive em pacotes Dart compartilhados; cada plataforma tem seu próprio projeto com o que é só dela. | Aparência própria em vez de controles nativos de cada sistema. Integrações profundas com o sistema exigem código nativo, que cabe no projeto da plataforma. |
| B. Kotlin Multiplatform + Compose Multiplatform | Android nativo, iOS via Compose, desktop sobre JVM. | Desktop pesado (JVM empacotada), gravação e reprodução de mídia fracas no desktop, menos plugins prontos. |
| C. Tauri 2 com frontend web | Um frontend React para tudo e um cliente web de brinde. | Suporte móvel ainda menos maduro para upload em segundo plano, gravação e compartilhamento; exige Rust. |
| D. Cinco apps nativos | Melhor integração com cada sistema. | Cinco bases de código para manter iguais. Bate direto no anti-objetivo de divergência. |

Escolhi A porque é a única que entrega os cinco alvos com uma só base de UI e um ecossistema de plugins que cobre gravação de áudio, player, upload em segundo plano e cache local. Também atende ao pedido de "um projeto por plataforma" sem quintuplicar código.

### 5.2 Servidor

| Abordagem | Como fica | Troca |
|---|---|---|
| **A. Monólito modular em Go; Postgres como verdade; Qdrant como índice de busca com cópia completa dos metadados; IA por HTTP (escolhida)** | Um binário com API e worker. Transações no Postgres, vetores e metadados pesquisáveis no Qdrant. | Dois bancos para manter em sincronia. Resolvido com um log de mudanças único e reindexação total sempre disponível. |
| B. Python (FastAPI + workers) | Ecossistema rico para ler documentos e SDKs de todos os provedores. | Servir arquivos grandes e concorrência são menos naturais; imagem e implantação mais pesadas. Como toda a IA é remota por HTTP e cabe em poucos adaptadores, a vantagem do Python some. |
| C. Só Qdrant, sem banco relacional | Um banco a menos. | Qdrant não tem transações. Árvore de pastas, renomear, mover, sessões de upload, fila e permissões ficariam frágeis. Bate no anti-objetivo de perda de arquivos. |
| D. Microsserviços com broker de mensagens | Escala cada parte isoladamente. | Complexidade operacional que um projeto auto-hospedado não justifica. |

Escolhi A. O requisito "todos os metadados sempre no Qdrant" é cumprido: cada arquivo tem no Qdrant um ponto com **todos** os seus metadados, mantido em sincronia em segundos. O Postgres existe para o que precisa de transação.

### 5.3 Modelo de dados de busca no Qdrant

| Abordagem | Troca |
|---|---|
| **A. Duas coleções: `files` (um ponto por arquivo, metadados completos) e `chunks` (vários pontos por arquivo: conteúdo, transcrição, descrição visual, notas e um "cartão" do arquivo) (escolhida)** | Mudanças de metadado precisam atualizar o payload dos chunks do arquivo, o que é uma chamada por filtro. |
| B. Um vetor por arquivo (só o resumo) | Simples, mas não acha o trecho. "Em que minuto falei de X" fica impossível. |
| C. Só chunks, com todos os metadados repetidos em cada um | Atualizações pesadas e sem um registro único por arquivo. |

### 5.4 Áudio e vídeo

| Abordagem | Troca |
|---|---|
| **A. O servidor fatia a mídia com ffmpeg; cada janela de áudio vai para um modelo de transcrição; cada janela de vídeo vai para o modelo de visão como quadros amostrados, junto com a transcrição daquele trecho quando ela já existe (escolhida)** | Mais chamadas, porém funciona com qualquer modelo que aceite imagem, dá marcação de tempo de graça e não depende de o provedor conseguir baixar o vídeo. |
| B. Vídeo inteiro como entrada nativa | Menos chamadas e melhor noção temporal, mas só alguns modelos e runtimes aceitam, é limitado pelo contexto e não cobre áudio. Fica como otimização futura para quem tem um modelo que suporta. |
| C. Modelo omni (áudio e vídeo juntos) | Um modelo a menos, mas amarra o produto a uma classe pequena de modelos. |

### 5.5 Camada de IA

| Abordagem | Como fica | Troca |
|---|---|---|
| **A. Poucos adaptadores de protocolo, catálogo de presets em dados e teste automático de capacidade (escolhida)** | Cinco adaptadores no código cobrem os protocolos de fato. Cada provedor ou runtime é um preset (um arquivo de dados com URL, tipo de autenticação e particularidades). O servidor testa cada modelo na função antes de confiar nele. | Recursos exclusivos de um provedor só entram se houver adaptador ou flag para eles. |
| B. Gateway embutido obrigatório (por exemplo LiteLLM) | Cobertura enorme de provedores sem escrever adaptador. | Um serviço Python a mais em toda instalação e uma dependência que muda rápido; rerank e transcrição continuam vazando diferenças. Quem já tem um gateway pode usá-lo pelo preset "compatível com OpenAI". |
| C. Um adaptador nativo por provedor, com o SDK de cada um | Fidelidade máxima. | Dezenas de adaptadores para manter; cada provedor novo é código. |
| D. Só o protocolo OpenAI | O mais simples. | Sem Anthropic nativo, sem rerank (não existe no protocolo) e sem saída para quem não tem rota de transcrição. |

Escolhi A. Ela cobre a sua lista (OpenRouter, OpenAI, vLLM, llama.cpp, Ollama, LM Studio) e os demais provedores relevantes com pouco código, e acrescentar um provedor compatível é um pull request de dados.

## 6. Arquitetura

```
┌─────────────────────── Apps (Flutter) ────────────────────────┐
│  android · ios · macos · windows · linux  (projetos finos)     │
│  compartilhado: sfm_app · sfm_ui · sfm_core · sfm_api          │
└──────────────────────────┬────────────────────────────────────┘
                           │ HTTPS: REST (OpenAPI) + tus (upload) + SSE (eventos)
┌──────────────────────────▼────────────────────────────────────┐
│  sfm (Go) — um binário                                         │
│  serve:  auth · arquivos · notas · busca · perguntar · admin   │
│  worker: fila · pipeline de ingestão · sincronização do índice │
│  ai:     funções → modelos → conexões (adaptadores + presets)  │
└───┬───────────┬───────────┬───────────┬───────────────────────┘
    │           │           │           │ HTTP, com a chave de quem hospeda
┌───▼───┐  ┌────▼─────┐ ┌───▼────┐ ┌────▼──────────────────────────────┐
│ Blobs │  │ Postgres │ │ Qdrant │ │ IA à escolha, por função           │
│ (FS)  │  │ (verdade)│ │ (busca)│ │ local:  vLLM · llama.cpp · Ollama  │
└───────┘  └──────────┘ └────────┘ │         · LM Studio                │
┌───────┐  ffmpeg, poppler         │ nuvem:  OpenRouter · OpenAI ·      │
│ Tika  │  (processos locais)      │         Anthropic · demais         │
└───────┘                          └────────────────────────────────────┘
```

Princípios:

1. **Arquivo primeiro.** A gestão de arquivos não depende de IA.
2. **IA aberta e trocável.** O servidor conhece funções; quem hospeda escolhe o que atende cada uma.
3. **Capacidade se testa, não se presume.** Um modelo só assume uma função depois de passar no teste dela.
4. **Qdrant sempre reconstruível.** O índice é uma função do que está no Postgres e nos blobs; a manutenção incremental e a reconstrução total dão o mesmo resultado.
5. **Um contrato.** `api/openapi.yaml` é a fonte única para servidor e apps.
6. **Uma base de UI.** Código de tela nunca vive no projeto de uma plataforma.

## 7. Monorepo

```
/
├── LICENSE  NOTICE  README.md  CONTRIBUTING.md  SECURITY.md
├── Makefile                  atalhos de topo (delegam para cada projeto)
├── api/                      contrato OpenAPI 3.0.3 (fonte única)
│   └── openapi.yaml
├── server/                   módulo Go: API, worker e CLI
├── apps/
│   ├── shared/               pacotes Dart: sfm_api, sfm_core, sfm_ui, sfm_app
│   ├── android/              app Flutter só Android
│   ├── ios/                  app Flutter só iOS
│   ├── macos/                app Flutter só macOS
│   ├── windows/              app Flutter só Windows
│   └── linux/                app Flutter só Linux
├── infra/
│   ├── compose/              pilha do SFM (dev e produção)
│   ├── models/               receitas de IA local por runtime + script de subir/derrubar
│   └── scripts/
├── docs/
└── .github/workflows/        CI por projeto, com filtro de caminho
```

Convenções: código, identificadores, mensagens de commit, README e API em inglês; interface dos apps em inglês e pt-BR; cabeçalho SPDX (`SPDX-License-Identifier: Apache-2.0`) em todo arquivo-fonte; contribuições com DCO (`Signed-off-by`), sem CLA. O contrato usa OpenAPI 3.0.3, e não 3.1, porque é o que os geradores de Go e de Dart suportam por inteiro (**decisão de design**). Um código de conduta entra quando houver um contato para denúncias (§21).

## 8. Servidor

### 8.1 Forma

Um binário `sfm` com subcomandos: `serve` (API), `worker` (pipeline), `migrate`, `admin` (criar usuário, importar pasta, reindexar) e `version`. `serve --with-worker` roda os dois no mesmo processo para instalações pequenas.

Pilha (**decisão de design**): Go 1.27; `net/http` da biblioteca padrão com tipos e interface de servidor gerados do OpenAPI por `oapi-codegen`; PostgreSQL 18 com `pgx` e consultas geradas por `sqlc`; migrações SQL embutidas no binário; cliente oficial do Qdrant em Go (gRPC); `tusd` embutido para upload retomável; `log/slog`; métricas Prometheus.

Pacotes internos e responsabilidade de cada um:

| Pacote | Responsabilidade |
|---|---|
| `config` | Configuração por variáveis `SFM_*`. |
| `httpapi` | Roteamento, middlewares (auth, id de requisição, log, limite de taxa) e handlers. |
| `auth` | Senhas (argon2id), token de acesso curto (JWT), token de renovação rotativo por dispositivo, URLs assinadas de conteúdo. |
| `store` | Acesso ao Postgres e migrações. |
| `blob` | Armazenamento de conteúdo endereçado por SHA-256. Driver de sistema de arquivos na v1; a interface comporta S3 depois. |
| `files` | Espaços, nós (pastas e arquivos), versões, lixeira, tags, favoritos, importação. Toda mutação grava no log de mudanças. |
| `upload` | Sessões tus; ao concluir, calcula o hash, deduplica, cria a versão e dispara o pipeline. |
| `notes` | Notas de texto e de voz. |
| `jobs` | Fila no Postgres (`FOR UPDATE SKIP LOCKED`), pools por tipo de job, novas tentativas com recuo, espera por modelo indisponível ou orçamento esgotado. |
| `pipeline` | Estágios de ingestão e sua orquestração (§10). |
| `extract` | Extração por tipo de arquivo: texto nativo, PDF (poppler), demais documentos (Tika), mídia (ffmpeg/ffprobe). |
| `ai` | Conexões, modelos, funções, adaptadores, catálogo de presets, testes de capacidade, medição de uso (§9). |
| `lexical` | Tokenização e vetor esparso (§12.3). |
| `index` | Coleções, aliases, upsert, sincronização e reindexação no Qdrant (§12). |
| `search` | Pipeline de busca e de perguntas (§13). |
| `events` | Fluxo SSE por usuário. |
| `fakeai` | Servidor falso, determinístico, que fala os protocolos dos adaptadores, para testes e desenvolvimento sem GPU e sem chave. |

Dependências de execução no contêiner do servidor: `ffmpeg` e `poppler-utils`. O Tika roda em contêiner separado.

### 8.2 Modelo de dados (Postgres)

Identificadores são UUIDv7 gerados no servidor. Datas em UTC.

| Tabela | Conteúdo essencial |
|---|---|
| `users` | e-mail único, nome, hash da senha, papel (`admin`/`user`), idioma. |
| `sessions` | usuário, dispositivo, plataforma, geração atual do token de renovação e instante da última rotação, validade, revogação. O token em si não é guardado: é derivado do id da sessão e da geração (§8.3). |
| `spaces`, `space_members` | espaço (`personal`/`shared`), dono, idioma dos metadados; membros com papel (`owner`/`editor`/`viewer`). |
| `nodes` | espaço, pai, tipo (`folder`/`file`), nome, nome normalizado, versão atual, criador, datas, `trashed_at`. Nome único entre irmãos vivos, sem diferenciar maiúsculas. Cada espaço tem um nó raiz. |
| `file_versions` | nó, blob, tamanho, MIME, SHA-256, número da versão, data do arquivo no cliente, dispositivo de origem. |
| `blobs` | SHA-256 único, tamanho, chave de armazenamento. Mesmo conteúdo é guardado uma vez. |
| `tags`, `node_tags` | tag por espaço; vínculo com origem (`user`/`ai`) e marca de rejeitada. |
| `favorites` | usuário, nó. |
| `notes` | nó, autor, tipo (`text`/`voice`), texto (ou transcrição), blob do áudio, duração, estado da transcrição, idioma. |
| `analyses` | por versão: categoria, tipo de documento, título, resumo, idioma, entidades, datas, valores, sensibilidade, nome sugerido, modelo usado, versão do pipeline, e quais campos o usuário corrigiu. |
| `artifacts` | saídas intermediárias por versão (texto extraído, transcrição com tempo, descrições visuais, metadados técnicos). Permitem reanalisar e reindexar sem reextrair. |
| `chunks` | id (igual ao id do ponto no Qdrant), nó, versão ou nota, tipo, ordem, texto, localizador (página ou intervalo de tempo). |
| `pipeline_runs` | por versão: estado geral e estado de cada estágio, com motivo. |
| `jobs` | tipo, payload, estado, prioridade, tentativas, agendamento, trava, erro, chave de unicidade. |
| `changes` | log só de acréscimo: sequência, espaço, nó, operação, data. Alimenta a sincronização do Qdrant, o SSE e, no futuro, a sincronização dos clientes. |
| `index_targets` | cada par de coleções físicas no Qdrant: impressão digital, o modelo de embedding daquele alvo com o perfil congelado (ou nenhum, num alvo só de termos), vetores-canário, estado (`building`/`active`/`retiring`) e cursor próprio no log `changes`. |
| `index_points` | por alvo e chunk: estado do vetor denso (`pending`/`done`) e a sequência de mudança já aplicada. |
| `ai_connections` | conexão com um provedor ou runtime: preset, URL, credencial cifrada, cabeçalhos extras, localidade (`local`/`external`), opções, limites (concorrência, requisições por minuto) e orçamento diário por função. |
| `ai_models` | modelo registrado numa conexão: nome no provedor, funções que atende e perfil (§9.2), com a origem de cada dado do perfil. |
| `ai_roles` | função → modelo, com concorrência por função e ajustes por uso (§9.8): nível de raciocínio, temperatura, saída máxima e tempo máximo. |
| `ai_probes` | resultado dos testes de capacidade por modelo e função. |
| `ai_usage` | por dia, conexão, modelo e função: requisições, tokens de entrada e saída, segundos de áudio, custo estimado. |
| `settings` | taxonomia, parâmetros de busca e demais ajustes editáveis. |

Regras:

- **Versões:** enviar um arquivo com o nome de um irmão existente segue a política pedida pelo cliente: `version` (nova versão, padrão ao substituir), `rename` (mantém os dois) ou `fail`. Guardam-se as últimas 10 versões por arquivo (configurável). Só a versão atual é analisada e indexada.
- **Lixeira:** exclusão é lógica. Retenção de 30 dias (configurável), depois purga. O blob é removido quando nenhuma versão o referencia.
- **Tags da IA** são aplicadas direto em `node_tags` com origem `ai`. Remover uma tag da IA a marca como rejeitada, e ela não volta em reanálises. Confirmar uma tag da IA muda a origem para `user`.
- **Autorização:** toda operação em nó verifica a participação do usuário no espaço.
- **Importação em massa:** `sfm admin import` percorre um diretório visível ao servidor e cria pastas e arquivos preservando nomes e datas, deduplicando por hash. O conteúdo é copiado; a origem não é alterada. O pipeline roda com prioridade baixa.

### 8.3 API

REST em JSON sob `/v1`, descrita em `api/openapi.yaml`. Campos em `snake_case`, paginação por cursor opaco, erros em `application/problem+json`, datas em RFC 3339.

| Área | Rotas principais |
|---|---|
| Sistema | `GET /healthz`, `GET /readyz`, `GET /v1/server-info` (versão, recursos, limites, versão mínima do cliente). |
| Auth | `POST /v1/setup` (cria o primeiro admin se não houver usuários), `POST /v1/auth/login`, `/refresh`, `/logout`, `GET /v1/me`, sessões (listar, revogar). |
| Espaços e nós | `GET /v1/spaces`; `GET /v1/nodes/{id}`; `GET /v1/nodes/{id}/children`; `POST /v1/folders`; `PATCH /v1/nodes/{id}` (renomear, mover); `POST /v1/nodes/{id}/copy`; `DELETE /v1/nodes/{id}` (lixeira); `POST /v1/nodes/{id}/restore`; `GET /v1/trash`; `DELETE /v1/trash/{id}`. |
| Listagens | `GET /v1/files` com filtros estruturados (tipo de mídia, categoria, tag, favorito) e ordenação (recentes, nome, tamanho). Atende Recentes, Favoritos e os atalhos por tipo. Vem do Postgres. |
| Upload | Protocolo tus em `/v1/uploads` com metadados (espaço, pasta, nome, data no cliente, política de conflito). A URL devolvida na criação é a credencial daquele upload. |
| Conteúdo | `GET /v1/files/{id}/content` (`Range`, `ETag`, `?version=`); `GET /v1/files/{id}/thumbnail?size=`; versões (listar, restaurar). Aceitam o token de acesso ou uma URL assinada. |
| IA do arquivo | `GET /v1/files/{id}` (nó + análise + estado do pipeline + URLs assinadas); `GET /v1/files/{id}/text`; `GET /v1/files/{id}/transcript`; `POST /v1/files/{id}/reanalyze`; `PATCH /v1/files/{id}/analysis` (correções do usuário). |
| Tags e favoritos | `GET/POST /v1/tags`; `PUT /v1/files/{id}/tags`; `PUT/DELETE /v1/files/{id}/favorite`. |
| Notas | `GET/POST /v1/files/{id}/notes` (JSON para texto, multipart para áudio); `PATCH/DELETE /v1/notes/{id}`; `GET /v1/notes/{id}/audio`. |
| Busca | `POST /v1/search`; `POST /v1/ask` (SSE); `GET /v1/files/{id}/similar`; `GET /v1/suggest?q=` (sugestão instantânea por nome). |
| Estado da IA | `GET /v1/ai/status`: para cada função, se está configurada, se está disponível, o rótulo do provedor e se é local ou externa. Visível a qualquer usuário autenticado. |
| Eventos | `GET /v1/events` (SSE: mudanças em nós, progresso do pipeline, transcrição de nota pronta, mudança no estado da IA). |
| Admin | IA: presets disponíveis; conexões (criar, alterar, remover, descobrir modelos); modelos; funções; testar; uso e orçamento. Também: usuários; fila; reindexar; taxonomia. |

**Credenciais para requisições longas ou agendadas pelo sistema:**

- **URL assinada de conteúdo.** `GET /v1/files/{id}` devolve URLs de conteúdo e de miniatura com um token HMAC que vale só para aquele arquivo, versão e usuário, por 6 horas. Players nativos usam essa URL e não dependem do token de acesso de 15 minutos.
- **URL de upload como credencial.** A criação do upload exige o token de acesso; a URL devolvida contém um segredo aleatório e vale até o upload terminar ou por 7 dias. Um upload em segundo plano continua sem precisar renovar token.
- **Renovação com tolerância.** O token de renovação é derivado do id da sessão e de um número de geração, com uma subchave de `SFM_SECRET_KEY`; o banco guarda só a geração atual. Renovar com a geração atual avança a geração. Renovar com a geração imediatamente anterior, até 60 segundos depois da rotação, devolve o mesmo token da geração atual e um token de acesso novo, de modo que o app e um processo em segundo plano terminam com o mesmo token em vez de se derrubarem. Qualquer geração mais antiga é reuso e revoga a sessão.

## 9. Camada de IA

### 9.1 Funções

O produto precisa de cinco funções. O código do servidor só fala com funções; nunca cita um modelo.

| Função | Uso | Sem ela |
|---|---|---|
| `chat` | classificar, resumir, entender a consulta, responder perguntas | sem categoria, resumo e tags da IA; sem Perguntar |
| `vision` | descrever imagens, páginas escaneadas e quadros de vídeo | imagens e vídeos indexados só por nome, metadados, transcrição e notas |
| `asr` | transcrever fala | notas de voz ficam só como áudio; áudio e vídeo sem transcrição |
| `embed` | vetores para a busca | busca só por termos (degradada) |
| `rerank` | reordenar candidatos | busca na ordem da fusão (degradada) |

`chat` e `vision` podem usar o mesmo modelo, como o Qwen3.8-27B. Esse modelo não
aceita áudio, então as notas de voz e os arquivos de áudio precisam de um modelo de
transcrição na função `asr`.

### 9.2 Conexões, modelos e funções

Três níveis, todos editáveis em tempo de execução pela administração:

- **Conexão:** uma conta num provedor ou um runtime local. Tem um preset, URL, credencial,
  localidade e limites. Exemplos: “OpenRouter (conta própria)”, “vLLM em `ai-host-b`” e
  “Ollama na estação local”.
- **Modelo:** um modelo dentro de uma conexão, com as funções que atende e um **perfil**. O perfil guarda o que o servidor precisa saber para usar bem aquele modelo:
  - chat e visão: janela de contexto, saída máxima, se aceita imagem (quantas por chamada e de que tamanho), modo de saída estruturada, como se controla o raciocínio;
  - embedding: dimensão, máximo de tokens por entrada, formato da consulta e do documento, parâmetros extras;
  - rerank: variante da API ou "via chat", máximo de documentos por chamada;
  - transcrição: variante da API, duração e tamanho máximos por trecho.
- **Função:** qual modelo atende cada uma das cinco funções, com ajustes próprios.

O perfil é preenchido nesta ordem, e a tela mostra de onde veio cada dado: catálogo de modelos conhecidos → metadados que o provedor informa na descoberta → resultado do teste de capacidade → ajuste manual do admin.

Qualquer combinação vale. Por exemplo: `chat` e `vision` no OpenRouter, `embed` e `rerank` no llama.cpp local, `asr` num servidor Whisper.

### 9.3 Adaptadores

Cinco adaptadores no código cobrem os protocolos de fato:

| Adaptador | Funções | Fala com |
|---|---|---|
| `openai` | chat, visão, embedding, transcrição | OpenAI, OpenRouter, vLLM, llama.cpp, Ollama, LM Studio e qualquer serviço compatível |
| `anthropic` | chat, visão | Anthropic (API de mensagens nativa) |
| `rerank-http` | rerank | rotas no formato Cohere/Jina: vLLM, llama.cpp, OpenRouter, Cohere, Jina e outros; aceita as variantes de caminho e de nomes de campo |
| `rerank-llm` | rerank | qualquer modelo de chat: ele pontua os candidatos e devolve JSON |
| `asr-chat` | transcrição | qualquer modelo de chat que aceite áudio, com um prompt de transcrição |

Os dois últimos existem para que nenhuma instalação fique sem uma função por falta de rota no provedor. Com `rerank-llm`, quem só tem OpenAI, Ollama ou LM Studio também cumpre a regra de sempre reordenar. Ele custa mais e é mais lento que um reranker dedicado, e a tela diz isso.

Diferenças pequenas entre serviços que falam o mesmo protocolo (por exemplo, transcrição por JSON com base64 em vez de multipart, ou o parâmetro que desliga o raciocínio) são flags do preset, não adaptadores novos.

### 9.4 Presets

Um preset é um arquivo de dados versionado no repositório: nome, se é local ou nuvem, URL padrão, tipo de autenticação, qual adaptador usar em cada função, como descobrir modelos, particularidades e opções padrão. Acrescentar um provedor compatível não exige código.

**Nível 1** — exercitados pelos testes do projeto e pelas suítes ao vivo dos mantenedores:

| Preset | chat e visão | embedding | rerank | transcrição |
|---|---|---|---|---|
| OpenRouter | sim | sim | sim (API) | sim |
| OpenAI | sim | sim | via chat | sim |
| Anthropic | sim | — | via chat | — |
| vLLM | sim | sim | sim (API) | sim |
| llama.cpp | sim | sim | sim (API) | — |
| Ollama | sim | sim | via chat | sim (pelo teste) |
| LM Studio | sim | sim | via chat | — |

**Nível 2** — presets mantidos com a ajuda da comunidade, com as capacidades declaradas no catálogo e confirmadas pelo teste: Google Gemini, Mistral, Groq, Together, Fireworks, DeepInfra, xAI, DeepSeek, Cohere, Jina, Voyage, LocalAI, Infinity e TEI.

**Genéricos:** "compatível com OpenAI" e "rerank HTTP", para qualquer outro serviço, incluindo um gateway próprio e servidores Whisper locais para transcrição.

A tabela é o que o preset presume. O que vale é o resultado do teste (§9.5), porque as capacidades dependem do modelo carregado e mudam entre versões.

O catálogo também traz perfis de modelos conhecidos, casados pelo nome sem depender do provedor. `Qwen/Qwen3-Embedding-8B` no vLLM, `qwen3-embedding:8b` no Ollama e `qwen/qwen3-embedding-8b` no OpenRouter recebem o mesmo perfil: 4096 dimensões e consulta no formato `Instruct: {tarefa}\nQuery:{consulta}`.

### 9.5 Descoberta e teste de capacidade

- **Descobrir:** ao criar uma conexão, o servidor lista os modelos pelo meio que o preset indica e, quando o provedor informa (modalidades, contexto, preço), já preenche o perfil. Digitar o nome à mão sempre é possível.
- **Testar:** antes de um modelo assumir uma função, e de novo sob demanda, o servidor roda uma prova daquela função com dados embutidos:
  - chat: devolver um JSON que valida num schema; e uma sonda de contexto, que detecta runtimes que cortam o prompt em silêncio;
  - visão: ler um número numa imagem de teste;
  - embedding: dimensão, vetor não nulo, e um par parecido mais próximo que um par diferente;
  - rerank: pôr em primeiro o documento obviamente relevante entre três, e calibrar o corte de relevância daquele reranker (§13.2);
  - transcrição: transcrever uma fala curta de teste.
- O resultado fica guardado com data, latência e mensagem de erro, e aparece na tela. Um modelo reprovado não assume a função.

### 9.6 Disponibilidade, limites e custo

- **Saúde.** Um verificador consulta cada conexão a intervalos curtos. Função sem modelo, com conexão fora do ar ou cujo modelo sumiu da lista fica **indisponível**.
- **Espera, não falha.** Jobs que precisam de uma função indisponível ficam em espera sem gastar tentativas e voltam sozinhos quando ela volta. O mesmo vale para função não configurada: o trabalho fica pendente e é feito quando alguém configurar.
- **Carga sob demanda.** Runtimes que carregam o modelo na primeira chamada recebem um tempo máximo maior para essa chamada.
- **Limites por conexão:** concorrência, requisições por minuto, e respeito a `429` e `Retry-After` com recuo.
- **Uso e orçamento.** Toda chamada é contabilizada em `ai_usage`. O orçamento diário é por conexão **e por função**, na unidade em que aquela função é cobrada (tokens em `chat`, `vision` e `embed`; segundos de áudio em `asr`; documentos pontuados em `rerank`), ou em custo estimado quando o preço é conhecido. Ao esgotar, o trabalho em segundo plano daquela função espera até o dia seguinte; busca e Perguntar não são bloqueados pelo orçamento de ingestão. Uma conexão externa só é confirmada com um orçamento definido, ainda que seja "sem limite" por escolha explícita.
- **Estimativa antes de gastar.** Sempre que uma ação vai gerar trabalho em massa, a tela mostra antes a estimativa de chamadas, unidades e custo e pede confirmação: ligar uma função enquanto há arquivos pendentes (o caso de configurar a IA depois de já ter uma coleção guardada), importar, reanalisar e reindexar.
- **Troca de modelo de embedding** por um de outra família, ou com outra dimensão, muda a impressão digital do índice e dispara reindexação. Levar o mesmo modelo para outro runtime não (§12.4).

### 9.7 Privacidade

- Cada conexão é **local** ou **externa**. Quem decide é o endereço para o qual o servidor de fato se conecta: loopback e redes privadas são locais; todo o resto é externo. A tela não permite rotular um endereço público como local; a única exceção é uma lista de hosts em variável de ambiente (`SFM_AI_LOCAL_HOSTS`), para quem tem uma rede privada fora das faixas usuais.
- “Local” quer dizer que o servidor fala com uma máquina na rede da instalação. Se a
  máquina repassar os dados para a nuvem, como num gateway, o SFM não tem como saber.
  A tela de confirmação informa essa limitação.
- Ligar uma função a uma conexão externa pede confirmação e mostra o que passa a ser enviado: em `chat`, texto dos arquivos, notas e, em Perguntar, a pergunta com os trechos; em `vision`, imagens e quadros; em `asr`, áudio; em `embed`, trechos e consultas; em `rerank`, consultas e trechos candidatos. Editar a URL de uma conexão refaz a classificação, e se ela virar externa a confirmação é pedida de novo.
- O entendimento da consulta (§13.2) tem chave própria e vem desligado quando `chat` é externo, para que as buscas não saiam da rede sem alguém pedir.
- `GET /v1/ai/status` informa a todos os usuários se cada função é local ou externa, e os apps mostram isso de forma permanente.
- Com `SFM_AI_EXTERNAL=deny` a regra é aplicada na hora de conectar, não só ao salvar: o servidor só abre conexão de IA para endereços locais, conferindo o endereço já resolvido. É a garantia para quem quer tudo local.
- Nenhuma chamada de IA segue redirecionamento para outro host.
- Os presets de nuvem vêm com a opção mais privada que o provedor oferece (por exemplo, negar uso dos dados para treino no OpenRouter).
- Chaves ficam cifradas no banco e nunca são devolvidas pela API.

### 9.8 Como o servidor chama os modelos

- **Saída estruturada em três degraus**, conforme o perfil: JSON Schema imposto pelo provedor; modo JSON; ou schema no prompt. Em todos, o servidor valida a resposta no schema e, se falhar, pede correção até duas vezes. Resposta inválida depois disso é falha do job.
- **Ajustes por uso.** Uma função atende mais de um uso, e cada uso tem os seus ajustes: `chat` tem análise de arquivo, entendimento da consulta e Perguntar; `vision` tem descrição de imagem e de vídeo. Cada uso define nível de raciocínio, temperatura, saída máxima e tempo máximo.
- **Raciocínio** é um nível abstrato (`off`, `low`, `medium`, `high`) que o preset traduz para o parâmetro de cada provedor. Padrões: desligado na análise e no entendimento da consulta; baixo ou médio em Perguntar. O servidor remove blocos de raciocínio que venham misturados à resposta.
- **Idioma.** Prompts de sistema em inglês. Resumo, título e tags são escritos no idioma dos metadados do espaço (definido na criação a partir do idioma do admin), qualquer que seja o idioma do arquivo, para as tags não se fragmentarem.
- **Limites do modelo são respeitados.** O orçamento de contexto, o número de imagens por chamada e o tamanho de entrada do embedding vêm do perfil. Se o modelo de visão aceita menos imagens que o padrão, a janela de vídeo usa menos quadros.
- **O conteúdo dos arquivos é entrada não confiável.** Nos prompts ele vai em blocos delimitados; durante a análise o modelo não tem ferramentas nem ações. Um arquivo malicioso consegue, no máximo, metadados errados para ele mesmo.
- **Embedding.** A consulta e o documento são formatados pelo perfil do modelo. Se a dimensão configurada for menor que a nativa, o servidor trunca e renormaliza o vetor.

### 9.9 Receitas

A documentação e o kit de infra trazem configurações prontas:

| Receita | Composição |
|---|---|
| **Referência (Qwen local)** | Qwen3.8-27B em `chat` e `vision`, Qwen3-Embedding-8B, Qwen3-Reranker-8B e Qwen3-ASR-1.7B, em vLLM ou llama.cpp. O §15.2 apresenta uma distribuição possível. |
| **Máquina única** | Ollama ou LM Studio com um modelo de visão pequeno e um de embedding, rerank via chat, e um servidor Whisper para transcrição. Serve num Mac. |
| **Só nuvem** | Uma chave do OpenRouter atende as cinco funções. Ou OpenAI, com rerank via chat. |
| **Híbrido** | Embedding e rerank locais, e `chat`, `vision` e `asr` em nuvem. O índice e as buscas ficam na rede; a análise dos arquivos e o Perguntar vão ao provedor. |
| **Sem IA** | Gerenciador de arquivos puro. Ao configurar a IA depois, o servidor processa o que já está guardado. |

## 10. Pipeline de ingestão

Roda no worker para cada nova versão de arquivo. Cada estágio é idempotente, grava sua saída em `artifacts` e pode ser reexecutado sozinho.

```
upload concluído
   │
   ▼
probe ──► cartão rápido (nome + caminho) ──► já encontrável pelo nome
   │
   ├─ extract_text ──► trechos de conteúdo ────┐
   │        └─ páginas sem texto ──► describe  │
   ├─ transcribe ────► trechos de transcrição ─┼──► índice (§12.4)
   │        └─ ao sair da fila, libera o describe do vídeo
   └─ describe ──────► trechos visuais ────────┘

analyze  roda com o que já existe e roda de novo quando chega insumo novo
   └──► cartão completo; categoria e tags no payload dos trechos
```

| Estágio | O que faz |
|---|---|
| `probe` | Detecta o tipo real (bytes mágicos + extensão), lê metadados técnicos (ffprobe; Tika para autor, datas, páginas, EXIF e GPS), classifica em `document`, `image`, `audio`, `video`, `archive`, `code`, `data` ou `other`, e gera miniaturas (imagem, quadro de vídeo, primeira página de PDF). Não usa IA. |
| `extract_text` | Texto e código: leitura direta. PDF: `pdftotext` por página. Demais formatos (docx, xlsx, pptx, odt, rtf, epub, e-mail): Tika. Página de PDF sem texto é renderizada como imagem e enviada ao `describe`. Não usa IA. |
| `transcribe` | ffmpeg converte para mono 16 kHz e corta em janelas de até 30 s nos silêncios. Cada janela vai à função `asr`. O resultado é a transcrição com início e fim de cada janela. |
| `describe` | Imagem: redimensiona e pede à função `vision` legenda, descrição, texto visível e objetos. Vídeo: janelas de 60 s com até 8 quadros cada (mudança de cena primeiro, depois amostragem uniforme), enviadas com a transcrição daquele trecho se ela já existir; retorna descrição, texto na tela e ações, com intervalo de tempo. Para vídeos longos a janela cresce para manter um teto de chamadas. |
| `analyze` | A função `chat` recebe nome, caminho, metadados, o conteúdo disponível dentro do orçamento de contexto (documentos longos são resumidos por partes), as descrições visuais e **as notas do usuário**, e devolve o JSON de análise. |
| `chunk` | Monta os trechos pesquisáveis (§12.2) de cada insumo assim que ele fica pronto e os grava no Postgres. Gerar os vetores e gravar no Qdrant é trabalho do sincronizador do índice (§12.4), o único componente que escreve no Qdrant. |

**Saída do `analyze`:** `title`, `summary`, `category` (uma das chaves da taxonomia), `doc_type`, `tags` (até 10), `language`, `entities` (pessoas, organizações, lugares, produtos), `key_dates`, `amounts`, `sensitivity` (nenhuma, pessoal, financeira, saúde, credenciais), `suggested_name` (quando o nome atual não diz nada, como `IMG_2034`) e `confidence`.

**Taxonomia** (**decisão de design**, editável pelo admin): chaves estáveis em inglês com rótulo traduzido nos apps: `finance`, `legal`, `identity`, `work`, `education`, `health`, `home`, `travel`, `personal`, `media`, `tech`, `reference`, `other`. O modelo escolhe uma chave de uma lista fechada. Para as tags, ele recebe as tags mais usadas do espaço e é instruído a reaproveitá-las.

**Regra de fluxo:** cada estágio trabalha com o que já existe e nunca fica esperando outro indefinidamente. Quando chega um insumo novo (texto, transcrição, descrição, nota), os estágios que dependem dele são reagendados, com 60 s de espera para agrupar.

- "Esperado" tem definição precisa: um insumo é esperado enquanto o estágio que o produz está `pending` ou `running`. Estágio em espera (`waiting_model`, `no_model`, `waiting_budget`), `failed` ou `skipped` não segura ninguém.
- O conteúdo extraído é indexado sem esperar pelo `chat`.
- O `describe` de um vídeo entra na fila quando o `transcribe` daquele arquivo sai de `pending`/`running`, seja por terminar, falhar ou entrar em espera. Sem transcrição pronta, ele roda sem ela.
- O `analyze` roda quando nenhum insumo é mais esperado, com o que houver (num formato desconhecido, só nome, metadados e notas), e roda de novo quando chega insumo novo.
- Uma transcrição que chega tarde refaz só o `analyze`. O `describe` não é refeito por causa dela.

**Estados de cada estágio:** `pending`, `running`, `done`, `failed` (definitivo, depois das tentativas), `waiting_model` (função configurada mas fora do ar), `no_model` (função não configurada), `waiting_budget`, `skipped` (não se aplica). O arquivo fica `ready` quando tudo que se aplica está `done`, e `partial` enquanto houver estágio em outro estado final ou de espera, com o motivo visível ("aguardando modelo de visão").

**Outras regras:**

- **As notas do usuário mandam.** Entram no prompt como contexto do dono do arquivo e prevalecem sobre o palpite do modelo.
- **Correções do usuário ficam.** Categoria, título e tags corrigidos à mão, e tags da IA rejeitadas, não são sobrescritos por reanálises.
- **Prioridade:** upload recente e ações do usuário passam à frente de importação e reprocessamento em massa.
- **Todo arquivo é pesquisável**, mesmo de formato desconhecido e mesmo sem IA: o cartão com nome, caminho e notas sempre existe, ao menos na busca por termos.
- **Limites padrão, configuráveis:** upload de até 50 GiB; até 50 páginas por PDF na visão; até 4 h de mídia analisada por arquivo; imagens reduzidas a 1568 px no lado maior e quadros de vídeo a 768 px.

## 11. Anotações

- **Nota de texto:** `POST /v1/files/{id}/notes` com o texto. Indexada na hora.
- **Nota de voz:** o app grava, envia o áudio (qualquer formato que o ffmpeg decodifique; duração máxima padrão de 10 min) e a nota aparece de imediato como "transcrevendo". O worker transcreve pela função `asr`, salva a transcrição e avisa por SSE. O áudio original é mantido e pode ser ouvido. O usuário pode corrigir a transcrição; a correção é o texto que vale para a busca.
- Sem função `asr`, a nota de voz fica guardada e audível, marcada "sem transcrição", e é transcrita quando a função for configurada.
- Cada nota vira um ou mais trechos do tipo `note` no Qdrant, ligados ao arquivo.
- Um arquivo pode ter várias notas, de vários autores, em ordem cronológica.

## 12. Qdrant

### 12.1 Coleções

Duas coleções, acessadas sempre por alias. O prefixo é configurável (`sfm` por padrão), para conviver com outras coleções num Qdrant já existente.

**`sfm_files`** — um ponto por arquivo, id igual ao id do nó. Vetores: `card` (denso) e `lex` (esparso). O payload contém **todos os metadados do arquivo**: espaço, nome, extensão, caminho, pasta, ancestrais, MIME, tipo de mídia, tamanho, SHA-256, versão, datas (criação, modificação, data no cliente, data de captura), dono, lixeira, favoritos, tags do usuário e da IA, categoria, tipo de documento, título, resumo, idioma, entidades, datas e valores extraídos, sensibilidade, duração, dimensões, páginas, localização, quantidade de notas, e estado e versões do pipeline e dos modelos usados.

**`sfm_chunks`** — vários pontos por arquivo, id igual ao id do chunk. Vetores: `dense` e `lex`. Payload: espaço, nó, versão ou nota, tipo, ordem, texto, localizador, e a cópia dos campos usados em filtro (ancestrais, tipo de mídia, categoria, tipo de documento, tags, idioma, MIME, extensão, lixeira, datas, nome).

Índices de payload nos campos filtráveis, com `space_id` marcado como `is_tenant`. Distância cosseno. Vetores originais em disco e forma quantizada em memória, com rescoring; o tipo de quantização é parâmetro (padrão escalar int8). Cada ponto leva no payload a sequência da última mudança aplicada, usada pelo verificador.

A dimensão dos vetores é a do modelo de embedding configurado (ou menor, se ele for Matryoshka e o admin reduzir). Ordem de grandeza para 1 milhão de trechos: 4096 dimensões ocupam cerca de 16 GB em disco e 4 GB de memória; 2048, metade; 1024, um quarto. Alvo de projeto da v1: um servidor com até cerca de 200 mil arquivos e 3 milhões de trechos.

### 12.2 Tipos de chunk

| Tipo | Origem | Localizador |
|---|---|---|
| `card` | nome, caminho, título, resumo, categoria, tags, entidades | — |
| `content` | texto extraído, dividido por títulos, parágrafos e páginas (alvo de ~400 tokens, com sobreposição, nunca acima do limite do modelo de embedding) | página |
| `transcript` | transcrição, em trechos de até ~60 s | início e fim |
| `visual` | descrição de imagem, de página escaneada ou de janela de vídeo, com o texto visível | página ou início e fim |
| `note` | nota de texto ou transcrição de nota de voz | nota |

O que entra no vetor de cada tipo é escolhido para que renomear ou mover não obrigue a refazer o arquivo inteiro:

- Os trechos `content`, `transcript`, `visual` e `note` são vetorizados com o título da seção e o próprio texto. Nada de nome nem de caminho. Seus vetores não mudam enquanto a versão não mudar.
- O `card` concentra o que muda com a vida do arquivo. Renomear, mover, etiquetar ou reanalisar refaz só o cartão (uma chamada de embedding e o vetor esparso), no ponto de `sfm_files` e no chunk `card`.
- O reranker recebe, junto de cada candidato, o título ou nome atual do arquivo. Isso é montado na hora da busca e não custa embedding.

### 12.3 Vetor esparso

O servidor gera o vetor esparso (**decisão de design**), em vez de usar a inferência BM25 do Qdrant. Motivo: nome de arquivo precisa de tokenização própria (`IMG_2034-final.v2.pdf` tem que casar com `2034` e com `final`), com remoção de acentos e stopwords de português e inglês, e isso precisa ser idêntico em qualquer versão do Qdrant. Cada token vira um índice por hash e um peso de frequência saturada; o Qdrant aplica o IDF (`modifier: idf`).

O vetor esparso não depende de nenhum modelo. É por isso que todo arquivo é encontrável por termos mesmo com a função `embed` ausente.

### 12.4 Sincronização e reindexação

- **Um só escritor.** O sincronizador do índice é o único componente que escreve no Qdrant. O pipeline e a API só gravam no Postgres e acrescentam ao log `changes`; isso vale também para trechos novos. O sincronizador consome o log em ordem e, para cada alvo de índice que não esteja em retirada, materializa o estado do Postgres: gera os vetores com o modelo daquele alvo e grava pontos e payload.
- **O que cada mudança causa.** Renomear, mover, etiquetar, favoritar, mandar para a lixeira e restaurar atualizam o payload de imediato e reagendam o cartão. Mover ou renomear uma pasta atualiza na hora os ancestrais dos descendentes (os filtros continuam certos) e refaz os cartões deles em lote, com prioridade baixa. Purgar apaga pontos.
- **Alvos de índice.** Cada alvo é um par de coleções físicas com: impressão digital, o modelo de embedding com o perfil congelado no momento da criação, estado e cursor próprios. Os aliases `sfm_files` e `sfm_chunks` apontam para o alvo ativo. Sem modelo de embedding configurado, o alvo ativo é um alvo só de termos; configurar o embedding pela primeira vez é uma reindexação comum.
- **Impressão digital.** Família do modelo no catálogo (ou o nome no provedor, se o modelo não está no catálogo), dimensão, formato de consulta e de documento, versão do schema e do tokenizador. Assim, mudar o mesmo modelo de um runtime para outro não obriga a refazer o índice.
- **Vetores-canário.** Como um nome igual pode esconder um modelo diferente, cada alvo guarda os vetores de algumas frases fixas. Sempre que o modelo ou a conexão da função `embed` muda, ou a conexão volta depois de cair, o servidor gera de novo esses vetores e compara. Parecidos o bastante: o índice continua valendo. Diferentes: a escrita de vetores densos para e o admin é chamado a reindexar.
- **Vetor denso pendente.** O estado do vetor denso é por alvo e por chunk (`index_points`). Se o modelo do alvo está indisponível, o ponto é gravado só com payload e vetor esparso e fica `pending`; um job completa os pendentes quando o modelo volta. A fração de pontos com vetor denso é a **cobertura** do alvo.
- **Reindexar** cria um alvo novo em construção e o preenche a partir de `chunks` e `artifacts` do Postgres, sem reextrair nem reanalisar; enquanto isso o sincronizador já escreve nele também. Se só mudou o schema ou o tokenizador, os vetores densos são copiados do alvo ativo em vez de gerados de novo. Os aliases são trocados de forma atômica quando três coisas valem: o preenchimento terminou, o cursor do alvo novo alcançou o do ativo, e não resta vetor denso pendente nele. O alvo antigo é então retirado.
- **Trocar o modelo de embedding** dispara a reindexação na mesma ação, depois da confirmação com a estimativa de custo. Até a troca dos aliases a busca usa o alvo ativo, com o modelo dele se ainda responde e só por termos se não. Nesse intervalo, o que entra de novo é gravado no alvo ativo sem vetor denso, para não pagar duas vezes pelo mesmo trecho.
- **Verificador periódico.** Compara Postgres e Qdrant, por alvo, por contagem, por vetores densos pendentes e pela sequência gravada no payload, e reagenda o que estiver faltando ou velho.

## 13. Busca e Perguntar

### 13.1 Regra

Toda busca vetorial passa por `search.Service`, que gera o vetor da consulta com a função
`embed` e reordena com a função `rerank`. A ordem final é a do reranker. O servidor e os
clientes não expõem parâmetros para pular essas funções. Na receita de referência, elas
usam Qwen3-Embedding-8B e Qwen3-Reranker-8B, respectivamente.

Quando uma das funções está fora do ar, o servidor não finge: ou degrada de forma declarada, ou recusa (§13.3).

Ficam fora desse caminho, por não serem busca no Qdrant: navegar por pastas, as listagens de `GET /v1/files` e a sugestão instantânea por nome (`/v1/suggest`, Postgres com trigramas).

### 13.2 Pipeline de `POST /v1/search`

1. **Entender a consulta (melhoria progressiva).** Em paralelo ao passo 2, a função `chat` (sem raciocínio, prazo de 1,5 s) tenta extrair filtros da frase: período, tipo de mídia, categoria, tags conhecidas. Se responder a tempo, os filtros são aplicados e devolvidos ao cliente, que os mostra como chips removíveis. Se não, a busca segue sem eles. Tem chave própria: vem ligado quando `chat` é local e desligado quando é externo (§9.7).
2. **Embedding** da consulta no formato do perfil do modelo, com cache curto por texto normalizado.
3. **Recuperação híbrida** em `sfm_chunks`: prefetch denso (100) e prefetch esparso (100), ambos já filtrados por espaços acessíveis, fora da lixeira e filtros do usuário; fusão RRF; ficam os 64 melhores (configurável; com `rerank-llm` o padrão cai para 30).
4. **Rerank** dos candidatos, cada um acompanhado do título ou nome do arquivo.
5. **Agrupar por arquivo:** a nota do arquivo é a do seu melhor trecho; ficam até 3 trechos por arquivo como justificativa. Trechos abaixo do corte de relevância são descartados. O corte não é um número universal, porque cada reranker pontua numa escala própria: ele faz parte do perfil do reranker e é calibrado no teste de capacidade, que pontua pares claramente relevantes e claramente irrelevantes e guarda o ponto que os separa. Na ordem da fusão (modo degradado) não há corte.
6. **Hidratar pelo Postgres**, que confirma acesso e existência, e montar a resposta.

Resposta: arquivos com nota, trechos que casaram (tipo, texto, localizador), filtros aplicados (incluindo os inferidos), tempos por etapa e `degraded`.

### 13.3 Modo degradado

| Situação | Comportamento | Aviso |
|---|---|---|
| `rerank` indisponível ou não configurado | devolve a ordem da fusão | `rerank_unavailable` |
| `embed` indisponível ou não configurado | só o vetor esparso, com rerank se houver | `embed_unavailable` |
| reindexação em curso sem o modelo antigo | idem acima | `reindexing` |
| parte dos pontos ainda sem vetor denso (depois de uma queda ou de uma importação) | busca normal, mas a parte densa só enxerga o que já foi vetorizado | `dense_incomplete`, com a cobertura |

O app mostra o aviso de forma visível. O modo padrão degrada com aviso. Com
`SFM_SEARCH_STRICT=true`, qualquer uma dessas situações vira 503, aplicando a regra
do item 6 sem exceção.

### 13.4 Perguntar (`POST /v1/ask`, SSE)

Roda o pipeline de busca, pega os ~12 melhores trechos, e a função `chat` responde em streaming citando as fontes por número. Cada citação leva ao arquivo e ao ponto exato (página ou minuto). Uma pergunta por vez na v1, sem memória de conversa. O modelo não tem ferramentas.

### 13.5 Arquivos parecidos

`GET /v1/files/{id}/similar` usa como consulta o vetor `card` que já está guardado para aquele arquivo (gerado pela função `embed` na indexação), busca vizinhos em `sfm_files` e reordena com o reranker, usando o texto do cartão como consulta.

## 14. Apps

### 14.1 Estrutura

Workspace Dart em `apps/`. Pilha (**decisão de design**): Flutter no canal estável, versão fixada no repositório; Riverpod (estado), go_router (rotas), dio (HTTP), drift (cache local em SQLite), armazenamento seguro para tokens.

| Pacote em `apps/shared/` | Conteúdo |
|---|---|
| `sfm_api` | Cliente tipado da API (a partir do OpenAPI), cliente tus, cliente SSE. |
| `sfm_core` | Modelos de domínio, repositórios, sessão, cache local, gerenciador de transferências, e a interface `PlatformServices` (receber compartilhamento, transferência em segundo plano, abrir com, notificações). |
| `sfm_ui` | Sistema de design: tokens, temas claro e escuro, componentes, estruturas adaptativas. |
| `sfm_app` | Telas, rotas, traduções e a função `runSfm(PlatformServices)`. |

Cada projeto de plataforma (`apps/android`, `apps/ios`, `apps/macos`, `apps/windows`, `apps/linux`) tem um `main.dart` que monta os serviços daquela plataforma e chama `runSfm`, o diretório nativo, permissões, e o que é só dela: intent de compartilhamento no Android, extensão de compartilhamento no iOS, arrastar e soltar, menu e atalhos no desktop, e o empacotamento (AAB/APK, IPA, DMG, MSIX, AppImage/deb).

### 14.2 Experiência

- **Busca em primeiro lugar.** A tela inicial é um campo "Busque ou pergunte", com recentes e atalhos por tipo.
- **Adaptativo.** No celular, barra inferior e telas empilhadas. No desktop, barra lateral, lista e painel de detalhe lado a lado, atalhos de teclado e paleta de comandos.
- **A IA aparece sem atrapalhar.** Cada arquivo mostra categoria e estado (analisando, pronto, aguardando modelo, parcial). Tags da IA têm marca própria e saem com um toque; a sugestão de nome é aceita ou recusada.
- **De onde vem a IA, sempre à vista.** Um indicador diz se a IA é local ou externa e de qual provedor.
- **Configurar a IA é um assistente**, não um formulário: escolher uma receita, colar a chave ou apontar para o runtime, ver os modelos descobertos, atribuir as funções e assistir aos testes passarem.
- **Nota de voz a um toque** no detalhe do arquivo, com forma de onda e transcrição editável.
- **Resultado leva ao ponto exato:** abrir um resultado posiciona o PDF na página ou o player no minuto.
- **Enviar uma pasta inteira** pelo desktop preserva a estrutura e as datas.
- **Visual:** Material 3 com tokens próprios, tema claro e escuro, cantos amplos,
  tipografia grande e movimento discreto. A etapa dos apps usa mockups para propor
  e validar cores e logotipo.
- **Idiomas:** inglês e português do Brasil.
- **Offline na v1:** listas e metadados já vistos ficam em cache; arquivos baixados ficam em cache com limite. Não há modo offline completo.

Prévias na v1: imagem, PDF, áudio, vídeo, texto, Markdown e código. Para os demais formatos: metadados, texto extraído e "abrir com".

### 14.3 Telas principais

Início no celular:

```
┌──────────────────────────────────┐
│ SFM              IA: local  (R)  │
│ ┌──────────────────────────────┐ │
│ │ 🔍  Busque ou pergunte…      │ │
│ └──────────────────────────────┘ │
│ [Documentos] [Fotos] [Áudio] [Vídeo]
│ Recentes                          │
│ ▢ contrato-aluguel.pdf            │
│    Jurídico · 2 notas             │
│ ▢ reuniao-12-11.m4a               │
│    Trabalho · ⏳ analisando       │
│                                   │
│ Início  Arquivos  (+)  Transferências  Ajustes
└──────────────────────────────────┘
```

Detalhe do arquivo no desktop:

```
┌ Barra ────┬ Documentos / 2023 ────┬ contrato-aluguel.pdf ──────────────────┐
│ Início    │ ▢ contrato-aluguel.pdf│ ┌────────────────────────────────────┐ │
│ Arquivos  │ ▢ iptu-2023.pdf       │ │           prévia do PDF            │ │
│ Favoritos │ ▢ vistoria.mp4        │ └────────────────────────────────────┘ │
│ Lixeira   │                       │  Insights │ Notas │ Versões             │
│ Admin     │                       │ Resumo: Contrato de locação do apto…   │
│           │                       │ Categoria: Jurídico · contrato         │
│ IA: local │                       │ Tags: aluguel  2023  ✦reajuste  [+]    │
│           │                       │       (✦ = aplicada pela IA)           │
│           │                       │ ─ Notas ─────────────────────────────  │
│           │                       │ (●) Gravar   [ Digite uma nota…      ] │
│           │                       │ 🎙 0:42  "esse é o contrato do ap…"    │
└───────────┴───────────────────────┴────────────────────────────────────────┘
```

Resultados de busca:

```
🔍 onde falo do reajuste do aluguel em 2023            [2023 ✕]  ← filtro inferido
▢ vistoria.mp4 · Casa
    ▶ 12:41  "…o reajuste anual será pelo IGP-M…"
▢ contrato-aluguel.pdf · Jurídico
    pág. 3   "Cláusula 5ª — Do reajuste…"
▢ reuniao-12-11.m4a · Trabalho
    🎙 sua nota  "lembrar de renegociar o reajuste em março"
```

Assistente de IA na administração:

```
Configurar IA                                   passo 3 de 4
Conexões
  ● vLLM em ai-host-b            local     2 modelos
  ● llama.cpp em ai-host-a       local     3 modelos
  ○ OpenRouter                   externa   (sem chave)   [Adicionar chave]

Funções
  chat      Qwen3.8-27B · llama.cpp em ai-host-a          ✓ testado  1,8 s
  vision    Qwen3.8-27B · llama.cpp em ai-host-a          ✓ testado  2,4 s
  embed     Qwen3-Embedding-8B · vLLM em ai-host-b        ✓ 4096 dimensões
  rerank    Qwen3-Reranker-8B · llama.cpp em ai-host-a    ✓ testado
  asr       — não configurada —                      [Escolher modelo]
```

Demais telas: conectar ao servidor e entrar, navegador de pastas (grade e lista, seleção múltipla, menu de contexto, arrastar e soltar), Perguntar (resposta com citações), Transferências (fila de upload e download), Ajustes, e Administração (IA, uso e orçamento, usuários, fila, reindexar).

### 14.4 Distribuição

Na v1, as releases do repositório incluem binários para Android (APK), Linux, Windows e
macOS. Lojas, assinatura para Windows e notarização para macOS dependem das respectivas
contas de desenvolvedor. Instalar o app de iOS num aparelho exige uma conta do Apple
Developer Program.

## 15. Infra

### 15.1 Pilha do SFM (`infra/compose`)

Serviços: `server`, `worker`, `postgres`, `qdrant`, `tika`. Volumes para blobs, Postgres e Qdrant. Um arquivo de desenvolvimento acrescenta o `fakeai` e expõe portas. O Qdrant embutido pode ser trocado por um externo por variável de ambiente (URL, chave e prefixo). Há um perfil de produção com proxy e TLS. Imagens para `linux/amd64` e `linux/arm64`.

Configuração por variáveis `SFM_*`: endereço HTTP, URL do Postgres, diretório de dados, Qdrant (URL, chave, prefixo), URL do Tika, chave mestra (`SFM_SECRET_KEY`, que cifra as credenciais das conexões de IA e assina as URLs de conteúdo), admin inicial, `SFM_AI_EXTERNAL`, `SFM_SEARCH_STRICT`. A IA é configurada pela administração; para instalações automatizadas, um arquivo de bootstrap opcional declara conexões, modelos e funções na primeira subida. Segredos ficam em `.env` local, fora do git.

### 15.2 Kit de IA local (`infra/models`)

Receitas para subir cada função num runtime local, sem amarrar a um fabricante de GPU:

- **vLLM:** um Compose por função, com variantes de imagem para NVIDIA, AMD (ROCm) e Intel (Arc).
- **llama.cpp:** um Compose por função, com variantes CUDA, ROCm, Vulkan e Metal, e um auxiliar para baixar os GGUF.
- **Ollama e LM Studio:** passo a passo e lista de modelos recomendados; o SFM só se conecta a eles.
- **Transcrição local:** um servidor Whisper compatível com OpenAI, para quem usa um runtime sem rota de transcrição.

Um arquivo de ambiente por host diz o que roda onde, com GPU, quantização e memória; esses arquivos ficam fora do git, com um exemplo versionado. O script `sfm-models` faz `up`, `down`, `status` e `logs` de uma função num host por Docker sobre SSH, com chave. Portas padrão: `chat` 8000, `embed` 8001, `rerank` 8002, `asr` 8003.

**Topologia de referência para dimensionamento**

Os nomes e endereços são exemplos (§4). Valide o consumo de memória e o suporte de cada
runtime antes de reservar as GPUs.

| Onde | Função | Como |
|---|---|---|
| `ai-host-a`, GPUs com memória para chat e visão | `chat` e `vision`: Qwen3.8-27B | Use vLLM com o checkpoint FP8 (≈ 28 GB de pesos) e folga para o cache. Quando necessário, distribua o modelo entre GPUs. Outra opção é llama.cpp com GGUF de 6 ou 8 bits e o projetor de visão. |
| `ai-host-a`, capacidade separada para outros modelos | `rerank`: Qwen3-Reranker-8B e `asr` | Estime o reranker em ≈ 16 GB de pesos em 16 bits no vLLM ou ≈ 9 GB com GGUF de 8 bits no llama.cpp. Reserve memória também para o modelo de transcrição. |
| `ai-host-b`, GPU compatível com o runtime de embeddings | `embed`: Qwen3-Embedding-8B | Estime ≈ 16 GB de pesos em 16 bits, além da memória do runtime. O host pode atender `asr` se houver capacidade disponível. |
| Estação de desenvolvimento | Desenvolvimento | Teste a receita “máquina única” com Ollama ou LM Studio. |

Dimensione para manter os modelos carregados em paralelo se a instalação precisar das
cinco funções ao mesmo tempo. Verifique os modelos, o backend de cada GPU e a quantização
em cada host.

### 15.3 Onde o SFM roda e como os apps chegam

A pilha roda em um host com Docker. Ela pode usar o Qdrant embutido ou uma
instância externa. Os apps se conectam pela rede local ou por VPN. Quando a operação
exige acesso pela internet, publique o proxy com TLS e um certificado publicamente
confiável. Os apps usam o armazenamento de confiança do sistema operacional. Para uma
CA privada, instale a raiz em cada sistema cliente.

### 15.4 CI

GitHub Actions com filtro de caminho: `server` (lint, testes, imagem), `apps` (análise, testes, build por plataforma em runners Linux, macOS e Windows), `infra` (validação dos Compose, shellcheck) e verificação de licenças das dependências.

## 16. Segurança e privacidade

- **Transporte:** HTTPS recomendado e padrão no perfil de produção. Em rede local o app aceita HTTP, com aviso visível.
- **Autenticação:** argon2id; token de acesso de 15 min; token de renovação rotativo por dispositivo, com detecção de reuso e tolerância de 60 s; URLs assinadas para conteúdo e URL-credencial para upload (§8.3); tokens no armazenamento seguro do sistema.
- **Autorização:** verificada no Postgres em toda operação. Toda consulta ao Qdrant é filtrada pelos espaços do usuário e os resultados são reconfirmados no Postgres.
- **Segredos:** credenciais das conexões de IA cifradas em repouso (AES-GCM) e nunca devolvidas pela API. Só admins configuram conexões.
- **Chamadas de saída:** só para as conexões de IA configuradas, o Qdrant e o Tika. Nenhuma chamada de IA segue redirecionamento para outro host, e com `SFM_AI_EXTERNAL=deny` o destino é conferido na hora de conectar (§9.7).
- **Provedores externos:** §9.7.
- **Entrada não confiável:** ffmpeg, poppler e Tika rodam com limite de tempo e de recursos; o Tika fica em contêiner isolado. Sobre injeção de prompt, ver §9.8.
- **Limite de taxa** nas rotas de autenticação.
- **Sem telemetria.**
- **Exclusão:** lixeira → purga → remoção do blob sem referência → remoção dos pontos no Qdrant.

## 17. Observabilidade

Logs estruturados em JSON com id de requisição; métricas Prometheus (HTTP, fila, duração por estágio, latência, erros e uso de tokens por função e conexão); `/healthz` e `/readyz`; telas de saúde da IA, de uso e da fila na administração.

## 18. Testes

- **Servidor:** testes unitários; integração com Postgres e Qdrant reais em contêineres descartáveis; teste de ponta a ponta: upload → pipeline → busca.
- **Camada de IA:** cada adaptador é testado contra o `fakeai` e contra respostas gravadas de cada preset de nível 1, incluindo os casos feios (JSON inválido, `429`, resposta cortada, raciocínio misturado à resposta). Há uma suíte "ao vivo", opcional, que roda os testes de capacidade contra endpoints reais quando as variáveis estão presentes; ela nunca roda no CI público.
- **Qualidade da IA:** um conjunto pequeno e versionado de arquivos de exemplo com respostas esperadas, para medir classificação e busca ao trocar prompt, modelo ou provedor.
- **Apps:** testes unitários, testes de widget e de imagem para o sistema de design, testes de integração no emulador Android e no desktop.
- **Infra:** validação dos Compose, shellcheck e um script de fumaça que sobe a pilha com o `fakeai` e roda o teste de ponta a ponta.

## 19. Roteiro: divisão em planos

O projeto é grande demais para um plano só. Cada plano abaixo entrega software que funciona e é testável sozinho. Todos estão detalhados em `docs/superpowers/plans/`, e o arquivo `2026-11-22-sfm-plan-contract.md` fixa quem é dono de quê e as interfaces entre eles. Como os planos foram escritos antes de o código existir, cada um começa conferindo as próprias suposições (seção "A verificar no início").

| Plano | Entrega | Depende de |
|---|---|---|
| **P01 Fundação** | Monorepo, licença, convenções, CI, contrato OpenAPI inicial, esqueleto do servidor (config, log, saúde, migrações, métricas), Compose de desenvolvimento. | — |
| **P02 Contas e arquivos** (em duas partes) | Parte A: auth e credenciais de conteúdo e de upload, espaços, nós, blobs, upload tus, download, versões, lixeira, tags, favoritos, listagens, log de mudanças, SSE. Parte B: a fila e o worker, com `probe` (tipo, metadados, miniaturas), purga, poda de versões e `sfm admin import`. | P01 |
| **P03 Kit de IA local** | `infra/models`: receitas por runtime, `sfm-models` e validação em hardware compatível. | P01 (em paralelo com P02); acesso SSH por chave |
| **P04 Camada de IA aberta** | Conexões, modelos e funções; os cinco adaptadores; catálogo de presets e de perfis; descoberta; testes de capacidade; saúde, limites, uso e orçamento; `fakeai`; API de administração. | P02; validação ao vivo depende de P03 ou de uma chave de provedor |
| **P05 Ingestão** | Extratores, transcrição, visão, análise, regras de fluxo e estados, notas de texto e de voz. | P04 |
| **P06 Índice e busca** | Schema do Qdrant, vetor esparso, chunking, embedding, alvos de índice, sincronização, reindexação, `/v1/search`, modo degradado, entendimento da consulta, parecidos. | P05 |
| **P07 Perguntar** | `/v1/ask` com streaming e citações. | P06 |
| **P08 Apps: fundação** | Workspace Flutter, sistema de design, cliente da API, entrar, navegador, transferências (incluindo pasta inteira), prévias. Primeiro alvo: Android. | P02 (em paralelo com P04 a P07) |
| **P09 Apps: IA** | Assistente de configuração da IA, indicador de origem, insights, notas com gravação, busca, Perguntar, estado do pipeline, uso e orçamento. | P06, P07, P08 |
| **P10 Apps: plataformas** | iOS, macOS, Windows e Linux: integrações próprias, empacotamento e CI de release. | P08 |
| **P11 Produção** | Compose de produção com TLS, backup e restauração, guia de atualização e reindexação, documentação para quem hospeda, incluindo as receitas de IA. | P06 |

## 20. Decisões de design

1. **Flutter** para os cinco apps, com pacotes compartilhados e um projeto fino por plataforma.
2. **Go** no servidor, em monólito modular com API e worker no mesmo binário.
3. **Postgres como fonte da verdade** e Qdrant como índice de busca com cópia completa dos metadados. O Qdrant não é o único banco.
4. **Camada de IA por funções, com cinco adaptadores e presets em dados**, em vez de um gateway embutido ou de um adaptador por provedor.
5. **Função `asr`** acrescentada, porque o Qwen3.8-27B não ouve áudio. Na receita de referência é o Qwen3-ASR-1.7B.
6. **Rerank via modelo de chat** como saída para quem não tem um reranker dedicado.
7. **Qwen como configuração de referência** conforme os itens 2, 6 e 10.
8. **Provedor externo exige confirmação do admin e aparece para todos os usuários.** Local ou externo é decidido pelo endereço real da conexão, não por rótulo; `SFM_AI_EXTERNAL=deny` proíbe na hora de conectar; o entendimento da consulta vem desligado quando `chat` é externo.
9. **Orçamento diário por conexão e por função**, obrigatório ao confirmar uma conexão externa, e estimativa antes de qualquer trabalho em massa.
10. **Vídeo analisado por quadros amostrados + transcrição**, não por vídeo nativo.
11. **Busca híbrida** (vetor denso + vetor esparso gerado pelo servidor) antes do rerank.
12. **Modo degradado com aviso** quando embedding ou rerank estão fora, em vez de erro. O modo estrito existe.
13. **Tags da IA aplicadas automaticamente**, marcadas e reversíveis; nome e pasta só como sugestão.
14. **“Perguntar aos arquivos”** inclui respostas com citações na v1.
15. **Importação em massa** pelo servidor e envio de pasta inteira pelo desktop entram na v1.
16. **Espaços compartilhados** ficam prontos no modelo de dados, mas sem interface na v1.
17. **Taxonomia** de 13 categorias fixas e editáveis.
18. **Idioma:** código, API e README em inglês; apps em inglês e pt-BR; estes documentos de design em português.
19. **Identificadores provisórios:** módulo Go `github.com/syvoray/sfm/server`, id dos apps `com.syvoray.sfm`, binário `sfm`.
20. **Sem cliente web, sem sincronização de pastas, sem E2EE, sem orquestração ativa de modelos** na v1.
21. **OpenAPI 3.0.3** e **DCO** em vez de CLA.
22. **Um só componente escreve no Qdrant**, e cada alvo de índice tem o seu modelo de embedding. Se dois modelos "são o mesmo" é decidido comparando vetores-canário, não pelo nome.
23. **Corte de relevância calibrado por reranker**, em vez de um número fixo.
24. **Token de renovação derivado** (sessão + geração), para a tolerância a renovações simultâneas funcionar sem guardar tokens.

## 21. Decisões de implantação

Estas decisões variam por instalação e não bloqueiam o desenvolvimento da fundação nem dos
fluxos de contas e arquivos.

1. **Acesso SSH.** Configure acesso por chave pública a cada host remoto antes de validar o kit.
2. **Gateways de IA.** Cadastre serviços compatíveis com a API da OpenAI como conexões.
3. **Qdrant.** Escolha entre a instância embutida e uma externa. Para a externa, configure
   endereço gRPC, chave e um prefixo exclusivo para a instalação.
4. **Acesso dos apps.** Defina o host do SFM e escolha rede local, VPN ou internet com TLS
   conforme o §15.3.
5. **Dimensionamento.** Estime a quantidade de arquivos e a duração do conteúdo de áudio e
   vídeo para planejar a importação e o tamanho do índice.
6. **Distribuição.** Configure contas de desenvolvedor e identidades de assinatura das
   plataformas que a distribuição exige.
7. **Publicação do projeto.** Defina os identificadores do repositório e o contato de segurança
   e código de conduta.
8. **Builds locais de iOS e macOS.** Instale Xcode em uma estação macOS ou use o CI.

## 22. Deixado para quem implementa

- Versões exatas das dependências, fixadas no início de cada plano com verificação de licença.
- Formato do cursor de paginação, nomes de colunas e índices do Postgres.
- Texto final dos prompts e parâmetros de amostragem, ajustados com o conjunto de avaliação.
- Formato do arquivo de preset e do arquivo de bootstrap de IA.
- Frases e limiar dos vetores-canário, e os pares usados para calibrar o corte do reranker.
- Parâmetros finos do Qdrant (HNSW, tipo de quantização), validados contra a versão fixada.
- Flags exatas de cada runtime por modelo, validadas no hardware real.
- Escolha entre cliente Dart gerado ou escrito à mão, e do player de mídia (com verificação de licença).
- Tokens visuais e identidade, propostos em P08.
