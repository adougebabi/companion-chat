// UI drafts are private to one Owner/character in this browser session. They
// never replace a saved profile or release a submitted command.
const plain=value=>!!value&&typeof value==='object'&&!Array.isArray(value);
const safePath=path=>Array.isArray(path)&&['identity','behavioral_policy','life_profile'].includes(path[0])&&path.every(part=>(typeof part==='string'&&!['__proto__','prototype','constructor'].includes(part))||(Number.isSafeInteger(part)&&part>=0));
const scalar=value=>value===null||['string','boolean'].includes(typeof value)||typeof value==='number'&&Number.isFinite(value);
const validValues=values=>Array.isArray(values)&&values.every(row=>plain(row)&&safePath(row.path)&&Object.hasOwn(row,'value')&&scalar(row.value))&&new Set(values.map(row=>JSON.stringify(row.path))).size===values.length;
function valid(draft,owner,fid){
 return plain(draft)&&draft.version===1&&draft.owner===owner&&draft.fid===fid&&plain(draft.base)&&['identity','behavioral_policy','life_profile'].every(key=>plain(draft.base[key]))&&Number.isSafeInteger(draft.baseline)&&draft.baseline>=0&&validValues(draft.values)&&typeof draft.conflict==='boolean'&&typeof draft.readbackPending==='boolean'&&(draft.acceptedRevision===null||(Number.isSafeInteger(draft.acceptedRevision)&&draft.acceptedRevision>=0))&&(draft.submitted===null||validValues(draft.submitted));
}
export function createProfileEditDraft({owner,fid,storage}){
 const key=`fluctlight-profile:${owner}:${fid}:edit-draft`;
 const decode=raw=>{const value=JSON.parse(raw);if(!valid(value,owner,fid))throw Error('档案草稿范围或格式不匹配');return value;};
 return {
  key,
  read(){const raw=storage().getItem(key);return raw==null?null:decode(raw);},
  save(value){const encoded=JSON.stringify({...value,version:1,owner,fid});decode(encoded);const target=storage();target.setItem(key,encoded);if(target.getItem(key)!==encoded)throw Error('档案草稿尚未完整读回');},
  clear(){const target=storage();target.removeItem(key);if(target.getItem(key)!=null)throw Error('档案草稿尚未清除');},
 };
}
