-- Directory sync receives both Lark user_id and open_id. lark_user_id stays
-- the stable personnel key; lark_open_id keeps the ou_ value used to open a chat.
ALTER TABLE public.resource_pool_profiles
    ADD COLUMN IF NOT EXISTS lark_open_id VARCHAR(128);
