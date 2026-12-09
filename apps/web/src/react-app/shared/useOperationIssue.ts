import {useContext,useEffect,useId,useRef} from 'react';
import {WorkspaceContext} from '../page';
import {publishOperationIssue,releaseOperationIssue} from '@/approved-ui/operation-issue-store.mjs';

export default function useOperationIssue({needed,data,title,kind='failure',identity,persist=false,returnTo}:{needed:boolean|undefined;data:unknown;title:string;kind?:string;identity?:string;persist?:boolean;returnTo?:string}){
 const w=useContext(WorkspaceContext),id=useId(),actor=w?.state.session?.actorId,initialOwner=useRef(actor),key=identity||'issue:'+id;
 let serialized='';try{serialized=JSON.stringify(data??null);}catch{serialized='unavailable';}
 useEffect(()=>{
  if(!actor||initialOwner.current!==actor||needed===undefined)return;
  if(needed)publishOperationIssue({owner:actor,key,kind,title,data,returnTo:returnTo||globalThis.location?.hash||'#/library',persist});
  else releaseOperationIssue(actor,key);
  return()=>releaseOperationIssue(actor,key,{unmount:true});
 },[actor,key,needed,serialized,title,kind,persist,returnTo]);
}
