-- Existing grants retain their original finite expiration.
ALTER TABLE cosignal_grants ADD COLUMN IF NOT EXISTS refresh_unlimited boolean NOT NULL DEFAULT false;
