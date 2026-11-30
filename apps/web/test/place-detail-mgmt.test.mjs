import test from 'node:test';
import assert from 'node:assert/strict';
import {approvedRoute} from '../src/approved-ui/routing.mjs';
import {configureDomainService} from '../src/v3/proto/services.js';
import {get, replaceSnapshot} from '../src/v3/proto/store.js';
import {installDOM} from './helpers/react-dom.mjs';
import {placeView} from '../src/v3/providers/world.ts';

const fid = 'fluctlight_reader';
const world = {id: 'world_reading', name: '雨巷'};
const place = {
  id: 'place_0ce8fbe79c3d7da39219d88485429f28',
  world_id: world.id,
  name: '雨巷书屋',
  alias: '窗边书房',
  desc: '窗边摆着阅读灯 & 花瓶。',
  floor: '二楼',
  atmosphere: '  ',
  furniture: ['木书桌 <靠窗>'],
  source_resource_id: 'res_reading_room',
  revision: 7893,
  source_ref: 'req_place_source',
  idempotency_key: 'retry-reading-room',
  metrics: {latency: 9281},
};

async function mount(t, {record = place, resource, includeRaw = true} = {}) {
  const env = installDOM();
  const previous = get();
  const host = document.body.appendChild(document.createElement('main'));
  const projection = placeView(record);
  let dispose;
  t.after(() => { dispose?.(); replaceSnapshot(previous); env.restore(); });
  replaceSnapshot({
    ...previous,
    characters: {[fid]: {id: fid, worldId: world.id, locationId: 'place_unresolved'}},
    worlds: {[world.id]: world},
    places: {[place.id]: projection},
    resources: resource ? {[resource.id]: resource} : {},
  });
  configureDomainService('world', {refresh: async charId => {
    assert.equal(charId, fid);
    return includeRaw ? {places: [record]} : {};
  }});
  const route = approvedRoute(`#/c/${fid}/world/place/${place.id}`);
  assert.equal(route.feature.render, 'renderPlace');
  const render = await route.feature.load();
  dispose = render(host, {charId: route.fid, params: route.feature.params});
  await new Promise(resolve => setImmediate(resolve));
  return host;
}

function assertDownload(host, expected) {
  assert.doesNotMatch(host.textContent, /place_|res_reading_room|req_place_source|retry-reading-room|7893|9281|\b(?:id|revision|source_ref|idempotency_key|metrics)\b|版本|尚未记录|尚未补充|无真实 ID/i);
  const links = host.querySelectorAll('a[download]');
  assert.equal(links.length, 1);
  const [download] = links;
  assert.equal(download.textContent, '原始地点记录（诊断）');
  assert.equal(download.download, 'fluctlight-record.json');
  const prefix = 'data:application/json;charset=utf-8,';
  const href = download.getAttribute('href');
  assert.ok(href.startsWith(prefix));
  assert.deepEqual(JSON.parse(decodeURIComponent(href.slice(prefix.length))), expected);
}

test('地点详情省略空管理折叠并下载含原始 ID 的完整地点记录', async t => {
  const host = await mount(t);
  assert.equal(host.querySelector('h2').textContent, '窗边书房');
  assert.match(host.textContent, /正式名称：雨巷书屋/);
  assert.match(host.textContent, /窗边摆着阅读灯 & 花瓶。/);
  assert.match(host.textContent, /还不确定角色现在在哪里。/);
  assert.doesNotMatch(host.textContent, /位置是未知/);
  assert.deepEqual([...host.querySelectorAll('.reading-paper dt')].map(node => node.textContent), ['楼层', '陈设']);
  assert.deepEqual([...host.querySelectorAll('.reading-paper dd')].map(node => node.textContent), ['二楼', '木书桌 <靠窗>']);
  assert.equal(host.querySelector('details, pre, code'), null);
  assert.equal(host.querySelector(`a[href="#/c/${fid}/worlds/${world.id}/place/${place.id}/edit"]`).textContent, '编辑地点');
  assertDownload(host, place);
});

test('有可读定义的地点显示世界地点链接并保留诊断下载', async t => {
  const resource = {id: place.source_resource_id, name: '书房 <原始定义>'};
  const host = await mount(t, {resource});
  assert.equal(host.querySelector('details[data-test="mgmt"]'), null);
  const link = [...host.querySelectorAll('a')].find(node => node.textContent === place.name);
  assert.equal(link?.getAttribute('href'), `#/c/${fid}/world/place/${place.id}`);
  assert.equal(host.querySelector('a[href^="#/studio/"]'), null);
  assertDownload(host, place);
});

test('地点详情省略空摘要字段并在仅有现存地点记录时保留诊断下载', async t => {
  const record = {id: place.id, world_id: world.id, name: place.name, desc: ' ', floor: 'place_unresolved'};
  const host = await mount(t, {record, includeRaw: false});
  assert.equal(host.querySelector('h2').textContent, place.name);
  assert.equal(host.querySelector('.reading-paper, details'), null);
  assertDownload(host, JSON.parse(JSON.stringify(placeView(record))));
});

test('地点详情从真实适配器投影回到原始集合，只阅读有明确语义的文本并保留所有扩展',async t=>{
 const record={...place,
  furniture:[{name:'木书桌 <靠窗>',description:'阅读灯旁',customKey:{rawValue:'不得提升的中文'}},'书架',{label:'软椅',description:'软椅'},null,3,[{name:'不得递归的嵌套条目'}],{material:{rawValue:'不得提升的木材'}}],
  connections:[{label:'通往河畔的小路',description:'沿书店方向',unusualExtension:[1,2]},{description:'靠近楼梯 <转角>'}],
 };
 const before=structuredClone(record),host=await mount(t,{record});
 const facts=Object.fromEntries([...host.querySelectorAll('.reading-paper dt')].map(label=>{assert.equal(label.nextElementSibling?.tagName,'DD');return [label.textContent,label.nextElementSibling.textContent];}));
 assert.equal(facts['陈设'],'木书桌 <靠窗>（阅读灯旁）、书架、软椅');
 assert.equal(facts['连通说明'],'通往河畔的小路（沿书店方向）、靠近楼梯 <转角>');
 assert.equal(host.querySelector('script,img[onerror],details,pre,code'),null);
 assert.doesNotMatch(host.textContent,/customKey|rawValue|unusualExtension|不得提升|不得递归|\[object Object\]/);
 assertDownload(host,record);assert.deepEqual(record,before);
});

test('地点详情未知结构不冒充正文，投影降级也保留原集合供完整下载',async t=>{
 const record={...place,desc:'',floor:'',furniture:[{customKey:'keep-camel',material:{rawValue:'木'}}],connections:[{unusualExtension:[1,2],value:'不应递归显示的中文'}]};
 const before=structuredClone(record),host=await mount(t,{record,includeRaw:false});
 assert.equal(host.querySelector('.reading-paper'),null);
 assert.doesNotMatch(host.textContent,/customKey|rawValue|unusualExtension|不应递归|keep-camel|尚未记录|没有陈设/);
 const original=JSON.parse(JSON.stringify(placeView(record)));assertDownload(host,original);assert.deepEqual(record,before);
});

test('地点详情保留普通原文，可读化已序列化集合且不展示结构对象或内部标识',async t=>{
 const record={...place,furniture:JSON.stringify(['木书桌 <靠窗>',{name:'书架',customKey:'hidden'},{name:'res_hidden'}]),connections:'通往 [书房] 与 {窗边}，保持原文。'};
 const host=await mount(t,{record});
 const reading=host.querySelector('.reading-paper');
 assert.match(reading.textContent,/木书桌 <靠窗>、书架/);assert.match(reading.textContent,/通往 \[书房\] 与 \{窗边\}，保持原文。/);
 assert.doesNotMatch(reading.textContent,/customKey|res_hidden|hidden|\[\{/);assertDownload(host,record);
});

test('地点字段中的结构对象字符串不会作为正文输出，原字符串仍可完整下载',async t=>{
 const record={...place,desc:'',floor:'',furniture:'{"customKey":{"rawValue":"不应成为正文"}}',connections:'[{"unusualExtension":[1,2]}]'};
 const host=await mount(t,{record});
 assert.equal(host.querySelector('.reading-paper'),null);assert.doesNotMatch(host.textContent,/customKey|rawValue|unusualExtension|不应成为正文/);
 assertDownload(host,record);
});
