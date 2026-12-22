import test from 'node:test';
import assert from 'node:assert/strict';
import { connectGateway } from './gateway-connection.ts';
test('desktop reuses running Web service without installing or restarting',async()=>{
 await connectGateway({probe:async()=>true,install:async()=>{throw Error('must not install')},start:async()=>{throw Error('must not restart')}});
});
test('concurrent installer started service is reused',async()=>{
 let n=0;await connectGateway({probe:async()=>++n>1,install:async()=>'/gateway',start:async()=>{throw Error('must not restart')}});
});
test('starts installed service once and verifies result',async()=>{
 let ready=false,starts=0;
 await connectGateway({probe:async()=>ready,install:async()=>'/gateway',start:async()=>{ready=true;starts++}});assert.equal(starts,1);
});
test('failed startup is not reported ready',async()=>{
 await assert.rejects(connectGateway({probe:async()=>false,install:async()=>'/gateway',start:async()=>{}}),/尚未连接/);
});
