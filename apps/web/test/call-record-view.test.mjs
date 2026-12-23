import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from './support/module-server.mjs';
import {fileURLToPath} from 'node:url';
import {mountReact,installDOM} from './helpers/react-dom.mjs';
import {callInputView,callOutputView,callFieldLabel,callEnumLabel,promptSections} from '../src/approved-ui/call-record-presentation.mjs';
const env=installDOM(),vite=await createServer({root:fileURLToPath(new URL('../',import.meta.url)),appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
test.after(async()=>{await vite.close();env.restore();});
const load=path=>vite.ssrLoadModule('/src/'+path),button=(host,text)=>[...host.querySelectorAll('button')].find(n=>n.textContent.trim()===text);

// Shape stored by the provider for wardrobe preparation: one composed system
// message ("# 运行协议" / "# 行动规则") and the task data as a JSON string.
const wardrobeInput={select_only:true,persona:{identity:{name:'林夏希',occupation:'插画师'},preferences:{style_preferences:'简洁舒适'}},current_life:{timezone:'Asia/Shanghai',current_time:'2026-12-01 09:00',world_effects:[]},current_appearance:{item_refs:['item-shoes'],wearing_state:''},registered_items:[{id:'item-shoes',description:'平底帆布鞋',slot:'shoes',clothing_type:'shoes',seasons:[],ownership:'owned',availability:'available',source_verified:true},{id:'item-jeans',description:'直筒牛仔裤',slot:'lower_body',clothing_type:'lower_body',seasons:['autumn','winter'],ownership:'borrowed',availability:'unavailable',source_verified:true,future_flag:'x'}],plans:[{name:'通勤',tags:['工作日'],item_refs:['item-shoes','item-jeans'],unusable_item_refs:[]}]};
const wardrobePrompt=[{role:'system',content:'# 运行协议\n\n只依据记录回答。\n\n# 行动规则\n\n你负责虚构角色的初始衣柜准备。\n## 子规则\n完整主体覆盖。'},{role:'user',content:JSON.stringify(wardrobeInput)}];
const wardrobeResult={items:[],plans:[],wear_item_refs:['item-shoes'],reason:'天气未知，选择通用搭配。'};
const wardrobeResponse={text:JSON.stringify(wardrobeResult),structured:wardrobeResult,normalized_fields:['plans']};

test('labels: known fields in Chinese, unknown keep stored key, enums keep original value',()=>{
 assert.deepEqual(callFieldLabel('availability'),{label:'可用状态',known:true});
 assert.deepEqual(callFieldLabel('future_flag'),{label:'future_flag',known:false});
 assert.equal(callEnumLabel('availability','available'),'可用（available）');
 assert.equal(callEnumLabel('clothing_type','lower_body'),'下装（lower_body）');
 assert.equal(callEnumLabel('availability','some_new_state'),null);
});

test('prompt: rule text splits on top-level headings, task data is parsed',()=>{
 assert.deepEqual(promptSections('前言\n# 运行协议\n甲\n## 子\n乙\n# 行动规则\n丙').map(s=>s.title),['','运行协议','行动规则']);
 const view=callInputView(wardrobePrompt);
 assert.equal(view.blocks[0].kind,'sections');
 assert.match(view.blocks[0].sections[1].text,/## 子规则/,'sub-headings stay inside their section');
 assert.equal(view.blocks[1].kind,'data');
 assert.deepEqual(view.blocks[1].data,wardrobeInput);
 assert.deepEqual(callInputView({messages:wardrobePrompt,model:'m'}).envelope,{model:'m'});
});

test('output: structured result is primary, duplicate JSON text noted, other fields kept',()=>{
 const view=callOutputView(wardrobeResponse);
 assert.equal(view.resultSource,'structured');
 assert.deepEqual(view.result,wardrobeResult);
 assert.deepEqual(view.details,{normalized_fields:['plans']});
 assert.ok(view.textNote);
 assert.deepEqual(callOutputView({choices:[{message:{content:'{"a":1}'}}],usage:{total_tokens:3}}).result,{a:1});
 assert.equal(callOutputView({text:'纯文本'}).result,'纯文本');
});

test('wardrobe call renders grouped, labelled input and summary-first output without 其他内容',async()=>{
 const {CallInputView,CallOutputView}=await load('react-app/shared/CallRecordView.tsx');
 const input=await mountReact(vite,CallInputView,{props:{value:wardrobePrompt}});
 try{
  const host=input.host,text=host.textContent;
  assert.doesNotMatch(text,/其他内容/);
  assert.deepEqual([...host.querySelectorAll('.call-record-rule .disclosure-summary')].map(n=>n.textContent.replace(/\d+ 字$/,'')),['运行协议','行动规则']);
  assert.doesNotMatch(text,/你负责虚构角色的初始衣柜准备/,'rule sections start collapsed');
  await input.click(button(host,[...host.querySelectorAll('.call-record-rule .disclosure-summary')][1].textContent.trim()));
  assert.match(host.textContent,/你负责虚构角色的初始衣柜准备/);
  const groups=[...host.querySelectorAll('.call-record-group>h4')].map(n=>n.textContent);
  assert.deepEqual(groups.map(g=>g.replace(/\d+ (项|个字段)$/,'')),['任务参数','人物资料','当前生活','当前穿戴','物品目录','方案']);
  const catalog=host.querySelector('[data-field=registered_items]');
  const rows=[...catalog.querySelectorAll('.call-record-item')];
  assert.equal(rows.length,2,'one row per catalogue item');
  assert.match(rows[0].textContent,/平底帆布鞋/);assert.match(rows[0].textContent,/item-shoes/);assert.match(rows[0].textContent,/可用（available）/);assert.match(rows[0].textContent,/鞋履（shoes）/);
  assert.match(rows[1].textContent,/下装（lower_body）/);assert.match(rows[1].textContent,/不可用（unavailable）/);assert.match(rows[1].textContent,/秋（autumn）/);
  assert.match(rows[1].textContent,/future_flag/,'unknown field keeps its stored key');
  assert.doesNotMatch(rows[0].textContent,/适用季节/,'empty values are omitted');
  assert.match(host.querySelector('[data-field=plans]').textContent,/平底帆布鞋.*item-shoes.*直筒牛仔裤.*item-jeans/,'plan references resolve to catalogue items');
  assert.match(host.textContent,/仅选择穿搭是/);
  assert.match(host.textContent,/另有 \d+ 个字段为空|当前生活/);
 }finally{await input.dispose();}
 const output=await mountReact(vite,CallOutputView,{props:{value:wardrobeResponse,input:wardrobePrompt}});
 try{
  const text=output.host.textContent;
  assert.doesNotMatch(text,/其他内容/);
  const labels=[...output.host.querySelectorAll('.call-record-summary>div>dt')].map(n=>n.textContent);
  assert.deepEqual(labels.map(l=>l.replace(/\d+ 项$/,'')),['选择依据','拟穿戴引用']);
  assert.match(text,/天气未知，选择通用搭配。/);
  assert.match(text,/平底帆布鞋.*item-shoes/);
  assert.match(text,/响应详情/);
 }finally{await output.dispose();}
});

test('another task (schedule generation) uses the same view; unknown keys stay raw',async()=>{
 const {CallInputView,CallOutputView}=await load('react-app/shared/CallRecordView.tsx');
 const prompt=[{role:'system',content:'# 运行协议\n\n按记录生成日程。'},{role:'user',content:JSON.stringify({date:'2026-12-01',persona:{identity:{name:'林夏希'}},existing_items:[{title:'上午画稿',start_at:'09:00',end_at:'11:00'}]})}];
 const input=await mountReact(vite,CallInputView,{props:{value:prompt}});
 try{
  assert.doesNotMatch(input.host.textContent,/其他内容/);
  assert.match(input.host.textContent,/date/);assert.match(input.host.textContent,/existing_items/);
  const row=input.host.querySelector('[data-field=existing_items] .call-record-item');
  assert.match(row.textContent,/上午画稿.*开始时间.*09:00.*结束时间.*11:00/);
 }finally{await input.dispose();}
 const output=await mountReact(vite,CallOutputView,{props:{value:{text:'{"items":[{"title":"午饭","start_at":"12:00"}],"summary":"按习惯安排"}',structured:{items:[{title:'午饭',start_at:'12:00'}],summary:'按习惯安排'}}}});
 try{
  const labels=[...output.host.querySelectorAll('.call-record-summary>div>dt')].map(n=>n.textContent.replace(/\d+ 项$/,''));
  assert.deepEqual(labels,['摘要','条目'],'wardrobe-only labels are not applied to other tasks');
 }finally{await output.dispose();}
});

test('task call round offers a raw JSON toggle with the exact stored value',async()=>{
 const {default:RawContent}=await load('react-app/shared/RawContent.tsx');
 const {CallInputView}=await load('react-app/shared/CallRecordView.tsx');
 const {createElement}=await import('react');
 const v=await mountReact(vite,RawContent,{props:{label:'输入',value:wardrobePrompt,missing:'未记录输入',rawToggle:true,children:createElement(CallInputView,{value:wardrobePrompt})}});
 try{
  assert.equal(v.host.querySelector('pre'),null);
  await v.click(button(v.host,'查看原始 JSON'));
  assert.equal(v.host.querySelector('pre').textContent,JSON.stringify(wardrobePrompt,null,2));
  await v.click(button(v.host,'查看可读视图'));
  assert.equal(v.host.querySelector('pre'),null);
  assert.ok(v.host.querySelector('[data-testid=call-input]'));
 }finally{await v.dispose();}
});

test('CallInputView renders request tools with Chinese labels and secondary internal name (T-405)',async()=>{
 const {CallInputView}=await load('react-app/shared/CallRecordView.tsx');
 const input=await mountReact(vite,CallInputView,{props:{value:{messages:[{role:'user',content:'你好'}],model:'fallback-model',tools:[{type:'function',function:{name:'capability_catalog',description:'查询当前可用能力',parameters:{type:'object',properties:{names:{type:'array'}}}}}]}}});
 try{
  const text=input.host.textContent;
  assert.match(text,/可用工具/);
  assert.match(text,/能力目录查询/);
  assert.equal(input.host.querySelector('.call-record-key'),null);
 }finally{await input.dispose();}
});
