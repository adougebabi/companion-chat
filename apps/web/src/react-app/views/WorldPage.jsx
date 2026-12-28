import ChunkLoadBoundary from "../shared/ChunkLoadBoundary";
import useWorkspaceRead from "../shared/useWorkspaceRead";
import { worldEventInScope } from "@/approved-ui/world-event-scope.mjs";
import { readablePlaceCollection, readablePlaceText } from "@/approved-ui/place-reading.mjs";
import { formatChineseInstant } from "@/lib/instant";
import { stateLabel } from "@/v3/domain-presentation.mjs";
import { BookOpenIcon, CalendarDaysIcon, SettingsIcon, CompassIcon } from "lucide-react";

import { PageContainer, PageSection, ResponsiveTabsList } from '@/components/patterns';
import {useIsMobile} from '../hooks/use-mobile';
import { useEffect, useState } from "react";
import WorldAutomaticEvents from "../shared/WorldAutomaticEvents";
import {
  ArrowLeftIcon,
  ArrowRightIcon,
  ArrowUpRightIcon,
  CheckCircle2Icon,
  ChevronRightIcon,
  FolderOpenIcon,
  Globe2Icon,
  HistoryIcon,
  MapPinIcon,
  PlusIcon,
  RefreshCwIcon,
  SearchIcon,
  UserRoundIcon,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Tabs, TabsTrigger, TabsContent } from "@/components/ui/tabs";
import { Checkbox } from "@/components/ui/checkbox";
import { Surface, Badge, Disclosure, FieldInput, ChoiceSelect } from "../controls";
import { ActionFeedback } from "../components";
import WorkspacePageHeader from "../shared/WorkspacePageHeader";
import WorkspaceInfo from "../shared/WorkspaceInfo";
import { WorldArt, worldArtworkKind as decorativeKind } from "../shared/WorkspaceArtwork";
import LoadingState from "../shared/LoadingState";
import PageSkeleton from "../shared/PageSkeleton";
import { EmptyState, InlineFeedback } from "../shared/Presentation";
import SemanticTree from "../shared/SemanticTree";

import WorldRecord from "../shared/WorldRecord";
import CharacterAvatar from "../shared/CharacterAvatar";
import WorldPlaceHistory from "../shared/WorldPlaceHistory";
import {
  WorldItemsPanel,
  WorldEventsPanel,
} from "../shared/WorldRuntimePanels";
import WorldField, { WorldReader } from "../shared/WorldFields";
import {residentsByPlace} from "@/approved-ui/world-presence.mjs";
import useMinuteClock from "../shared/useMinuteClock";
const Search = ({ value, onChange, label }) => (
  <div className="r-search">
    <SearchIcon size={15} aria-hidden="true"/>
    <FieldInput
      type="search"
      aria-label={label}
      placeholder={label}
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  </div>
);
const Tiny = ({ children }) => <span className="r-tiny-label">{children}</span>;
export function WorldPageView({ view: m }) {
  if (m.route) return <WorldRoute model={m} />;
  return <WorldDirectory view={m} />;
}
function WorldDirectory({view:m}) {
  const mobile=useIsMobile();
  const now = useMinuteClock();
  const [archived, setArchived] = useState(false);
  useEffect(() => setArchived(false), [m.selected]);
  const viewOf = (id) => m.catalog.extra.snapshots?.[id],
    residents = (id) => [
      ...(id === m.binding?.world_id
        ? [
            {
              id: m.c.id,
              name: m.c.name,
              occupation: m.c.occupation,
              fluctlight: true,
            },
          ]
        : []),
      ...(viewOf(id)?.npcs || []).filter((p) => p.status === "active"),
    ],
    places = (id) =>
      (viewOf(id)?.places || []).filter((p) => p.status !== "archived");
  const groups = m.world
    ? [...(m.world.venue_categories || []).map((s) => ({ ...s, places: [] }))]
    : [];
  for (const p of m.snapshot?.places || []) {
    if (!archived && p.status === "archived") continue;
    let group = groups.find((g) => g.id === p.venue_category_id);
    if (!group) {
      group = groups.find((g) => g.id === "unclassified");
      if (!group) {
        group = { id: "unclassified", name: "未分类地点", places: [] };
        groups.push(group);
      }
    }
    group.places.push(p);
  }
  const filtered = groups
    .filter((g) => m.category === "all" || g.id === m.category)
    .flatMap((g) =>
      g.places
        .filter((p) =>
          (p.name + " " + (p.alias || "") + " " + (p.desc || "") + " " + g.name)
            .toLocaleLowerCase()
            .includes(m.search.trim().toLocaleLowerCase()),
        )
        .map((p) => ({ p, group: g })),
    );
  const placeResidents = residentsByPlace(m.snapshot, m.binding, m.c, now);
  const currentContext = m.snapshot?.current_context;
  const unlinkedLocation = !!m.world && m.world.id === m.binding?.world_id && currentContext?.world_id === m.world.id && !currentContext.place_id;
  const studio = (kind) => "/studio?kind=" + kind;
  const go = (path) => m.w.navigatePath(path);
  return (
    <div className="replica-world resource-page">
      <WorkspacePageHeader
        eyebrow="生活中的世界"
        title={m.world?.name || "世界"}
        description={
          m.world
            ? "场所、风景与相遇，让生活有迹可循。"
            : "每个人，都在自己的风景里生活。"
        }
        actions={
          <>
            <Button
              variant="ghost"
              size="icon"
              aria-label="刷新世界目录"
              disabled={m.catalog.busy}
              onClick={m.refresh}
            >
              <RefreshCwIcon size={15} />
            </Button>
            <Button
              data-testid="world-add"
              disabled={m.readOnly}
              onClick={(e) => m.editWorld(null, e)}
            >
              <PlusIcon size={16} />
              新建世界
            </Button>
          </>
        }
      />
      {m.catalog.busy && (m.catalog.ready?<LoadingState label="正在读取世界与地点…" />:<PageSkeleton contentOnly label="正在读取世界与地点…"/>)}
      {m.catalog.error && (
        <InlineFeedback role="alert">
          {m.catalog.error}
          <Button variant="outline" onClick={m.catalog.retry}>
            重新读取世界目录
          </Button>
        </InlineFeedback>
      )}
      {m.notice && <WorkspaceInfo>{m.notice}</WorkspaceInfo>}
      {m.error && <InlineFeedback role="alert">{m.error}</InlineFeedback>}
      {m.createRecovery && (
        <WorkspaceInfo>
          世界创建的输入或原提交仍待核对。
          <Button
            variant="outline"
            disabled={m.readOnly}
            onClick={(e) => m.editWorld(null, e)}
          >
            继续核对世界创建
          </Button>
        </WorkspaceInfo>
      )}
      {m.selected && !m.world && m.catalog.ready && (
        <WorkspaceInfo>
          当前角色的世界目录没有找到这个世界。
          <Button variant="outline" onClick={m.back}>
            全部世界
          </Button>
        </WorkspaceInfo>
      )}
      {!m.world ? (
        <>
          <div className="r-toolbar">
            <Search
              value={m.query}
              onChange={m.setQuery}
              label="搜索世界名称或类型"
            />
            <span className="r-muted">
              {m.catalog.ready ? m.catalog.items.length : "…"} 个世界
            </span>
          </div>
          {m.catalog.ready && !m.catalog.items.length && !m.catalog.error && (
            <EmptyState>
              <h3>还没有建立生活世界</h3>
              <p>使用上方「新建世界」建立生活世界。</p>
            </EmptyState>
          )}
          <div className="r-world-grid" data-testid="world-grid">
            {m.catalog.items
              .filter((row) =>
                (row.name + row.flavor)
                  .toLocaleLowerCase()
                  .includes(m.query.trim().toLocaleLowerCase()),
              )
              .map((row) => (
                <Surface
                  className="r-world-card"
                  key={row.id}
                  data-testid={"world-card-" + row.id}
                >
                  <Button
                    className="r-world-image"
                    variant="ghost"
                    aria-label={"进入世界 " + row.name}
                    onClick={() => m.openWorld(row.id)}
                  >
                    <span aria-hidden="true">
                      <WorldArt kind={decorativeKind(row)} seed={row.id} />
                    </span>
                    {m.binding?.world_id === row.id && (
                      <span className="r-floating-badge">
                        <CheckCircle2Icon size={12} />
                        当前世界
                      </span>
                    )}
                  </Button>
                  <div className="r-card-body">
                    <Tiny>{row.flavor || "自定义世界"}</Tiny>
                    <h2>{row.name}</h2>
                    <p className="r-clamp-2">
                      {row.background || "世界背景尚未补充。"}
                    </p>
                    <div className="r-world-meta">
                      <span>
                        <MapPinIcon size={13} />
                        {places(row.id).length} 处地点
                      </span>
                      <span>
                        <UserRoundIcon size={13} />
                        {residents(row.id).length} 位已读人物
                      </span>
                    </div>
                    <div className="r-card-footer">
                      <div className="r-mini-residents">
                        {residents(row.id)
                          .slice(0, 5)
                          .map((p) => (
                            <CharacterAvatar
                              key={p.id}
                              name={p.name}
                              src={p.fluctlight?m.c._directory?.avatar:undefined}
                              color={p.fluctlight?m.c.color:undefined}
                            />
                          ))}
                      </div>
                      <Button
                        variant="ghost"
                        size="sm"
                        onClick={() => m.openWorld(row.id)}
                      >
                        进入世界
                        <ArrowRightIcon size={14} />
                      </Button>
                    </div>
                  </div>
                </Surface>
              ))}
          </div>
          {m.query &&
            m.catalog.ready &&
            !m.catalog.items.some((row) =>
              (row.name + row.flavor)
                .toLocaleLowerCase()
                .includes(m.query.trim().toLocaleLowerCase()),
            ) && (
              <EmptyState>
                <h3>没有找到匹配的世界</h3>
                <Button variant="outline" onClick={() => m.setQuery("")}>
                  清除搜索
                </Button>
              </EmptyState>
            )}
          <Surface className="r-current-world-strip">
            <span className="r-soft-icon">
              <Globe2Icon size={21} />
            </span>
            <div>
              <h3>
                {m.c.name}的当前世界：
                {m.activeWorld?.name ||
                  (m.catalog.ready ? "尚未绑定" : "待读取")}
              </h3>
              <p>实际位置与活动以此刻记录为准。</p>
            </div>
            <Button
              variant="outline"
              onClick={() =>
                go("/c/" + encodeURIComponent(m.fid) + "/life/now")
              }
            >
              看看此刻
              <ArrowUpRightIcon size={14} />
            </Button>
          </Surface>
        </>
      ) : (
        <>
          <div className="r-breadcrumb">
            <Button variant="ghost" size="sm" onClick={m.back}>
              <ArrowLeftIcon size={14} />
              全部世界
            </Button>
            <ChevronRightIcon size={12} />
            <span>{m.world.name}</span>
          </div>
          <Surface className="r-world-hero">
            <span className="r-world-hero-art" aria-hidden="true">
              <WorldArt kind={decorativeKind(m.world)} seed={m.world.id} />
            </span>
            <div>
              <Tiny>{m.world.flavor}</Tiny>
              <h2>{m.world.name}</h2>
              <p>{m.world.background || "这个世界的背景尚未补充。"}</p>
              <div className="r-inline-actions">
                <Badge variant="outline">
                  {m.world.id === m.binding?.world_id
                    ? "当前运行世界"
                    : "可供选择"}
                </Badge>
                <span className="r-muted">
                  {groups.length} 类场地 · {places(m.world.id).length} 处地点
                </span>
              </div>
              <div className="r-inline-actions">
                <Button
                  variant="outline"
                  size="sm"
                  disabled={m.readOnly}
                  onClick={(e) => m.editWorld(m.world, e)}
                >
                  编辑世界
                </Button>
                {m.world.id === m.binding?.world_id && <Button variant="outline" onClick={()=>go("/c/"+encodeURIComponent(m.fid)+"/world/scene")}><CompassIcon/>当前场景</Button>}
                {m.world.id !== m.binding?.world_id && (
                  <Button
                    size="sm"
                    disabled={m.readOnly}
                    onClick={m.selectWorld}
                  >
                    切换到此世界
                  </Button>
                )}
              </div>
            </div>
          </Surface>
          <Tabs value={m.tab} onValueChange={m.setTab}>
            <ResponsiveTabsList value={m.tab} variant="line">
              <TabsTrigger value="places">
                场地与地点 <span>{places(m.world.id).length}</span>
              </TabsTrigger>
              <TabsTrigger value="settings">世界设定</TabsTrigger>
              <TabsTrigger value="items">物品目录</TabsTrigger>
              <TabsTrigger value="events">世界事件</TabsTrigger>
            </ResponsiveTabsList>
            <TabsContent value="places">
              <div className="mobile-only r-phone-category"><ChoiceSelect aria-label="地点分类" value={m.category} onChange={e => m.setCategory(e.target.value)}><option value="all">全部地点</option>{groups.map(g => <option key={g.id} value={g.id}>{g.name} · {g.places.length}</option>)}</ChoiceSelect><Button variant="outline" disabled={m.readOnly} onClick={m.addCategory}>添加分类</Button></div>
              <div className="r-place-workspace">
                {!mobile && <Surface className="r-place-tree">
                  <h3>场地分类</h3>
                  <Button
                    variant="ghost"
                    className={m.category === "all" ? "active" : ""}
                    onClick={() => m.setCategory("all")}
                  >
                    <Globe2Icon size={15} />
                    全部地点
                    <span>
                      {groups.reduce((n, g) => n + g.places.length, 0)}
                    </span>
                  </Button>
                  {groups.map((g) => (
                    <Button
                      variant="ghost"
                      key={g.id}
                      className={m.category === g.id ? "active" : ""}
                      onClick={() => m.setCategory(g.id)}
                    >
                      <FolderOpenIcon size={15} />
                      {g.name}
                      <span>{g.places.length}</span>
                    </Button>
                  ))}
                  <Button
                    variant="ghost"
                    size="sm"
                    className="r-add-category"
                    disabled={m.readOnly}
                    onClick={m.addCategory}
                  >
                    <PlusIcon size={13} />
                    添加分类
                  </Button>
                </Surface>}
                <div>
                  <div className="r-toolbar">
                    <Search
                      label="搜索场地或地点"
                      value={m.search}
                      onChange={m.setSearch}
                    />
                    <Button
                      size="sm"
                      disabled={m.readOnly || !m.world.venue_categories?.length}
                      onClick={(e) =>
                        m.editPlace(
                          null,
                          m.category === "all" || m.category === "unclassified"
                            ? undefined
                            : m.category,
                          e,
                        )
                      }
                    >
                      <PlusIcon size={14} />
                      添加地点
                    </Button>
                    <label className="r-inline-check">
                      <Checkbox
                        checked={archived}
                        onCheckedChange={(v) => setArchived(!!v)}
                      />
                      显示已归档地点
                    </label>
                  </div>
                  {unlinkedLocation && (
                    <WorkspaceInfo>
                      {m.c.name}的当前生活记录{typeof currentContext.location === "string" && currentContext.location.trim() ? <>写着“{currentContext.location}”，但</> : "中"}尚未关联到世界中的具体地点。
                      {currentContext.source === "schedule" && <Button variant="link" onClick={() => go("/c/" + encodeURIComponent(m.fid) + "/life/schedule")}>查看日程</Button>}
                    </WorkspaceInfo>
                  )}
                  <div className="r-place-grid">
                    {filtered.map(({ p, group }) => (
                      <Surface className="r-place-card" key={p.id}>
                        <div className="r-place-top">
                          <span className="r-soft-icon">
                            <MapPinIcon size={18} />
                          </span>
                          <Tiny>
                            {group.name} · {p.floor || "未标注"}
                          </Tiny>
                        </div>
                        <h3>
                          {m.world.id === m.binding?.world_id
                            ? <Button variant="link" className="h-auto max-w-full px-0 whitespace-normal wrap-anywhere" onClick={()=>go("/c/"+encodeURIComponent(m.fid)+"/world/place/"+encodeURIComponent(p.id))}>{p.alias || p.name}<ChevronRightIcon/></Button>
                            : p.alias || p.name}
                          {p.status === "archived" && (
                            <Badge variant="outline">已归档</Badge>
                          )}
                        </h3>
                        <p>{p.desc || "尚未提供场景描述。"}</p>
                        <div className="r-place-detail">
                          <span>{p.atmosphere}</span>
                          <SemanticTree
                            value={
                              Array.isArray(p.furniture) &&
                              p.furniture.every(
                                (value) => typeof value === "string",
                              )
                                ? p.furniture.join("、")
                                : p.furniture
                            }
                          />
                        </div>
                        <div className="r-place-residents" aria-label={(p.alias || p.name) + "的位置记录"}>
                          {placeResidents.get(p.id)?.length ? placeResidents.get(p.id).map(person => (
                            <span className="r-place-resident" key={(person.fluctlight ? 'character:' : 'npc:') + person.id}>
                              <UserRoundIcon size={13} aria-hidden="true" />{person.name}<small>{person.label}</small>
                            </span>
                          )) : <span className="r-place-empty">暂无位置记录</span>}
                        </div>
                        <div className="r-card-footer">
                          <Button
                            variant="ghost"
                            size="sm"
                            onClick={(e) =>
                              m.setHistory({
                                place: p,
                                world: m.world,
                                trigger: e.currentTarget,
                              })
                            }
                          >
                            <HistoryIcon size={13} />
                            修订记录
                          </Button>
                          <Button
                            variant="outline"
                            size="sm"
                            disabled={m.readOnly}
                            onClick={(e) => m.editPlace(p, group.id, e)}
                          >
                            查看与编辑
                            <ArrowUpRightIcon size={13} />
                          </Button>
                        </div>
                      </Surface>
                    ))}
                  </div>
                  {!groups.length ? (
                    <EmptyState>
                      <h3>世界还没有场地</h3>
                      <p>先创建一个分类，再把具体地点放进去。</p>
                      <Button disabled={m.readOnly} onClick={m.addCategory}>
                        创建场地分类
                      </Button>
                    </EmptyState>
                  ) : (
                    !filtered.length && (
                      <EmptyState>
                        <h3>
                          {m.search
                            ? "没有找到匹配的地点"
                            : "这个分类还没有地点"}
                        </h3>
                        {m.search && (
                          <Button
                            variant="outline"
                            onClick={() => m.setSearch("")}
                          >
                            清除地点搜索
                          </Button>
                        )}
                      </EmptyState>
                    )
                  )}
                </div>
              </div>
            </TabsContent>
            <TabsContent value="settings">
              <div className="r-two-column">
                <Surface className="r-padded">
                  <div className="section-heading">
                    <h2>世界背景</h2>
                    <Button
                      variant="ghost"
                      size="sm"
                      disabled={m.readOnly}
                      onClick={(e) => m.editWorld(m.world, e)}
                    >
                      编辑
                    </Button>
                  </div>
                  <p className="r-prose">{m.world.background || "尚未补充"}</p>
                  <h3 className="r-subtitle">基础规则</h3>
                  <p className="r-prose">{m.world.rules || "尚未补充"}</p>
                  <Disclosure title="完整世界资料与来源">
                    <WorldRecord value={m.world} />
                  </Disclosure>
                  <div className="r-inline-actions">
                    <Button
                      variant="outline"
                      disabled={
                        m.readOnly || m.world.id === m.binding?.world_id
                      }
                      onClick={m.removeWorld}
                    >
                      移除无引用世界
                    </Button>
                    <Button variant="link" asChild>
                      <a
                        href={
                          "#/c/" +
                          encodeURIComponent(m.fid) +
                          "/worlds/" +
                          encodeURIComponent(m.world.id) +
                          "/edit"
                        }
                      >
                        完整世界工具
                        <ArrowUpRightIcon size={13} />
                      </a>
                    </Button>
                  </div>
                </Surface>
                <Surface className="r-padded">
                  <div className="section-heading">
                    <h2>在这里生活</h2>
                  </div>
                  {residents(m.world.id).map((p) => (
                    <Button
                      variant="ghost"
                      className="r-person-row"
                      key={p.id}
                      onClick={() =>
                        go(
                          p.fluctlight
                            ? "/c/" + encodeURIComponent(p.id) + "/profile"
                            : "/c/" +
                                encodeURIComponent(m.fid) +
                                "/people/npc/" +
                                encodeURIComponent(p.id),
                        )
                      }
                    >
                      <CharacterAvatar
                        name={p.name}
                        initial={[...p.name].at(-1)}
                      />
                      <span>
                        <b>{p.name}</b>
                        <small>{p.role || p.occupation}</small>
                      </span>
                      <ArrowUpRightIcon size={14} />
                    </Button>
                  ))}
                  {!residents(m.world.id).length && (
                    <EmptyState>
                      <h3>这个世界还没有已读人物</h3>
                      <p>先准备人物底稿，再发布并明确应用到这个世界。</p>
                      <Button variant="outline" onClick={() => go(studio("npc") + "&new=1")}>
                        <PlusIcon size={14} />
                        创建人物底稿
                      </Button>
                    </EmptyState>
                  )}
                  <WorkspaceInfo>
                    浏览和编辑世界，不会移动角色的当前位置。
                  </WorkspaceInfo>
                  <Disclosure title="扩写已有场地与地点">
                    <WorldField
                      label="扩展方向"
                      value={m.instruction}
                      onChange={m.setInstruction}
                    />
                    <Button
                      variant="outline"
                      disabled={m.readOnly || m.busy}
                      onClick={() => void m.expandWorld()}
                    >
                      AI 扩展世界
                    </Button>
                    {m.expansionJob?.status==='failed'&&<Button variant="outline" onClick={()=>go('/studio/preview?res='+encodeURIComponent(m.expansionJob.resourceId)+'&job='+encodeURIComponent(m.expansionJob.id))}>继续原创作任务</Button>}
                    <p className="r-fineprint">
                      使用实际创作任务的结果，保留原任务和分阶段提交。
                    </p>
                  </Disclosure>
                </Surface>
              </div>
            </TabsContent>
            <TabsContent value="items">
              {m.world.id === m.binding?.world_id ? (
                <WorldItemsPanel key={m.world.id} model={m} />
              ) : (
                <WorkspaceInfo>
                  物品目录随当前运行世界读取。当前正在浏览另一个世界，切换后可查看该世界的目录。
                </WorkspaceInfo>
              )}
            </TabsContent>
            <TabsContent value="events">
              {m.world.id === m.binding?.world_id ? (
                <WorldEventsPanel key={m.world.id} model={m} />
              ) : (
                <Surface className="r-padded">
                  <div className="section-heading">
                    <div>
                      <h2>让世界发生一点变化</h2>
                      <p>先准备事件底稿，再切换到此世界查看并应用。</p>
                    </div>
                    <Button variant="outline" size="sm" onClick={() => go(studio("event_template") + "&new=1")}>
                      <PlusIcon size={14} />
                      创建事件底稿
                    </Button>
                  </div>
                  <WorkspaceInfo>
                    事件列表随当前运行世界读取。浏览这里的世界资料不会触发事件或切换世界。
                  </WorkspaceInfo>
                </Surface>
              )}
              <WorldAutomaticEvents key={'automatic:' + m.world.id} model={m} />
            </TabsContent>
          </Tabs>
        </>
      )}
      <ActionFeedback labels={["世界"]} />
      {m.history && (
        <WorldPlaceHistory
          model={m}
          selection={m.history}
          onClose={() => m.setHistory(null)}
        />
      )}
    </div>
  );
}

function WorldRoute({ model: m }) {
  const { title, section, params } = m.route.feature;
  const root = "/c/" + encodeURIComponent(m.fid) + "/world";
  const go = path => m.w.navigatePath(root + path);
  const tabs = [
    ["scene", "场景", CompassIcon],
    ["items", "物品", BookOpenIcon],
    ["events", "事件", CalendarDaysIcon],
    ["settings", "设置", SettingsIcon],
  ];
  const active = ({item:"items", event:"events", place:"scene"})[section] || section;
  return (
    <PageContainer compact title={title} eyebrow="生活中的世界" className="replica-world"
      actions={<Button variant="outline" onClick={() => go("")}><ArrowLeftIcon/>世界目录</Button>}>
      {!params.worldId && <nav aria-label="世界功能" className="grid grid-cols-4 gap-1 rounded-xl bg-muted p-1">
        {tabs.map(([id,label,Icon]) => <Button key={id} variant={active === id ? "outline" : "ghost"}
          aria-current={active === id ? "page" : undefined} onClick={() => go("/" + id)}
          className="min-w-0 gap-1 px-1"><Icon className="hidden size-4 sm:block"/>{label}</Button>)}
      </nav>}
      <WorldReader source={m.catalog} label="世界目录"/>
      {m.notice && <WorkspaceInfo>{m.notice}</WorkspaceInfo>}
      {m.world && m.snapshot ? <ChunkLoadBoundary inline><WorldContent model={m} go={go}/></ChunkLoadBoundary> :
        m.catalog.ready && !m.catalog.error && <WorkspaceInfo>未找到对应世界，请返回世界目录查看。</WorkspaceInfo>}
      <ActionFeedback labels={["世界"]}/>
    </PageContainer>
  );
}

function WorldContent({model:m, go}) {
  const {section, params} = m.route.feature;
  const context = m.snapshot.current_context;
  const now = useMinuteClock();
  const current = context?.world_id === m.world.id && (!context.expires_at || Date.parse(context.expires_at) > now)
    ? context.place_id : null;
  const place = m.snapshot.places.find(p => p.id === (params.placeId || current));
  const [historyOpen, setHistoryOpen] = useState(section === "history");
  const edit = section === "edit-world" ? e => m.editWorld(m.world,e)
    : e => m.editPlace(section === "new-place" ? null : place, place?.venue_category_id, e);
  const editor = ["edit-place","new-place","edit-world"].includes(section);
  useEffect(() => {
    if (editor && !m.readOnly && (!params.placeId || place)) edit();
  }, []);
  if (section === "items" || section === "item") return <WorldItemsPanel model={m}/>;
  if (section === "settings") return <><WorldEventsPanel model={m}/><WorldAutomaticEvents model={m}/></>;
  if (section === "events" || section === "event") return <WorldTimeline model={m} go={go}/>;
  if ((params.placeId || section === "scene") && !place)
    return <WorkspaceInfo>{params.placeId ? "当前世界未找到该地点。" : "当前位置未知，尚未收到有效的地点记录。"}</WorkspaceInfo>;
  const target = section === "edit-world" || section === "new-place" ? null : place;
  const residents = residentsByPlace(m.snapshot,m.binding,m.c,now).get(target?.id) || [];
  const category = m.world.venue_categories?.find(c => c.id === target?.venue_category_id);
  const path = "s/" + encodeURIComponent(m.world.id) + "/place/" + encodeURIComponent(target?.id);
  return <>
    <Surface className="r-world-hero">
      <span className="r-world-hero-art" aria-hidden="true"><WorldArt kind={decorativeKind(m.world)} seed={m.world.id}/></span>
      <div className="min-w-0 wrap-anywhere">
        <Tiny>{target ? m.world.name + " · " + (category?.name || "未分类地点") : m.world.flavor}</Tiny>
        <h2>{readablePlaceText(target?.alias) || readablePlaceText(target?.name) || m.world.name}</h2>
        <p>{target ? readablePlaceText(target.desc) : m.world.background}</p>
        {target && <div className="r-inline-actions">
          <Badge variant="outline"><MapPinIcon/>{target.id === current ? "当前位置" : target.status ? stateLabel(target.status) : "未知"}</Badge>
          {target.id === current && <span>{m.c.name} · {context.activity || "未知（未记录活动）"}</span>}
        </div>}
      </div>
    </Surface>
    {editor && <PageSection title={m.route.feature.title} description={m.readOnly ? "当前角色只可查看资料。" : "保存后，世界目录会同步更新。"}
      actions={<Button disabled={m.readOnly} onClick={edit}>{m.route.feature.title}</Button>}/>}
    {section === "history" && <PageSection title="地点版本" actions={<Button onClick={()=>setHistoryOpen(true)}>查看修订历史</Button>}>
      {historyOpen && <WorldPlaceHistory model={m} selection={{world:m.world,place}} onClose={()=>setHistoryOpen(false)}/>}
    </PageSection>}
    {target && <>
      {target.scene && <img className="w-full rounded-xl" src={target.scene} alt={target.name+"的场景"} onError={e=>e.currentTarget.hidden=true}/>}
      <div className="grid min-w-0 gap-4 lg:grid-cols-2">
        <PageSection title="这里的样子" actions={section==="scene" && <Button variant="ghost" onClick={()=>go("/place/"+encodeURIComponent(target.id))}>地点详情<ChevronRightIcon/></Button>}>
          <dl className="grid gap-3 text-sm">
            {[["楼层",target.floor],["氛围",target.atmosphere],["陈设",readablePlaceCollection(target.furniture)],["布局",target.layout],["物品",readablePlaceCollection(target.room_items)],["通道",readablePlaceCollection(target.connections)]].map(([label,value])=>readablePlaceText(value) && <div key={label} className="flex gap-5"><dt className="shrink-0 text-muted-foreground">{label}</dt><dd className="wrap-anywhere">{value}</dd></div>)}
          </dl>
        </PageSection>
        <PageSection title="这里的人">
          {residents.map(person=><Button key={person.id} variant="ghost" className="justify-start" onClick={()=>m.w.navigatePath("/c/"+encodeURIComponent(m.fid)+(person.fluctlight?"/profile":"/people/npc/"+encodeURIComponent(person.id)))}>
            <UserRoundIcon/>{person.name}<Badge variant="outline">{person.label}</Badge><ChevronRightIcon className="ml-auto"/>
          </Button>)}
          {!residents.length && <p>暂无人物位置记录。</p>}
          {section==="scene" && <Button variant="outline" onClick={()=>m.w.navigatePath("/media?tab=generate&fid="+encodeURIComponent(m.fid))}>生成此刻的画面</Button>}
          {section==="place" && <div className="r-inline-actions">
            <Button variant="outline" disabled={m.readOnly} onClick={()=>go(path+"/edit")}>编辑地点</Button>
            <Button variant="ghost" onClick={()=>go(path+"/history")}><HistoryIcon/>修订历史</Button>
          </div>}
        </PageSection>
      </div>
      {section==="place" && <PlaceRecords model={m} place={target} go={go}/>}
      {section==="scene" && context?.world_effects?.length>0 && <PageSection title="当前影响"><SemanticTree value={context.world_effects}/></PageSection>}
    </>}
  </>;
}

function WorldTimeline({model:m,go}) {
  const {evId} = m.route.feature.params;
  const source = useWorkspaceRead({
    identity:["world-timeline",m.world.id,evId],
    read:async cursor=>{
      const page = evId ? {items:[await m.w.client.worldLifeEvent(m.fid,evId)],next_cursor:""}
        : await m.w.client.worldLifeEvents(m.fid,cursor);
      if ((!evId && page.world_id!==m.world.id) || page.items.some(row=>!worldEventInScope(row,m.fid,m.world.id) || (evId && row.id!==evId)))
        throw Error("事件归属与当前世界不一致。");
      return page;
    },
  });
  const time = value => value ? formatChineseInstant(value,m.c.timezone) : "未知";
  return <PageSection title={evId ? "事件记录" : m.world.name} actions={<Button variant="outline" onClick={()=>go(evId?"/events":"/settings")}>{evId?"返回事件列表":"事件设置"}</Button>}>
    <WorldReader source={source} label="世界事件"/>
    {source.items.map(row=><ChunkLoadBoundary inline key={row.id}>
      <WorldEventRecord row={row} evId={evId} m={m} go={go} time={time}/>
    </ChunkLoadBoundary>)}
    {source.ready && !source.error && !source.items.length && <p>尚未记录世界事件。</p>}
    {source.cursor && <Button variant="outline" disabled={source.busy} onClick={source.more}>加载更多事件</Button>}
  </PageSection>;
}

function WorldEventRecord({row,evId,m,go,time}) {
      const effects = row.result?.runtime_effect?.effects || row.result?.effects;
      const heading = <><span className="grid min-w-0 gap-1 text-left wrap-anywhere"><strong>{row.title || "未知"}</strong>
        <small>{time(row.start_at)} · {row.world_id ? row.context_scope==="ambient"?"环境事件":"生活事件":"历史归属未记录"}</small></span>
        <Badge variant="outline">{row.status ? stateLabel(row.status) : "未知"}</Badge></>;
      return evId ? <div key={row.id} className="grid gap-4 wrap-anywhere">
        <div className="flex items-center justify-between gap-2">{heading}</div>
        <p>结束时间 · {time(row.end_at)}</p>
        {effects && <SemanticTree value={effects}/>}
        <h3>直接影响与结果</h3>
        {!row.impacts?.length && <p>暂无关联记录。</p>}
        {row.impacts?.map(impact=>{
          const href = {world_event_execution:"/world/settings?"+new URLSearchParams({template:impact.template_id,run:impact.id}),memory:"/growth/memory/"+encodeURIComponent(impact.id),npc_encounter:"/people/npc/"+encodeURIComponent(impact.npc_id)}[impact.type];
          const status = impact.status || impact.recovery_status;
          const label = (impact.title || "关联记录")+" · "+(status?stateLabel(status):"未知");
          return href ? <Button key={impact.id} variant="outline" onClick={()=>m.w.navigatePath("/c/"+encodeURIComponent(m.fid)+href)}>{label}<ArrowUpRightIcon/></Button> : <p key={impact.id}>{label}</p>;
        })}
      </div> : <Button variant="ghost" className="h-auto justify-between gap-2 border-b py-4 whitespace-normal" key={row.id} onClick={()=>go("/event/"+encodeURIComponent(row.id))}>{heading}<ChevronRightIcon/></Button>;
}

function PlaceRecords({model:m,place,go}) {
  const events = useWorkspaceRead({
    identity:["place-events",m.world.id,place.id],
    read:async cursor=>{
      const page=await m.w.client.worldLifeEvents(m.fid,cursor);
      if(page.world_id!==m.world.id) throw Error("事件归属与当前世界不一致。");
      return {...page,items:page.items.filter(row=>row.place_id===place.id && worldEventInScope(row,m.fid,m.world.id))};
    },
  });
  const plans=(m.c.detail?.schedule?.items || []).filter(row=>row.place_id===place.id);
  return <div className="grid min-w-0 gap-4 lg:grid-cols-2">
    <PageSection title="相关安排" actions={<Button variant="ghost" onClick={()=>m.w.navigatePath("/c/"+encodeURIComponent(m.fid)+"/life/schedule")}>查看日程<ChevronRightIcon/></Button>}>
      {plans.length ? plans.map(plan=><p key={plan.id}>{plan.title || plan.activity || "未知"}</p>) : <p>当前日程中没有关联到这里的安排。</p>}
    </PageSection>
    <PageSection title="发生过的事">
      <WorldReader source={events} label="地点事件"/>
      {events.items.map(row=><Button key={row.id} variant="ghost" onClick={()=>go("/event/"+encodeURIComponent(row.id))}>{row.title || "未知"}<ChevronRightIcon/></Button>)}
      {events.ready && !events.error && !events.items.length && <p>已读事件中没有关联到这里的记录。</p>}
      {events.cursor && <Button variant="outline" disabled={events.busy} onClick={events.more}>加载更多事件</Button>}
    </PageSection>
  </div>;
}
