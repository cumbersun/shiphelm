"""Offline Archery SQL generator. Never connects to a database or executes SQL."""
import argparse
import csv
from datetime import datetime, timezone
import hashlib
import json
from pathlib import Path
import uuid

TABLE='public.query_view_legacy_backup_20261030'

def lit(value):
    if value is None:return 'NULL'
    return "'"+str(value).replace("'","''")+"'"

def js(value):return lit(json.dumps(value,ensure_ascii=False,separators=(',',':')))+'::jsonb'

def single_business(node):
    leads=[]
    def walk(n):
        if not isinstance(n,dict):return False
        if 'children' in n:
            if n.get('logic','').lower()!='and' or not isinstance(n['children'],list) or 'field' in n:return False
            return all(walk(x) for x in n['children'])
        if n.get('field')=='lead_business':leads.append(n)
        return True
    if not walk(node) or len(leads)!=1:return None
    leaf=leads[0];value=leaf.get('value')
    if leaf.get('operator') not in ('equals','in'):return None
    if isinstance(value,list):value=value[0] if len(value)==1 else None
    return value if isinstance(value,str) and value else None

def snapshot_sql(view_id):
    # Each scalar subquery runs in the same statement snapshot; no CTE or temporary objects.
    return "(SELECT jsonb_build_object('view',to_jsonb(v),'settings',(SELECT to_jsonb(s) FROM public.query_view_settings s WHERE s.view_id=v.id),'members',COALESCE((SELECT jsonb_agg(to_jsonb(m) ORDER BY m.id) FROM public.query_view_members m WHERE m.view_id=v.id),'[]'::jsonb),'spaces',COALESCE((SELECT jsonb_agg(to_jsonb(s) ORDER BY s.space_id) FROM public.view_spaces s WHERE s.view_id=v.id),'[]'::jsonb),'quickFilters',COALESCE((SELECT jsonb_agg(to_jsonb(q) ORDER BY q.id) FROM public.query_view_quick_filters q WHERE q.view_id=v.id),'[]'::jsonb)) FROM public.query_views v WHERE v.id="+lit(view_id)+"::uuid)"

def export_queries(cutoff=None):
    predicate=''
    if cutoff:
        dt=datetime.fromisoformat(cutoff.replace('Z','+00:00'))
        if dt.tzinfo is None:raise ValueError('cutoff must include timezone')
        predicate=' AND v.created_at<'+lit(cutoff)+'::timestamptz'
    return {
      'views': "SELECT v.id AS view_id,"+snapshot_sql_ref()+" AS snapshot, (u.id IS NOT NULL AND to_jsonb(u)->>'deleted_at' IS NULL) AS owner_valid, (sp.id IS NOT NULL AND to_jsonb(sp)->>'deleted_at' IS NULL) AS space_valid FROM public.query_views v LEFT JOIN public.users u ON u.id=v.created_by LEFT JOIN public.spaces sp ON sp.id=v.space_id WHERE v.deleted_at IS NULL "+predicate+" ORDER BY v.id;",
      'businesses': 'SELECT to_jsonb(b) AS record FROM public.business b ORDER BY b.id;',
      'folders': 'SELECT to_jsonb(f) AS record FROM public.query_view_folders f ORDER BY f.id;',
      'space_business': 'SELECT to_jsonb(sb) AS record FROM public.space_business sb ORDER BY sb.space_id,sb.business_id;',
      'counts': "SELECT (SELECT count(*) FROM public.query_views v WHERE v.deleted_at IS NULL"+predicate+") AS views,(SELECT count(*) FROM public.business) AS businesses,(SELECT count(*) FROM public.query_view_folders) AS folders,(SELECT count(*) FROM public.space_business) AS space_business;"
    }

def snapshot_sql_ref():
    return "jsonb_build_object('view',to_jsonb(v),'settings',(SELECT to_jsonb(s) FROM public.query_view_settings s WHERE s.view_id=v.id),'members',COALESCE((SELECT jsonb_agg(to_jsonb(m) ORDER BY m.id) FROM public.query_view_members m WHERE m.view_id=v.id),'[]'::jsonb),'spaces',COALESCE((SELECT jsonb_agg(to_jsonb(s) ORDER BY s.space_id) FROM public.view_spaces s WHERE s.view_id=v.id),'[]'::jsonb),'quickFilters',COALESCE((SELECT jsonb_agg(to_jsonb(q) ORDER BY q.id) FROM public.query_view_quick_filters q WHERE q.view_id=v.id),'[]'::jsonb))"

def make_plan(data):
    businesses={r['record']['id']:r['record'] for r in data['businesses']}
    folders=[r['record'] for r in data['folders'] if not r['record'].get('deleted_at')]
    links=[r['record'] for r in data['space_business'] if not r['record'].get('deleted_at')]
    rows=[]
    for raw in data['views']:
        snap=raw['snapshot'];view=snap['view']
        if data.get('_cutoff') and datetime.fromisoformat(view['created_at'].replace('Z','+00:00'))>=datetime.fromisoformat(data['_cutoff'].replace('Z','+00:00')):continue
        settings=snap['settings'];bid=single_business(view.get('filter'))
        b=businesses.get(bid);parent=businesses.get(b.get('parent_id')) if b else None
        name=(parent['name']+' / ' if parent else '')+b['name'] if b else ''
        existing=next((f for f in folders if f['space_id']==view['space_id'] and f.get('business_id')==bid and f.get('scope')=='space' and not f.get('parent_id')),None) if bid else None
        action='unfiled';reason='not_single_positive_and_business'
        if settings and (settings.get('folder_id') or settings.get('settings',{}).get('folderId')):action='skip';reason='already_filed'
        elif view['scope'] not in ('space','personal'):action='skip';reason='unsupported_scope'
        elif not raw['space_valid']:action='skip';reason='invalid_space'
        elif not raw['owner_valid']:reason='invalid_owner'
        elif bid:
            if not b or b.get('status')!='ACTIVE' or b.get('deleted_at'):reason='invalid_business'
            elif b.get('parent_id') and (not parent or parent.get('status')!='ACTIVE' or parent.get('deleted_at') or parent.get('parent_id')):reason='invalid_business_parent'
            elif not any(l['space_id']==view['space_id'] and l['business_id']==(b.get('parent_id') or bid) for l in links):reason='business_outside_space'
            elif not existing and (not name.strip() or len(name)>20):reason='folder_name_too_long'
            elif not existing and any(f['space_id']==view['space_id'] and f.get('scope')=='space' and not f.get('owner_id') and not f.get('parent_id') and f['name']==name for f in folders):reason='folder_name_conflict'
            else:action='auto_folder';reason='single_lead_business'
        rows.append({'approved':False,'approve_public':False,'view_id':view['id'],'view_name':view['name'],'owner_id':view['created_by'],'space_id':view['space_id'],'action':action,'reason':reason,'target_visibility':'all' if view['scope']=='space' else 'custom','business_id':bid,'folder_name':name,'folder':existing,'snapshot':snap,'business':b,'parent':parent})
    conflicting=set()
    for row in rows:
        if row['action']=='auto_folder' and not row['folder'] and any(other['action']=='auto_folder' and not other['folder'] and other['space_id']==row['space_id'] and other['folder_name']==row['folder_name'] and other['business_id']!=row['business_id'] for other in rows):
            conflicting.add((row['space_id'],row['folder_name']))
    for row in rows:
        if row['action']=='auto_folder' and not row['folder'] and (row['space_id'],row['folder_name']) in conflicting:
            row['action']='unfiled';row['reason']='folder_name_conflict'
    return rows

def generate(plan,data,batch_id,out):
    batch=str(uuid.UUID(batch_id));out=Path(out)
    expected={r['view_id']:r for r in make_plan(data)}
    approved=[];seen=set()
    for row in plan:
        if row['view_id'] in seen:raise ValueError('duplicate view in plan')
        seen.add(row['view_id'])
        if {k:v for k,v in row.items() if k not in ('approved','approve_public')}!={k:v for k,v in expected[row['view_id']].items() if k not in ('approved','approve_public')}:raise ValueError('plan changed: edit approval flags only')
        if row['approved'] is not True:continue
        if row['action']=='skip':raise ValueError('skip row cannot be approved')
        if row['snapshot']['view']['scope']=='space' and row['snapshot']['view']['visibility']!='all' and row['approve_public'] is not True:raise ValueError('public expansion not approved')
        approved.append(row)
    if not approved:raise ValueError('no approved views')
    stages=['01_backup_ddl','02_backup','03_folders','04_settings','05_visibility','06_verify','07_rollback_visibility','08_rollback_settings','09_rollback_folders','10_rollback_verify']
    for stage in stages:(out/stage).mkdir(parents=True,exist_ok=True)
    if any(out.rglob('*.sql')):raise ValueError('output must not contain previous SQL')
    def write(stage,name,sql):
        (out/stage).mkdir(parents=True,exist_ok=True)
        (out/stage/(name+'.sql')).write_text(sql.rstrip(';')+';\n')
    write(stages[0],'create_backup_table',f'''CREATE TABLE IF NOT EXISTS {TABLE} (
 batch_id uuid NOT NULL, object_kind varchar(8) NOT NULL, object_id uuid NOT NULL,
 before_json jsonb NOT NULL, after_json jsonb NOT NULL,
 PRIMARY KEY(batch_id,object_kind,object_id)
)''')
    def backup(kind,id_):return f"(SELECT b.before_json FROM {TABLE} b WHERE b.batch_id={lit(batch)}::uuid AND b.object_kind={lit(kind)} AND b.object_id={lit(id_)}::uuid)"
    def after(kind,id_):return backup(kind,id_).replace('b.before_json','b.after_json')
    def record(table,id_):return f"(SELECT to_jsonb(x) FROM public.{table} x WHERE x.id={lit(id_)}::uuid)"
    def dep(row):
        if row['action']!='auto_folder':return 'TRUE'
        b=row['business'];p=row['parent'];terms=[record('business',b['id'])+'='+js(b)]
        if p:terms.append(record('business',p['id'])+'='+js(p))
        terms.append(f"EXISTS (SELECT 1 FROM public.space_business sb WHERE sb.space_id={lit(row['space_id'])}::uuid AND sb.business_id={lit(b.get('parent_id') or b['id'])}::uuid AND sb.deleted_at IS NULL)")
        return '('+' AND '.join(terms)+')'
    def save(kind,id_,before_,after_,guard):
        write('02_backup',kind+'_'+id_,f"INSERT INTO {TABLE}(batch_id,object_kind,object_id,before_json,after_json) SELECT {lit(batch)}::uuid,{lit(kind)},{lit(id_)}::uuid,{before_},{after_} WHERE {guard} AND NOT EXISTS (SELECT 1 FROM {TABLE} b WHERE b.batch_id={lit(batch)}::uuid AND b.object_kind={lit(kind)} AND b.object_id={lit(id_)}::uuid)")
    generated_at=datetime.now(timezone.utc).isoformat()
    folders={}
    for row in approved:
        snap=row['snapshot'];v=snap['view'];id_=v['id'];fid=None;folder_guard='TRUE'
        if row['action']=='auto_folder':
            if row['folder']:
                fid=row['folder']['id'];folder_guard=record('query_view_folders',fid)+'='+js(row['folder'])
            else:
                fid=str(uuid.uuid5(uuid.UUID(batch),row['space_id']+'/'+row['business_id']))
                f={'id':fid,'space_id':row['space_id'],'business_id':row['business_id'],'parent_id':None,'name':row['folder_name'],'scope':'space','owner_id':None,'read_user_ids':[],'write_user_ids':[],'created_at':generated_at,'deleted_at':None}
                # A typed record normalizes timestamps exactly as to_jsonb(table_row) does.
                fexpr=f"to_jsonb(jsonb_populate_record(NULL::public.query_view_folders,{js(f)}))"
                if fid not in folders:
                    folders[fid]=f
                    save('folder',fid,"'null'::jsonb",fexpr,dep(row)+f" AND NOT EXISTS (SELECT 1 FROM public.query_view_folders WHERE id={lit(fid)}::uuid OR (space_id={lit(row['space_id'])}::uuid AND business_id={lit(row['business_id'])}::uuid AND scope='space' AND parent_id IS NULL AND deleted_at IS NULL))")
                    write('03_folders',fid,f"INSERT INTO public.query_view_folders(id,space_id,business_id,parent_id,name,created_at,deleted_at,scope,owner_id,read_user_ids,write_user_ids) SELECT {lit(fid)}::uuid,{lit(f['space_id'])}::uuid,{lit(f['business_id'])}::uuid,NULL,{lit(f['name'])},{lit(f['created_at'])}::timestamptz,NULL,'space',NULL,'[]'::jsonb,'[]'::jsonb WHERE {backup('folder',fid)}='null'::jsonb AND {after('folder',fid)}={fexpr} AND {dep(row)} AND NOT EXISTS (SELECT 1 FROM public.query_view_folders WHERE id={lit(fid)}::uuid OR (space_id={lit(row['space_id'])}::uuid AND scope='space' AND parent_id IS NULL AND deleted_at IS NULL AND (business_id={lit(row['business_id'])}::uuid OR name={lit(f['name'])})))")
                folder_guard=record('query_view_folders',fid)+'='+after('folder',fid)
        current=snapshot_sql(id_);before=backup('view',id_);target=after('view',id_)
        new_settings=dict(snap['settings'] or {'view_id':id_,'settings':{},'revision':0,'folder_id':None})
        new_settings.update(folder_id=fid,revision=new_settings['revision']+1,settings={**new_settings['settings'],'folderId':fid or ''})
        new_view=dict(v);new_view['visibility']=row['target_visibility']
        # Retain updated_at; settings.revision is incremented so stale settings writes are rejected.
        target_expr=f"jsonb_set(jsonb_set({js(snap)},'{{settings}}',to_jsonb(jsonb_populate_record(NULL::public.query_view_settings,{js(new_settings)}))),'{{view}}',{js(new_view)})"
        save('view',id_,js(snap),target_expr,current+'='+js(snap)+' AND '+dep(row)+((' AND '+record('query_view_folders',fid)+'='+js(row['folder'])) if row['folder'] and row['action']=='auto_folder' else ''))
        write('02_backup_verify',id_,f"SELECT {lit(id_)}::uuid AS view_id,CASE WHEN {current}={before} AND {before}={js(snap)} AND {target}={target_expr} AND {dep(row)} THEN 'backup_ready' ELSE 'backup_missing_or_conflict' END AS state")
        # Intermediate snapshot differs only in settings. Publishing visibility is a later statement.
        intermediate=f"jsonb_set({before},'{{settings}}',{target}->'settings')"
        if snap['settings'] is None:
            statement=f"INSERT INTO public.query_view_settings(view_id,folder_id,settings,revision) SELECT {lit(id_)}::uuid,{lit(fid)}::uuid,({target}->'settings'->'settings'),({target}->'settings'->>'revision')::bigint WHERE {current}={before} AND {folder_guard} AND {dep(row)}"
        else:
            statement=f"UPDATE public.query_view_settings SET folder_id={lit(fid)}::uuid,settings={target}->'settings'->'settings',revision=({target}->'settings'->>'revision')::bigint WHERE view_id={lit(id_)}::uuid AND to_jsonb(query_view_settings)={before}->'settings' AND {current}={before} AND {folder_guard} AND {dep(row)}"
        write('04_settings',id_,statement)
        write('04_settings_verify',id_,f"SELECT {lit(id_)}::uuid AS view_id,CASE WHEN {current}={intermediate} THEN 'settings_ready' WHEN {current}={target} THEN 'migrated' ELSE 'conflict_or_not_applied' END AS state")
        write('05_visibility',id_,f"UPDATE public.query_views SET visibility={lit(row['target_visibility'])} WHERE id={lit(id_)}::uuid AND to_jsonb(query_views)={before}->'view' AND {current}={intermediate} AND {folder_guard} AND {dep(row)} AND visibility IS DISTINCT FROM {lit(row['target_visibility'])}")
        # Step state is explicit. A zero-row write is never interpreted as a successful migration.
        write('06_verify',id_,f"SELECT {lit(id_)}::uuid AS view_id, CASE WHEN {current}={target} THEN 'migrated' WHEN {current}={intermediate} THEN 'settings_only' WHEN {current}={before} THEN 'not_migrated' WHEN {before} IS NULL THEN 'backup_missing' ELSE 'conflict' END AS state")
        write('07_rollback_visibility',id_,f"UPDATE public.query_views SET visibility={before}->'view'->>'visibility' WHERE id={lit(id_)}::uuid AND to_jsonb(query_views)={target}->'view' AND {current}={target} AND visibility IS DISTINCT FROM ({before}->'view'->>'visibility')")
        # After reverting visibility, current must match the intermediate snapshot exactly.
        if snap['settings'] is None:
            statement=f"DELETE FROM public.query_view_settings WHERE view_id={lit(id_)}::uuid AND to_jsonb(query_view_settings)={target}->'settings' AND {current}={intermediate}"
        else:
            statement=f"UPDATE public.query_view_settings SET folder_id=({before}->'settings'->>'folder_id')::uuid,settings={before}->'settings'->'settings',revision=({before}->'settings'->>'revision')::bigint WHERE view_id={lit(id_)}::uuid AND to_jsonb(query_view_settings)={target}->'settings' AND {current}={intermediate}"
        write('08_rollback_settings',id_,statement)
        write('10_rollback_verify',id_,f"SELECT {lit(id_)}::uuid AS view_id,CASE WHEN {current}={before} THEN 'restored' ELSE 'conflict_or_not_restored' END AS state")
    for fid in folders:
        guard=f"{record('query_view_folders',fid)}={after('folder',fid)} AND NOT EXISTS (SELECT 1 FROM public.query_view_settings WHERE folder_id={lit(fid)}::uuid) AND NOT EXISTS (SELECT 1 FROM public.query_view_folders WHERE parent_id={lit(fid)}::uuid) AND NOT EXISTS (SELECT 1 FROM public.query_view_favorites WHERE kind='folder' AND target_id={lit(fid)}::uuid)"
        write('09_rollback_folders',fid,f"DELETE FROM public.query_view_folders WHERE id={lit(fid)}::uuid AND to_jsonb(query_view_folders)={after('folder',fid)} AND {backup('folder',fid)}='null'::jsonb AND {guard}")
    for fid in folders:
        write('10_rollback_verify','folder_'+fid,f"SELECT {lit(fid)}::uuid AS folder_id,CASE WHEN {record('query_view_folders',fid)} IS NULL THEN 'restored' ELSE 'folder_retained_or_conflict' END AS state")
        write('03_folders_verify',fid,f"SELECT {lit(fid)}::uuid AS folder_id,CASE WHEN {record('query_view_folders',fid)}={after('folder',fid)} THEN 'folder_ready' ELSE 'folder_missing_or_conflict' END AS state")
    manifest={'batch_id':batch,'view_ids':[r['view_id'] for r in approved],'new_folder_ids':list(folders),'statements':{str(f.relative_to(out)):hashlib.sha256(f.read_bytes()).hexdigest() for f in sorted(out.rglob('*.sql'))}}
    (out/'manifest.json').write_text(json.dumps(manifest,ensure_ascii=False,indent=2))

def read_exports(directory):
    result={}
    for name in ('views','businesses','folders','space_business','counts'):
        with (Path(directory)/(name+'.csv')).open(encoding='utf-8-sig',newline='') as f:rows=list(csv.DictReader(f))
        for row in rows:
            for key in ('snapshot','record'):
                if key in row:row[key]=json.loads(row[key])
            for key in ('owner_valid','space_valid'):
                if key in row:row[key]=row[key].lower() in ('true','t','1')
        result[name]=rows
    if len(result['counts'])!=1:raise ValueError('counts export must contain exactly one row')
    for name in ('views','businesses','folders','space_business'):
        if len(result[name])!=int(result['counts'][0][name]):raise ValueError(name+' export truncated or inconsistent; export again in a quiet window')
    return result

def main():
    p=argparse.ArgumentParser(description=__doc__);sub=p.add_subparsers(dest='command',required=True)
    q=sub.add_parser('precheck');q.add_argument('--cutoff');q.add_argument('--out',required=True)
    q=sub.add_parser('plan');q.add_argument('--cutoff',required=True);q.add_argument('--exports',required=True);q.add_argument('--out',required=True)
    q=sub.add_parser('generate');q.add_argument('--cutoff',required=True);q.add_argument('--exports',required=True);q.add_argument('--plan',required=True);q.add_argument('--batch-id',required=True);q.add_argument('--out',required=True)
    args=p.parse_args()
    if args.command=='precheck':
        path=Path(args.out);path.mkdir(parents=True,exist_ok=True)
        for name,sql in export_queries(args.cutoff).items():(path/(name+'.sql')).write_text(sql+'\n')
    else:
        cutoff=datetime.fromisoformat(args.cutoff.replace('Z','+00:00'))
        if cutoff.tzinfo is None:raise ValueError('cutoff must include timezone')
        data=read_exports(args.exports);data['_cutoff']=args.cutoff
        if args.command=='plan':Path(args.out).write_text(json.dumps(make_plan(data),ensure_ascii=False,indent=2))
        else:generate(json.loads(Path(args.plan).read_text()),data,args.batch_id,args.out)

if __name__=='__main__':main()
