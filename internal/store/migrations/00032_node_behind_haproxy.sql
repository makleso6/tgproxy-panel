-- +goose Up
ALTER TABLE nodes ADD COLUMN behind_haproxy boolean NOT NULL DEFAULT false,
  ADD CONSTRAINT nodes_behind_haproxy_check CHECK (
    NOT behind_haproxy OR (engine = 'telemt' AND classic_port = 443 AND tls_domain = hostname AND cardinality(tls_domains) = 0)
  );

-- +goose Down
ALTER TABLE nodes DROP COLUMN behind_haproxy;
