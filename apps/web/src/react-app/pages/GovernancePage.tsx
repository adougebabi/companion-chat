import {notificationPath} from '@/approved-ui/presentation.mjs';
import {inboxViewFromHash} from '@/approved-ui/inbox-location.mjs';
import {requireWritableCharacter} from '@/state/domain-guards.mjs';
import {useState} from 'react';
import {Button} from '@/components/ui/button';
import {Card,CardHeader,CardTitle,CardContent} from '@/components/ui/card';
import {Badge} from '@/components/ui/badge';
import {Feedback} from '../shared/Presentation';
import {Label,FieldInput,ChoiceSelect,Disclosure,Textarea} from '../controls';
import {useWorkspace} from '../page';
import {useDomainRead} from '../hooks/use-domain-read';
import {useCursorPage} from '../hooks/use-cursor-page';
import RecordShell from '../shared/RecordShell';
import CursorControls from '../shared/CursorControls';
import CommandDialog from '../shared/CommandDialog';
import { CapabilitySummary, GovernanceHistorySummary, ProfileExtensionsSummary, ProfileFieldsSummary, ProfileNote, ProfileTime, profileText } from '../shared/ProfileRecordSummary';
import SelfPage from './SelfPage';
import ProfileForm from '../shared/ProfileForm';
import {foundationProposalDraft,foundationProposalChanges,foundationProposalMode,rebaseFoundationProposal} from '@/approved-ui/profile-fields.mjs';
import {stateLabel} from '@/v3/domain-presentation.mjs';
const transitions:Record<string,string[]>={proposed:['reviewing','accepted','rejected','cancelled'],reviewing:['accepted','rejected','cancelled'],accepted:['fulfilled','cancelled']};
const labels:Record<string,string>={accept:'接受并应用',reject:'拒绝提议',restore:'恢复此版身份内容',reviewing:'开始评估',accepted:'接受需求',rejected:'拒绝需求',cancelled:'取消需求',fulfilled:'记录已交付实现'};
export default function GovernancePage({route}:any){if(route.feature.params.governanceKind&&!['foundation','capability'].includes(route.feature.params.governanceKind))return <RecordShell title="治理对象类型无效" back={'/c/'+encodeURIComponent(route.fid)+'/profile'} backLabel="返回角色详情"/>;return !route.feature.params.governanceId&&route.query.get('tab')==='developing'?<SelfPage route={route} mode="catalogue"/>:<GovernanceBody route={route}/>;}
export function GovernanceNavigation({fid,current}:any){const w=useWorkspace();return <nav aria-label="身份与认识" className="flex flex-wrap gap-2">{[['capabilities','能力申请'],['foundation','身份核心与提议'],['developing','发展中的自我']].map(([key,label])=><Button key={key} type="button" variant={current===key?'secondary':'ghost'} aria-current={current===key?'page':undefined} onClick={()=>w.navigatePath('/c/'+encodeURIComponent(fid)+'/governance?tab='+key)}>{label}</Button>)}</nav>;}
function GovernanceBody({route}:any){
 const w=useWorkspace(),fid=route.fid,owner=w.state.session.actorId,service=w.services.governanceClient,id=route.feature.params.governanceId,kind=id?route.feature.params.governanceKind:route.query.get('tab')==='foundation'?'foundation':'capability';
 const requestedBack=notificationPath(route.query.get('returnTo'));
 const sourceBack=requestedBack&&['/inbox','/diag/pending'].includes(requestedBack.split('?')[0])?requestedBack:null;
 const pendingSource=sourceBack&&inboxViewFromHash(sourceBack).mode==='pending';
 const retired=['retired','archived','已退休','已归档'].includes(w.state.characters.find((row:any)=>row.id===fid)?.status);
 const read=useDomainRead(async()=>{if(!['foundation','capability'].includes(kind))throw Error('治理对象类型无效');const current=await service.current(fid),record=id?await service[kind](fid,id):null;return {current,record};},JSON.stringify([owner,fid,kind,id]));
 const [q,setQ]=useState(route.query.get('q')||''),[status,setStatus]=useState(route.query.get('status')||'all'),[applied,setApplied]=useState({q,status}),[action,setAction]=useState<any>(null),[version,setVersion]=useState('');
 const page=useCursorPage(cursor=>id?Promise.resolve({items:[]}):service.list(fid,kind,{...applied,cursor}),JSON.stringify([owner,fid,kind,applied]));
 const history=useCursorPage(cursor=>id?service.history(fid,kind,id,cursor):Promise.resolve({items:[]}),JSON.stringify([owner,fid,kind,id,'history']));
 const current=read.data?.current,record=read.data?.record,stale=kind==='foundation'&&record?.status==='proposed'&&record.base_revision!==current?.revision;
 const reload=async()=>{await read.reload();await Promise.all([page.reload(),history.reload()]);};
 function propose(){
  if(retired||!current)return;
  setAction({
   identity:JSON.stringify([owner,fid,'foundation-proposal']),scope:[fid,'foundation-proposal'],
   storageKey:'fluctlight-studio:'+owner+':governance:'+JSON.stringify([owner,fid,'foundation-proposal']),
   title:'创建身份核心修订提议',description:'填写想调整的资料。保存提议后再审核和接受，生活状态与历史分别保留。',
   initial:foundationProposalDraft(current),validate:()=>requireWritableCharacter(w,fid),
   fields:(draft:any,edit:any)=>{
    const mode=draft.mode||'json';
    const switchMode=()=>{try{edit(foundationProposalMode(draft,mode==='fields'?'json':'fields',current));}catch(cause){edit({inputError:cause instanceof Error?cause.message:'当前输入需要核对。'});}};
    return <>
     <div className="flex flex-wrap items-center gap-3"><p className="grow text-sm text-muted-foreground">{mode==='fields'?'修改过的字段会加入提议，其余资料保留。':'高级 JSON 可填写常用表单以外的身份变更。未提供字段保留，空字符串表示明确清空。'}</p><Button type="button" variant="outline" onClick={switchMode}>{mode==='fields'?'使用高级 JSON':'使用常用字段'}</Button></div>
     {draft.inputError&&<Feedback kind="error">{draft.inputError}</Feedback>}
     {mode==='fields'?<ProfileForm fields={draft.fields||[]} onFieldChange={(field:any,value:any)=>edit({fields:draft.fields.map((item:any)=>JSON.stringify(item.path)===JSON.stringify(field.path)?{...item,value}:item),inputError:''})}/>:<Label>字段变更（JSON）<Textarea aria-label="字段变更（JSON）" value={draft.changes} rows={8} onChange={(event:any)=>edit({changes:event.target.value,inputError:''})}/></Label>}
     <Label>提议理由<Textarea aria-label="提议理由" value={draft.reason} onChange={(event:any)=>edit({reason:event.target.value})}/></Label>
    </>;
   },
   build:(draft:any)=>{const changes=foundationProposalChanges(draft);if(!Object.keys(changes).length)throw Error('请先修改需要提议的字段。');if(!draft.reason.trim())throw Error('请填写提议理由');return {changes,reason:draft.reason,expectedRevision:draft.revision};},
   execute:(body:any,key:string)=>service.propose(fid,body,key),readLatest:()=>service.current(fid),
   adoptLatest:rebaseFoundationProposal,onSaved:reload,successMessage:'身份核心提议已保存，尚未生效。',submitLabel:'保存提议（不立即应用）',snapshot:current,
  });
 }
 function operate(operation:string){if(retired||!record||!current||operation==='accept'&&stale)return;const capabilityVersion=(version||record.registered_capability?.version||'').trim();setAction({identity:JSON.stringify([owner,fid,kind,id,operation,capabilityVersion]),scope:[fid,kind,id,operation,capabilityVersion],storageKey:'fluctlight-studio:'+owner+':governance:'+JSON.stringify([owner,fid,kind,id,operation,capabilityVersion]),title:labels[operation],casOnly:kind==='foundation',description:kind==='foundation'?'生效前会校验提议基线，生活状态和历史各自保留。':'审核记录不会安装插件，也不会自动授予工具权限。已交付版本须匹配真实注册实现。',initial:{reason:'',base:kind==='foundation'?current.revision:record.revision},validate:()=>requireWritableCharacter(w,fid),build:(draft:any)=>{if(!draft.reason.trim())throw Error('请填写操作理由');if(operation==='fulfilled'&&!capabilityVersion)throw Error('请填写实际注册的能力版本');return {expectedRevision:draft.base,reason:draft.reason};},execute:(body:any,key:string)=>kind==='foundation'?operation==='restore'?service.restore(fid,record.revision,body):service.decide(fid,id,operation,body):service.review(fid,id,{expectedRevision:body.expectedRevision,note:body.reason,status:operation,...(operation==='fulfilled'?{capabilityVersion}:{})},key),readLatest:()=>kind==='foundation'?service.current(fid):service.capability(fid,id),adoptLatest:(draft:any,fresh:any)=>({...draft,base:fresh.revision}),onSaved:reload,snapshot:record});}
 const actions=record?(kind==='foundation'?(record.status==='proposed'?['accept','reject']:record.status==='accepted'&&record.revision<current?.revision?['restore']:[]):transitions[record.status]||[]):[];
 const statuses=kind==='foundation'?['all','proposed','accepted','rejected']:['all','proposed','reviewing','accepted','fulfilled','rejected','cancelled'];
 return (
   <RecordShell
     eyebrow="身份与能力"
     description={kind === 'foundation' ? '查看当前身份，审阅修订提议与生效历史。' : '查看真实运行中的能力需求，分别核对审核与交付进度。'}
     title={kind === 'foundation' ? '身份核心与提议' : '能力申请与审核'}
     back={sourceBack||'/c/' + encodeURIComponent(fid) + '/profile'}
     backLabel={pendingSource?'返回待处理事项':sourceBack?'返回收件箱':'返回角色详情'}
     read={{...read,reload}}
   >
     <GovernanceNavigation fid={fid} current={kind === 'foundation' ? 'foundation' : 'capabilities'} />
     {id ? record && <>
       <GovernanceRecord record={record} kind={kind} />
       {stale && <Feedback kind="warning">这条提议的基线已经过期，当前不能接受；拒绝操作仍可执行。</Feedback>}
       {kind === 'capability' && record.status === 'accepted' && (
         <Disclosure title="编辑交付实现">
           <Label htmlFor="registered-capability-version">
             实际注册的能力版本
             <FieldInput id="registered-capability-version" value={version || record.registered_capability?.version || ''} maxLength={128} onChange={(event:any) => setVersion(event.target.value)} />
           </Label>
         </Disclosure>
       )}
       <div className="flex flex-wrap gap-3">
         {actions.map(operation => (
           <Button key={operation} type="button" disabled={retired || !read.fresh || operation === 'accept' && stale} onClick={() => operate(operation)}>
             {labels[operation]}
           </Button>
         ))}
       </div>
       <Card>
         <CardHeader><CardTitle>治理历史</CardTitle></CardHeader>
         <CardContent className="grid gap-3">
           {history.items.map((entry:any,index:number) => <GovernanceHistorySummary key={entry.id || index} entry={entry} showExtensions={kind === 'foundation'} />)}
           <CursorControls page={history} label="治理历史" />
         </CardContent>
       </Card>
     </> : <>
       <Card>
         <CardHeader><CardTitle>{kind === 'foundation' ? '当前生效身份' : '真实能力需求'}</CardTitle></CardHeader>
         <CardContent className="grid gap-4">
           {kind === 'foundation' ? <>
             <ProfileFieldsSummary value={current} identity={current?.identity} />
             <ProfileExtensionsSummary value={current} />

             <Button type="button" className="w-fit max-w-full justify-self-start whitespace-normal" disabled={retired || !read.fresh} onClick={propose}>创建修订提议</Button>
           </> : <p className="text-sm text-muted-foreground">申请来自角色真实运行，审核和执行授权分别处理。</p>}
           <form className="flex flex-wrap items-end gap-3" role="search" onSubmit={event => {
             event.preventDefault();
             setApplied({q:q.trim(),status});
             if(q.trim() === applied.q && status === applied.status) void page.reload();
           }}>
             <Label>搜索<FieldInput value={q} onChange={(event:any) => setQ(event.target.value)} /></Label>
             <Label>状态<ChoiceSelect value={status} onChange={(event:any) => setStatus(event.target.value)}>
               {statuses.map(value => <option key={value} value={value}>{value === 'all' ? '全部状态' : stateLabel(value)}</option>)}
             </ChoiceSelect></Label>
             <Button type="submit" variant="outline">查询</Button>
           </form>
         </CardContent>
       </Card>
       {page.items.map((entry:any) => (
         <GovernanceRecord key={entry.id} record={entry} kind={kind}
           onOpen={() => w.navigatePath('/c/' + encodeURIComponent(fid) + '/governance/' + kind + '/' + encodeURIComponent(entry.id))} />
       ))}
       {!page.items.length && !page.loading && <p>当前筛选没有治理记录。</p>}
       <CursorControls page={page} label="治理记录" />
     </>}
     {action && <CommandDialog key={action.identity} action={action} onClose={() => setAction(null)} />}
   </RecordShell>
 );
}

export function GovernanceRecord({record,kind,onOpen}:any) {
  const foundation = kind === 'foundation';
  return (
    <Card>
      <CardHeader>
        <CardTitle>{foundation ? (record.source === 'initialization' ? '角色初始资料' : '身份核心修订') : profileText(record.title) || '能力需求'}</CardTitle>
        {record.status && <Badge variant="secondary">{stateLabel(record.status)}</Badge>}
      </CardHeader>
      <CardContent className="grid gap-3">
        {foundation ? <>
          <ProfileNote value={record.reason} label="修订原因" />
          <ProfileFieldsSummary value={record.base_snapshot} title="提议时的设定" />
          <ProfileFieldsSummary value={record.changes} title="提议变更" showClears />
          <ProfileFieldsSummary value={record.core_persona || record} title="修订后的身份内容" />
          <ProfileExtensionsSummary value={record} />
        </> : <CapabilitySummary record={record} />}
        <ProfileTime value={record.created_at} />

        {onOpen && <Button type="button" variant="outline" onClick={onOpen}>查看详情与审核</Button>}
      </CardContent>
    </Card>
  );
}
