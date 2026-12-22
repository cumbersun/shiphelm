import { test } from 'node:test';
import assert from 'node:assert/strict';
import { ConversationSession, type ConversationAPI, type Socket } from './session.ts';
import { createSessionRecovery } from './sessionRecovery.ts';
function memory() { const values = new Map<string,string>(); return { getItem: (key: string) => values.get(key) ?? null, setItem: (key: string, value: string) => { values.set(key,value); } }; }
const completed = { id:'run', status:'completed', persisted_through_seq:0 };
const api = (): ConversationAPI => ({ messages:async()=>[], runs:async()=>[], events:async()=>[], run:async()=>completed, send:async()=>({run:completed}) });
const noSocket = () => { throw Error('unexpected socket'); };
test('lost responses keep request identity across navigation and confirmation permits an intentional repeat', async () => {
    const storage=memory(), accepted=new Set<string>(), ids:string[]=[];let lose=true;
    const service={...api(),send:async(_id:string,_content:string,id:string)=>{ids.push(id);accepted.add(id);if(lose)throw Error('response lost');return {run:completed};}};
    const make=()=>new ConversationSession('conversation',service,noSocket,()=>{},undefined,createSessionRecovery('account:task:conversation',storage));
    const first=make();await first.send('change file');await first.send('change file');first.close();
    const restored=make();await restored.send('change file');assert.equal(accepted.size,1);lose=false;assert.equal(await restored.send('change file'),true);
    assert.equal(new Set(ids).size,1);await restored.send('change file');assert.equal(accepted.size,2);restored.close();
});
test('unresolved identities survive edits without leaking between accounts', () => {
    const storage=memory(), a=createSessionRecovery('account-a',storage)!, b=createSessionRecovery('account-b',storage)!;
    const id=a.requestID('original');a.requestID('edited');assert.equal(createSessionRecovery('account-a',storage)!.requestID('original'),id);assert.notEqual(b.requestID('original'),id);
});
test('browser persistence failure prevents an unrepeatable send', async () => {
    let sent=false;const recovery=createSessionRecovery('account',{getItem:()=>null,setItem:()=>{throw Error('storage unavailable')}});
    const session=new ConversationSession('c',{...api(),send:async()=>{sent=true;return {run:completed}}},noSocket,()=>{},undefined,recovery);
    assert.equal(await session.send('message'),false);assert.equal(sent,false);session.close();
});
test('a hanging platform pause cannot delay local stop; pause intent survives remount', async () => {
    const storage=memory();const active={...completed,status:'running'};const sockets:Socket[]=[];const connect=()=>{const socket:Socket={onopen:null,onmessage:null,onclose:null,onerror:null,send(){},close(){}};sockets.push(socket);return socket;};
    let resolvePause!:()=>void;const service={...api(),runs:async()=>[active],run:async()=>active,pause:()=>new Promise<void>(resolve=>{resolvePause=resolve})};
    const recovery=createSessionRecovery('account:conversation',storage)!;
    const first=new ConversationSession('c',service,connect,()=>{},undefined,recovery);await first.load();await first.stop();
    assert.equal(sockets.length,2);let frame:any;sockets[1].send=(data)=>{frame=JSON.parse(data)};sockets[1].onopen?.();assert.equal(frame.type,'run.stop');assert.equal(recovery.pausePending(),true);first.close();
    let pauses=0;const restored=new ConversationSession('c',{...api(),pause:async()=>{pauses++}},noSocket,()=>{},undefined,createSessionRecovery('account:conversation',storage));await restored.load();await Promise.resolve();assert.equal(pauses,1);assert.equal(recovery.pausePending(),false);resolvePause();restored.close();
});

test('pending send lookup is read-only, exact and restored across navigation', async () => {
    const storage = memory();
    const selection = { expected_workflow_input_revision: 1, expected_workflow_step_version: 2 };
    const service = { ...api(), send: async () => { throw Error('response lost'); } };
    const make = () => new ConversationSession('c', service, noSocket, () => {}, undefined, createSessionRecovery('scope', storage));
    const first = make();
    assert.equal(first.hasPendingSend('message', selection), false);
    assert.equal(storage.getItem('scope'), null);
    await first.send('message', selection);
    assert.equal(first.hasPendingSend('message', selection), true);
    first.close();
    const restored = make();
    assert.equal(restored.hasPendingSend('message', selection), true);
    assert.equal(restored.hasPendingSend('edited', selection), false);
    assert.equal(restored.hasPendingSend('message', { ...selection, expected_workflow_step_version: 3 }), false);
    restored.close();
});
test('definite send rejection releases identity while a timeout preserves it', async () => {
    for (const status of [409, 422, 408, 503]) {
        const storage = memory();
        const session = new ConversationSession('c', { ...api(), send: async () => { throw Object.assign(Error('failed'), { httpStatus: status }); } }, noSocket, () => {}, undefined, createSessionRecovery('scope', storage));
        assert.equal(await session.send('message'), false);
        assert.equal(session.hasPendingSend('message'), status === 408 || status === 503);
        session.close();
    }
});
