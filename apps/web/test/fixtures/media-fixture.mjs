// Task-owned isolated media/visual transport; never imported by production.
export function mediaFixture({
  owner = "media-owner",
  scenario = "normal",
  defaultFid = "A",
  onAvatar,
  externalWorld = false,
  externalInventory = false,
  readInventoryItem,
  readPlace,
  journeys = false,
} = {}) {
  const clone = (v) => JSON.parse(JSON.stringify(v)),
    calls = [],
    stores = new Map(),
    assets = new Map(),
    uploads = new Map(),
    uploadedBytes = new Map(),
    receipts = new Map(),
    grants = new Map(),
    deletions = new Map(),
    reads = new Map(),
    lost = new Set();
  let seq = 10;
  const date = "2026-10-28T03:00:00.000Z";
  function asset(
    id,
    title,
    origin = "owner_upload",
    fid = null,
    kind = "image",
  ) {
    const a = {
      id,
      title,
      source_filename:
        title +
        "." +
        (kind === "image" ? "png" : kind === "audio" ? "mp3" : "mp4"),
      kind,
      origin,
      fluctlight_id: fid,
      byte_size: 10240,
      sha256: "a".repeat(64),
      version: "version-" + id,
      asset_revision: 3,
      metadata_revision: 1,
      hidden: false,
      status: "ready",
      readable: true,
      read_state: "readable",
      url: "/api/media/" + id,
      created_at: date,
      factual: false,
      label: "隔离样本·非事实",
      source_state: origin === "owner_upload" ? "owner_original" : "recorded",
      source_snapshot: {
        origin,
        description: "隔离API样本，不是实际生成或生活事实。",
      },
    };
    assets.set(id, a);
    return a;
  }
  if (scenario !== "empty") {
    asset("replica-landscape", "午后的窗边");
    asset("replica-unused", "雨后的街角");
    asset("replica-forest", "林间的微光", "studio");
    const audio = asset(
      "replica-audio",
      "尚未就绪的声音",
      "owner_upload",
      null,
      "audio",
    );
    Object.assign(audio, {
      status: "unavailable",
      readable: false,
      read_state: "storage_not_configured",
      url: null,
    });
  }
  function state(fid = defaultFid) {
    if (!stores.has(fid)) {
      const empty = scenario === "empty",
        canonical = empty ? null : fid + "-replica-canonical",
        candidate = empty ? null : fid + "-replica-candidate",
        generatedAvatar = empty ? null : fid + "-replica-avatar";
      if (canonical) asset(canonical, "已接受的规范参考", "fluctlight", fid);
      if (candidate) asset(candidate, "当前视觉候选", "fluctlight", fid);
      if (generatedAvatar) asset(generatedAvatar, "已审核头像", "fluctlight", fid);
      const avatarReview = generatedAvatar ? { id: fid + "-avatar-review", kind: "avatar", visual_revision: 1, revision: 1, candidate_asset_id: generatedAvatar, reference_asset_id: canonical, media_intent_id: "intent-" + fid + "-avatar-review", status: "accepted", media_status: "completed", review_source: "vision", review_data: {}, feedback: "", created_at: date, updated_at: date } : null;
      const brief = {
        fluctlight_id: fid,
        revision: empty ? 0 : 2,
        brief: empty
          ? null
          : {
              appearance: "深色短发，自然清晰的轮廓。",
              clothing: "低饱和日常衣物，以实际穿着为准。",
              constraints: "保持面部特征和身体比例。",
              references: "柔和自然光。",
              source_resource_id: null,
              unknown_extension: { preserve: true },
            },
      };
      const visual = {
        schema_version: "visual-identity.v1",
        fluctlight_id: fid,
        status: empty ? "missing" : "ready",
        current_revision: empty ? 0 : 1,
        identity_snapshot: { name: "林青", frozen: true },
        renderer_constraints: { keep_unknown: { enabled: true } },
        canonical_asset_id: canonical,
        character_sheet_asset_id: null,
        generated_reviews: avatarReview
          ? {
              avatar: avatarReview,
              ...(scenario === "accept" || scenario === "rich"
                ? {
                    character_sheet: {
                      id: fid + "-sheet-review",
                      kind: "character_sheet",
                      visual_revision: 1,
                      revision: 1,
                      candidate_asset_id: candidate,
                      reference_asset_id: canonical,
                      media_intent_id: "intent-" + fid + "-sheet-review",
                      status: "awaiting_review",
                      media_status: "completed",
                      review_source: "vision",
                      review_data: {},
                      feedback: "",
                      created_at: date,
                      updated_at: date,
                    },
                  }
                : {}),
            }
          : {},
        session: empty
          ? null
          : {
              id: fid + "-visual-session",
              status: "awaiting_review",
              last_error: null,
              current_attempt: 2,
              created_at: date,
              task_id: "task-" + fid + "-visual",
              attempts: [
                {
                  id: fid + "-attempt-one",
                  attempt_number: 1,
                  status: "accepted",
                  candidate_asset_id: canonical,
                  decision: "accepted",
                  brief_revision: 1,
                  created_at: date,
                  review: { source: "manual", summary: "原规范已接受。" },
                },
                {
                  id: fid + "-attempt-two",
                  attempt_number: 2,
                  status: "awaiting_review",
                  candidate_asset_id: candidate,
                  decision: null,
                  brief_revision: 2,
                  created_at: date,
                  review: null,
                },
              ],
            },
      };
      stores.set(fid, {
        brief,
        briefHistory: empty
          ? []
          : [
              {
                id: "brief-history-" + fid,
                revision: 2,
                reason: "完善初始参考",
                before_value: {},
                after_value: clone(brief.brief),
                created_at: date,
              },
            ],
        visual,
        timeline: empty
          ? []
          : [
              {
                id: "visual-record-" + fid,
                stage: "accepted",
                status: "completed",
                summary: "已接受初始规范参考",
                asset_ids: [canonical],
                occurred_at: date,
                review: { source: "manual", summary: "保留实际观察。" },
              },
            ],
        avatar: {
          fluctlight_id: fid,
          revision: 1,
          mode: "canonical",
          selection: null,
          avatar: generatedAvatar
            ? { asset_id: generatedAvatar, url: "/api/media/" + generatedAvatar }
            : null,
          read_state: generatedAvatar ? "readable" : "not_configured",
          visual_revision: empty ? 0 : 1,
          reference_available: !!canonical,
          generation: avatarReview,
        },
        generatedAvatarAssetId: generatedAvatar,
        generatedReviewRecords: new Map(avatarReview ? [[avatarReview.id, avatarReview]] : []),
        avatarHistory: [],
        requests: new Map(
          scenario === "accept" || scenario === "rich"
            ? [
                [
                  fid + "-media-req-done",
                  {
                    reads: 3,
                    request: {
                      id: fid + "-media-req-done",
                      kind: "media_generation",
                      fluctlight_id: fid,
                      status: "completed",
                      payload: { prompt: "晴天街角的咖啡店，柔和自然光", mode: "scene" },
                      created_at: date,
                      updated_at: date,
                    },
                    media: {
                      id: "intent-" + fid + "-done",
                      status: "completed",
                      workflow_id: "workflow-fixture-done",
                      source: {},
                    },
                    asset: canonical ? assets.get(canonical) : null,
                  },
                ],
                [
                  fid + "-media-req-failed",
                  {
                    reads: 1,
                    request: {
                      id: fid + "-media-req-failed",
                      kind: "media_generation",
                      fluctlight_id: fid,
                      status: "failed",
                      error_code: "comfyui_workflow_error",
                      error_message: "生图节点执行超时，请检查模板参数",
                      payload: { prompt: "夜景雨巷写生，水彩质感", mode: "scene" },
                      created_at: date,
                      updated_at: date,
                    },
                    media: {
                      id: "intent-" + fid + "-failed",
                      status: "failed",
                      workflow_id: "workflow-fixture-failed",
                      source: {},
                    },
                    asset: null,
                  },
                ],
                [
                  fid + "-media-req-running",
                  {
                    reads: 0,
                    request: {
                      id: fid + "-media-req-running",
                      kind: "media_generation",
                      fluctlight_id: fid,
                      status: "running",
                      payload: { prompt: "书桌前的清晨阳光与茶杯", mode: "scene" },
                      created_at: date,
                      updated_at: date,
                    },
                    media: {
                      id: "intent-" + fid + "-running",
                      status: "running",
                      workflow_id: "workflow-fixture-running",
                      source: {},
                    },
                    asset: null,
                  },
                ],
              ]
            : [],
        ),
        visualReads: 0,
      });
    }
    return stores.get(fid);
  }
  state(defaultFid);
  const addGrant = (assetId, targetId = defaultFid) => {
    const a = assets.get(assetId),
      g = {
        id: "grant-" + ++seq,
        owner_actor_id: owner,
        asset_id: assetId,
        asset_version: a.version,
        asset_revision: a.asset_revision,
        sha256: a.sha256,
        byte_size: a.byte_size,
        mime_type: "image/png",
        target_scope: "fluctlight",
        target_id: targetId,
        purpose: "scene",
        provenance: "owner_explicit_unverified_content",
        status: "active",
        revision: 1,
        created_at: date,
      };
    grants.set(g.id, g);
    return g;
  };
  if (scenario !== "empty") addGrant("replica-landscape");
  async function handler({ path, method, body = {}, url, json, res, photoItem }) {
    const photo=path.match(/^\/api\/fluctlights\/([^/]+)\/wardrobe\/items\/([^/]+)\/photos$/);
    if(photo&&method==='POST'&&readInventoryItem){
      const fid=decodeURIComponent(photo[1]),item=readInventoryItem(fid,decodeURIComponent(photo[2]));
      if(!item||item.archived_at){json(res,{code:'inventory_item_not_found',message:'原图片物品不可读取'},404);return true;}
      if(body.expectedItemRevision!==item.revision){json(res,{code:'revision_conflict',message:'原图片物品版本已变化'},409);return true;}
      const target='/api/fluctlights/'+encodeURIComponent(fid)+'/media-generations';
      return handler({path:target,method,body:{...body,itemId:item.id},url:new URL(target,url),json,res,photoItem:item.id});
    }
    const scoped = path.match(
        /^\/api\/fluctlights\/([^/]+)\/(visual-brief|visual-identity|visual-sessions|visual-assets|display-avatar|media-generations)(?:\/(.*))?$/,
      ),
      fid = scoped ? decodeURIComponent(scoped[1]) : null,
      s = scoped ? state(fid) : null;
    if (!externalWorld && /^\/api\/fluctlights\/[^/]+\/world$/.test(path)) {
      const f = decodeURIComponent(path.split("/")[3]);
      json(res, {
        world: { id: f + "-world", fluctlight_id: f },
        places: [
          {
            id: f + "-window",
            world_id: f + "-world",
            name: "窗边",
            status: "active",
            revision: 4,
          },
        ],
      });
      return true;
    }
    if (
      !externalInventory &&
      /^\/api\/fluctlights\/[^/]+\/wardrobe$/.test(path)
    ) {
      json(res, { worn_items: [], used_items: [], revision: 1 });
      return true;
    }
    if (
      !externalInventory &&
      /^\/api\/fluctlights\/[^/]+\/inventory(?:\/items\/[^/]+)?$/.test(path)
    ) {
      const f = decodeURIComponent(path.split("/")[3]),
        item = {
          id: f + "-coat",
          description: "登记的针织开衫",
          fluctlight_id: f,
          revision: 5,
          status: "active",
          slot: "outerwear",
          category: "outerwear",
        };
      json(
        res,
        path.split("/").length > 6 ? item : { items: [item], next_cursor: "" },
      );
      return true;
    }
    if (path === "/api/studio/resources" && method === "GET") {
      json(res, {
        items: [
          {
            id: "media-style-resource",
            name: "窗边的视觉风格",
            kind: "visual_style",
            revision: 1,
            status: "active",
          },
        ],
        next_cursor: "",
      });
      return true;
    }
    if (
      !scoped &&
      !/^\/api\/(media$|media-library|media-assets\/|media-reference-grants|media-deletions\/|media-uploads\/)/.test(
        path,
      )
    )
      return false;
    calls.push({
      method,
      path,
      query: Object.fromEntries(url.searchParams),
      body: clone(body),
    });
    const send = (value, status = 200) => {
        json(res, clone(value), status);
        return true;
      },
      error = (code, status = 409) => send({ code, message: code }, status),
      page = (rows, cursor, key) => {
        const offset = cursor ? Number(cursor.split(":").at(-1)) : 0;
        return {
          items: rows.slice(offset, offset + 3),
          next_cursor: offset + 3 < rows.length ? key + ":" + (offset + 3) : "",
        };
      };
    const replay = () => {
      const p = receipts.get(body.idempotencyKey);
      return !p
        ? null
        : p.path !== path || p.body !== JSON.stringify(body)
          ? error("idempotency_conflict")
          : send(p.result);
    };
    if(path==='/api/media-uploads/by-key'&&method==='GET'){
      const record=uploads.get(url.searchParams.get('key'));
      return record?send({...record,asset:assets.get(record.asset_id)}):error('media_upload_not_found',404);
    }
    if(path==='/api/media'&&method==='POST'){
      const file=body.file,key=body.idempotencyKey;
      if(!key||!file?.bytes||file.size<=0||file.size>64*1024*1024)return error('media_upload_invalid',422);
      const previous=uploads.get(key);
      if(previous&&(previous.filename!==file.name||previous.sha256!==file.sha256||previous.byte_size!==file.size))return error('media_upload_key_reused');
      let row=previous&&assets.get(previous.asset_id);
      if(!row){row=asset('uploaded-'+ ++seq,file.name,'owner_upload',null,String(body.mime||file.type).split('/')[0]);
        Object.assign(row,{source_filename:file.name,mime_type:body.mime||file.type,sha256:file.sha256,byte_size:file.size,created_at:new Date().toISOString()});
        uploadedBytes.set(row.id,{bytes:file.bytes,mime:row.mime_type});
        uploads.set(key,{id:'upload-'+seq,status:'ready',asset_id:row.id,filename:file.name,mime_type:row.mime_type,byte_size:row.byte_size,sha256:row.sha256,revision:1,error_code:null,created_at:row.created_at,asset_status:'ready'});
      }
      return send({upload_id:uploads.get(key).id,asset_id:row.id,url:row.url,status:'ready',origin:'owner_upload',version:row.version,kind:row.kind,mime_type:row.mime_type,byte_size:row.byte_size,sha256:row.sha256,factual:false,uploaded_by:'owner',label:row.label,replayed:!!previous});
    }
    const accept = (value, type) => {
      receipts.set(body.idempotencyKey, {
        path,
        body: JSON.stringify(body),
        result: clone(value),
      });
      if (scenario === "unknown" && !lost.has(type)) {
        lost.add(type);
        return error("request_failed", 503);
      }
      return send(value);
    };
    if (method === "GET") {
      const key = scoped
        ? scoped[2]
        : path === "/api/media-library"
          ? "library"
          : "";
      if (key) {
        const count = (reads.get(key) || 0) + 1;
        reads.set(key, count);
        if (scenario === "loading" && count === 1)
          await new Promise((r) => setTimeout(r, 4500));
        if (scenario === "failure" && count === 1)
          return error("request_failed", 503);
      }
      if (
        scenario === "readback" &&
        receipts.size &&
        !lost.has("readback") &&
        path.startsWith("/api/media-assets/")
      ) {
        lost.add("readback");
        return error("request_failed", 503);
      }
    }
    if (path === "/api/media-library") {
      const f = url.searchParams;
      let rows = [...assets.values()].filter(
        (a) =>
          a.status !== "deleted" &&
          a.hidden === (f.get("hidden") === "true") &&
          (!f.get("kind") || a.kind === f.get("kind")) &&
          (!f.get("fluctlightId") ||
            a.fluctlight_id === f.get("fluctlightId")) &&
          (!f.get("scope") ||
            f.get("scope") === "all" ||
            a.origin === f.get("scope")) &&
          (a.title + " " + a.source_filename)
            .toLowerCase()
            .includes((f.get("q") || "").toLowerCase()),
      );
      return send(page(rows, f.get("cursor"), "media"));
    }
    const assetMatch = path.match(
      /^\/api\/media-assets\/([^/]+)(?:\/(references))?$/,
    );
    if (assetMatch) {
      const id = decodeURIComponent(assetMatch[1]),
        a = assets.get(id);
      if (!a) return error("not_found", 404);
      if (assetMatch[2]) {
        const refs = [];
        for (const [f, st] of stores) {
          if (st.visual.canonical_asset_id === id)
            refs.push({
              id: "reference-visual-" + f,
              fluctlight_id: f,
              target_type: "visual_identity",
              target_id: f,
            });
          if (
            st.visual.session?.attempts.some((r) => r.candidate_asset_id === id)
          )
            refs.push({
              id: "reference-attempt-" + f,
              fluctlight_id: f,
              target_type: "visual_attempt",
              target_id: f,
            });
          if (st.avatar.selection?.asset_id === id)
            refs.push({
              id: "reference-avatar-" + f,
              fluctlight_id: f,
              target_type: "display_avatar",
              target_id: f,
            });
        }
        for (const g of grants.values())
          if (g.asset_id === id && g.status === "active")
            refs.push({
              id: "reference-" + g.id,
              fluctlight_id: g.target_scope === "fluctlight" ? g.target_id : "",
              target_type: "model_reference_grant",
              target_id: g.id,
            });
        return send({
          ...page(refs, url.searchParams.get("cursor"), "refs"),
          reference_count: refs.length,
        });
      }
      if (method === "DELETE") {
        const hit = replay();
        if (hit) return hit;
        if (body.expectedAssetRevision !== a.asset_revision)
          return error("revision_conflict");
        const protectedRef =
          [...stores.values()].some(
            (st) =>
              st.visual.canonical_asset_id === id ||
              st.visual.session?.attempts.some(
                (v) => v.candidate_asset_id === id,
              ) ||
              st.avatar.selection?.asset_id === id,
          ) ||
          [...grants.values()].some(
            (g) => g.asset_id === id && g.status === "active",
          );
        if (protectedRef) return error("media_asset_referenced");
        const d = {
          id: "deletion-" + ++seq,
          asset_id: id,
          status: scenario === "delete-failure" ? "failed" : "pending",
          revision: 1,
          attempt: 1,
          workflow_id: "delete-workflow-" + seq,
          task_id: "delete-task-" + seq,
          error_code:
            scenario === "delete-failure" ? "storage_unavailable" : null,
          execution_status:
            scenario === "delete-failure" ? "failed" : "pending",
          execution_error_code: null,
          created_at: date,
          updated_at: date,
          deleted_at: null,
          reads: 0,
        };
        deletions.set(d.id, d);
        Object.assign(a, {
          status: "tombstoned",
          read_state: "tombstoned",
          readable: false,
          asset_revision: a.asset_revision + 1,
          deletion_id: d.id,
          url: null,
        });
        return accept(d, "delete");
      }
      if (method === "GET") return send(a);
      const hit = replay();
      if (hit) return hit;
      if (
        body.expectedAssetRevision !== a.asset_revision ||
        body.expectedMetadataRevision !== a.metadata_revision
      )
        return error("revision_conflict");
      if (scenario === "conflict" && !lost.has("metadata-conflict")) {
        lost.add("metadata-conflict");
        a.metadata_revision++;
        return error("revision_conflict");
      }
      Object.assign(a, {
        title: body.title,
        hidden: body.hidden,
        metadata_revision: a.metadata_revision + 1,
      });
      return accept(a, "metadata");
    }
    if (path === "/api/media-reference-grants") {
      if (method === "GET")
        return send(
          page(
            [...grants.values()].filter(
              (g) =>
                (!url.searchParams.get("asset_id") ||
                  g.asset_id === url.searchParams.get("asset_id")) &&
                (!url.searchParams.get("target_id") ||
                  g.target_id === url.searchParams.get("target_id")) &&
                (!url.searchParams.get("target_scope") ||
                  g.target_scope === url.searchParams.get("target_scope")) &&
                g.status === (url.searchParams.get("status") || "active"),
            ),
            url.searchParams.get("cursor"),
            "grants",
          ),
        );
      const hit = replay();
      if (hit) return hit;
      const a = assets.get(body.assetId);
      if (
        !a ||
        !a.readable ||
        a.kind !== "image" ||
        a.asset_revision !== body.expectedAssetRevision
      )
        return error("media_reference_source_changed");
      if (!body.confirm) throw Error("Missing explicit reference confirmation");
      const g = {
        ...addGrant(a.id, body.targetId),
        target_scope: body.targetScope,
        purpose: body.purpose,
      };
      grants.set(g.id, g);
      return accept(g, "grant");
    }
    const gm = path.match(
      /^\/api\/media-reference-grants\/([^/]+)(?:\/(.*))?$/,
    );
    if (gm) {
      const g = grants.get(decodeURIComponent(gm[1]));
      if (!g) return error("not_found", 404);
      if (method === "GET")
        return send(
          gm[2]
            ? {
                items:
                  gm[2] === "uses"
                    ? []
                    : [
                        {
                          id: "grant-history",
                          revision: g.revision,
                          after_value: g,
                          reason: "隔离样本授权历史",
                        },
                      ],
                next_cursor: "",
              }
            : g,
        );
      const hit = replay();
      if (hit) return hit;
      if (body.expectedRevision !== g.revision)
        return error("revision_conflict");
      g.status = "revoked";
      g.revision++;
      return accept(g, "revoke");
    }
    const dm = path.match(/^\/api\/media-deletions\/([^/]+)(?:\/retry)?$/);
    if (dm) {
      const d = deletions.get(dm[1]);
      if (!d) return error("not_found", 404);
      if (method === "GET") {
        d.reads++;
        if (d.status !== "failed" && d.reads >= 3) {
          d.status = "deleted";
          const a = assets.get(d.asset_id);
          a.status = "deleted";
          a.readable = false;
          a.read_state = "deleted";
        }
        return send(d);
      }
      const hit = replay();
      if (hit) return hit;
      if (body.expectedRevision !== d.revision)
        return error("revision_conflict");
      Object.assign(d, {
        status: "pending",
        revision: d.revision + 1,
        attempt: d.attempt + 1,
        reads: 0,
        execution_status: "pending",
      });
      return accept(d, "delete-retry");
    }
    if (!scoped) return false;
    const kind = scoped[2],
      tail = scoped[3] || "";
    if (kind === "visual-brief") {
      if (method === "GET")
        return send(
          tail === "history"
            ? page(
                s.briefHistory,
                url.searchParams.get("cursor"),
                "brief-history",
              )
            : s.brief,
        );
      const hit = replay();
      if (hit) return hit;
      if (body.expectedRevision !== s.brief.revision)
        return error("visual_brief_conflict");
      const before = clone(s.brief.brief);
      s.brief.brief = {
        ...s.brief.brief,
        ...Object.fromEntries(
          ["appearance", "clothing", "constraints", "references"].map((k) => [
            k,
            body[k],
          ]),
        ),
      };
      s.brief.revision++;
      s.briefHistory.unshift({
        id: "brief-history-" + ++seq,
        revision: s.brief.revision,
        before_value: before,
        after_value: clone(s.brief.brief),
        reason: body.reason,
        created_at: date,
      });
      return accept(s.brief, "brief");
    }
    if (kind === "visual-identity") {
      if (method === "GET") {
        if (tail === "timeline")
          return send(
            page(s.timeline, url.searchParams.get("cursor"), "timeline"),
          );
        if (s.visual.session?.status === "queued" && ++s.visualReads >= 2) {
          const vs = s.visual.session;
          const a = asset(
            fid + "-replica-candidate-" + vs.current_attempt,
            "新视觉候选",
            "fluctlight",
            fid,
          );
          vs.attempts.push({
            id: "attempt-" + ++seq,
            attempt_number: vs.current_attempt,
            status: "awaiting_review",
            candidate_asset_id: a.id,
            decision: null,
            brief_revision: s.brief.revision,
            created_at: date,
          });
          vs.status = "awaiting_review";
        }
        if (
          s.visual.session?.status === "character_sheet_pending" &&
          ++s.visualReads >= 3
        ) {
          for (const [kind, name] of [["character_sheet", "角色设定图"], ["avatar", "独立头像"]]) {
            const review = s.visual.generated_reviews?.[kind];
            if (review?.status !== "generating") continue;
            const a = asset(fid + "-replica-" + kind + "-" + review.id, name, "fluctlight", fid);
            Object.assign(review, { candidate_asset_id: a.id, status: "awaiting_review", media_status: "completed", revision: 1 });
          }
        }
        return send(s.visual);
      }
      const hit = replay();
      if (hit) return hit;
      if (
        body.expectedVisualRevision !== s.visual.current_revision ||
        body.expectedBriefRevision !== s.brief.revision
      )
        return error("visual_generation_conflict");
      const occupied =
          !!s.visual.session &&
          [
            "awaiting_review",
            "queued",
            "running",
            "character_sheet_pending",
          ].includes(s.visual.session.status),
        id = "visual-generation-" + ++seq;
      if (!occupied) {
        s.visual.session = {
          id: "session-" + seq,
          status: "queued",
          current_attempt: 1,
          attempts: [],
          created_at: date,
          task_id: "task-session-" + seq,
        };
      }
      const r = {
        fluctlight_id: fid,
        request_id: id,
        request: {
          id,
          status: occupied ? "pending" : "queued",
          ...(!occupied ? { session_id: s.visual.session.id } : {}),
        },
        status: occupied ? "pending" : "queued",
        brief_revision: s.brief.revision,
        audit_id: "visual-audit",
        ...(!occupied
          ? {
              session_id: s.visual.session.id,
              task_id: s.visual.session.task_id,
            }
          : {}),
      };
      return accept(r, "visual-generate");
    }
    if (kind === "visual-sessions") {
      const hit = replay();
      if (hit) return hit;
      const sid = tail.split("/")[0],
        v = s.visual,
        session = v.session,
        attempt = session?.attempts.find(
          (a) => a.attempt_number === session.current_attempt,
        );
      if (
        session?.id !== sid ||
        session.current_attempt !== body.expectedAttempt ||
        v.current_revision !== body.expectedVisualRevision ||
        attempt?.decision
      )
        return error("visual_review_conflict");
      attempt.decision = body.decision;
      attempt.review = { source: "manual", ...clone(body) };
      const r = {
        fluctlight_id: fid,
        session_id: sid,
        operation_id: "review-" + ++seq,
        replayed: false,
        result: {
          session_id: sid,
          attempt: body.expectedAttempt,
          decision: body.decision,
          candidate_asset_id: attempt.candidate_asset_id,
        },
      };
      if (body.decision === "accepted") {
        v.canonical_asset_id = attempt.candidate_asset_id;
        v.current_revision++;
        v.character_sheet_asset_id = null;
        s.generatedAvatarAssetId = null;
        v.generated_reviews = {};
        for (const kind of ["character_sheet", "avatar"]) {
          const review = { id: "derived-review-" + ++seq, kind, visual_revision: v.current_revision, revision: 0, candidate_asset_id: null, reference_asset_id: s.visual.canonical_asset_id, status: "generating", media_status: "pending", review_source: null, review_data: {}, feedback: "", created_at: date, updated_at: date };
          v.generated_reviews[kind] = review;
          review.media_intent_id = "intent-" + review.id;
          s.generatedReviewRecords.set(review.id, review);
        }
        s.visualReads = 0;
        session.status = "character_sheet_pending";
        Object.assign(r.result, {
          status: "character_sheet_pending",
          canonical_asset_id: attempt.candidate_asset_id,
          character_sheet_media_intent_id: "sheet-intent-" + seq,
        });
      } else {
        session.current_attempt++;
        session.status = "queued";
        s.visualReads = 0;
        r.result.status = "regenerating";
        r.result.next_attempt = session.current_attempt;
      }
      s.timeline.unshift({
        id: r.operation_id,
        stage: body.decision,
        status: session.status,
        summary: body.summary || body.feedback || "",
        asset_ids: [attempt.candidate_asset_id],
        review: attempt.review,
        occurred_at: date,
      });
      return accept(r, "review");
    }
    if (kind === "visual-assets") {
      const reviewId = tail.split("/")[0];
      const review = s.generatedReviewRecords.get(reviewId);
      if (!review) return error("not_found", 404);
      if (method === "GET") return send({ ...review, fluctlight_id: fid });
      const hit = replay();
      if (hit) return hit;
      if (s.visual.current_revision !== body.expectedVisualRevision || review.revision !== body.expectedReviewRevision || review.status !== "awaiting_review") return error("visual_review_conflict");
      review.status = body.decision === "accepted" ? "accepted" : "rejected";
      review.review_source = "manual";
      review.feedback = body.feedback || "";
      review.revision++;
      const result = { id: review.id, fluctlight_id: fid, kind: review.kind, decision: body.decision, candidate_asset_id: review.candidate_asset_id, visual_revision: review.visual_revision, status: review.status };
      if (body.decision === "accepted" && review.kind === "avatar") s.generatedAvatarAssetId = review.candidate_asset_id;
      if (body.decision === "accepted" && review.kind === "character_sheet") {
        s.visual.character_sheet_asset_id = review.candidate_asset_id;
        s.visual.session.status = "completed";
      }
      if (body.decision === "regenerate") {
        const next = { id: "derived-review-" + ++seq, kind: review.kind, visual_revision: s.visual.current_revision, revision: 0, candidate_asset_id: null, reference_asset_id: s.visual.canonical_asset_id, status: "generating", media_status: "pending", review_source: null, review_data: {}, feedback: "", created_at: date, updated_at: date };
        next.media_intent_id = "intent-" + next.id;
        s.generatedReviewRecords.set(next.id, next);
        s.visual.generated_reviews[review.kind] = next;
        result.next_intent_id = "intent-" + next.id;
        s.visualReads = 0;
      }
      return accept(result, "derived-review");
    }
    if (kind === "display-avatar") {
      if (method === "GET") {
        if (tail === "history")
          return send(
            page(
              s.avatarHistory,
              url.searchParams.get("cursor"),
              "avatar-history",
            ),
          );
        const pendingAvatar=s.visual.generated_reviews?.avatar;
        if(journeys&&pendingAvatar?.status==='generating'){
          const key='avatar:'+pendingAvatar.id,count=(reads.get(key)||0)+1;reads.set(key,count);
          if(count>=3){const a=asset(fid+'-generated-avatar-'+pendingAvatar.id,'独立生成头像','fluctlight',fid);Object.assign(pendingAvatar,{candidate_asset_id:a.id,status:'awaiting_review',media_status:'completed',revision:1});}
        }
        if (s.avatar.mode === "canonical") {
          const image = assets.get(s.generatedAvatarAssetId);
          s.avatar.avatar = image?.readable
            ? { asset_id: image.id, url: "/api/media/" + image.id }
            : null;
          s.avatar.read_state = image?.readable ? "readable" : s.visual.generated_reviews?.avatar?.status || (s.visual.canonical_asset_id ? "generation_needed" : "not_configured");
        }
        s.avatar.visual_revision = s.visual.current_revision;
        s.avatar.reference_available = !!s.visual.canonical_asset_id;
        s.avatar.generation = s.visual.generated_reviews?.avatar || null;
        return send(s.avatar);
      }
      const hit = replay();
      if (hit) return hit;
      if (method === "POST" && tail === "generate") {
        if (body.expectedVisualRevision !== s.visual.current_revision || !s.visual.canonical_asset_id) return error("visual_generation_conflict");
        let review = s.visual.generated_reviews?.avatar;
        if (!review || !["generating", "awaiting_review"].includes(review.status)) {
          review = { id: "derived-review-" + ++seq, kind: "avatar", visual_revision: s.visual.current_revision, revision: 0, candidate_asset_id: null, reference_asset_id: s.visual.canonical_asset_id, status: "generating", media_status: "pending", review_source: null, review_data: {}, feedback: "", created_at: date, updated_at: date };
          review.media_intent_id = "intent-" + review.id;
          s.generatedReviewRecords.set(review.id, review);
          s.visual.generated_reviews ||= {};
          s.visual.generated_reviews.avatar = review;
        }
        return accept({ id: "intent-" + review.id, review_id: review.id, fluctlight_id: fid, visual_revision: s.visual.current_revision, status: "queued" }, "avatar-generate");
      }
      if (body.expectedRevision !== s.avatar.revision)
        return error("revision_conflict");
      const a =
        body.mode === "asset"
          ? assets.get(body.assetId)
          : assets.get(s.generatedAvatarAssetId);
      if (
        body.mode === "asset" &&
        (!a?.readable || a.asset_revision !== body.expectedAssetRevision)
      )
        return error("revision_conflict");
      const before = clone(s.avatar);
      s.avatar = {
        fluctlight_id: fid,
        mode: body.mode,
        revision: before.revision + 1,
        selection:
          body.mode === "asset"
            ? {
                asset_id: a.id,
                asset_revision: a.asset_revision,
                version: a.version,
                sha256: a.sha256,
              }
            : null,
        avatar: a?.readable
          ? { asset_id: a.id, url: "/api/media/" + a.id }
          : null,
        read_state: a?.readable ? "readable" : "not_configured",
      };
      s.avatarHistory.unshift({
        id: "avatar-history-" + ++seq,
        revision: s.avatar.revision,
        reason: body.reason,
        before_value: before,
        after_value: clone(s.avatar),
        created_at: date,
      });
      onAvatar?.(fid, clone(s.avatar));
      return accept(s.avatar, "avatar");
    }
    if (kind === "media-generations") {
      if (method === "GET") {
        if (!tail)
          return send(
            page(
              [...s.requests.values()].map((r) => r.request),
              url.searchParams.get("cursor"),
              "image-requests",
            ),
          );
        const r = s.requests.get(tail);
        if (!r) return error("not_found", 404);
        r.reads++;
        if (r.reads >= 3 && scenario !== "generation-failure") {
          r.request.status = "completed";
          r.media = {
            id: "intent-" + tail,
            status: "completed",
            workflow_id: "workflow-" + tail,
            source: journeys ? {
              item: r.item || null,
              requested_scene: r.place || null,
              reference_asset: r.reference || null,
            } : {item:r.request.payload.itemId||null,place:r.request.payload.placeId||null},
          };
          r.asset = asset(
            "replica-generated-" + tail,
            r.request.payload.prompt.slice(0, 30),
            "fluctlight",
            fid,
          );
          if(journeys)r.asset.source_snapshot={request_id:r.request.id,item:r.item||null,place:r.place||null,reference_asset:r.reference||null};
        } else if (scenario === "generation-failure") {
          r.request.status = "failed";
          r.request.decision_reason = "图片服务暂时不可用。";
          r.media = {
            id: "intent-" + tail,
            status: "failed",
            error_code: "provider_unavailable",
          };
        }
        return send(r);
      }
      const hit = replay();
      if (hit) return hit;
      const item=body.itemId&&readInventoryItem?.(fid,body.itemId),place=body.placeId&&readPlace?.(fid,body.placeId),reference=body.referenceAsset&&grants.get(body.referenceAsset.grantId);
      if(journeys&&body.itemId&&readInventoryItem&&(!item||item.revision!==body.expectedItemRevision))return error('revision_conflict');
      if(journeys&&body.placeId&&readPlace&&(!place||place.status!=='active'||place.revision!==body.expectedPlaceRevision))return error('revision_conflict');
      if(journeys&&body.referenceAsset&&(!reference||reference.status!=='active'||reference.target_scope!=='fluctlight'||reference.target_id!==fid||reference.revision!==body.referenceAsset.grantRevision||reference.asset_id!==body.referenceAsset.assetId||reference.purpose!==body.referenceAsset.purpose))return error('media_reference_authorization_changed');
      const id = "media-request-" + ++seq,
        request = {
          id,
          fluctlight_id: fid,
          kind: photoItem ? "item_photo" : "media_generate",
          status: "pending",
          revision: 1,
          payload: clone(body),
          result: {},
          tasks: [],
          created_at: date,
        };
      s.requests.set(id, {
        fluctlight_id: fid,
        request,
        media: null,
        asset: null,
        factual: false,
        label: "生成图·非事实",
        reads: 0,
        item: item?clone(item):null,
        place: place?clone(place):null,
        reference: reference?clone(reference):null,
      });
      return accept({ request, audit_id: "media-audit" }, "generation");
    }
    return false;
  }
  return { handler, calls, state, assets, grants, deletions, receipts, uploadedBytes };
}
