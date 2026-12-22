import {beforeEach,expect,test,vi} from 'vitest';
import {fireEvent,render,screen,waitFor} from '@testing-library/react';
import {QueryClient,QueryClientProvider} from '@tanstack/react-query';
const api=vi.hoisted(()=>({capabilities:vi.fn(),diagnostics:vi.fn(),missed:vi.fn()}));
vi.mock('@/api/productAcceptanceReviewApi',()=>({getAcceptanceManagementCapabilities:api.capabilities,getAcceptanceDiagnostics:api.diagnostics,getAcceptanceMissedSchedules:api.missed}));
import {AcceptanceManagementEntry} from './AcceptanceManagementEntry';
function mount(){const client=new QueryClient({defaultOptions:{queries:{retry:false}}});render(<QueryClientProvider client={client}><AcceptanceManagementEntry userId="manager"/></QueryClientProvider>);}
beforeEach(()=>{vi.clearAllMocks();api.capabilities.mockResolvedValue({canManage:true,canTest:true});api.diagnostics.mockResolvedValue({entries:[],hasMore:false});});
test('管理员仍可管理和复验，但不展示或请求已退役的漏跑登记',async()=>{
 mount();fireEvent.click(await screen.findByRole('button',{name:'产品验收复核管理'}));
 await screen.findByText('暂无待处理异常');
 expect(screen.getByRole('button',{name:'人工新增'})).toBeTruthy();
 expect(screen.getByRole('button',{name:'验收测试台'})).toBeTruthy();
 expect(screen.queryByRole('button',{name:'漏跑处置'})).toBeNull();
 expect(api.missed).not.toHaveBeenCalled();
});
test('需求PMO保留管理能力，不额外获得测试权限',async()=>{
 api.capabilities.mockResolvedValue({canManage:true,canTest:false});mount();
 fireEvent.click(await screen.findByRole('button',{name:'产品验收复核管理'}));await screen.findByText('暂无待处理异常');
 expect(screen.queryByRole('button',{name:'验收测试台'})).toBeNull();expect(api.missed).not.toHaveBeenCalled();
});
test('普通用户仍不展示管理入口，也不读取管理数据',async()=>{
 api.capabilities.mockResolvedValue({canManage:false,canTest:false});mount();
 await waitFor(()=>expect(api.capabilities).toHaveBeenCalled());
 expect(screen.queryByRole('button',{name:'产品验收复核管理'})).toBeNull();
 expect(api.diagnostics).not.toHaveBeenCalled();expect(api.missed).not.toHaveBeenCalled();
});
