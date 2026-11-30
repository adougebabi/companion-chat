import {proxy,snapshot,subscribe} from 'valtio/vanilla';

export function nativeScheduleWorkspace({owner='native-schedule-owner',fid='A',date='2030-01-02',status='active',life={},client={}}={}){
 const state=proxy({session:{actorId:owner},selectedId:fid,characters:[{id:fid,name:'林岚',status,timezone:'Asia/Shanghai'}],errors:{},loading:{}}),moves=[];
 const service={
  detail:async(id=state.selectedId)=>({id,status,context:{local_date:date,timezone:'Asia/Shanghai',context_revision:'life-current'},core_persona:{},intentions:[]}),
  schedules:async(_id,query={})=>({timezone:'Asia/Shanghai',today:date,from:query.from||date,to:query.to||query.from||date,context_revision:'life-current',days:[{local_date:query.from||date,schedule:null}]}),
  requests:async()=>({items:[],next_cursor:''}),promises:async()=>({items:[],next_cursor:''}),promiseHistory:async()=>({items:[],next_cursor:''}),scheduleItemPending:()=>null,schedulePending:()=>null,...life,
 };
 const workspace={state,current:{get value(){return state.characters.find(row=>row.id===state.selectedId)||{};}},services:{lifeClient:service},client,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),isCurrent:(actor,id)=>actor===state.session?.actorId&&id===state.selectedId,detail:()=>service.detail(state.selectedId),clock:value=>String(value||''),navigatePath:path=>moves.push(path)};
 return {workspace,state,life:service,moves,date,fid};
}
