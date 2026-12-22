-- REQ-6493: ordinary-group topic discovery is isolated by join generation.
-- This table is only a completeness marker; source messages remain in Lark.
CREATE TABLE IF NOT EXISTS lark_abee_daily_ordinary_thread_coverage (
  environment varchar(32) NOT NULL,
  app_id varchar(128) NOT NULL,
  chat_id varchar(128) NOT NULL,
  membership_generation integer NOT NULL CHECK (membership_generation > 0),
  covered_from timestamptz NOT NULL,
  covered_until timestamptz NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (environment, app_id, chat_id, membership_generation),
  CONSTRAINT ck_lark_abee_daily_ordinary_thread_coverage_window CHECK (covered_from < covered_until)
);
COMMENT ON TABLE lark_abee_daily_ordinary_thread_coverage IS 'REQ-6493 complete ordinary-group topic discovery for one bot join generation';

CREATE TABLE IF NOT EXISTS lark_abee_daily_ordinary_threads (
  environment varchar(32) NOT NULL,
  app_id varchar(128) NOT NULL,
  chat_id varchar(128) NOT NULL,
  membership_generation integer NOT NULL CHECK (membership_generation > 0),
  thread_id varchar(128) NOT NULL,
  discovered_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (environment, app_id, chat_id, membership_generation, thread_id)
);
COMMENT ON TABLE lark_abee_daily_ordinary_threads IS 'REQ-6493 discovered topic IDs isolated to one bot join generation';
