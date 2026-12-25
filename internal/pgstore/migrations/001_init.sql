-- mac 과 proof 는 저장 키로 만든 HMAC-SHA512 의 앞뒤 절반이다. mac 으로 찾고 proof 는 앱이 확인한다.
-- fabric 과 node 는 부호 없는 64비트라 bigint 에 들어가지 않는다.

CREATE TABLE tokens (
  seq bigint GENERATED ALWAYS AS IDENTITY,
  id text PRIMARY KEY,
  name text NOT NULL,
  mac bytea NOT NULL UNIQUE CHECK (octet_length(mac) = 32),
  proof bytea NOT NULL CHECK (octet_length(proof) = 32),
  created_at timestamptz NOT NULL,
  last_used_at timestamptz,
  rested_at timestamptz NOT NULL DEFAULT '-infinity' -- 요청 제한이 다 회복되는 때
);

CREATE TABLE sessions (
  mac bytea PRIMARY KEY CHECK (octet_length(mac) = 32),
  proof bytea NOT NULL CHECK (octet_length(proof) = 32),
  expires_at timestamptz NOT NULL
);

CREATE TABLE names (
  fabric text NOT NULL,
  device_id text NOT NULL,
  name text NOT NULL,
  name_key text NOT NULL,
  PRIMARY KEY (fabric, device_id),
  CONSTRAINT names_unique_name UNIQUE (fabric, name_key)
);

CREATE TABLE pairings (
  fabric text NOT NULL,
  node text NOT NULL,
  mac bytea NOT NULL CHECK (octet_length(mac) = 32),
  PRIMARY KEY (fabric, node)
);

CREATE TABLE commissions (
  seq bigint GENERATED ALWAYS AS IDENTITY,
  id text PRIMARY KEY,
  status text NOT NULL CHECK (status IN ('reserved', 'running', 'succeeded', 'failed')),
  message text NOT NULL DEFAULT '',
  device_ids jsonb NOT NULL DEFAULT 'null',
  started_at timestamptz NOT NULL DEFAULT clock_timestamp(),
  lease_until timestamptz NOT NULL
);
CREATE UNIQUE INDEX commissions_one_open ON commissions ((true)) WHERE status IN ('reserved', 'running');
