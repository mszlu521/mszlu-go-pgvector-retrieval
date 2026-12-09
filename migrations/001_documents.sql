CREATE EXTENSION IF NOT EXISTS vector;

CREATE TABLE IF NOT EXISTS course_model_contract (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    model_name text NOT NULL,
    model_digest text NOT NULL,
    dimensions integer NOT NULL CHECK (dimensions = 1024),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE knowledge_documents (
    document_id text NOT NULL,
    version integer NOT NULL CHECK (version > 0),
    owner_id text NOT NULL CHECK (owner_id <> ''),
    visibility text NOT NULL CHECK (visibility IN ('public', 'private')),
    state text NOT NULL CHECK (state IN ('active', 'withdrawn')),
    model_name text NOT NULL,
    model_digest text NOT NULL,
    dimensions integer NOT NULL CHECK (dimensions = 1024),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (document_id, version),
    CHECK (visibility <> 'public' OR owner_id = 'public')
);

CREATE TABLE knowledge_chunks (
    chunk_id text PRIMARY KEY,
    document_id text NOT NULL,
    version integer NOT NULL,
    ordinal integer NOT NULL CHECK (ordinal > 0),
    body text NOT NULL CHECK (body <> ''),
    embedding vector(1024) NOT NULL,
    CONSTRAINT knowledge_chunks_document_fk
        FOREIGN KEY (document_id, version)
        REFERENCES knowledge_documents (document_id, version)
        ON DELETE CASCADE,
    CONSTRAINT knowledge_chunks_ordinal_unique
        UNIQUE (document_id, version, ordinal)
);

CREATE INDEX knowledge_documents_owner_state_idx
    ON knowledge_documents (owner_id, state, document_id, version);
