import {isInternalId} from '../v3/internal-id.mjs';
export const readablePlaceText=value=>isInternalId(value)?'':typeof value==='string'?value.trim():value;
function placeCollectionText(value){
 if(typeof value!=='string')return '';
 const text=readablePlaceText(value);
 if(/^[\[{]/.test(text)){
  try{const parsed=JSON.parse(text);if(parsed&&typeof parsed==='object')return '';}catch{/* Ordinary prose can contain brackets. */}
 }
 return text;
}
export function readablePlaceCollection(value){
 // These DTO fields permit arbitrary collection entries. Only established
 // reading fields have narrative meaning; unknown extensions stay in the
 // original download and must never be recursively promoted into prose.
 if(typeof value==='string'){
  const text=readablePlaceText(value);
  if(!/^[\[{]/.test(text))return text;
  try{value=JSON.parse(text);}catch{return text;}
 }
 if(!Array.isArray(value))return '';
 return value.map(item=>{
  if(typeof item==='string')return placeCollectionText(item);
  if(!item||typeof item!=='object'||Array.isArray(item))return '';
  const name=placeCollectionText(item.name)||placeCollectionText(item.label),description=placeCollectionText(item.description);
  return name&&description&&name!==description?`${name}（${description}）`:name||description;
 }).filter(Boolean).join('、');
}
