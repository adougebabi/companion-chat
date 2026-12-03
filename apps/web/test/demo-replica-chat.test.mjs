import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from './support/module-server.mjs';
import {fileURLToPath} from 'node:url';
import {React,act,installDOM,mountReact} from './helpers/react-dom.mjs';
const env=installDOM(),vite=await createServer({root:fileURLToPath(new URL('../',import.meta.url)),appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
test.after(async()=>{await vite.close();env.restore();});
const {default:History}=await vite.ssrLoadModule('/src/react-app/shared/ConversationHistory.tsx');
const time='2026-10-27T02:00:00Z',row=(id,text)=>({id,conversationId:id,kind:'assistant',text,createdAt:time}),session=id=>({conversation:{id,title:'会话 '+id,createdAt:time},unreadCount:0});
const button=(root,text)=>[...root.querySelectorAll('button')].find(node=>node.textContent===text);
function workspace(){return {state:{session:{actorId:'owner'}},isCurrent:()=>true,current:{value:{id:'role',name:'林青'}},currentScope:()=>JSON.stringify(['owner','role']),client:{conversationDirectory:async()=>({items:[session('A'),session('B')],currentConversationId:'A',nextCursor:''}),messages:async id=>({messages:[row(id,'正文 '+id)],nextBeforeSequence:null}),searchConversationMessages:async()=>({items:[],nextCursor:''}),selectDirectConversation:async()=>{}},openConversation:async()=>{}};}
const historyMessageBodies='[data-history-record] > p, [data-history-record] > [data-chat-reply]';
test('history browsing discards late session reads and closing never selects a conversation',async()=>{
 const w=workspace();let finish,selected=0,closed=0;w.client.messages=id=>id==='B'?new Promise(resolve=>{finish=resolve;}):Promise.resolve({messages:[row(id,'正文 '+id)]});w.client.selectDirectConversation=async()=>selected++;
 const v=await mountReact(vite,History,{workspace:w,props:{onClose:()=>closed++}});
 try{
  await v.flush();const dialog=document.querySelector('[role=dialog]');assert.match(dialog.textContent,/正文 A/);
  await v.click([...dialog.querySelectorAll('.companion-history-list button')].find(node=>node.textContent.startsWith('会话 B')));
  await v.click([...dialog.querySelectorAll('.companion-history-list button')].find(node=>node.textContent.startsWith('会话 A')));
  await act(async()=>finish({messages:[row('late','不应出现的旧结果')]}));await v.flush();assert.match(dialog.textContent,/正文 A/);assert.doesNotMatch(dialog.textContent,/不应出现/);assert.equal(selected,0);
  await act(async()=>document.dispatchEvent(new window.KeyboardEvent('keydown',{key:'Escape',bubbles:true})));assert.equal(closed,1);assert.equal(selected,0);
 }finally{await v.dispose();}
});
test('the shared session list retains complete long titles, paginates the directory and marks only the chosen reading session',async()=>{
 const w=workspace(),reads=[],title='过去在书店聊过的那些日常与想慢慢继续的话题'.repeat(5)+'unbroken-title-0123456789abcdef';
 const second={...session('B'),conversation:{...session('B').conversation,title}};
 w.client.conversationDirectory=async(fid,options)=>{reads.push({fid,...options});return {items:options.cursor?[session('A'),second]:[session('A')],currentConversationId:'A',nextCursor:options.cursor?'':'next-directory'};};
 w.client.selectDirectConversation=async()=>assert.fail('browsing the list must not select the active chat');
 const v=await mountReact(vite,History,{workspace:w,props:{onClose(){}}});
 try{
  const dialog=document.querySelector('[role=dialog]'),list=dialog.querySelector('[data-ui-record-list][aria-label="会话列表"]');
  assert.equal(list.tagName,'UL');assert.equal(list.children.length,1);assert.equal(list.querySelector('button').getAttribute('aria-pressed'),'true');
  await v.click(button(dialog,'加载更多会话'));
  assert.deepEqual(reads.map(value=>value.cursor||''),['','next-directory']);assert.equal(list.children.length,2);
  const choices=[...list.querySelectorAll('button')];assert.equal(choices[1].querySelector('strong').textContent,title);
  await v.click(choices[1]);assert.equal(choices[0].getAttribute('aria-pressed'),'false');assert.equal(choices[1].getAttribute('aria-pressed'),'true');
  assert.match(dialog.querySelector('.companion-history-reading').textContent,/正文 B/);assert.equal(button(dialog,'加载更多会话'),undefined);
 }finally{await v.dispose();}
});
test('history navigation moves only the shared reading body, restores keyboard targets and never selects or rereads a session',async()=>{
 const w=workspace();let reads=0,switches=0;w.client.messages=async()=>{reads++;return {messages:[row('kept','保留原消息')],nextBeforeSequence:null};};w.client.selectDirectConversation=async()=>switches++;
 const v=await mountReact(vite,History,{workspace:w,props:{onClose(){}}});
 try{
  const d=document.querySelector('[role=dialog]'),body=d.querySelector('[data-responsive-sheet-part=body]'),before=d.querySelector('[data-history-record]').textContent,scrolls=[];
  Object.defineProperties(body,{scrollHeight:{configurable:true,value:6700},clientHeight:{configurable:true,value:500}});
  body.scrollTo=options=>{scrolls.push(options);body.scrollTop=Math.max(0,Math.min(6200,options.top));};
  await act(async()=>body.dispatchEvent(new window.Event('scroll')));await v.flush();
  assert.equal(button(d,'回到顶部').disabled,true);assert.equal(button(d,'前往底部').disabled,false);
  await v.input(d.querySelector('input'),'尚未提交的搜索');await v.click(button(d,'前往底部'));
  assert.equal(body.scrollTop,6200);assert.equal(document.activeElement,d.querySelector('[data-history-end]'));assert.equal(button(d,'前往底部').disabled,true);
  await v.click(button(d,'回到顶部'));assert.equal(body.scrollTop,0);assert.equal(document.activeElement,d.querySelector('[aria-label="会话历史内容"]'));
  assert.equal(d.querySelector('input').value,'尚未提交的搜索');assert.equal(d.querySelector('[data-history-record]').textContent,before);
  assert.deepEqual(scrolls,[{top:6700,behavior:'instant'},{top:0,behavior:'instant'}]);assert.equal(reads,1);assert.equal(switches,0);
 }finally{await v.dispose();}
});
test('history retries the exact failed search cursor while retaining previous rows and newer unsubmitted query',async()=>{
 const w=workspace(),calls=[];let failed=false;
 w.client.searchConversationMessages=async(id,q,options)=>{calls.push({id,q,...options});if(options.cursor&&!failed){failed=true;throw Error('历史读取失败');}return {items:[row(options.cursor?'older':'newer',options.cursor?'更早的匹配':'原来的匹配')],nextCursor:options.cursor?'':'cursor-original'};};
 const v=await mountReact(vite,History,{workspace:w,props:{onClose(){}}});
 try{
  const dialog=document.querySelector('[role=dialog]'),input=dialog.querySelector('input');await v.input(input,'原搜索');await v.click(button(dialog,'搜索'));
  const reading=dialog.querySelector('.companion-history-reading'),more=button(dialog,'加载更多消息');
  assert.equal(reading.lastElementChild,more,'search appends results, so its pagination follows the loaded records');
  assert.ok(reading.querySelector('[data-history-record]').compareDocumentPosition(more)&window.Node.DOCUMENT_POSITION_FOLLOWING);
  await v.click(more);assert.match(dialog.textContent,/原来的匹配/);assert.match(dialog.textContent,/历史读取失败/);
  await v.input(input,'尚未提交的新搜索');await v.click(button(dialog,'重新读取历史'));assert.deepEqual(calls[2],calls[1]);assert.equal(calls[2].cursor,'cursor-original');assert.equal(calls[2].q,'原搜索');assert.equal(input.value,'尚未提交的新搜索');assert.match(dialog.textContent,/原来的匹配/);assert.match(dialog.textContent,/更早的匹配/);
  assert.deepEqual([...dialog.querySelectorAll(historyMessageBodies)].map(p=>p.textContent),['原来的匹配','更早的匹配'],'search pagination preserves the server result order');
 }finally{await v.dispose();}
});
test('a failed session change discards the previous session rows and cursor before retrying the new first page',async()=>{
 const w=workspace(),calls=[];let fail=true;
 w.client.messages=async(id,before)=>{calls.push([id,before]);if(id==='B'&&fail){fail=false;throw Error('会话暂时无法读取');}return {messages:[row(id+(before?'older':''),'正文 '+id+(before?' 更早':''))],nextBeforeSequence:before?null:id==='A'?101:51};};
 const v=await mountReact(vite,History,{workspace:w,props:{onClose(){}}});
 try{
  const d=document.querySelector('[role=dialog]');assert.match(d.textContent,/正文 A/);assert.ok(button(d,'加载更多消息'));
  await v.click([...d.querySelectorAll('.companion-history-list button')].find(node=>node.textContent.startsWith('会话 B')));
  assert.doesNotMatch(d.textContent,/正文 A/);assert.equal(button(d,'加载更多消息'),undefined);assert.match(d.textContent,/会话暂时无法读取/);
  await v.click(button(d,'重新读取历史'));assert.match(d.textContent,/正文 B/);await v.click(button(d,'加载更多消息'));
  assert.deepEqual(calls,[['A',undefined],['B',undefined],['B',undefined],['B',51]]);assert.doesNotMatch(d.textContent,/正文 A/);assert.match(d.textContent,/正文 B 更早/);assert.equal(button(d,'加载更多消息'),undefined);
 }finally{await v.dispose();}
});
test('a failed older page retains history and focuses feedback inside the shared body, separate from resume',async()=>{
 const w=workspace(),calls=[];let fail=true;
 w.client.messages=async(id,before)=>{calls.push([id,before]);if(before&&fail){fail=false;throw Object.assign(Error('更早消息暂时无法读取'),{code:'history_temporarily_unavailable',status:503});}return {messages:[row(before?'older':'retained',before?'恢复后的更早记录':'已经读到的原记录')],nextBeforeSequence:before?null:51};};
 const v=await mountReact(vite,History,{workspace:w,props:{onClose(){}}});
 try{
  const dialog=document.querySelector('[role=dialog]'),body=dialog.querySelector('[data-responsive-sheet-part=body]'),footer=dialog.querySelector('[data-responsive-sheet-part=footer]');
  assert.ok(body);assert.ok(footer);assert.ok(footer.contains(button(dialog,'继续这段对话')));
  await v.click(button(dialog,'加载更多消息'));
  const feedback=dialog.querySelector('[data-history-read-error]');
  assert.equal(document.activeElement,feedback);assert.ok(body.contains(feedback));assert.ok(!footer.contains(feedback));
  assert.match(body.textContent,/已经读到的原记录/);assert.match(feedback.textContent,/更早的对话记录暂时无法读取，请重试。/);assert.doesNotMatch(feedback.textContent,/服务暂时无法连接|history_temporarily_unavailable/);
  await v.input(dialog.querySelector('input'),'保留的新搜索草稿');await v.click(button(feedback,'重新读取历史'));
  assert.deepEqual(calls,[['A',undefined],['A',51],['A',51]]);assert.equal(dialog.querySelector('[data-history-read-error]'),null);
  assert.equal(dialog.querySelector('input').value,'保留的新搜索草稿');assert.match(body.textContent,/已经读到的原记录/);assert.match(body.textContent,/恢复后的更早记录/);
 }finally{await v.dispose();}
});
test('a failed new search never presents an old search page or cursor as its results',async()=>{
 const w=workspace(),calls=[];let fail=true;
 w.client.searchConversationMessages=async(id,q,options)=>{calls.push({q,...options});if(q==='新搜索'&&fail){fail=false;throw Error('搜索暂时无法读取');}return {items:[row(q,`${q}的匹配`)],nextCursor:q==='旧搜索'?'old-search-cursor':''};};
 const v=await mountReact(vite,History,{workspace:w,props:{onClose(){}}});
 try{
  const d=document.querySelector('[role=dialog]'),input=d.querySelector('input');await v.input(input,'旧搜索');await v.click(button(d,'搜索'));assert.match(d.textContent,/旧搜索的匹配/);
  await v.input(input,'新搜索');await v.click(button(d,'搜索'));assert.doesNotMatch(d.textContent,/旧搜索的匹配/);assert.equal(button(d,'加载更多消息'),undefined);
  await v.input(input,'尚未提交的搜索');await v.click(button(d,'重新读取历史'));assert.deepEqual(calls,[{q:'旧搜索',limit:50},{q:'新搜索',limit:50},{q:'新搜索',limit:50}]);assert.equal(input.value,'尚未提交的搜索');assert.match(d.textContent,/新搜索的匹配/);assert.doesNotMatch(d.textContent,/正文 A|旧搜索的匹配/);
 }finally{await v.dispose();}
});
test('history reading prepends every older page in chronological order and deduplicates overlapping boundaries',async()=>{
 const w=workspace(),calls=[];w.client.messages=async(id,before)=>{calls.push(before);const last=before?before-1:120,first=Math.max(1,last-49),messages=Array.from({length:last-first+1},(_,i)=>row(String(first+i),'完整历史 '+(first+i)));if(before)messages.push(row(String(before),'完整历史 '+before));return {messages,nextBeforeSequence:first>1?first:null};};
 const v=await mountReact(vite,History,{workspace:w,props:{onClose(){}}});
 try{
  const d=document.querySelector('[role=dialog]'),reading=d.querySelector('.companion-history-reading');
  assert.equal(reading.firstElementChild,button(d,'加载更多消息'),'older history is requested before the loaded slice');
  await v.click(button(d,'加载更多消息'));
  assert.equal(reading.firstElementChild,button(d,'加载更多消息'),'the control stays above the newly prepended slice');
  assert.deepEqual([...d.querySelectorAll(historyMessageBodies)].map(p=>p.textContent),Array.from({length:100},(_,i)=>'完整历史 '+(i+21)));
  await v.click(button(d,'加载更多消息'));assert.deepEqual(calls,[undefined,71,21]);assert.equal(d.querySelectorAll(historyMessageBodies).length,120);assert.equal(new Set([...d.querySelectorAll(historyMessageBodies)].map(p=>p.textContent)).size,120);assert.deepEqual([...d.querySelectorAll(historyMessageBodies)].map(p=>p.textContent),Array.from({length:120},(_,i)=>'完整历史 '+(i+1)));assert.match(d.textContent,/完整历史 1\b/);assert.equal(button(d,'加载更多消息'),undefined);
 }finally{await v.dispose();}
});
test('history directory failure recovers the directory and only explicit resume switches a real session',async()=>{
 const w=workspace();let reads=0,switches=[],closed=0;w.client.conversationDirectory=async()=>{if(++reads===1)throw Error('目录读取失败');return {items:[session('A')],currentConversationId:'A',nextCursor:''};};w.client.selectDirectConversation=async(fid,id)=>switches.push([fid,id]);
 const v=await mountReact(vite,History,{workspace:w,props:{onClose:()=>closed++}});
 try{const dialog=document.querySelector('[role=dialog]');assert.match(dialog.textContent,/目录读取失败/);await v.click(button(dialog,'重新读取历史'));assert.equal(reads,2);assert.match(dialog.textContent,/正文 A/);assert.equal(switches.length,0);await v.click(button(dialog,'继续这段对话'));assert.deepEqual(switches,[['role','A']]);assert.equal(closed,1);}finally{await v.dispose();}
});
test('history cannot search before the initial directory completes and cannot dismiss an in-flight selection',async()=>{
 const w=workspace();let finishDirectory,finishSelection,closed=0,opened=0,searches=0;
 w.client.conversationDirectory=()=>new Promise(resolve=>{finishDirectory=resolve;});w.client.selectDirectConversation=()=>new Promise(resolve=>{finishSelection=resolve;});w.client.searchConversationMessages=async()=>{searches++;return {items:[],nextCursor:''};};w.openConversation=async()=>opened++;
 const v=await mountReact(vite,History,{workspace:w,props:{onClose:()=>closed++}});
 try{let dialog=document.querySelector('[role=dialog]');assert.equal(button(dialog,'搜索').disabled,true);await v.input(dialog.querySelector('input'),'预先输入');await act(async()=>dialog.querySelector('form').dispatchEvent(new window.Event('submit',{bubbles:true,cancelable:true})));assert.equal(searches,0);await act(async()=>finishDirectory({items:[session('A')],currentConversationId:'A',nextCursor:''}));await v.flush();await v.click(button(dialog,'继续这段对话'));assert.equal(button(dialog,'关闭'),undefined);await act(async()=>document.dispatchEvent(new window.KeyboardEvent('keydown',{key:'Escape',bubbles:true})));assert.equal(closed,0);assert.ok(document.querySelector('[role=dialog]'));await act(async()=>finishSelection({}));await v.flush();assert.equal(opened,1);assert.equal(closed,1);}finally{await v.dispose();}
});
test('a confirmed selection still reconciles the active Owner and role after its history view unmounts',async()=>{
 const w=workspace();let finish,opened=0;w.client.selectDirectConversation=()=>new Promise(resolve=>finish=resolve);w.openConversation=async()=>opened++;const v=await mountReact(vite,History,{workspace:w,props:{onClose(){}}});await v.click(button(document.querySelector('[role=dialog]'),'继续这段对话'));await v.dispose();await act(async()=>finish({}));assert.equal(opened,1);
});

test('source messages read the exact original anchor, retry the same read and never resume another conversation',async t=>{
 const w=workspace(),calls=[];let fail=true;
 w.client.conversationMessage=async(id,message)=>{calls.push(['anchor',id,message]);if(fail){fail=false;throw Error('source unavailable');}return {...row(message,'原交流正文'),conversationId:id,sequence:41};};
 w.client.messages=async(id,before)=>{calls.push(['messages',id,before]);return {messages:[{...row('previous','此前的原交流'),conversationId:id,sequence:40}],nextBeforeSequence:40};};
 w.client.selectDirectConversation=async()=>assert.fail('source reading must not resume');
 const v=await mountReact(vite,History,{workspace:w,props:{onClose(){},initialConversationId:'B',initialMessageId:'anchor'}});
 try{
  const d=document.querySelector('[role=dialog]'),anchors=[];
  t.mock.method(window.HTMLElement.prototype,'scrollIntoView',function(){if(this.getAttribute('aria-label')==='来源消息')anchors.push(this);});
  assert.match(d.textContent,/暂时/);await v.input(d.querySelector('input'),'尚未提交的搜索');await v.click(button(d,'重新读取历史'));assert.deepEqual(calls,[['anchor','B','anchor'],['anchor','B','anchor'],['messages','B',42]]);assert.equal(d.querySelector('input').value,'尚未提交的搜索');assert.match(d.querySelector('[aria-label="来源消息"]').textContent,/原交流正文/);assert.match(d.textContent,/此前的原交流/);assert.equal(anchors.length,1);
  const body=d.querySelector('[data-responsive-sheet-part=body]');Object.defineProperties(body,{scrollHeight:{configurable:true,value:1000},clientHeight:{configurable:true,value:300}});body.scrollTop=100;body.scrollTo=({top})=>{body.scrollTop=Math.min(700,top);};
  await act(async()=>body.dispatchEvent(new window.Event('scroll')));await v.flush();await v.click(button(d,'回到顶部'));await v.click(button(d,'加载更多消息'));
  assert.deepEqual(calls.at(-1),['messages','B',40]);assert.equal(anchors.length,1,'a user navigation command is not undone by another page read');
 }finally{await v.dispose();}
});

test('a source outside the first directory page waits for its own role membership and rejects a foreign anchor',async()=>{
 const w=workspace(),calls=[];
 w.client.conversationDirectory=async(fid,options)=>({items:[session(options.cursor?'B':'A')],currentConversationId:'A',nextCursor:options.cursor?'':'next-directory'});
 w.client.conversationMessage=async(id,message)=>{calls.push([id,message]);return {...row(message,'不能展示的外来正文'),conversationId:'foreign',sequence:1};};
 w.client.messages=async()=>assert.fail('foreign anchor must not read a message page');
 const v=await mountReact(vite,History,{workspace:w,props:{onClose(){},initialConversationId:'B',initialMessageId:'anchor'}});
 try{const d=document.querySelector('[role=dialog]');assert.equal(calls.length,0);assert.match(d.textContent,/来源会话尚未/);await v.click(button(d,'加载更多会话'));assert.deepEqual(calls,[['B','anchor']]);assert.match(d.textContent,/来源消息与原会话不匹配/);assert.doesNotMatch(d.textContent,/不能展示的外来正文/);}finally{await v.dispose();}
});

test('history filters assistant protocol and preserves the original user Markdown',async()=>{
 const w=workspace();w.client.messages=async()=>({messages:[{...row('user','# 认知\n这是我的原文。'),kind:'user'},row('assistant','# 回复\n我听着呢。\n# 认知\n私密认知\n# 事务记录\n使用工具：无')]});
 const v=await mountReact(vite,History,{workspace:w,props:{onClose(){}}});
 try{const messages=document.querySelectorAll(historyMessageBodies);assert.equal(messages[0].textContent,'# 认知\n这是我的原文。');assert.equal(messages[1].textContent,'我听着呢。');assert.doesNotMatch(messages[1].textContent,/私密认知|事务记录|使用工具|# 回复/);}finally{await v.dispose();}
});
