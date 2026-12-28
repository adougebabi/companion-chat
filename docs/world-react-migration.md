# 世界子页迁移交付清单

下表省略共同路径前缀 `/c/:charId/`。源码路径以 `apps/web/src` 为根。所有入口由 `approved-ui/feature-routes.mjs` 登记，进入 `react-app/pages/WorldPage.jsx` 读取当前角色的世界目录与快照。统一外壳位于 `react-app/views/WorldPage.jsx` 的 WorldRoute。下表组件路径相对 `react-app/`。

|批次|原路径|旧入口|当前组件|
|---|---|---|---|
|一|world/scene|v3-domain/world-details.js · renderScene|views/WorldPage.jsx · WorldContent|
|一|world/place/:placeId|v3-domain/world-details.js · renderPlace|views/WorldPage.jsx · WorldContent、PlaceRecords|
|一|world/events|v3-domain/world-events.js · renderRealWorldEvents|views/WorldPage.jsx · WorldTimeline|
|一|world/event/:evId|v3-domain/world-events.js · renderRealWorldEvent|views/WorldPage.jsx · WorldEventRecord|
|一|world/items|v3-domain/world-items.js · renderWorldItems|shared/WorldRuntimePanels.jsx · WorldItemsPanel|
|一|world/items/:itemId|v3-domain/world-items.js · renderWorldItem|shared/WorldRuntimePanels.jsx · WorldItemsPanel|
|二|world/settings|v3-domain/world-details.js · renderWorldSettings|shared/WorldRuntimePanels.jsx · WorldEventsPanel、shared/WorldAutomaticEvents.jsx|
|二|worlds/:worldId/edit|v3-domain/world-management.js · renderWorldEditor|shared/WorldFields.jsx · WorldEditFields|
|二|worlds/:worldId/place/new|v3-domain/world-management.js · renderPlaceEditor|shared/WorldFields.jsx · PlaceEditFields|
|二|worlds/:worldId/place/:placeId/edit|v3-domain/world-management.js · renderPlaceEditor|shared/WorldFields.jsx · PlaceEditFields|
|二|worlds/:worldId/place/:placeId/history|v3/proto/components/place-defaults.js · renderPlaceHistory|shared/WorldPlaceHistory.jsx|

第一批完成六个浏览入口后，第二批覆盖其余五个入口。移除表中的 world-management.js、world-events.js、world-items.js 和 place-defaults.js，另移除 v3/proto/components 下的 world-events.js、world-event-runtime.js 和 styles/v3-world-review.css。world-details.js 保留人物相关入口，v3/proto/components/world-items.js 只保留聊天草稿文案函数。

## 验证范围

使用现有前端假数据。直接打开各入口的回归在 demo-replica-world.test.mjs 中，五档视口检查在 world-routes.spec.ts 中。浏览器验收尚未完成。旧版中直接调用字符串渲染函数的测试仍需改用 React 挂载方式。场景图片请求进入媒体生成页，地点安排取角色已有的日程资料，需进一步核对原入口的场景传参和日程覆盖范围。
