import {errorMessage} from '../v3/domain-presentation.mjs';

import {formatChineseInstant as userInstant} from '../lib/instant.ts';
import {sourceHref} from '../v3/proto/components/source-navigation.js';
import {mountNPCRuntimeRecords} from '../v3/proto/components/npc-runtime-records.js';
import {PositionSummary} from '../v3/proto/components/routine.js';
import {encounterDrawer} from './npc-management.js';
import {Avatar,bindAvatars} from '../v3/proto/components/avatar.js';
import {NPCRow,PersonCard} from '../v3/proto/components/cards.js';
import * as store from '../v3/proto/store.js';
import {esc,icon,badge,toast,objLink,nameOf,confirm,requireOwner} from '../v3/proto/ui.js';
import {KeyValueList,Field,Tabs,SearchForm} from '../v3/proto/components/forms.js';
import {belongsToWorld,mockWorld,mockClient} from '../v3/proto/services.js';
function renderPeopleListPage(el, ctx) {
  const kw=ctx.query.q||'',scope=['all','known','world'].includes(ctx.query.scope)?ctx.query.scope:'all';
  const relation=n=>store.list('relations',r=>r.charId===ctx.charId&&(r.npcId===n.id||r.targetActorId===n.actor_id))[0];
  const ns=store.list('npcs',n=>belongsToWorld(ctx.charId,n)&&!n.archived&&(scope!=='known'||relation(n))&&(!kw||[n.name,n.role,nameOf(n.placeId)].some(v=>String(v||'').includes(kw))));
  const directoryHref=`#/c/${ctx.charId}/people${ctx.raw?.split('?')[0].endsWith('/list')?'/list':''}`;
  const link=value=>`${directoryHref}?${new URLSearchParams({q:kw,scope:value})}`;
  el.innerHTML=`<div class="stack"><header class="world-review-heading people-review-heading"><div><h2>人物关系</h2><p class="small muted">查看人物资料与已经记录的关系</p></div><a data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" href="#/c/${ctx.charId}/people?view=relations">查看已记录的关系</a></header>${Tabs({value:scope,items:[['all','全部'],['known','已结识'],['world','世界人物']].map(([value,label])=>({value,label,href:link(value)}))})}${SearchForm({value:kw,placeholder:'搜索姓名、身份或地点',attrs:{'data-pf':true},inputAttrs:{'data-test':'people-q'}})}<div class="person-directory">${scope!=='world'&&(!kw||'关于你 所有者 我'.includes(kw))?PersonCard({name:store.get('user')?.name||'你',description:'所有者',status:'角色视角下与你的关系',href:sourceHref(`#/c/${ctx.charId}/people/owner`,ctx,'返回人物目录'),label:'关于你'}):''}${ns.map(n=>PersonCard({name:n.name,avatar:n.avatar,description:n.role||n.bio||'身份尚未补充',status:relation(n)?.stage||'尚无关系记录',href:sourceHref(`#/c/${ctx.charId}/people/npc/${encodeURIComponent(n.id)}`,ctx,'返回人物目录'),attrs:{'data-test':`npc-${n.id}`}})).join('')}</div>${!ns.length?`<div data-domain-ui="empty" class="statebox"><h3>${kw?'没有匹配的人物':scope==='known'?'尚未记录结识的人物':'尚未添加世界人物'}</h3><p>${kw?'可以换个关键词，或清除筛选查看人物目录。':scope==='known'?'浏览人物不会自动建立关系；实际接触后以已有记录为准。':'可以创建人物定义，再明确应用到这个世界。'}</p>${kw||scope!=='all'?`<a data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" href="${directoryHref}">清除筛选</a>`:''}</div>`:''}<div class="row"><a data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" href="#/c/${ctx.charId}/people/npcs">管理世界人物</a><a data-domain-ui="button" data-domain-variant="default" data-domain-size="default" href="#/c/${ctx.charId}/people/npc/new">创建人物定义</a></div></div>`;
  el.querySelector('[data-pf]').onsubmit=e=>{e.preventDefault();ctx.navigate(`${directoryHref}?${new URLSearchParams({q:e.target.q.value,scope})}`);};
}
function relationRevisionDescription(entry) {
  const summary = typeof entry.summary === 'string' ? entry.summary.trim() : '';
  const reason = typeof entry.reason === 'string' ? entry.reason.trim() : '';
  return summary || reason || '这次修订没有说明';
}

async function renderNpcPage(el, ctx,alive=()=>true) {
  const n = await mockClient.npc(ctx.charId, ctx.params.npcId);if(!alive())return;const c=store.get('characters',ctx.charId), context=n.relationship_context || {}, relations=context.relationships || [], history=context.relationship_history || [];
  const relationRows = relations.map(r => `<div data-domain-ui="item" class="lrow">
    <span>${esc(r.summary || r.stage || '已有关系记录')}</span>
    <a data-domain-ui="button" data-domain-variant="outline" data-domain-size="sm" href="#/c/${ctx.charId}/people/relation/${esc(r.id)}">修正关系…</a>
  </div>`).join('');
  const historyRows = history.map(entry => {
    const description = relationRevisionDescription(entry);
    const timestamp = entry.created_at;
    const time = typeof timestamp === 'string' && Number.isFinite(Date.parse(timestamp))
      ? `<time class="muted" datetime="${esc(timestamp)}">${esc(userInstant(timestamp))}</time>`
      : '';
    return `<div data-domain-ui="item" class="lrow small"><span>${esc(description)}</span>${time}</div>`;
  }).join('');
  const relationDownload = relations.length || history.length
    ? ''
    : '';
  el.innerHTML=`<div class="grid g2 items-start"><div data-domain-ui="card" class="card"><div class="row">${Avatar({src:n.avatar,name:n.name,size:'lg'})}<div class="grow"><h2 class="m-0">${esc(n.name)}</h2><div class="small muted">${esc(n.role)} · 初始地点 ${esc(nameOf(n.placeId) || '未知')}</div></div></div><p>${esc(n.bio)}</p><div data-domain-ui="alert" class="banner info small" data-test="npc-not-full">NPC 是独立运行人物，不是完整摇光。生活规律仅用于预计；实际接触必须有事件与证据来源。</div><h3 class="[margin-top:12px]">与 ${esc(c.name)} 有关的实际接触</h3><div data-npc-runtime-records></div></div><div data-domain-ui="card" class="card">${relations.length?`<h3>与 ${esc(c.name)} 的关系</h3>${relationRows}`:''}
  ${historyRows?`<h3 class="[margin-top:12px]">关系变化</h3><div class="chain" data-test="rel-revs">${historyRows}</div>`:''}
  ${relationDownload}<h3 class="[margin-top:12px]">位置与来源</h3>${PositionSummary({npc:n,placeName:value=>nameOf(value)||value||'未知'})}<p class="small muted">预计位置：${esc(nameOf(n.planned_position?.place_id)||'未知')}。预计不代表实际相遇。</p></div></div><div class="row [margin-top:12px]"><a data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" href="#/c/${ctx.charId}/people/npc/${n.id}/edit">编辑资料与生活规律</a><a data-domain-ui="button" data-domain-variant="ghost" data-domain-size="default" href="#/c/${ctx.charId}/people/npcs">NPC 管理</a><button data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" data-encounter-npc ${c.status==='已退休'?'disabled':''}>记录所有者确认的实际接触</button></div>`;
  el.querySelector('[data-encounter-npc]').onclick=()=>encounterDrawer(ctx.charId,n.id);
  const panel=mountNPCRuntimeRecords(el.querySelector('[data-npc-runtime-records]'),{fid:ctx.charId,npcId:n.id,zone:c.timezone,alive,readOnly:c.status==='已退休',initial:ctx.query.npcTab,onTab:tab=>{const url=new URL(location.href);url.hash=`#/c/${ctx.charId}/people/npc/${encodeURIComponent(n.id)}?${new URLSearchParams({...ctx.query,npcTab:tab})}`;window.history.replaceState(null,'',url);}});return()=>panel.dispose();
}
async function renderRelEditPage(el,ctx,alive=()=>true) {
  const owner=store.get('session')?.actorId;
  const current=()=>alive()&&store.get('session')?.actorId===owner;
  const projection=store.get('relations',ctx.params.relId);
  if(!projection || projection.charId!==ctx.charId) {el.innerHTML='<div data-domain-ui="empty" class="statebox"><h2>当前范围未找到该关系</h2></div>';return;}
  const actorId=projection.targetActorId;if(!actorId)throw new Error('关系缺少稳定 Actor 身份，不能提交修正');
  const {relation:r,history}=await mockClient.readRelation(ctx.charId,actorId,projection.id);
  if(!current())return;
  const historyRows=history.map(entry=>{
    const time=typeof entry.created_at==='string'&&Number.isFinite(Date.parse(entry.created_at))?userInstant(entry.created_at):'';
    const description=[relationRevisionDescription(entry),time].filter(Boolean).join(' · ');
    return `<div data-domain-ui="item" class="lrow"><span class="grow">${esc(description)}</span><button data-domain-ui="button" data-domain-variant="outline" data-domain-size="sm" data-restore-relation>恢复此修订字段</button></div>`;
  }).join('');
  el.innerHTML=`<div data-domain-ui="card" class="card [max-width:640px]"><div class="row"><h3 class="grow">关系修正</h3>${badge('所有者修改')}</div><p class="small muted">在当前关系记录基础上追加修订，保留旧记录与来源。</p><form class="stack" data-rf>${Field({label:'关系描述',name:'summary',value:r.summary || '',attrs:{required:true}})}${Field({label:'修正原因',name:'reason',attrs:{required:true}})}${Field({label:'证据引用（逗号分隔）',name:'evidenceRefs',attrs:{required:true}})}<details data-domain-ui="disclosure" class="mgmt"><summary>关系语义与指标</summary><div class="stack [margin-top:8px]">${Field({label:'关系语义',name:'semantic',value:r.role?.label || r.role?.primary || ''})}${Field({label:'亲密度（推测，0—100；留空表示未知）',name:'intimacy',value:typeof r.metrics?.intimacy==='number' ? r.metrics.intimacy*100 : '',type:'number',attrs:{min:0,max:100,step:'any'}})}</div></details><div class="row"><button data-domain-ui="button" type="button" data-domain-variant="outline" data-domain-size="default" data-back>取消</button><button data-domain-ui="button" data-domain-variant="default" data-domain-size="default">保存修正</button></div><p data-domain-ui="alert" data-error role="alert"></p></form></div><details data-domain-ui="disclosure" class="mgmt small muted [max-width:640px] [margin-top:12px]"><summary>对象历史与恢复</summary><p>恢复通过受控命令追加一个新修订，保留来源与生活时间线。</p>${historyRows || '<p>暂无可恢复修订</p>'}</details>
  <div class="row [margin-top:12px]"></div>`;
  el.querySelector('[data-back]').onclick=()=>ctx.navigate(`#/c/${ctx.charId}/people`);
  const evidence=()=>el.querySelector('[name=evidenceRefs]').value.split(',').map(v=>v.trim()).filter(Boolean);
  let busy=false;
  async function submitChange(operation){
    if(busy||!current())return;
    const form=el.querySelector('[data-rf]');
    if(operation===null&&!form.reportValidity())return;
    busy=true;
    const controls=[...el.querySelectorAll('button,input,textarea,select')].map(node=>[node,node.disabled]);
    controls.forEach(([node])=>node.disabled=true);
    try{
      if(!(await requireOwner())||!current())return;
      if(operation===null){
        const metrics={...r.metrics};
        if(form.elements.intimacy.value!=='')metrics.intimacy=Number(form.elements.intimacy.value)/100;
        else delete metrics.intimacy;
        await mockClient.saveRelation(ctx.charId,actorId,{profileId:r.profile_id||undefined,expectedRevision:r.revision,summary:form.elements.summary.value,role:{...r.role,label:form.elements.semantic.value},metrics,evidenceRefs:evidence(),reason:form.elements.reason.value});
        if(current()){toast('关系修订已保存并读回','ok');ctx.navigate(`#/c/${ctx.charId}/people`);}
      }else{
        if(!evidence().length)throw new Error('请先填写本次恢复的证据引用');
        if(!(await confirm({title:'恢复关系修订字段',text:'以历史字段追加新修订，保留历史与来源。'}))||!current())return;
        await mockClient.restoreRelation(ctx.charId,actorId,{targetRevision:Number(history[operation].revision),expectedRevision:r.revision,profileId:r.profile_id||undefined,evidenceRefs:evidence()});
        if(current())ctx.refresh();
      }
    }catch(error){if(current())form.querySelector('[data-error]').textContent=error.message;}
    finally{busy=false;if(current())controls.forEach(([node,disabled])=>node.disabled=disabled);}
  }
  el.querySelector('[data-rf]').onsubmit=event=>{event.preventDefault();return submitChange(null);};
  el.querySelectorAll('[data-restore-relation]').forEach((button,index)=>button.onclick=()=>submitChange(index));
}
function worldPage(render) {return (el,ctx)=>{let alive=true,epoch=0,dispose;el.innerHTML='<div class="statebox" role="status" data-domain-ui="skeleton">正在读取世界…</div>';const load=async()=>{if(!alive)return;const version=++epoch;dispose?.();dispose=null;try{const view=await mockWorld.refresh(ctx.charId);if(!alive||version!==epoch)return;const host=document.createElement('div');el.replaceChildren(host);const cleanup=await render(host,ctx,()=>alive&&version===epoch&&host.isConnected,view);bindAvatars(host);host.querySelectorAll('img.scene').forEach(image=>{const failed=()=>{image.closest('.hero')?.classList.add('no-image');image.remove();};image.addEventListener('error',failed,{once:true});if(image.complete&&!image.naturalWidth)failed();});if(alive&&version===epoch)dispose=typeof cleanup==='function'?cleanup:null;else if(typeof cleanup==='function')cleanup();}catch(error){if(alive&&version===epoch){el.innerHTML=`<div data-domain-ui="empty" class="statebox"><h2>${esc(errorMessage(error))}</h2><button data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" data-retry>重试</button><a data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" href="#/c/${ctx.charId}/worlds">世界与地点管理</a></div>`;el.querySelector('[data-retry]').onclick=load;}}};void load();return()=>{alive=false;epoch++;dispose?.();};};}

export const renderPeopleList=worldPage(renderPeopleListPage);
export const renderNpc=worldPage(renderNpcPage);
export const renderRelEdit=worldPage(renderRelEditPage);
