CREATE TABLE IF NOT EXISTS onrune_release_revisions (
 tenant text NOT NULL,
 project text NOT NULL,
 revision text NOT NULL,
 document bytea NOT NULL CHECK (octet_length(document) BETWEEN 1 AND 1048576),
 PRIMARY KEY (tenant, project, revision)
);
CREATE TABLE IF NOT EXISTS onrune_release_heads (
 tenant text NOT NULL,
 project text NOT NULL,
 revision text NOT NULL,
 generation bigint NOT NULL CHECK (generation >= 0),
 PRIMARY KEY (tenant, project),
 FOREIGN KEY (tenant, project, revision) REFERENCES onrune_release_revisions(tenant, project, revision)
);
CREATE TABLE IF NOT EXISTS onrune_release_events (
 tenant text NOT NULL,
 project text NOT NULL,
 revision text NOT NULL,
 generation bigint NOT NULL CHECK (generation > 0),
 actor text NOT NULL,
 operation text NOT NULL CHECK (operation IN ('publish','rollback')),
 recorded_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 PRIMARY KEY (tenant, project, generation),
 FOREIGN KEY (tenant, project, revision) REFERENCES onrune_release_revisions(tenant, project, revision)
);
