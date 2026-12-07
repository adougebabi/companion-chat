# walk.js 参数化走查命令说明

用于自动化走查与回归测量，支持 `desktop`（1280×800）与 `phone`（390×844）视口，默认拦截对 `:13001` 及未授权目标的非 `GET` 写入请求并计数。

## 用法

```bash
node apps/web/scripts/walk.js \
  --steps steps.json \
  --base http://127.0.0.1:4173 \
  --viewport desktop \
  --out ./walk-out \
  [--storage-state auth.json] \
  [--allow-write]
```

## 步骤格式

`steps.json` 为步骤数组（或 `{ "steps": [...] }`），单步失败时继续执行后续步骤并在 `result.json` 中标记 `status: "fail"`：

| `type` | 参数 | 说明 |
|---|---|---|
| `goto` | `url`, `waitUntil?` | 跳转到相对或绝对 URL |
| `click` | `selector`, `text?`, `index?` | 点击匹配元素 |
| `fill` | `selector`, `value` | 填充输入框 |
| `press` | `key`, `selector?` | 按键 |
| `select` | `selector`, `value\|label\|index` | 选择 `<select>` 选项 |
| `hover` | `selector` | 悬停 |
| `scroll` | `selector?`, `x?`, `y?`, `toBottom?`, `intoView?` | 页面或容器滚动 |
| `waitFor` | `selector?`, `state?`, `text?`, `ms?` | 等待元素、文本或时长 |
| `measure` | `selector`, `styles?` | 测量 `boundingBox`、`computedStyle`、`visibleRatio`、`occluded` |
| `assertText` | `selector?`, `includes?`, `equals?`, `regex?` | 断言文本 |
| `assertVisible` | `selector`, `visible?` | 断言可见性 |
| `screenshot` | `name?`, `fullPage?` | 截图到 `--out` |
| `evaluate` | `expression` | 只读求值并记录返回值 |

每步可选 `allowWrite: true`（仅对非 `:13001` 的 mock 服务生效）。

## 3 个典型示例

### 1. 打开模型调用详情弹窗

```json
[
  { "type": "goto", "url": "/#/diag/task/platform-task-journey" },
  { "type": "waitFor", "text": "模型调用" },
  { "type": "click", "selector": "button", "text": "备用模型" },
  { "type": "waitFor", "selector": "[role='dialog']" },
  { "type": "assertVisible", "selector": "[role='dialog']" },
  { "type": "screenshot", "name": "model-call-dialog" }
]
```

### 2. 展开时区下拉并搜索

```json
[
  { "type": "goto", "url": "/#/c/character-1/life/diary" },
  { "type": "click", "selector": "button", "text": "整理日记" },
  { "type": "click", "selector": "[role='combobox']" },
  { "type": "fill", "selector": "input[placeholder*='搜索']", "value": "Beijing" },
  { "type": "assertText", "selector": "[role='listbox']", "includes": "北京" },
  { "type": "screenshot", "name": "diary-timezone-search" }
]
```

### 3. 滚到安静时段「生效日期」并测量

```json
[
  { "type": "goto", "url": "/#/settings?section=安静时段" },
  { "type": "scroll", "selector": ".replica-quiet-days-label", "intoView": true },
  { "type": "measure", "selector": ".replica-quiet-days-label", "styles": ["fontSize", "color", "lineHeight"] },
  { "type": "screenshot", "name": "quiet-hours-effective-days" }
]
```
