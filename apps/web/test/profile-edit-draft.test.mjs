import test from 'node:test';import assert from 'node:assert/strict';
import {createProfileEditDraft} from '../src/approved-ui/profile-edit-draft.mjs';
const data=()=>({base:{identity:{name:'名字'},behavioral_policy:{},life_profile:{}},baseline:1,values:[{path:['identity','name'],value:'未保存 <&>'},{path:['life_profile','confirmed'],value:false},{path:['life_profile','count'],value:0}],conflict:true,readbackPending:false,acceptedRevision:null,submitted:null});
function store(){const records=new Map();return {records,getItem:key=>records.get(key)??null,setItem:(key,value)=>records.set(key,value),removeItem:key=>records.delete(key)};}
test('profile edit drafts preserve raw input and isolate Owner/character scope',()=>{
 const target=store(),a=createProfileEditDraft({owner:'A',fid:'role-1',storage:()=>target}),b=createProfileEditDraft({owner:'B',fid:'role-1',storage:()=>target}),other=createProfileEditDraft({owner:'A',fid:'role-2',storage:()=>target});a.save(data());assert.deepEqual(a.read().values,data().values);assert.equal(b.read(),null);assert.equal(other.read(),null);
 target.setItem(b.key,target.getItem(a.key));assert.throws(()=>b.read(),/范围或格式/);assert.ok(target.getItem(b.key),'读取异常不删除原记录');a.clear();assert.equal(a.read(),null);
});
test('profile edit draft readback mismatch and invalid local records never report success',()=>{
 const target=store(),draft=createProfileEditDraft({owner:'A',fid:'role',storage:()=>target});target.setItem(draft.key,'not-json');assert.throws(()=>draft.read());assert.equal(target.getItem(draft.key),'not-json');
 const broken={...target,setItem(){}};assert.throws(()=>createProfileEditDraft({owner:'A',fid:'role',storage:()=>broken}).save(data()),/未完整读回|尚未完整读回/);
 const unsafe=data();unsafe.values=[{path:['identity','__proto__','polluted'],value:'no'}];assert.throws(()=>draft.save(unsafe),/格式/);assert.equal({}.polluted,undefined);
});
