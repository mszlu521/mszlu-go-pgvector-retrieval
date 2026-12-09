package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	pgvector "github.com/pgvector/pgvector-go"
)

type Hit struct {
	ID       string  `json:"id"`
	Document string  `json:"document"`
	Body     string  `json:"body"`
	Distance float64 `json:"distance"`
}

const authorizedSQL = `SELECT c.chunk_id,c.document_id,c.body,c.embedding
	FROM knowledge_chunks c WHERE EXISTS (
	SELECT 1 FROM knowledge_documents d WHERE d.document_id=c.document_id AND d.version=c.version
	AND d.state='active' AND d.model_name=$3 AND d.model_digest=$4
	AND (d.visibility='public' OR (d.visibility='private' AND d.owner_id=$2)))`

func Search(ctx context.Context, pool *pgxpool.Pool, principal, digest string, vector []float32, k int, mode string) ([]Hit, time.Duration, error) {
	if strings.TrimSpace(principal) == "" || principal == "public" {
		return nil, 0, errors.New("explicit non-public principal required")
	}
	if digest == "" || k < 1 || k > 100 || len(vector) != dimensions {
		return nil, 0, errors.New("invalid search contract")
	}
	if _, err := Compare(vector, vector); err != nil {
		return nil, 0, err
	}
	if mode != "exact" && mode != "ann" {
		return nil, 0, errors.New("mode must be exact or ann")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SET LOCAL statement_timeout='5s'"); err != nil {
		return nil, 0, err
	}
	query := authorizedSQL + " ORDER BY c.embedding <=> $1 LIMIT $5"
	if mode == "exact" {
		query = "WITH authorized AS MATERIALIZED (" + authorizedSQL + ") SELECT chunk_id,document_id,body,embedding FROM authorized ORDER BY embedding <=> $1 LIMIT $5"
	} else {
		for _, setting := range []string{"SET LOCAL hnsw.ef_search=100", "SET LOCAL hnsw.iterative_scan=strict_order", "SET LOCAL ivfflat.probes=4", "SET LOCAL ivfflat.iterative_scan=relaxed_order"} {
			if _, err = tx.Exec(ctx, setting); err != nil {
				return nil, 0, err
			}
		}
	}
	// Keep the distance expression as the first ascending ORDER BY key so ANN can be considered.
	query = "SELECT chunk_id,document_id,body,embedding <=> $1 AS distance FROM (" + query + ") ranked ORDER BY distance,chunk_id"
	started := time.Now()
	rows, err := tx.Query(ctx, query, pgvector.NewVector(vector), principal, modelName, digest, k)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	hits := []Hit{}
	for rows.Next() {
		var hit Hit
		if err = rows.Scan(&hit.ID, &hit.Document, &hit.Body, &hit.Distance); err != nil {
			return nil, 0, err
		}
		hits = append(hits, hit)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, 0, err
	}
	return hits, time.Since(started), nil
}
