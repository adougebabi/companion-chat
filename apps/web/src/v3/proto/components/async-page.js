import {publishOperationIssue,releaseOperationIssue} from '../../../approved-ui/operation-issue-store.mjs';
let asyncIssueSerial=0;
import {readErrorMessage,errorRecord,errorRecordTitle,domainName,stateLabel} from '../../domain-presentation.mjs';
import {get} from '../store.js';
import { esc, drawer } from '../ui.js';
import {InventoryEffects} from './inventory-effects.js';
import { lifeClient } from '../services.js';
import {userInstant} from '../../presentation-time.mjs';
import {requestDecisionText,RequestFailureLink} from './request-failure.js';


export function asyncPage(el, read, paint, {backHref='',backLabel='返回',errorTitle='读取失败',errorFallback}={}) {
  let active=true, epoch=0, dispose;
  const owner=get('session')?.actorId,issueKey='legacy-read:'+(++asyncIssueSerial);
  const alive=()=>active && el.isConnected;
  async function reload() {
    if(!alive())return;
    const version=++epoch;
    dispose?.(); dispose=null;
    el.innerHTML='<div class="statebox" role="status" data-domain-ui="skeleton">正在读取…</div>';
    try {const value=await read();if(alive() && version===epoch){releaseOperationIssue(owner,issueKey);dispose=paint(value,reload,()=>alive()&&version===epoch);}}
    catch(error) {if(!alive() || version!==epoch)return;publishOperationIssue({owner,key:issueKey,title:errorTitle,data:errorRecord(error),returnTo:globalThis.location?.hash});el.innerHTML=`<div data-domain-ui="alert" data-feedback-kind="error" class="statebox"><h2>${esc(errorTitle)}</h2><p>${esc(readErrorMessage(error,errorFallback))}</p>${backHref?`<a data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" href="${esc(backHref)}">${esc(backLabel)}</a>`:''}<button data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" data-read-retry>重新读取</button></div>`;el.querySelector('[data-read-retry]').onclick=reload;}
  }
  void reload();
  return()=>{active=false;epoch++;dispose?.();releaseOperationIssue(owner,issueKey,{unmount:true});};
}

export function instant(value,zone) {
  return userInstant(value,zone);
}
const requestLabels={pending:'等她回应',processing:'她正在考虑',accepted:'她已答应，等待实际行动',completed:'本次处理已结束',rejected:'她没有接受',deferred:'她想稍后再决定',awaiting_goal:'正在考虑如何安排',cancelled:'已取消',failed:'这次没有完成'};
// Observation only. Inline hosts and drawers share the same original request.
export function requestReceipt(fid,envelope,onTerminal=()=>{},options={}) {
  let active=true;
  const owner=get('session')?.actorId;
  const d=options.container?{el:options.container}:drawer({title:options.title||'处理进度',body:'<div data-request></div>',footer:'<button data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" data-query>刷新进度</button><button data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" data-close>关闭</button>',onClose:()=>dispose()});
  if(options.container)d.el.innerHTML='<section data-domain-ui="card" class="card stack" aria-live="polite"><div data-request></div><button data-domain-ui="button" type="button" data-domain-variant="outline" data-domain-size="default" data-query>刷新进度</button></section>';
  let request=envelope.request, timer=null, reads=0, terminalNotified=false,busy=false;
  const live=()=>active&&d.el.isConnected&&get('session')?.actorId===owner&&(options.alive?.()??true);
  const terminal=()=>!['pending','processing'].includes(request.status);
  function paint(failure=null,feedbackKind='warning',notify=true) {
    if(!live())return;
    if(failure||request.status==='failed')publishOperationIssue({owner,key:'legacy-request:'+request.id,title:'请求处理未完成',data:{request_id:request.id,record:request,failure},returnTo:globalThis.location?.hash,persist:true});else releaseOperationIssue(owner,'legacy-request:'+request.id);
    d.el.querySelector('[data-request]').innerHTML=`<p><b>${esc(options.labels?.[request.status] || (request.status==='completed'&&request.result?.disposition==='no_change'?'目标状态已满足，无新增动作':requestLabels[request.status]) || stateLabel(request.status))}</b></p><p>${esc(requestDecisionText(request))}</p>${request.result_refs?.length?`<p class="small">结果来源 ${request.result_refs.map(esc).join('、')}</p>`:''}<p class="small muted">${esc(options.note||'她会自行决定是否行动。结果会保留，也可以在通知中查看。')}</p><p></p>${RequestFailureLink(request)}${InventoryEffects(fid,request.result?.effects)}${request.tasks_state==='failed'?'<p data-domain-ui="alert" class="banner warn">关联任务读取失败，请重新查询。</p>':request.tasks?.map(t=>`<p>${esc(domainName(t.kind))} · ${esc(stateLabel(t.status))}</p>`).join('')||''}${failure?`<div data-domain-ui="alert" data-feedback-kind="${feedbackKind}" class="banner warn"><p>更新失败，上次状态已保留。可以刷新进度继续核对。</p><p>${esc(readErrorMessage(failure))}</p></div>`:''}`;
    if(request.status==='failed'&&request.result?.mutation_committed===false&&options.onRetry){const button=document.createElement('button');button.type='button';button.dataset.domainVariant='outline';button.dataset.domainSize='default';button.dataset.domainUi='button';button.textContent='重试这条建议';button.onclick=async()=>{button.disabled=true;try{const latest=await lifeClient.request(fid,request.id);if(!live())return;if(latest.status!=='failed'||latest.result?.mutation_committed!==false){request=latest;paint();return;}await options.onRetry(latest);}catch(error){if(live()){paint(errorRecord(error));}}};d.el.querySelector('[data-request]').append(button);}
    if(reads>=150&&!terminal())d.el.querySelector('[data-request]').insertAdjacentHTML('beforeend','<p class="small muted">自动更新已暂停。你可以稍后回来，或点击刷新进度。</p>');
    if(terminal()&&!terminalNotified&&notify){terminalNotified=true;Promise.resolve().then(()=>{if(live())return onTerminal(request);}).catch(error=>{terminalNotified=false;paint(errorRecord(error),'action-required',false);});}
  }
  async function query() {
    clearTimeout(timer);if(!live()||busy||globalThis.document?.hidden)return;busy=true;reads++;
    try {const next=await lifeClient.request(fid,request.id);if(!live())return;request=next;paint();}
    catch(error){paint(errorRecord(error));}
    finally{busy=false;if(live()&&!terminal()&&!globalThis.document?.hidden&&reads<150)timer=setTimeout(query,2000);}
  }
  function visible(){clearTimeout(timer);if(!globalThis.document?.hidden&&reads<150)void query();}
  function dispose(){active=false;clearTimeout(timer);globalThis.document?.removeEventListener('visibilitychange',visible);}
  globalThis.document?.addEventListener('visibilitychange',visible);
  d.el.querySelector('[data-query]').onclick=()=>{reads=0;void query();};
  d.el.querySelector('[data-close]')?.addEventListener('click',()=>{dispose();d.close();});
  paint();if(!terminal())timer=setTimeout(query,2000);
  return {...d,dispose};
}
