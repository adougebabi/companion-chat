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
