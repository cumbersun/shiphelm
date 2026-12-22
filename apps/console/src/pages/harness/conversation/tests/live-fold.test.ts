import {describe,it,expect} from 'vitest'
import {applyProgress,runMessages} from '../live-fold'
import type {RunView,Progress} from '../types'
describe('native progress and Limen transcript join',()=>{
 it('deduplicates replayed batches and replaces an attempt with its committed message',()=>{
  const run:RunView={id:'run',input:'hello',status:'running'}
  const first:Progress={more:false,events:[{seq:2,entries:[{kind:'start',id:'a'},{kind:'text',id:'a',text:'**hello'}]}]}
  const current=applyProgress(run,first);expect(current.messages?.[0].content).toBe('**hello');expect(applyProgress(current,first)).toEqual(current)
  const next=applyProgress(current,{more:false,events:[{seq:3,entries:[{kind:'text',id:'a',text:'**'},{kind:'message',message:{id:'committed',type:'ai',content:'**hello**'}},{kind:'end',id:'a'}]}]})
  expect(next.messages).toEqual([{id:'committed',type:'ai',content:'**hello**'}]);expect(runMessages(next)[0].type).toBe('human')
 })
 it('keeps independent runs and clears abandoned attempts without claiming completion',()=>{
  const original:RunView={id:'r',input:'q',status:'running'}
  const reduced=applyProgress(original,{more:false,events:[{seq:2,entries:[{kind:'start',id:'a'},{kind:'text',id:'a',text:'partial'},{kind:'end',id:'a'}]}]})
  expect(original.messages).toBeUndefined();expect(reduced.messages).toEqual([]);expect(reduced.status).toBe('running')
 })
})
