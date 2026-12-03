import {useState} from 'react';
import {Button} from '@/components/ui/button';
import {Input} from '@/components/ui/input';
import {Label} from '@/components/ui/label';
import {PageContainer} from '@/components/patterns';
import {ChoiceSelect} from '../controls';
import {useWorkspace} from '../page';
import {diagnosticObjectKinds} from '@/approved-ui/diagnostic-object-read.mjs';
export default function DiagnosticLookupPage(){
 const w=useWorkspace(),[kind,setKind]=useState('character'),[fid,setFid]=useState(w.state.selectedId||''),[ref,setRef]=useState(''),[cursor,setCursor]=useState(''),[revision,setRevision]=useState('');
 const adapter=diagnosticObjectKinds.find((row:any)=>row[0]===kind)!;
 return <PageContainer title="查阅完整业务记录" eyebrow="诊断与任务" description="按角色和记录标识读取服务器当前原件。这里只读取，不提交、重试或恢复业务操作。" actions={<Button asChild variant="outline"><a href="#/diag">返回诊断中心</a></Button>}>
  <form className="ui-stack" onSubmit={event=>{event.preventDefault();const query=new URLSearchParams({fid,cursor,revision,returnTo:'#/diag/lookup'});w.navigatePath('/diag/record/'+encodeURIComponent('business-'+kind)+'/'+encodeURIComponent(adapter[5]?ref:'current')+'?'+query);}}>
   <Label>记录类型<ChoiceSelect value={kind} onChange={(event:any)=>setKind(event.target.value)}>{diagnosticObjectKinds.map(([id,label]:any)=><option key={id} value={id}>{label}</option>)}</ChoiceSelect></Label>
   {adapter[4]&&<Label htmlFor="diagnostic-fid">所属角色标识<Input id="diagnostic-fid" value={fid} onChange={event=>setFid(event.target.value)} required/></Label>}
   {adapter[5]&&<Label htmlFor="diagnostic-ref">记录标识<Input id="diagnostic-ref" value={ref} onChange={event=>setRef(event.target.value)} required/></Label>}
   {(adapter[6] as any)?.revision&&<Label htmlFor="diagnostic-revision">实际修订序号<Input id="diagnostic-revision" type="number" min="0" step="1" value={revision} onChange={event=>setRevision(event.target.value)} required/></Label>}
   {((adapter[6] as any)?.page||(adapter[6] as any)?.pageOptions)&&<Label htmlFor="diagnostic-cursor">分页游标（首批留空）<Input id="diagnostic-cursor" value={cursor} onChange={event=>setCursor(event.target.value)}/></Label>}
   <Button className="self-start" type="submit">读取完整记录</Button>
  </form>
 </PageContainer>;
}
