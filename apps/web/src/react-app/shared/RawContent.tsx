import {useEffect,useRef,useState,type ReactNode} from 'react';
import {Braces,Check,ChevronDown,Copy} from 'lucide-react';
import {Button} from '@/components/ui/button';
import {Collapsible,CollapsibleContent,CollapsibleTrigger} from '@/components/ui/collapsible';

const asText=(value:unknown)=>typeof value==='string'?value:JSON.stringify(value,null,2);

export async function copyTextWithFallback(text:string,host:HTMLElement|null=null):Promise<{ok:boolean;reason:string}>{
 if(typeof navigator!=='undefined'&&navigator.clipboard?.writeText&&globalThis.isSecureContext!==false){
  try{
   await navigator.clipboard.writeText(text);
   return {ok:true,reason:''};
  }catch{}
 }
 if(typeof document==='undefined'||typeof document.execCommand!=='function'){
  return {ok:false,reason:'当前环境不支持剪贴板写入，请展开后手动选择复制。'};
 }
 const container=host??document.body;
 if(!container)return {ok:false,reason:'当前环境不支持剪贴板写入，请展开后手动选择复制。'};
 const area=document.createElement('textarea');
 area.value=text;
 area.setAttribute('readonly','');
 area.style.position='fixed';
 area.style.left='-9999px';
 area.style.top='0';
 area.style.opacity='0';
 const active=document.activeElement as HTMLElement|null;
 container.appendChild(area);
 try{
  area.focus({preventScroll:true});
  area.select();
  area.setSelectionRange(0,text.length);
  const copied=document.execCommand('copy');
  if(copied)return {ok:true,reason:''};
  return {ok:false,reason:'浏览器未允许自动复制，请展开后手动选择复制。'};
 }catch{
  return {ok:false,reason:'浏览器未允许自动复制，请展开后手动选择复制。'};
 }finally{
  area.remove();
  if(active&&active.isConnected&&typeof active.focus==='function'){
   try{active.focus({preventScroll:true});}catch{}
  }
 }
}

/**
 * RawContent — collapsed by default; expands one recorded value (prompt,
 * response, error, protocol record) for reading and copying. Used by task
 * model-call rounds and diagnostics call details so long content never pushes
 * the primary actions out of reach. With rawToggle, the readable children and
 * the exact stored JSON are two views of the same record.
 */
function extractReadableText(obj:Record<string,any>){
 const primary=[obj.text,obj.output_text,obj.content,obj.summary,obj.message,obj.error?.message,typeof obj.error==='string'?obj.error:''].find(v=>typeof v==='string'&&v.trim());
 return typeof primary==='string'?primary.trim():'';
}

function readableSizeLabel(value:unknown,text:string,lines:number,hasReadableView:boolean){
 if(!hasReadableView)return lines>1?`${lines} 行`:`${text.length} 字`;
 let parsed=value;
 if(typeof parsed==='string'){try{parsed=JSON.parse(parsed);}catch{}}
 if(parsed&&typeof parsed==='object'){
  if(Array.isArray(parsed)){
   if(parsed.length>0&&parsed.every(item=>item&&typeof item==='object'&&typeof item.role==='string'&&('content'in item||'tool_calls'in item)))return `${parsed.length} 条消息`;
   return `${parsed.length} 项`;
  }
  const obj=parsed as Record<string,any>;
  if(Array.isArray(obj.messages))return `${obj.messages.length} 条消息`;
  if(Array.isArray(obj.choices)&&obj.choices.length>0){
   const choiceMsg=obj.choices[0]?.message??obj.choices[0];
   if(choiceMsg&&typeof choiceMsg==='object'){
    const choiceText=extractReadableText(choiceMsg);
    if(choiceText)return `${choiceText.length} 字`;
    if(Array.isArray(choiceMsg.tool_calls)&&choiceMsg.tool_calls.length)return `${choiceMsg.tool_calls.length} 次工具调用`;
   }
  }
  if(obj.message&&typeof obj.message==='object'&&!Array.isArray(obj.message)){
   const msgText=extractReadableText(obj.message);
   if(msgText)return `${msgText.length} 字`;
   if(Array.isArray(obj.message.tool_calls)&&obj.message.tool_calls.length)return `${obj.message.tool_calls.length} 次工具调用`;
  }
  const directText=extractReadableText(obj);
  if(directText)return `${directText.length} 字`;
  if(Array.isArray(obj.tool_calls)&&obj.tool_calls.length)return `${obj.tool_calls.length} 次工具调用`;
  if(obj.structured&&typeof obj.structured==='object'&&!Array.isArray(obj.structured)){
   const structuredText=extractReadableText(obj.structured);
   if(structuredText)return `${structuredText.length} 字`;
   const count=Object.values(obj.structured).filter(v=>v!==null&&v!==undefined&&v!=='').length;
   if(count>0)return `${count} 项`;
  }
  const nonEmpty=Object.values(obj).filter(v=>v!==null&&v!==undefined&&v!=='').length;
  return `${nonEmpty} 项`;
 }
 return lines>1?`${lines} 行`:`${text.length} 字`;
}

export default function RawContent({label,value,missing,children,rawToggle=false}:{label:string;value:unknown;missing:string;children?:ReactNode;rawToggle?:boolean}){
 const [copy,setCopy]=useState<'idle'|'done'|'failed'>('idle');
 const [copyReason,setCopyReason]=useState('');
 const [open,setOpen]=useState(false),[raw,setRaw]=useState(false);
 const headRef=useRef<HTMLDivElement>(null),timerRef=useRef<ReturnType<typeof setTimeout>|null>(null);
 useEffect(()=>()=>{if(timerRef.current)clearTimeout(timerRef.current);},[]);
 const absent=value===undefined||value===null||value==='';
 if(absent)return <p className="replica-raw-content-missing">{label}：{missing}</p>;
 const text=asText(value),lines=text.split('\n').length;
 const showingRaw=raw&&rawToggle;
 const sizeLabel=showingRaw
  ?(lines>1?`${lines} 行`:`${text.length} 字`)
  :readableSizeLabel(value,text,lines,Boolean(rawToggle&&children));
 const manualCopyHint=!open
  ?'请展开后手动选择复制。'
  :rawToggle&&children&&!raw
  ?'请点击「查看原始 JSON」后手动选择复制。'
  :'请直接在下方手动选择复制。';
 async function copyValue(){
  if(timerRef.current)clearTimeout(timerRef.current);
  const result=await copyTextWithFallback(text,headRef.current);
  setCopy(result.ok?'done':'failed');
  setCopyReason(result.ok?'':result.reason.replace(/请展开后手动选择复制。?$/,manualCopyHint));
  timerRef.current=setTimeout(()=>{setCopy('idle');setCopyReason('');},result.ok?2500:5000);
 }
 const wire=<pre className="replica-model-call-wire">{text}</pre>;
 return <Collapsible className="replica-raw-content" open={open} onOpenChange={setOpen}>
  <div className="replica-raw-content-head" ref={headRef}>
   <CollapsibleTrigger asChild><Button type="button" variant="ghost" size="sm" className="replica-raw-content-trigger"><ChevronDown aria-hidden="true"/>{label}<span className="replica-raw-content-size">{sizeLabel}</span></Button></CollapsibleTrigger>
   <span className="replica-raw-content-actions">
    {rawToggle&&children&&<Button type="button" variant="ghost" size="sm" aria-pressed={raw} onClick={()=>{setRaw(!raw);setOpen(true);}}><Braces aria-hidden="true"/>{raw?'查看可读视图':'查看原始 JSON'}</Button>}
    <Button type="button" variant="ghost" size="sm" onClick={()=>void copyValue()} aria-label={'复制'+label}>{copy==='done'?<Check aria-hidden="true"/>:<Copy aria-hidden="true"/>}{copy==='done'?'已复制':copy==='failed'?'复制失败':'复制'}</Button>
   </span>
   {copy==='failed'&&<p className="replica-raw-content-copy-error" role="status">{copyReason||`无法自动复制，${manualCopyHint}`}</p>}
   <span className="sr-only" role="status">{copy==='done'?label+'已复制':''}</span>
  </div>
  <CollapsibleContent className="replica-raw-content-body">{children&&!(rawToggle&&raw)?children:wire}</CollapsibleContent>
 </Collapsible>;
}
