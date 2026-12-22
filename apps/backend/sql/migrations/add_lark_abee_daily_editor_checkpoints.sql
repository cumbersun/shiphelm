-- A validated editing candidate is not an approved summary or a send intent.
CREATE TABLE IF NOT EXISTS lark_abee_daily_editor_checkpoints (
 job_id uuid NOT NULL REFERENCES lark_abee_daily_summary_jobs(id),
 input_digest char(64) NOT NULL CHECK(input_digest ~ '^[0-9a-f]{64}$'),
 receipt text NOT NULL,
 trace text NOT NULL,
 receipt_digest char(64) NOT NULL CHECK(receipt_digest ~ '^[0-9a-f]{64}$'),
 editor_attempts integer NOT NULL CHECK(editor_attempts BETWEEN 1 AND 2),
 editor_elapsed_ms bigint NOT NULL CHECK(editor_elapsed_ms>=0),
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(job_id,input_digest)
);
COMMENT ON TABLE lark_abee_daily_editor_checkpoints IS 'Backend-validated editor JSON only; fresh input validation and independent factual audit remain mandatory';
