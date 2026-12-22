-- REQ-14294. Apply before deploying the new frontend/backend. Additive and rerunnable.
-- A row records completion; absence means the user has not completed this version.
CREATE TABLE IF NOT EXISTS user_workbench_onboarding (
    user_id UUID NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    completed_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, version)
);
