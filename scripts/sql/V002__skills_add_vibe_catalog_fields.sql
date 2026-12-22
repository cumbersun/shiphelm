alter table skills
    add column if not exists tool_type varchar(32),
    add column if not exists function_group varchar(32),
    add column if not exists stage_label varchar(64);

create index if not exists idx_skills_tool_type
    on skills (tool_type);

create index if not exists idx_skills_function_group
    on skills (function_group);

create index if not exists idx_skills_stage_label
    on skills (stage_label);
