import {afterEach,expect,it,vi} from 'vitest'
import {entrySpaceId,fetchCodriveSpaces} from '../spaces'
afterEach(()=>vi.unstubAllGlobals())
const a={id:'11111111-1111-4111-8111-111111111111',name:'当前空间'},b={id:'22222222-2222-4222-8222-222222222222',name:'其他空间'}
it('reads every visible-space page through the existing same-origin user session',async()=>{
 const fetcher=vi.fn().mockResolvedValueOnce(Response.json({code:200,data:{list:[a],total:2}})).mockResolvedValueOnce(Response.json({code:200,data:{list:[b],total:2}}))
 vi.stubGlobal('fetch',fetcher)
 expect(await fetchCodriveSpaces(new AbortController().signal)).toEqual([a,b])
 expect(fetcher.mock.calls[1]?.[0]).toBe('/api/spaces?page=2&pageSize=100')
 expect(fetcher.mock.calls[0]?.[1]).toMatchObject({credentials:'same-origin',redirect:'error',headers:{Accept:'application/json'}})
})
it('fails a stalled or unauthorized directory rather than inventing spaces',async()=>{
 vi.stubGlobal('fetch',vi.fn(async()=>Response.json({code:200,data:{list:[a],total:2}})))
 await expect(fetchCodriveSpaces(new AbortController().signal)).rejects.toThrow('SPACE_DIRECTORY_INCOMPLETE')
 vi.stubGlobal('fetch',vi.fn().mockResolvedValue(new Response(null,{status:401})))
 await expect(fetchCodriveSpaces(new AbortController().signal)).rejects.toThrow('SPACE_DIRECTORY_UNAVAILABLE')
})
it('accepts only one well-formed entry selection hint',()=>{
 expect(entrySpaceId('?spaceId='+a.id)).toBe(a.id)
 expect(entrySpaceId('?spaceId='+a.id+'&spaceId='+b.id)).toBe('')
 expect(entrySpaceId('?spaceId=forged')).toBe('')
})
