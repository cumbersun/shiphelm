-- REQ-5821: keep historical site values empty until information review confirmation.
ALTER TABLE public.requirements
    ADD COLUMN IF NOT EXISTS info_review_sites text[] NULL;

COMMENT ON COLUMN public.requirements.info_review_sites IS
    '所属站点: MAIN/AU/TR/UK/BS/BR/AE/JP/EU/MG/VN/NONE; NONE与其他站点互斥';
