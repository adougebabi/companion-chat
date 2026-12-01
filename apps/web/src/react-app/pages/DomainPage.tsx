import {InlineFeedback} from "@/react-app/shared/Presentation";
import {lazy} from 'react';
import {createPortal} from 'react-dom';
import RecordPageHeader from '../shared/RecordPageHeader';
import LocalBackupsPanel from '../shared/LocalBackupsPanel';
import {dataToolsClient} from '@/v3/proto/services.js';
import DomainPrimitives from '../shared/DomainPrimitives';
const MemoryPage=lazy(()=>import('./MemoryPage'));
const DiaryPage=lazy(()=>import('./DiaryPage'));
const GoalsPage=lazy(()=>import('./GoalsPage'));
const TaskDetailPage=lazy(()=>import('./TaskDetailPage'));
const WorkflowRecovery=lazy(()=>import('../shared/WorkflowRecovery'));
const StudioEditorPage=lazy(()=>import('./StudioEditorPage'));
const StudioPreviewPage=lazy(()=>import('./StudioPreviewPage'));
const StudioMaterialPage=lazy(()=>import('./StudioMaterialPage'));
const GovernancePage=lazy(()=>import('./GovernancePage'));
const SelfPage=lazy(()=>import('./SelfPage'));
const OperationIssuesPage=lazy(()=>import('./OperationIssuesPage'));
const DiagnosticLookupPage=lazy(()=>import('./DiagnosticLookupPage'));
const DiagnosticRecordPage=lazy(()=>import('./DiagnosticRecordPage'));
import { useEffect, useRef, useState } from 'react';
import { useWorkspace } from '../page';
import { Button } from '@/components/ui/button';
import { approvedHref } from '@/approved-ui/routing.mjs';
import { errorMessage } from '@/v3/domain-presentation.mjs';
import { closeOverlays } from '@/v3/proto/components/overlay.js';
import { installFieldValidation } from '@/v3/proto/components/forms.js';
import { refreshProduct } from '@/v3/providers/real';

// Existing unique domain tools share this React workspace. They own no app,
// router or stylesheet; their remaining custom controls are tracked separately.
function DomainToolHost({route}: {route:any}) {
  const w=useWorkspace(),host=useRef<HTMLDivElement>(null),[primitiveRoot,setPrimitiveRoot]=useState<HTMLElement|null>(null),[failure,setFailure]=useState(''),[revision,refresh]=useState(0),[planningLoading,setPlanningLoading]=useState(true);
  const owner=w.state.session?.actorId;
  const [backupTarget,setBackupTarget]=useState<HTMLElement|null>(null);
  useEffect(()=>{
    if(!host.current)return;
    let active=true,dispose:void|(()=>void),validation:void|(()=>void);
    const target=document.createElement('div');host.current.replaceChildren(target);setPrimitiveRoot(target);setBackupTarget(null);setFailure('');
    const live=()=>active&&owner===w.state.session?.actorId;
    async function open(){
      try{
        const feature=route.feature;
        const render=await feature.load();
        if(route.fid)await refreshProduct();
        if(!live())return;
        const context={charId:route.fid||w.state.selectedId,params:{...feature.params},query:Object.fromEntries(route.query),path:route.path,raw:route.path+(route.query.size?'?'+route.query:''),def:{title:feature.title,mockSection:feature.params.section},setHeading:(title:string)=>{if(live()&&typeof title==='string'&&title.trim())w.state.pageHeading={page:route.page,fid:route.fid||w.state.selectedId,route:route.path,owner,title};},navigate:(path:string)=>w.navigatePath(String(path).replace(/^#/,'')),refresh:()=>{if(live())refresh(value=>value+1);}};
        const cleanup=feature.render==='renderRealGovernance'&&context.query.tab==='developing'
          ? (await import('@/v3-domain/self.js')).renderRealSelfGovernance(target,context)
          : await render(target,context);
        if(!live()){cleanup?.();return;}
        dispose=cleanup;validation=installFieldValidation(target);setBackupTarget(target.querySelector<HTMLElement>('[data-local-backups]'));
      }catch(cause){if(live()){setPlanningLoading(false);setFailure(route.feature.render==='renderRealGoalPlanning'?'目标规划暂时无法读取，请重新尝试。':errorMessage(cause,'这个功能暂时无法读取，请重试。'));}}
    }
    const observePlanning=()=>setPlanningLoading(!!target.querySelector('[data-domain-ui="skeleton"]'));
    const observer=new MutationObserver(observePlanning);
    if(route.feature.render==='renderRealGoalPlanning')observer.observe(target,{childList:true,subtree:true});
    void open();
    return()=>{observer.disconnect();active=false;dispose?.();validation?.();closeOverlays();if(w.state.pageHeading?.route===route.path&&w.state.pageHeading?.owner===owner)w.state.pageHeading=null;};
  },[w,owner,route,revision]);
  return <section className={"approved-domain"+(route.path.startsWith("/data")?" replica-data-domain":"")} aria-label={route.feature.title} data-testid="domain-workspace">{route.feature.render==='renderRealGoalPlanning'&&<RecordPageHeader eyebrow="生活与目标" title="目标规划" description="查看规划策略、候选与来源，跟进已经受理的规划记录。" back={'/c/'+encodeURIComponent(route.fid)+'/life/goals'} backLabel="返回目标列表" read={{loading:planningLoading,reload:async()=>{const trigger=host.current?.querySelector<HTMLButtonElement>('[data-reload],[data-read-retry]');if(trigger)trigger.click();else refresh(value=>value+1);}}}/>}{failure&&<InlineFeedback  role="alert">{failure}<Button variant="outline" onClick={()=>refresh(value=>value+1)}>重新读取</Button></InlineFeedback>}<div className="domain-content" ref={host}/><DomainPrimitives root={primitiveRoot}/>{backupTarget&&createPortal(<LocalBackupsPanel key={owner} owner={owner} exportPack={()=>(dataToolsClient as {exportPack:()=>Promise<{pack:Record<string,unknown>}>}).exportPack()} onImport={pack=>{const input=backupTarget.closest('.replica-data-main')?.querySelector<HTMLTextAreaElement>('[data-input]');if(input){input.value=JSON.stringify(pack,null,2);input.dispatchEvent(new Event('input',{bubbles:true}));input.scrollIntoView({block:'center'});input.focus();}}}/>,backupTarget)}</section>;
}

export default function DomainPage({route}:{route:any}) {
 if(route.feature.native==='operation-issues')return <OperationIssuesPage route={route}/>;
 if(route.feature.native==='diagnostic-lookup')return <DiagnosticLookupPage/>;
 if(route.feature.native==='diagnostic-record')return <DiagnosticRecordPage route={route}/>;
 if(route.feature.native==='governance')return <GovernancePage route={route}/>;
 if(route.feature.native==='self')return <SelfPage route={route}/>;
 if(route.feature.native==='studio-edit')return <StudioEditorPage initialSection={route.query.get('section')==='publish'?'publish':'edit'} resourceId={route.feature.params.resId} kind={route.query.get('kind')||'event_template'} jobId={route.query.get('job')||''}/>;
 if(route.feature.native==='studio-preview')return <StudioPreviewPage route={route}/>;
 if(route.feature.native==='studio-material')return <StudioMaterialPage id={route.feature.params.materialId}/>;
 if(['memory','reflection'].includes(route.feature.native))return <MemoryPage key={route.fid+':'+(route.feature.params.memId||route.feature.params.refId)} route={route}/>;
 if(route.feature.native==='diary')return <DiaryPage key={route.fid+':'+route.feature.params.entryId} route={route}/>;
 if(route.feature.native==='goal')return <GoalsPage key={route.fid+':'+route.feature.params.goalId} route={route}/>;
 if(route.feature.native==='task')return <TaskDetailPage surface="diagnostic" route={route}/>;
 if(route.feature.native==='workflow')return <WorkflowRecovery surface="diagnostic" workflowId={route.feature.params.workflowId}/>;
 return <DomainToolHost route={route}/>;
}
