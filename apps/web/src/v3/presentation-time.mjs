import {resolveTimezone} from '../lib/fluctlight-display.ts';
import {formatBeijingInstant} from '../lib/instant.ts';

export function displayTimezone(...zones){
 const device=Intl.DateTimeFormat().resolvedOptions().timeZone;
 return resolveTimezone(...zones.filter(z=>typeof z==='string'&&z.trim()),device);
}
export function timezoneLabel(zone){
 if(typeof zone!=='string'||!zone.trim())return '时区未确认';
 if(zone==='Asia/Shanghai')return '北京时间';
 if(['UTC','Etc/UTC','GMT','Etc/GMT'].includes(zone))return '协调世界时';
 try{return new Intl.DateTimeFormat('zh-CN',{timeZone:zone,timeZoneName:'longGeneric'}).formatToParts(new Date()).find(part=>part.type==='timeZoneName')?.value||'时区未确认';}
 catch{return '时区未确认';}
}
let timezoneChoices;
export function timezoneOptions(current){
 if(!timezoneChoices){
  const zones=new Set(['Asia/Shanghai','Asia/Hong_Kong','Asia/Tokyo','Asia/Singapore','Europe/London','Europe/Paris','America/New_York','America/Los_Angeles','Australia/Sydney','UTC',...(Intl.supportedValuesOf?.('timeZone')||[])]);
  timezoneChoices=[...zones].map(value=>({value,label:timezoneLabel(value)}));
 }
 // Legal aliases may not be enumerated by Intl. Keep the exact current value
 // while supplying its reading label so Combobox does not fall back to an ID.
 return typeof current==='string'&&current&&!timezoneChoices.some(option=>option.value===current)
  ? [{value:current,label:timezoneLabel(current)},...timezoneChoices]
  : timezoneChoices;
}
// Zone arguments remain accepted for existing callers; reading uses Beijing time.
export function userInstant(value,_zone){return formatBeijingInstant(value);}
export function readingInstant(value,_zone){return formatBeijingInstant(value);}
// Compare instants, never locale strings. A boundary belongs only to the next slot.
export function planWindow(start,end,now=Date.now()){
 const from=typeof start==='string'?Date.parse(start):NaN,to=typeof end==='string'?Date.parse(end):NaN;
 if(!Number.isFinite(from)||!Number.isFinite(to)||!Number.isFinite(now)||to<=from)return 'unknown';
 return now<from?'future':now<to?'current':'past';
}
export function planWindowLabel(window){
 return ({current:'当前计划时段',past:'历史计划时段',future:'尚未到时段',unknown:'时间待核对'})[window] || '时间待核对';
}
