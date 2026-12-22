-- REQ-6493: complete app-scoped bot membership observations. No message bodies or credentials.
CREATE TABLE IF NOT EXISTS lark_abee_group_membership_refreshes (
    environment       varchar(32)  NOT NULL,
    app_id            varchar(128) NOT NULL,
    refreshed_at      timestamptz  NOT NULL,
    PRIMARY KEY (environment, app_id),
    CONSTRAINT ck_lark_abee_group_membership_refresh_scope CHECK (environment <> '' AND app_id <> '')
);

CREATE TABLE IF NOT EXISTS lark_abee_group_memberships (
    environment       varchar(32)  NOT NULL,
    app_id            varchar(128) NOT NULL,
    chat_id           varchar(128) NOT NULL,
    state             varchar(8)   NOT NULL,
    first_seen_at     timestamptz  NOT NULL,
    joined_at         timestamptz  NOT NULL,
    last_left_at      timestamptz,
    last_observed_at  timestamptz  NOT NULL,
    generation        integer      NOT NULL DEFAULT 1,
    PRIMARY KEY (environment, app_id, chat_id),
    CONSTRAINT ck_lark_abee_group_membership_scope CHECK (environment <> '' AND app_id <> '' AND chat_id <> ''),
    CONSTRAINT ck_lark_abee_group_membership_state CHECK (state IN ('joined', 'left')),
    CONSTRAINT ck_lark_abee_group_membership_generation CHECK (generation >= 1),
    CONSTRAINT ck_lark_abee_group_membership_times CHECK (first_seen_at <= joined_at AND joined_at <= last_observed_at)
);

CREATE INDEX IF NOT EXISTS idx_lark_abee_group_memberships_joined
    ON lark_abee_group_memberships (environment, app_id, state, last_observed_at);
