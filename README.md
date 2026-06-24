# agent-demo

A reference implementation of an AI agent backend on a GCP-shaped local stack. Built in Go, fully instrumented with OpenTelemetry, designed to mirror the architectural patterns used in production multi-tenant agent platforms.

Built to validate operational thinking on running AI agent infrastructure: vector search, graph memory, LLM orchestration, and AI-native observability.

## Architecture

```
       Client (HTTP)
            │
            ▼
   ┌─────────────────────┐
   │   Go HTTP Server    │
   │  ┌───────────────┐  │
   │  │   Handlers    │  │
   │  └───────┬───────┘  │
   │   ┌──────┼──────┐   │
   │   ▼      ▼      ▼   │
   │  llm   memory  graph│
   │  (OpenAI│ pgvec│ Falkor)
   │   └──────┼──────┘   │
   │     telemetry (OTel)│
   └──────────┬──────────┘
              │ OTLP gRPC
              ▼
       Arize Phoenix
       (traces + AI eval)
```

**External services (docker compose):**
- Postgres + pgvector (vector store; proxy for AlloyDB + ScaNN)
- FalkorDB (graph store; multi-tenant via graph-per-tenant)
- Arize Phoenix (OTLP receiver, AI observability)
- OpenAI API (embeddings + completions)

## Project structure

```
agent-demo/
├── docker-compose.yml
├── .env.example
├── go.mod
├── cmd/
│   └── main.go
└── internal/
    ├── config/      # env-based config (caarlos0/env)
    ├── telemetry/   # OpenTelemetry SDK setup
    ├── memory/      # pgvector client, tenant-scoped
    ├── graph/       # FalkorDB client, graph-per-tenant
    ├── llm/         # OpenAI wrapper, OTel-instrumented
    └── server/      # HTTP handlers + request logging
```

## Quick start

```bash
cp .env.example .env
# edit .env, set OPENAI_API_KEY (POSTGRES_* and OTEL_* have working defaults)

docker compose up -d   # compose reads POSTGRES_* from .env

# load .env into the shell, then run (config uses caarlos0/env — reads process env)
set -a; source .env; set +a
go run ./cmd
```

Exercise the agent flow:

```bash
# Store a memory
curl -X POST localhost:8080/memory/add \
  -H "Content-Type: application/json" \
  -d '{"tenant_id":"acme","content":"Acme prefers email-based communication"}'

# Ask the agent (retrieves + completes)
curl -X POST localhost:8080/agent/ask \
  -H "Content-Type: application/json" \
  -d '{"tenant_id":"acme","question":"How does Acme prefer to communicate?"}'
```

Open Phoenix at **http://localhost:6006** to inspect traces.

## The agent flow

```
POST /agent/ask
  └── span: agent.ask
      ├── span: llm.embed         (embed the question)
      ├── span: memory.search     (retrieve from pgvector, scoped by tenant)
      └── span: llm.complete      (call OpenAI with augmented prompt)
```

## Endpoints

| Method | Path             | Purpose                                     |
|--------|------------------|---------------------------------------------|
| GET    | `/healthz`       | Liveness probe                              |
| POST   | `/memory/add`    | Embed content, store in pgvector            |
| POST   | `/memory/search` | Embed query, return top-k similar memories  |
| POST   | `/graph/add`     | Execute parameterized Cypher against tenant graph |
| POST   | `/agent/ask`     | Full RAG flow: embed, retrieve, complete    |

## Stack

- Go 1.25+
- Postgres 16 with pgvector (HNSW index, cosine distance)
- FalkorDB latest (Redis-based, Cypher-compatible)
- Arize Phoenix (OTLP receiver, AI observability)
- OpenAI API (embeddings: text-embedding-3-small, completions: gpt-4o-mini)
- OpenTelemetry Go SDK
- caarlos0/env for config

## Design notes

See [docs/doc.md](docs/doc.md) for design rationale, layer-by-layer explanation, production mapping, and discussion of choices including why we don't use mem0.
