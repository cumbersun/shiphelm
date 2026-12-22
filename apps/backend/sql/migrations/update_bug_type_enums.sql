-- 将 Bug 缺陷类型补全为产品设计中的 17 项。
-- 非目标项仅保留历史数据解析能力，不再作为新建 Bug 的可选项。
BEGIN;

INSERT INTO public.enum_configs (
    entity_type,
    field_key,
    item_key,
    cn_value,
    en_value,
    sort_order,
    active
) VALUES
    ('bug', 'bugType', 'functional',               '功能逻辑问题', 'Functional logic',        0,  true),
    ('bug', 'bugType', 'feature_missing',          '功能缺失',     'Feature missing',         1,  true),
    ('bug', 'bugType', 'ui',                       'UI问题',       'UI issue',                2,  true),
    ('bug', 'bugType', 'config',                   '配置问题',     'Configuration issue',     3,  true),
    ('bug', 'bugType', 'requirement_design',       '需求设计问题', 'Requirement design',      4,  true),
    ('bug', 'bugType', 'experience',               '体验问题',     'Experience issue',        5,  true),
    ('bug', 'bugType', 'tracking',                 '埋点问题',     'Tracking issue',          6,  true),
    ('bug', 'bugType', 'i18n',                     '多语言问题',   'Localization issue',      7,  true),
    ('bug', 'bugType', 'security',                 '安全问题',     'Security issue',          8,  true),
    ('bug', 'bugType', 'performance',              '性能问题',     'Performance issue',       9,  true),
    ('bug', 'bugType', 'compatibility',            '兼容性问题',   'Compatibility issue',    10,  true),
    ('bug', 'bugType', 'edge_case',                '异常边界问题', 'Edge case',              11,  true),
    ('bug', 'bugType', 'legacy',                   '历史遗留问题', 'Legacy issue',           12,  true),
    ('bug', 'bugType', 'requirement_optimization', '需求类优化',   'Requirement optimization', 13, true),
    ('bug', 'bugType', 'qc_unnotified',            '未通知QC',     'QC not notified',        14,  true),
    ('bug', 'bugType', 'network_stutter',          '网络/卡顿',    'Network or stutter',     15,  true),
    ('bug', 'bugType', 'external',                 '外部问题',     'External issue',         16,  true)
ON CONFLICT (entity_type, field_key, item_key) DO UPDATE SET
    cn_value = EXCLUDED.cn_value,
    en_value = EXCLUDED.en_value,
    sort_order = EXCLUDED.sort_order,
    active = EXCLUDED.active;

UPDATE public.enum_configs
SET active = false
WHERE entity_type = 'bug'
  AND field_key = 'bugType'
  AND item_key NOT IN (
      'functional',
      'feature_missing',
      'ui',
      'config',
      'requirement_design',
      'experience',
      'tracking',
      'i18n',
      'security',
      'performance',
      'compatibility',
      'edge_case',
      'legacy',
      'requirement_optimization',
      'qc_unnotified',
      'network_stutter',
      'external'
  );

COMMIT;
