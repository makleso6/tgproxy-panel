-- +goose Up
ALTER TABLE nodes ADD COLUMN client_mss text NOT NULL DEFAULT '',
  ADD CONSTRAINT nodes_client_mss_check CHECK (
    client_mss = '' OR (engine = 'telemt' AND client_mss IN ('off', 'tspu'))
  );

-- +goose Down
ALTER TABLE nodes DROP COLUMN client_mss;
