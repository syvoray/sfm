-- SPDX-License-Identifier: Apache-2.0
-- Copyright 2026 The Syvoray File Master Authors

-- +goose Up
CREATE TABLE spaces (
    id                uuid PRIMARY KEY,
    kind              text NOT NULL CHECK (kind IN ('personal', 'shared')),
    owner_id          uuid NOT NULL REFERENCES users (id),
    name              text NOT NULL,
    metadata_language text NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX spaces_one_personal_per_owner ON spaces (owner_id) WHERE kind = 'personal';

CREATE TABLE space_members (
    space_id   uuid NOT NULL REFERENCES spaces (id) ON DELETE CASCADE,
    user_id    uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    role       text NOT NULL CHECK (role IN ('owner', 'editor', 'viewer')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (space_id, user_id)
);
CREATE INDEX space_members_user_id_idx ON space_members (user_id);

CREATE TABLE blobs (
    sha256      text PRIMARY KEY CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    size        bigint NOT NULL CHECK (size >= 0),
    storage_key text NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE nodes (
    id                 uuid PRIMARY KEY,
    space_id           uuid NOT NULL REFERENCES spaces (id),
    parent_id          uuid REFERENCES nodes (id),
    kind               text NOT NULL CHECK (kind IN ('folder', 'file')),
    name               text NOT NULL,
    -- NFC + Unicode case folding of name; computed by files.NameKey.
    normalized_name    text NOT NULL,
    current_version_id uuid,
    created_by         uuid NOT NULL REFERENCES users (id),
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    trashed_at         timestamptz,
    -- The node whose trashing put this one in the trash; equal to id for the node the user trashed.
    trash_root_id      uuid,
    CHECK ((trashed_at IS NULL) = (trash_root_id IS NULL)),
    CHECK (kind = 'file' OR current_version_id IS NULL)
);
CREATE UNIQUE INDEX nodes_one_root_per_space ON nodes (space_id) WHERE parent_id IS NULL;
CREATE UNIQUE INDEX nodes_live_sibling_name ON nodes (parent_id, normalized_name) WHERE trashed_at IS NULL;
CREATE INDEX nodes_parent_id_idx ON nodes (parent_id);
CREATE INDEX nodes_space_live_files_idx ON nodes (space_id) WHERE kind = 'file' AND trashed_at IS NULL;
CREATE INDEX nodes_trash_root_idx ON nodes (trash_root_id) WHERE trash_root_id IS NOT NULL;

CREATE TABLE file_versions (
    id           uuid PRIMARY KEY,
    node_id      uuid NOT NULL REFERENCES nodes (id) ON DELETE CASCADE,
    version_no   integer NOT NULL,
    blob_sha256  text NOT NULL REFERENCES blobs (sha256),
    size         bigint NOT NULL,
    mime         text NOT NULL,
    client_mtime timestamptz,
    device       text NOT NULL DEFAULT '',
    -- Filled by later plans through files.SetMediaKind (probe) and files.SetCategory (analysis).
    media_kind   text CHECK (media_kind IN ('document', 'image', 'audio', 'video', 'archive', 'code', 'data', 'other')),
    category     text,
    created_by   uuid NOT NULL REFERENCES users (id),
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (node_id, version_no)
);
CREATE INDEX file_versions_blob_idx ON file_versions (blob_sha256);

ALTER TABLE nodes
    ADD CONSTRAINT nodes_current_version_fk FOREIGN KEY (current_version_id)
    REFERENCES file_versions (id) DEFERRABLE INITIALLY DEFERRED;

-- +goose Down
ALTER TABLE nodes DROP CONSTRAINT nodes_current_version_fk;
DROP TABLE file_versions;
DROP TABLE nodes;
DROP TABLE blobs;
DROP TABLE space_members;
DROP TABLE spaces;
