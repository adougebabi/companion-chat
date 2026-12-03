import {useState} from 'react';
import {DetailSheet,EditSheet,DataState} from '@/components/patterns';
import {Button} from '@/components/ui/button';
import {PromiseRecords,PromiseRecordContent,PromiseFormFields} from '@/react-app/shared/PromiseRecords';
import {events} from './events';

const LONG='在旧街尽头需要提前预约的咖啡馆里，一起分享最近读到的故事，再沿着河岸走到书店看一看';
const record=(action:string)=>events.push({action,args:[]});
const source=(items:any[],state='normal')=>({items,ready:state!=='loading'&&state!=='error',busy:state==='loading',error:state==='error'?'这份资料暂时无法读取，请稍后重试。':'',cursor:'',load:()=>record('promise-refresh'),retry:()=>record('promise-read-retry'),more:()=>record('promise-more')});
export default function PromisesFixture({state,view='list'}:{state:string;view?:'list'|'detail'|'form'}){
 const long=state==='long',[selected,setSelected]=useState(view==='detail'),[editing,setEditing]=useState(view==='form');
 const p={request_id:'promise-lab',title:long?LONG.repeat(3):'周六一起分享一本书',revision:2,lifecycle:'accepted',window_start:'2027-01-02T09:00:00+08:00',window_end:'2027-01-02T12:00:00+08:00',intention_id:'intention-lab',goal_id:'goal-lab',request:{activity:long?LONG:'分享最近读到的故事',place:{name:long?LONG:'河岸书店',text:'靠窗的阅读角'}},intention:{action_intent:'一起分享最近读到的故事',status:'qualified'},scheduled_items:[{schedule_item_id:'schedule-item-lab',local_date:'2027-01-02',start_at:'2027-01-02T09:30:00+08:00',end_at:'2027-01-02T10:00:00+08:00',valid:true}]};
 const missing=['empty','loading','error'].includes(state),promises=source(missing?[]:[p],state),intentions=source(missing?[]:[{id:'intention-lab',action:long?LONG.repeat(2):'一起分享最近读到的故事',status:'qualified',confidence:0,goal_id:'goal-lab'}],state);
 const history=source(state==='history-error'?[]:[{id:'history-lab',operation:'accepted',occurred_at:'2026-11-16T10:00:00+08:00',reason:long?LONG.repeat(2):'已经答应这次邀请，履行仍等待真实证据。'}],state==='history-error'?'error':'normal');
 const [draft,setDraft]=useState({title:long?LONG.repeat(3):'周六一起分享一本书',startsLocal:'2027-01-02T09:00',dueLocal:'2027-01-02T12:00',reason:'想一起交换最近读到的故事'});
 return <>
  <PromiseRecords promises={promises} intentions={intentions} fid="person-lab" readonly={state==='disabled'} onOpen={()=>setSelected(true)} onPropose={()=>setEditing(true)} returnTo="#/library"/>
  <DetailSheet open={selected} onOpenChange={setSelected} title="约定与履行证据" footer={<Button variant="outline" onClick={()=>setSelected(false)}>关闭</Button>}>
   <DataState label="约定详情" loading={state==='loading'} error={state==='error'?'详情尚未读到，已保留返回入口。':undefined} hasData={!['loading','error'].includes(state)} onRetry={()=>record('promise-detail-retry')}><PromiseRecordContent promise={p} history={history} fid="person-lab" returnTo="#/library"/></DataState>
  </DetailSheet>
  <EditSheet open={editing} onOpenChange={setEditing} title="和她约定" description="提议需要她判断，受理不等于接受或履行。" submitLabel="提出约定" busy={state==='busy'} submitDisabled={state==='disabled'} error={state==='error'?'请填写未来的履行期限，原输入已保留。':undefined} onSubmit={()=>{record('promise-propose');setEditing(false);}}>
   <PromiseFormFields mode="propose" draft={draft} onChange={(value:any)=>setDraft(old=>({...old,...value}))}/>
  </EditSheet>
 </>;
}
