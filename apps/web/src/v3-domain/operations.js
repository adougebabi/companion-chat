import { ReadingFields } from '../v3/proto/components/reading-fields.js';
import { readingFields } from '../approved-ui/reading-fields.mjs';
import {InstantLabel} from '../v3/proto/components/instant-label.js';
import {renderRealDiagnosticHome} from './diagnostics.js';
import {inventoryClient,operationsClient} from '../v3/proto/services.js';
import * as store from '../v3/proto/store.js';
import {asyncPage,instant} from '../v3/proto/components/async-page.js';
import {CursorPager,bindCursorPager} from '../v3/proto/components/cursor-pager.js';
import {mountPendingGroups} from '../v3/proto/components/pending-groups.js';

import {Tabs} from '../v3/proto/components/forms.js';
import {domainName,stateLabel,errorMessage} from '../v3/domain-presentation.mjs';
import {requestDecisionText,RequestFailureLink} from '../v3/proto/components/request-failure.js';
import {isInternalId} from '../v3/internal-id.mjs';
import {userInstant} from '../v3/presentation-time.mjs';
import {esc,badge,confirm} from '../v3/proto/ui.js';
import {pendingInboxPath} from '../approved-ui/inbox-location.mjs';

export function requestTaskLinks(request){return `${request.tasks_state==='failed'?'<p data-domain-ui="alert" class="banner warn">请求状态已读取，关联任务读取失败，请重新查询。</p>':request.tasks?.map(t=>`<p>${esc(domainName(t.kind,'关联任务'))} · ${esc(stateLabel(t.status))}</p>`).join('')||''}`;}
async function refreshChrome(){try{await operationsClient.refresh();return '';}catch(error){return ' 汇总刷新失败：'+errorMessage(error);}}

export function renderRealInbox(el,ctx){
  const unread=ctx.query.tab==='未读',cursors=[''];let at=0,feedback='';
  return asyncPage(el,async()=>{const [page,count]=await Promise.allSettled([operationsClient.notifications(cursors[at],unread),operationsClient.notificationCount()]);if(page.status==='rejected')throw page.reason;return {...page.value,unreadCount:count.status==='fulfilled'?count.value.count:null};},(page,reload,alive)=>{
    el.innerHTML=`<div class="grid g2 inbox-workspace"><div data-domain-ui="card" class="card"><p class="small muted">未读通知：${page.unreadCount===null?'暂时无法读取':esc(page.unreadCount)}。</p>${Tabs({value:unread?'未读':'全部',items:['全部','未读'].map(value=>({value,label:value,href:`#/inbox?tab=${value}${ctx.query.charId?'&charId='+encodeURIComponent(ctx.query.charId):''}`}))})}<div class="list">${page.items.map(n=>`<div data-domain-ui="item" class="lrow" data-test="notice-${esc(n.id)}"><a class="grow" href="${esc(n.link)}"><b>${esc(n.title)}</b><p>${esc(n.body)}</p><span class="small muted">${InstantLabel(n.source_occurred_at)}${n.quiet?' · 静音通知':''}</span></a>${n.read_at?badge('已读','plain'):`${badge('未读')}<button data-domain-ui="button" data-domain-variant="ghost" data-domain-size="sm" data-one="${esc(n.id)}">标为已读</button>`}</div>`).join('')||(unread?'<p class="small muted">没有未读消息了。</p>':'<p class="small muted">还没有通知。交流和生活中的实际事件会在这里产生记录。</p>')}</div>${CursorPager({more:!!page.next_cursor,previous:at>0,label:'通知'})}<div class="row"><button data-domain-ui="button" data-domain-variant="outline" data-domain-size="sm" data-read-all ${page.unreadCount===0?'disabled':''}>将截至本次读取的通知全部标为已读</button><button data-domain-ui="button" data-domain-variant="outline" data-domain-size="sm" data-reload>重新读取</button></div><p role="status" data-feedback>${esc(feedback)}</p></div><div data-domain-ui="card" class="card"><h3>需要你决定</h3><div data-pending></div><a data-domain-ui="button" data-domain-variant="outline" data-domain-size="default" href="#${pendingInboxPath()}">按角色查看全部待处理 →</a></div></div>`;
    const pendingBox=el.querySelector('[data-pending]'),fid=ctx.query.charId||'';pendingBox.insertAdjacentHTML('beforebegin',`<nav class="row" aria-label="待处理角色筛选"><a data-domain-ui="button" data-domain-variant="${!fid?'default':'outline'}" data-domain-size="sm" href="#/inbox?tab=${unread?'未读':'全部'}">所有角色</a>${store.list('characters').map(c=>`<a data-domain-ui="button" data-domain-variant="${fid===c.id?'default':'outline'}" data-domain-size="sm" href="#/inbox?tab=${unread?'未读':'全部'}&charId=${encodeURIComponent(c.id)}">${esc(c.name)}</a>`).join('')}</nav>`);
    const pending=mountPendingGroups(pendingBox,{alive,compact:true,fid});
    const execute=async(button,run)=>{button.disabled=true;try{await run();feedback='已读';feedback+=await refreshChrome();if(alive())await reload();}catch(error){if(alive()){el.querySelector('[data-feedback]').textContent=errorMessage(error);button.disabled=false;}}};
    el.querySelectorAll('[data-one]').forEach(b=>b.onclick=()=>execute(b,()=>operationsClient.readNotification(b.dataset.one)));
    el.querySelector('[data-read-all]').onclick=e=>execute(e.target,()=>operationsClient.readAllNotifications(page.as_of));
    el.querySelector('[data-reload]').onclick=()=>{feedback='已重新读取实际记录。';void reload();};
    bindCursorPager(el,{next:()=>{cursors[++at]=page.next_cursor;void reload();},previous:()=>{at--;void reload();}});
    return()=>pending.dispose();
  });
}
export function renderRealDiag(el,ctx){return renderRealDiagnosticHome(el,ctx);}
