import {OperationIssueNotice} from '@/react-app/shared/OperationIssueEntry';
// UI Lab gallery: every shared pattern in each applicable state, with fixed
// fixture data. Dev/test only. Playwright iterates GALLERY × states × viewports.
import { useState, type ReactNode } from 'react';
import { MessageCircleIcon, InfoIcon, LeafIcon, SproutIcon, UsersIcon, LayoutGridIcon } from 'lucide-react';
import { Button } from '@/components/ui/button';
import {AttachmentGroup} from '@/components/ui/attachment';
import {Bubble,BubbleContent} from '@/components/ui/bubble';
import {Message,MessageContent,MessageHeader} from '@/components/ui/message';
import CharacterAvatar from '@/react-app/shared/CharacterAvatar';
import DateField from '@/react-app/shared/DateField';
import DateTimeField from '@/react-app/shared/DateTimeField';
import { Input } from '@/components/ui/input';
import { Textarea } from '@/components/ui/textarea';
import { Switch } from '@/components/ui/switch';
import { ChoiceSelect, DrawerFrame, FieldInput } from '@/react-app/controls';
import { DetailDrawer } from '@/react-app/components';
import {
  MobileNavigation, ResponsiveSheet, AsyncTaskStatus, DataState, DetailFields, DetailSheet, EditSheet, Feedback, FormActions, FormField, FormSection,
  PageContainer, PageSection, RecordList, RecordListItem, ResponsiveTabs, InlineForm, type AsyncTaskState, type FeedbackKind,
} from '@/components/patterns';
import TurnDetailsDrawer, { type TurnRecord, type TurnRecordReader } from '@/react-app/shared/TurnTimeline';
import DiagnosticRecords from '@/react-app/shared/DiagnosticRecords';
import DiagnosticRecordView from '@/react-app/shared/DiagnosticRecordView';
import {userInstant} from '@/v3/presentation-time.mjs';
import {diagnosticProjection} from '@/approved-ui/presentation.mjs';
import WorkspaceDialog from '@/react-app/shared/WorkspaceDialog';
import ChatAttachment from '@/react-app/shared/ChatAttachment';
import ChatReplyExpression from '@/react-app/shared/ChatReplyExpression';
import { events } from './events';
import { GALLERY_CATALOG, type GalleryId } from './gallery-catalog';
import PromisesFixture from './promises';

const LONG = '在旧街尽头那家只在周末营业、需要提前两天预约座位并且会根据天气调整菜单的小咖啡馆里，一边整理这周拍下的照片一边写下明天想去的地方';
const LONG_WORD = 'https://example.invalid/fluctlight/records/2026-11-16/very-long-identifier-without-any-spaces-0123456789abcdef';
const record = (action: string, ...args: unknown[]) => events.push({ action, args: JSON.parse(JSON.stringify(args)) });

const promises = (long: boolean) => [
  { id: 'p1', title: long ? LONG : '周六一起去看展', meta: long ? `${LONG_WORD} · 2026-11-21 18:00（北京时间）` : '2026-11-21 18:00（北京时间）', status: '已接受' },
  { id: 'p2', title: '每天睡前道晚安', meta: '2026-11-30 23:00（北京时间）', status: '等待判断' },
  { id: 'p3', title: '学会做一道新的汤', meta: '未设定期限', status: '已履行' },
];

function Records({ state }: { state: string }) {
  const long = state === 'long';
  const rows = state === 'empty' ? [] : promises(long);
  return (
    <DataState
      label="约定"
      loading={state === 'loading'}
      error={state === 'error' ? '服务暂时没有响应（fixture）。' : state === 'stale' ? '最新一页没有读到（fixture）。' : undefined}
      empty={rows.length === 0 && state !== 'loading' && state !== 'error'}
      hasData={rows.length > 0 && state !== 'loading' && state !== 'error'}
      emptyDescription="可通过“和她约定”提出内容及履行期限。"
      emptyAction={<Button type="button" onClick={() => record('empty-action')}>和她约定</Button>}
      onRetry={() => record('retry', 'records')}
    >
      <RecordList label="约定列表">
        {rows.map(row => (
          <RecordListItem key={row.id} title={row.title} meta={row.meta} status={row.status}
            actions={<><Button type="button" variant="outline" onClick={() => record('open', row.id)}>查看约定</Button><Button type="button" variant="ghost" onClick={() => record('arrange', row.id)}>安排时间</Button></>} />
        ))}
      </RecordList>
    </DataState>
  );
}

function Details({ state }: { state: string }) {
  const long = state === 'long';
  return (
    <DetailFields items={state === 'empty' ? [{ label: '约定内容' }, { label: '履行期限' }, { label: '来源' }] : [
      { label: '约定内容', value: long ? LONG : '周六一起去看展' },
      { label: long ? '最早开始时间（北京时间，可留空）' : '最早开始', value: '2026-11-21 10:00（北京时间）' },
      { label: '履行期限', value: '2026-11-21 18:00（北京时间）' },
      { label: '来源', value: long ? LONG_WORD : '对话中提出' },
      { label: '备注' },
    ]} />
  );
}

function SheetDemo({ kind, state, mobileMode = "page" }: { kind: 'detail' | 'edit'; state: string; mobileMode?: "page" | "sheet" | "dialog" }) {
  const [open, setOpen] = useState(true);
  const long = state === 'long';
  const trigger = <Button type="button" variant="outline">{kind === 'detail' ? '查看约定详情' : '编辑约定'}</Button>;
  if (kind === 'detail') return (
    <DetailSheet mobileMode={mobileMode} open={open} onOpenChange={setOpen} trigger={trigger} title={long ? LONG : '约定与履行证据'}
      footer={state === 'normal' || long ? <Button type="button" variant="outline" onClick={() => setOpen(false)}>关闭</Button> : undefined}>
      {state === 'loading' ? <DataState label="约定详情" loading /> : state === 'error' ? <DataState label="约定详情" error="读取约定时服务没有响应（fixture）。" onRetry={() => record('retry', 'detail')} /> : <div className="ui-stack"><Details state={state} /><AsyncTaskStatus state="running" message="正在评估履行证据。" progress={40} /></div>}
    </DetailSheet>
  );
  return (
    <EditSheet open={open} onOpenChange={setOpen} trigger={trigger} title={long ? LONG : '编辑约定'}
      busy={state === 'busy'} submitDisabled={state === 'disabled'}
      error={state === 'error' ? '约定已经在其他设备上被修改。草稿已保留，请重新读取后再提交。' : undefined}
      onSubmit={data => { record('edit-submit', Object.fromEntries(data)); setOpen(false); }}>
      <FormSection title="约定内容" description={long ? LONG : '提议需要她判断；受理不等于接受或履行。'}>
        <FormField label="约定内容" required error={state === 'error' ? '请填写约定内容' : undefined}>
          {p => <Textarea {...p} name="title" rows={3} defaultValue={long ? LONG : state === 'error' ? '' : '周六一起去看展'} />}
        </FormField>
      </FormSection>
      <FormSection title="时间" columns={2}>
        <FormField label="最早开始" hint="北京时间，可留空">{p => <Input {...p} name="start" type="time" defaultValue="10:00" />}</FormField>
        <FormField label="最迟期限" required>{p => <Input {...p} name="end" type="time" defaultValue="18:00" />}</FormField>
        <FormField label="提出原因" wide hint={long ? LONG_WORD : undefined}>{p => <Input {...p} name="reason" defaultValue={long ? LONG : '想一起放松一下'} />}</FormField>
      </FormSection>
    </EditSheet>
  );
}

function ReadingFooterDemo({state}:{state:string}){
  const [open,setOpen]=useState(true),unavailable=['empty','loading','disabled'].includes(state),count=state==='empty'?0:100;
  return <DetailSheet open={open} onOpenChange={setOpen} footerLayout="reading" title="阅读记录与导航" hideDescription={false} description="查看记录不会修改业务内容，正文独立滚动，页脚操作始终可达。" footer={<div className="ui-stack w-full">
    <nav aria-label="阅读导航" className="ui-actions"><span className="mr-auto text-xs text-muted-foreground">已加载 {count} 条记录</span><Button size="sm" variant="outline" disabled={unavailable} onClick={()=>record('reading-top')}>回到顶部</Button><Button size="sm" variant="outline" disabled={unavailable} onClick={()=>record('reading-bottom')}>前往底部</Button></nav>
    <div className="ui-actions"><span className="min-w-0 flex-1 text-xs text-muted-foreground">{state==='long'?'这是较长的阅读说明，原草稿与当前选择仍然保留。'.repeat(3):'只读浏览，原草稿保持。'}</span><Button disabled={unavailable} onClick={()=>record('reading-continue')}>继续这段对话</Button></div>
  </div>}>
    <DataState label="阅读记录" loading={state==='loading'} error={state==='error'?'记录暂未读全，请重试。':undefined} empty={state==='empty'} hasData={!['empty','loading','error'].includes(state)} onRetry={()=>record('reading-retry')}>
      <div className="ui-stack">{Array.from({length:state==='long'?30:3},(_,index)=><p key={index}>第 {index+1} 条记录：{state==='long'?LONG:'用于核对阅读正文、页脚控件和滚动。'}</p>)}</div>
    </DataState>
  </DetailSheet>;
}

const TAB_LABELS = ['当天安排', '接下来几天', '意向', '约定', '生活倾向'];
function DateFieldDemo({state}:{state:string}){
  const [value,setValue]=useState(state==='empty'?'':'2026-11-30');
  return <form className="ui-stack" onSubmit={event=>event.preventDefault()}><FormSection title="日程日期"><FormField label="查看日程日期">{attrs=><DateField {...attrs} name="localDate" displayFormat="chinese" value={value} disabled={state==='disabled'} onChange={(event:{target:{value:string}})=>{setValue(event.target.value);record('date',event.target.value);}}/>}</FormField></FormSection></form>;
}
function TimeFieldDemo({state}:{state:string}){
  const [time,setTime]=useState(state==='normal'?'09:30:15':'');
  const [dateTime,setDateTime]=useState(state==='normal'?'2026-11-30T10:15:30.123':'');
  return <form className="ui-stack" onSubmit={event=>{event.preventDefault();record('time-fields',Object.fromEntries(new FormData(event.currentTarget)));}}><FormSection title="时间输入">
    <FormField label="独立时间">{attrs=><FieldInput {...attrs} aria-label="独立时间" name="time" type="time" value={time} disabled={state==='disabled'} onChange={event=>setTime(event.target.value)}/>}</FormField>
    <FormField label="履行起点">{attrs=><DateTimeField {...attrs} aria-label="履行起点" name="localDateTime" value={dateTime} disabled={state==='disabled'} onChange={(event:{target:{value:string}})=>setDateTime(event.target.value)}/>}</FormField>
  </FormSection><Button type="submit" disabled={state==='disabled'}>读取表单值</Button></form>;
}
function TabsDemo({ state, withActions = false }: { state: string; withActions?: boolean }) {
  const labels = state === 'diagnostic' ? ['任务中心','模型调用记录','服务诊断'] : state === 'long' ? [...TAB_LABELS, '需要提前确认的重要约定', '历史记录与原始请求'] : TAB_LABELS;
  return (
    <ResponsiveTabs label={state === 'diagnostic' ? '诊断分区' : '日程分区'} defaultValue={state === 'long' ? 'tab-6' : 'tab-0'} onValueChange={v => record('tab', v)}
      variant={withActions ? 'line' : undefined}
      actions={withActions ? <Button variant="outline" disabled={state === 'disabled'} onClick={()=>record('tabs-action')}><InfoIcon aria-hidden="true"/>系统事件</Button> : undefined}
      items={labels.map((label, index) => ({ value: `tab-${index}`, label, disabled: state === 'disabled' && index === 2, content: <p className="py-3 text-sm">{label}：{state === 'long' ? LONG : '这里是该分区的内容。'}</p> }))} />
  );
}

function FormDemo({ state }: { state: string }) {
  const long = state === 'long', disabled = state === 'disabled';
  return (
    <form className="ui-stack" onSubmit={e => { e.preventDefault(); record('form-submit', Object.fromEntries(new FormData(e.currentTarget))); }}>
      <fieldset disabled={disabled} className="ui-stack m-0 min-w-0 border-0 p-0">
        <FormSection title={long ? LONG : '基本信息'} description={long ? LONG_WORD : '名称在列表和通知中显示。'} columns={2}>
          <FormField label={long ? LONG : '显示名称'} required error={state === 'error' ? '名称不能为空' : undefined}>{p => <Input {...p} name="name" defaultValue={state === 'error' ? '' : long ? LONG_WORD : '小雨'} />}</FormField>
          <FormField label="称呼" hint={long ? LONG : '她如何称呼你。'}>{p => <Input {...p} name="nickname" defaultValue="你" />}</FormField>
          <FormField label="简介" wide>{p => <Textarea {...p} name="bio" rows={3} defaultValue={long ? LONG : ''} />}</FormField>
        </FormSection>
      </fieldset>
      <FormActions status={state === 'error' ? '有 1 项需要修改' : disabled ? '当前账户只读，不能保存' : '修改尚未保存'}>
        <Button type="reset" variant="outline" disabled={disabled}>还原</Button>
        <Button type="submit" disabled={disabled}>保存修改</Button>
      </FormActions>
    </form>
  );
}

function InlineFormDemo({ state }: { state: string }) {
  const [text, setText] = useState(state === 'empty' ? '' : state === 'long' ? LONG_WORD : '这一天的小事也值得记住。');
  const disabled = state === 'disabled' || state === 'loading';
  return <InlineForm onSubmit={event => {event.preventDefault(); record('inline-submit', text);}}
    actions={<Button type="submit" disabled={disabled || !text.trim()}>{state === 'loading' ? '正在处理…' : '留言'}</Button>}>
    <FormField label={state === 'long' ? LONG : '读完后，想对她说'} error={state === 'error' ? '这次留言未能送达，输入已保留。' : undefined}>
      {props => <Input {...props} aria-label="留言内容" value={text} placeholder="留下你的回应…" disabled={disabled} onChange={event => setText(event.target.value)} />}
    </FormField>
  </InlineForm>;
}

function TaskDemo({ state }: { state: string }) {
  const s = (state === 'long' ? 'failed' : state) as AsyncTaskState;
  return <AsyncTaskStatus state={s} message={state === 'long' ? LONG : s === 'failed' ? '图片服务没有在 120 秒内返回结果。' : '为 2026-11-17 规划日程。'}
    progress={s === 'running' ? 60 : undefined} updatedAt="更新于 2026-11-16 10:30（北京时间）"
    onRetry={() => record('retry', 'task')} onCancel={() => record('cancel', 'task')}
    failure={s === 'failed' ? state === 'long' ? LONG_WORD.repeat(3) : 'provider_timeout after 120s' : undefined} />;
}

const FEEDBACK_TITLES: Record<string, string> = { information: '日程按北京时间显示', 'action-required': '有 2 项建议等待你确认', warning: '部分记录暂未读全', error: '保存失败' };
function FeedbackDemo({ state }: { state: string }) {
  const kind = (state === 'long' ? 'warning' : state) as FeedbackKind;
  return <Feedback kind={kind} title={state === 'long' ? LONG : FEEDBACK_TITLES[kind]}
    actions={kind === 'action-required' || kind === 'error' || state === 'long' ? <Button type="button" variant="outline" onClick={() => record('feedback-action', kind)}>{kind === 'error' ? '重新保存' : '去处理'}</Button> : undefined}
    failure={state === 'long' ? LONG_WORD : undefined}>{state === 'long' ? LONG : '这是一条固定的示例反馈文本。'}</Feedback>;
}

function PageDemo({ state }: { state: string }) {
  const long = state === 'long';
  return (
    <PageContainer eyebrow="生活与约定" title={long ? LONG : '我们的约定'} description={long ? LONG_WORD : '提出、接受、实际执行和履约分别记录。'}
      actions={<><Button type="button" variant="outline" onClick={() => record('refresh')}>刷新</Button><Button type="button" onClick={() => record('propose')}>和她约定</Button></>}>
      <PageSection title="进行中" description="履行以约定窗口内的事实及评估为依据。" actions={<Button type="button" variant="ghost">查看全部</Button>}>
        <Records state={state} />
      </PageSection>
    </PageContainer>
  );
}

/* The acceptance proof: a brand-new settings form composed only of shared
   patterns. No page CSS, no layout decisions beyond choosing components. */
function NotificationSettings({ state }: { state: string }) {
  const [open, setOpen] = useState(true);
  const [digest, setDigest] = useState('daily');
  const busy = state === 'busy';
  return (
    <EditSheet open={open} onOpenChange={setOpen} trigger={<Button type="button" variant="outline">通知偏好设置</Button>}
      title="通知偏好设置" description="关闭某一类提醒后仍保留通知记录。" submitLabel="保存设置" busy={busy}
      error={state === 'error' ? '设置没有保存：免打扰结束时间需要晚于开始时间。' : undefined}
      onSubmit={data => { record('settings-submit', Object.fromEntries(data)); setOpen(false); }}>
      <FormSection title="提醒方式">
        <FormField label="她主动发来消息时提醒我" inline>{p => <Switch {...p} name="proactive" defaultChecked />}</FormField>
        <FormField label="新的动态发布时提醒我" inline>{p => <Switch {...p} name="moment" />}</FormField>
        <FormField label="约定即将到期时提醒我" inline hint="提前 2 小时提醒。">{p => <Switch {...p} name="promise" defaultChecked />}</FormField>
      </FormSection>
      <FormSection title="免打扰时段" description="时段内只记录通知，不弹出提醒。" columns={2}>
        <FormField label="开始" required>{p => <Input {...p} name="quietStart" type="time" defaultValue="23:00" />}</FormField>
        <FormField label="结束" required error={state === 'error' ? '结束时间需要晚于开始时间' : undefined}>{p => <Input {...p} name="quietEnd" type="time" defaultValue={state === 'error' ? '22:00' : '07:30'} />}</FormField>
      </FormSection>
      <FormSection title="摘要">
        <FormField label="摘要频率">{p => <><ChoiceSelect {...p} value={digest} onChange={(e: any) => setDigest(e.target.value)}><option value="off">不发送</option><option value="daily">每天一次</option><option value="weekly">每周一次</option></ChoiceSelect><input type="hidden" name="digest" value={digest} /></>}</FormField>
        <FormField label="备注" hint="只在本设备显示。">{p => <Textarea {...p} name="note" rows={3} />}</FormField>
      </FormSection>
    </EditSheet>
  );
}

function MigratedDetailDrawer({ state }: { state: string }) {
  const [open, setOpen] = useState(true);
  const long = state === 'long';
  if (!open) return <Button type="button" variant="outline" onClick={() => setOpen(true)}>重新打开</Button>;
  return (
    <DetailDrawer title={long ? LONG : '人物来源'} testId="migrated-drawer" onClose={() => setOpen(false)}
      footer={<Button type="button" variant="outline" onClick={() => setOpen(false)}>完成</Button>}>
      <div className="ui-stack"><Details state={state} /><Records state={long ? 'long' : 'normal'} /></div>
    </DetailDrawer>
  );
}
function MigratedDrawerFrame({ state }: { state: string }) {
  const [open, setOpen] = useState(true);
  const long = state === 'long';
  if (!open) return <Button type="button" variant="outline" onClick={() => setOpen(true)}>重新打开</Button>;
  return (
    <DrawerFrame onClose={() => setOpen(false)}>
      <aside data-testid="person-drawer" className="drawer-form ui-stack" aria-label="小雨">
        <div className="ui-actions"><Button type="button" variant="outline" onClick={() => setOpen(false)}>关闭</Button></div>
        <h2>{long ? LONG : '小雨'}</h2>
        <p>{long ? LONG_WORD : '朋友 · 人物 · 活跃'}</p>
        <p>{long ? LONG : '喜欢在周末逛花市。'}</p>
      </aside>
    </DrawerFrame>
  );
}

// Owner diagnostic records as /api/diagnostic-records/{kind} returns them (raw snake_case rows).
const TURN = 'turn-fixture-0001';
const at = (second: number) => new Date(Date.UTC(2026, 10, 16, 2, 29, second)).toISOString();
function modelRun(n: number, patch: Record<string, unknown>): TurnRecord {
  const created = at(n * 6), seconds = Number(patch.seconds ?? 2.4);
  const data: Record<string, unknown> = {
    id: `mr-${n}`, correlation_id: `turn:${TURN}`, logical_run_id: `run-${n < 3 ? 1 : 2}`, model_call_id: `mc-${n}`, sequence: n < 3 ? n : n - 2, round_count: 2,
    status: 'completed', stage: 'final_response', model_id: 'qwen3-32b', fluctlight_id: 'fl-linxia', queued_at: created, created_at: created, started_at: created,
    completed_at: new Date(Date.parse(created) + seconds * 1000).toISOString(), latency_ms: Math.round(seconds * 1000),
    prompt: { messages: [{ role: 'system', content: '你是林夏。' }, { role: 'user', content: '今天去看展了吗？' }] }, response: { content: '去了，人不多，下次一起去。' }, ...patch,
  };
  delete data.seconds;
  return { id: `mr-${n}`, ref: `mr-${n}`, kind: 'model-runs', occurred_at: created, data };
}
const agentRun = (id: string, agent: string, patch: Record<string, unknown> = {}): TurnRecord =>
  ({ id, ref: id, kind: 'agent-runs', occurred_at: at(0), data: { fluctlight_id: 'fl-linxia', agent_id: agent, run_id: id, correlation_id: `turn:${TURN}`, status: 'completed', source: 'agent_runs', started_at: at(0), ...patch } });
function turnRecords(state: string): { modelRuns: TurnRecord[]; agentRuns: TurnRecord[] } {
  if (state === 'empty') return { modelRuns: [], agentRuns: [] };
  if (state === 'long') return {
    modelRuns: [modelRun(1, { role: 'fact_only_reply', status: 'failed', stage: 'failed', seconds: 41.5, response: undefined, model_id: LONG_WORD, error_code: 'schema_mismatch', error: `${LONG}。${LONG_WORD}`, prompt: Array.from({ length: 40 }, (_, i) => `第 ${i + 1} 段：${LONG}`).join('\n') }),
      modelRun(2, { role: 'fact_only_reply', seconds: 12, response: Array.from({ length: 30 }, (_, i) => `输出 ${i + 1}：${LONG}${LONG_WORD}`).join('\n') })],
    agentRuns: [agentRun('ar-long', LONG_WORD, { status: 'failed', failure_code: 'agent_run_failed', failure_stage: LONG_WORD })],
  };
  // Returned newest first on purpose: the timeline orders by recorded time.
  return {
    modelRuns: [
      modelRun(4, { role: 'fact_only_reply', seconds: 3.1 }),
      modelRun(3, { role: 'fact_only_reply', status: 'failed', stage: 'failed', seconds: 30, response: undefined, error_code: 'provider_unavailable', error: 'provider HTTP 503: upstream overloaded' }),
      modelRun(2, { scenario: 'tools.select', role: 'system_one_decision', seconds: 0.9, response: { tools: ['wardrobe.read'] } }),
      modelRun(1, { role: 'conversation_cognition', seconds: 2.1 }),
    ],
    agentRuns: [agentRun('ar-1', 'conversation_cognition', { status: 'failed', failure_code: 'agent_run_failed', failure_stage: 'reply' }), agentRun('ar-2', 'reflection')],
  };
}
function turnReader(state: string): TurnRecordReader {
  return async kind => {
    record('turn-read', kind);
    if (state === 'loading') return new Promise(() => {});
    if (state === 'read-error') throw new Error('诊断服务暂时没有响应（fixture）。');
    const rows = turnRecords(state);
    return { items: kind === 'model-runs' ? rows.modelRuns : rows.agentRuns, next_cursor: '' };
  };
}
function TurnDetailsDemo({ state }: { state: string }) {
  const [open, setOpen] = useState(true);
  if (!open) return <Button type="button" variant="outline" onClick={() => setOpen(true)}>重新打开</Button>;
  return <TurnDetailsDrawer turnId={state === 'long' ? `${TURN}-${LONG_WORD}` : TURN} read={turnReader(state)} onClose={() => setOpen(false)} />;
}

function DiagnosticLoopsDemo({state}:{state:string}){
 const raws=state==='empty'?[]:[
  modelRun(3,{logical_run_id:'loop-a',role:'conversation_cognition',sequence:3,status:state==='running'?'running':'completed',stage:state==='running'?'pending':'final_response',model_id:state==='long'?LONG_WORD:'qwen3-32b'}),
  modelRun(2,{logical_run_id:'loop-a',role:'conversation_cognition',sequence:2,status:'failed',stage:'failed',error_code:'provider_unavailable'}),
  modelRun(1,{logical_run_id:'loop-a',role:'conversation_cognition',sequence:1,stage:'tool_request'}),
  modelRun(4,{logical_run_id:'reply-child',parent_run_id:'loop-a',role:'fact_only_reply'}),
 ];
 const selected=state==='partial'?raws.slice(0,2):raws;
 const rows=selected.map((row,index)=>diagnosticProjection(row,index,[{id:'fl-linxia',name:'林夏'}]));
 const view={rows:{value:rows},statusLabel:(status:string)=>({success:'成功',error:'失败',pending:'处理中'}[status]||'状态待确认'),recordTime:(row:any)=>userInstant(row._record.occurred_at),selectRecord:(row:any)=>record('open-physical-call',row.id)};
 return <DataState label="模型调用" loading={state==='loading'} error={state==='error'?'调用记录读取失败（fixture）。':undefined} hasData={!['loading','error'].includes(state)} onRetry={()=>record('retry','model-calls')}><DiagnosticRecords view={view}/></DataState>;
}

function NavigationDemo({state}: {state: string}) {
  const [value, setValue] = useState('chat');
  return <MobileNavigation value={value} onSelect={next => {setValue(next); record('navigate', next);}} items={[
    ['chat', '聊天', MessageCircleIcon], ['feed', '动态', LeafIcon], ['life', '生活', SproutIcon], ['library', '角色', UsersIcon], ['more', '更多', LayoutGridIcon],
  ].map(([id, label, Icon]: any) => ({value: id, label: state === 'long' ? label + '与更多内容' : label, icon: <Icon/>, disabled: state === 'disabled' && id === 'chat'}))}/>;
}
function CompactDemo({state}: {state: string}) {
  const [open, setOpen] = useState(true);
  return <ResponsiveSheet mobileMode="dialog" open={open} onOpenChange={setOpen} busy={state === 'busy'}
    title="确认当前操作" trigger={<Button>打开确认</Button>}
    footer={<Button disabled={state === 'busy'} onClick={() => setOpen(false)}>返回</Button>}>
    <p>{state === 'long' ? LONG : '请核对当前内容，再继续操作。'}</p>
  </ResponsiveSheet>;
}
function WorkspaceDialogDemo({state}: {state: string}) {
  const [open,setOpen]=useState(true),busy=state==='busy';
  return <><Button onClick={() => setOpen(true)}>查看业务详情</Button><WorkspaceDialog open={open} onOpenChange={setOpen} title={['long','header-action'].includes(state)?LONG:'业务记录'} headerAction={state==='header-action'?<Button type="button" variant="ghost" size="icon" aria-label="记录信息" onClick={()=>record('header-action')}><InfoIcon/></Button>:undefined} mobileMode={state==='sheet'?'sheet':state==='dialog'?'dialog':'page'} busy={busy}
    footer={<Button disabled={busy} onClick={() => setOpen(false)}>返回列表</Button>}>
    <div className="ui-stack"><p>{state==='long'?LONG.repeat(10):'这里是同一业务记录的详情。'}</p><Input aria-label="补充说明" disabled={busy}/></div>
  </WorkspaceDialog></>;
}
const CHAT_REPLY_TEXT: Record<string,string> = {
  normal: '（把杯子放回桌上，停了一会儿。）没有。\n只是觉得，你可以早点告诉我。（心声：其实在意的，是他有没有把我的话放在心上。）',
  open: '（抬眼看了看你，神色缓和下来。）嗯，说到做到。（心声：其实在意的，是他有没有把我的话放在心上。）',
  interleaved: '（低头搅了搅咖啡）嗯……其实我也没生气。（抬眼看了你一下）就是有点在意，我（顿了顿）只是不想吵。（心里想：有点委屈）算了，下次记得说。',
  'speech-only': '好呀，明天见。',
};
function ChatReplyDemo({state}:{state:string}){
  const text=CHAT_REPLY_TEXT[state]??`（${LONG}）${LONG}\n${LONG_WORD}（心声：${LONG}）`;
  return <div className="replica-chat"><Message className="companion-message">
    <CharacterAvatar className="replica-message-avatar" name="摇光" initial="摇" color="var(--secondary)"/>
    <MessageContent className="companion-message-body"><MessageHeader className="companion-message-meta">摇光</MessageHeader>
      <ChatReplyExpression text={text} defaultThoughtOpen={state==='open'}/>
    </MessageContent>
  </Message></div>;
}
function ChatAttachmentDemo({state}:{state:string}){
  return <div className="replica-chat"><Message className="companion-message">
    <CharacterAvatar className="replica-message-avatar" name="林岚" initial="岚" color="var(--secondary)"/>
    <MessageContent className="companion-message-body"><MessageHeader className="companion-message-meta">林岚</MessageHeader>
      <Bubble className="replica-message-bubble" variant="outline"><BubbleContent className="companion-bubble">
        {state==='long'?LONG:'给你看看这里。'}
        <AttachmentGroup className="companion-message-attachments"><ChatAttachment src={`http://127.0.0.1:5196/fixture/attachment/${state}`} alt={state==='long'?LONG:'聊天图片预览样本'} onOpen={()=>record('attachment-open')}/></AttachmentGroup>
      </BubbleContent></Bubble>
    </MessageContent>
  </Message></div>;
}
const RENDER: Record<GalleryId, (state: string) => ReactNode> = {
  'chat-reply': s => <ChatReplyDemo state={s}/>,
  'chat-attachment': s => <ChatAttachmentDemo state={s}/>,
  'diagnostic-loops': s => <DiagnosticLoopsDemo state={s}/>,
  'turn-details': s => <TurnDetailsDemo state={s} />,
  'workspace-dialog': s => <WorkspaceDialogDemo state={s}/>,
  'mobile-navigation': s => <NavigationDemo state={s}/>,
  'bottom-sheet': s => <SheetDemo kind="detail" state={s} mobileMode="sheet"/>,
  'compact-dialog': s => <CompactDemo state={s}/>,
  'migrated-detail-drawer': s => <MigratedDetailDrawer state={s} />,
  'migrated-drawer-frame': s => <MigratedDrawerFrame state={s} />,
  page: s => <PageDemo state={s} />,
  'date-field': s => <DateFieldDemo state={s}/>,
  'time-field': s => <TimeFieldDemo state={s}/>,
  'operation-issue-entry': s => <OperationIssueNotice count={s==='empty'?0:s==='long'?1234:1} onOpen={()=>record('operation-inspect')}/>,
  'diagnostic-record': s => <DiagnosticRecordView record={['normal','long'].includes(s)?{kind:'model-runs',ref:'fixture-record',data:{status:'completed',prompt:[{role:'user',content:s==='long'?LONG.repeat(30):'保留真实记录的输入。'}],response:{content:'已记录的输出',tool_calls:[{name:'record_note',arguments:{text:'原始工具参数保留'}}]},metrics:{elapsed_ms:1200},unknown_field:{empty:null,enabled:false,count:0}}}:undefined} loading={s==='loading'} error={s==='error'?'该记录暂未读到，原查询保持。':''} onRetry={()=>record('diagnostic-retry')}/>,
  'detail-sheet': s => <SheetDemo kind="detail" state={s} />,
  'reading-footer': s => <ReadingFooterDemo state={s}/>,
  'edit-sheet': s => <SheetDemo kind="edit" state={s} />,
  tabs: s => <TabsDemo state={s} />,
  'tabs-actions': s => <TabsDemo state={s} withActions />,
  promises: s => <PromisesFixture state={s}/>,
  'promise-detail': s => <PromisesFixture state={s} view="detail"/>,
  'promise-form': s => <PromisesFixture state={s} view="form"/>,
  form: s => <FormDemo state={s} />,
  'inline-form': s => <InlineFormDemo state={s} />,
  'task-status': s => <TaskDemo state={s} />,
  feedback: s => <FeedbackDemo state={s} />,
  'record-list': s => <Records state={s} />,
  'detail-fields': s => <Details state={s} />,
  'settings-form': s => <NotificationSettings state={s} />,
};
const GALLERY = Object.fromEntries(Object.entries(GALLERY_CATALOG).map(([id, e]) => [id, { ...e, states: e.states as readonly string[], render: RENDER[id as GalleryId] }])) as Record<string, { title: string; overlay: boolean; states: readonly string[]; render: (state: string) => ReactNode }>;

export function Gallery({ component, state }: { component: string | null; state: string | null }) {
  const entry = component ? GALLERY[component] : null;
  if (!entry) return (
    <PageContainer eyebrow="UI LAB · 仅开发与测试" title="共享组件" description="每个组件都可切换适用状态；数据固定，不连接服务。">
      <RecordList label="组件列表">
        {Object.entries(GALLERY).map(([id, e]) => (
          <RecordListItem key={id} title={e.title} meta={e.states.join(' · ')} actions={<Button asChild variant="outline"><a href={`?fixture=gallery&component=${id}&state=${e.states[0]}`}>查看</a></Button>} />
        ))}
      </RecordList>
    </PageContainer>
  );
  const current = state && entry.states.includes(state) ? state : entry.states[0];
  return (
    <div className="ui-stack">
      <nav aria-label="组件状态" className="ui-actions" data-gallery-states>
        <Button asChild variant="ghost"><a href="?fixture=gallery">全部组件</a></Button>
        {entry.states.map(s => <Button key={s} asChild variant={s === current ? 'default' : 'outline'}><a href={`?fixture=gallery&component=${component}&state=${s}`} aria-current={s === current ? 'page' : undefined}>{s}</a></Button>)}
      </nav>
      <div data-gallery-target data-component={component} data-state={current} className="min-w-0">{entry.render(current)}</div>
    </div>
  );
}
