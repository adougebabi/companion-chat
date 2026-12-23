import {createContext,useContext,useMemo,type ReactNode} from 'react';
import {Disclosure} from '../controls';
import {ReadableText} from './RecordView';
import {callEnumLabel,callFieldLabel,callInputView,callOutputLabels,callOutputView,isEmptyValue,isIdField,isPlainObject,isRefField,itemTitle,orderedResultEntries,referenceIndex,textSizeLabel,toolDisplayName} from '@/approved-ui/call-record-presentation.mjs';

/**
 * Readable view of one stored model call. Input: rule texts split into
 * collapsed sections, task data grouped by its top-level source with list
 * items as one row each. Output: the result summary first, other stored
 * response fields below. Unknown fields keep their stored key; empty values
 * are omitted. Raw JSON is offered by the surrounding RawContent toggle.
 */
type Scope={labels:Record<string,string>;refs:Map<string,string>};
const ScopeContext=createContext<Scope>({labels:{},refs:new Map()});

function FieldName({field}:{field:string}){
 const {labels}=useContext(ScopeContext),{label,known}=callFieldLabel(field,labels);
 return known?<span title={field}>{label}</span>:<code className="call-record-key">{label}</code>;
}

function Scalar({field,value}:{field:string;value:any}){
 if(typeof value==='boolean')return <span>{value?'是':'否'}</span>;
 if(typeof value==='number')return <span>{String(value)}</span>;
 const text=String(value),translated=callEnumLabel(field,text);
 if(translated)return <span>{translated}</span>;
 if(isIdField(field))return <code className="call-record-id">{text}</code>;
 return text.length>80||text.includes('\n')?<ReadableText text={text}/>:<span>{text}</span>;
}

function Reference({id}:{id:string}){
 const {refs}=useContext(ScopeContext),title=refs.get(id);
 return <span className="call-record-chip">{title&&<span>{title}</span>}<code className="call-record-id">{id}</code></span>;
}

function ScalarList({field,values}:{field:string;values:any[]}){
 return <span className="call-record-chips">{values.map((value,index)=>isRefField(field)&&typeof value==='string'?<Reference key={index} id={value}/>:<span key={index} className="call-record-chip"><Scalar field={field} value={value}/></span>)}</span>;
}

const scalarLike=(value:any)=>value===null||typeof value!=='object'||Array.isArray(value)&&value.every(item=>item===null||typeof item!=='object');

/** One list item per row: title, short facts, its id; nested data below. */
function ItemRow({item,depth}:{item:Record<string,any>;depth:number}){
 const title=itemTitle(item),entries=Object.entries(item).filter(([key,value])=>key!==title?.key&&!isEmptyValue(value));
 const ids=entries.filter(([key,value])=>isIdField(key)&&typeof value==='string'),facts=entries.filter(([key,value])=>!isIdField(key)&&scalarLike(value)),nested=entries.filter(([,value])=>!scalarLike(value));
 return <li className="call-record-item">
  <div className="call-record-item-head">{title?<span className="call-record-item-title">{title.text.length>120?<ReadableText text={title.text}/>:title.text}</span>:<span className="text-muted-foreground">未记录名称或描述</span>}{ids.map(([key,value])=><code key={key} className="call-record-id" title={callFieldLabel(key).label}>{value}</code>)}</div>
  {facts.length>0&&<dl className="call-record-facts">{facts.map(([key,value])=><div key={key}><dt><FieldName field={key}/></dt><dd>{Array.isArray(value)?<ScalarList field={key} values={value}/>:<Scalar field={key} value={value}/>}</dd></div>)}</dl>}
  {nested.length>0&&<Fields value={Object.fromEntries(nested)} depth={depth+1}/>}
 </li>;
}

function ToolDefinitions({tools}:{tools:any[]}){
 return <ol className="call-record-items">{tools.map((entry,index)=>{
  const fn=isPlainObject(entry?.function)?entry.function:entry;
  const rawName=String(fn?.name||entry?.name||'').trim();
  const displayName=toolDisplayName(rawName)||'函数工具';
  const desc=typeof fn?.description==='string'?fn.description.trim():'';
  const params=fn?.parameters;
  return <li key={rawName||index} className="call-record-item">
   <div className="call-record-item-head"><span className="call-record-item-title">{displayName}</span>{rawName&&<code className="call-record-id" title="工具内部名">{rawName}</code>}</div>
   {desc&&<p className="text-sm text-muted-foreground">{desc}</p>}
   {!isEmptyValue(params)&&<Disclosure className="call-record-rule" title={<span>参数结构</span>}><DataValue field="parameters" value={params} depth={1}/></Disclosure>}
  </li>;
 })}</ol>;
}

function DataValue({field,value,depth}:{field:string;value:any;depth:number}){
 if(field==='tools'&&Array.isArray(value)&&value.every(isPlainObject))return <ToolDefinitions tools={value}/>;
 if(Array.isArray(value)){
  if(value.every(item=>item===null||typeof item!=='object'))return <ScalarList field={field} values={value}/>;
  if(value.every(isPlainObject))return <ol className="call-record-items">{value.map((item,index)=><ItemRow key={index} item={item} depth={depth}/>)}</ol>;
  return <ol className="call-record-items">{value.map((item,index)=><li key={index} className="call-record-item"><DataValue field={field} value={item} depth={depth+1}/></li>)}</ol>;
 }
 if(isPlainObject(value))return <Fields value={value} depth={depth+1}/>;
 return <Scalar field={field} value={value}/>;
}

function Fields({value,depth}:{value:Record<string,any>;depth:number}){
 const entries=Object.entries(value).filter(([,item])=>!isEmptyValue(item));
 if(!entries.length)return <p className="call-record-empty">未记录</p>;
 return <dl className="call-record-fields" data-depth={depth}>{entries.map(([key,item])=><div key={key}><dt><FieldName field={key}/>{Array.isArray(item)&&!scalarLike(item)&&<span className="call-record-count">{item.length} 项</span>}</dt><dd><DataValue field={key} value={item} depth={depth}/></dd></div>)}</dl>;
}

function countLabel(value:any){return Array.isArray(value)?`${value.length} 项`:isPlainObject(value)?`${Object.keys(value).length} 个字段`:'';}

/** Task data grouped by its top-level source; scalar parameters lead. */
function DataGroups({data}:{data:any}){
 if(!isPlainObject(data))return isEmptyValue(data)?<p className="call-record-empty">未记录</p>:<DataValue field="" value={data} depth={0}/>;
 const entries=Object.entries(data).filter(([,value])=>!isEmptyValue(value)),params=entries.filter(([,value])=>scalarLike(value)),groups=entries.filter(([,value])=>!scalarLike(value)),omitted=Object.keys(data).length-entries.length;
 return <div className="call-record-groups">
  {params.length>0&&<section className="call-record-group"><h4>任务参数</h4><Fields value={Object.fromEntries(params)} depth={0}/></section>}
  {groups.map(([key,value])=><section key={key} className="call-record-group" data-field={key}><h4><FieldName field={key}/><span className="call-record-count">{countLabel(value)}</span></h4><DataValue field={key} value={value} depth={0}/></section>)}
  {omitted>0&&<p className="call-record-empty">另有 {omitted} 个字段为空，已省略；可在原始 JSON 中核对。</p>}
 </div>;
}

function RuleSections({sections}:{sections:{title:string;text:string}[]}){
 return <div className="call-record-rules">{sections.map((section,index)=><Disclosure key={index} className="call-record-rule" title={<><span>{section.title||'开头说明'}</span><span className="call-record-count">{textSizeLabel(section.text)}</span></>}>{section.text?<ReadableText text={section.text}/>:<p className="call-record-empty">本段没有正文</p>}</Disclosure>)}</div>;
}

function ToolCalls({calls}:{calls:any[]}){
 return <div className="call-record-groups">{calls.map((call,index)=>{const args=call?.function?.arguments??call?.arguments;let parsed=args;if(typeof args==='string'){try{parsed=JSON.parse(args);}catch{}}
  return <section key={call?.id||index} className="call-record-group"><h4>工具请求：{call?.function?.name||call?.name||'名称未记录'}{call?.id&&<code className="call-record-id">{call.id}</code>}</h4>{isEmptyValue(parsed)?<p className="call-record-empty">没有参数</p>:<DataValue field="arguments" value={parsed} depth={0}/>}</section>;})}</div>;
}

export function CallInputView({value}:{value:any}){
 const view=useMemo(()=>callInputView(value),[value]);
 const scope=useMemo(()=>({labels:{},refs:referenceIndex(view.blocks.map((block:any)=>block.data))}),[view]);
 return <ScopeContext.Provider value={scope}><div className="call-record" data-testid="call-input">
  {view.blocks.map((block:any)=><section key={block.index} className="call-record-message" data-role={block.role||undefined}>
   {block.roleLabel&&<h4 className="call-record-role">{block.roleLabel}{block.name&&<span className="call-record-count">{block.name}</span>}{block.toolCallId&&<code className="call-record-id">{block.toolCallId}</code>}</h4>}
   {block.kind==='sections'?<RuleSections sections={block.sections}/>:block.kind==='text'?(block.text.length>600?<RuleSections sections={[{title:'正文',text:block.text}]}/>:<ReadableText text={block.text}/>):<DataGroups data={block.data}/>}
   {block.toolCalls.length>0&&<ToolCalls calls={block.toolCalls}/>}
  </section>)}
  {!isEmptyValue(view.envelope)&&<section className="call-record-message"><h4 className="call-record-role">请求参数</h4><DataGroups data={view.envelope}/></section>}
 </div></ScopeContext.Provider>;
}

export function CallOutputView({value,input}:{value:any;input?:any}){
 const view=useMemo(()=>callOutputView(value),[value]);
 const scope=useMemo(()=>({labels:callOutputLabels(view.result),refs:referenceIndex(view.result,callInputView(input).blocks.map((block:any)=>block.data))}),[view,input]);
 const details=Object.fromEntries(Object.entries(view.details).filter(([,item])=>!isEmptyValue(item)));
 // A bare stored value (false, 0, a short string) is the whole record.
 if(view.resultSource==='response'&&value!==null&&typeof value!=='object'&&typeof value!=='string')return <Scalar field="" value={value}/>;
 let summary:ReactNode;
 if(view.result===undefined)summary=<p className="call-record-empty">未记录结果正文</p>;
 else if(isPlainObject(view.result)){const entries=orderedResultEntries(view.result).filter(([,item])=>!isEmptyValue(item));summary=entries.length?<dl className="call-record-fields call-record-summary">{entries.map(([key,item])=><div key={key}><dt><FieldName field={key}/>{Array.isArray(item)&&<span className="call-record-count">{item.length} 项</span>}</dt><dd><DataValue field={key} value={item} depth={0}/></dd></div>)}</dl>:<p className="call-record-empty">结果为空</p>;}
 else summary=typeof view.result==='string'?<ReadableText text={view.result}/>:<DataValue field="" value={view.result} depth={0}/>;
 return <ScopeContext.Provider value={scope}><div className="call-record" data-testid="call-output">
  <section className="call-record-message"><h4 className="call-record-role">结果摘要</h4>{summary}{view.textNote&&<p className="call-record-empty">{view.textNote}</p>}</section>
  {Array.isArray(details.tool_calls)&&<section className="call-record-message"><h4 className="call-record-role">工具请求</h4><ToolCalls calls={details.tool_calls}/></section>}
  {Object.keys(details).some(key=>key!=='tool_calls')&&<Disclosure className="call-record-rule" title={<><span>响应详情</span><span className="call-record-count">{Object.keys(details).filter(key=>key!=='tool_calls').length} 个字段</span></>}><Fields value={Object.fromEntries(Object.entries(details).filter(([key])=>key!=='tool_calls'))} depth={0}/></Disclosure>}
 </div></ScopeContext.Provider>;
}
