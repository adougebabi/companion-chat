import fs from 'node:fs';
import path from 'node:path';
import ts from 'typescript';
import {fileURLToPath} from 'node:url';

const web=fileURLToPath(new URL('../',import.meta.url)),src=path.join(web,'src');
const obsolete=new Set(['JsonDetails','RawRecordDownload','RecordDetails','RequestDecisionSource','WorldItemDownload','readableRecord','mgmt','renderRealTask','renderRealDiagnosticRecord','renderRealWorkflow']);
const failures=[],files=[];
const {businessTechnicalEntries,diagnosticReaderFiles}=await import('../src/approved-ui/technical-entry-policy.mjs');
const allowedReaders=new Set(diagnosticReaderFiles),mounts=[],entryAttributes=[];
const oldAliases=new Set(['GoalRecordDownload','RecordDownload','ProfileDiagnostic','SourceDownload','WardrobeRecordDownload','NowStateDownload','ErrorRecordDownload']);
function walk(dir){for(const entry of fs.readdirSync(dir,{withFileTypes:true})){const file=path.join(dir,entry.name);if(entry.isDirectory())walk(file);else if(/\.(?:m?js|jsx|tsx?)$/.test(file))files.push(file);}}
walk(src);
for(const file of files){
 const relative=path.relative(web,file),source=fs.readFileSync(file,'utf8'),sf=ts.createSourceFile(file,source,ts.ScriptTarget.Latest,true);
 const legacy=relative.startsWith('src/v3/')||relative.startsWith('src/v3-domain/');
 const entryBindings=new Map();
 for(const node of sf.statements)if(ts.isImportDeclaration(node)&&node.importClause?.name){for(const name of ['OperationIssueEntry','CreationRecoveryFeedback'])if(new RegExp('/'+name+'(?:\\.[jt]sx?)?$').test(node.moduleSpecifier.text))entryBindings.set(node.importClause.name.text,name);}
 const report=(node,reason)=>failures.push(relative+':'+(sf.getLineAndCharacterOfPosition(node.getStart(sf)).line+1)+' '+reason);
 function visit(node){
  if(legacy&&ts.isFunctionDeclaration(node)&&node.name&&obsolete.has(node.name.text))report(node,'旧技术实现仍存在：'+node.name.text);
  if(legacy&&ts.isVariableDeclaration(node)&&ts.isIdentifier(node.name)&&node.name.text==='mgmt')report(node,'旧管理信息折叠实现仍存在');
  if(ts.isCallExpression(node)&&ts.isIdentifier(node.expression)&&obsolete.has(node.expression.text))report(node,'旧技术调用仍存在：'+node.expression.text);
  if(legacy&&(ts.isStringLiteral(node)||ts.isNoSubstitutionTemplateLiteral(node)||ts.isTemplateHead(node)||ts.isTemplateMiddle(node)||ts.isTemplateTail(node))&&/(?:profile-technical|<summary>人格定义与工作人格原始快照|data-compare-detail="full")/.test(node.text))report(node,'旧技术折叠仍存在');
  if(!process.argv.includes('--legacy-only')){
   if((ts.isFunctionDeclaration(node)||ts.isVariableDeclaration(node))&&node.name&&oldAliases.has(node.name.getText(sf)))report(node,'非必要技术封装仍存在：'+node.name.getText(sf));
   const opening=ts.isJsxElement(node)?node.openingElement:ts.isJsxSelfClosingElement(node)?node:null;
   if(opening){
    const tag=entryBindings.get(opening.tagName.getText(sf))||opening.tagName.getText(sf),props=opening.attributes.properties;
    if(tag==='OperationIssueNotice'&&relative!=='src/react-app/shared/OperationIssueEntry.tsx')report(node,'条件入口展示被新增到业务位置，须使用已登记壳层位置');
    if((tag==='JsonDetails'&&!allowedReaders.has(relative))||oldAliases.has(tag))report(node,'普通业务技术控件仍存在：'+tag);
    const literal=name=>{const attr=props.find(p=>ts.isJsxAttribute(p)&&p.name.text===name);return attr&&ts.isStringLiteral(attr.initializer)?attr.initializer.text:null;};
    if(['OperationIssueEntry','CreationRecoveryFeedback'].includes(tag)){for(let parent=node.parent;parent;parent=parent.parent)if(ts.isCallExpression(parent)&&ts.isPropertyAccessExpression(parent.expression)&&['map','flatMap'].includes(parent.expression.name.text))report(node,'条件入口在重复列表中，必须展开真实位置，不能按共享组件计数');}
    if(tag==='OperationIssueEntry')mounts.push({id:'global-workspace',file:relative,component:tag});
    if(tag==='CreationRecoveryFeedback')mounts.push({id:'local-creation-rescue',file:relative,component:tag});
    if(literal('data-technical-entry'))entryAttributes.push({id:literal('data-technical-entry'),file:relative});
   }
   if(ts.isImportDeclaration(node)&&!allowedReaders.has(relative)&&/JsonDetails$/.test(node.moduleSpecifier.text)&&node.importClause?.name)report(node,'业务区仍引用原件组件');
  }
  ts.forEachChild(node,visit);
 }
 visit(sf);
}
for(const relative of ['src/react-app/pages/AvatarPage.tsx','src/react-app/pages/CharacterToolsPage.tsx','src/v3-domain/workflow.js'])if(fs.existsSync(path.join(web,relative)))failures.push(relative+' 未引用旧技术页面尚未删除');
if(!process.argv.includes('--legacy-only')){
 const key=item=>JSON.stringify([item.id,item.file,item.component]);
 if(businessTechnicalEntries.length>15)failures.push('业务条件入口超过15处');
 for(const item of businessTechnicalEntries){if(!item.trigger||!item.data||!item.returnTo)failures.push('清单缺少触发/数据/返回约束：'+item.file);if(mounts.filter(m=>key(m)===key(item)).length!==1)failures.push('清单与实际挂载不符：'+key(item));}
 for(const mount of mounts)if(!businessTechnicalEntries.some(item=>key(item)===key(mount)))failures.push('未登记的实际挂载：'+key(mount));
 if(entryAttributes.length!==2||!entryAttributes.some(e=>e.id==='local-creation-rescue'&&e.file==='src/react-app/shared/CreationRecoveryFeedback.jsx')||!entryAttributes.some(e=>e.id==='global-workspace'&&e.file==='src/react-app/shared/OperationIssueEntry.tsx'))failures.push('本地救援出口新增或移位，需展开实际消费者');
 if(mounts.length!==businessTechnicalEntries.length)failures.push('实际业务入口数与清单不符');

}
if(failures.length){console.error(failures.join('\n'));process.exitCode=1;}
else console.log('技术入口策略通过：旧技术实现和调用为0'+(process.argv.includes('--legacy-only')?'。':'，必要业务入口实际挂载 '+businessTechnicalEntries.length+' 处（上限15）。'));
