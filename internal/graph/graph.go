package graph

import (
	"context"
	"fmt"

	"github.com/FalkorDB/falkordb-go/v2"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
)

// Store is a FalkorDB-backed graph store with per-tenant isolation.
type Store struct {
	db *falkordb.FalkorDB
}

// New connects to FalkorDB at addr.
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

// AddFact runs a write Cypher statement against the tenant's graph.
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

// Query runs a read Cypher statement against the tenant's graph and returns the rows.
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
