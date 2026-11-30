import test from 'node:test';
import assert from 'node:assert/strict';
import {reflectionReading} from '../src/approved-ui/memory-record-summary.mjs';
import {timezoneLabel} from '../src/v3/presentation-time.mjs';
import {catalogLabel} from '../src/v3/runtime-catalog.mjs';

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
