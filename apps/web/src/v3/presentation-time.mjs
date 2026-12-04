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
const cityChineseNames={
 'Asia/Shanghai':'上海 北京 中国','Asia/Hong_Kong':'香港','Asia/Taipei':'台北','Asia/Macau':'澳门',
 'Asia/Tokyo':'东京 日本','Asia/Seoul':'首尔 韩国','Asia/Singapore':'新加坡','Asia/Bangkok':'曼谷 泰国',
 'Asia/Jakarta':'雅加达 印尼','Asia/Manila':'马尼拉 菲律宾','Asia/Kuala_Lumpur':'吉隆坡 马来西亚',
 'Asia/Ho_Chi_Minh':'胡志明市 越南','Asia/Kolkata':'加尔各答 新德里 印度','Asia/Dubai':'迪拜 阿联酋',
 'Asia/Riyadh':'利雅得 沙特','Asia/Tehran':'德黑兰 伊朗','Asia/Jerusalem':'耶路撒冷 以色列',
 'Europe/London':'伦敦 英国','Europe/Paris':'巴黎 法国','Europe/Berlin':'柏林 德国',
 'Europe/Rome':'罗马 意大利','Europe/Madrid':'马德里 西班牙','Europe/Amsterdam':'阿姆斯特丹 荷兰',
 'Europe/Zurich':'苏黎世 瑞士','Europe/Moscow':'莫斯科 俄罗斯','Europe/Istanbul':'伊斯坦布尔 土耳其',
 'Europe/Athens':'雅典 希腊','Europe/Stockholm':'斯德哥尔摩 瑞典','Europe/Warsaw':'华沙 波兰',
 'America/New_York':'纽约 美国东部','America/Chicago':'芝加哥 美国中部','America/Denver':'丹佛 美国山地',
 'America/Los_Angeles':'洛杉矶 旧金山 美国西部','America/Toronto':'多伦多 加拿大',
 'America/Vancouver':'温哥华 加拿大','America/Mexico_City':'墨西哥城','America/Sao_Paulo':'圣保罗 巴西',
 'America/Argentina/Buenos_Aires':'布宜诺斯艾利斯 阿根廷',
 'Australia/Sydney':'悉尼 澳大利亚','Australia/Melbourne':'墨尔本 澳大利亚','Australia/Perth':'珀斯 澳大利亚',
 'Pacific/Auckland':'奥克兰 新西兰','Pacific/Honolulu':'檀香山 夏威夷',
 'Africa/Cairo':'开罗 埃及','Africa/Nairobi':'内罗毕 肯尼亚','Africa/Addis_Ababa':'亚的斯亚贝巴 埃塞俄比亚',
 'Africa/Johannesburg':'约翰内斯堡 南非','Africa/Lagos':'拉各斯 尼日利亚','Africa/Casablanca':'卡萨布兰卡 摩洛哥',
 'Africa/Dar_es_Salaam':'达累斯萨拉姆 坦桑尼亚','Africa/Kampala':'坎帕拉 乌干达','Africa/Khartoum':'喀土穆 苏丹',
 'Africa/Mogadishu':'摩加迪沙 索马里','Africa/Asmara':'阿斯马拉 厄立特里亚','Africa/Djibouti':'吉布提',
 'Africa/Antananarivo':'塔那那利佛 马达加斯加','Africa/Juba':'朱巴 南苏丹',
};
const cityLabel=(zone)=>{
 const mapped=cityChineseNames[zone];
 if(mapped)return mapped.split(' ')[0];
 const tail=String(zone).split('/').pop()||zone;
 return tail.replace(/_/g,' ');
};
let timezoneChoices;
export function timezoneOptions(current){
 if(!timezoneChoices){
  const zones=new Set(['Asia/Shanghai','Asia/Hong_Kong','Asia/Tokyo','Asia/Singapore','Europe/London','Europe/Paris','America/New_York','America/Los_Angeles','Australia/Sydney','UTC',...(Intl.supportedValuesOf?.('timeZone')||[])]);
  const raw=[...zones].map(value=>({value,base:timezoneLabel(value)}));
  const counts=new Map();
  for(const item of raw)counts.set(item.base,(counts.get(item.base)||0)+1);
  timezoneChoices=raw.map(({value,base})=>{
   const city=cityLabel(value);
   const keywords=cityChineseNames[value]||city;
   const label=counts.get(base)>1?`${base} · ${city}`:base;
   return {value,label,keywords};
  });
 }
 // Legal aliases may not be enumerated by Intl. Keep the exact current value
 // while supplying its reading label so Combobox does not fall back to an ID.
 return typeof current==='string'&&current&&!timezoneChoices.some(option=>option.value===current)
  ? [{value:current,label:timezoneLabel(current),keywords:cityChineseNames[current]||cityLabel(current)},...timezoneChoices]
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
