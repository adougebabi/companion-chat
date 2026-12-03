import {createPortal} from 'react-dom';
import {useSyncExternalStore} from 'react';
import {TriangleAlert} from 'lucide-react';
import {Button} from '@/components/ui/button';
import {useWorkspace} from '../page';
import {operationIssues,operationIssueForSource,subscribeOperationIssues,pinOperationIssues} from '@/approved-ui/operation-issue-store.mjs';
const empty:readonly unknown[]=[];
/** One actual shell position, visible even when the creation header is hidden. */
export default function OperationIssueEntry({mobileHost=null}:{mobileHost?:HTMLElement|null}={}){
 const w=useWorkspace(),owner=w.state.session?.actorId,records=useSyncExternalStore(subscribeOperationIssues,()=>operationIssues(owner),()=>empty),active=records.filter((record:any)=>record.active);
 if(!active.length||globalThis.location?.hash.startsWith('#/diag'))return null;
 const [worldPath,search]=location.hash.split('?'),template=new URLSearchParams(search).get('template');
 const worldIssue:any=active.find((record:any)=>{
  const [path,query]=record.returnTo.split('?');
  return record.kind==='world-event'&&path===worldPath&&template&&new URLSearchParams(query).get('template')===template;
 });
 const notice=<OperationIssueNotice compact={!!mobileHost} detail={worldIssue?.title} count={active.length} onOpen={()=>{
  const returnTo=location.hash||'#/library',query=new URLSearchParams({returnTo}),record=worldIssue||operationIssueForSource(owner,returnTo);
  if(record)query.set('record',record.id);
  pinOperationIssues(owner);w.navigatePath('/diag/recovery?'+query.toString());
 }}/>;
 return mobileHost?createPortal(notice,mobileHost):notice;
}

export function OperationIssueNotice({count,onOpen,compact=false,detail}:{count:number;onOpen:()=>void;compact?:boolean;detail?:string}){
 if(!count)return null;
 return <div className={compact?"flex items-center":"workspace-issue-bar ui-actions"}><Button type="button" variant="outline" size={compact?"sm":"default"} title={"查看全工作区的操作排查记录，共"+count+"项"} aria-description="计数包含全工作区的待核对记录" data-technical-entry="global-workspace" aria-label={'查看操作排查记录，共'+count+'项'} onClick={onOpen}><TriangleAlert aria-hidden="true"/>{detail||(!compact?"全工作区排查记录":"全局")}（{count}）</Button></div>;
}
