import {operationFailureFacts} from '@/approved-ui/operation-failure-facts.mjs';
import {useState,useSyncExternalStore} from 'react';
import {Button} from '@/components/ui/button';
import {DetailFields,PageContainer,PageSection} from '@/components/patterns';
import {ChoiceSelect} from '../controls';
import {useWorkspace} from '../page';
import DiagnosticRecordView from '../shared/DiagnosticRecordView';
import {operationIssues,subscribeOperationIssues,dismissOperationIssue} from '@/approved-ui/operation-issue-store.mjs';
import {notificationPath} from '@/approved-ui/presentation.mjs';
import {userInstant} from '@/v3/presentation-time.mjs';
const empty:readonly unknown[]=[];
export default function OperationIssuesPage({route}:{route:any}){
 const w=useWorkspace(),owner=w.state.session?.actorId,records=useSyncExternalStore(subscribeOperationIssues,()=>operationIssues(owner),()=>empty),[selected,setSelected]=useState('');
 const record:any=records.find((item:any)=>item.id===selected)||records.at(-1),back=notificationPath(route.query.get('returnTo'))||'/diag';
 const failure=operationFailureFacts(record?.data?.failure??record?.data);
 const task=record?.data?.task_id,request=record?.data?.request_id,correlation=record?.data?.correlation_id;
 return <PageContainer width="wide" eyebrow="诊断与任务" title="操作排查记录" description="仅保留当前浏览器会话中已取得的快照；刷新或切换账号会清除快照。关闭排查记录不会取消任务、解除原提交或删除草稿。" actions={<Button asChild variant="outline"><a href={'#'+back}>返回来源页面</a></Button>}>
  {!record?<p role="status">当前没有临时排查记录，原业务记录仍保留。</p>:<>
   <PageSection title="选择本次需要核对的记录"><ChoiceSelect aria-label="操作排查记录" value={record.id} onChange={(event:any)=>setSelected(event.target.value)}>{records.map((item:any)=><option key={item.id} value={item.id}>{item.title} · {userInstant(item.createdAt)}</option>)}</ChoiceSelect><p>{record.active?'最近取得的待核对快照。':'此前打开的快照，实际状态请返回来源重新读取。'}</p><div className="ui-actions"><Button asChild variant="outline"><a href={'#'+(notificationPath(record.returnTo)||'/library')}>返回这项操作</a></Button>{task&&<Button asChild variant="outline"><a href={'#/diag/task/'+encodeURIComponent(task)}>查看原任务与恢复</a></Button>}{request&&<Button asChild variant="outline"><a href={'#/diag/request/'+encodeURIComponent(request)}>读取原请求实际状态</a></Button>}{correlation&&<Button asChild variant="outline"><a href={'#/diag/turns?correlationId='+encodeURIComponent(correlation)}>读取本次运行记录</a></Button>}<Button variant="ghost" onClick={()=>dismissOperationIssue(owner,record.id)}>关闭此排查记录</Button></div></PageSection>
   {failure.facts.length>0&&<PageSection title="失败诊断"><DetailFields items={failure.facts}/>{failure.hasServerResponse&&!failure.hasTracking&&<p role="note" className="text-sm text-muted-foreground">服务端响应未包含追踪标识；原始记录保留了本次收到的错误数据。</p>}</PageSection>}
   <DiagnosticRecordView key={record.id} record={record.data}/>
  </>}
 </PageContainer>;
}
