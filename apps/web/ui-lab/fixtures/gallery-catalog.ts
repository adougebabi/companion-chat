// Single source for the gallery's components and their applicable states.
// Shared by the UI Lab page and e2e/gallery.spec.ts (plain data, no imports).
export const GALLERY_CATALOG = {
  'chat-reply': { title: '角色回复：动作、气泡与心声', overlay: false, states: ['normal','open','interleaved','speech-only','long'] },
  'chat-attachment': { title: '聊天图片预览', overlay: false, states: ['normal','wide','square','portrait','long','error'] },
  'mobile-navigation': { title: '手机主导航', overlay: false, states: ['normal', 'long', 'disabled'] },
  'bottom-sheet': { title: '手机底部操作', overlay: true, states: ['normal', 'long', 'empty', 'loading', 'error'] },
  'workspace-dialog': { title: '业务详情与编辑浮层', overlay: true, states: ['page', 'sheet', 'dialog', 'long', 'busy', 'header-action'] },
  'compact-dialog': { title: '手机简短确认', overlay: true, states: ['normal', 'long', 'busy'] },
  page: { title: '页面容器与内容区', overlay: false, states: ['normal', 'long', 'empty', 'loading', 'error'] },
  'date-field': { title: '中文日期阅读与日历选择', overlay: false, states: ['normal','empty','disabled'] },
  'time-field': { title: '中文时间输入提示', overlay: false, states: ['normal','empty','disabled'] },
  'operation-issue-entry': {title:'条件操作排查入口',overlay:false,states:['normal','long','empty']},
  'diagnostic-record': { title: '集中诊断记录阅读与导出', overlay: false, states: ['normal','long','empty','loading','error'] },
  'detail-sheet': { title: '详情抽屉', overlay: true, states: ['normal', 'long', 'empty', 'loading', 'error'] },
  'reading-footer': { title: '阅读抽屉页脚', overlay: true, states: ['normal','long','empty','loading','error','disabled'] },
  'edit-sheet': { title: '编辑抽屉', overlay: true, states: ['normal', 'long', 'disabled', 'busy', 'error'] },
  tabs: { title: '响应式标签导航', overlay: false, states: ['normal', 'long', 'disabled'] },
  'tabs-actions': { title: '标签导航与独立操作', overlay: false, states: ['normal', 'diagnostic', 'long', 'disabled'] },
  promises: { title: '约定与意向', overlay: false, states: ['normal','long','empty','loading','error','disabled'] },
  'promise-detail': { title: '约定详情', overlay: true, states: ['normal','long','loading','error','history-error'] },
  'promise-form': { title: '提出约定', overlay: true, states: ['normal','long','disabled','error','busy'] },
  form: { title: '表单分组与底部操作区', overlay: false, states: ['normal', 'long', 'disabled', 'error'] },
  'inline-form': { title: '行内留言表单', overlay: false, states: ['normal', 'long', 'empty', 'loading', 'error', 'disabled'] },
  'task-status': { title: '异步任务状态', overlay: false, states: ['queued', 'running', 'succeeded', 'failed', 'cancelled', 'long'] },
  feedback: { title: '信息 / 待处理 / 警告 / 错误反馈', overlay: false, states: ['information', 'action-required', 'warning', 'error', 'long'] },
  'record-list': { title: '列表与空数据', overlay: false, states: ['normal', 'long', 'empty', 'loading', 'error', 'stale'] },
  'detail-fields': { title: '详情字段', overlay: false, states: ['normal', 'long', 'empty'] },
  'settings-form': { title: '新建设置表单（仅组合共享组件）', overlay: true, states: ['normal', 'busy', 'error'] },
  // Existing product components migrated onto ResponsiveSheet (real code, fixture data).
  'migrated-detail-drawer': { title: '已迁移：DetailDrawer', overlay: true, states: ['normal', 'long'] },
  'migrated-drawer-frame': { title: '已迁移：DrawerFrame', overlay: true, states: ['normal', 'long'] },
  // Product component with fixture reads (no service): chat 本轮详情 drawer.
  'diagnostic-loops': { title: '多轮模型调用组', overlay: false, states: ['normal','long','partial','running','empty','loading','error'] },
  'turn-details': { title: '本轮详情（聊天回合时间线）', overlay: true, states: ['normal', 'loading', 'empty', 'read-error', 'long'] },
} as const;
export type GalleryId = keyof typeof GALLERY_CATALOG;
