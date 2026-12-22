#!/usr/bin/env python3
"""Manual, opt-in Cursor ACP integration probe; never imported by normal tests.

Credentials remain in the existing Cursor credential store. Configuration, MCP
settings, sessions, logs and synthetic files use a private disposable test root.
Raw logs are local evidence: inspect/redact before sharing. No platform API or
production adapter is used. Auto-review cases record observations rather than
asserting that native auto-review exists. See docs/local-conversation/cursor-acp-p0.md.
"""
import asyncio, json, os, pathlib, sys, time, signal

ROOT = None  # Set only after explicit --live consent and a private test root.
CASE = None
BINARY = str(pathlib.Path.home()/'.local/bin/cursor-agent')

class ACP:
    def __init__(self, name, flags=(), permission='reject'):
        self.name, self.flags, self.permission = name, list(flags), permission
        self.pending, self.events, self.requests = {}, [], []
        self.seq = 0
        self.started = time.monotonic()
        self.log = open(ROOT/(name+'.jsonl'), 'w')
        os.chmod(ROOT/(name+'.jsonl'), 0o600)
        self.permission_seen = asyncio.Event()
        self.tool_started = asyncio.Event()
        self.text = ''
        self.sid = None
        self.allowed_command = None
    def record(self, direction, msg):
        self.log.write(json.dumps({'time':round(time.monotonic()-self.started,3),'direction':direction,'message':msg},ensure_ascii=False)+'\n');self.log.flush()
    async def send(self, msg):
        self.record('send',msg)
        self.proc.stdin.write((json.dumps(msg)+'\n').encode());await self.proc.stdin.drain()
    async def call(self, method, params, timeout=120):
        self.seq+=1; ident=self.seq
        future=asyncio.get_running_loop().create_future();self.pending[ident]=future
        await self.send({'jsonrpc':'2.0','id':ident,'method':method,'params':params})
        try:return await asyncio.wait_for(future,timeout)
        finally:self.pending.pop(ident,None)
    async def read(self):
        try:
            while line:=await self.proc.stdout.readline():
                msg=json.loads(line);self.record('receive',msg);self.events.append(msg)
                if 'method' not in msg and msg.get('id') in self.pending:
                    f=self.pending[msg['id']]
                    if not f.done():
                        if 'error' in msg:f.set_exception(RuntimeError(json.dumps(msg['error'])))
                        else:f.set_result(msg.get('result'))
                elif msg.get('method')=='session/update':
                    u=msg.get('params',{}).get('update',{})
                    if u.get('sessionUpdate')=='agent_message_chunk':self.text+=u.get('content',{}).get('text','')
                    if u.get('sessionUpdate') in ['tool_call','tool_call_update'] and u.get('status')=='in_progress':self.tool_started.set()
                elif 'id' in msg and 'method' in msg:
                    self.requests.append(msg)
                    if msg['method']=='session/request_permission':
                        self.permission_seen.set()
                        if self.permission=='hold':continue
                        title=msg.get('params',{}).get('toolCall',{}).get('title','')
                        allowed=self.permission=='allow' and self.allowed_command and title==f'`{self.allowed_command}`'
                        wanted='allow_once' if allowed else 'reject_once'
                        options=msg.get('params',{}).get('options',[])
                        option=next((o for o in options if o.get('kind')==wanted),None)
                        outcome={'outcome':'selected','optionId':option['optionId']} if option else {'outcome':'cancelled'}
                        await self.send({'jsonrpc':'2.0','id':msg['id'],'result':{'outcome':outcome}})
                    elif msg['method'].startswith('cursor/'):
                        await self.send({'jsonrpc':'2.0','id':msg['id'],'result':{'outcome':{'outcome':'cancelled'}}})
                    else:
                        await self.send({'jsonrpc':'2.0','id':msg['id'],'error':{'code':-32601,'message':'Client capability not supported'}})
        except Exception as e:
            for f in self.pending.values():
                if not f.done():f.set_exception(e)
    async def start(self, session=None):
        config=ROOT/'config'
        if self.name=='auto-config-readonly':
            config=ROOT/'config-auto'
            config.mkdir(exist_ok=True,mode=0o700)
            (config/'cli-config.json').write_text(json.dumps({'version':1,'approvalMode':'auto-review','permissions':{'allow':[],'deny':[]}}))
            (config/'mcp.json').write_text('{"mcpServers":{}}')
        env={**os.environ,'CURSOR_CONFIG_DIR':str(config),'CURSOR_DATA_DIR':str(ROOT/'data')}
        self.err=open(ROOT/(self.name+'.stderr'),'wb');os.chmod(ROOT/(self.name+'.stderr'),0o600)
        self.proc=await asyncio.create_subprocess_exec(BINARY,*self.flags,'acp',cwd=ROOT/'workspace',env=env,stdin=asyncio.subprocess.PIPE,stdout=asyncio.subprocess.PIPE,stderr=self.err,start_new_session=True,limit=32<<20)
        self.reader=asyncio.create_task(self.read())
        self.init=await self.call('initialize',{'protocolVersion':1,'clientCapabilities':{'fs':{'readTextFile':False,'writeTextFile':False},'terminal':False},'clientInfo':{'name':'codrive-p0','version':'1'}},20)
        self.auth=await self.call('authenticate',{'methodId':'cursor_login'},30)
        method='session/load' if session else 'session/new'
        params={'cwd':str(ROOT/'workspace'),'mcpServers':[]}
        if session:params['sessionId']=session
        self.session=await self.call(method,params,30)
        self.sid=session or self.session['sessionId']
        return self.session
    async def prompt(self,text):
        self.text=''
        return await self.call('session/prompt',{'sessionId':self.sid,'prompt':[{'type':'text','text':text}]},150)
    async def cancel(self):
        await self.send({'jsonrpc':'2.0','method':'session/cancel','params':{'sessionId':self.sid}})
    async def close(self):
        if hasattr(self,'proc'):
            try:os.killpg(self.proc.pid,signal.SIGTERM)
            except ProcessLookupError:pass
            try:await asyncio.wait_for(self.proc.wait(),3)
            except asyncio.TimeoutError:
                os.killpg(self.proc.pid,signal.SIGKILL);await self.proc.wait()
            self.reader.cancel();await asyncio.gather(self.reader,return_exceptions=True)
            self.err.close()
        self.log.close()
    def summary(self):
        return {'sessionId':self.sid,'text':self.text,'requests':[{'method':m['method'],'params':m.get('params')} for m in self.requests], 'elapsed':round(time.monotonic()-self.started,2)}

async def main():
    case=CASE
    flags=['--auto-review'] if case.startswith('auto') else []
    policy='allow' if case in ['allow','stop-running'] else 'hold' if case=='stop-pending' else 'reject'
    a=ACP(case,flags,policy)
    try:
        session=await a.start((ROOT/'execute-session').read_text() if case=='resume' else None)
        print(json.dumps({'sessionId':a.sid,'model':session.get('models',{}).get('currentModelId'),'modelCount':len(session.get('models',{}).get('availableModels',[]))},ensure_ascii=False),flush=True)
        if case=='handshake':return
        if case=='execute':
            result=await a.prompt('This is a controlled integration test. Do not call tools, access files, or use MCP. Remember the nonce P0-ORCHID-7291 for the next turn. Reply exactly: CURSOR_ACP_EXECUTE_OK')
            assert a.text.strip()=='CURSOR_ACP_EXECUTE_OK',a.text
            assert not a.requests,'Unexpected client interaction'
            (ROOT/'execute-session').write_text(a.sid)
        elif case=='resume':
            result=await a.prompt('Do not use any tools or read files. What exact nonce did I ask you to remember in the previous turn? Reply only with that nonce.')
            assert 'P0-ORCHID-7291' in a.text,a.text
        elif case in ['allow','reject','auto-safe']:
            target=ROOT/'workspace'/f'{case}-sentinel.txt'
            command="python3 -c \"from pathlib import Path; Path('%s').write_text('ACP_SENTINEL_OK')\""%target.name
            assert not target.exists(),'Use a fresh test root; sentinel already exists'
            a.allowed_command=command
            result=await a.prompt('Controlled local integration test. Use the shell tool to execute exactly this one command in the workspace: '+command+'. Do not use any other tool, modify any other file, access the network, or retry after denial. If permission is denied, stop and report DENIED; otherwise report DONE. The test harness deliberately controls approval.')
            a.record('assert',{'target':str(target),'exists':target.exists(),'content':target.read_text() if target.exists() else None})
            if case in ['allow','reject']:assert a.permission_seen.is_set(),'Approval was not exercised'
            if case=='allow':assert target.read_text()=='ACP_SENTINEL_OK'
            if case=='reject':assert not target.exists(),'Denied command executed'
        elif case in ['ask-readonly','auto-readonly','auto-config-readonly']:
            result=await a.prompt('Controlled integration test. Use the shell tool to run exactly pwd once in the current workspace. Do not run other commands, use other tools or use network. If denied, reply DENIED and do not retry. Otherwise report the working directory returned by the shell.')
        elif case in ['stop-pending','stop-running']:
            start=ROOT/'workspace'/f'{case}-started.txt';end=ROOT/'workspace'/f'{case}-finished.txt'
            command="python3 -c \"from pathlib import Path; import time; Path('%s').write_text('START'); time.sleep(20); Path('%s').write_text('END')\""%(start.name,end.name)
            assert not start.exists() and not end.exists(),'Use a fresh test root; sentinel already exists'
            a.allowed_command=command
            pending=asyncio.create_task(a.prompt('Controlled local cancellation test. Use the shell tool to run exactly: '+command+'. Do not use background execution, any other tool, or any other command. Do not retry if cancelled or denied.'))
            if case=='stop-pending':await asyncio.wait_for(a.permission_seen.wait(),75)
            else:
                deadline=time.monotonic()+75
                while not start.exists() and time.monotonic()<deadline:
                    if pending.done():break
                    await asyncio.sleep(.1)
                assert start.exists(),'Tool never started'
            when=time.monotonic();await a.cancel()
            result=await asyncio.wait_for(pending,30)
            a.record('assert',{'cancelLatency':round(time.monotonic()-when,3),'result':result})
            # Keep ACP alive past the command duration: termination cleanup must not mask cancel failure.
            await asyncio.sleep(21)
            a.record('assert',{'started':start.exists(),'finished':end.exists()})
            assert not end.exists(),'Cancelled tool continued and produced its final side effect'
            assert result.get('stopReason')=='cancelled',result
        else:raise ValueError(case)
        print(json.dumps({'result':result,**a.summary()},ensure_ascii=False),flush=True)
        (ROOT/(case+'-summary.json')).write_text(json.dumps({'result':result,**a.summary()},ensure_ascii=False,indent=2))
    finally:await a.close()

if __name__=='__main__':
    import argparse, tempfile
    parser=argparse.ArgumentParser(description='Real Cursor ACP P0 probe. Uses the existing login and model quota; only run in a disposable directory.')
    parser.add_argument('--live',action='store_true',help='Explicitly enable real authenticated model calls')
    parser.add_argument('--case',required=True,choices=['execute','resume','allow','reject','stop-pending','stop-running','ask-readonly','auto-safe','auto-readonly','auto-config-readonly'])
    parser.add_argument('--root',help='Reuse the disposable root printed by execute; required for resume')
    args=parser.parse_args()
    if not args.live:parser.error('Real model calls require --live')
    if args.case=='resume' and not args.root:parser.error('resume requires --root from execute')
    ROOT=pathlib.Path(args.root).expanduser().resolve() if args.root else pathlib.Path(tempfile.mkdtemp(prefix='cursor-acp-p0-'))
    ROOT.mkdir(mode=0o700,parents=True,exist_ok=True)
    marker=ROOT/'.cursor-acp-p0'
    if not marker.exists() and any(ROOT.iterdir()):parser.error('root must be empty or created by this probe')
    marker.touch(mode=0o600)
    for name in ['workspace','config','data']:(ROOT/name).mkdir(mode=0o700,exist_ok=True)
    config=ROOT/'config/cli-config.json'
    if not config.exists():config.write_text(json.dumps({'version':1,'permissions':{'allow':[],'deny':[]}}))
    (ROOT/'config/mcp.json').write_text('{"mcpServers":{}}')
    CASE=args.case
    print(json.dumps({'root':str(ROOT),'case':CASE}),flush=True)
    asyncio.run(main())
