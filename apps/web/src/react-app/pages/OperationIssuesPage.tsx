import {operationFailureFacts} from '@/approved-ui/operation-failure-facts.mjs';
import {useSyncExternalStore} from 'react';
import {Button} from '@/components/ui/button';
import {DetailFields,PageContainer,PageSection} from '@/components/patterns';
import {ChoiceSelect} from '../controls';
import {useWorkspace} from '../page';
import DiagnosticRecordView from '../shared/DiagnosticRecordView';
import {operationIssues,operationIssueForSource,operationIssueReturnTo,subscribeOperationIssues,dismissOperationIssue} from '@/approved-ui/operation-issue-store.mjs';
import {notificationPath} from '@/approved-ui/presentation.mjs';
import {formatChineseInstant as userInstant} from '@/lib/instant';
const empty:readonly unknown[]=[];
export default function OperationIssuesPage({route}:{route:any}){
 const w=useWorkspace(),owner=w.state.session?.actorId,records=useSyncExternalStore(subscribeOperationIssues,()=>operationIssues(owner),()=>empty);
 const hasSource=route.query.has('returnTo');
 const returnTo=notificationPath(route.query.get('returnTo')),back=returnTo||'/diag';
 const record:any=route.query.has('record')?records.find((item:any)=>item.id===route.query.get('record')):hasSource?operationIssueForSource(owner,returnTo):records.length===1?records[0]:null;
 const selectRecord=(id:string)=>{const query=new URLSearchParams(route.query);query.set('record',id);w.navigatePath('/diag/recovery?'+query.toString());};
 const failure=operationFailureFacts(record?.data?.failure??record?.data);
 const task=record?.data?.task_id,request=record?.data?.request_id,correlation=record?.data?.correlation_id;
 const taskSource=notificationPath(operationIssueReturnTo(record,returnTo));
 const taskHref=task?'#/diag/task/'+encodeURIComponent(task)+(taskSource?'?'+new URLSearchParams({returnTo:'#'+taskSource}):''):'';
 return <PageContainer width="wide" eyebrow="诊断与任务" title="操作排查记录" description="仅保留当前浏览器会话中已取得的快照；刷新或切换账号会清除快照。关闭排查记录不会取消任务、解除原提交或删除草稿。" actions={<Button asChild variant="outline"><a href={'#'+back}>{returnTo?'返回来源页面':'返回诊断与任务'}</a></Button>}>
  {records.length>0&&<PageSection title="选择本次需要核对的记录"><ChoiceSelect aria-label="操作排查记录" value={record?.id||''} onChange={(event:any)=>selectRecord(event.target.value)}><option value="" disabled>请选择排查记录</option>{records.map((item:any)=><option key={item.id} value={item.id}>{item.title} · {userInstant(item.createdAt)}</option>)}</ChoiceSelect>{record&&<><p>快照记录于 {userInstant(record.createdAt)}，实际状态请返回来源重新读取。</p><div className="ui-actions"><Button asChild variant="outline"><a href={'#'+(taskSource||'/library')}>返回这项操作</a></Button>{taskHref&&<Button asChild variant="outline"><a href={taskHref}>查看原任务与恢复</a></Button>}{request&&<Button asChild variant="outline"><a href={'#/diag/request/'+encodeURIComponent(request)}>读取原请求实际状态</a></Button>}{correlation&&<Button asChild variant="outline"><a href={'#/diag/turns?correlationId='+encodeURIComponent(correlation)}>读取本次运行记录</a></Button>}<Button variant="ghost" onClick={()=>dismissOperationIssue(owner,record.id)}>关闭此排查记录</Button></div></>}</PageSection>}
  {!record?<p role="status">{!records.length?'当前没有临时排查记录，原业务记录仍保留。':route.query.has('record')?'这份排查记录暂不可用，请选择需要核对的记录。':hasSource?'当前来源没有匹配的排查记录，请选择需要核对的记录。':'请选择需要核对的操作记录。'}</p>:<>
   {failure.facts.length>0&&<PageSection title="失败诊断"><DetailFields items={failure.facts}/>{failure.networkFailure&&<p role="note">浏览器未收到 HTTP 响应，无法提供服务端状态码。</p>}{failure.timeout&&<p role="note">{failure.hasServerResponse?'已收到 HTTP 响应头，本机等待完整回执超时。':'本机等待回执超时，没有收到服务端响应。'}</p>}{record.kind==='world-event'&&!failure.hasServerResponse&&!failure.hasTracking&&<p role="note">该业务记录未包含追踪标识。</p>}{failure.hasServerResponse&&!failure.hasTracking&&<p role="note" className="text-sm text-muted-foreground">服务端响应未包含追踪标识；原始记录保留了本次收到的错误数据。</p>}</PageSection>}
   <DiagnosticRecordView key={record.id} record={record.data}/>
  </>}
 </PageContainer>;
}
