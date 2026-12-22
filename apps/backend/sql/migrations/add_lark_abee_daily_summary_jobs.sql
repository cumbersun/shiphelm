-- REQ-5237: 持久化 Abee 日报任务与调度领取状态。
-- 本表只保存冻结后的窗口、处理状态与诊断码，不持久化群消息正文、附件内容或用户 token。
-- 正式自动任务与 test 调试回放通过 run_kind/debug_run_id 使用独立幂等键。

CREATE TABLE IF NOT EXISTS lark_abee_daily_summary_jobs (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    environment      varchar(32)  NOT NULL,
    app_id           varchar(128) NOT NULL,
    chat_id          varchar(128) NOT NULL,
    local_date       date         NOT NULL,
    run_kind         varchar(16)  NOT NULL,
    debug_run_id     varchar(128) NOT NULL DEFAULT '',
    window_start     timestamptz  NOT NULL,
    window_end       timestamptz  NOT NULL,
    status           varchar(24)  NOT NULL DEFAULT 'PENDING',
    phase            varchar(24)  NOT NULL DEFAULT 'COLLECTING',
    attempt_count    integer      NOT NULL DEFAULT 0,
    available_at     timestamptz  NOT NULL DEFAULT now(),
    locked_until     timestamptz,
    last_error_code  varchar(64)  NOT NULL DEFAULT '',
    created_at       timestamptz  NOT NULL DEFAULT now(),
    updated_at       timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT ck_lark_abee_daily_summary_run_kind
        CHECK ((run_kind = 'daily' AND debug_run_id = '') OR (run_kind = 'debug' AND debug_run_id <> '')),
    CONSTRAINT ck_lark_abee_daily_summary_window CHECK (window_start < window_end),
    CONSTRAINT ck_lark_abee_daily_summary_daily_window CHECK (
        run_kind = 'debug' OR (
            window_start = local_date::timestamp AT TIME ZONE 'Asia/Shanghai'
            AND window_end = (local_date + 1)::timestamp AT TIME ZONE 'Asia/Shanghai'
        )
    ),
    CONSTRAINT ck_lark_abee_daily_summary_status
        CHECK (status IN ('PENDING', 'CLAIMED', 'RETRYABLE', 'INCOMPLETE', 'NO_CHANGE', 'SENT', 'SEND_UNKNOWN', 'FAILED_FINAL', 'CANCELLED')),
    CONSTRAINT ck_lark_abee_daily_summary_phase
        CHECK (phase IN ('COLLECTING', 'VERIFYING', 'GENERATING', 'SENDING', 'DONE')),
    CONSTRAINT ck_lark_abee_daily_summary_attempt CHECK (attempt_count >= 0 AND attempt_count <= 4),
    CONSTRAINT ck_lark_abee_daily_summary_claim CHECK ((status = 'CLAIMED') = (locked_until IS NOT NULL)),
    CONSTRAINT ck_lark_abee_daily_summary_error_code CHECK (last_error_code ~ '^[A-Z0-9_]{0,64}$')
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_lark_abee_daily_summary_job_key
    ON lark_abee_daily_summary_jobs (environment, app_id, chat_id, local_date, run_kind, debug_run_id);
CREATE INDEX IF NOT EXISTS idx_lark_abee_daily_summary_due
    ON lark_abee_daily_summary_jobs (available_at, created_at)
    WHERE status IN ('PENDING', 'RETRYABLE', 'INCOMPLETE') AND attempt_count < 4;
CREATE INDEX IF NOT EXISTS idx_lark_abee_daily_summary_expired_claim
    ON lark_abee_daily_summary_jobs (locked_until, created_at)
    WHERE status = 'CLAIMED';

COMMENT ON TABLE lark_abee_daily_summary_jobs IS 'REQ-5237 Abee 每日群总结任务；仅存任务元数据，不保存群消息正文或凭据';
COMMENT ON COLUMN lark_abee_daily_summary_jobs.local_date IS 'UTC+08:00 业务自然日；窗口创建后冻结';
COMMENT ON COLUMN lark_abee_daily_summary_jobs.attempt_count IS '每次领取递增；最多 4 次（首次执行+3次重试），并用于阻止过期 worker 覆盖新 worker 结果';
