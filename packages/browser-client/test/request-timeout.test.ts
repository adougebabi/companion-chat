import test from 'node:test';
import assert from 'node:assert/strict';
import {BrowserClient,BrowserApiError} from '../src/index.ts';
test('initialization analysis forwards explicit cancellation without serializing its signal',async()=>{
 const controller=new AbortController();let signal:AbortSignal|undefined,body='';
 const client=new BrowserClient('http://example.test',((_url,init)=>{
  signal=init?.signal??undefined;body=String(init?.body);
  return new Promise<Response>((_resolve,reject)=>{
   signal?.addEventListener('abort',()=>reject(new DOMException('aborted','AbortError')),{once:true});
  });
 }) as typeof fetch);
 const result=client.analyzeFluctlightCreation({description:'保留的原描述'},{signal:controller.signal});
 controller.abort();
 await assert.rejects(result,(error:unknown)=>error instanceof DOMException&&error.name==='AbortError');
 assert.equal(signal?.aborted,true);assert.deepEqual(JSON.parse(body),{description:'保留的原描述'});
});

test('session timeout aborts an unresponsive read and never becomes a logged-out result',async()=>{
 let aborted=false;
 const client=new BrowserClient('http://example.test',((_url,init)=>new Promise<Response>(()=>{init?.signal?.addEventListener('abort',()=>{aborted=true;});})) as typeof fetch,5);
 await assert.rejects(client.session(),(error:unknown)=>error instanceof BrowserApiError&&error.code==='browser_request_timeout'&&error.status===0);
 assert.equal(aborted,true);
});
test('JSON deadline includes a body that stalls after successful headers',async()=>{
 const response=Response.json({});response.json=()=>new Promise(()=>{});
 const client=new BrowserClient('http://example.test',(async()=>response) as typeof fetch,5);
 await assert.rejects(client.health('/health/ready'),(error:unknown)=>error instanceof BrowserApiError&&error.code==='browser_request_timeout');
});

for (const stage of ['proposal', 'acceptance'] as const) for (const stalled of ['headers', 'body'] as const) {
 test('manual profile '+stage+' deadline includes stalled '+stalled+' and aborts the transport', async () => {
  let aborted = false;
  const fetcher = ((_url, init) => {
   init?.signal?.addEventListener('abort', () => { aborted = true; });
   if (stalled === 'headers') return new Promise<Response>(() => {});
   const response = Response.json({});
   response.json = () => new Promise(() => {});
   return Promise.resolve(response);
  }) as typeof fetch;
  const client = new BrowserClient('http://example.test', fetcher, 5);
  const command = stage === 'proposal'
   ? client.submitFoundationRevision('A', {changes: {identity: {name: '原提交'}}, expectedRevision: 4, reason: '修改资料', idempotencyKey: 'original-key'})
   : client.acceptFoundationRevision('A', 'proposal-original', {expectedRevision: 4, reason: '修改资料'});
  await assert.rejects(command, (error: unknown) => error instanceof BrowserApiError
   && error.code === 'browser_request_timeout' && error.status === 0
   && error.details.method === 'POST' && error.details.path === '/api/fluctlights/A/foundation-revisions'+(stage === 'proposal' ? '' : '/proposal-original/accept')
   && error.message.includes('结果尚未确认'));
  assert.equal(aborted, true, 'fetch 不响应 abort 时仍按客户端期限退出');
 });
}

test('profile deadline does not add a client timeout to model-triggering writes', async () => {
 let aborted = false;
 const client = new BrowserClient('http://example.test', (async (_url, init) => {
  init?.signal?.addEventListener('abort', () => { aborted = true; });
  await new Promise(resolve => setTimeout(resolve, 15));
  return Response.json({request: {id: 'model-owned-request'}});
 }) as typeof fetch, 5);
 assert.deepEqual(await client.triggerWakeUp('A'), {request: {id: 'model-owned-request'}});
 assert.equal(aborted, false);
});

test('settings form writes use a local receipt deadline without exposing their submitted values',async()=>{
 const common={idempotencyKey:'same-key',expectedVersions:{}};
 const client=new BrowserClient('http://example.test',()=>new Promise<Response>(()=>{}),5);
 const commands: [string,()=>Promise<unknown>][]=[
  ['/api/settings',()=>client.updateSettings({...common,secrets:{example:'private-setting'}})],
  ['/api/providers/endpoints',()=>client.configureProviderEndpoint({...common,endpointId:'test',kind:'model',baseUrl:'https://example.test',secretPurpose:'model'})],
  ['/api/providers/roles',()=>client.configureModelRole({...common,role:'test',clearOverride:true})],
  ['/api/fluctlights/A/autonomy-policy',()=>client.saveAutonomyPolicy('A',{policySource:'inherit',expectedRevision:1,reason:'test',idempotencyKey:'same-key'})],
 ];
 for(const [path,send] of commands){
  await assert.rejects(send(),error=>{
   assert.ok(error instanceof BrowserApiError);
   assert.equal(error.code,'browser_request_timeout');
   assert.equal(error.codeSource,'browser');
   assert.equal(error.status,0);
   assert.deepEqual(error.details,{method:'PUT',path,retryable:true});
   return true;
  });
 }
});

test('a stalled settings response body preserves the observed HTTP status separately from the unknown write outcome',async()=>{
 const response=Response.json({});
 response.json=()=>new Promise(()=>{});
 const client=new BrowserClient('http://example.test',async()=>response,5);
 await assert.rejects(client.updateSettings({values:{},expectedVersions:{},idempotencyKey:'key'}),error=>
  error instanceof BrowserApiError&&error.code==='browser_request_timeout'&&error.status===0&&error.details.responseStatus===200);
});

test('task read identifies a browser network failure without inventing an HTTP response',async()=>{
 const cause=new TypeError('Failed to fetch');
 const client=new BrowserClient('http://example.test',async()=>{throw cause;});
 await assert.rejects(client.diagnosticTask('task/one'),error=>{
  assert.ok(error instanceof BrowserApiError);
  assert.equal(error.code,'browser_network_error');
  assert.equal(error.codeSource,'browser');
  assert.equal(error.status,0);
  assert.equal(error.cause,cause);
  assert.deepEqual(error.transport,{method:'GET',path:'/api/diagnostics/tasks/task%2Fone',identifiers:{},headers:{}});
  return true;
 });
});

test('task read classifies neither cancellation nor a failed response body as no HTTP response',async()=>{
 const abort=new DOMException('Stopped','AbortError');
 await assert.rejects(new BrowserClient('http://example.test',async()=>{throw abort;}).diagnosticTask('A'),error=>error===abort);
 const afterHeaders=new TypeError('Body stream failed');
 const response=Response.json({});
 response.json=async()=>{throw afterHeaders;};
 await assert.rejects(new BrowserClient('http://example.test',async()=>response).diagnosticTask('A'),error=>error===afterHeaders);
});
