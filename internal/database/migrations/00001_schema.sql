-- +goose Up
CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    email text NOT NULL,
    password_hash text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX users_email_key ON users (lower(email));

CREATE TABLE orgs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (name <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE memberships (
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    org_id uuid NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    role text NOT NULL CHECK (role IN ('owner', 'member')),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, org_id)
);
CREATE INDEX memberships_org_id_idx ON memberships (org_id);

CREATE TABLE sessions (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL REFERENCES orgs (id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    token_hash text NOT NULL UNIQUE,
    previous_token_hash text,
    previous_valid_until timestamptz,
    rotated_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sessions_previous_token_hash_idx ON sessions (previous_token_hash);

CREATE TABLE api_tokens (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL REFERENCES orgs (id),
    name text NOT NULL,
    token_hash text NOT NULL UNIQUE,
    can_write boolean NOT NULL DEFAULT false,
    created_by_user_id uuid REFERENCES users (id) ON DELETE SET NULL,
    last_used_at timestamptz,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX api_tokens_org_creator_idx ON api_tokens (org_id, created_by_user_id);

CREATE TABLE projects (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL REFERENCES orgs (id),
    name text NOT NULL CHECK (name <> ''),
    types text NOT NULL DEFAULT 'bug,idea,other',
    secret text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, id)
);

CREATE TABLE items (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL,
    project_id uuid NOT NULL,
    kind text NOT NULL CHECK (kind IN ('feedback', 'task')),
    type text NOT NULL DEFAULT '',
    status text NOT NULL CHECK (status IN ('inbox', 'todo', 'doing', 'done', 'later', 'wontdo')),
    title text NOT NULL CHECK (title <> ''),
    body text NOT NULL DEFAULT '',
    page_url text NOT NULL DEFAULT '',
    reporter_email text NOT NULL DEFAULT '',
    reporter_name text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (org_id, id),
    -- An item can only belong to a project of its own org.
    FOREIGN KEY (org_id, project_id) REFERENCES projects (org_id, id)
);
CREATE INDEX items_org_status_idx ON items (org_id, status, updated_at DESC);
CREATE INDEX items_sender_idx ON items (org_id, project_id, reporter_email);

CREATE TABLE comments (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    org_id uuid NOT NULL,
    item_id uuid NOT NULL,
    -- Only 'reply' is ever shown to a sender.
    kind text NOT NULL CHECK (kind IN ('note', 'reply', 'status')),
    from_sender boolean NOT NULL DEFAULT false,
    author_name text NOT NULL DEFAULT '',
    body text NOT NULL CHECK (body <> ''),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    FOREIGN KEY (org_id, item_id) REFERENCES items (org_id, id)
);
CREATE INDEX comments_item_idx ON comments (org_id, item_id, created_at);

-- +goose Down
DROP TABLE comments, items, projects, api_tokens, sessions, memberships, orgs, users;
