const modes=new Set(['all','unread','pending']);

/** Only explicit URL fields override the Owner's optional display preferences.
 * @returns {{mode?: string, fid?: string}}
 */
export function inboxViewFromHash(hash){
 const [path,search='']=String(hash||'').replace(/^#/,'').split('?');
 if(!['/inbox','/diag/pending'].includes(path))return {};
 const query=new URLSearchParams(search),mode=path==='/diag/pending'?'pending':query.get('mode'),view={};
 if(modes.has(mode))view.mode=mode;
 if(path==='/diag/pending'||mode==='pending'||query.has('charId'))view.fid=query.get('charId')||'';
 return view;
}

export function inboxViewPath({mode='all',fid=''}={},original=new URLSearchParams()){
 const query=new URLSearchParams();
 if(mode==='unread'||mode==='pending')query.set('mode',mode);
 // An explicit empty role range prevents an old saved filter narrowing a
 // bookmark for all pending sources.
 if(fid||mode==='pending')query.set('charId',fid||'');
 for(const [key,value] of new URLSearchParams(original))if(!['mode','charId'].includes(key))query.append(key,value);
 return '/inbox'+(query.size?'?'+query.toString():'');
}

export function pendingInboxPath(fid=''){return inboxViewPath({mode:'pending',fid});}

/** Local source navigation only; query values survive and returnTo is unique. */
export function inboxSourcePath(href,returnTo='#/inbox'){
 if(typeof href!=='string')return '';
 const value=href.trim(),local=value.startsWith('#/')?value.slice(1):value.startsWith('/')&&!value.startsWith('//')?value:'';
 if(!local||local.startsWith('//'))return '';
 const [path,search='']=local.split('?'),query=new URLSearchParams(search);
 query.set('returnTo',typeof returnTo==='string'&&returnTo.startsWith('#/')?returnTo:'#/inbox');
 return path+'?'+query.toString();
}
