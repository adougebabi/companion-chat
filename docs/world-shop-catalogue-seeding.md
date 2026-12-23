# 世界商店与地点画面：SQL 录入模板

T-414 / T-415 / T-416。世界是共享的，商品（SKU）属于世界，不属于某个角色。
不考虑库存和价格。商品通过 `place_id` 绑定到某个地点（这家店卖它）；
角色在这个地点时，聊天的「现在」里会列出这里在卖的东西（每小时换一批，最多 12 件），
角色写 `[换装: 名称]` 试穿（记为借用，衣柜里标为试穿），写 `[买下: 名称]`
或只写 `[买下]`（买下正在试穿的）就变成自己的。

地点的 `details.visual_prompt` 是生图用的画面描述：角色在这个地点自拍或被拍时，
会交给生图提示词；没有它时退回用 `description`、`details.scene`、`details.atmosphere`。

## 1. 先查世界和地点

```sql
-- 世界（共享）
SELECT id, name, owner_actor_id FROM public.life_worlds ORDER BY created_at;

-- 某个世界的地点；venue_category_id 是场地分类（如 shops）
SELECT id, name, description, details->>'venue_category_id' AS category,
       details->>'visual_prompt' AS visual_prompt
FROM public.world_places
WHERE world_id = '<world_id>' AND status = 'active'
ORDER BY name;
```

## 2. 新建商店（可选）

已有的商店地点可以直接用。要新开一家：

```sql
INSERT INTO public.world_places (id, world_id, name, description, details)
VALUES (
  'place_shop_lolita_01',          -- varchar(128) 主键，全库唯一，自己起
  '<world_id>',                    -- varchar(128) 已有世界
  '星光洋装店',                     -- text 正式名称，创建后不改
  '商场三楼的洋装与 Lolita 服饰店', -- text 简短描述
  jsonb_build_object(
    'atmosphere',    '柔和的暖光，安静，香薰味',                         -- ≤2000 字
    'visual_prompt', '精致的洋装店内景，奶油色墙面与金色雕花镜框，木质衣架上挂满蕾丝洋装，柔和的暖色顶灯，地面浅色木地板，橱窗透进自然光'  -- ≤1000 字
  )
);
```

`details` 可用的键：`alias`(≤256)、`group`(≤256)、`floor`(≤128)、`scene`(≤1000)、
`atmosphere`(≤2000)、`layout`(≤8000)、`visual_prompt`(≤1000)、`furniture` / `room_items`
（文本或数组）、`venue_category_id`（必须是该世界 `life_worlds.venue_categories` 里已有的 id，可不填）。

## 3. 给已有地点补 visual_prompt

```sql
UPDATE public.world_places
SET details = details || jsonb_build_object('visual_prompt', '<80–200 字的画面描述>'),
    revision = revision + 1, updated_at = now()
WHERE id = '<place_id>';
```

写法：只写镜头里看得到的环境——空间类型、光线和时段感、主要陈设与材质、色调、典型取景；
不写人物、动作、文字招牌或剧情（生图禁止文字）。

## 4. 商品表 `public.world_items`

| 列 | 类型 | 填法 |
|---|---|---|
| `id` | varchar(128) 主键 | 全库唯一，自己起，如 `sku_lolita_01_dress_001` |
| `world_id` | varchar(128) 非空 | 商品所属世界 |
| `name` | text 非空 | 商品名，角色在标签里写的就是它；同一家店内不要重名 |
| `definition` | jsonb 对象 非空 | 见下 |
| `place_id` | varchar(128)，可空 | 卖它的地点（同一世界的 `world_places.id`）；为空表示哪里都能买 |
| `available` | boolean，默认 true | 下架设为 false（已被衣柜引用的商品不能删，只能下架） |
| `fluctlight_id` | 可空 | 不填（SQL 录入的商品没有创建角色） |
| `source_resource_id` / `source_version` | 可空 | 不填（Studio 发布的才有，必须成对） |
| `revision` | integer，默认 1 | 不填；改定义时 +1 |
| `local_overrides` | jsonb，默认 `{}` | 不填 |
| `created_at` / `updated_at` | timestamptz | 不填 |

### definition：单品

```json
{"item_kind": "wearable", "category": "连衣裙", "slot": "full_body", "description": "白色蕾丝及膝连衣裙，方领，泡泡袖"}
{"item_kind": "object",   "category": "杯子",   "description": "猫爪形状的粉色马克杯"}
```

- `item_kind`：`wearable`（穿戴）或 `object`（日用品、家居等物品）。
- `category`：≤64 字的品类，如 上衣 / 半身裙 / 鞋 / 发饰 / 杯子 / 抱枕。
- `slot`：穿戴必填，物品不填。取值：

  | slot | 含义 |
  |---|---|
  | `full_body` | 连衣裙、连体衣、和服 |
  | `upper_body` | 上衣：衬衫、T 恤、针织衫、吊带 |
  | `lower_body` | 下装：裤子、牛仔裤、短裤、半身裙 |
  | `outer` | 外套、夹克、开衫 |
  | `socks` | 袜子、丝袜、连裤袜 |
  | `shoes` | 鞋、靴、凉鞋、高跟鞋 |
  | `accessory` | 配饰：帽子、围巾、包、首饰、发夹（可多件同时戴） |
  | `underwear` | 内衣、睡衣 |

- `description`：≤512 字，写颜色、材质、款式、长度等看得见的细节；试穿、买下后它就是衣柜里的描述，也会进生图提示词。

### definition：套装（组合 SKU）

```json
{"item_kind": "set", "category": "套装", "description": "水手领上衣配藏青百褶裙的海军风套装", "components": ["sku_..._top_001", "sku_..._skirt_001"]}
```

- `components`：1–8 个同一世界的**单品** id（不能套娃）。试穿或买下套装 = 试穿或买下其中每一件。
- 先插入单品，再插入套装。套装里任何一件下架，套装就不再显示。
- 单品的 `place_id` 可以和套装不同：只想整套卖时，把单品放到别的地点（比如一个仓库地点），店里就只列套装；在卖套装的店里，照样可以试穿、购买其中每一件。

## 5. 录入模板

```sql
BEGIN;
-- 单品
INSERT INTO public.world_items (id, world_id, name, definition, place_id) VALUES
 ('sku_lolita_01_dress_001', '<world_id>', '白色蕾丝连衣裙',
  '{"item_kind":"wearable","category":"连衣裙","slot":"full_body","description":"白色蕾丝及膝连衣裙，方领，泡泡袖"}', 'place_shop_lolita_01'),
 ('sku_lolita_01_top_001',   '<world_id>', '水手领上衣',
  '{"item_kind":"wearable","category":"上衣","slot":"upper_body","description":"白色水手领短袖上衣，藏青色领边"}', 'place_shop_lolita_01'),
 ('sku_lolita_01_skirt_001', '<world_id>', '藏青百褶裙',
  '{"item_kind":"wearable","category":"半身裙","slot":"lower_body","description":"藏青色及膝百褶裙"}', 'place_shop_lolita_01'),
 ('sku_lolita_01_hair_001',  '<world_id>', '黑色缎带发箍',
  '{"item_kind":"wearable","category":"发饰","slot":"accessory","description":"黑色缎带蝴蝶结发箍"}', 'place_shop_lolita_01');
-- 套装（引用上面的单品）
INSERT INTO public.world_items (id, world_id, name, definition, place_id) VALUES
 ('sku_lolita_01_set_001', '<world_id>', '海军风套装',
  '{"item_kind":"set","category":"套装","description":"水手领上衣配藏青百褶裙","components":["sku_lolita_01_top_001","sku_lolita_01_skirt_001"]}', 'place_shop_lolita_01');
-- 日用品 / 家居（绑定到杂货店、家居店等地点）
INSERT INTO public.world_items (id, world_id, name, definition, place_id) VALUES
 ('sku_home_01_mug_001', '<world_id>', '猫爪马克杯',
  '{"item_kind":"object","category":"杯子","description":"猫爪形状的粉色陶瓷马克杯"}', '<家居店 place_id>');
COMMIT;
```

下架 / 改定义：

```sql
UPDATE public.world_items SET available = false, revision = revision + 1, updated_at = now() WHERE id = '<sku id>';
UPDATE public.world_items SET definition = '<新 definition>', revision = revision + 1, updated_at = now() WHERE id = '<sku id>';
```

## 6. 给其他 LLM 的生成说明（可直接粘贴）

> 为一家「<店名、风格、世界主题>」的店生成 N 件商品，输出 SQL `INSERT INTO public.world_items (id, world_id, name, definition, place_id) VALUES ...;`。
> world_id = '<world_id>'，place_id = '<place_id>'，id 用 `sku_<店简称>_<品类>_<三位序号>`。
> definition 是 JSON：单品 `{"item_kind":"wearable","category":"…","slot":"…","description":"…"}`，
> slot 只能是 full_body / upper_body / lower_body / outer / socks / shoes / accessory / underwear；
> 物品 `{"item_kind":"object","category":"…","description":"…"}`（没有 slot）；
> 套装 `{"item_kind":"set","category":"套装","description":"…","components":["单品 id", …]}`，只引用本批已生成的单品，放在最后一条 INSERT。
> name 是中文商品名（≤20 字，店内不重名），description 写颜色、材质、款式等看得见的细节（≤120 字）。
> 风格要多样：颜色、款式、正式程度、季节都要分散，不要都是同一种。
> 根据图片生成时：每张图里的每件衣服是一个单品，整身搭配再加一个套装。

## 7. 检查

```sql
-- 套装引用的单品都存在且在售
SELECT s.id, c.value AS component
FROM public.world_items s, jsonb_array_elements_text(s.definition->'components') c
WHERE s.definition->>'item_kind' = 'set'
  AND NOT EXISTS (SELECT 1 FROM public.world_items i WHERE i.id = c.value AND i.available AND i.world_id = s.world_id);

-- 穿戴缺 slot 或 slot 不合法
SELECT id, name, definition->>'slot' FROM public.world_items
WHERE definition->>'item_kind' = 'wearable'
  AND COALESCE(definition->>'slot','') NOT IN ('full_body','upper_body','lower_body','outer','socks','shoes','accessory','underwear');

-- 每家店在售数量
SELECT p.name, count(*) FROM public.world_items i JOIN public.world_places p ON p.id = i.place_id
WHERE i.available GROUP BY p.name ORDER BY 2 DESC;
```

不合法的行不会报错，只是不会出现在店里（读取时跳过）。
