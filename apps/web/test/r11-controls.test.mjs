import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from './support/module-server.mjs';
import {fileURLToPath} from 'node:url';
import {React,act,mountReact,installDOM} from './helpers/react-dom.mjs';
const env=installDOM(),vite=await createServer({root:fileURLToPath(new URL('../',import.meta.url)),appType:'custom',logLevel:'silent',server:{middlewareMode:true}});
test.after(async()=>{await vite.close();env.restore();});
const load=path=>vite.ssrLoadModule('/src/'+path);
const {useController}=await load('react-app/page.tsx');
const {FieldInput,Textarea,ChoiceSelect}=await load('react-app/controls.tsx');
const {default:ProfileField}=await load('react-app/shared/ProfileField.tsx');
const workspace={subscribe:()=>()=>{}};
function nativeInput(node,value){Object.getOwnPropertyDescriptor(node.tagName==='TEXTAREA'?window.HTMLTextAreaElement.prototype:window.HTMLInputElement.prototype,'value').set.call(node,value);node.dispatchEvent(new window.Event('input',{bubbles:true}));}
test('profile text controls stay mounted and focused crossing 80 characters in either direction',async()=>{
 let field;
 function View(){return useController((_p,_e,c)=>{field=c.model({path:['identity','occupation'],kind:'text',label:'职业',value:'a'.repeat(80)});return()=>React.createElement(ProfileField,{field});},{});}
 const v=await mountReact(vite,View,{workspace});try{const input=v.host.querySelector('input');input.focus();await v.input(input,'a'.repeat(81));assert.equal(v.host.querySelector('input'),input);assert.equal(document.activeElement,input);assert.equal(input.value.length,81);await v.input(input,'a'.repeat(79));assert.equal(v.host.querySelector('input'),input);assert.equal(document.activeElement,input);field.value='外部更新';await v.flush();assert.equal(input.value,'外部更新');}finally{await v.dispose();}
});
test('gender select follows external preview changes and retains aliases and custom text',async()=>{
 let field;
 function View(){return useController((_p,_e,c)=>{field=c.model({path:['identity','gender'],kind:'text',label:'性别',value:'自定义身份'});return()=>React.createElement(ProfileField,{field});},{});}
 const v=await mountReact(vite,View,{workspace});
 try {
  const select=()=>v.host.querySelector('[role=combobox][aria-label="性别"]');
  assert.match(select().textContent,/自定义/);assert.equal(v.host.querySelector('[aria-label="自定义性别"]').value,'自定义身份');
  for(const [value,label] of [['female','女'],['male','男'],[' Female ','女'],['女性','女'],['nonbinary','非二元']]){
   field.value=value;await v.flush();assert.equal(select().textContent.trim(),label);assert.equal(v.host.querySelector('[aria-label="自定义性别"]'),null);assert.equal(field.value,value);
  }
  await v.click(select());await v.click([...document.querySelectorAll('[role=option]')].find(n=>n.textContent==='自定义'));
  await v.input(v.host.querySelector('[aria-label="自定义性别"]'),'双性');assert.equal(field.value,'双性');
  field.value='female';await v.flush();assert.equal(select().textContent.trim(),'女');assert.equal(v.host.querySelector('[aria-label="自定义性别"]'),null);
  field.value='';await v.flush();assert.match(select().textContent,/尚未填写/);
 } finally {await v.dispose();}
});
test('short expression choices use Select and retain existing or newly written custom values',async()=>{
 let field;
 function View(){return useController((_p,_e,c)=>{field=c.model({path:['behavioral_policy','response_style'],kind:'text',label:'回复风格',value:'诗意'});return()=>React.createElement(ProfileField,{field});},{});}
 const v=await mountReact(vite,View,{workspace});
 try {
  const select=()=>v.host.querySelector('[aria-label="回复风格"]');
  assert.equal(select().dataset.slot,'select-trigger');assert.match(select().textContent,/自定义/);assert.equal(v.host.querySelector('[aria-label="自定义回复风格"]').value,'诗意');
  await v.click(select());await v.click([...document.querySelectorAll('[role=option]')].find(n=>n.textContent==='温和细腻'));
  assert.equal(field.value,'温和细腻');assert.equal(v.host.querySelector('[aria-label="自定义回复风格"]'),null);
  await v.click(select());await v.click([...document.querySelectorAll('[role=option]')].find(n=>n.textContent==='自定义'));
  await v.input(v.host.querySelector('[aria-label="自定义回复风格"]'),'简练而有趣');assert.equal(field.value,'简练而有趣');
  field.value='简洁直接';await v.flush();assert.equal(select().textContent.trim(),'简洁直接');
 } finally {await v.dispose();}
});
test('controller inputs preserve the immediate native value and composition across background notifications',async()=>{
 for(const Component of [FieldInput,Textarea]){
  let cell,background;
  function View(){return useController((_p,_e,c)=>{cell=c.cell('abc');background=c.cell(0);return()=>React.createElement('div',null,React.createElement(Component,{value:cell.value,onChange:e=>cell.value=e.target.value}),String(background.value));},{});}
  const v=await mountReact(vite,View,{workspace});try{const input=v.host.querySelector('input,textarea');input.focus();act(()=>{input.dispatchEvent(new window.CompositionEvent('compositionstart',{bubbles:true}));nativeInput(input,'abcni');assert.equal(input.value,'abcni');background.value++;});await v.flush();assert.equal(input.value,'abcni');assert.equal(document.activeElement,input);act(()=>{nativeInput(input,'abc你好');input.dispatchEvent(new window.CompositionEvent('compositionend',{bubbles:true,data:'你好'}));});await v.flush();assert.equal(input.value,'abc你好');assert.equal(cell.value,'abc你好');cell.value='';await v.flush();assert.equal(input.value,'');assert.equal(v.host.querySelector('input,textarea'),input);}finally{await v.dispose();}
 }
});
test('select normalization removes duplicate empty choices while preserving exact domain value types',async()=>{
 let chosen;
 function View(){return React.createElement(ChoiceSelect,{value:'',onChange:e=>chosen=e.target.value},['','',false,0].map((value,index)=>React.createElement('option',{key:index,value},String(value)||'尚未填写')));}
 const v=await mountReact(vite,View);try{await v.click(v.host.querySelector('[role=combobox]'));const options=[...document.querySelectorAll('[role=option]')];assert.equal(options.filter(n=>n.textContent==='尚未填写').length,1);await v.click(options.find(n=>n.textContent==='0'));assert.equal(chosen,0);}finally{await v.dispose();}
});
test('diagnostic call rows open the compact detail where the actual recovery action remains available',async()=>{
 const {default:Records}=await load('react-app/shared/DiagnosticRecords.tsx'),{default:Details}=await load('react-app/shared/ModelCallDetails.tsx');let selected,retired;
 const record={id:'run',label:'模型调用',status:'error',_record:{kind:'model-runs',data:{model_id:'actual-model',started_at:'2026-10-30T00:00:00Z',completed_at:'2026-10-30T00:02:00Z',prompt:'original-request',response:null,error_code:'original-error'}}};
 const view={rows:{value:[record]},recordTime:()=> '完整时间',statusLabel:()=> '失败',selectRecord:r=>selected=r.id,clear(){}};
 const v=await mountReact(vite,Records,{props:{view}});try{const row=v.host.querySelector('[data-testid=diag-record-run]');assert.ok(row);assert.equal(row.querySelectorAll('button button').length,0);assert.equal(row.querySelector('.diagnostic-summary'),null);assert.match(row.textContent,/120 秒/);await v.click(v.host.querySelector('[data-testid=diag-open-run]'));assert.equal(selected,'run');}finally{await v.dispose();}
 const d=await mountReact(vite,Details,{props:{record,onRecover:()=>retired=record.id}});try{assert.match(d.host.querySelector('[aria-label=调用错误]').textContent,/调用错误.*本次模型调用未完成/);assert.doesNotMatch(d.host.querySelector('[aria-label=调用错误]').textContent,/original-error/);await d.click([...d.host.querySelectorAll('.replica-raw-content-trigger')].find(n=>n.textContent.startsWith('请求内容')));assert.match(d.host.textContent,/original-request/);await d.click(d.host.querySelector('[data-testid=diag-drawer-retry]'));assert.equal(retired,'run');}finally{await d.dispose();}
});
test('malformed Studio world structure stays editable as complete JSON instead of crashing or overwriting its data',async()=>{
 const {default:Definition}=await vite.ssrLoadModule('/src/react-app/shared/StudioDefinitionForm.tsx');const original={schema:'world-definition.v1',background:'原背景',framework:{venues:[null]}};let changed;
 const v=await mountReact(vite,Definition,{props:{kind:'world',value:original,onChange:value=>changed=value}});
 try{assert.match(v.host.querySelector('[role=alert]').textContent,/完整 JSON/);await v.click([...v.host.querySelectorAll('button')].find(node=>node.textContent.includes('场地与具体地点')));const add=[...v.host.querySelectorAll('button')].find(node=>node.textContent==='添加场地分类');assert.equal(add.disabled,true);assert.deepEqual(original.framework.venues,[null]);assert.equal(changed,undefined);}finally{await v.dispose();}
});
