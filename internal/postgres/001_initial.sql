CREATE TABLE IF NOT EXISTS onrune_sessions (
 tenant text NOT NULL,
 actor text NOT NULL,
 id text NOT NULL,
 version bigint NOT NULL CHECK (version > 0),
 document jsonb NOT NULL CHECK (jsonb_typeof(document) = 'object'),
 updated_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 PRIMARY KEY (tenant, actor, id)
);
CREATE TABLE IF NOT EXISTS onrune_transitions (
 tenant text NOT NULL,
 actor text NOT NULL,
 id text NOT NULL,
 version bigint NOT NULL,
 state text NOT NULL CHECK (state IN ('ready','pending','review')),
 recorded_at timestamptz NOT NULL DEFAULT statement_timestamp(),
 PRIMARY KEY (tenant, actor, id, version),
 FOREIGN KEY (tenant,actor,id) REFERENCES onrune_sessions(tenant,actor,id)
);
