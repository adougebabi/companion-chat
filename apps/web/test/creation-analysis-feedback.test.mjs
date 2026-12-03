import test from 'node:test';
import assert from 'node:assert/strict';
import {creationFeedback, creationDiagnostic} from '../src/v3/creation-feedback.mjs';
import {createCreationController} from '../src/state/creation-controller.mjs';
import {creationFixture, validAnalysis} from './support/creation-fixture.mjs';

const invalidRelationship = () => Object.assign(new Error('初始化分析尚需补充'), {
  status: 422,
  code: 'initialization_persona_invalid',
  details: {
    correlation_id: 'initialization-analysis:04667e330d87576820a04f4b53909155',
    retryable: false,
    validation_error: {path: 'core_persona.life_profile.relationship_seeds[0]', type: 'type_invalid'},
  },
});

test('the reported relationship error explains its location without requiring technical details', () => {
  const feedback = creationFeedback(invalidRelationship(), {mode: 'description'});
  assert.match(feedback.message, /人物关系.*第 1 条/);
  assert.match(feedback.message, /模型/);
  assert.doesNotMatch(feedback.message, /core_persona|relationship_seeds|type_invalid|字段校验/);
  assert.equal(feedback.retryable, false);
  assert.equal(feedback.path, 'core_persona.life_profile.relationship_seeds[0]');
});

test('a strict JSON validation error is described as imported data rather than a model failure', () => {
  const feedback = creationFeedback(invalidRelationship(), {mode: 'json'});
  assert.match(feedback.message, /导入/);
  assert.match(feedback.message, /人物关系.*第 1 条/);
  assert.doesNotMatch(feedback.message, /模型/);
});

test('a failed fresh analysis keeps the last reviewed draft and unapplied JSON', async () => {
  let calls = 0;
  const {c, saved} = creationFixture(async () => {
    if (++calls > 1) throw invalidRelationship();
    const result = validAnalysis();
    result.core_persona.identity.nickname = '原昵称';
    return result;
  });
  c.draft.bio = '完整原描述';
  c.draft.name = '初次相识';
  await c.analyze();
  c.previewFields.value.find(field => field.path.join('.') === 'identity.nickname').value = '审阅后的昵称';
  c.persistPreview();
  c.draft.previewJsonText = '{"未应用的修改":';
  c.draft.previewJsonBase = JSON.stringify(c.previewDefinition());
  c.step.value = 'person';
  c.persist();
  const previous = JSON.parse(saved.getItem('fluctlight-creation:owner:draft'));
  await c.analyze();
  const retained = JSON.parse(saved.getItem('fluctlight-creation:owner:draft'));
  assert.deepEqual(retained.analysis, previous.analysis);
  assert.deepEqual(retained.previewDraft, previous.previewDraft);
  assert.equal(retained.previewJsonText, previous.previewJsonText);
  assert.equal(retained.previewJsonBase, previous.previewJsonBase);
  assert.equal(c.draft.bio, '完整原描述');
  assert.equal(c.busy.value, false);
  assert.equal(c.step.value, 'person');
  assert.equal(calls, 2);
  assert.equal(c.reviewAnalysis(), true);
  assert.equal(c.step.value, 'preview');
  assert.equal(c.previewFields.value.find(field => field.path.join('.') === 'identity.nickname').value, '审阅后的昵称');
  assert.equal(c.draft.previewJsonText, previous.previewJsonText);
});

test('unknown fields and malformed diagnostics fall back without exposing provider content', () => {
  const error = invalidRelationship();
  error.message = 'PRIVATE_PROVIDER_CONTENT';
  error.details.provider_body = 'PRIVATE_PROVIDER_CONTENT';
  error.details.validation_error.path = 'core_persona.private_extension';
  error.details.validation_error.type = 'unknown_type';
  const feedback = creationFeedback(error, {mode:'description'});
  assert.doesNotMatch(feedback.message, /private_extension|PRIVATE_PROVIDER_CONTENT|unknown_type/);
  assert.match(feedback.message, /还无法用于创建/);
  assert.doesNotMatch(JSON.stringify(creationDiagnostic(feedback)), /PRIVATE_PROVIDER_CONTENT|provider_body/);
  error.details.validation_error = {path:{private:'value'},type:['type_invalid']};
  error.details.correlation_id = {private:'value'};
  error.details.retryable = 'false';
  const malformed = creationFeedback(error);
  assert.equal(malformed.path, null);
  assert.equal(malformed.type, null);
  assert.equal(malformed.correlationId, null);
  assert.equal(malformed.retryable, null);
  const unknown=creationFeedback({code:'unknown_provider_failure',message:'PRIVATE_PROVIDER_CONTENT'});
  assert.doesNotMatch(unknown.message,/PRIVATE_PROVIDER_CONTENT/);
  const configuration=creationFeedback({code:'initialization_role_unconfigured',details:{validation_error:{type:'provider',path:'provider_response'}}});
  assert.equal(configuration.type,'configuration');
  assert.equal(creationDiagnostic(configuration).validation_error.type,'provider');
});

test('known missing values, references and timezones have readable locations and causes', () => {
  for (const [path,type,location,reason] of [
    ['initial_intentions[2].goal_index','reference_invalid',/初始行动的第 3 条.*关联目标/,/关联不一致/],
    ['core_persona.identity.timezone','value_invalid',/生活时区/,/不是有效/],
    ['core_persona.personality_system.profiles[1].id','required_value_missing',/人格档案的第 2 条.*标识/,/缺少必要信息/],
  ]) {
    const error=invalidRelationship();error.details.validation_error={path,type};
    const feedback=creationFeedback(error,{mode:'description'});
    assert.match(feedback.message,location);assert.match(feedback.message,reason);
  }
});

test('manual analysis retry is allowed after retryable false and double clicks make one fresh request', async () => {
  let calls=0,release;
  const {c}=creationFixture(async()=>{
    if(++calls===1)throw invalidRelationship();
    return new Promise(resolve=>release=resolve);
  });
  c.draft.bio='保留原描述';
  await c.analyze();
  assert.equal(calls,1);assert.equal(c.feedback.value.retryable,false);
  const retry=c.analyze();
  await c.analyze();
  assert.equal(calls,2);assert.equal(c.busy.value,true);
  release(validAnalysis());await retry;
  assert.equal(c.step.value,'preview');assert.equal(c.busy.value,false);
});

test('only a successful fresh response replaces preview edits and keeps their untrusted copy', async () => {
  let calls=0;
  const {c}=creationFixture(async()=>{
    const result=validAnalysis();result.analysis_id='initialization_source_'+(++calls===1?'a':'b').repeat(32);
    result.core_persona.identity.nickname=calls===1?'原昵称':'新的模型结果';
    return result;
  });
  c.draft.bio='原描述';await c.analyze();
  c.previewFields.value.find(field=>field.path.join('.')==='identity.nickname').value='已审阅的修改';c.persistPreview();
  c.draft.previewJsonText='{"未应用的修改":';c.draft.previewJsonBase=JSON.stringify(c.previewDefinition());
  c.step.value='person';c.persist();await c.analyze();
  assert.equal(c.draft.analysis.analysis_id,'initialization_source_'+'b'.repeat(32));
  assert.equal(c.previewFields.value.find(field=>field.path.join('.')==='identity.nickname').value,'新的模型结果');
  assert.equal(c.draft.previewJsonText,undefined);assert.equal(c.draft.previewJsonBase,undefined);
  assert.equal(c.draft.rejectedPreviewText,'{"未应用的修改":');
});

test('cancelling a fresh analysis retains the last usable preview and fences its late response', async () => {
  let calls=0,release;
  const {c}=creationFixture(async()=>++calls===1?validAnalysis():new Promise(resolve=>release=resolve));
  c.draft.bio='原描述';await c.analyze();const previous=JSON.parse(JSON.stringify(c.draft.analysis));
  c.step.value='person';c.persist();const pending=c.analyze();
  c.cancelAnalysis();assert.deepEqual(c.draft.analysis,previous);
  assert.equal(c.reviewAnalysis(),true);assert.equal(c.step.value,'preview');
  const late=validAnalysis();late.core_persona.identity.name='过期结果';release(late);await pending;
  assert.deepEqual(c.draft.analysis,previous);assert.equal(c.step.value,'preview');
});

test('reopening an interrupted fresh analysis preserves the prior review and fences the old observer', async () => {
  let calls=0,release;
  const f=creationFixture(async()=>++calls===1?validAnalysis():new Promise(resolve=>release=resolve));
  f.c.draft.bio='原描述';await f.c.analyze();f.c.step.value='person';f.c.persist();
  const pending=f.c.analyze(),oldRequest=f.c.draft.requestId;
  const reopened=createCreationController({owner:'owner',storage:f.saved,client:f.client,directory:f.directory,ownerCurrent:()=>true,label:key=>key});
  assert.notEqual(reopened.draft.requestId,oldRequest);assert.ok(reopened.draft.analysis);
  assert.equal(reopened.step.value,'person');assert.equal(reopened.reviewAnalysis(),true);
  reopened.draft.bio='新的描述';reopened.invalidate();
  release(validAnalysis());await pending;
  const saved=JSON.parse(f.saved.getItem('fluctlight-creation:owner:draft'));
  assert.equal(saved.bio,'新的描述');assert.equal(saved.analysis,null);
  assert.equal(typeof saved.rejectedPreviewText,'string');
});

test('an unwritable draft prevents a model request and does not claim that changes were saved', async () => {
  let calls=0;
  const {c,saved}=creationFixture(async()=>{calls++;return validAnalysis();});
  const write=saved.setItem;
  c.draft.bio='仍在页面中的新描述';saved.setItem=()=>{throw Error('storage quota');};
  await c.analyze();
  assert.equal(calls,0);assert.equal(c.busy.value,false);assert.equal(c.draftSaveError.value,true);
  assert.equal(c.draft.bio,'仍在页面中的新描述');assert.doesNotMatch(c.error.value,/已保存|已保留/);
  await c.activate();assert.equal(c.draft.activatedId,null);
  saved.setItem=write;c.persist();assert.equal(c.draftSaveError.value,false);
  await c.analyze();assert.equal(calls,1);assert.equal(c.step.value,'preview');
});

test('storage access lost during analysis leaves its old preview and a usable save recovery', async () => {
  let calls=0,release;
  const {c,saved}=creationFixture(async()=>++calls===1?validAnalysis():new Promise(resolve=>release=resolve));
  c.draft.bio='原描述';await c.analyze();const original=JSON.parse(JSON.stringify(c.draft.analysis));
  c.step.value='person';c.persist();const running=c.analyze(),read=saved.getItem;
  saved.getItem=()=>{throw Error('storage access denied');};
  release(validAnalysis());await running;
  assert.equal(c.busy.value,false);assert.equal(c.draftSaveError.value,true);
  assert.deepEqual(c.draft.analysis,original);assert.match(c.error.value,/保存状态无法确认/);
  saved.getItem=read;c.persist();assert.equal(c.draftSaveError.value,false);assert.equal(c.reviewAnalysis(),true);
});

// Codes the Core analysis/activation routes emit (core/app.go, httpapi/server.go,
// httpapi/browser/routes.go). initialization_input_invalid is never emitted.
const emittedCodes=['initialization_response_truncated','initialization_response_invalid_json','initialization_response_semantic_empty',
  'initialization_provider_timeout','initialization_provider_cancelled','initialization_provider_unavailable','initialization_role_unconfigured',
  'initialization_input_budget_exceeded','initialization_prompt_budget_invalid','initialization_source_persistence_failed',
  'initialization_description_too_large','description_invalid','initialization_template_analysis_failed','initialization_mode_invalid',
  'activation_request_id_required','activation_request_conflict','activation_analysis_stale','activation_analysis_required',
  'activation_analysis_invalid','activation_analysis_conflict','activation_persistence_failed','browser_request_timeout'];

test('every initialization and activation code Core emits has its own copy without false restore promises', () => {
  const unknown = creationFeedback({code:'unknown_provider_failure'}).message;
  for (const code of emittedCodes) for (const mode of ['description','json']) {
    const feedback = creationFeedback({code}, {mode});
    assert.notEqual(feedback.message, unknown, code);
    assert.doesNotMatch(feedback.message, /已保留|已保存的分析|可恢复使用|[a-z]_[a-z]/, code);
    assert.notEqual(feedback.title, feedback.message, code);
  }
  assert.doesNotMatch(creationFeedback({code:'browser_request_timeout'}).message, /可恢复|已保存/);
  assert.match(creationFeedback({code:'description_invalid'}, {mode:'json'}).message, /导入的 JSON/);
  assert.match(creationFeedback({code:'initialization_description_too_large'}, {mode:'description'}).title, /描述/);
  // A code the backend never produces gets no special field-blaming branch.
  const legacy = creationFeedback({code:'initialization_input_invalid', details:{validation_error:{type:'input', path:'core_persona.identity.name'}}});
  assert.equal(legacy.message, unknown);
});

test('recovery follows retryable semantics instead of always offering a futile re-run', () => {
  for (const code of ['initialization_input_budget_exceeded','initialization_prompt_budget_invalid','initialization_role_unconfigured']) {
    const feedback = creationFeedback({code, details:{retryable:code!=='initialization_role_unconfigured'?false:true, validation_error:{type:'configuration', path:'provider_prompt_budget'}}}, {mode:'description'});
    assert.equal(feedback.recovery, 'configure', code);assert.equal(feedback.settings, true, code);
  }
  for (const code of ['initialization_description_too_large','description_invalid'])
    for (const mode of ['description','json']) assert.equal(creationFeedback({code}, {mode}).recovery, 'edit', code+mode);
  assert.equal(creationFeedback({code:'initialization_provider_timeout', details:{retryable:true}}, {mode:'description'}).recovery, 'retry');
  assert.equal(creationFeedback({code:'initialization_provider_unavailable', details:{retryable:true}}, {mode:'description'}).settings, true);
  assert.equal(creationFeedback({code:'some_future_code', details:{retryable:false}}, {mode:'description'}).recovery, 'edit');
  // A fresh model run can fix model-produced data; re-checking identical imported JSON cannot.
  assert.equal(creationFeedback(invalidRelationship(), {mode:'description'}).recovery, 'retry');
  assert.equal(creationFeedback(invalidRelationship(), {mode:'json'}).recovery, 'edit');
  assert.equal(creationFeedback({code:'initialization_response_invalid_json'}, {mode:'json'}).recovery, 'edit');
});

test('an unknown code has a title and body that do not repeat each other', () => {
  const feedback = creationFeedback({code:'unknown_provider_failure', message:'PRIVATE'});
  assert.doesNotMatch(feedback.message, new RegExp(feedback.title));
  assert.doesNotMatch(feedback.message, /PRIVATE|暂未整理完成/);
  assert.equal(feedback.recovery, 'retry');
});

test('local input problems point to their field and never become a model failure', async () => {
  let calls = 0;
  const {c} = creationFixture(async () => { calls++; return validAnalysis(); });
  c.draft.useDefaultWorld = false;c.draft.worldResourceId = '';c.draft.bio = '有描述';c.step.value = 'person';
  await c.analyze();
  assert.equal(calls, 0);assert.equal(c.feedback.value, null);
  assert.match(c.fieldErrors.value.world, /生活世界/);assert.equal(c.error.value, c.fieldErrors.value.world);
  c.selectWorld(null);assert.deepEqual(c.fieldErrors.value, {});assert.equal(c.error.value, '');
  c.changeMode('json');c.draft.json = '{broken';
  await c.analyze();
  assert.equal(calls, 0);assert.equal(c.feedback.value, null);assert.match(c.fieldErrors.value.json, /JSON 格式不正确/);
  assert.equal(c.step.value, 'person');assert.equal(c.busy.value, false);
  c.changeMode('description');c.draft.bio = '长'.repeat(20001);
  await c.analyze();
  assert.equal(calls, 0);assert.equal(c.feedback.value, null);assert.match(c.fieldErrors.value.bio, /60000/);
  c.draft.bio = '';await c.analyze();
  assert.equal(calls, 0);assert.equal(c.feedback.value, null);assert.ok(c.fieldErrors.value.bio);
});

test('an unreadable imported JSON file is a field error, not a model failure', async () => {
  let calls = 0;
  const {c} = creationFixture(async () => { calls++; return validAnalysis(); });
  c.changeMode('json');c.step.value = 'person';
  await c.importFile({name:'broken.json', size:8, text:async () => '{broken'});
  assert.equal(calls, 0);assert.equal(c.feedback.value, null);
  assert.match(c.fieldErrors.value.json, /JSON 格式不正确/);assert.equal(c.error.value, c.fieldErrors.value.json);
  assert.equal(c.draft.json, '{broken');
});

test('using the kept preview copy as JSON keeps the Owner edits to that copy', async () => {
  const {c} = creationFixture();
  c.draft.bio = '原描述';await c.analyze();
  c.step.value = 'person';c.draft.rejectedPreviewText = '{"core_persona":{"identity":{"name":"副本中改过的名字"}}}';c.persist();
  assert.ok(c.draft.analysis);
  assert.equal(c.useRejectedPreview(), true);
  assert.equal(c.draft.mode, 'json');assert.equal(c.draft.analysis, null);
  assert.equal(c.draft.json, '{"core_persona":{"identity":{"name":"副本中改过的名字"}}}');
  assert.equal(c.draft.rejectedPreviewText, c.draft.json);
});
