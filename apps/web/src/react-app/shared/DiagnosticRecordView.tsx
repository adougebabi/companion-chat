import {diagnosticRecordExport} from '@/approved-ui/diagnostic-record-export.mjs';
import {useEffect,useRef,useState} from 'react';
import {Button} from '@/components/ui/button';
import {Tabs,TabsContent,TabsTrigger} from '@/components/ui/tabs';
import {DataState,PageSection,ResponsiveTabsList} from '@/components/patterns';
import RecordView from './RecordView';

/** The selected diagnostic record owns one reader and one export toolbar. */
export default function DiagnosticRecordView({record,loading=false,error='',onRetry}:{record?:unknown;loading?:boolean;error?:string;onRetry?:()=>void}){
 const [mode,setMode]=useState('reading'),[notice,setNotice]=useState('');
 const present=record!==undefined&&record!==null,text=present?diagnosticRecordExport(record).text:'';
 const selected=useRef(text);selected.current=text;
 useEffect(()=>{setNotice('');},[text]);
 async function copy(){const original=text;try{await navigator.clipboard.writeText(text);if(selected.current!==original)return;setNotice('当前记录已复制。');}catch{if(selected.current!==original)return;setMode('raw');setNotice('无法自动复制，可以在原始 JSON 中手动选择。');}}
 return <PageSection title="完整诊断记录"><DataState label="诊断记录" loading={loading&&!present} error={error||undefined} hasData={present} empty={!present&&!loading&&!error} onRetry={onRetry}>
  <Tabs value={mode} onValueChange={setMode} className="min-w-0"><div className="ui-stack"><ResponsiveTabsList value={mode} aria-label="诊断记录显示方式"><TabsTrigger value="reading">记录内容</TabsTrigger><TabsTrigger value="raw">原始 JSON</TabsTrigger></ResponsiveTabsList><div className="ui-actions"><Button type="button" variant="outline" disabled={!present} onClick={()=>void copy()}>复制当前记录</Button><Button asChild variant="outline"><a href={diagnosticRecordExport(record).href} download="diagnostic-record.json">下载当前记录</a></Button></div>{notice&&<p role="status" className="text-sm text-muted-foreground">{notice}</p>}</div>
   <TabsContent value="reading"><RecordView value={record} technical diagnosticReading/></TabsContent><TabsContent value="raw"><pre tabIndex={0} aria-label="当前记录原始 JSON" className="min-w-0 whitespace-pre-wrap break-words [overflow-wrap:anywhere] text-sm">{text}</pre></TabsContent>
  </Tabs>
 </DataState></PageSection>;
}
