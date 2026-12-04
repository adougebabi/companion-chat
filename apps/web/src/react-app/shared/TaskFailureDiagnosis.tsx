import JsonDetails from './JsonDetails';
import {taskFailureDiagnosis} from '@/approved-ui/task-failure-presentation.mjs';

/**
 * Why a failed run stopped: the recorded stop reason, the failing step and each
 * unsuccessful attempt in readable Chinese. The Core diagnosis stays
 * expandable on the diagnostic surface.
 */
export default function TaskFailureDiagnosis({task,diagnostic=false}:{task:any;diagnostic?:boolean}){
 const diagnosis=taskFailureDiagnosis(task);
 if(!diagnosis||!['failed','dead_letter'].includes(task?.status))return null;
 return <section className="replica-task-failure-diagnosis" aria-label="失败诊断" data-testid="task-failure-diagnosis">
  <div className="replica-task-section-head"><h3>失败诊断</h3>{diagnosis.attempts.length>0&&<span>{diagnosis.attempts.length} 次未通过</span>}</div>
  <dl className="replica-task-failure-fields">
   <div><dt>停止原因</dt><dd>{diagnosis.stop}</dd></div>
   <div><dt>失败步骤</dt><dd>{diagnostic?diagnosis.step:diagnosis.title}</dd></div>
  </dl>
  {diagnosis.attempts.length>0?<ol className="replica-task-failure-attempts">{diagnosis.attempts.map(attempt=><li key={attempt.key} data-attempt-code={attempt.code}>
   <p><strong>{attempt.label}</strong> · {attempt.reason}{diagnostic&&attempt.modelSequence!=null&&<span className="text-muted-foreground">（第 {attempt.modelSequence} 轮模型调用）</span>}</p>
   {attempt.hint&&<p>{attempt.hint}</p>}
   {diagnostic&&attempt.detail&&<p className="replica-task-failure-raw"><span>原始错误：</span><code>{attempt.detail}</code></p>}
  </li>)}</ol>:<p className="replica-inbox-caption">这次停止没有记录工具调用失败；请在“模型调用”中查看最后一轮的输出。</p>}
  {diagnostic&&<JsonDetails value={diagnosis.raw} title="查看原始错误" filename="task-failure-diagnosis.json"/>}
 </section>;
}
