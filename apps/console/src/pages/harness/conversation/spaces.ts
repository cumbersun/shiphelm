import type {Space} from './types'

/** Read the same authenticated, permission-filtered directory as Codrive's sidebar. */
export async function fetchCodriveSpaces(signal:AbortSignal):Promise<Space[]> {
 const spaces=new Map<string,Space>()
 for(let page=1;page<=100;page++){
  const response=await fetch(`/api/spaces?page=${page}&pageSize=100`,{credentials:'same-origin',redirect:'error',signal:AbortSignal.any([signal,AbortSignal.timeout(10000)]),headers:{Accept:'application/json'}})
  if(!response.ok)throw new Error('SPACE_DIRECTORY_UNAVAILABLE')
  const result=await response.json(),data=result?.data
  if(result?.code!==200||!Array.isArray(data?.list)||!Number.isSafeInteger(data.total)||data.total<0)throw new Error('SPACE_DIRECTORY_INVALID')
  const before=spaces.size
  for(const row of data.list){
   if(typeof row?.id!=='string'||!uuid(row.id)||typeof row.name!=='string'||!row.name.trim())throw new Error('SPACE_DIRECTORY_INVALID')
   spaces.set(row.id,{id:row.id,name:row.name})
  }
  if(spaces.size>=data.total)return [...spaces.values()]
  if(spaces.size===before)throw new Error('SPACE_DIRECTORY_INCOMPLETE')
 }
 throw new Error('SPACE_DIRECTORY_LIMIT')
}
const uuid=(value:string)=>/^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$/i.test(value)

/** Entry context is a selection hint; membership is checked against the live directory. */
export function entrySpaceId(search:string):string {
 const values=new URLSearchParams(search).getAll('spaceId')
 return values.length===1&&uuid(values[0]!)?values[0]!:''
}
