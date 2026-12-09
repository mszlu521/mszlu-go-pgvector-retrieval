package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	pgvector "github.com/pgvector/pgvector-go"
	pgvectorpgx "github.com/pgvector/pgvector-go/pgx"
)

func Open(ctx context.Context) (*pgxpool.Pool, error) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	config.MaxConns = 4
	config.ConnConfig.ConnectTimeout = 3 * time.Second
	config.AfterConnect = func(ctx context.Context, conn *pgx.Conn) error { return pgvectorpgx.RegisterTypes(ctx, conn) }
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

type Document struct {
	ID         string   `json:"id"`
	Version    int      `json:"version"`
	Owner      string   `json:"owner"`
	Visibility string   `json:"visibility"`
	Chunks     []string `json:"chunks"`
}

func (d Document) Validate() error {
	if strings.TrimSpace(d.ID) == "" || len(d.ID) > 80 || d.Version < 1 || strings.TrimSpace(d.Owner) == "" {
		return errors.New("document requires id, positive version and owner")
	}
	if d.Visibility != "public" && d.Visibility != "private" {
		return errors.New("invalid visibility")
	}
	if (d.Visibility == "public") != (d.Owner == "public") {
		return errors.New("public documents must use owner public; private documents must use another owner")
	}
	if len(d.Chunks) < 1 || len(d.Chunks) > 20 {
		return errors.New("document requires 1..20 chunks")
	}
	for _, body := range d.Chunks {
		if strings.TrimSpace(body) == "" || len(body) > 8000 {
			return errors.New("chunk requires 1..8000 bytes")
		}
	}
	return nil
}

// Replace serializes writers of the same document. Model requests happen before this transaction.
func Replace(ctx context.Context, pool *pgxpool.Pool, d Document, digest string, vectors [][]float32) error {
	if err := d.Validate(); err != nil {
		return err
	}
	if digest == "" || len(vectors) != len(d.Chunks) {
		return errors.New("model digest and aligned embeddings required")
	}
	for _, v := range vectors {
		if len(v) != dimensions {
			return errors.New("invalid embedding dimensions")
		}
		if _, err := Compare(v, v); err != nil {
			return err
		}
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", d.ID); err != nil {
		return err
	}
	var latest int
	if err = tx.QueryRow(ctx, "SELECT COALESCE(max(version),0) FROM knowledge_documents WHERE document_id=$1", d.ID).Scan(&latest); err != nil {
		return err
	}
	if d.Version <= latest {
		return fmt.Errorf("version %d must exceed stored version %d", d.Version, latest)
	}
	if _, err = tx.Exec(ctx, "UPDATE knowledge_documents SET state='withdrawn' WHERE document_id=$1 AND state='active'", d.ID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM knowledge_chunks WHERE document_id=$1", d.ID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO knowledge_documents
		(document_id,version,owner_id,visibility,state,model_name,model_digest,dimensions)
		VALUES($1,$2,$3,$4,'active',$5,$6,1024)`, d.ID, d.Version, d.Owner, d.Visibility, modelName, digest)
	if err != nil {
		return err
	}
	for i, body := range d.Chunks {
		_, err = tx.Exec(ctx, `INSERT INTO knowledge_chunks(chunk_id,document_id,version,ordinal,body,embedding)
			VALUES($1,$2,$3,$4,$5,$6)`, fmt.Sprintf("%s/v%d/%d", d.ID, d.Version, i+1), d.ID, d.Version, i+1, body, pgvector.NewVector(vectors[i]))
		if err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func Withdraw(ctx context.Context, pool *pgxpool.Pool, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("document id required")
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,0))", id); err != nil {
		return err
	}
	result, err := tx.Exec(ctx, "UPDATE knowledge_documents SET state='withdrawn' WHERE document_id=$1 AND state='active'", id)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return errors.New("no active document to withdraw")
	}
	if _, err = tx.Exec(ctx, "DELETE FROM knowledge_chunks WHERE document_id=$1", id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
