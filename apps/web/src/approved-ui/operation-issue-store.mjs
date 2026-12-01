import {randomId} from '../random-id.mjs';
// Browser-session diagnostic snapshots. Never writes business data or submits work.
const listeners=new Set(),empty=Object.freeze([]);
let owner=null,records=new Map(),snapshot=empty;
const emit=()=>{snapshot=Object.freeze([...records.values()]);for(const listener of listeners)listener();};
export const subscribeOperationIssues=listener=>{listeners.add(listener);return()=>listeners.delete(listener);};
export const operationIssues=actor=>actor&&actor===owner?snapshot:empty;
export function setOperationIssueOwner(actor){if(actor===owner)return;owner=actor||null;records=new Map();emit();}
export function publishOperationIssue({owner:actor,key,kind='failure',title='操作排查记录',data,returnTo='',persist=false}){
 if(!actor||actor!==owner||!key)return null;
 let value;try{value=JSON.parse(JSON.stringify(data??null));}catch{value={message:'这份临时排查内容无法序列化；原业务记录仍保留。'};}
 const previous=records.get(key);
 if(previous&&previous.title===title&&JSON.stringify(previous.data)===JSON.stringify(value)&&previous.active)return previous.id;
 const record={id:previous?.id||randomId(),key,owner:actor,kind,title,data:value,returnTo:/^#?\/(?!\/)/.test(returnTo)?returnTo:'#/library',createdAt:previous?.createdAt||new Date().toISOString(),active:true,pinned:!!previous?.pinned,persist};
 records.set(key,record);emit();return record.id;
}
export function releaseOperationIssue(actor,key,{unmount=false}={}){
 if(actor!==owner)return;const record=records.get(key);if(!record||unmount&&record.persist)return;
 if(record.pinned)records.set(key,{...record,active:false});else records.delete(key);emit();
}
export function pinOperationIssues(actor){if(actor!==owner)return;for(const [key,record]of records)if(record.active)records.set(key,{...record,pinned:true});emit();}
export function dismissOperationIssue(actor,id){if(actor!==owner)return;for(const [key,record]of records)if(record.id===id){records.delete(key);emit();return;}}
