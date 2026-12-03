import test from 'node:test';
import assert from 'node:assert/strict';
import {reflectionReading} from '../src/approved-ui/memory-record-summary.mjs';
import {timezoneLabel,timezoneOptions} from '../src/v3/presentation-time.mjs';
import {catalogLabel} from '../src/v3/runtime-catalog.mjs';
import {errorMessage,readErrorMessage,errorRecord,olderHistoryReadMessage} from '../src/v3/domain-presentation.mjs';

test('foreign reflection uses recorded outcomes without treating processing as an applied change',()=>{
 const original='A single event log was received indicating a quiet conversation.';
 const record={summary:original,body:original,status:'applied',evidence_refs:['event:one','event:one'],source_refs:['event:one'],result:{status:'no_change',counts:{developing_self:{applied:0,rejected:0,deferred:0,no_change:1}}}};
 const before=structuredClone(record),reading=reflectionReading(record);
 assert.match(reading.text,/未产生新的调整/);
 assert.match(reading.text,/关联 1 条来源记录/);
 assert.match(reading.text,/1 项维持原状/);
 assert.doesNotMatch(reading.text,/2 条来源|调整已应用/);
 assert.deepEqual(reading.originals,[original]);
 assert.deepEqual(record,before);
 const missing=reflectionReading({summary:original,status:'applied'});
 assert.doesNotMatch(missing.text,/已应用|已完成|0 项|0 条/);
});

test('Chinese body and authoritative summary stay unchanged while foreign originals remain available',()=>{
 const original='The model kept the previous conclusion.';
 const reading=reflectionReading({summary:original,body:'她想先听完对方的想法。'});
 assert.equal(reading.text,'她想先听完对方的想法。');
 assert.deepEqual(reading.originals,[original]);
 assert.deepEqual(reflectionReading({summary:'以当前记录为准。',proposal:{summary:'较早的模型提议。'},body:'以当前记录为准。'}),{text:'以当前记录为准。',extra:[],originals:[]});
 assert.doesNotMatch(reflectionReading({summary:'no_change'}).text,/未产生新的调整/);
});

test('reading timezone labels and registered agent labels hide technical identifiers without changing values',()=>{
 assert.equal(timezoneLabel('Asia/Shanghai'),'北京时间');
 assert.equal(timezoneLabel('UTC'),'协调世界时');
 assert.equal(timezoneLabel('bad/timezone'),'时区未确认');
 assert.doesNotMatch(timezoneLabel('America/New_York'),/America\/New_York/);
 assert.equal(catalogLabel('agent','fluctlight-expression-learning'),'表达学习');
 assert.equal(catalogLabel('agent','world-event-generation'),'世界随机事件生成');
});

test('timezone choices preserve non-enumerated legal aliases and original values while their reading labels are Chinese',()=>{
 const choices=timezoneOptions('US/Eastern');
 assert.equal(choices.find(option=>option.value==='Asia/Shanghai').label,'北京时间');
 assert.equal(choices.find(option=>option.value==='UTC').label,'协调世界时');
 const alias=choices.find(option=>option.value==='US/Eastern');
 assert.ok(alias);assert.match(alias.label,/\p{Script=Han}/u);assert.doesNotMatch(alias.label,/US\/Eastern/);
 assert.equal(new Set(choices.map(option=>option.value)).size,choices.length);
 assert.ok(choices.every(option=>!option.label.includes(option.value)));
 assert.equal(timezoneOptions('not/a-zone')[0].value,'not/a-zone');
 assert.equal(timezoneOptions('not/a-zone')[0].label,'时区未确认','invalid drafts stay correctable without changing their stored value');
});

test('the exact history read error has the shared chat explanation while other failures retain their own meaning',()=>{
 const cause=Object.assign(Error('更早消息暂时无法读取'),{code:'history_temporarily_unavailable',status:503});
 const original=errorRecord(cause);
 assert.equal(errorMessage(cause),'更早的对话记录暂时无法读取，请重试。');
 assert.equal(readErrorMessage(cause),olderHistoryReadMessage);assert.deepEqual(errorRecord(cause),original);
 assert.match(readErrorMessage({...cause,status:401}),/登录状态已失效/);
 assert.match(readErrorMessage({...cause,status:403}),/没有读取此内容的权限/);
 assert.equal(errorMessage({...cause,code:'directory_unavailable'}),'服务暂时无法连接，请稍后重新读取。');
 assert.equal(errorMessage({message:'history_temporarily_unavailable'}),'服务暂时无法连接，请稍后重新读取。','do not infer this domain error from an arbitrary message substring');
});
