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
 'Asia/Tokyo':'东京 日本','Asia/Seoul':'首尔 韩国','Asia/Pyongyang':'平壤 朝鲜',
 'Asia/Singapore':'新加坡','Asia/Bangkok':'曼谷 泰国','Asia/Phnom_Penh':'金边 柬埔寨',
 'Asia/Saigon':'胡志明市 越南','Asia/Ho_Chi_Minh':'胡志明市 越南','Asia/Vientiane':'万象 老挝',
 'Asia/Jakarta':'雅加达 印尼','Asia/Pontianak':'坤甸 印尼',
 'Asia/Manila':'马尼拉 菲律宾','Asia/Kuala_Lumpur':'吉隆坡 马来西亚','Asia/Kuching':'古晋 马来西亚',
 'Asia/Kolkata':'加尔各答 新德里 印度','Asia/Calcutta':'加尔各答 印度','Asia/Colombo':'科伦坡 斯里兰卡',
 'Asia/Dubai':'迪拜 阿联酋','Asia/Muscat':'马斯喀特 阿曼','Asia/Riyadh':'利雅得 沙特',
 'Asia/Aden':'亚丁 也门','Asia/Baghdad':'巴格达 伊拉克','Asia/Bahrain':'巴林','Asia/Kuwait':'科威特','Asia/Qatar':'卡塔尔',
 'Asia/Tehran':'德黑兰 伊朗','Asia/Jerusalem':'耶路撒冷 以色列','Asia/Beirut':'贝鲁特 黎巴嫩',
 'Asia/Nicosia':'尼科西亚 塞浦路斯','Asia/Gaza':'加沙','Asia/Hebron':'希伯伦',
 'Europe/London':'伦敦 英国','Europe/Paris':'巴黎 法国','Europe/Berlin':'柏林 德国',
 'Europe/Rome':'罗马 意大利','Europe/Madrid':'马德里 西班牙','Europe/Amsterdam':'阿姆斯特丹 荷兰',
 'Europe/Brussels':'布鲁塞尔 比利时','Europe/Vienna':'维也纳 奥地利','Europe/Prague':'布拉格 捷克',
 'Europe/Budapest':'布达佩斯 匈牙利','Europe/Copenhagen':'哥本哈根 丹麦','Europe/Oslo':'奥斯陆 挪威',
 'Europe/Zurich':'苏黎世 瑞士','Europe/Moscow':'莫斯科 俄罗斯','Europe/Minsk':'明斯克 白俄罗斯',
 'Europe/Istanbul':'伊斯坦布尔 土耳其','Europe/Athens':'雅典 希腊','Europe/Bucharest':'布加勒斯特 罗马尼亚',
 'Europe/Sofia':'索非亚 保加利亚','Europe/Helsinki':'赫尔辛基 芬兰','Europe/Kiev':'基辅 乌克兰',
 'Europe/Stockholm':'斯德哥尔摩 瑞典','Europe/Warsaw':'华沙 波兰','Europe/Lisbon':'里斯本 葡萄牙',
 'Europe/Belgrade':'贝尔格莱德 塞尔维亚','Europe/Bratislava':'布拉迪斯拉发 斯洛伐克','Europe/Luxembourg':'卢森堡',
 'Europe/Monaco':'摩纳哥','Europe/Dublin':'都柏林 爱尔兰','Atlantic/Reykjavik':'雷克雅未克 冰岛',
 'Atlantic/St_Helena':'圣赫勒拿','Atlantic/Canary':'加那利群岛','Atlantic/Madeira':'马德拉',
 'America/New_York':'纽约 美国东部','America/Detroit':'底特律 美国','America/Indianapolis':'印第安纳波利斯 美国',
 'America/Toronto':'多伦多 加拿大','America/Chicago':'芝加哥 美国中部','America/Winnipeg':'温尼伯 加拿大',
 'America/Denver':'丹佛 美国山地','America/Edmonton':'埃德蒙顿 加拿大','America/Phoenix':'菲尼克斯 凤凰城 美国',
 'America/Los_Angeles':'洛杉矶 旧金山 美国西部','America/Vancouver':'温哥华 加拿大','America/Tijuana':'蒂华纳 墨西哥',
 'America/Anchorage':'安克雷奇 阿拉斯加','America/Halifax':'哈利法克斯 加拿大',
 'America/Mexico_City':'墨西哥城','America/Cancun':'坎昆 墨西哥','America/Panama':'巴拿马',
 'America/Jamaica':'牙买加','America/Nassau':'拿骚 巴哈马','America/Port-au-Prince':'太子港 海地',
 'America/Sao_Paulo':'圣保罗 巴西','America/Manaus':'马瑙斯 巴西',
 'America/Argentina/Buenos_Aires':'布宜诺斯艾利斯 阿根廷','America/Buenos_Aires':'布宜诺斯艾利斯 阿根廷',
 'America/Danmarkshavn':'丹马沙文 格陵兰',
 'Australia/Sydney':'悉尼 澳大利亚','Australia/Melbourne':'墨尔本 澳大利亚','Australia/Brisbane':'布里斯班 澳大利亚',
 'Australia/Perth':'珀斯 澳大利亚','Australia/Adelaide':'阿德莱德 澳大利亚','Australia/Hobart':'霍巴特 澳大利亚',
 'Pacific/Auckland':'奥克兰 新西兰','Pacific/Honolulu':'檀香山 夏威夷','Pacific/Guam':'关岛',
 'Africa/Cairo':'开罗 埃及','Africa/Nairobi':'内罗毕 肯尼亚','Africa/Addis_Ababa':'亚的斯亚贝巴 埃塞俄比亚',
 'Africa/Asmera':'阿斯马拉 厄立特里亚','Africa/Asmara':'阿斯马拉 厄立特里亚',
 'Africa/Dar_es_Salaam':'达累斯萨拉姆 坦桑尼亚','Africa/Kampala':'坎帕拉 乌干达','Africa/Mogadishu':'摩加迪沙 索马里',
 'Africa/Djibouti':'吉布提','Indian/Antananarivo':'塔那那利佛 马达加斯加',
 'Indian/Comoro':'科摩罗','Indian/Mayotte':'马约特',
 'Africa/Abidjan':'阿比让 科特迪瓦','Africa/Accra':'阿克拉 加纳','Africa/Bamako':'巴马科 马里',
 'Africa/Banjul':'班珠尔 冈比亚','Africa/Bissau':'比绍 几内亚比绍','Africa/Conakry':'科纳克里 几内亚',
 'Africa/Dakar':'达喀尔 塞内加尔','Africa/Freetown':'弗里敦 塞拉利昂','Africa/Lome':'洛美 多哥',
 'Africa/Monrovia':'蒙罗维亚 利比里亚','Africa/Nouakchott':'努瓦克肖特 毛里塔尼亚',
 'Africa/Ouagadougou':'瓦加杜古 布基纳法索','Africa/Sao_Tome':'圣多美和普林西比',
 'Africa/Johannesburg':'约翰内斯堡 南非','Africa/Lagos':'拉各斯 尼日利亚','Africa/Casablanca':'卡萨布兰卡 摩洛哥',
 'Africa/Algiers':'阿尔及尔 阿尔及利亚','Africa/Tunis':'突尼斯',
 'Africa/Khartoum':'喀土穆 苏丹','Africa/Juba':'朱巴 南苏丹','Africa/Harare':'哈拉雷 津巴布韦',
 'Africa/Lusaka':'卢萨卡 赞比亚','Africa/Maputo':'马普托 莫桑比克','Africa/Kinshasa':'金沙萨 刚果',
 'Asia/Srednekolymsk':'斯雷德涅科雷姆斯克 俄罗斯','Asia/Magadan':'马加丹 俄罗斯','Asia/Vladivostok':'符拉迪沃斯托克 海参崴 俄罗斯',
 'Asia/Yakutsk':'雅库茨克 俄罗斯','Asia/Irkutsk':'伊尔库茨克 俄罗斯','Asia/Krasnoyarsk':'克拉斯诺亚尔斯克 俄罗斯',
 'Asia/Novosibirsk':'新西伯利亚 俄罗斯','Asia/Yekaterinburg':'叶卡捷琳堡 俄罗斯','Asia/Kamchatka':'堪察加 俄罗斯',
 'Asia/Anadyr':'阿纳德尔 俄罗斯','Asia/Sakhalin':'萨哈林 俄罗斯','Asia/Ust-Nera':'乌斯季涅拉 俄罗斯',
 'America/Rio_Branco':'里奥布朗库 巴西','America/Eirunepe':'埃鲁内佩 巴西','America/Porto_Acre':'阿克里 巴西',
 'America/Bogota':'波哥大 哥伦比亚','America/Lima':'利马 秘鲁','America/Santiago':'圣地亚哥 智利',
 'America/Caracas':'加拉加斯 委内瑞拉','America/Montevideo':'蒙得维的亚 乌拉圭','America/Asuncion':'亚松森 巴拉圭',
 'America/La_Paz':'拉巴斯 玻利维亚','America/Guayaquil':'瓜亚基尔 厄瓜多尔','America/Havana':'哈瓦那 古巴',
 'America/Santo_Domingo':'圣多明各 多米尼加','America/Guatemala':'危地马拉城','America/Costa_Rica':'圣何塞 哥斯达黎加',
 'America/Juneau':'朱诺 阿拉斯加','America/Sitka':'锡特卡 阿拉斯加','America/Nome':'诺姆 阿拉斯加',
 'America/Adak':'埃达克 阿拉斯加','America/Regina':'里贾纳 加拿大','America/St_Johns':'圣约翰斯 加拿大',
 'Pacific/Fiji':'斐济','Pacific/Tahiti':'塔希提 大溪地','Pacific/Port_Moresby':'莫尔兹比港 巴布亚新几内亚',
 'Pacific/Noumea':'努美阿 新喀里多尼亚',
};
const englishCity=(zone)=>String(zone).split('/').pop()?.replace(/_/g,' ')||String(zone);
const cityLabel=(zone)=>{
 const mapped=cityChineseNames[zone];
 if(mapped)return mapped.split(' ')[0];
 return englishCity(zone);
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
   const enCity=englishCity(value);
   const keywords=[cityChineseNames[value],enCity].filter(Boolean).join(' ');
   const label=counts.get(base)>1?`${base} · ${city}`:base;
   return {value,label,keywords};
  });
 }
 // Legal aliases may not be enumerated by Intl. Keep the exact current value
 // while supplying its reading label so Combobox does not fall back to an ID.
 return typeof current==='string'&&current&&!timezoneChoices.some(option=>option.value===current)
  ? [{value:current,label:timezoneLabel(current),keywords:[cityChineseNames[current],englishCity(current)].filter(Boolean).join(' ')},...timezoneChoices]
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
