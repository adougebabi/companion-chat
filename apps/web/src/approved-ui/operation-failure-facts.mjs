// Reading projection only. The original failure (including every cause) stays
// in the selected record; HTTP tracking identifiers are not business request IDs.
const text=value=>typeof value==='string'&&value.trim()?value:'';
const valueAt=(sources,keys)=>{
 for(const source of sources)for(const key of keys){const value=text(source?.[key]);if(value)return value;}
 return '';
};
export function operationFailureFacts(failure){
 const seen=new Set(),chain=[];
 for(let current=failure;current&&typeof current==='object'&&!seen.has(current);current=current.cause){seen.add(current);chain.unshift(current);}
 const sources=chain.flatMap(error=>[error,error.details,error.transport?.identifiers]),headers=chain.map(error=>error.transport?.headers),transports=chain.map(error=>error.transport);
 const code=valueAt(chain,['code']);
 const timeout=code==='browser_request_timeout';
 const status=chain.find(error=>Number.isFinite(error.status)&&error.status>=100)?.status
  ?? (timeout?chain.find(error=>error.details?.responseStatus>=100)?.details.responseStatus:undefined);
 const request=valueAt(sources,['request_id','requestId']),headerRequest=valueAt(headers,['x-request-id']);
 const correlation=valueAt(sources,['correlation_id','correlationId'])||valueAt(headers,['x-correlation-id']);
 const trace=valueAt(sources,['trace_id','traceId'])||valueAt(headers,['x-trace-id','x-amzn-trace-id']);
 const traceparent=valueAt(headers,['traceparent']);
 const requestSources=timeout?[...transports,...chain.map(error=>error.details)]:transports;
 const codeSource=valueAt(chain,['codeSource']);
 const codeLabels={adk_run_failed:'执行未能完成',provider_request_failed:'模型服务暂时无法连接',provider_unavailable:'模型服务暂不可用',browser_request_timeout:'等待服务端完整响应超时',browser_network_error:'浏览器未收到网络连接响应',foundation_failed:'身份设定保存失败'};
 const codeText=Object.hasOwn(codeLabels,code)?codeLabels[code]:code;
 const visibleCorrelation=/^turn:/i.test(correlation)?'':correlation;
 const facts=[['失败原因',codeText],['错误来源',codeSource==='browser'?'浏览器生成':codeSource==='server'?'服务端响应':''],['HTTP 状态',status],['请求方法',valueAt(requestSources,['method'])],['请求路径',valueAt(requestSources,['path'])],['服务端请求号',request],['响应头请求号',headerRequest!==request?headerRequest:''],['服务端关联号',visibleCorrelation],['服务端追踪号',trace],['Traceparent',traceparent]].filter(([,value])=>value!==undefined&&value!=='').map(([label,value])=>({label,value:String(value)}));
 const networkFailure=code==='browser_network_error'&&codeSource==='browser'&&status===undefined;
 return {facts,timeout,networkFailure,hasServerResponse:status!==undefined,hasTracking:!!(request||headerRequest||correlation||trace||traceparent)};
}
