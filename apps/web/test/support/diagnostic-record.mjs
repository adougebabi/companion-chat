import assert from 'node:assert/strict';
import {createServer} from './module-server.mjs';
import {diagnosticRecordExport} from '../../src/approved-ui/diagnostic-record-export.mjs';
// Load UI only after the caller installs its DOM. Eager Radix imports before
// jsdom would freeze its browser-capability probe for unrelated page tests.
export async function diagnosticRecordMarkup(value){
 const loader=await createServer(),{default:View}=await loader.ssrLoadModule('/src/react-app/shared/DiagnosticRecordView.tsx');
 const React=await import('react'),{renderToStaticMarkup}=await import('react-dom/server');
 return renderToStaticMarkup(React.createElement(View,{record:value}));
}
export function centralRecordValue(value){
 const {href}=diagnosticRecordExport(value);
 return JSON.parse(decodeURIComponent(href.slice('data:application/json;charset=utf-8,'.length)));
}
export function assertBusinessRecordMoved(host,value){
 assert.equal(host.querySelector('a[download]'),null,'普通业务页没有原件下载');
 assert.equal([...host.querySelectorAll('button')].some(node=>/下载原始记录|原始.*（诊断）/.test(node.textContent)),false,'普通业务页没有技术详情切换');
 assert.deepEqual(centralRecordValue(value),JSON.parse(JSON.stringify(value)),'集中诊断逐字段保留原件');
}
export async function mountDiagnosticRecord(host,ctx,server){
 const loader=server||await createServer(),{default:Page}=await loader.ssrLoadModule('/src/react-app/pages/DiagnosticRecordPage.tsx');
 const {WorkspaceContext}=await loader.ssrLoadModule('/src/react-app/page.tsx'),services=await loader.ssrLoadModule('/src/v3/proto/services.js'),store=await loader.ssrLoadModule('/src/v3/proto/store.js');
 const React=await import('react'),{act}=React,{createRoot}=await import('react-dom/client'),{proxy,snapshot,subscribe}=await import('valtio/vanilla');
 const fid=ctx.charId||'',state=proxy({session:{actorId:store.get('session')?.actorId||'owner'},selectedId:fid,characters:[]});
 const stop=store.subscribe(()=>{state.session={actorId:store.get('session')?.actorId||''};});
 const workspace={state,current:{value:{id:fid}},services,subscribe:fn=>subscribe(state,fn),getSnapshot:()=>snapshot(state),isCurrent:(owner,id)=>state.session?.actorId===owner&&id===fid};
 const root=createRoot(host),route={feature:{params:ctx.params},query:new URLSearchParams(ctx.query||{})};
 await act(async()=>root.render(React.createElement(WorkspaceContext.Provider,{value:workspace},React.createElement(Page,{route}))));
 for(let i=0;i<3;i++)await act(async()=>new Promise(resolve=>setTimeout(resolve,0)));
 return ()=>{act(()=>root.unmount());stop();};
}
