import {useSyncExternalStore} from 'react';
import {TriangleAlert} from 'lucide-react';
import {Button} from '@/components/ui/button';
import {useWorkspace} from '../page';
import {operationIssues,operationIssueForSource,subscribeOperationIssues,pinOperationIssues} from '@/approved-ui/operation-issue-store.mjs';
const empty:readonly unknown[]=[];
/** One actual shell position, visible even when the creation header is hidden. */
export default function OperationIssueEntry(){
 const w=useWorkspace(),owner=w.state.session?.actorId,records=useSyncExternalStore(subscribeOperationIssues,()=>operationIssues(owner),()=>empty),active=records.filter((record:any)=>record.active);
 if(!active.length||globalThis.location?.hash.startsWith('#/diag'))return null;
 return <OperationIssueNotice count={active.length} onOpen={()=>{
  const returnTo=location.hash||'#/library',query=new URLSearchParams({returnTo}),record=operationIssueForSource(owner,returnTo);
  if(record)query.set('record',record.id);
  pinOperationIssues(owner);w.navigatePath('/diag/recovery?'+query.toString());
 }}/>;
}

export function OperationIssueNotice({count,onOpen}:{count:number;onOpen:()=>void}){
 if(!count)return null;
 return <div className="ui-actions px-4 py-2"><Button type="button" variant="outline" size="lg" data-technical-entry="global-workspace" aria-label={'查看操作排查记录，共'+count+'项'} onClick={onOpen}><TriangleAlert aria-hidden="true"/>查看操作排查记录（{count}）</Button></div>;
}
