"""Archery statements execute individually on separate PostgreSQL connections."""
import csv
import importlib.util
import json
import os
from pathlib import Path
import re
import tempfile
import unittest
import uuid

ROOT = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('archery_generator', ROOT/'generate.py')
generator = importlib.util.module_from_spec(spec)
spec.loader.exec_module(generator)

class GeneratorTests(unittest.TestCase):
    def test_business_ast(self):
        leaf={'field':'lead_business','operator':'in','value':['a']}
        self.assertEqual(generator.single_business(leaf), 'a')
        self.assertEqual(generator.single_business({'logic':'and','children':[leaf,{'logic':'and','children':[{'field':'status','operator':'equals','value':'x'}]}]}),'a')
        for node in [dict(leaf,operator='not_in'),dict(leaf,value=['a','b']),{'logic':'or','children':[leaf]}, {'logic':'and','children':[leaf,leaf]}, {'field':'related_projects','operator':'any','value':leaf}, {}]:
            self.assertIsNone(generator.single_business(node))
    def test_count_avoids_misparsed_table_sources(self):
        sql=(ROOT/'count_candidates.sql').read_text()
        self.assertNotRegex(sql,r'(?i)\bLATERAL\b')
        self.assertNotRegex(sql,r'(?i)\bFROM\s+jsonb_')

    def test_unsupported_group_does_not_auto_file(self):
        self.assertIsNone(generator.single_business({'logic':'not','children':[{'field':'lead_business','operator':'equals','value':'a'}]}))

DSN=os.environ.get('QUERY_VIEWS_MIGRATION_TEST_DSN')
@unittest.skipUnless(DSN,'requires isolated *_test PostgreSQL')
class SQLContract(unittest.TestCase):
    def setUp(self):
        old_spec=importlib.util.spec_from_file_location('old_fixture',ROOT.parent/'test_migration.py')
        old=importlib.util.module_from_spec(old_spec);old_spec.loader.exec_module(old)
        self.fixture=old.MigrationContract('test_precheck_and_exact_roundtrip')
        self.fixture.setUp();self.addCleanup(self.fixture.doCleanups)
        self.tmp=tempfile.TemporaryDirectory(prefix='archery-contract-');self.addCleanup(self.tmp.cleanup)
        self.path=Path(self.tmp.name)
        self.exported={}
        for name,sql in generator.export_queries('2026-10-30T00:00:00+08:00').items():
            self.exported[name]=self.fixture.query(sql.rstrip(';'))
        self.plan=generator.make_plan(self.exported)
        for row in self.plan:
            if row['action']!='skip':row['approved']=True;row['approve_public']=True
        self.batch=str(uuid.uuid4())
        generator.generate(self.plan,self.exported,self.batch,self.path)
    def execute(self,stage):
        for file in sorted((self.path/stage).glob('*.sql')):
            self.fixture.psql(file.read_text())
    def assert_states(self,stage,allowed):
        for file in sorted((self.path/stage).glob('*.sql')):
            output=self.fixture.psql(file.read_text())
            self.assertIn(output.split('|')[-1],allowed,(file,output))
    def test_csv_exports_and_incomplete_export_rejection(self):
        exports=self.path/'exports';exports.mkdir()
        for name,rows in self.exported.items():
            with (exports/(name+'.csv')).open('w',newline='') as f:
                fields=list(rows[0]) if rows else ['record']
                writer=csv.DictWriter(f,fieldnames=fields);writer.writeheader()
                for row in rows:writer.writerow({k:json.dumps(v) if isinstance(v,(dict,list)) else v for k,v in row.items()})
        loaded=generator.read_exports(exports)
        self.assertEqual(generator.make_plan(loaded),generator.make_plan(self.exported))
        with (exports/'businesses.csv').open('w') as f:f.write('record\n')
        with self.assertRaises(ValueError):generator.read_exports(exports)
    def test_stale_backup_and_unapproved_public_are_blocked(self):
        blocked=json.loads(json.dumps(self.plan))
        for row in blocked:row['approve_public']=False
        with self.assertRaises(ValueError):generator.generate(blocked,self.exported,str(uuid.uuid4()),self.path/'blocked')
        id_=self.fixture.ids['space']
        self.fixture.psql(f"UPDATE query_views SET name='edited before backup' WHERE id='{id_}'")
        self.execute('01_backup_ddl');self.execute('02_backup');self.execute('03_folders');self.execute('04_settings');self.execute('05_visibility')
        row=self.fixture.query(f"SELECT visibility,name FROM query_views WHERE id='{id_}'")[0]
        self.assertEqual(row,{'visibility':'custom','name':'edited before backup'})
        state=self.fixture.psql((self.path/'06_verify'/(id_+'.sql')).read_text())
        self.assertTrue(state.endswith('|backup_missing'),state)

    def test_independent_statements_and_roundtrip(self):
        before=self.fixture.snapshot()
        for file in self.path.rglob('*.sql'):
            sql=file.read_text()
            self.assertNotRegex(sql,r'(?im)^\s*(?:\\|BEGIN\b|COMMIT\b|DO\b|WITH\b|SET\b|LOCK\b|CREATE\s+(?:TEMP|SCHEMA)|REVOKE\b)')
        self.execute('01_backup_ddl');self.execute('02_backup')
        self.assert_states('02_backup_verify',{'backup_ready'})
        self.assertEqual(before,self.fixture.snapshot())
        self.execute('03_folders');self.assert_states('03_folders_verify',{'folder_ready'})
        self.execute('04_settings');self.assert_states('04_settings_verify',{'settings_ready','migrated'})
        self.execute('05_visibility');self.assert_states('06_verify',{'migrated'})
        after=self.fixture.snapshot()
        for name in ('query_view_members','view_spaces','query_view_quick_filters'):self.assertEqual(before[name],after[name])
        for v in after['query_views']:
            if v['name'] not in ('new','filed'):self.assertEqual(v['visibility'],'all' if v['scope']=='space' else 'custom')
        # Re-execution must preserve both business data and the original backup.
        self.execute('02_backup');self.execute('03_folders');self.execute('04_settings');self.execute('05_visibility')
        self.assertEqual(after,self.fixture.snapshot())
        self.execute('06_verify')
        self.execute('07_rollback_visibility');self.execute('08_rollback_settings');self.execute('09_rollback_folders')
        self.assertEqual(before,self.fixture.snapshot())
        self.assert_states('10_rollback_verify',{'restored'})
    def test_both_colliding_business_names_remain_unfiled(self):
        b1=next(r['record'] for r in self.exported['businesses'] if r['record']['id']==self.fixture.child)
        duplicate=dict(b1,id=str(uuid.uuid4()))
        self.exported['businesses'].append({'record':duplicate})
        if not duplicate.get('parent_id'):
            self.exported['space_business'].append({'record':{'space_id':self.fixture.space,'business_id':duplicate['id'],'deleted_at':None}})
        extra=json.loads(json.dumps(self.exported['views'][0]))
        extra['snapshot']['view']['id']=str(uuid.uuid4())
        extra['snapshot']['view']['filter']={'field':'lead_business','operator':'equals','value':duplicate['id']}
        extra['snapshot']['settings']=None
        self.exported['views'].append(extra)
        rows=generator.make_plan(self.exported)
        collisions=[r for r in rows if r['business_id'] in (b1['id'],duplicate['id']) and r['reason']!='already_filed']
        self.assertTrue(collisions)
        self.assertTrue(all(r['action']=='unfiled' for r in collisions),collisions)

    def test_count_works_without_new_management_tables(self):
        sql=(ROOT/'count_candidates.sql').read_text()
        self.assertNotIn('query_view_settings',sql)
        self.assertNotIn('query_view_folders',sql)
        result=self.fixture.psql('BEGIN; DROP TABLE public.query_view_settings; DROP TABLE public.query_view_folders; '+sql+' ROLLBACK;')
        self.assertTrue(result)

    def test_count_nested_groups_and_ambiguous_filters(self):
        sql=(ROOT/'count_candidates.sql').read_text().strip().rstrip(';')
        lead={'field':'lead_business','operator':'in','value':[self.fixture.child]}
        for node,want in [
            (lead,1),
            ({'logic':'and','children':[lead,{'logic':'AND','children':[{'field':'status','operator':'equals','value':'open'}]}]},1),
            ({'logic':'or','children':[lead]},0),
            ({'children':[lead]},0),
            ({'logic':None,'children':[lead]},0),
            ({'logic':'and','children':[lead,lead]},0),
            ({'field':'related_projects','operator':'any','value':lead},0),
            (dict(lead,value=[self.fixture.biz,self.fixture.child]),0),
            (dict(lead,operator='not_in'),0),
        ]:
            self.fixture.psql("UPDATE query_views SET filter='{}'::jsonb")
            payload=json.dumps(node).replace("'","''")
            self.fixture.psql(f"UPDATE query_views SET filter='{payload}'::jsonb WHERE id='{self.fixture.ids['space']}'")
            actual=self.fixture.query(sql)[0]
            self.assertEqual(actual['auto_filing_candidates'],want,(node,actual))

    def test_partial_failure_and_concurrent_changes(self):
        self.execute('01_backup_ddl');self.execute('02_backup');self.execute('03_folders')
        before=self.fixture.snapshot()
        self.execute('04_settings')  # Simulate stopping before visibility, then roll back.
        self.execute('07_rollback_visibility');self.execute('08_rollback_settings');self.execute('09_rollback_folders')
        self.assertEqual(before['query_views'],self.fixture.snapshot()['query_views'])
        self.assertEqual(before['query_view_settings'],self.fixture.snapshot()['query_view_settings'])
        self.execute('03_folders');self.execute('04_settings');self.execute('05_visibility')
        id_=self.fixture.ids['space']
        self.fixture.psql(f"UPDATE query_views SET name='user changed' WHERE id='{id_}'")
        modified=self.fixture.snapshot()
        self.execute('07_rollback_visibility');self.execute('08_rollback_settings')
        actual=next(v for v in self.fixture.snapshot()['query_views'] if v['id']==id_)
        expected=next(v for v in modified['query_views'] if v['id']==id_)
        self.assertEqual(actual,expected)

if __name__=='__main__':unittest.main(verbosity=2)
