// Isolated UI evidence only. Never loaded by the product bundle.
import { isDeepStrictEqual } from 'node:util';
const clone = (v) => JSON.parse(JSON.stringify(v));
export function studioFixture({
  owner = "studio-owner",
  fid = "A",
  scenario = "normal",
  autoJobs = false,
  journeys = false,
  externalWorld = false,
  worldRuntime,
  resourceRuntime,
  onImageResult,
} = {}) {
  const date = "2026-10-27T08:00:00Z",
    resources = new Map(),
    publications = new Map(),
    jobs = new Map(),
    materials = new Map(),
    materialHistories = new Map(),
    receipts = new Map(),
    runtimeCommands = new Map(),
    calls = [];
  let serial = 0,
    firstRead = true,
    firstUnknown = true;
  const definitions = {
    world: [
      "晨雾小镇",
      {
        schema: "world-definition.v1",
        background: "沿着河流生活的小镇，书店与花园在清晨醒来。",
        rules: "普通日常，尊重各自的生活。",
        framework: {
          schema: "world-framework.v1",
          venues: [
            {
              key: "home",
              name: "住处",
              places: [
                {
                  key: "study",
                  name: "书房",
                  description: "靠窗的书桌",
                  layout: "书架与窗台",
                },
              ],
            },
          ],
        },
        custom_preserved: { value: false },
      },
    ],
    character_template: [
      "旅行中的编辑",
      {
        schema: "character-template.v1",
        description: "一位喜欢记录沿途故事的编辑。",
      },
    ],
    place: [
      "河畔书店",
      {
        schema: "place-definition.v1",
        description: "窗外能看到缓慢的河水。",
        atmosphere: "安静",
        layout: "书架与阅读桌",
      },
    ],
    item: [
      "亚麻衬衫",
      {
        schema: "item-definition.v1",
        item_kind: "wearable",
        category: "long_sleeve_top",
        slot: "top",
        description: "适合初秋的浅色亚麻衬衫。",
      },
    ],
    outfit: [
      "秋日散步",
      {
        schema: "outfit-definition.v1",
        description: "轻松的日常搭配。",
        members: [],
      },
    ],
    npc: [
      "花店店主",
      { role: "花店经营者", background: "喜欢与附近的人交流植物。" },
    ],
    event_template: [
      "周末读书会",
      {
        schema_version: "world-event.v1",
        description: "在书店分享阅读。",
        category: "environment",
        intensity: "low",
        duration_minutes: 30,
        trigger: { mode: "manual", interval_minutes: 60, cooldown_minutes: 120, probability: 1 },
        condition: { day: "daily", start: "00:00", end: "00:00", place_ids: [], require_presence: false },
        effects: [],
      },
    ],
    persona_fragment: [
      "阅读时的习惯",
      {
        schema: "persona-fragment.v1",
        changes: { identity: { interests: ["阅读"] } },
      },
    ],
    visual_style: [
      "柔和水彩",
      {
        schema: "visual-style.v1",
        appearance: "自然的神情",
        clothing: "日常衣着",
        constraints: "保持人物一致",
        references: "水彩纸感",
      },
    ],
  };
  const publish = (r, version = r.draft_version) => {
    publications.set(r.id + ":" + version, {
      id: r.id,
      version,
      kind: r.kind,
      name: r.name,
      body: clone(r.body),
      immutable: true,
      created_at: date,
    });
    r.published_version = version;
    r.status = "published";
  };
  if (scenario !== "empty")
    for (const [kind, [name, body]] of Object.entries(definitions)) {
      const r = {
        id: "studio-" + kind,
        kind,
        name,
        body: clone(body),
        revision: 1,
        draft_version: "draft:1",
        published_version: null,
        status: "draft",
        owner_actor_id: owner,
        created_at: date,
        updated_at: date,
        referenced_by: [],
      };
      if((journeys||resourceRuntime)&&kind==='outfit'&&!r.body.members.length){const member=resources.get('studio-item');r.body.members=[{resource_id:member.id,resource_version:member.published_version}];}
      if (kind !== "place") publish(r);
      resources.set(r.id, r);
    }
  const page = (items) => ({ items: clone(items), next_cursor: "" });
  function completeJob(job) {
    if (job.status !== "queued" && job.status !== "running") return;
    const attempt=job.latest_attempt||1;
    const ambiguous=resourceRuntime&&scenario==='job-media-uncertain'&&job.kind==='image_preview';
    if(ambiguous&&!job.media_requests){
      const media={id:'studio_media_'+job.id,workflow_id:'original-media-workflow-'+job.id,status:'submission_unknown',submission_uncertain:true,revision:3,review_ready:false,quality_verdict:'accept',workflows:[]};
      job.status='failed';job.error_code='media_submission_ambiguous';job.submission_uncertain=true;job.revision++;job.result={media_intent_id:media.id,workflow_id:media.workflow_id};job.media_requests=[media];
      job.attempts=[{id:'attempt-'+job.id+'-'+attempt,job_id:job.id,attempt,status:'failed',output:clone(job.result),error_code:job.error_code,provenance:{isolated_fixture:true},created_at:date,finished_at:date}];onImageResult?.(job,'asset_'+media.id);return;
    }
    const fail=resourceRuntime&&scenario==='job-failure-once'&&attempt===1;
    const kind=job.fixtureResourceKind||resources.get(job.resource_id)?.kind;
    let proposal={...clone(job.snapshot.body),background:"小镇的河岸增添了一座可供阅读的花园。"};
    if(resourceRuntime&&kind==='world')proposal={...clone(job.snapshot.body),framework:{schema:'world-framework.v1',venues:[{key:'reading-garden',name:'阅读花园',places:[{key:'riverside',name:'河畔阅读园',description:'沿河的阅读空间',layout:'长椅与花架'}]}]}};
    if(resourceRuntime&&kind==='character_template')proposal={schema:'character-template.v1',initialization:{core_persona:{identity:{name:job.snapshot.name},personality_system:{mode:'single',active_profile_id:'default',profiles:[{id:'default',name:job.snapshot.name,identity:{name:job.snapshot.name},personality:{description:'温和细致'}}]}}}};
    job.status=fail?'failed':'completed';job.revision++;job.updated_at=date;job.error_code=fail?'provider_request_failed':null;
    const assetId=ambiguous?'asset_'+job.media_requests[0].id:resourceRuntime?'studio-picture-'+job.id:'studio-picture';
    job.result=fail?{}:job.kind==='assistant'?{disposition:'proposal',name:job.snapshot.name,body:proposal,reply:'这是基于本次冻结草稿的建议，采用前可以核对。'}:job.kind==='text_preview'?{text:'窗边的光线慢慢铺开，故事从这里开始。'}:{asset_id:assetId,status:'ready'};
    if(!fail&&job.kind==='image_preview')onImageResult?.(job,assetId);
    const existing=job.attempts?.find(row=>row.attempt===attempt),finished={...existing,id:existing?.id||'attempt-'+job.id+'-'+attempt,job_id:job.id,attempt,status:job.status,output:{...existing?.output,...clone(job.result)},error_code:job.error_code,provenance:existing?.provenance||{isolated_fixture:true},created_at:date,finished_at:date};
    job.attempts=[...(job.attempts||[]).filter(row=>row.attempt!==attempt),finished];
  }
  async function handler({ path, url, method, body = {}, json, res }) {
    if(resourceRuntime&&scenario==='job-media-uncertain'&&path==='/fixture/studio/review-image'&&method==='POST'){
      const job=jobs.get(body.jobId);if(!job?.media_requests?.[0]){json(res,{code:'not_found'},404);return true;}job.media_requests[0].review_ready=true;json(res,{id:job.id,review_ready:true});return true;
    }
    if (
      path === "/api/media/reference-grants" &&
      url.searchParams.get("target_scope") !== "studio_resource"
    )
      return false;
    if (externalWorld && path === `/api/fluctlights/${fid}/world`) return false;
    if (
      !path.startsWith("/api/studio/") &&
      path !== "/api/media/reference-grants" &&
      path !== `/api/fluctlights/${fid}/world`
    )
      return false;
    calls.push({
      path,
      method,
      body: clone(body),
      query: Object.fromEntries(url.searchParams),
    });
    const send = (v, status = 200) => {
      json(res, clone(v), status);
      return true;
    };
    if (method === "GET" && path === "/api/studio/resources" && firstRead) {
      firstRead = false;
      if (scenario === "loading") await new Promise((r) => setTimeout(r, 2200));
      if (scenario === "failure")
        return send(
          {
            code: "fixture_studio_unavailable",
            message: "资源目录暂时无法读取",
          },
          503,
        );
    }
    const originalKey = body.idempotencyKey;
    if (method !== "GET" && originalKey && receipts.has(originalKey)) {
      const prior = runtimeCommands.get(originalKey);
      const runtimeApply = /\/apply$/.test(path) && (resourceRuntime || worldRuntime && resources.get(decodeURIComponent(path.split('/')[4] || ''))?.kind === 'world');
      if ((resourceRuntime || prior || runtimeApply) && (!prior || prior.path !== path || prior.method !== method || !isDeepStrictEqual(prior.body, body)))
        return send({ code: "idempotency_conflict" }, 409);
      return send(receipts.get(originalKey));
    }
    const ack = (v, status = 200) => {
      if (originalKey) {receipts.set(originalKey, clone(v));if(resourceRuntime)runtimeCommands.set(originalKey,{path,method,body:clone(body)});}
      if (scenario === "unknown" && firstUnknown && method !== "GET") {
        firstUnknown = false;
        return send({ code: "fixture_response_lost" }, 503);
      }
      return send(v, status);
    };
    const conflict = () =>
      send(
        { code: "revision_conflict", message: "版本已变化，请读取后确认" },
        409,
      );
    if (path === "/api/media/reference-grants") return send(page([]));
    if (path === `/api/fluctlights/${fid}/world`)
      return send({
        world: {
          id: "studio-world",
          fluctlight_id: fid,
          name: "运行小镇",
          revision: 1,
        },
        active_binding: { world_id: "studio-world", revision: 1 },
        places: [{ id: "home-place", name: "书房", status: "active" }],
        npcs: [],
      });
    if (path === "/api/studio/resources" && method === "GET") {
      let rows = [...resources.values()].filter((r) =>
        url.searchParams.get("archived") === "true"
          ? r.status === "archived"
          : r.status !== "archived",
      );
      const kind = url.searchParams.get("kind"),
        q = url.searchParams.get("q");
      if (kind) rows = rows.filter((r) => r.kind === kind);
      if (q) rows = rows.filter((r) => r.name.includes(q));
      if (url.searchParams.get("published") === "true")
        rows = rows.filter((r) => r.published_version);
      return send(page(rows));
    }
    if (path === "/api/studio/resources" && method === "POST") {
      const r = {
        id: "studio-created-" + ++serial,
        owner_actor_id: owner,
        kind: body.kind,
        name: body.name.trim(),
        body: clone(body.body),
        revision: 1,
        draft_version: "draft:1",
        published_version: null,
        status: "draft",
        created_at: date,
        updated_at: date,
        referenced_by: [],
      };
      resources.set(r.id, r);
      return ack(r, 201);
    }
    const resourceMatch = path.match(
      /^\/api\/studio\/resources\/([^/]+)(?:\/(.*))?$/,
    );
    if (resourceMatch) {
      const id = decodeURIComponent(resourceMatch[1]),
        op = resourceMatch[2] || "",
        r = resources.get(id);
      if (!r) return send({ code: "not_found" }, 404);
      if (!op && method === "GET") return send(r);
      if (!op && method === "PUT") {
        if (body.expectedVersion !== r.draft_version) return conflict();
        r.revision++;
        r.draft_version = "draft:" + r.revision;
        r.name = body.name.trim();
        r.body = clone(body.body);
        return ack(r);
      }
      if (op === "versions" && method === "GET")
        return send(
          page(
            [...publications.values()]
              .filter((v) => v.id === id)
              .map((v) => ({ ...v, resource_id: id, published_at: date })),
          ),
        );
      if (op.startsWith("versions/") && method === "GET") {
        const v = publications.get(id + ":" + decodeURIComponent(op.slice(9)));
        return v ? send(v) : send({ code: "not_found" }, 404);
      }
      if (op === "publish" && method === "POST") {
        if (body.expectedRevision !== r.revision) return conflict();
        publish(r);
        r.revision++;
        return ack({
          id,
          revision: r.revision,
          published_version: r.published_version,
          status: r.status,
        });
      }
      if (op === "copy" && method === "POST") {
        if (body.expectedRevision !== r.revision) return conflict();
        const v = body.source==='draft'&&body.sourceVersion===r.draft_version?r:body.sourceVersion?publications.get(id+':'+body.sourceVersion):r;
        if(resourceRuntime&&(!v||!['draft','published'].includes(body.source)))return send({code:'source_version_not_found'},422);
        const copy = {
          ...clone(r),
          id: "studio-copy-" + ++serial,
          name: body.name,
          body: clone(v?.body || r.body),
          revision: 1,
          draft_version: "draft:1",
          published_version: null,
          status: "draft",
          referenced_by: [],
        };
        resources.set(copy.id, copy);
        return ack(copy);
      }
      if (
        (!op && method === "DELETE") ||
        (op === "restore" && method === "POST")
      ) {
        if (body.expectedRevision !== r.revision) return conflict();
        if(resourceRuntime&&!op&&r.referenced_by.length)return send({code:'resource_referenced'},409);
        r.status =
          op === "restore"
            ? r.published_version
              ? "published"
              : "draft"
            : "archived";
        r.revision++;
        return ack(r);
      }
      if (op === "apply-preview" && method === "POST") {
        const v = publications.get(id + ":" + body.resourceVersion);
        if (!v) return send({ code: "not_found" }, 404);
        if (v.kind === "character_template" && !v.body.initialization)
          return send({
            target_kind: "foundation",
            preparation_required: true,
            create_required: false,
            diff: [],
            instance_revision: 0,
            runtime_revision: 0,
            semantics: "先解析已发布文本，再审阅完整定义。",
          });
        if (resourceRuntime || v.kind === "world" && worldRuntime) {
          const result = (resourceRuntime||worldRuntime)(v, body, true);
          return send(result.error || result.value, result.status || 200);
        }
        const target = {
          world: "world",
          place: "world_place",
          item: "world_item",
          outfit: "wardrobe_outfit",
          npc: "world_npc",
          event_template: "world_event_template",
          visual_style: "visual_brief",
          character_template: "foundation",
          persona_fragment: "foundation",
        }[v.kind];
        return send({
          target_kind: target,
          create_required: true,
          diff: Object.entries(v.body)
            .filter(([k]) => k !== "schema")
            .map(([field, to]) => ({ field, from: null, to })),
          instance_revision: 0,
          runtime_revision: 1,
          world_id: "studio-world",
          world_binding_revision: 1,
          ...(v.kind === "outfit"
            ? { profile_id: "profile-1", wardrobe_revision: 1, members: [] }
            : {}),
        });
      }
      if (op === "apply" && method === "POST") {
        const v = publications.get(id + ":" + body.resourceVersion);
        if (!v) return send({ code: "not_found" }, 404);
        if (resourceRuntime || v.kind === "world" && worldRuntime) {
          if (scenario === "runtime-rejected") return send({ code: "invalid_request", message: "受控应用拒绝" }, 422);
          const result = (resourceRuntime||worldRuntime)(v, body);
          if (result.error) return send(result.error, result.status);
          if (originalKey) runtimeCommands.set(originalKey, { path, method, body: clone(body) });
          const ref = { fluctlight_id: body.fluctlightId, runtime_id: result.value.id,
            running_version: v.version, instance_revision: result.value.runtime_revision??result.value.instance_revision, status: result.value.status, target_kind:result.value.target_kind||"world" };
          r.referenced_by = r.referenced_by.filter(ref => ref.fluctlight_id !== body.fluctlightId || ref.runtime_id !== result.value.id);
          r.referenced_by.push(ref);
          if (scenario === "runtime-pending") {
            if (originalKey) receipts.set(originalKey, clone(result.value));
            await new Promise(resolve => setTimeout(resolve, 1200));
          }
          if (scenario === "runtime-unknown" && firstUnknown) {
            firstUnknown = false;
            if (originalKey) receipts.set(originalKey, clone(result.value));
            return send({ code: "fixture_response_lost" }, 503);
          }
          return ack(result.value);
        }
        const foundation = ["character_template", "persona_fragment"].includes(
          v.kind,
        );
        const result = {
          id: "studio-application-" + ++serial,
          resource_id: id,
          resource_version: body.resourceVersion,
          instance_revision: 1,
          runtime_revision: 2,
          applied: !foundation,
          status: foundation ? "proposed" : "applied",
          ...(foundation
            ? {
                proposal_id: "studio-foundation-proposal",
                target_kind: "foundation",
                fluctlight_id: body.fluctlightId,
              }
            : {}),
        };
        r.referenced_by.push({
          id: result.id,
          fluctlight_id: body.fluctlightId,
          running_version: body.resourceVersion,
          status: result.status,
        });
        return ack(result);
      }
    }
    if (path === "/api/studio/jobs" && method === "GET")
      return send(
        page(
          [...jobs.values()].filter(
            (j) =>
              !url.searchParams.get("resource_id") ||
              j.resource_id === url.searchParams.get("resource_id"),
          ),
        ),
      );
    if (path === "/api/studio/jobs" && method === "POST") {
      const r = resources.get(body.resourceId);
      if (!r || r.revision !== body.resourceRevision) return conflict();
      const j = {
        id: "studio-job-" + ++serial,
        owner_actor_id: owner,
        resource_id: r.id,
        resource_revision: r.revision,
        kind: body.kind,
        snapshot: clone(body),
        source_digest: "fixture-source-" + serial,
        status: "queued",
        revision: 1,
        latest_attempt: 1,
        result: {},
        created_at: date,
        updated_at: date,
        attempts: [],
        life_write: false,
      };
      Object.defineProperty(j,'fixtureResourceKind',{value:r.kind});
      jobs.set(j.id, j);
      return ack(j, 201);
    }
    const jobMatch = path.match(/^\/api\/studio\/jobs\/([^/]+)(?:\/(.*))?$/);
    if (jobMatch) {
      const id = decodeURIComponent(jobMatch[1]),
        op = jobMatch[2] || "",
        j = jobs.get(id);
      if (!j) return send({ code: "not_found" }, 404);
      if (!op && method === "GET") {
        if (autoJobs) completeJob(j);
        return send(j);
      }
      if (method === "POST") {
        if (body.expectedRevision !== j.revision) return conflict();
        if(op==='resume-reviewed'){
          const attempt=j.attempts.find(row=>row.attempt===j.latest_attempt),media=j.media_requests?.find(row=>row.id===attempt?.output.media_intent_id&&row.workflow_id===attempt.output.workflow_id);
          if(body.submissionReviewed!==true||!media?.review_ready)return send({code:'media_submission_review_required'},409);
          if(!['failed','running'].includes(j.status)||body.expectedAttempt!==j.latest_attempt||body.expectedMediaRevision!==media.revision||!media.submission_uncertain)return send({code:'studio_media_review_stale'},409);
          if(['retry','retry_accepted','reject'].includes(media.quality_verdict))return send({code:'media_quality_rejected'},409);
          const workflow='reviewed-media-workflow-'+j.id;attempt.provenance.submission_review={previous_workflow_id:media.workflow_id,asset_id:'asset_'+media.id,reason:body.reason};Object.assign(media,{workflow_id:workflow,status:'reviewed_ready',submission_uncertain:false,revision:media.revision+1});Object.assign(attempt,{status:'running',finished_at:null,error_code:null,output:{...attempt.output,workflow_id:workflow}});Object.assign(j,{status:'running',error_code:null,submission_uncertain:false,revision:j.revision+1,result:clone(attempt.output)});return ack(j);
        }
        if (op === "retry") {
          if(resourceRuntime&&j.status!=='failed')return send({code:'job_retry_not_allowed'},422);
          j.status = "queued";
          if(resourceRuntime){j.latest_attempt++;j.error_code=null;}
          j.revision++;
          return ack(j);
        }
        if (op === "discard") {
          j.status = "discarded";
          j.revision++;
          return ack(j);
        }
        if (op === "save-material") {
          const m = {
            id: "studio-material-" + ++serial,
            job_id: id,
            resource_id: j.resource_id,
            owner_actor_id: owner,
            source_digest: j.source_digest,
            label: "创作片段",
            text: j.result.text || null,
            asset_id: j.result.asset_id || null,
            revision: 1,
            released_at: null,
            created_at: date,
          };
          if(resourceRuntime&&j.status!=='completed')return send({code:'job_material_not_available'},422);
          materials.set(m.id, m);
          materialHistories.set(m.id,[{id:'retention-'+ ++serial,operation:'retain',revision:1,created_at:date,reason:body.reason,after_value:clone(m)}]);
          return ack({
            id: m.id,
            job_id: id,
            resource_id: j.resource_id,
            status: "saved",
            life_write: false,
          });
        }
      }
    }
    if (path === "/api/studio/materials" && method === "GET")
      return send(
        page(
          [...materials.values()].filter(
            (m) =>
              (!url.searchParams.get("resource_id") ||
                m.resource_id === url.searchParams.get("resource_id")) &&
              (url.searchParams.get("released") === "true"
                ? !!m.released_at
                : !m.released_at),
          ),
        ),
      );
    const materialMatch = path.match(
      /^\/api\/studio\/materials\/([^/]+)(?:\/(.*))?$/,
    );
    if (materialMatch) {
      const m = materials.get(decodeURIComponent(materialMatch[1])),
        op = materialMatch[2] || "";
      if (!m) return send({ code: "not_found" }, 404);
      if (!op && method === "GET") return send(m);
      if (op === "history")
        return send(page(resourceRuntime?(materialHistories.get(m.id)||[]):[{operation:m.released_at?'release':'retain',revision:m.revision,created_at:date,reason:'隔离样本'}]));
      if (["retain", "release"].includes(op) && method === "POST") {
        if (body.expectedRevision !== m.revision) return conflict();
        const before=clone(m);
        m.revision++;
        m.released_at = op === "release" ? date : null;
        if(resourceRuntime)materialHistories.get(m.id).unshift({id:'retention-'+ ++serial,operation:op,revision:m.revision,created_at:date,reason:body.reason,before_value:before,after_value:clone(m)});
        return ack(m);
      }
    }
    return false;
  }
  return {
    handler,
    resources,
    publications,
    jobs,
    materials,
    materialHistories,
    calls,
    completeJob,
  };
}
