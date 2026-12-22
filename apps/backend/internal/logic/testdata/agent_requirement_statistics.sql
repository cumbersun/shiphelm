CREATE TEMP TABLE requirements(id uuid,status text,extra jsonb,template_id uuid,current_visible_node_id uuid,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE roles(id uuid,role_key text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_phases(id uuid,phase_code text,phase_order int,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_nodes(id uuid,requirement_id uuid,requirement_phase_id uuid,node_code text,status text,role_id uuid,sort_order int,default_task_rules jsonb,skip_task_generation boolean,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_template_phases(id uuid,template_id uuid,phase_code text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE requirement_template_nodes(template_phase_id uuid,node_code text,status_text text,deleted_at timestamptz) ON COMMIT DROP;
 CREATE TEMP TABLE work_items(id uuid,requirement_id text,requirement_node_id text,work_item_type text,status text,extra jsonb,deleted_at timestamptz) ON COMMIT DROP;
ALTER TABLE requirements ADD COLUMN priority text DEFAULT 'P1', ADD COLUMN info_review_complexity text,
 ADD COLUMN business_id text, ADD COLUMN lead_business_id text, ADD COLUMN project_id uuid,
 ADD COLUMN created_by text, ADD COLUMN created_at timestamptz, ADD COLUMN updated_at timestamptz, ADD COLUMN released_date date;
CREATE TEMP TABLE projects(id uuid,space_id text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE business(id text,name text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_business(requirement_id uuid,business_id text) ON COMMIT DROP;
CREATE TEMP TABLE requirement_business_line(requirement_id uuid,business_id text,business_type text,deleted_at timestamptz) ON COMMIT DROP;
CREATE TEMP TABLE requirement_participants(requirement_id uuid,user_id text,deleted_at timestamptz) ON COMMIT DROP;
