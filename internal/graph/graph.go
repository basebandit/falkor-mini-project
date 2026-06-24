package graph

import (
	"context"
	"fmt"

	"github.com/FalkorDB/falkordb-go/v2"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
)

type Store struct {
	db *falkordb.FalkorDB
}

func New(addr string) (*Store, error) {
	opts := falkordb.ConnectionOption{Addr: addr}
	db, err := falkordb.FalkorDBNew(&opts)
	if err != nil {
		return nil, fmt.Errorf("connecting to falkordb: %w", err)
	}
	return &Store{db: db}, nil
}

// graphForTenant returns the per-tenant graph handle.
// This is the application-layer enforcement of multi-tenant isolation.
func (s *Store) graphForTenant(tenantID string) *falkordb.Graph {
	return s.db.SelectGraph("tenant_" + tenantID)
}

func (s *Store) AddFact(ctx context.Context, tenantID, cypher string, params map[string]interface{}) error {
	tracer := otel.Tracer("graph")
	_, span := tracer.Start(ctx, "graph.write")
	defer span.End()
	span.SetAttributes(
		attribute.String("tenant_id", tenantID),
		attribute.String("db.system", "falkordb"),
	)

	g := s.graphForTenant(tenantID)
	_, err := g.Query(cypher, params, nil)
	return err
}

func (s *Store) Query(ctx context.Context, tenantID, cypher string, params map[string]interface{}) ([][]interface{}, error) {
	tracer := otel.Tracer("graph")
	_, span := tracer.Start(ctx, "graph.query")
	defer span.End()
	span.SetAttributes(
		attribute.String("tenant_id", tenantID),
		attribute.String("db.system", "falkordb"),
	)

	g := s.graphForTenant(tenantID)
	result, err := g.ROQuery(cypher, params, nil)
	if err != nil {
		return nil, err
	}

	var rows [][]interface{}
	for result.Next() {
		rows = append(rows, result.Record().Values())
	}
	span.SetAttributes(attribute.Int("results.count", len(rows)))
	return rows, nil
}
