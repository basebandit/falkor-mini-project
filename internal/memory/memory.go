package memory

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
)

// Store is a tenant-scoped pgvector-backed memory store.
type Store struct {
	pool *pgxpool.Pool
}

// New connects to Postgres at dsn and initializes the memory schema.
func New(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("connecting to postgres: %w", err)
	}

	s := &Store{pool: pool}
	if err := s.init(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) init(ctx context.Context) error {
	stmts := []string{
		`CREATE EXTENSION IF NOT EXISTS vector`,
		`CREATE TABLE IF NOT EXISTS memories (
			id SERIAL PRIMARY KEY,
			tenant_id TEXT NOT NULL,
			content TEXT NOT NULL,
			embedding vector(1536),
			created_at TIMESTAMPTZ DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS memories_tenant_idx ON memories(tenant_id)`,
		`CREATE INDEX IF NOT EXISTS memories_embedding_idx ON memories
			USING hnsw (embedding vector_cosine_ops)`,
	}
	for _, stmt := range stmts {
		if _, err := s.pool.Exec(ctx, stmt); err != nil {
			return fmt.Errorf("init stmt failed: %w", err)
		}
	}
	return nil
}

// Add stores content and its embedding under the given tenant.
func (s *Store) Add(ctx context.Context, tenantID, content string, embedding []float32) error {
	tracer := otel.Tracer("memory")
	ctx, span := tracer.Start(ctx, "memory.add")
	defer span.End()
	span.SetAttributes(
		attribute.String("tenant_id", tenantID),
		attribute.Int("embedding.dim", len(embedding)),
	)

	_, err := s.pool.Exec(ctx,
		`INSERT INTO memories (tenant_id, content, embedding) VALUES ($1, $2, $3)`,
		tenantID, content, pgvector.NewVector(embedding))
	return err
}

// Search returns up to limit memories for the tenant most similar to query.
func (s *Store) Search(ctx context.Context, tenantID string, query []float32, limit int) ([]string, error) {
	tracer := otel.Tracer("memory")
	ctx, span := tracer.Start(ctx, "memory.search")
	defer span.End()
	span.SetAttributes(
		attribute.String("tenant_id", tenantID),
		attribute.Int("limit", limit),
	)

	rows, err := s.pool.Query(ctx,
		`SELECT content FROM memories
		 WHERE tenant_id = $1
		 ORDER BY embedding <=> $2
		 LIMIT $3`,
		tenantID, pgvector.NewVector(query), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var results []string
	for rows.Next() {
		var content string
		if err := rows.Scan(&content); err != nil {
			return nil, err
		}
		results = append(results, content)
	}
	span.SetAttributes(attribute.Int("results.count", len(results)))
	return results, rows.Err()
}

// Close releases the underlying connection pool.
func (s *Store) Close() {
	s.pool.Close()
}