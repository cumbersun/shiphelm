/** Retain the original run context, renew authentication at click time, and discard stale downloads. */
export async function downloadTrialArtifact({request,context,id,path,isCurrent,save}:{request:(body:Record<string,unknown>)=>Promise<Response>;context:{threadId:string;expert:string;spaceId:string};id:string;path:string;isCurrent:()=>boolean;save:(blob:Blob,name:string)=>void}){
 if(!isCurrent())return
 const response=await request({...context,id,path})
 const blob=await response.blob()
 if(!isCurrent())return
 save(blob,path.split('/').at(-1)??'artifact')
}
