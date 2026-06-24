package server

import (
	"encoding/json"
	"fmt"
	"net/http"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
)

// fail logs the error and writes an HTTP error response.
func (s *Server) fail(w http.ResponseWriter, op string, err error, code int) {
	s.logger.Error(op, "err", err, "status", code)
	http.Error(w, err.Error(), code)
}

func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprintln(w, "ok")
}

type addMemoryReq struct {
	TenantID string `json:"tenant_id"`
	Content  string `json:"content"`
}

func (s *Server) addMemory(w http.ResponseWriter, r *http.Request) {
	tracer := otel.Tracer("handler")
	ctx, span := tracer.Start(r.Context(), "handler.addMemory")
	defer span.End()

	var req addMemoryReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.fail(w, "addMemory: decode", err, http.StatusBadRequest)
		return
	}
	span.SetAttributes(attribute.String("tenant_id", req.TenantID))

	embedding, err := s.llm.Embed(ctx, req.Content)
	if err != nil {
		s.fail(w, "addMemory: embed", err, http.StatusInternalServerError)
		return
	}

	if err := s.mem.Add(ctx, req.TenantID, req.Content, embedding); err != nil {
		s.fail(w, "addMemory: store", err, http.StatusInternalServerError)
		return
	}

	s.logger.Info("memory added", "tenant_id", req.TenantID)
	w.WriteHeader(http.StatusCreated)
	fmt.Fprintln(w, "stored")
}

type searchMemoryReq struct {
	TenantID string `json:"tenant_id"`
	Query    string `json:"query"`
	Limit    int    `json:"limit"`
}

func (s *Server) searchMemory(w http.ResponseWriter, r *http.Request) {
	tracer := otel.Tracer("handler")
	ctx, span := tracer.Start(r.Context(), "handler.searchMemory")
	defer span.End()

	var req searchMemoryReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.fail(w, "searchMemory: decode", err, http.StatusBadRequest)
		return
	}
	if req.Limit == 0 {
		req.Limit = 5
	}
	span.SetAttributes(attribute.String("tenant_id", req.TenantID))

	embedding, err := s.llm.Embed(ctx, req.Query)
	if err != nil {
		s.fail(w, "searchMemory: embed", err, http.StatusInternalServerError)
		return
	}

	results, err := s.mem.Search(ctx, req.TenantID, embedding, req.Limit)
	if err != nil {
		s.fail(w, "searchMemory: search", err, http.StatusInternalServerError)
		return
	}

	s.logger.Info("memory searched", "tenant_id", req.TenantID, "results", len(results))
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

type addGraphReq struct {
	TenantID string                 `json:"tenant_id"`
	Cypher   string                 `json:"cypher"`
	Params   map[string]interface{} `json:"params"`
}

func (s *Server) addGraphFact(w http.ResponseWriter, r *http.Request) {
	tracer := otel.Tracer("handler")
	ctx, span := tracer.Start(r.Context(), "handler.addGraphFact")
	defer span.End()

	var req addGraphReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.fail(w, "addGraphFact: decode", err, http.StatusBadRequest)
		return
	}
	span.SetAttributes(attribute.String("tenant_id", req.TenantID))

	if err := s.graph.AddFact(ctx, req.TenantID, req.Cypher, req.Params); err != nil {
		s.fail(w, "addGraphFact: store", err, http.StatusInternalServerError)
		return
	}

	s.logger.Info("graph fact added", "tenant_id", req.TenantID)
	w.WriteHeader(http.StatusCreated)
	fmt.Fprintln(w, "stored")
}

type agentAskReq struct {
	TenantID string `json:"tenant_id"`
	Question string `json:"question"`
}

// agentAsk demonstrates the full flow:
//  1. Embed question
//  2. Retrieve relevant memories
//  3. Build augmented prompt
//  4. Ask LLM
func (s *Server) agentAsk(w http.ResponseWriter, r *http.Request) {
	tracer := otel.Tracer("handler")
	ctx, span := tracer.Start(r.Context(), "agent.ask")
	defer span.End()

	var req agentAskReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		s.fail(w, "agentAsk: decode", err, http.StatusBadRequest)
		return
	}
	span.SetAttributes(attribute.String("tenant_id", req.TenantID))

	embedding, err := s.llm.Embed(ctx, req.Question)
	if err != nil {
		s.fail(w, "agentAsk: embed", err, http.StatusInternalServerError)
		return
	}

	memories, err := s.mem.Search(ctx, req.TenantID, embedding, 3)
	if err != nil {
		s.fail(w, "agentAsk: search", err, http.StatusInternalServerError)
		return
	}

	prompt := fmt.Sprintf(
		"You are a helpful assistant. Use these memories about the user:\n%v\n\nQuestion: %s",
		memories, req.Question)

	answer, err := s.llm.Complete(ctx, prompt)
	if err != nil {
		s.fail(w, "agentAsk: complete", err, http.StatusInternalServerError)
		return
	}

	s.logger.Info("agent answered", "tenant_id", req.TenantID, "memories", len(memories))

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"answer":   answer,
		"memories": memories,
	})
}
