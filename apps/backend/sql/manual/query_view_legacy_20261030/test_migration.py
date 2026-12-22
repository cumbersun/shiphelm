"""Real psql contract tests. Requires an explicitly supplied disposable *_test database."""
import csv
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
import uuid

ROOT = Path(__file__).resolve().parent
PSQL = os.environ.get('PSQL', '/opt/homebrew/opt/postgresql@17/bin/psql')
DSN = os.environ.get('QUERY_VIEWS_MIGRATION_TEST_DSN')
CUTOFF = '2026-10-30T00:00:00+08:00'

def literal(value):
    return "'" + str(value).replace("'", "''") + "'"

@unittest.skipUnless(DSN, 'requires QUERY_VIEWS_MIGRATION_TEST_DSN')
class MigrationContract(unittest.TestCase):
    def psql(self, sql=None, script=None, success=True):
        args = [PSQL, '-X', '-q', '-t', '-A', '-v', 'ON_ERROR_STOP=1', '-d', DSN,
                '-v', 'cutoff='+CUTOFF, '-v', 'batch_id='+self.batch]
        args += ['-f', str(ROOT/script)] if script else ['-c', sql]
        result = subprocess.run(args, cwd=self.work.name, text=True, capture_output=True)
        if success:
            self.assertEqual(result.returncode, 0, result.stderr[-5000:])
        else:
            self.assertNotEqual(result.returncode, 0, result.stdout[-1000:])
        return result.stdout.strip()

    def query(self, sql):
        return json.loads(self.psql('SELECT COALESCE(jsonb_agg(x),\'[]\'::jsonb) FROM ('+sql+') x'))

    def setUp(self):
        self.batch = str(uuid.uuid4())
        self.work = tempfile.TemporaryDirectory(prefix='query-view-migration-test-')
        self.addCleanup(self.work.cleanup)
        database = self.psql('SELECT current_database()')
        self.assertTrue(database.endswith('_test'), 'refusing non-test database')
        self.psql('DROP SCHEMA IF EXISTS query_view_migration CASCADE; DROP SCHEMA public CASCADE; CREATE SCHEMA public;')
        backend = ROOT.parents[2]
        self.psql((backend/'internal/queryviews/testdata/fixture.sql').read_text())
        for file in ['add_query_view_management.sql', 'add_query_view_folder_scopes.sql']:
            self.psql((backend/'sql/migrations'/file).read_text())
        self.owner,self.editor,self.reader,self.space,self.other,self.biz,self.child,self.existing = [str(uuid.uuid4()) for _ in range(8)]
        self.psql(f"INSERT INTO users VALUES({literal(self.owner)}),({literal(self.editor)}),({literal(self.reader)}); INSERT INTO spaces VALUES({literal(self.space)}),({literal(self.other)}); INSERT INTO business(id,name,status) VALUES({literal(self.biz)},'研发','ACTIVE'); INSERT INTO business(id,name,status,parent_id) VALUES({literal(self.child)},'支付','ACTIVE',{literal(self.biz)}); INSERT INTO space_business(space_id,business_id) VALUES({literal(self.space)},{literal(self.biz)}); INSERT INTO query_view_folders(id,space_id,business_id,name) VALUES({literal(self.existing)},{literal(self.space)},{literal(self.biz)},'已有目录');")
        lead = {'field':'lead_business','operator':'in','value':[self.child]}
        self.ids = {}
        for name,scope,filter_ in [
            ('space','space',lead), ('personal','personal',lead),
            ('and','space',{'logic':'and','children':[lead,{'field':'status','operator':'equals','value':'open'}]}),
            ('or','personal',{'logic':'or','children':[lead,{'field':'status','operator':'equals','value':'open'}]}),
            ('multi','space',dict(lead,value=[self.biz,self.child])),
            ('negative','space',dict(lead,operator='not_in')),
            ('duplicate','space',{'logic':'and','children':[lead,lead]}),
            ('none','personal',{}), ('reuse','space',dict(lead,value=[self.biz])),
            ('filed','space',lead), ('new','space',lead)]:
            id_ = str(uuid.uuid4()); self.ids[name]=id_
            self.psql(f"INSERT INTO query_views(id,name,entity,scope,visibility,space_id,filter,group_by,sort,columns,page_size,created_by,created_at,updated_at) VALUES({literal(id_)},{literal(name)},'requirement',{literal(scope)},{literal('private' if scope=='personal' else 'custom')},{literal(self.space)},{literal(json.dumps(filter_))}::jsonb,'[]','[]','[\"summary\"]',20,{literal(self.owner)},{literal('2026-10-31' if name=='new' else '2026-10-01')},'2026-10-02'); INSERT INTO query_view_members(id,view_id,user_id,permission) VALUES('{uuid.uuid4()}',{literal(id_)},{literal(self.editor)},'write'),('{uuid.uuid4()}',{literal(id_)},{literal(self.reader)},'read'); INSERT INTO view_spaces(view_id,space_id) VALUES({literal(id_)},{literal(self.space)});")
            if name in ('personal','filed'):
                settings={'sourceSpaceIds':[self.other], 'readBusinessIds':[self.biz], 'color':'priority','folderId':self.existing if name=='filed' else ''}
                self.psql(f"INSERT INTO query_view_settings(view_id,folder_id,settings,revision) VALUES({literal(id_)},{literal(self.existing) if name=='filed' else 'NULL'},{literal(json.dumps(settings))}::jsonb,7)")

    def snapshot(self):
        return {t:self.query('SELECT * FROM public.'+t+' ORDER BY '+key) for t,key in [
            ('query_views','id'),('query_view_settings','view_id'),('query_view_members','id'),
            ('view_spaces','view_id,space_id'),('query_view_quick_filters','id'),('query_view_folders','id')]}

    def precheck(self):
        self.psql(script='precheck.sql')
        path=Path(self.work.name)/'reviewed-plan.csv'
        with path.open() as f: rows=list(csv.DictReader(f))
        return path,rows

    def approve(self, public=True):
        path,rows=self.precheck()
        for r in rows:
            r['approved']='true' if r['action']!='skip' else 'false'
            r['approve_public']='true' if public else 'false'
        with path.open('w',newline='') as f:
            writer=csv.DictWriter(f,fieldnames=rows[0].keys());writer.writeheader();writer.writerows(rows)
        return rows

    def test_precheck_and_exact_roundtrip(self):
        before=self.snapshot();_,rows=self.precheck()
        self.assertEqual(self.snapshot(),before)
        self.psql(script='migrate.sql',success=False);self.assertEqual(self.snapshot(),before)
        by_name={r['view_name']:r for r in rows}
        self.assertNotIn('new',by_name)
        for name in ['space','personal','and','reuse']:
            self.assertEqual(by_name[name]['action'],'auto_folder',by_name[name])
        for name in ['or','multi','negative','duplicate','none']:
            self.assertEqual(by_name[name]['action'],'unfiled',by_name[name])
        self.assertEqual(by_name['filed']['action'],'skip')
        self.assertTrue(all(r['approved']=='f' for r in rows))
        self.approve();self.psql(script='migrate.sql');self.psql(script='verify.sql')
        after=self.snapshot()
        for t in ['query_view_members','view_spaces','query_view_quick_filters']:
            self.assertEqual(before[t],after[t],t)
        settings={s['view_id']:s for s in after['query_view_settings']}
        for v in after['query_views']:
            old=next(x for x in before['query_views'] if x['id']==v['id'])
            for key in old.keys()-{'visibility','updated_at'}: self.assertEqual(old[key],v[key],key)
            if v['name'] not in ('new','filed'):
                self.assertEqual(v['visibility'],'custom' if v['scope']=='personal' else 'all')
        personal=settings[self.ids['personal']]
        self.assertEqual(personal['settings']['sourceSpaceIds'],[self.other])
        self.assertEqual(personal['settings']['readBusinessIds'],[self.biz])
        self.assertEqual(personal['revision'],8)
        self.assertEqual(len(after['query_view_folders']),2)
        self.psql(script='rollback.sql')
        self.assertEqual(self.snapshot(),before)
        self.psql(script='rollback.sql',success=False)

    def test_folder_conflicts_and_invalid_business(self):
        conflict=str(uuid.uuid4())
        self.psql(f"INSERT INTO business(id,name,parent_id,status) VALUES({literal(conflict)},'支付',{literal(self.biz)},'ACTIVE')")
        lead={'field':'lead_business','operator':'equals','value':conflict}
        self.psql(f"UPDATE query_views SET filter={literal(json.dumps(lead))}::jsonb WHERE id={literal(self.ids['reuse'])}")
        _,rows=self.precheck(); by_name={r['view_name']:r for r in rows}
        self.assertEqual(by_name['space']['reason'],'folder_name_conflict')
        self.assertEqual(by_name['reuse']['reason'],'folder_name_conflict')
        self.psql(f"UPDATE business SET deleted_at=now() WHERE id={literal(self.child)}")
        _,rows=self.precheck(); by_name={r['view_name']:r for r in rows}
        self.assertEqual(by_name['space']['reason'],'invalid_business')

    def test_rollback_protects_folder_adoption(self):
        self.approve(); self.psql(script='migrate.sql')
        folders=self.query(f"SELECT folder_id FROM query_view_migration.folders WHERE batch_id={literal(self.batch)}")
        folder=folders[0]['folder_id']
        self.psql(f"INSERT INTO query_view_favorites(user_id,kind,target_id) VALUES({literal(self.owner)},'folder',{literal(folder)})")
        before=self.snapshot(); self.psql(script='rollback.sql',success=False);self.assertEqual(self.snapshot(),before)
        self.psql(f"DELETE FROM query_view_favorites WHERE target_id={literal(folder)}")
        self.psql(script='rollback.sql')

    def test_approval_staleness_and_rollback_conflicts(self):
        self.approve(public=False)
        before=self.snapshot();self.psql(script='migrate.sql',success=False);self.assertEqual(self.snapshot(),before)
        self.approve()
        self.psql(f"UPDATE query_views SET name='changed since review' WHERE id={literal(self.ids['space'])}")
        before=self.snapshot();self.psql(script='migrate.sql',success=False);self.assertEqual(self.snapshot(),before)
        self.approve();self.psql(script='migrate.sql')
        before=self.snapshot();self.psql(script='migrate.sql',success=False);self.assertEqual(self.snapshot(),before)
        self.psql(f"UPDATE query_views SET name='changed after migration' WHERE id={literal(self.ids['personal'])}")
        before=self.snapshot();self.psql(script='rollback.sql',success=False);self.assertEqual(self.snapshot(),before)

if __name__=='__main__': unittest.main(verbosity=2)
