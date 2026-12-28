import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "./support/module-server.mjs";
import { fileURLToPath } from "node:url";
import { act, installDOM, mountReact } from "./helpers/react-dom.mjs";
import { worldFixture } from "./fixtures/world-fixture.mjs";
import {
  placeDraft,
  placeWrite,
  worldDraft,
  worldWrite,
  rebasePlaceDraft,
  rebaseWorldDraft,
} from "../src/approved-ui/world-fields.mjs";
const env = installDOM(),
  vite = await createServer({
    root: fileURLToPath(new URL("../", import.meta.url)),
    appType: "custom",
    logLevel: "silent",
    server: { middlewareMode: true },
  });
const { createWorkspace } = await vite.ssrLoadModule(
    "/src/state/workspace.mjs",
  ),
  store = await vite.ssrLoadModule("/src/v3/proto/store.js"),
  { default: World } = await vite.ssrLoadModule(
    "/src/react-app/pages/WorldPage.jsx",
  );
test.after(async () => {
  await new Promise((r) => setTimeout(r, 20));
  await vite.close();
  env.restore();
});
test('D12 world events show automatic world-only generation and task records without manual templates or life events', async () => {
  const reads = [];
  const api = worldFixture({ owner: 'world-owner', projectionReads: true, diagnostics: (kind, query) => {
    reads.push({ kind, ...query });
    const world = query.worldId;
    return kind === 'workflow-intents' ? { items: [{ ref: 'clock', data: { intent_id: 'world_event_generation:' + world, intent_type: 'world.events.generate', payload: { world_id: world }, status: 'waiting', last_cycle_status: 'no_event', next_cycle_at: '2026-11-02T09:00:00Z' } }], next_cursor: '' } : {
      items: query.cursor ? [{ ref: 'old-no-event', data: { world_id: world, slot_at: '2026-11-02T07:00:00Z', status: 'no_event' } }] : [{ ref: 'generated/market', data: { world_id: world, title: '晚间市集', slot_at: '2026-11-02T08:00:00Z', status: 'admitted', execution: { status: 'applied' } } }], next_cursor: query.cursor ? '' : 'opaque/+?world-history',
    };
  } });
  api.state('A').templates = [];
  const f = await fixture({ api });
  try {
    await enter(f); await tab(f.v, '世界事件');
    assert.match(f.v.host.textContent, /这个世界还没有事件模板/);
    assert.match(f.v.host.textContent, /尚未读到实际生活事件/);
    const auto = f.v.host.querySelector('[aria-label="自动世界事件"]');
    await f.v.click(button(auto, '自动事件与运行记录'));
    assert.match(auto.textContent, /世界事件时钟/); assert.match(auto.textContent, /晚间市集/);
    assert.match(auto.textContent, /已通过审核/); assert.match(auto.textContent, /执行结果：已应用/);
    assert.ok(auto.querySelector('[data-slot=badge]'));
    await f.v.click(button(auto, '加载更多自动事件'));
    assert.equal(reads.at(-1).cursor, 'opaque/+?world-history'); assert.match(auto.textContent, /本小时无事件/);
    assert.equal(button(auto, '查看生成任务'),undefined);
    assert.equal(new URLSearchParams(location.hash.split('?')[1]).get('taskId'),null);
    assert.equal(button(auto, '查看生成与审核记录'),undefined);
    assert.doesNotMatch(location.hash,/#\/diag/);
    assert.equal(f.writes().length, 0);
    assert.ok(reads.every(row => row.worldId === 'A-world-one' && !row.fluctlightId));
  } finally { location.hash = ''; await f.dispose(); }
});
test('D12 browsing another world reads that world automatic events without binding or changing the character', async () => {
  const reads=[];
  const api=worldFixture({owner:'world-owner',projectionReads:true,diagnostics:(kind,options)=>{reads.push({kind,...options});return {items:kind==='world-event-generations'?[{ref:'other-world-record',data:{world_id:options.worldId,title:'森林降雨',status:'admitted',slot_at:'2026-11-02T08:00:00Z'}}]:[],next_cursor:''};}});
  const f=await fixture({api});
  try{
    await enter(f,'远山森林');await tab(f.v,'世界事件');
    await f.v.click(button(f.v.host.querySelector('[aria-label="自动世界事件"]'), '自动事件与运行记录'));
    assert.match(f.v.host.textContent,/森林降雨/);assert.match(f.v.host.textContent,/事件列表随当前运行世界读取/);
    assert.ok(reads.length>=2);assert.ok(reads.every(r=>r.worldId==='A-world-one-other'));
    assert.equal(f.s.binding.world_id,'A-world-one');assert.equal(f.writes().length,0);
  }finally{await f.dispose();}
});
const button = (root, text) =>
  [...root.querySelectorAll("button")].find(
    (n) => n.textContent.trim() === text,
  );
const dialog = () => [...document.querySelectorAll('[role="dialog"]')].at(-1);
async function tab(v, text) {
  await act(async () =>
    [...v.host.querySelectorAll('[role="tab"]')]
      .find((n) => n.textContent.trim().startsWith(text))
      .dispatchEvent(
        new window.MouseEvent("mousedown", {
          bubbles: true,
          button: 0,
          ctrlKey: false,
        }),
      ),
  );
  await v.flush();
}
async function fixture({
  route,
  scenario = "normal",
  api,
  retainStorage = false,
  intercept,
} = {}) {
  if (!retainStorage) sessionStorage.clear();
  api ||= worldFixture({ owner: "world-owner", scenario,projectionReads:true });
  const w = createWorkspace();
  store.replaceSnapshot({
    ...store.get(),
    session: { actorId: "world-owner" },
    characters: { A: { id: "A", name: "林青", status: "active" } },
    ui: { charId: "A" },
  });
  w.client.fetcher = async (input, init = {}) => {
    const url = new URL(input, "http://world.test"),
      method = init.method || "GET",
      body = init.body ? JSON.parse(init.body) : {};
    await intercept?.({ url, method, body, api });
    let result;
    const handled = await api.handler({
      url,
      path: url.pathname,
      method,
      body,
      json: (_res, value, status = 200) =>
        (result = new Response(JSON.stringify(value), {
          status,
          headers: { "content-type": "application/json" },
        })),
    });
    assert.ok(handled, "Unhandled " + method + " " + url.pathname);
    return result;
  };
  const v = await mountReact(vite, World, { workspace: w, props: {route} });
  return {
    w,
    v,
    api,
    s: api.state("A"),
    writes: () => api.calls.filter((c) => c.method !== "GET"),
    async dispose() {
      await v.dispose();
      w.dispose();
      await new Promise((r) => setTimeout(r, 10));
    },
  };
}
async function enter(f, name = "温和魔法世界") {
  await f.v.click(
    [...f.v.host.querySelectorAll("button")].find(
      (n) => n.getAttribute("aria-label") === "进入世界 " + name,
    ),
  );
}
async function openPlace(f) {
  await enter(f);
  await f.v.click(button(f.v.host, "查看与编辑"));
}
test('place cards show only scoped current or clearly labelled planned positions', async () => {
  const api = worldFixture({ owner: 'world-owner', projectionReads: true }), s = api.state('A');
  s.context = {world_id:'A-world-one',place_id:'A-room',source:'schedule',authority_status:'accepted',expires_at:'2999-01-01T00:00:00Z'};
  s.npcs = [
    {id:'actual',world_id:'A-world-one',name:'书店店主',status:'active',enabled:true,current_presence:{place_id:'A-shop',status:'active',start_at:'2020-01-01T00:00:00Z',end_at:'2999-01-01T00:00:00Z'},planned_position:{place_id:'A-room',window_end:'2999-01-01T00:00:00Z'}},
    {id:'planned',world_id:'A-world-one',name:'访客',status:'active',enabled:true,planned_position:{place_id:'A-room',window_end:'2999-01-01T00:00:00Z'}},
    {id:'disabled',world_id:'A-world-one',name:'停用人物',status:'active',enabled:false,planned_position:{place_id:'A-room',window_end:'2999-01-01T00:00:00Z'}}
  ];
  const f = await fixture({api});
  try {
    await enter(f);
    const cards=[...f.v.host.querySelectorAll('.r-place-card')], room=cards.find(card=>card.textContent.includes('她的房间')), shop=cards.find(card=>card.textContent.includes('迟山书店'));
    assert.match(room.textContent,/按日程/);assert.match(room.textContent,/访客.*预计位置/);assert.doesNotMatch(room.textContent,/书店店主|停用人物/);
    assert.match(shop.textContent,/书店店主.*当前记录/);assert.equal(f.writes().length,0);
    await f.v.click(button(f.v.host,'全部世界'));await enter(f,'远山森林');
    assert.doesNotMatch(f.v.host.textContent,/访客|书店店主|按日程/);
  } finally { await f.dispose(); }
});
test('a location description without a stable place explains the missing association', async () => {
  const api=worldFixture({owner:'world-owner',projectionReads:true});
  api.state('A').context={world_id:'A-world-one',source:'schedule',authority_status:'accepted',location:'迟山书店'};
  const f=await fixture({api});
  try {
    await enter(f);
    assert.match(f.v.host.textContent,/写着“迟山书店”，但尚未关联到世界中的具体地点/);
    assert.ok(button(f.v.host,'查看日程'));
    assert.ok([...f.v.host.querySelectorAll('.r-place-residents')].every(row=>!row.textContent.includes('按日程')));
    assert.equal(f.writes().length,0);
  } finally { await f.dispose(); }
});
test('same-name worlds have stable distinct entity covers, including their detail cover', async () => {
  const api = worldFixture({ owner: 'world-owner', projectionReads: true });
  const s = api.state('A');
  s.worlds[1].name = s.worlds[0].name;
  s.worlds[1].flavor = s.worlds[0].flavor;
  s.worlds.push({ ...s.worlds[1], id: 'third-daily-world' });
  const f = await fixture({ api });
  try {
    const seeds = [...f.v.host.querySelectorAll('.r-world-image svg[data-artwork-seed]')].map(node => node.dataset.artworkSeed);
    assert.equal(seeds.length, 3);
    assert.equal(new Set(seeds).size, 3);
    const skies = [...f.v.host.querySelectorAll('.r-world-image svg[data-artwork-seed] > path:first-child')].map(node => node.getAttribute('fill'));
    assert.equal(new Set(skies).size, 3);
    await f.v.click(f.v.host.querySelector('.r-world-image'));
    assert.equal(f.v.host.querySelector('.r-world-hero svg').dataset.artworkSeed, seeds[0]);
    assert.equal(f.writes().length, 0);
  } finally { await f.dispose(); }
});
test('world-only applied rain stays visible and opens its own detail without becoming a character life event', async () => {
  const api = worldFixture({ owner: 'world-owner', projectionReads: true });
  api.state('A').events = [{ id: 'ambient-rain', title: 'FT-午后阵雨', fluctlight_id: null, world_id: 'A-world-one', record_kind: 'world_event_execution', context_scope: 'ambient', source: 'world_execution', status: 'applied', life_write: false, start_at: '2026-11-02T08:00:00Z', impacts: [] }];
  const f = await fixture({ api });
  try {
    await enter(f); await tab(f.v, '世界事件');
    const row = f.v.host.querySelector('.r-event-record');
    assert.match(row.textContent, /FT-午后阵雨/);
    assert.match(row.textContent, /世界环境事件/);
    assert.doesNotMatch(f.v.host.textContent, /世界生活事件范围不匹配/);
    await f.v.click(row);
    assert.match(dialog().textContent, /FT-午后阵雨/);
    assert.doesNotMatch(dialog().textContent, /生活事件范围不匹配/);
    assert.equal(f.writes().length, 0);
  } finally { await f.dispose(); }
});
test('foreign character or world events still fail the world page read fence', async () => {
  for (const foreign of [{ fluctlight_id: 'B', world_id: 'A-world-one' }, { fluctlight_id: null, world_id: 'foreign-world', record_kind: 'world_event_execution', context_scope: 'ambient', source: 'world_execution', status: 'applied', life_write: false }]) {
    const api = worldFixture({ owner: 'world-owner', projectionReads: true });
    const originalHandler = api.handler;
    api.handler = async request => {
      if (request.path === '/api/fluctlights/A/world/events') {
        request.json(request.res, { world_id: 'A-world-one', items: [{ id: 'foreign-event', title: 'PRIVATE_EVENT_MUST_NOT_RENDER', ...foreign }], next_cursor: '' });
        return true;
      }
      return originalHandler(request);
    };
    const f = await fixture({ api });
    try {
      await enter(f); await tab(f.v, '世界事件');
      assert.match(f.v.host.textContent, /世界生活事件范围不匹配/);
      assert.equal(f.v.host.querySelector('.r-event-record'), null);
      assert.doesNotMatch(f.v.host.textContent, /PRIVATE_EVENT_MUST_NOT_RENDER/);
      assert.equal(f.writes().length, 0);
    } finally { await f.dispose(); }
  }
});
test("world browse/search/back keeps the original filter and inactive catalog tabs cannot switch worlds or read active-world objects", async () => {
  const f = await fixture();
  try {
    await f.v.input(
      f.v.host.querySelector('[aria-label="搜索世界名称或类型"]'),
      "远山",
    );
    await enter(f, "远山森林");
    await tab(f.v, "物品目录");
    assert.match(f.v.host.textContent, /物品目录随当前运行世界读取/);
    assert.equal(
      f.api.calls.some((c) => c.path.endsWith("/world/items")),
      false,
    );
    await tab(f.v, "世界事件");
    assert.match(f.v.host.textContent, /事件列表随当前运行世界读取/);
    assert.equal(f.writes().length, 0);
    assert.equal(f.s.binding.revision, 4);
    await f.v.click(button(f.v.host, "全部世界"));
    assert.equal(
      f.v.host.querySelector('[aria-label="搜索世界名称或类型"]').value,
      "远山",
    );
    await f.v.input(
      f.v.host.querySelector('[aria-label="搜索世界名称或类型"]'),
      "完全没有",
    );
    assert.match(f.v.host.textContent, /没有找到匹配的世界/);
  } finally {
    await f.dispose();
  }
});
test("world create cancellation never writes and an accepted create does not bind or move the character", async () => {
  const f = await fixture();
  try {
    await f.v.click(button(f.v.host, "新建世界"));
    await f.v.input(
      dialog().querySelector('[aria-label="世界名称"]'),
      "取消的世界",
    );
    await f.v.click(button(dialog(), "取消"));
    assert.equal(f.writes().length, 0);
    await f.v.click(button(f.v.host, "新建世界"));
    await f.v.input(
      dialog().querySelector('[aria-label="世界名称"]'),
      "新增的海岸",
    );
    await f.v.input(
      dialog().querySelector('[aria-label="世界背景"]'),
      "平静海岸边的生活。",
    );
    await f.v.click(button(dialog(), "保存世界"));
    assert.equal(f.writes().length, 1);
    assert.equal(f.s.worlds.at(-1).name, "新增的海岸");
    assert.equal(f.s.binding.revision, 4);
    assert.equal(f.s.context.context_revision, "unchanged-context");
    assert.equal(dialog(), undefined);
    assert.match(f.v.host.textContent, /新增的海岸/);
  } finally {
    await f.dispose();
  }
});
test('world selection readback retries the current projection with GET only after a confirmed binding write',async()=>{
 let fail=true;
 const f=await fixture({intercept:async({url,api})=>{if(fail&&url.pathname==='/api/fluctlights/A/detail'&&api.calls.some(c=>c.method==='PUT'&&c.path.endsWith('/world/active'))){throw Error('已切换世界，当前资料首次读取失败');}}});
 try{await enter(f,'远山森林');await f.v.click(button(f.v.host,'切换到此世界'));await f.v.click(button(dialog(),'切换世界'));assert.ok(button(dialog(),'只读恢复页面结果'));assert.equal(f.writes().length,1);fail=false;await f.v.click(button(dialog(),'只读恢复页面结果'));assert.equal(f.writes().length,1);assert.equal(f.w.current.value.world,'远山森林');assert.equal(f.s.context.context_revision,'unchanged-context');}finally{await f.dispose();}
});
test("place edit preserves immutable name/category and omits unchanged nested arrays while reading the actual revision back", async () => {
  const f = await fixture();
  try {
    await openPlace(f);
    const original = structuredClone(f.s.places[0]);
    assert.equal(
      dialog().querySelector('[aria-label="正式名称"]').readOnly,
      true,
    );
    assert.equal(
      dialog().querySelector('[aria-label="所属场地"]').disabled,
      true,
    );
    await f.v.input(
      dialog().querySelector('[aria-label="别名"]'),
      "安静的小房间",
    );
    await f.v.click(button(dialog(), "保存地点"));
    const sent = f.writes().at(-1).body;
    assert.equal(sent.expectedRevision, 1);
    assert.equal(sent.name, "卧室");
    assert.equal(sent.alias, "安静的小房间");
    for (const key of [
      "furniture",
      "connections",
      "roomItems",
      "connectionPlaceIds",
      "parentPlaceId",
    ])
      assert.equal(key in sent, false, key + " must remain untouched");
    assert.deepEqual(f.s.places[0].furniture, original.furniture);
    assert.deepEqual(f.s.places[0].connections, original.connections);
    assert.equal(f.s.places[0].revision, 2);
    assert.match(f.v.host.textContent, /安静的小房间/);
  } finally {
    await f.dispose();
  }
});
test("world field builders preserve unknown nested data and only explicitly changed collections enter the wire payload", () => {
  const api = worldFixture(),
    s = api.state("A"),
    p = s.places[0],
    world = s.worlds[0];
  const d = placeDraft(p, world);
  d.alias = "只改别名";
  assert.equal("furniture" in placeWrite(d).body, false);
  d.furniture = '[{"customKey":{"exactName":"保留正文"}}]';
  assert.deepEqual(placeWrite(d).body.furniture, [
    { customKey: { exactName: "保留正文" } },
  ]);
  const wd = worldDraft(world);
  wd.name = "改名";
  assert.equal("itemPool" in worldWrite(wd).body, false);
  assert.throws(
    () => placeWrite({ ...d, name: "不能改正式名称" }),
    /正式名称固定/,
  );
  assert.throws(
    () => placeWrite({ ...d, category: "shops" }),
    /已有场地分类固定/,
  );
  assert.throws(
    () => placeWrite({ ...d, furniture: "[格式错误" }),
    /JSON数组格式无效/,
  );
});
test("a lost world-create receipt resumes the same body and key after remount; newer input updates the acknowledged world instead of creating another", async () => {
  const first = await fixture({ scenario: "unknown" });
  await first.v.click(button(first.v.host, "新建世界"));
  await first.v.input(
    dialog().querySelector('[aria-label="世界名称"]'),
    "原创建 A",
  );
  await first.v.click(button(dialog(), "保存世界"));
  await first.v.input(
    dialog().querySelector('[aria-label="世界名称"]'),
    "后续草稿 B",
  );
  const api = first.api,
    original = first.writes()[0];
  await first.dispose();
  const next = await fixture({ api, retainStorage: true });
  try {
    await next.v.click(button(next.v.host, "继续核对世界创建"));
    assert.equal(
      dialog().querySelector('[aria-label="世界名称"]').value,
      "后续草稿 B",
    );
    await next.v.click(button(dialog(), "核对或重试原提交"));
    assert.deepEqual(next.writes()[1].body, original.body);
    assert.equal(next.s.worlds.length, 3);
    assert.equal(
      dialog().querySelector('[aria-label="世界名称"]').value,
      "后续草稿 B",
    );
    await next.v.click(button(dialog(), "同步资料，保留输入"));
    await next.v.click(button(dialog(), "已核对，采用最新基线"));
    await next.v.click(button(dialog(), "保存世界"));
    assert.equal(next.s.worlds.length, 3);
    assert.equal(next.s.worlds.at(-1).name, "后续草稿 B");
    assert.equal(next.writes().at(-1).method, "PUT");
    assert.equal(next.s.binding.revision, 4);
  } finally {
    await next.dispose();
  }
});
test("world readback failure retains the accepted result and recovery sends no additional mutation", async () => {
  const f = await fixture({ scenario: "readback-failure" });
  try {
    await enter(f);
    await f.v.click(button(f.v.host, "编辑世界"));
    await f.v.input(
      dialog().querySelector('[aria-label="世界名称"]'),
      "世界已保存",
    );
    await f.v.click(button(dialog(), "保存世界"));
    assert.equal(f.writes().length, 1);
    assert.match(dialog().textContent, /原操作已有回执/);
    await f.v.click(button(dialog(), "只读恢复页面结果"));
    assert.equal(f.writes().length, 1);
    assert.equal(dialog(), undefined);
    assert.match(f.v.host.textContent, /世界已保存/);
  } finally {
    await f.dispose();
  }
});
test("world binding uses its own revision and preserves the existing life context", async () => {
  const f = await fixture();
  try {
    await enter(f, "远山森林");
    await f.v.click(button(f.v.host, "切换到此世界"));
    await f.v.click(button(dialog(), "切换世界"));
    assert.equal(f.writes()[0].body.expectedRevision, 4);
    assert.equal(f.s.binding.revision, 5);
    assert.equal(f.s.worlds[1].revision, 7);
    assert.equal(f.s.context.context_revision, "unchanged-context");
    assert.equal(f.w.current.value.world,"远山森林");
    assert.equal(f.w.current.value.location,"原有生活位置");
    assert.ok(f.api.calls.some(c=>c.method==='GET'&&c.path==='/api/fluctlights/A/detail'));
    assert.match(f.v.host.textContent, /世界绑定已读回/);
  } finally {
    await f.dispose();
  }
});
test("unread world catalog remains unknown; failure retries a read and an empty catalog stays empty", async () => {
  let release;
  const gate = new Promise((r) => (release = r));
  let first = true;
  const f = await fixture({
    intercept: async ({ url }) => {
      if (first && url.pathname.endsWith("/world/catalog")) {
        first = false;
        await gate;
      }
    },
  });
  try {
    assert.match(f.v.host.textContent, /正在读取世界与地点/);
    assert.doesNotMatch(f.v.host.textContent, /还没有建立生活世界/);
    release();
    await f.v.flush();
    assert.match(f.v.host.textContent, /温和魔法世界/);
  } finally {
    release();
    await f.dispose();
  }
  const bad = await fixture({ scenario: "failure" });
  try {
    assert.ok(button(bad.v.host, "重新读取世界目录"));
    await bad.v.click(button(bad.v.host, "重新读取世界目录"));
    assert.match(bad.v.host.textContent, /温和魔法世界/);
    assert.equal(bad.writes().length, 0);
  } finally {
    await bad.dispose();
  }
  const empty = await fixture({ scenario: "empty" });
  try {
    assert.match(empty.v.host.textContent, /还没有建立生活世界/);
    assert.equal(empty.s.worlds.length, 0);
  } finally {
    await empty.dispose();
  }
});
test("item configuration uses the catalog item revision without creating inventory, and a request preserves existing chat draft without sending", async () => {
  const f = await fixture();
  try {
    await enter(f);
    await tab(f.v, "物品目录");
    await f.v.click(button(f.v.host, "详情"));
    await f.v.click(button(dialog(), "配置取得范围"));
    await f.v.click(dialog().querySelector('[role="switch"]'));
    await f.v.click(button(dialog(), "保存取得范围"));
    assert.equal(f.writes().length, 1);
    assert.equal(f.writes()[0].body.expectedRevision, 3);
    assert.equal(f.s.items[0].available, false);
    assert.equal(f.s.items[0].revision, 4);
    assert.equal(
      f.writes().some((c) => c.path.includes("inventory")),
      false,
    );
    assert.equal(button(dialog(), "向角色提出请求").disabled, true);
    await f.v.click(button(dialog(), "配置取得范围"));
    await f.v.click(dialog().querySelector('[role="switch"]'));
    await f.v.click(button(dialog(), "保存取得范围"));
    const key = "fluctlight:approved-chat-draft:" + f.w.currentScope();
    sessionStorage.setItem(key, "原来的未发送输入");
    await f.v.click(button(dialog(), "向角色提出请求"));
    assert.match(sessionStorage.getItem(key), /^原来的未发送输入\n\n/);
    assert.match(sessionStorage.getItem(key), /A-world-item/);
    assert.equal(f.writes().length, 2);
    assert.match(location.hash, /chat/);
  } finally {
    await f.dispose();
  }
});
test("world events distinguish admitted queued execution from applied results; failed execution retries its original run with two revisions", async () => {
  const f = await fixture();
  try {
    await enter(f);
    await tab(f.v, "世界事件");
    await f.v.click(button(f.v.host, "详情"));
    assert.match(dialog().textContent,/安排.*每周五19:30/);
    assert.match(dialog().textContent,/地点.*未指定地点/);
    assert.match(dialog().textContent,/运行次数.*已读取 0 次/);
    await f.v.click(button(dialog(), "请求触发一次"));
    await f.v.input(
      dialog().querySelector('[aria-label="世界事件操作说明"]'),
      "安排一次实际夜读",
    );
    await f.v.click(button(dialog(), "请求触发一次"));
    assert.equal(f.writes()[0].body.expectedRevision, 6);
    assert.equal(f.s.runs.length, 1);
    assert.match(dialog().textContent, /等待执行/);
    assert.doesNotMatch(dialog().textContent, /已应用/);
    const original = f.s.runs[0];
    original.status = "failed";
    original.revision = 4;
    original.error_code = "fixture_worker_failed";
    await f.v.click(button(dialog(), "刷新事件与执行"));
    await f.v.click(button(dialog(), "恢复这次失败执行"));
    await f.v.input(
      dialog().querySelector('[aria-label="世界事件操作说明"]'),
      "恢复原执行窗口",
    );
    await f.v.click(button(dialog(), "恢复这次失败执行"));
    assert.equal(f.s.runs.length, 1);
    const retry = f.writes().at(-1);
    assert.match(retry.path, new RegExp(original.id + "/retry$"));
    assert.equal(retry.body.expectedRevision, 6);
    assert.equal(retry.body.expectedRunRevision, 4);
    assert.equal(f.s.runs[0].status, "queued");
    assert.equal(f.s.runs[0].revision, 5);
  } finally {
    await f.dispose();
  }
});
test("place historical default restoration uses both versions and preserves spatial references", async () => {
  const f = await fixture();
  try {
    await openPlace(f);
    await f.v.input(
      dialog().querySelector('[aria-label="别名"]'),
      "需要恢复的别名",
    );
    await f.v.click(button(dialog(), "保存地点"));
    const p = f.s.places[0];
    p.connection_place_ids = [f.s.places[1].id];
    await f.v.click(button(f.v.host, "修订记录"));
    assert.match(dialog().textContent, /更新地点字段/);
    await f.v.click(button(dialog(), "恢复默认字段"));
    await f.v.input(
      dialog().querySelector('[aria-label="地点基准操作说明"]'),
      "恢复最初的字段，不改动空间引用",
    );
    await f.v.click(button(dialog(), "确认恢复默认字段"));
    const sent = f.writes().at(-1).body;
    assert.equal(sent.expectedRevision, 2);
    assert.equal(sent.expectedDefaultRevision, 1);
    assert.equal(sent.operation, "restore");
    assert.equal(p.alias, "她的房间");
    assert.equal(p.revision, 3);
    assert.deepEqual(p.connection_place_ids, [f.s.places[1].id]);
  } finally {
    await f.dispose();
  }
});
test("reviewing a newer baseline refreshes untouched nested fields while retaining the user's actual edits", () => {
  const s = worldFixture().state("A"),
    p = s.places[0],
    world = s.worlds[0],
    d = placeDraft(p, world),
    wd = worldDraft(world);
  d.alias = "自己的编辑";
  wd.name = "自己的世界名";
  const latestPlace = {
    ...structuredClone(p),
    revision: 2,
    furniture: [{ newExtension: { stillCamelCase: "另一会话的新值" } }],
    room_items: [{ ownerDefined: "新物品" }],
  };
  const rebased = rebasePlaceDraft(d, latestPlace),
    body = placeWrite(rebased).body;
  assert.equal(rebased.alias, "自己的编辑");
  assert.equal(body.expectedRevision, 2);
  assert.equal("furniture" in body, false);
  assert.equal("roomItems" in body, false);
  assert.equal(
    rebased.furniture,
    JSON.stringify(latestPlace.furniture, null, 2),
  );
  const latestWorld = {
    ...structuredClone(world),
    revision: 3,
    item_pool: [{ newPool: { exactKey: "新池" } }],
  };
  const worldRebased = rebaseWorldDraft(wd, latestWorld);
  assert.equal(worldRebased.name, "自己的世界名");
  assert.equal("itemPool" in worldWrite(worldRebased).body, false);
});
test("category conflict review preserves the externally updated world name rather than renaming it back", async () => {
  let conflictOnce = true;
  const f = await fixture({
    intercept: async ({ url, method, api }) => {
      if (
        conflictOnce &&
        method === "PUT" &&
        url.pathname.endsWith("/world/catalog/A-world-one")
      ) {
        conflictOnce = false;
        const world = api.state("A").worlds[0];
        world.name = "另一会话的新名字";
        world.revision++;
      }
    },
  });
  try {
    await enter(f);
    await f.v.click(button(f.v.host, "添加分类"));
    await f.v.input(
      dialog().querySelector('[aria-label="分类名称"]'),
      "河岸街区",
    );
    await f.v.click(button(dialog(), "添加分类"));
    await f.v.click(button(dialog(), "同步资料，保留输入"));
    await f.v.click(button(dialog(), "已核对，采用最新基线"));
    await f.v.click(button(dialog(), "添加分类"));
    assert.equal(f.s.worlds[0].name, "另一会话的新名字");
    assert.equal(f.writes().at(-1).body.name, "另一会话的新名字");
    assert.equal(f.writes().at(-1).body.expectedRevision, 3);
    assert.equal(f.s.worlds[0].venue_categories.at(-1).name, "河岸街区");
  } finally {
    await f.dispose();
  }
});
test("recovering an unknown place create records the saved immutable identity and retains later editable fields and unapplied identity input", async () => {
  const f = await fixture({ scenario: "unknown" });
  try {
    await enter(f);
    await f.v.click(button(f.v.host, "添加地点"));
    await f.v.input(
      dialog().querySelector('[aria-label="正式名称"]'),
      "原地点 A",
    );
    await f.v.click(button(dialog(), "保存地点"));
    await f.v.input(
      dialog().querySelector('[aria-label="正式名称"]'),
      "未应用的新名字 B",
    );
    await f.v.input(
      dialog().querySelector('[aria-label="别名"]'),
      "保留的后续别名",
    );
    await f.v.click(button(dialog(), "核对或重试原提交"));
    assert.equal(f.s.places.length, 3);
    assert.equal(
      dialog().querySelector('[aria-label="正式名称"]').value,
      "原地点 A",
    );
    assert.equal(
      dialog().querySelector('[aria-label="正式名称"]').readOnly,
      true,
    );
    assert.match(dialog().textContent, /未应用的新名字 B/);
    assert.equal(
      dialog().querySelector('[aria-label="别名"]').value,
      "保留的后续别名",
    );
    await f.v.click(button(dialog(), "同步资料，保留输入"));
    await f.v.click(button(dialog(), "已核对，采用最新基线"));
    await f.v.click(button(dialog(), "保存地点"));
    assert.equal(f.s.places.length, 3);
    assert.equal(f.s.places.at(-1).name, "原地点 A");
    assert.equal(f.s.places.at(-1).alias, "保留的后续别名");
    assert.equal(f.s.places.at(-1).revision, 2);
    assert.equal(f.writes().at(-1).method, "PUT");
  } finally {
    await f.dispose();
  }
});
test("remounted event-toggle readback checks the originally executed target rather than the newly opened opposite action", async () => {
  let fail = true;
  const first = await fixture({
    intercept: async ({ url, method, api }) => {
      if (
        fail &&
        method === "GET" &&
        url.pathname.endsWith("/world/templates/A-template") &&
        api.calls.some(
          (c) =>
            c.method === "PUT" &&
            c.path.endsWith("/world/templates/A-template"),
        )
      )
        throw Error("切换后读取断网");
    },
  });
  await enter(first);
  await tab(first.v, "世界事件");
  await first.v.click(first.v.host.querySelector('[role="switch"]'));
  await first.v.input(
    dialog().querySelector('[aria-label="世界事件操作说明"]'),
    "暂停真实模板",
  );
  await first.v.click(button(dialog(), "暂停事件"));
  assert.match(dialog().textContent, /原操作已有回执/);
  assert.equal(first.s.templates[0].enabled, false);
  const api = first.api;
  await first.dispose();
  fail = false;
  const next = await fixture({ api, retainStorage: true });
  try {
    await enter(next);
    await tab(next.v, "世界事件");
    await next.v.click(next.v.host.querySelector('[role="switch"]'));
    assert.ok(button(dialog(), "只读恢复页面结果"));
    await next.v.click(button(dialog(), "只读恢复页面结果"));
    assert.equal(dialog(), undefined);
    assert.equal(next.s.templates[0].enabled, false);
    assert.equal(next.writes().length, 1);
  } finally {
    await next.dispose();
  }
});

test("applied definition preview and capture stay distinct from current saved fields; only explicit restore changes the place", async () => {
  const f = await fixture({ scenario: "expansion-normal" });
  try {
    await enter(f);
    await f.v.click(button(f.v.host, "修订记录"));
    await f.v.click(button(dialog(), "预览已应用定义"));
    assert.match(dialog().textContent, /地点基准/);
    assert.match(dialog().textContent, /出错了，未能读取地点基准/);
    assert.ok(button(dialog(), "重试"));
    assert.equal(button(dialog(), "明确保存此恢复基准"), undefined, "missing definition cannot be captured");
    await f.v.click(button(dialog(), "关闭"));
    const shop = f.s.places[1], before = structuredClone(shop);
    await f.v.click(button([...f.v.host.querySelectorAll(".r-place-card")].find(n => n.textContent.includes(shop.name)), "修订记录"));
    await f.v.click(button(dialog(), "预览当前已保存字段"));
    assert.equal(button(dialog(), "明确保存此恢复基准").disabled, false);
    await f.v.click(button(dialog(), "预览已应用定义"));
    assert.match(dialog().textContent, /已应用定义中的书店/);
    assert.match(dialog().textContent, /定义中的暖黄灯光/);
    assert.equal(f.writes().length, 0);
    await f.v.click(button(dialog(), "明确保存此恢复基准"));
    await f.v.input(dialog().querySelector('[aria-label="地点基准操作说明"]'), "明确冻结已应用版本，暂不修改当前地点");
    await f.v.click(button(dialog(), "确认保存恢复基准"));
    assert.deepEqual(shop, before);
    assert.equal(f.s.defaults.get(shop.id).source_kind, "published_definition");
    assert.equal(f.s.defaults.get(shop.id).source_version, "v1");
    assert.equal(f.writes()[0].body.source, "current_definition");
    assert.equal(f.writes()[0].body.expectedDefaultRevision, 1);
    await f.v.click(button(dialog(), "已记录的恢复基准"));
    await f.v.click(button(dialog(), "恢复默认字段"));
    await f.v.input(dialog().querySelector('[aria-label="地点基准操作说明"]'), "明确恢复刚冻结的定义字段");
    await f.v.click(button(dialog(), "确认恢复默认字段"));
    assert.equal(shop.desc, "已应用定义中的书店：木窗、长桌与旧书架。");
    assert.equal(shop.name, before.name);
    assert.deepEqual(shop.connection_place_ids, before.connection_place_ids);
    assert.deepEqual(shop.furniture, [{ name: "旧书架", customKey: { exactValue: "保留定义扩展" } }]);
    assert.equal(f.writes()[1].body.expectedDefaultRevision, 2);
    assert.equal(f.writes()[1].body.expectedRevision, 1);
    assert.equal(f.s.context.context_revision, "unchanged-context");
  } finally { await f.dispose(); }
});

for (const scenario of ["expansion-unknown", "expansion-readback-failure"]) {
  test("definition capture " + scenario + " preserves original command and recovers confirmed baseline", async () => {
    const f = await fixture({ scenario });
    try {
      await enter(f);
      const card = [...f.v.host.querySelectorAll(".r-place-card")].find(n => n.textContent.includes("迟山书店"));
      await f.v.click(button(card, "修订记录"));
      await f.v.click(button(dialog(), "预览已应用定义"));
      await f.v.click(button(dialog(), "明确保存此恢复基准"));
      await f.v.input(dialog().querySelector('[aria-label="地点基准操作说明"]'), "冻结原定义版本");
      await f.v.click(button(dialog(), "确认保存恢复基准"));
      const original = f.writes()[0];
      assert.equal(f.s.defaults.get(f.s.places[1].id).revision, 2);
      await f.v.click(button(dialog(), scenario.endsWith("unknown") ? "核对或重试原提交" : "只读恢复页面结果"));
      if (scenario.endsWith("unknown")) {
        assert.equal(f.writes().length, 2);
        assert.deepEqual(f.writes()[1], original);
      } else assert.equal(f.writes().length, 1);
      assert.equal(f.s.defaults.get(f.s.places[1].id).revision, 2);
      assert.equal(f.s.places[1].revision, 1);
      assert.ok(button(dialog(), "已记录的恢复基准"));
    } finally { await f.dispose(); }
  });
}

for (const scenario of ["expansion-unknown", "expansion-readback-failure"]) {
test("failed run " + scenario + " recovery preserves original execution", async () => {
  const f = await fixture({ scenario });
  try {
    await enter(f); await tab(f.v, "世界事件");
    await f.v.click(button(f.v.host, "详情"));
    assert.match(dialog().textContent, /执行失败/);
    await f.v.click(button(dialog(), "恢复这次失败执行"));
    await f.v.input(dialog().querySelector('[aria-label="世界事件操作说明"]'), "重试原失败执行");
    await f.v.click(button(dialog(), "恢复这次失败执行"));
    const original = f.writes()[0];
    assert.match(original.path, /A-failed-run\/retry$/);
    await f.v.click(button(dialog(), scenario.endsWith("unknown") ? "核对或重试原提交" : "只读恢复页面结果"));
    if (scenario.endsWith("unknown")) assert.deepEqual(f.writes()[1], original);
    else assert.equal(f.writes().length, 1);
    assert.equal(f.s.runs.length, 1);
    assert.equal(f.s.runs[0].revision, 5);
    assert.equal(f.s.runs[0].status, "queued");
    assert.equal(f.s.runs[0].life_event_id, null);
    assert.match(dialog().textContent, /等待实际执行/);
  } finally { await f.dispose(); }
});
}

for (const blocked of ["expired", "changed-template", "paused", "invalid-expiry"]) {
  test("failed run recovery is disabled for " + blocked, async () => {
    const api = worldFixture({ scenario: "expansion-normal" }), s = api.state("A");
    if (blocked === "expired") s.runs[0].expires_at = new Date(Date.now() - 1000).toISOString();
    if (blocked === "invalid-expiry") s.runs[0].expires_at = "unknown";
    if (blocked === "changed-template") s.templates[0].revision++;
    if (blocked === "paused") s.templates[0].enabled = false;
    const f = await fixture({ api });
    try {
      await enter(f); await tab(f.v, "世界事件");
      await f.v.click(button(f.v.host, "详情"));
      assert.equal(button(dialog(), "恢复这次失败执行").disabled, true);
      assert.equal(f.writes().length, 0);
    } finally { await f.dispose(); }
  });
}

for (const invalid of [{ id: "foreign-run" }, { status: "applied" }, { revision: 4 }]) {
  test("retry rejects a mismatched minimal receipt " + JSON.stringify(invalid), async () => {
    const api = worldFixture({ scenario: "expansion-normal" }), handler = api.handler;
    api.handler = args => handler({ ...args, json: (res, value, status) => args.json(res,
      args.method === "POST" && args.path.endsWith("/retry") ? { ...value, ...invalid } : value, status) });
    const f = await fixture({ api });
    try {
      await enter(f); await tab(f.v, "世界事件");
      await f.v.click(button(f.v.host, "详情"));
      await f.v.click(button(dialog(), "恢复这次失败执行"));
      await f.v.input(dialog().querySelector('[aria-label="世界事件操作说明"]'), "只恢复原执行");
      await f.v.click(button(dialog(), "恢复这次失败执行"));
      assert.match(dialog().textContent, /原事件执行回执范围不匹配/);
      assert.ok(button(dialog(), "核对或重试原提交"));
      assert.equal(f.writes().length, 1);
    } finally { await f.dispose(); }
  });
}

test("minimal retry receipt still requires scoped full run readback and recovery is GET-only", async () => {
  const api = worldFixture({ scenario: "expansion-normal" }), handler = api.handler;
  let foreign = true;
  api.handler = args => handler({ ...args, json: (res, value, status) => args.json(res,
    foreign && args.method === "GET" && args.path.endsWith("/runs/A-failed-run")
      ? { ...value, fluctlight_id: "another-role" } : value, status) });
  const f = await fixture({ api });
  try {
    await enter(f); await tab(f.v, "世界事件");
    await f.v.click(button(f.v.host, "详情"));
    await f.v.click(button(dialog(), "恢复这次失败执行"));
    await f.v.input(dialog().querySelector('[aria-label="世界事件操作说明"]'), "需要同范围回读");
    await f.v.click(button(dialog(), "恢复这次失败执行"));
    assert.match(dialog().textContent, /原操作已有回执/);
    assert.equal(f.writes().length, 1);
    foreign = false;
    await f.v.click(button(dialog(), "只读恢复页面结果"));
    assert.equal(f.writes().length, 1);
    assert.match(dialog().textContent, /等待实际执行/);
  } finally { await f.dispose(); }
});

test("a legacy place without a recorded baseline uses its verified published definition as effective baseline", async () => {
  const api = worldFixture({ scenario: "expansion-effective" }), s = api.state("A"), shop = s.places[1];
  const f = await fixture({ api });
  try {
    await enter(f);
    const card = [...f.v.host.querySelectorAll(".r-place-card")].find(n => n.textContent.includes(shop.name));
    await f.v.click(button(card, "修订记录"));
    assert.match(dialog().textContent, /基准 v0/);
    assert.match(dialog().textContent, /已应用定义中的书店/);
    assert.equal(s.defaults.has(shop.id), false, "preview does not invent a saved baseline");
    await f.v.click(button(dialog(), "恢复默认字段"));
    await f.v.input(dialog().querySelector('[aria-label="地点基准操作说明"]'), "明确恢复已有来源的有效基准");
    await f.v.click(button(dialog(), "确认恢复默认字段"));
    assert.equal(f.writes()[0].body.expectedDefaultRevision, 0);
    assert.equal(s.defaults.get(shop.id).revision, 1);
    assert.equal(s.defaults.get(shop.id).source_version, "v1");
    assert.equal(shop.desc, "已应用定义中的书店：木窗、长桌与旧书架。");
    assert.equal(shop.revision, 2);
  } finally { await f.dispose(); }
});

import { approvedRoute } from "../src/approved-ui/routing.mjs";
import { featureRouteInventory } from "../src/approved-ui/feature-routes.mjs";

test("世界子路由共用页面外壳，直接打开时加载对应内容", async () => {
  const routes = featureRouteInventory.filter(row => row.page === "世界");
  assert.equal(routes.length, 11);
  const ids = {charId:"A",worldId:"A-world-one",placeId:"A-shop",itemId:"A-world-item",evId:"A-world-event-1"};
  for (const entry of routes) {
    const path = entry.path.replace(/:(\w+)/g, (_,key)=>ids[key]);
    const route = approvedRoute("#"+path);
    assert.equal(route.feature?.native, "world", path);
    const api = worldFixture({owner:"world-owner", scenario:"rich", projectionReads:true});
    api.state("A").context = {world_id:ids.worldId,place_id:ids.placeId,source:"event",activity:"阅读"};
    const f = await fixture({api,route});
    try {
      await f.v.flush();
      assert.equal(f.v.host.querySelector("[data-ui-page] h1")?.textContent, entry.title, path);
      assert.doesNotMatch(document.body.textContent, /出错了|未找到对应世界/,path);
      if (["history","edit-place","edit-world","new-place","item"].includes(route.feature.section)) assert.ok(dialog(),path);
      if (["scene","place"].includes(route.feature.section)) assert.match(f.v.host.textContent,/迟山书店/);
      if (["event","events"].includes(route.feature.section)) assert.match(f.v.host.textContent,/旧书店午后阵雨/);
      assert.equal(f.writes().length,0);
    } finally { await f.dispose(); }
  }
});
