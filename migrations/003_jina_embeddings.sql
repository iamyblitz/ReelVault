-- Migrate embedding dimension from 768 (nomic-embed-text) to 1024 (jina-embeddings-v3).
-- Safe only when embedding_docs is empty. If vectors exist, reindex all items after applying.
ALTER TABLE embedding_docs ALTER COLUMN embedding TYPE VECTOR(1024);
