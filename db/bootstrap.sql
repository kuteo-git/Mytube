-- One Postgres instance, one database, one schema and one role per service.
-- The boundary between services is enforced by database permissions rather
-- than by convention: catalog_svc physically cannot read identity's tables.
--
-- Run once:  psql -d postgres -f db/bootstrap.sql

SELECT 'CREATE DATABASE localyoutube'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'localyoutube') \gexec

\connect localyoutube

-- Accent-insensitive search, needed by catalog migration 0005.
--
-- Here rather than in the migration that uses it, because creating an
-- extension needs a privilege the service roles do not have and should not be
-- given: 0005 runs as catalog_svc and fails with "permission denied to create
-- extension". This file is the one that runs as a superuser.
--
-- It was missing, and the live database has the extension only because somebody
-- created it by hand and never wrote it down — so every fresh install failed at
-- 0005 and the instructions could not say why.
CREATE EXTENSION IF NOT EXISTS unaccent;

-- Vectors for the agent's search by meaning (pgvector), needed by catalog
-- migration 0022. In the catalog's own schema, the one role that uses it:
-- the service roles have no access to public (below), so a type created
-- there would be out of their reach. pgvector is built from source for this
-- Postgres (Homebrew's bottle supports only newer majors):
--   git clone --branch v0.8.1 https://github.com/pgvector/pgvector && cd pgvector
--   make PG_CONFIG=$(brew --prefix postgresql@17)/bin/pg_config && make install PG_CONFIG=...
-- After the schema exists, so this runs again at the end of the file.

DO $$
DECLARE
  svc text;
BEGIN
  FOREACH svc IN ARRAY ARRAY['identity', 'catalog', 'ingest', 'recsys', 'cast', 'clips'] LOOP
    IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = svc || '_svc') THEN
      EXECUTE format('CREATE ROLE %I LOGIN PASSWORD %L', svc || '_svc', svc || '_dev');
    END IF;

    EXECUTE format('CREATE SCHEMA IF NOT EXISTS %I AUTHORIZATION %I', svc, svc || '_svc');

    -- Each role sees only its own schema. No cross-schema reads, ever.
    EXECUTE format('ALTER ROLE %I SET search_path = %I', svc || '_svc', svc);
    EXECUTE format('REVOKE ALL ON SCHEMA public FROM %I', svc || '_svc');
  END LOOP;
END
$$;

-- pgvector, in the catalog's schema (see the note at the top). IF NOT EXISTS:
-- this file runs again on an existing database.
CREATE EXTENSION IF NOT EXISTS vector SCHEMA catalog;
