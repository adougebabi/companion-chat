import fs from 'node:fs';
import path from 'node:path';
import ts from 'typescript';
import {createComponentResolver,owningComponent} from './technical-entry-components.mjs';
import {fileURLToPath} from 'node:url';

const web=fileURLToPath(new URL('../',import.meta.url)),src=path.join(web,'src');
const obsolete=new Set(['JsonDetails','RawRecordDownload','RecordDetails','RequestDecisionSource','WorldItemDownload','readableRecord','mgmt','renderRealTask','renderRealDiagnosticRecord','renderRealWorkflow']);
const failures=[],files=[];
const {businessTechnicalEntries,diagnosticReaderOwners,taskViewConsumers}=await import('../src/approved-ui/technical-entry-policy.mjs');
const allowedReaders=new Set(Object.keys(diagnosticReaderOwners)),mounts=[],entryAttributes=[],taskConsumers=[];
const oldAliases=new Set(['GoalRecordDownload','RecordDownload','ProfileDiagnostic','SourceDownload','WardrobeRecordDownload','NowStateDownload','ErrorRecordDownload']);
function walk(dir){for(const entry of fs.readdirSync(dir,{withFileTypes:true})){const file=path.join(dir,entry.name);if(entry.isDirectory())walk(file);else if(/\.(?:m?js|jsx|tsx?)$/.test(file))files.push(file);}}
walk(src);
const config=ts.readConfigFile(path.join(web,'tsconfig.json'),ts.sys.readFile);
if(config.error)throw new Error(ts.flattenDiagnosticMessageText(config.error.messageText,'\n'));
const {options}=ts.parseJsonConfigFileContent(config.config,ts.sys,web);
const program=ts.createProgram(files,options),render=createComponentResolver(program);
const recoveryMounts=[];
const trackedTasks=new Set(taskViewConsumers.map(row=>row.component));
const legacyOnly=process.argv.includes('--legacy-only');
const defaults={'src/react-app/pages/TaskDetailPage.tsx':'TaskDetailPage','src/react-app/shared/TaskRecordDialog.tsx':'TaskRecordDialog','src/react-app/shared/WorkflowRecovery.tsx':'WorkflowRecovery'};
function propValue(props,name){
 const prop=props.find(p=>(ts.isJsxAttribute(p)||ts.isPropertyAssignment(p)||ts.isShorthandPropertyAssignment(p))&&
  (p.name.text===name||p.name.getText()===name));
 if(!prop)return;
 if(ts.isShorthandPropertyAssignment(prop))return prop.name;
 const value=prop.initializer;
 return value&&ts.isJsxExpression(value)?value.expression:value;
}

for(const file of files){
 const relative=path.relative(web,file),sf=program.getSourceFile(file);
 const legacy=relative.startsWith('src/v3/')||relative.startsWith('src/v3-domain/');
 function positiveGate(node,name){return ts.isIdentifier(node)&&node.text===name||ts.isParenthesizedExpression(node)&&positiveGate(node.expression,name)||ts.isBinaryExpression(node)&&node.operatorToken.kind===ts.SyntaxKind.AmpersandAmpersandToken&&(positiveGate(node.left,name)||positiveGate(node.right,name));}
 function gated(node,name){for(let p=node.parent;p;p=p.parent)if(ts.isBinaryExpression(p)&&p.operatorToken.kind===ts.SyntaxKind.AmpersandAmpersandToken&&positiveGate(p.left,name))return true;return false;}
 const report=(node,reason)=>failures.push(relative+':'+(sf.getLineAndCharacterOfPosition(node.getStart(sf)).line+1)+' '+reason);
 function visit(node){
  if(legacy&&ts.isFunctionDeclaration(node)&&node.name&&obsolete.has(node.name.text))report(node,'旧技术实现仍存在：'+node.name.text);
  if(legacy&&ts.isVariableDeclaration(node)&&ts.isIdentifier(node.name)&&node.name.text==='mgmt')report(node,'旧管理信息折叠实现仍存在');
  if(ts.isCallExpression(node)&&ts.isIdentifier(node.expression)&&obsolete.has(node.expression.text))report(node,'旧技术调用仍存在：'+node.expression.text);
  if(legacy&&(ts.isStringLiteral(node)||ts.isNoSubstitutionTemplateLiteral(node)||ts.isTemplateHead(node)||ts.isTemplateMiddle(node)||ts.isTemplateTail(node))&&/(?:profile-technical|<summary>人格定义与工作人格原始快照|data-compare-detail="full")/.test(node.text))report(node,'旧技术折叠仍存在');
  if(ts.isFunctionDeclaration(node)&&node.name?.text===defaults[relative]){
   const binding=node.parameters[0]?.name,field=binding&&ts.isObjectBindingPattern(binding)?binding.elements.find(item=>item.name.getText(sf)==='surface'):null;
   if(!field?.initializer||!ts.isStringLiteral(field.initializer)||field.initializer.text!=='business')report(node,'共享任务读取器必须默认业务视图，不能由开发者偏好授予诊断能力');
  }

  if((ts.isFunctionDeclaration(node)||ts.isVariableDeclaration(node))&&node.name&&oldAliases.has(node.name.getText(sf)))report(node,'非必要技术封装仍存在：'+node.name.getText(sf));
  const element=render(node);
  if(element){
   const {tag,props}=element;
   if(trackedTasks.has(tag)){
    const expected=taskViewConsumers.find(row=>row.component===tag&&row.file===relative);
    if(!expected)report(node,'任务读取器新增使用场景，必须登记业务/诊断边界：'+tag);
    else{
     taskConsumers.push({component:tag,file:relative});
     const value=propValue(props,expected.attribute);
     if(expected.value&&(!value||!ts.isStringLiteral(value)||value.text!==expected.value))report(node,'任务使用场景必须显式设为 '+expected.value);
     if(expected.binding&&(!value||!ts.isIdentifier(value)||value.text!==expected.binding))report(node,'任务读取器必须传递同一视图能力：'+expected.binding);
     if(expected.gatedBy&&!gated(node,expected.gatedBy))report(node,'模型原文读取器必须只在诊断视图渲染');
    }
   }
   if(tag==='JsonDetails'){
    const hybrid=['src/react-app/pages/TaskDetailPage.tsx','src/react-app/shared/WorkflowRecovery.tsx'].includes(relative);
    const owner=owningComponent(node);
    if(!diagnosticReaderOwners[relative]?.includes(owner))report(node,'未登记的原件阅读组件：'+(owner||'匿名组件'));
    const lifecycle=(relative==='src/react-app/shared/TaskExecutionResults.tsx'&&owner==='TaskLifecycle')||(relative==='src/react-app/shared/TaskFailureDiagnosis.tsx'&&owner==='TaskFailureDiagnosis');
    if((hybrid||lifecycle)&&!gated(node,'diagnostic'))report(node,'共享任务读取器原件必须由诊断视图能力守卫，不能依赖开发者开关或CSS');
   }
   if(tag==='OperationIssueNotice')report(node,'业务页壳层排查入口已撤销');
   if((obsolete.has(tag)&&tag!=='JsonDetails')||oldAliases.has(tag))report(node,'普通业务技术控件仍存在：'+tag);
   const literal=name=>{const value=propValue(props,name);return value&&ts.isStringLiteral(value)?value.text:null;};
   if(['OperationIssueEntry','CreationRecoveryFeedback'].includes(tag)){for(let parent=node.parent;parent;parent=parent.parent)if(ts.isCallExpression(parent)&&ts.isPropertyAccessExpression(parent.expression)&&['map','flatMap'].includes(parent.expression.name.text))report(node,'条件入口在重复列表中，必须展开真实位置，不能按共享组件计数');}
   if(tag==='OperationIssueEntry'){
    recoveryMounts.push(relative);
    if(relative!=='src/react-app/shared/DiagnosticsWorkspace.jsx')report(node,'全局排查入口只允许挂载在诊断与任务');
   }
   if(literal('data-technical-entry')==='global-workspace')report(node,'业务页壳层排查入口已撤销');
   if(literal('href')==='#/diag/recovery'&&relative!=='src/react-app/shared/OperationIssueEntry.tsx')report(node,'全局排查链接请使用诊断工作区的唯一入口');
   if(tag==='CreationRecoveryFeedback')mounts.push({id:'local-creation-rescue',file:relative,component:tag});
   if(literal('data-technical-entry'))entryAttributes.push({id:literal('data-technical-entry'),file:relative});
  }
  if(ts.isImportDeclaration(node)&&!allowedReaders.has(relative)&&/JsonDetails$/.test(node.moduleSpecifier.text)&&node.importClause?.name)report(node,'业务区仍引用原件组件');
  ts.forEachChild(node,visit);
 }
 visit(sf);
}
for(const relative of ['src/react-app/pages/AvatarPage.tsx','src/react-app/pages/CharacterToolsPage.tsx','src/v3-domain/workflow.js'])if(fs.existsSync(path.join(web,relative)))failures.push(relative+' 未引用旧技术页面尚未删除');
if(!legacyOnly){
 for(const expected of taskViewConsumers)if(taskConsumers.filter(row=>row.component===expected.component&&row.file===expected.file).length!==1)failures.push('任务视图消费者数量变化：'+expected.file+' '+expected.component);
 const key=item=>JSON.stringify([item.id,item.file,item.component]);
 if(businessTechnicalEntries.length>15)failures.push('业务条件入口超过15处');
 for(const item of businessTechnicalEntries){if(!item.trigger||!item.data||!item.returnTo)failures.push('清单缺少触发/数据/返回约束：'+item.file);if(mounts.filter(m=>key(m)===key(item)).length!==1)failures.push('清单与实际挂载不符：'+key(item));}
 for(const mount of mounts)if(!businessTechnicalEntries.some(item=>key(item)===key(mount)))failures.push('未登记的实际挂载：'+key(mount));
 if(recoveryMounts.length!==1)failures.push('诊断与任务必须有且仅有一个全局排查入口');
 if(entryAttributes.length!==2||!entryAttributes.some(e=>e.id==='local-creation-rescue'&&e.file==='src/react-app/shared/CreationRecoveryFeedback.jsx')||!entryAttributes.some(e=>e.id==='diagnostics-recovery'&&e.file==='src/react-app/shared/OperationIssueEntry.tsx'))failures.push('本地救援出口新增或移位，需展开实际消费者');
 if(mounts.length!==businessTechnicalEntries.length)failures.push('实际业务入口数与清单不符');

}
if(failures.length){console.error(failures.join('\n'));process.exitCode=1;}
else console.log('技术入口策略通过：旧技术实现和调用为0'+(legacyOnly?'。':'，必要业务入口实际挂载 '+businessTechnicalEntries.length+' 处（上限15）。'));
