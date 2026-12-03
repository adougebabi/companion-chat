import {assertBusinessRecordMoved,centralRecordValue} from './support/diagnostic-record.mjs';
import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "./support/module-server.mjs";
import { fileURLToPath } from "node:url";
import { act, installDOM, mountReact } from "./helpers/react-dom.mjs";
import { profileFixture } from "./fixtures/profile-fixture.mjs";
const env = installDOM();
const vite = await createServer({
  root: fileURLToPath(new URL("../", import.meta.url)),
  appType: "custom",
  envFile: false,
  logLevel: "silent",
  server: { middlewareMode: true },
});
const { createWorkspace } = await vite.ssrLoadModule(
  "/src/state/workspace.mjs",
);
const store = await vite.ssrLoadModule("/src/v3/proto/store.js");
const { createProfileModel } = await vite.ssrLoadModule(
  "/src/react-app/pages/CharacterDetailPage.jsx",
);
const { useController } = await vite.ssrLoadModule("/src/react-app/page.tsx");
const services = await vite.ssrLoadModule("/src/v3/proto/services.js");
const { createInventoryProvider } = await vite.ssrLoadModule(
  "/src/v3/providers/inventory.ts",
);
test.after(async () => {
  await new Promise((r) => setTimeout(r, 20));
  await vite.close();
  env.restore();
});
const button = (root, text) =>
  [...root.querySelectorAll("button")].find(
    (n) => n.textContent.trim() === text,
  );
const dialog = () => [...document.querySelectorAll('[role="dialog"]')].at(-1);
async function tab(v, text, root = v.host) {
  await act(async () =>
    [...root.querySelectorAll('[role="tab"]')]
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
  scenario = "normal",
  intercept,
  retainStorage = false,
  existing,
} = {}) {
  if (!retainStorage) sessionStorage.clear();
  const api = existing || profileFixture({ owner: "profile-owner", scenario });
  const w = createWorkspace();
  store.replaceSnapshot({
    ...store.get(),
    session: { actorId: "profile-owner" },
    characters: { A: { id: "A", name: "林青", status: "active" } },
    ui: { charId: "A" },
  });
  w.client.fetcher = async (input, init = {}) => {
    const url = new URL(input, "http://fixture.test"),
      method = init.method || "GET",
      body = init.body ? JSON.parse(init.body) : {};
    const handled = await intercept?.({ url, method, body, api });
    if (handled instanceof Response) return handled;
    let response;
    const ok = await api.handler({
      path: url.pathname,
      url,
      method,
      body,
      json: (_res, value, status = 200) =>
        (response = new Response(JSON.stringify(value), {
          status,
          headers: { "content-type": "application/json" },
        })),
    });
    assert.ok(ok, "Unhandled fixture request " + method + " " + url.pathname);
    return response;
  };
  w.refreshDirectory = async () => {};
  services.configureDomainService("life", {
    request: (_fid, id) => w.client.ownerRequest(id),
    wardrobe: (fid) => w.client.wardrobe(fid),
  });
  services.configureDomainService(
    "inventory",
    createInventoryProvider(w.client),
  );
  let model;
  function Harness() {
    return useController((_props, _events, lifecycle) => {
      model = createProfileModel(lifecycle);
      return model.render;
    }, {});
  }
  const v = await mountReact(vite, Harness, { workspace: w });
  return {
    v,
    w,
    api,
    get c() {
      return model;
    },
    async dispose() {
      await v.dispose();
      w.dispose();
      await new Promise((r) => setTimeout(r, 10));
    },
  };
}
const writes = (f) => f.api.calls.filter((call) => call.method !== "GET");
test("profile uses actual trait scores and separates initial appearance from current wearing", async () => {
  const f = await fixture();
  try {
    assert.equal(
      f.v.host
        .querySelector('[role="progressbar"][aria-label="开放性"]')
        .getAttribute("aria-valuenow"),
      "82",
    );
    assert.match(f.v.host.textContent, /书籍编辑/);
    await tab(f.v, "生活与此刻");
    assert.match(f.v.host.textContent, /齐肩长发/);
    assert.match(f.v.host.textContent, /正式登记的白色衬衫/);
    assert.equal(f.api.state("A").detail.current_state.appearance, null);
    await tab(f.v, "修订与来源");
    assert.match(f.v.host.textContent, /身份修订/);
    assert.match(f.v.host.textContent, /把已有的生活偏好带入设定审阅/);
    assert.doesNotMatch(f.v.host.textContent, /身份修订 v5|身份核心版本|人格运行版本/);
    assert.ok(
      f.api.calls.some((call) => call.path.endsWith("foundation-revisions")),
    );
  } finally {
    await f.dispose();
  }
});
test("profile discard never mutates; save proposes only changed fields and retains unknown nested fields", async () => {
  const f = await fixture();
  try {
    await f.v.click(button(f.v.host, "编辑资料"));
    await f.v.input(
      dialog().querySelector('[aria-label="名字"]'),
      "放弃的名字",
    );
    await f.v.click(button(dialog(), "取消"));
    await f.v.click(
      button(document.querySelector('[role="alertdialog"]'), "放弃修改"),
    );
    assert.equal(writes(f).length, 0);
    await f.v.click(button(f.v.host, "编辑资料"));
    assert.equal(dialog().querySelector('[aria-label="名字"]').value, "林青");
    await f.v.input(
      dialog().querySelector('[aria-label="名字"]'),
      "林青的新名字",
    );
    await f.v.click(button(dialog(), "保存资料"));
    const sent = writes(f);
    assert.equal(sent.length, 2);
    assert.deepEqual(sent[0].body.changes, {
      identity: { name: "林青的新名字" },
    });
    assert.ok(sent[0].body.idempotencyKey);
    assert.equal("idempotencyKey" in sent[1].body, false);
    assert.equal(f.api.state("A").detail.current_revision, 5);
    assert.equal(
      f.api.state("A").detail.identity.custom_field,
      "自定义字段保留",
    );
    assert.deepEqual(
      f.api.state("A").detail.life_profile.extension.numeric_values,
      [1, 2],
    );
    assert.equal(dialog(), undefined);
    assert.match(f.v.host.textContent, /林青的新名字/);
  } finally {
    await f.dispose();
  }
});
test("unknown profile acceptance retries the frozen original while newer edits stay editable", async () => {
  const f = await fixture({ scenario: "accept-unknown" });
  try {
    await f.v.click(button(f.v.host, "编辑资料"));
    await f.v.input(dialog().querySelector('[aria-label="名字"]'), "原提交 A");
    await f.v.click(button(dialog(), "保存资料"));
    assert.equal(f.api.state("A").detail.identity.name, "原提交 A");
    await f.v.input(
      dialog().querySelector('[aria-label="名字"]'),
      "后续草稿 B",
    );
    await f.v.click(button(dialog(), "保存资料"));
    assert.equal(writes(f).length, 2);
    assert.match(dialog().textContent, /原提交结果尚未确认/);
    await act(async () => f.c.last.value.run());
    await f.v.flush();
    assert.deepEqual(writes(f)[2].body, writes(f)[0].body);
    assert.deepEqual(writes(f)[3].body, writes(f)[1].body);
    assert.equal(f.api.state("A").detail.current_revision, 5);
    assert.equal(
      dialog().querySelector('[aria-label="名字"]').value,
      "后续草稿 B",
    );
    assert.match(f.c.last.value.input, /原提交 A/);
    assert.doesNotMatch(f.c.last.value.input, /后续草稿 B/);
    assert.equal(f.c.pendingProfile.value, null);
    await f.v.click(button(dialog(), "保存资料"));
    assert.equal(f.api.state("A").detail.identity.name, "后续草稿 B");
    assert.equal(f.api.state("A").detail.current_revision, 6);
  } finally {
    await f.dispose();
  }
});
test("acknowledged profile save with failed readback recovers through reads only", async () => {
  const f = await fixture({ scenario: "readback-failure" });
  try {
    await f.v.click(button(f.v.host, "编辑资料"));
    await f.v.input(
      dialog().querySelector('[aria-label="名字"]'),
      "只读恢复后的名字",
    );
    await f.v.click(button(dialog(), "保存资料"));
    assert.equal(writes(f).length, 2);
    assert.ok(f.c.readbackPending.value);
    await f.v.click(button(dialog(), "重新读取已保存资料"));
    assert.equal(writes(f).length, 2);
    assert.equal(dialog(), undefined);
    assert.equal(f.c.snapshot.value.foundationRevision, 5);
  } finally {
    await f.dispose();
  }
});
test("unknown profile save survives remount and replays the original proposal and acceptance", async () => {
  const first = await fixture({ scenario: "accept-unknown" });
  await first.v.click(button(first.v.host, "编辑资料"));
  await first.v.input(
    dialog().querySelector('[aria-label="名字"]'),
    "跨刷新原保存",
  );
  await first.v.click(button(dialog(), "保存资料"));
  const api = first.api,
    original = writes(first).map((call) => call.body);
  await first.dispose();
  const next = await fixture({ existing: api, retainStorage: true });
  try {
    assert.ok(button(next.v.host, "核对或重试原资料保存"));
    await next.v.click(button(next.v.host, "核对或重试原资料保存"));
    assert.deepEqual(
      writes(next)
        .slice(2)
        .map((call) => call.body),
      original,
    );
    assert.equal(api.state("A").detail.current_revision, 5);
    assert.equal(dialog(), undefined);
    assert.equal(next.c.pendingProfile.value, null);
  } finally {
    await next.dispose();
  }
});
test("unread profile stays unknown; first failure offers reread and confirmed empty profile has independent empty panels", async () => {
  let release;
  const gate = new Promise((r) => (release = r));
  let first = true;
  const f = await fixture({
    intercept: async ({ url }) => {
      if (first && url.pathname.endsWith("/detail")) {
        first = false;
        await gate;
      }
    },
  });
  try {
    assert.match(f.v.host.textContent, /正在读取角色资料/);
    assert.doesNotMatch(f.v.host.textContent, /还没有提供简介/);
    release();
    await f.v.flush();
    assert.match(f.v.host.textContent, /书籍编辑/);
  } finally {
    release();
    await f.dispose();
  }
  const failed = await fixture({ scenario: "failure" });
  try {
    assert.match(failed.v.host.textContent, /服务暂时无法连接/);
    await failed.v.click(button(failed.v.host, "重新读取角色资料"));
    assert.match(failed.v.host.textContent, /书籍编辑/);
  } finally {
    await failed.dispose();
  }
  const empty = await fixture({ scenario: "empty" });
  try {
    assert.match(empty.v.host.textContent, /当前尚未提供可读取的性格维度/);
    await tab(empty.v, "性格与人格");
    assert.match(empty.v.host.textContent, /尚未登记人格档案/);
    await tab(empty.v, "修订与来源");
    assert.match(empty.v.host.textContent, /尚未读到资料修订记录/);
  } finally {
    await empty.dispose();
  }
});
test("pending persona requires a terminal receipt and matching versions; an older readback cannot prove success", async () => {
  const f = await fixture();
  try {
    await act(async () => {
      f.c.target.value = "focused";
      f.c.reason.value = "专注讨论";
      f.c.confirm.value = true;
      await f.c.switchPersona();
    });
    const id = f.c.personaRequestId.value;
    assert.ok(id);
    assert.ok(f.c.personaReadbackPending.value);
    assert.equal(f.c.snapshot.value.activeProfileId, "sunny");
    await tab(f.v, "性格与人格");
    assert.match(f.v.host.textContent, /人格切换请求已受理/);
    assert.doesNotMatch(f.v.host.textContent, /换装请求已受理/);
    let terminal;
    for (let i = 0; i < 3; i++) terminal = await f.w.client.ownerRequest(id);
    f.api.state("A").lagRuntime = { active_profile_id: "sunny", revision: 2 };
    await act(async () => f.c.readPersonaOutcome(terminal));
    await f.v.flush();
    assert.ok(f.c.personaReadbackPending.value);
    assert.doesNotMatch(f.c.personaFeedback.value, /已生效/);
    f.api.state("A").lagRuntime = null;
    await act(async () => f.c.readPersonaOutcome());
    await f.v.flush();
    assert.equal(f.c.personaReadbackPending.value, false);
    assert.equal(f.c.snapshot.value.activeProfileId, "focused");
    assert.match(f.c.personaFeedback.value, /已生效/);
    assert.equal(
      writes(f).filter((c) => c.path.endsWith("persona-switch")).length,
      1,
    );
  } finally {
    await f.dispose();
  }
});
test("rejected persona unlocks after reading current state without calling the rejected request successful", async () => {
  const f = await fixture({ scenario: "switch-rejected" });
  try {
    await act(async () => {
      f.c.target.value = "focused";
      f.c.reason.value = "保留原因";
      f.c.confirm.value = true;
      await f.c.switchPersona();
    });
    const id = f.c.personaRequestId.value;
    let terminal;
    for (let i = 0; i < 3; i++) terminal = await f.w.client.ownerRequest(id);
    f.api.state("A").detail.personality_runtime = {
      active_profile_id: "focused",
      revision: 3,
    };
    await act(async () => f.c.readPersonaOutcome(terminal));
    await f.v.flush();
    assert.equal(f.c.personaReadbackPending.value, false);
    assert.equal(f.c.reason.value, "保留原因");
    assert.equal(f.c.target.value, "focused");
    assert.equal(f.c.confirm.value, false);
    assert.match(f.c.personaFeedback.value, /未被采纳/);
    assert.doesNotMatch(f.c.personaFeedback.value, /已生效/);
  } finally {
    await f.dispose();
  }
});
test("unknown persona remount resumes original key and body while preserving a newer reason", async () => {
  const first = await fixture({ scenario: "switch-unknown" });
  await act(async () => {
    first.c.target.value = "focused";
    first.c.reason.value = "原切换原因";
    first.c.confirm.value = true;
    await first.c.switchPersona();
    first.c.reason.value = "后续未提交的原因";
  });
  await first.v.flush();
  const api = first.api,
    original = writes(first).find((c) => c.path.endsWith("persona-switch"));
  await first.dispose();
  const next = await fixture({ existing: api, retainStorage: true });
  try {
    assert.equal(next.c.reason.value, "后续未提交的原因");
    assert.ok(next.c.pendingPersona.value);
    await act(async () => next.c.resumePersona());
    await next.v.flush();
    const sent = writes(next).filter((c) => c.path.endsWith("persona-switch"));
    assert.equal(sent.length, 2);
    assert.deepEqual(sent[1].body, original.body);
    assert.equal(next.c.reason.value, "后续未提交的原因");
  } finally {
    await next.dispose();
  }
});
test("foundation and capability decisions use their own revisions and historical restoration appends a new foundation version", async () => {
  const f = await fixture();
  try {
    await f.v.click(button(f.v.host, "身份与能力"));
    await f.v.click(button(dialog(), "接受这条提议"));
    await f.v.input(
      dialog().querySelector('[aria-label="身份提议操作说明"]'),
      "确认生活习惯",
    );
    await f.v.click(button(dialog(), "接受并应用"));
    assert.equal(f.api.state("A").detail.current_revision, 5);
    const accept = writes(f).at(-1);
    assert.equal(accept.body.expectedRevision, 4);
    assert.equal("idempotencyKey" in accept.body, false);
    await f.v.click(button(dialog(), "恢复此版身份内容"));
    await f.v.input(
      dialog().querySelector('[aria-label="身份提议操作说明"]'),
      "恢复初始内容",
    );
    await f.v.click(button(dialog(), "确认历史恢复"));
    assert.equal(f.api.state("A").detail.current_revision, 6);
    assert.equal(
      f.api.state("A").detail.life_profile.life_habits,
      "睡前阅读。",
    );
    await tab(f.v, "能力申请", dialog());
    await f.v.click(button(dialog(), "查看与审核"));
    await f.v.click(button(dialog(), "接受需求"));
    await f.v.input(
      dialog().querySelector('[aria-label="能力审核说明"]'),
      "需求有明确用途",
    );
    await f.v.click(button(dialog(), "接受需求"));
    const accepted = writes(f).at(-1);
    assert.equal(accepted.body.expectedRevision, 1);
    assert.ok(accepted.body.idempotencyKey);
    await f.v.click(button(dialog(), "记录已交付实现"));
    assert.equal(
      dialog().querySelector('[aria-label="能力实现版本"]').value,
      "1.0-fixture",
    );
    await f.v.input(
      dialog().querySelector('[aria-label="能力审核说明"]'),
      "核对实际实现版本",
    );
    await f.v.click(button(dialog(), "记录已交付实现"));
    const fulfilled = writes(f).at(-1);
    assert.equal(fulfilled.body.expectedRevision, 2);
    assert.equal(fulfilled.body.capabilityVersion, "1.0-fixture");
    assert.equal(f.api.state("A").capabilities[0].status, "fulfilled");
  } finally {
    await f.dispose();
  }
});
test("refreshing an open capability request adopts external decisions and refreshes its history", async () => {
  const f = await fixture();
  try {
    await f.v.click(button(f.v.host, "身份与能力"));
    await tab(f.v, "能力申请", dialog());
    await f.v.click(button(dialog(), "查看与审核"));
    const s = f.api.state("A"),
      row = s.capabilities[0];
    row.status = "accepted";
    row.revision = 2;
    s.histories.set(row.id, [
      {
        id: "external-review",
        note: "另一会话已接受",
        status: "accepted",
        created_at: "2026-10-27T00:00:00Z",
      },
    ]);
    await f.v.click(button(dialog(), "刷新能力申请"));
    assert.ok(button(dialog(), "记录已交付实现"));
    assert.equal(button(dialog(), "接受需求"), undefined);
    const reads = f.api.calls.filter((call) =>
      call.path.endsWith("/" + row.id + "/history"),
    );
    assert.ok(reads.length >= 2);
    assert.equal(writes(f).length, 0);
  } finally {
    await f.dispose();
  }
});


test('current expression emphasizes the actual portrait text and never promotes a different profile snapshot',async()=>{
 const f=await fixture();
 try{
  let note=f.v.host.querySelector('.companion-portrait-note');
  assert.match(note.querySelector('[data-testid="current-working-portrait"]').textContent,/愿意听完日常里的细节/);
  assert.equal(button(note,'原始表达画像记录（诊断）'),undefined);
  await act(async()=>{f.api.state('A').detail.persona_compilation.profile_id='focused';await f.c.read();});await f.v.flush();note=f.v.host.querySelector('.companion-portrait-note');
  assert.equal(note.querySelector('[data-testid="current-working-portrait"]'),null);
  assert.match(note.textContent,/当前人格的表达画像尚未读回/);
  assert.equal(button(note,'原始表达画像记录（诊断）'),undefined);
 }finally{await f.dispose();}
});

test('r20 current portrait translates declared scalar rows and shows same-value occurrence count with unchanged full source',async()=>{
  const f=await fixture();
  try{
    const original='response_style: warm\npunctuation_style: natural\nhumor_style: gentle\nconflict_style: direct\nrefusal_style: clear\nintimacy_expression: reserved\nconflict_style: direct\nconflict_style: gentle\nunknown_portrait: custom\n用户原文 conflict_style: direct';
    f.api.state('A').detail.persona_compilation.working_persona.portrait_text=original;
    await act(async()=>f.c.read());await f.v.flush();
    const portrait=f.v.host.querySelector('[data-testid=current-working-portrait]');
    assert.ok(portrait);assert.match(portrait.textContent,/回复风格/);assert.match(portrait.textContent,/标点风格/);assert.match(portrait.textContent,/幽默风格/);assert.match(portrait.textContent,/冲突风格/);assert.match(portrait.textContent,/拒绝风格/);assert.match(portrait.textContent,/亲密表达/);
    assert.match(portrait.textContent,/原文出现 2 次/);assert.doesNotMatch(portrait.textContent,/unknown_portrait: custom/);
    assert.match(portrait.querySelector('p:last-child').textContent, /^用户原文 · 冲突风格：直接$/);
    assert.doesNotMatch(portrait.textContent, /\bconflict_style\b|\bdirect\b/);
    assert.equal(portrait.querySelectorAll('p').length,8);
    assert.equal(f.api.state('A').detail.persona_compilation.working_persona.portrait_text,original);
    const note = f.v.host.querySelector('.companion-portrait-note');
    assertBusinessRecordMoved(note,f.api.state('A').detail.persona_compilation);
  }finally{await f.dispose();}
});

test("current portrait localizes user-sourced policy rows and preserves free text", async () => {
  const f = await fixture();
  try {
    f.api.state("A").detail.persona_compilation.working_persona.portrait_text = [
      "用户原文 response_style: warm",
      "用户原文：message_length：medium",
      "用户原文 humor_style: gentle",
      "用户原文 conflict_style: 先让我说完，再一起讨论",
      "用户原文 refusal_style: active",
      "用户原文 directness: 0.65",
      "用户原文 extra_preference: 先问我是否方便",
      "用户原文说，别替我做决定。",
      "用户原文 id: portrait-record",
      "用户原文 revision: 42",
      "用户原文 source_ref: origin-key",
      "用户原文 idempotency_key: retry-key",
      "用户原文 metrics: metric-value",
      "用户原文 message_length:",
    ].join("\n");
    await act(async () => f.c.read());
    await f.v.flush();

    const note = f.v.host.querySelector(".companion-portrait-note");
    const portrait = note.querySelector('[data-testid="current-working-portrait"]');
    assert.deepEqual([...portrait.querySelectorAll("p")].map(row => row.textContent), [
      "用户原文 · 回复风格：温暖",
      "用户原文 · 消息长度：适中",
      "用户原文 · 幽默风格：温和",
      "用户原文 · 冲突风格：先让我说完，再一起讨论",
      "用户原文 · 拒绝风格：主动拒绝",
      "用户原文 · 直接性：表达更直接",
      "用户原文 · 先问我是否方便",
      "用户原文说，别替我做决定。",
    ]);
    assert.doesNotMatch(note.textContent, /\b(?:active|id|revision|source_ref|idempotency_key|metrics)\b|portrait-record|42|origin-key|retry-key|metric-value|尚未记录/);
    assert.equal(button(note, "原始表达画像记录（诊断）"),undefined);
  } finally {
    await f.dispose();
  }
});

for(const failure of ['conflict','unknown'])test('profile '+failure+' keeps current editor input on close and after remount without releasing the original submission',async()=>{
 let f=await fixture({intercept:({url,method})=>method==='POST'&&url.pathname.endsWith('/foundation-revisions')?Response.json({code:failure==='conflict'?'revision_conflict':'fixture_unknown',message:'保存暂未完成'},{status:failure==='conflict'?409:503}):undefined});
 const api=f.api,original=api.state('A').detail.identity.name;
 try{
  await f.v.click(button(f.v.host,'编辑资料'));await f.v.input(dialog().querySelector('[aria-label="名字"]'),'第一次提交的编辑');await f.v.click(button(dialog(),'保存资料'));
  await f.v.input(dialog().querySelector('[aria-label="名字"]'),'失败后继续输入，仍要保留');
  await f.v.click(button(dialog(),'取消'));const confirm=document.querySelector('[role=alertdialog]');assert.ok(confirm);assert.ok(button(confirm,'保留草稿并关闭'));
  await f.v.click(button(confirm,'保留草稿并关闭'));assert.equal(!!document.querySelector('[role=dialog]'),false);
  const originalKey=Object.keys(sessionStorage).find(key=>key.includes('approved-command:')&&key.includes('profile:A'));assert.ok(originalKey);const pending=sessionStorage.getItem(originalKey);
  await f.dispose();f=await fixture({retainStorage:true,existing:api});await f.v.click(button(f.v.host,'编辑资料'));
  assert.equal(dialog().querySelector('[aria-label="名字"]').value,'失败后继续输入，仍要保留');assert.equal(sessionStorage.getItem(originalKey),pending);
  await f.v.click(button(dialog(),'取消'));await f.v.click(button(document.querySelector('[role=alertdialog]'),'放弃修改'));await f.v.click(button(f.v.host,'编辑资料'));
  assert.equal(dialog().querySelector('[aria-label="名字"]').value,original);assert.equal(sessionStorage.getItem(originalKey),pending,'放弃编辑草稿不解除原提交');
 }finally{await f.dispose();}
});

test('profile keep-close leaves the editor and typed values open when local draft storage fails',async t=>{
 const f=await fixture();try{
  await f.v.click(button(f.v.host,'编辑资料'));await f.v.input(dialog().querySelector('[aria-label="名字"]'),'存储失败也不能丢');await f.v.click(button(dialog(),'取消'));
  const prototype=Object.getPrototypeOf(sessionStorage),original=prototype.setItem;t.mock.method(prototype,'setItem',function(key,value){if(key.endsWith(':edit-draft'))throw Error('quota exceeded');return original.call(this,key,value);});
  await f.v.click(button(document.querySelector('[role=alertdialog]'),'保留草稿并关闭'));
  assert.equal(f.c.editing.value,true);assert.match(document.querySelector('[role=alertdialog]').textContent,/草稿保存未成功/);
  await f.v.click(button(document.querySelector('[role=alertdialog]'),'继续编辑'));assert.equal(dialog().querySelector('[aria-label="名字"]').value,'存储失败也不能丢');
 }finally{await f.dispose();}
});

test('restored profile draft keeps its original baseline until explicit rebase and clears after a successful save',async()=>{
 let f=await fixture(),api=f.api;try{
  await f.v.click(button(f.v.host,'编辑资料'));await f.v.input(dialog().querySelector('[aria-label="名字"]'),'保留的本机名字');await f.v.click(button(dialog(),'取消'));await f.v.click(button(document.querySelector('[role=alertdialog]'),'保留草稿并关闭'));await f.dispose();
  api.state('A').detail.current_revision++;api.state('A').detail.identity.occupation='另一处更新的工作';
  f=await fixture({retainStorage:true,existing:api});await f.v.click(button(f.v.host,'编辑资料'));assert.equal(f.c.conflict.value,true);assert.equal(dialog().querySelector('[aria-label="名字"]').value,'保留的本机名字');
  await f.v.click(button(dialog(),'读取最新资料，保留当前编辑'));assert.equal(f.c.conflict.value,false);assert.equal(dialog().querySelector('[aria-label="名字"]').value,'保留的本机名字');
  await f.v.click(button(dialog(),'保存资料'));assert.equal(!!document.querySelector('[role=dialog]'),false);assert.equal(api.state('A').detail.identity.name,'保留的本机名字');assert.equal(api.state('A').detail.identity.occupation,'另一处更新的工作');assert.equal(Object.keys(sessionStorage).some(key=>key.endsWith(':edit-draft')),false);
 }finally{await f.dispose();}
});

test('profile edit draft is cleared on Owner switch and an old editor cannot recreate it',async()=>{
 const f=await fixture();try{
  await f.v.click(button(f.v.host,'编辑资料'));await f.v.input(dialog().querySelector('[aria-label="名字"]'),'只属于当前账号');await f.v.click(button(dialog(),'取消'));await f.v.click(button(document.querySelector('[role=alertdialog]'),'保留草稿并关闭'));
  const key=Object.keys(sessionStorage).find(key=>key.endsWith(':edit-draft'));assert.ok(key);await f.v.dispose();f.w.dispose();
  act(()=>store.replaceSnapshot({...store.get(),session:{actorId:'another-owner'}}));await new Promise(resolve=>setTimeout(resolve,0));assert.equal(sessionStorage.getItem(key),null);assert.equal(f.c.keepEditDraft(),false);assert.equal(sessionStorage.getItem(key),null);
 }finally{await f.dispose();}
});

for (const stage of ['proposal', 'acceptance']) test('profile '+stage+' deadline unlocks a hung save without dropping its original identity', async () => {
  let release, entered = false;
  const gate = new Promise(resolve => { release = resolve; });
  const f = await fixture({intercept: ({url, method}) => {
    const matches = stage === 'proposal' ? url.pathname.endsWith('/foundation-revisions') : url.pathname.endsWith('/accept');
    if (method === 'POST' && matches && !entered) { entered = true; return gate; }
  }});
  // Exercise the real client's configured deadline without waiting 15 seconds.
  f.w.client.readTimeoutMs = 10;
  try {
    await f.v.click(button(f.v.host, '编辑资料'));
    await f.v.input(dialog().querySelector('[aria-label="名字"]'), '挂起的原提交');
    await f.v.click(button(dialog(), '保存资料'));
    assert.equal(entered, true, '保存请求确实已挂起');
    assert.equal(f.c.saving.value, false, '请求超过期限后必须恢复关闭操作');
    assert.equal(button(dialog(), '取消').disabled, false);
    assert.match(dialog().textContent, /提交等待超时，结果尚未确认/);
    assert.equal(f.c.last.value.outcomeUnknown, true);
    const failure = JSON.stringify(f.c.last.value.failure);
    const key = Object.keys(sessionStorage).find(key => key.includes('approved-command:') && key.includes('profile:A'));
    assert.ok(key);
    const pending = sessionStorage.getItem(key);
    await f.v.input(dialog().querySelector('[aria-label="名字"]'), '挂起后继续修改的草稿');
    await f.v.click(button(dialog(), '取消'));
    await f.v.click(button(document.querySelector('[role=alertdialog]'), '保留草稿并关闭'));
    assert.equal(!!dialog(), false);
    release(Response.json(stage === 'proposal'
      ? {id: 'late-proposal', fluctlight_id: 'A'}
      : {id: 'late-acceptance', fluctlight_id: 'A', status: 'accepted', revision: 5}));
    await f.v.flush();
    assert.equal(sessionStorage.getItem(key), pending, '晚到响应不能清理未知原提交');
    assert.equal(JSON.stringify(f.c.last.value.failure), failure, '晚到响应不能重写超时诊断');
    assert.equal(writes(f).length, stage === 'proposal' ? 0 : 1, '超时后不自动继续写入');
    await f.v.click(button(f.v.host, '编辑资料'));
    assert.equal(dialog().querySelector('[aria-label="名字"]').value, '挂起后继续修改的草稿');
    await f.v.click(button(dialog(), '核对或重试原资料保存'));
    assert.equal(sessionStorage.getItem(key), null, '同一原提交经真实回执核对后才能清理');
    assert.equal(f.api.state('A').detail.identity.name, '挂起的原提交');
    assert.equal(dialog().querySelector('[aria-label="名字"]').value, '挂起后继续修改的草稿');
    assert.equal(writes(f).filter(call => call.path.endsWith('/foundation-revisions')).every(call => call.body.idempotencyKey === JSON.parse(pending).idempotencyKey), true);
  } finally {
    release(Response.json({code: 'fixture_unavailable', message: '结束挂起'}, {status: 503}));
    await f.v.flush();
    await f.dispose();
  }
});
