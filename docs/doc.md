# Design notes

Detailed rationale for each layer in agent-demo, the production mapping, and discussion of deliberate choices. Companion to [README.md](README.md).

---

## Configuration layer — `internal/config`

Centralized config loaded from environment variables, with `godotenv` reading a local `.env` file for development.

**Why this design:**

- One place where every config value is declared. No `os.Getenv` calls scattered across the codebase.
- Type-safe accessors (`PostgresDSN()`, `FalkorAddr()`) rather than string concatenation at the call site.
- `godotenv.Load()` is best-effort — it loads `.env` if present, falls through if not. The same binary runs in development with a `.env` file and in production reading real env vars from Cloud Run / Kubernetes / Secret Manager, with no code changes.
- Required values use `mustGet()` which panics at startup with a clear message. Failing fast at startup is preferable to failing in a request handler an hour later.

**Production posture:** In production these secrets would not come from `.env`. They'd flow from Secret Manager, mounted as env vars on the Cloud Run service via Workload Identity binding. The application code doesn't need to know the difference — that's the point of the abstraction.

---

## Telemetry layer — `internal/telemetry`

Initializes the OpenTelemetry SDK with an OTLP gRPC exporter pointing at Phoenix.

**Why this design:**

- OpenTelemetry is vendor-neutral. Phoenix today, Cloud Trace tomorrow, Datadog if requirements change — the application code doesn't move.
- Spans propagate via Go's `context.Context`, idiomatic Go, so every downstream call attaches to the current span without explicit plumbing.
- The shutdown function is returned from `Init()` so the caller controls lifecycle — important for graceful shutdown (flush pending spans before exit).

**Why Phoenix specifically:** Phoenix understands AI semantics. It treats LLM calls as first-class entities — tracks prompts, completions, token counts, retrieval relevance — in a way generic APM tools don't. For an agent platform, Phoenix gives you the AI-specific dashboards and eval framework you'd otherwise build by hand.

---

## Memory layer — `internal/memory`

A vector store wrapping Postgres + pgvector. Stores tenant-scoped content with embeddings and supports cosine-similarity search.

**Why pgvector locally, AlloyDB + ScaNN in production:**

- pgvector is the open-source standard for vector search in Postgres. Available everywhere, including locally.
- AlloyDB is GCP's Postgres-compatible managed database with a ScaNN extension for vector indexing. ScaNN generally outperforms pgvector's HNSW at scale with similar recall.
- The application code is **identical** — both speak Postgres on the wire, both expose vector operators (`<=>` for cosine distance). Migration from pgvector to AlloyDB+ScaNN is a config change and an index rebuild, not an application rewrite.

**Multi-tenancy enforcement:**

Every query is scoped by `tenant_id`. The schema enforces it via a NOT NULL column and an index. The application enforces it by making `tenant_id` a required parameter on every public method on the `Store`. Defense in depth: the database guarantees the column exists, the application guarantees the filter is always applied.

**Why HNSW index here:**

```sql
CREATE INDEX ... USING hnsw (embedding vector_cosine_ops)
```

HNSW (Hierarchical Navigable Small World) is pgvector's approximate-nearest-neighbor index. Build is expensive, queries are fast and parallelizable. The cosine distance operator (`<=>`) is the natural fit for embedding similarity — semantic distance, scale-invariant.

In production on AlloyDB:

```sql
CREATE INDEX ... USING scann (embedding cosine)
```

Same shape, different implementation, better performance at scale.

---

## Graph layer — `internal/graph`

A FalkorDB client demonstrating multi-tenant graph storage via graph-per-tenant.

**Why FalkorDB:**

- Redis-based graph database, Cypher-compatible (same query language as Neo4j).
- In-memory-first architecture means queries are fast for the data sizes typical of agent reasoning.
- Persistence via Redis RDB snapshots + AOF.

**Why graph-per-tenant:**

The application calls `db.SelectGraph("tenant_" + tenantID)`. Each tenant gets a logically separate graph within the same FalkorDB instance.

The right tradeoff for most multi-tenant B2B SaaS:

- **Graph-per-tenant (used here)**: cheap, logically isolated, easy to back up per tenant, easy to size.
- **Database-per-tenant**: stronger isolation, more operational overhead.
- **Cluster-per-tenant**: strongest isolation (required for some regulated tenants), highest cost.

For Seed-stage products, graph-per-tenant on a shared cluster with application-layer enforcement is the right starting point. Network-level isolation can be added later as tenants demand it.

**Operational concerns for FalkorDB in production:**

- Memory is the dominant constraint — graphs live in RAM. Capacity planning per tenant, alerts at 60/75/85% memory.
- Persistence: RDB snapshots + AOF, off-cluster backups to GCS.
- HA: Redis Sentinel or Cluster, replicas in a separate AZ.
- No managed offering on GCP — runs on GKE as a StatefulSet with a PersistentVolume, or on GCE VMs.

---

## LLM layer — `internal/llm`

A wrapper around the OpenAI Go SDK, exposing `Embed()` for embeddings and `Complete()` for chat completions.

**Why this abstraction:**

- The application code calls `llm.Embed()` and `llm.Complete()`. It doesn't call OpenAI directly.
- Swapping providers (OpenAI → Anthropic → local model via Ollama) is an internal change, not an application change.
- Production would extend with: provider fallback (Vercel AI SDK pattern), per-tenant rate limits, per-request cost caps, retries with exponential backoff, and circuit breakers.

**Why token counts as span attributes:**

```go
span.SetAttributes(
    attribute.Int("llm.tokens.prompt", resp.Usage.PromptTokens),
    attribute.Int("llm.tokens.completion", resp.Usage.CompletionTokens),
)
```

The difference between *infrastructure observability* and *AI observability*. Token counts feed into cost dashboards, allow per-tenant cost attribution, and let you alert on runaway usage. Phoenix renders these as first-class data; generic APM tools don't.

---

## HTTP layer — `main.go`

Standard library `net/http` with explicit context propagation, graceful shutdown on SIGTERM, structured JSON logging via `slog`.

**Why these choices:**

- Standard library `net/http` is sufficient for an agent backend at this scale. No router framework needed; routes are few and explicit.
- `slog.NewJSONHandler` produces structured logs suitable for Cloud Logging ingestion without further configuration.
- Graceful shutdown: `signal.NotifyContext` captures SIGTERM, the HTTP server gets a 10-second drain window via `httpSrv.Shutdown()`. Cloud Run, Kubernetes, and most production schedulers send SIGTERM before SIGKILL — handling it correctly means in-flight requests complete cleanly.
- Each handler creates a top-level span (`handler.addMemory`, `agent.ask`) so the entire request trace has a clean root.

---

## Why we don't use mem0

mem0 is an open-source memory layer for AI agents that does, conceptually, the same job as our `memory` package: extract facts from conversations, store them with embeddings, retrieve them at query time.

We deliberately implemented the primitives directly rather than dropping in mem0:

**1. mem0 is a Python library.** This demo is in Go. Integrating mem0 would mean running it as a separate Python service that the Go backend calls over HTTP. A reasonable production pattern, but for a demonstration of patterns it adds infrastructure complexity (another service, container, deployment surface) without adding clarity.

**2. The primitives are the interesting part.** mem0 is opinionated about how facts are extracted, stored, and retrieved. Implementing directly — embed, store with tenant scope, search by cosine similarity — makes the patterns explicit. You see exactly what the vector store does, exactly how multi-tenancy is enforced, exactly how trace spans wrap each operation. mem0 would hide those decisions behind an abstraction.

**3. When to reach for mem0 in production.** mem0 adds real value with its higher-level primitives: automatic fact extraction from conversation history, memory categorization (factual, episodic, procedural), conflict resolution when newer memories contradict older ones, and built-in support for both vector and graph backends. If those features are needed, mem0 saves significant implementation time. If the team only needs "embed and retrieve scoped by tenant," using mem0 is overkill.

**The senior posture:** understand what mem0 does, understand when to use it versus implement primitives directly, and make the call based on the team's actual needs. For this demo, implementing directly demonstrates the patterns more clearly. For a production system with rich conversational memory needs, mem0 plus AlloyDB and FalkorDB as backends would be the right call.

---

## Local → production mapping

| Local (this demo)           | Production (GCP target)                                  |
|-----------------------------|----------------------------------------------------------|
| Postgres + pgvector         | AlloyDB + ScaNN                                          |
| FalkorDB in Docker          | FalkorDB on GKE StatefulSet with PersistentVolume        |
| OpenAI direct               | OpenAI + Anthropic via Vercel AI SDK with fallback       |
| Phoenix in Docker           | Phoenix on GKE + Postgres backing store + GCS archives   |
| godotenv `.env` file        | Secret Manager + Workload Identity binding               |
| `go run main.go`            | Cloud Run service, autoscale to zero, OIDC from GitHub   |
| Local HTTP                  | Cloud Load Balancer + Cloud Armor + private VPC          |

The application code is unchanged across the column. Configuration changes; deployment changes; the application doesn't.

---

## What's deliberately not in scope

- **Authentication and authorization.** Production would have an IdP-issued JWT validated at the edge, with `tenant_id` derived from token claims, not the request body.
- **Rate limiting and cost caps.** Production would enforce per-tenant token budgets and per-request cost ceilings at the application boundary.
- **Provider fallback.** The Vercel AI SDK pattern (multi-provider with health-aware routing) belongs in the LLM layer.
- **Eval pipelines.** Phoenix supports evaluation runs against historical traces; production would run these on a schedule against a golden dataset.
- **Backup and DR.** Production AlloyDB has continuous backup; FalkorDB needs RDB+AOF off-cluster to GCS; Phoenix Postgres needs its own backup discipline.
- **SOC II controls.** Production would have MFA-enforced IdP, IAM least-privilege, audit logging centralized, change management via branch protection — surfaced through Vanta.

These omissions are intentional. The demo isolates architectural patterns from operational and compliance layers, which are real concerns in production but would obscure the architecture in a prototype.

---

## Risks worth calling out

Four operational risks unique to this stack:

**1. FalkorDB memory.** Graphs live in RAM and grow with tenants. The failure mode is OOM under load with no graceful degradation. Mitigation: aggressive memory monitoring with alerts at 60/75/85%, capacity planning per tenant, tested failover to replicas.

**2. Agent loops causing runaway LLM cost.** A bug in the agent harness where a tool call recurses indefinitely can burn thousands of dollars in minutes. Mitigation: hard cost caps per request/tenant/day at the application layer; provider-side budget alerts; circuit breakers that kill agents exceeding expected token consumption.

**3. Multi-tenant data leakage through vector or graph layers.** Classic failure: a query missing a tenant filter returns results across tenants. Mitigation: application-layer enforcement of tenant context as mandatory parameter; database-level row security where supported; integration tests that specifically attempt cross-tenant reads and assert they fail.

**4. Dependency on LLM providers.** OpenAI or Anthropic having an outage takes the product down. Mitigation: multi-provider fallback through the Vercel AI SDK with explicit timeouts and circuit breakers, plus an in-product degraded mode that's honest about reduced capability when no provider is healthy.

Thread running through all four: this stack has failure modes that traditional web infrastructure doesn't. The discipline is treating cost and correctness as reliability concerns, not just latency and availability.