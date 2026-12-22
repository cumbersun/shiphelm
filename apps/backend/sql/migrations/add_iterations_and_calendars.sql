-- iterations + iteration_calendars（迭代管理）
-- Spec: docs/product/迭代管理/技术方案.md

CREATE TABLE IF NOT EXISTS public.iterations (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    year            integer      NOT NULL,
    sequence        integer      NOT NULL,
    iteration_type  varchar(16)  NOT NULL,
    name            varchar(64)  NOT NULL,
    start_date      date         NOT NULL,
    end_date        date         NOT NULL,
    source          varchar(16)  NOT NULL,
    created_by      uuid         NULL,
    created_at      timestamptz  NOT NULL DEFAULT now(),
    updated_at      timestamptz  NOT NULL DEFAULT now(),
    deleted_at      timestamptz  NULL,
    CONSTRAINT iterations_type_check CHECK (iteration_type IN ('week', 'biweek')),
    CONSTRAINT iterations_source_check CHECK (source IN ('manual', 'auto')),
    CONSTRAINT iterations_sequence_positive CHECK (sequence > 0),
    CONSTRAINT iterations_date_range CHECK (end_date >= start_date)
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_iterations_year_type_seq_active
    ON public.iterations (year, iteration_type, sequence)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_iterations_start_date
    ON public.iterations (start_date)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_iterations_deleted_at
    ON public.iterations (deleted_at);

CREATE INDEX IF NOT EXISTS idx_iterations_created_by
    ON public.iterations (created_by)
    WHERE deleted_at IS NULL AND created_by IS NOT NULL;

CREATE TABLE IF NOT EXISTS public.iteration_calendars (
    id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    iteration_id    uuid         NOT NULL,
    phase_key       varchar(64)  NOT NULL,
    actual_start    date         NOT NULL,
    actual_end      date         NOT NULL,
    is_manual       boolean      NOT NULL DEFAULT false,
    created_by      uuid         NULL,
    created_at      timestamptz  NOT NULL DEFAULT now(),
    updated_at      timestamptz  NOT NULL DEFAULT now(),
    deleted_at      timestamptz  NULL,
    CONSTRAINT iteration_calendars_iteration_id_fkey
        FOREIGN KEY (iteration_id) REFERENCES public.iterations (id),
    CONSTRAINT iteration_calendars_date_range CHECK (actual_end >= actual_start)
);

CREATE UNIQUE INDEX IF NOT EXISTS uk_iteration_calendars_iter_phase_active
    ON public.iteration_calendars (iteration_id, phase_key)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_iteration_calendars_range
    ON public.iteration_calendars (actual_start, actual_end)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_iteration_calendars_iteration_id
    ON public.iteration_calendars (iteration_id)
    WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_iteration_calendars_created_by
    ON public.iteration_calendars (created_by)
    WHERE deleted_at IS NULL AND created_by IS NOT NULL;
