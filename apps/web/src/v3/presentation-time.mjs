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
 try{
  const raw=new Intl.DateTimeFormat('zh-CN',{timeZone:zone,timeZoneName:'longGeneric'}).formatToParts(new Date()).find(part=>part.type==='timeZoneName')?.value||'时区未确认';
  if(!/[A-Za-z]/.test(raw))return raw;
  const city=cityLabel(zone),enCity=englishCity(zone);
  let cleaned=raw;
  if(enCity&&cleaned.toLowerCase().includes(enCity.toLowerCase())){
   cleaned=cleaned.replace(new RegExp(enCity.replace(/[.*+?^${}()|[\]\\]/g,'\\$&'),'gi'),city);
  }
  return /[A-Za-z]/.test(cleaned)?`${city}时间`:cleaned;
 }catch{return '时区未确认';}
}
const cityChineseNames={
 'Asia/Shanghai':'上海 北京 中国 Beijing','Asia/Hong_Kong':'香港','Asia/Taipei':'台北','Asia/Macau':'澳门',
 'Asia/Tokyo':'东京 日本','Asia/Seoul':'首尔 韩国 汉城','Asia/Pyongyang':'平壤 朝鲜',
 'Asia/Singapore':'新加坡','Asia/Bangkok':'曼谷 泰国','Asia/Phnom_Penh':'金边 柬埔寨',
 'Asia/Saigon':'胡志明市 越南 西贡 Ho Chi Minh','Asia/Ho_Chi_Minh':'胡志明市 越南 西贡 Saigon','Asia/Vientiane':'万象 老挝',
 'Asia/Jakarta':'雅加达 印尼','Asia/Pontianak':'坤甸 印尼',
 'Asia/Manila':'马尼拉 菲律宾','Asia/Kuala_Lumpur':'吉隆坡 马来西亚','Asia/Kuching':'古晋 马来西亚',
 'Asia/Kolkata':'加尔各答 印度 新德里 孟买 Calcutta Delhi New Delhi Mumbai','Asia/Calcutta':'加尔各答 印度 新德里 孟买 Kolkata Delhi New Delhi Mumbai','Asia/Colombo':'科伦坡 斯里兰卡',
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
 'Europe/Sofia':'索非亚 保加利亚','Europe/Helsinki':'赫尔辛基 芬兰','Europe/Kiev':'基辅 乌克兰 Kyiv',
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
 'Africa/Bangui':'班吉 中非','Africa/Blantyre':'布兰太尔 马拉维','Africa/Brazzaville':'布拉柴维尔 刚果(布)',
 'Africa/Bujumbura':'布琼布拉 布隆迪','Africa/Ceuta':'休达 西班牙','Africa/Douala':'杜阿拉 喀麦隆',
 'Africa/El_Aaiun':'阿尤恩 西撒哈拉','Africa/Gaborone':'哈博罗内 博茨瓦纳','Africa/Kigali':'基加利 卢旺达',
 'Africa/Libreville':'利伯维尔 加蓬','Africa/Luanda':'罗安达 安哥拉','Africa/Lubumbashi':'卢本巴希 刚果(金)',
 'Africa/Malabo':'马拉博 赤道几内亚','Africa/Maseru':'马塞卢 莱索托','Africa/Mbabane':'姆巴巴内 斯威士兰',
 'Africa/Ndjamena':'恩贾梅纳 乍得','Africa/Niamey':'尼亚美 尼日尔','Africa/Porto-Novo':'波多诺伏 贝宁',
 'Africa/Tripoli':'的黎波里 利比亚','Africa/Windhoek':'温得和克 纳米比亚',
 'America/Anguilla':'安圭拉','America/Antigua':'安提瓜','America/Araguaina':'阿拉瓜伊纳 巴西',
 'America/Argentina/La_Rioja':'拉里奥哈 阿根廷','America/Argentina/Rio_Gallegos':'里奥加耶戈斯 阿根廷',
 'America/Argentina/Salta':'萨尔塔 阿根廷','America/Argentina/San_Juan':'圣胡安 阿根廷',
 'America/Argentina/San_Luis':'圣路易斯 阿根廷','America/Argentina/Tucuman':'图库曼 阿根廷',
 'America/Argentina/Ushuaia':'乌斯怀亚 阿根廷','America/Aruba':'阿鲁巴','America/Bahia':'巴伊亚 巴西',
 'America/Bahia_Banderas':'巴伊亚班德拉斯 墨西哥','America/Barbados':'巴巴多斯','America/Belem':'贝伦 巴西',
 'America/Belize':'伯利兹','America/Blanc-Sablon':'布朗萨布隆 加拿大','America/Boa_Vista':'博阿维斯塔 巴西',
 'America/Boise':'博伊西 美国','America/Cambridge_Bay':'剑桥湾 加拿大','America/Campo_Grande':'大坎普 巴西',
 'America/Catamarca':'卡塔马卡 阿根廷','America/Cayenne':'卡宴 法属圭亚那','America/Cayman':'开曼群岛',
 'America/Chihuahua':'奇瓦瓦 墨西哥','America/Ciudad_Juarez':'华雷斯城 墨西哥','America/Coral_Harbour':'科勒尔港 加拿大',
 'America/Cordoba':'科尔多瓦 阿根廷','America/Coyhaique':'科伊艾克 智利','America/Creston':'克雷斯顿 加拿大',
 'America/Cuiaba':'库亚巴 巴西','America/Curacao':'库拉索','America/Dawson':'道森 加拿大',
 'America/Dawson_Creek':'道森克里克 加拿大','America/Dominica':'多米尼克','America/El_Salvador':'圣萨尔瓦多 萨尔瓦多',
 'America/Fort_Nelson':'纳尔逊堡 加拿大','America/Fortaleza':'福塔莱萨 巴西','America/Glace_Bay':'格莱斯湾 加拿大',
 'America/Godthab':'努克 格陵兰 Nuuk','America/Nuuk':'努克 格陵兰 Godthab','America/Goose_Bay':'鹅湾 加拿大',
 'America/Grand_Turk':'大特克岛','America/Grenada':'格林纳达','America/Guadeloupe':'瓜德罗普',
 'America/Guyana':'圭亚那','America/Hermosillo':'埃莫西约 墨西哥','America/Indiana/Knox':'诺克斯 美国印第安纳',
 'America/Indiana/Marengo':'马伦戈 美国印第安纳','America/Indiana/Petersburg':'彼得斯堡 美国印第安纳',
 'America/Indiana/Tell_City':'特尔城 美国印第安纳','America/Indiana/Vevay':'维维 美国印第安纳',
 'America/Indiana/Vincennes':'文森斯 美国印第安纳','America/Indiana/Winamac':'威纳马克 美国印第安纳',
 'America/Inuvik':'伊努维克 加拿大','America/Iqaluit':'伊魁特 加拿大','America/Jujuy':'胡胡伊 阿根廷',
 'America/Kentucky/Monticello':'蒙蒂塞洛 美国肯塔基','America/Kralendijk':'克拉伦代克','America/Louisville':'路易斯维尔 美国',
 'America/Lower_Princes':'下王子区','America/Maceio':'马塞约 巴西','America/Managua':'马那瓜 尼加拉瓜',
 'America/Marigot':'马里戈特','America/Martinique':'马提尼克','America/Matamoros':'马塔莫罗斯 墨西哥',
 'America/Mazatlan':'马萨特兰 墨西哥','America/Mendoza':'门多萨 阿根廷','America/Menominee':'梅诺米尼 美国',
 'America/Merida':'梅里达 墨西哥','America/Metlakatla':'梅特拉卡特拉 阿拉斯加','America/Miquelon':'密克隆',
 'America/Moncton':'蒙克顿 加拿大','America/Monterrey':'蒙特雷 墨西哥','America/Montserrat':'蒙特塞拉特',
 'America/Noronha':'诺罗尼亚 巴西','America/North_Dakota/Beulah':'比尤拉 美国北达科他',
 'America/North_Dakota/Center':'森特 美国北达科他','America/North_Dakota/New_Salem':'新塞勒姆 美国北达科他',
 'America/Ojinaga':'奥希纳加 墨西哥','America/Paramaribo':'帕拉马里博 苏里南','America/Port_of_Spain':'西班牙港 特立尼达和多巴哥',
 'America/Porto_Velho':'波多韦柳 巴西','America/Puerto_Rico':'波多黎各','America/Punta_Arenas':'蓬塔阿雷纳斯 智利',
 'America/Rankin_Inlet':'兰金因莱特 加拿大','America/Recife':'累西腓 巴西','America/Resolute':'雷索卢特 加拿大',
 'America/Santarem':'圣塔伦 巴西','America/Scoresbysund':'斯科斯比松 格陵兰','America/St_Barthelemy':'圣巴泰勒米',
 'America/St_Kitts':'圣基茨','America/St_Lucia':'圣卢西亚','America/St_Thomas':'圣托马斯',
 'America/St_Vincent':'圣文森特','America/Swift_Current':'斯威夫特卡伦特 加拿大','America/Tegucigalpa':'特古西加尔巴 洪都拉斯',
 'America/Thule':'图勒 格陵兰','America/Tortola':'托尔托拉','America/Whitehorse':'怀特霍斯 加拿大',
 'America/Yakutat':'亚库塔特 阿拉斯加',
 'Antarctica/Casey':'凯西站 南极','Antarctica/Davis':'戴维斯站 南极','Antarctica/DumontDUrville':'迪蒙迪维尔站 南极',
 'Antarctica/Macquarie':'麦夸里岛 澳大利亚','Antarctica/Mawson':'莫森站 南极','Antarctica/McMurdo':'麦克默多站 南极',
 'Antarctica/Palmer':'帕尔默站 南极','Antarctica/Rothera':'罗瑟拉站 南极','Antarctica/Syowa':'昭和站 南极',
 'Antarctica/Troll':'特罗尔站 南极','Antarctica/Vostok':'东方站 南极','Arctic/Longyearbyen':'朗伊尔城 挪威',
 'Asia/Almaty':'阿拉木图 哈萨克斯坦','Asia/Amman':'安曼 约旦','Asia/Aqtau':'阿克套 哈萨克斯坦',
 'Asia/Aqtobe':'阿克托别 哈萨克斯坦','Asia/Ashgabat':'阿什哈巴德 土库曼斯坦','Asia/Atyrau':'阿特劳 哈萨克斯坦',
 'Asia/Baku':'巴库 阿塞拜疆','Asia/Barnaul':'巴尔瑙尔 俄罗斯','Asia/Bishkek':'比什凯克 吉尔吉斯斯坦',
 'Asia/Brunei':'斯里巴加湾市 文莱','Asia/Chita':'赤塔 俄罗斯','Asia/Damascus':'大马士革 叙利亚',
 'Asia/Dhaka':'达卡 孟加拉国','Asia/Dili':'帝力 东帝汶','Asia/Dushanbe':'杜尚别 塔吉克斯坦',
 'Asia/Famagusta':'法马古斯塔 塞浦路斯','Asia/Hovd':'科布多 蒙古','Asia/Jayapura':'查亚普拉 印尼',
 'Asia/Kabul':'喀布尔 阿富汗','Asia/Karachi':'卡拉奇 巴基斯坦','Asia/Katmandu':'加德满都 尼泊尔 Kathmandu',
 'Asia/Kathmandu':'加德满都 尼泊尔 Katmandu','Asia/Khandyga':'汉德加 俄罗斯','Asia/Makassar':'望加锡 印尼',
 'Asia/Novokuznetsk':'新库兹涅茨克 俄罗斯','Asia/Omsk':'鄂木斯克 俄罗斯','Asia/Oral':'乌拉尔 哈萨克斯坦',
 'Asia/Qostanay':'科斯塔奈 哈萨克斯坦','Asia/Qyzylorda':'克孜勒奥尔达 哈萨克斯坦','Asia/Rangoon':'仰光 缅甸 Yangon',
 'Asia/Yangon':'仰光 缅甸 Rangoon','Asia/Samarkand':'撒马尔罕 乌兹别克斯坦','Asia/Tashkent':'塔什干 乌兹别克斯坦',
 'Asia/Tbilisi':'第比利斯 格鲁吉亚','Asia/Thimphu':'廷布 不丹','Asia/Tomsk':'托木斯克 俄罗斯',
 'Asia/Ulaanbaatar':'乌兰巴托 蒙古','Asia/Urumqi':'乌鲁木齐 新疆 中国 Urumqi','Asia/Yerevan':'埃里温 亚美尼亚',
 'Atlantic/Azores':'亚速尔群岛 葡萄牙','Atlantic/Bermuda':'百慕大','Atlantic/Cape_Verde':'佛得角',
 'Atlantic/Faeroe':'法罗群岛 Faroe','Atlantic/Faroe':'法罗群岛 Faeroe','Atlantic/South_Georgia':'南乔治亚岛',
 'Atlantic/Stanley':'斯坦利 福克兰群岛',
 'Australia/Broken_Hill':'布罗肯希尔 澳大利亚','Australia/Darwin':'达尔文 澳大利亚','Australia/Eucla':'尤克拉 澳大利亚',
 'Australia/Lindeman':'林德曼 澳大利亚','Australia/Lord_Howe':'豪勋爵岛 澳大利亚',
 'Europe/Andorra':'安道尔','Europe/Astrakhan':'阿斯特拉罕 俄罗斯','Europe/Busingen':'布辛根 德国',
 'Europe/Chisinau':'基希讷乌 摩尔多瓦','Europe/Gibraltar':'直布罗陀','Europe/Guernsey':'根西岛',
 'Europe/Isle_of_Man':'马恩岛','Europe/Jersey':'泽西岛','Europe/Kaliningrad':'加里宁格勒 俄罗斯',
 'Europe/Kirov':'基洛夫 俄罗斯','Europe/Kyiv':'基辅 乌克兰 Kiev','Europe/Ljubljana':'卢布尔雅那 斯洛文尼亚',
 'Europe/Malta':'马耳他','Europe/Mariehamn':'玛丽港 芬兰','Europe/Podgorica':'波德戈里察 黑山',
 'Europe/Riga':'里加 拉脱维亚','Europe/Samara':'萨马拉 俄罗斯','Europe/San_Marino':'圣马力诺',
 'Europe/Sarajevo':'萨拉热窝 波黑','Europe/Saratov':'萨拉托夫 俄罗斯','Europe/Simferopol':'辛菲罗波尔',
 'Europe/Skopje':'斯科普里 北马其顿','Europe/Tallinn':'塔林 爱沙尼亚','Europe/Tirane':'地拉那 阿尔巴尼亚',
 'Europe/Ulyanovsk':'乌里扬诺夫斯克 俄罗斯','Europe/Vaduz':'瓦杜兹 列支敦士登','Europe/Vatican':'梵蒂冈',
 'Europe/Vilnius':'维尔纽斯 立陶宛','Europe/Volgograd':'伏尔加格勒 俄罗斯','Europe/Zagreb':'萨格勒布 克罗地亚',
 'Indian/Chagos':'查戈斯群岛','Indian/Christmas':'圣诞岛','Indian/Cocos':'科科斯群岛',
 'Indian/Kerguelen':'凯尔盖朗群岛','Indian/Mahe':'马埃岛 塞舌尔','Indian/Maldives':'马尔代夫',
 'Indian/Mauritius':'毛里求斯','Indian/Reunion':'留尼汪',
 'Pacific/Apia':'阿皮亚 萨摩亚','Pacific/Bougainville':'布干维尔 巴布亚新几内亚','Pacific/Chatham':'查塔姆群岛 新西兰',
 'Pacific/Easter':'复活节岛 智利','Pacific/Efate':'埃法特岛 瓦努阿图','Pacific/Enderbury':'恩德伯里 菲尼克斯群岛',
 'Pacific/Kanton':'坎顿岛 基里巴斯','Pacific/Fakaofo':'法考福 托克劳','Pacific/Funafuti':'富纳富提 图瓦卢',
 'Pacific/Galapagos':'加拉帕戈斯 厄瓜多尔','Pacific/Gambier':'甘比尔群岛 法属波利尼西亚','Pacific/Guadalcanal':'瓜达尔卡纳尔 所罗门群岛',
 'Pacific/Kiritimati':'圣诞岛 基里巴斯','Pacific/Kosrae':'科斯雷 密克罗尼西亚','Pacific/Kwajalein':'夸贾林 马绍尔群岛',
 'Pacific/Majuro':'马朱罗 马绍尔群岛','Pacific/Marquesas':'马克萨斯群岛 法属波利尼西亚','Pacific/Midway':'中途岛',
 'Pacific/Nauru':'瑙鲁','Pacific/Niue':'纽埃','Pacific/Norfolk':'诺福克岛',
 'Pacific/Pago_Pago':'帕果帕果 美属萨摩亚','Pacific/Palau':'帕劳','Pacific/Pitcairn':'皮特凯恩群岛',
 'Pacific/Ponape':'波纳佩 密克罗尼西亚','Pacific/Pohnpei':'波纳佩 密克罗尼西亚','Pacific/Rarotonga':'拉罗汤加 库克群岛',
 'Pacific/Saipan':'塞班岛 北马里亚纳群岛','Pacific/Tarawa':'塔拉瓦 基里巴斯','Pacific/Tongatapu':'努库阿洛法 汤加',
 'Pacific/Truk':'丘克 密克罗尼西亚','Pacific/Chuuk':'丘克 密克罗尼西亚','Pacific/Wake':'威克岛','Pacific/Wallis':'瓦利斯',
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
