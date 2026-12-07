// Readable presentation of one stored model call (input messages and output).
// Pure data shaping only: labels, enum translations, grouping and reference
// resolution. The stored record is never rewritten; the raw JSON stays one
// toggle away in the call record view. Unknown fields keep their stored key —
// no invented Chinese names and no catch-all "其他内容" label.

/** Field names whose meaning is fixed by the backend task contracts. @type {Record<string,string>} */
export const callFieldLabels={
 // shared record fields
 text:'正文',content:'内容',message:'说明',summary:'摘要',result:'结果',status:'状态',role:'消息角色',name:'名称',description:'描述',type:'类型',source:'来源',value:'记录值',reason:'原因',error:'错误',code:'错误代码',detail:'详细说明',details:'详情',model:'模型',model_id:'模型',created_at:'记录时间',started_at:'开始时间',completed_at:'完成时间',revision:'版本',kind:'类型',ref:'记录引用',context:'请求上下文',
 structured:'结构化结果',normalized_fields:'已规范化字段',structured_diagnostic:'结构化解析诊断',normalization:'规范化方式',streamed:'流式返回',tools:'可用工具',function:'工具定义',parameters:'参数结构',properties:'字段定义',required:'必填字段',additionalProperties:'允许额外字段',strict:'严格模式',tool_choice:'工具选择策略',response_format:'输出格式',temperature:'随机度',max_tokens:'输出上限',tool_calls:'工具请求',executed_tool_calls:'已执行工具',arguments:'参数',finish_reason:'结束原因',usage:'用量',prompt_tokens:'输入词元',completion_tokens:'输出词元',total_tokens:'总词元',
 // persona and life context
 persona:'人物资料',identity:'身份',age:'年龄',gender:'性别',height_cm:'身高（厘米）',occupation:'职业',personality:'性格',general_preferences:'通用偏好',character_constraints:'角色约束',preferences:'偏好',style_preferences:'穿搭风格偏好',daily_outfit_preferences:'日常穿搭偏好',legacy_preferences:'旧版穿搭偏好',
 current_life:'当前生活',timezone:'时区',authority_status:'状态依据',scene:'场景',activity:'活动',location:'地点',behavior_state:'行为状态',sleeping:'睡眠中',current_time:'当前时间',presence:'在场情况',current_task:'当前事项',user_presence:'用户在场',world_effects:'世界事件影响',start_at:'开始时间',end_at:'结束时间',effects:'影响',scope:'范围',
 // wardrobe preparation
 select_only:'仅选择穿搭',starter_items_allowed:'允许补齐初始衣物',current_appearance:'当前穿戴',body_fields:'身体状态',wearing_state:'穿着状态',item_refs:'物品引用',registered_items:'物品目录',id:'编号',key:'局部引用',slot:'部位',clothing_type:'衣物类型',seasons:'适用季节',ownership:'拥有关系',availability:'可用状态',source_verified:'来源已核实',selectable:'可选',plans:'方案',tags:'情境标签',unusable_item_refs:'不可用成员引用',selection_feedback:'选择校验反馈',selectable_item_refs:'可选物品引用',items:'条目',wear_item_refs:'拟穿戴引用',
};

// Output keys whose meaning is specific to the wardrobe preparation contract
// (top level exactly items, plans, wear_item_refs, reason).
const wardrobeOutputLabels={items:'拟新增衣物',plans:'方案',wear_item_refs:'拟穿戴引用',reason:'选择依据'};

const option=list=>Object.fromEntries(list);
const clothing=option([['outer','外套'],['outerwear','外套'],['upper_body','上装'],['top','上装'],['lower_body','下装'],['bottom','下装'],['full_body','连身服装'],['underwear','内衣'],['panties','内裤'],['socks','袜子'],['shoes','鞋履'],['accessory','配饰'],['head','帽子与头饰']]);
const enumLabels={
 clothing_type:clothing,slot:clothing,
 ownership:option([['owned','已拥有'],['borrowed','借用'],['unknown','所有权未确认']]),
 availability:option([['available','可用'],['unavailable','不可用'],['lost','已遗失']]),
 seasons:option([['spring','春'],['summer','夏'],['autumn','秋'],['winter','冬']]),
 status:option([['completed','已完成'],['failed','失败'],['pending','等待中'],['running','进行中'],['ready','已就绪'],['cancelled','已取消']]),
 role:option([['system','运行规则'],['developer','任务规则'],['user','用户输入'],['assistant','模型'],['tool','工具回执']]),
 type:option([['function','函数工具'],['object','对象'],['string','文本'],['number','数字'],['integer','整数'],['boolean','布尔值'],['array','列表']]),
};
const toolNames=option([['capability_catalog','能力目录查询'],['schedule_read','日程查询'],['memory_search','记忆检索'],['world_read','世界状态查询'],['wardrobe_read','衣柜查询']]);
export function toolDisplayName(name){const key=String(name||'').trim();return toolNames[key]||'';}

/** Known field label, or the stored key itself when the field is unknown. */
export function callFieldLabel(key,overrides={}){
 const label=overrides[key]??callFieldLabels[key];
 return label?{label,known:true}:{label:String(key),known:false};
}

/** "可用（available）" for a known enum value; null when not translated. */
export function callEnumLabel(field,value){
 const label=typeof value==='string'&&enumLabels[field]?.[value];
 return label?`${label}（${value}）`:null;
}

export function isEmptyValue(value){
 return value==null||value===''||Array.isArray(value)&&!value.length||isPlainObject(value)&&!Object.keys(value).length;
}

export function isPlainObject(value){return value!==null&&typeof value==='object'&&!Array.isArray(value);}

function parseJSON(value){
 if(typeof value!=='string'||!/^\s*[\[{]/.test(value))return {ok:false};
 try{return {ok:true,value:JSON.parse(value)};}catch{return {ok:false};}
}

const roleNames={system:'运行规则',developer:'任务规则',user:'任务数据',assistant:'模型',tool:'工具回执',function:'工具回执'};
const messageRoles=new Set(Object.keys(roleNames));

function messageList(value){
 const parsed=typeof value==='string'?parseJSON(value).value:value;
 const rows=Array.isArray(parsed)?parsed:Array.isArray(parsed?.messages)?parsed.messages:null;
 return rows&&rows.length&&rows.every(row=>isPlainObject(row)&&messageRoles.has(row.role))?{rows,envelope:Array.isArray(parsed)?null:parsed}:null;
}

/**
 * Split a long rule text on its top-level "# " headings. Text before the
 * first heading stays as its own leading section. Sub-headings remain inside
 * their section so the hierarchy is not flattened.
 */
export function promptSections(text){
 const sections=[];let current=null;
 for(const line of String(text).split('\n')){
  const heading=/^#\s+(.+?)\s*$/.exec(line);
  if(heading){current={title:heading[1],lines:[]};sections.push(current);continue;}
  if(!current){current={title:'',lines:[]};sections.push(current);}
  current.lines.push(line);
 }
 return sections.map(({title,lines})=>({title,text:lines.join('\n').trim()})).filter(section=>section.title||section.text);
}

/** One readable block per stored message: rule sections, structured data or text. */
function messageBlock(message,index){
 const block={index,role:message.role,roleLabel:roleNames[message.role]||message.role,name:message.name||'',toolCallId:message.tool_call_id||'',toolCalls:Array.isArray(message.tool_calls)?message.tool_calls:[]};
 const content=message.content;
 const parsed=parseJSON(content);
 if(parsed.ok)return {...block,kind:'data',data:parsed.value};
 if(typeof content==='string'){
  const sections=promptSections(content);
  return sections.some(section=>section.title)?{...block,kind:'sections',sections}:{...block,kind:'text',text:content};
 }
 return {...block,kind:'value',data:content};
}

/**
 * Input view: ordered message blocks plus envelope fields (model, tools …)
 * that were stored next to the messages. Non-message prompts become a single
 * data block so no stored value is dropped.
 */
export function callInputView(prompt){
 const list=messageList(prompt);
 if(!list){const parsed=parseJSON(prompt);return {blocks:[{index:0,role:'',roleLabel:'',kind:parsed.ok||typeof prompt!=='string'?'data':'text',data:parsed.ok?parsed.value:prompt,text:typeof prompt==='string'?prompt:'',toolCalls:[]}],envelope:{}};}
 const envelope=list.envelope?Object.fromEntries(Object.entries(list.envelope).filter(([key])=>key!=='messages')):{};
 return {blocks:list.rows.map(messageBlock),envelope};
}

/**
 * Output view. The stored response is usually {text, structured, …}; older or
 * transport shapes carry choices/message/output_text. The structured result
 * (or the JSON the model returned as text) is the primary result; every other
 * stored field stays under details with its own key.
 */
export function callOutputView(response){
 let value=response;
 const parsed=parseJSON(value);if(parsed.ok)value=parsed.value;
 if(!isPlainObject(value))return {result:value,resultSource:'response',details:{},textNote:''};
 const details={...value};let result,resultSource='',textNote='';
 const take=key=>{const item=details[key];delete details[key];return item;};
 if(isPlainObject(value.structured)&&Object.keys(value.structured).length){
  result=take('structured');resultSource='structured';
  if(typeof details.text==='string'&&parseJSON(details.text).ok){take('text');textNote='模型返回的原文是同一份 JSON，已按结构化结果展示；逐字原文可在「查看原始 JSON」中核对。';}
 }else{
  const transport=Array.isArray(value.choices)?value.choices[0]?.message?.content:isPlainObject(value.message)?value.message.content:undefined;
  const textKey=['text','output_text','content'].find(key=>typeof value[key]==='string'&&value[key]!=='');
  const raw=transport??(textKey?value[textKey]:undefined);
  if(raw!==undefined){
   if(transport===undefined)take(textKey);
   const inner=parseJSON(raw);result=inner.ok?inner.value:raw;resultSource=inner.ok?'text-json':'text';
   if(isEmptyValue(details.structured))delete details.structured;
  }else return {result:undefined,resultSource:'',details,textNote};
 }
 return {result,resultSource,details,textNote};
}

/** Label overrides for a result whose keys follow the wardrobe contract. */
export function callOutputLabels(result){
 return isPlainObject(result)&&'wear_item_refs' in result?wardrobeOutputLabels:{};
}

/** Order result fields: short explanations first, then lists, then the rest. */
export function orderedResultEntries(result){
 const rank=([,item])=>typeof item==='string'?0:Array.isArray(item)?1:isPlainObject(item)?2:3;
 return Object.entries(result).map((entry,index)=>({entry,index})).sort((a,b)=>rank(a.entry)-rank(b.entry)||a.index-b.index).map(({entry})=>entry);
}

const titleKeys=['description','name','title','summary','text','label'];
const idKeys=new Set(['id','key','ref','tool_call_id']);

/** Name or description that identifies one list item in a single line. */
export function itemTitle(item){
 const key=titleKeys.find(name=>typeof item[name]==='string'&&item[name].trim());
 return key?{key,text:item[key]}:null;
}

export function isIdField(key){return idKeys.has(key)||/_id$/.test(key);}
export function isRefField(key){return /(^|_)refs?$/.test(key)&&!idKeys.has(key);}

/**
 * Index of id/key → title across the given values, so references such as
 * item_refs or wear_item_refs can show which item they point to.
 */
export function referenceIndex(...values){
 const index=new Map(),seen=new Set();
 const visit=value=>{
  if(!value||typeof value!=='object'||seen.has(value))return;seen.add(value);
  if(Array.isArray(value)){value.forEach(visit);return;}
  const title=itemTitle(value);
  for(const key of ['id','key'])if(title&&typeof value[key]==='string'&&value[key]&&!index.has(value[key]))index.set(value[key],title.text);
  Object.values(value).forEach(visit);
 };
 values.forEach(visit);
 return index;
}

/** Character count shown next to collapsed long text. */
export function textSizeLabel(text){const length=String(text).length;return length>=1000?`${(length/1000).toFixed(1)} 千字`:`${length} 字`;}
