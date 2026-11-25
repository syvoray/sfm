-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
-- Append-only. No foreign keys: entries outlive the nodes they describe (node_purged).
CREATE TABLE changes (
    seq      bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    space_id uuid NOT NULL,
    node_id  uuid NOT NULL,
    op       text NOT NULL,
    at       timestamptz NOT NULL DEFAULT now()
);

-- Every appended change becomes a node.changed event on the sfm_events channel. NOTIFY is
-- transactional: listeners see it only if, and when, the appending transaction commits.
-- +goose StatementBegin
CREATE FUNCTION changes_notify() RETURNS trigger AS $$
BEGIN
    PERFORM pg_notify('sfm_events', json_build_object(
        'type', 'node.changed',
        'space_id', NEW.space_id,
        'data', json_build_object('space_id', NEW.space_id, 'node_id', NEW.node_id, 'op', NEW.op, 'seq', NEW.seq)
    )::text);
    RETURN NULL;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER changes_notify AFTER INSERT ON changes FOR EACH ROW EXECUTE FUNCTION changes_notify();

-- +goose Down
DROP TABLE changes;
DROP FUNCTION changes_notify();
