import {randomId} from '../random-id.mjs';
// Browser-session diagnostic snapshots. Never writes business data or submits work.
const listeners=new Set(),empty=Object.freeze([]);
let owner=null,records=new Map(),snapshot=empty;
const emit=()=>{snapshot=Object.freeze([...records.values()]);for(const listener of listeners)listener();};
export const subscribeOperationIssues=listener=>{listeners.add(listener);return()=>listeners.delete(listener);};
export const operationIssues=actor=>actor&&actor===owner?snapshot:empty;
function sourceKey(value){
 const path=typeof value==='string'?value.replace(/^#/,''):'';
 if(!path.startsWith('/')||path.startsWith('//')||/[\\\r\n]/.test(path))return '';
 try{const url=new URL(path,'https://operation-source.invalid');url.searchParams.sort();return url.pathname+url.search+url.hash;}catch{return '';}
}
export function operationIssueForSource(actor,returnTo){
 const source=sourceKey(returnTo);
 return source?operationIssues(actor).filter(record=>record.active&&sourceKey(record.returnTo)===source).at(-1)||null:null;
}
export function setOperationIssueOwner(actor){if(actor===owner)return;owner=actor||null;records=new Map();emit();}
export function publishOperationIssue({owner:actor,key,kind='failure',title='操作排查记录',data,returnTo='',persist=false}){
 if(!actor||actor!==owner||!key)return null;
 let value;try{value=JSON.parse(JSON.stringify(data??null));}catch{value={message:'这份临时排查内容无法序列化；原业务记录仍保留。'};}
 const previous=records.get(key),source=/^#?\/(?!\/)/.test(returnTo)?returnTo:'#/library';
 const unchanged=previous&&previous.title===title&&previous.kind===kind&&JSON.stringify(previous.data)===JSON.stringify(value)&&previous.returnTo===source&&previous.persist===persist&&previous.active;
 if(unchanged&&[...records.keys()].at(-1)===key)return previous.id;
 const record=unchanged?previous:{id:previous?.id||randomId(),key,owner:actor,kind,title,data:value,returnTo:source,createdAt:previous?.createdAt||new Date().toISOString(),active:true,pinned:!!previous?.pinned,persist};
 // Revisiting an unchanged problem makes it the current observation while
 // preserving its identity and snapshot count (for task A -> B -> A).
 records.delete(key);records.set(key,record);emit();return record.id;
}
export function releaseOperationIssue(actor,key,{unmount=false}={}){
 if(actor!==owner)return;const record=records.get(key);if(!record||unmount&&record.persist)return;
 if(record.pinned)records.set(key,{...record,active:false});else records.delete(key);emit();
}
export function pinOperationIssues(actor,source){
 if(actor!==owner)return;
 const page=source==null?null:sourceKey(source).split('?')[0];
 let changed=false;
 for(const [key,record] of records){
  if(record.active&&!record.pinned&&(page===null||sourceKey(record.returnTo).split('?')[0]===page)){
   records.set(key,{...record,pinned:true});changed=true;
  }
 }
 if(changed)emit();
}
export function dismissOperationIssue(actor,id){if(actor!==owner)return;for(const [key,record]of records)if(record.id===id){records.delete(key);emit();return;}}
