import type {Message,Progress,RunView} from './types'
/** Fold only unseen queue batches. Final persisted messages replace transient attempts atomically. */
export function applyProgress(run:RunView,progress:Progress):RunView{
 let messages=run.messages??[],cursor=run.cursor??0
 for(const batch of progress.events){
  if(!Number.isSafeInteger(batch.seq)||batch.seq<=cursor)continue
  for(const entry of batch.entries){
   if(entry.kind==='start')messages=[...messages,{id:`live:${entry.id}`,type:'ai',content:''}]
   else if(entry.kind==='text')messages=messages.map(m=>m.id===`live:${entry.id}`?{...m,content:String(m.content??'')+(entry.text??'')}:m)
   else if(entry.kind==='end')messages=messages.filter(m=>m.id!==`live:${entry.id}`)
   else if(entry.kind==='message'){
    const message=entry.message
    messages=[...messages.filter(m=>m.id!==message.id),message]
   }
  }
  cursor=batch.seq
 }
 return {...run,messages,cursor}
}
/** The same original Human → AI/tool transcript feeds both trial and draft presentation. */
export function runMessages(run:RunView):Message[]{
 return [{id:`human:${run.id}`,type:'human',content:run.input},...(run.messages?.length?run.messages:run.text?[{id:`answer:${run.id}`,type:'ai' as const,content:run.text}]:[])]
}
