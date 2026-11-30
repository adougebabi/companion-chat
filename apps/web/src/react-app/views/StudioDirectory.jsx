import {useEffect,useState} from 'react';
import {ResponsiveSheet,FormField} from '@/components/patterns';
import {useIsMobile} from '../hooks/use-mobile';
import {
  Globe2,
  UserRound,
  MapPin,
  Package,
  Shirt,
  CalendarDays,
  NotebookPen,
  Palette,
  Wand2,
  Plus,
  ArrowUpRight,
  MoreHorizontal,
  RefreshCw,
  Search,
  ChevronRight,
  SlidersHorizontal,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
} from "@/components/ui/dropdown-menu";
import {
  Surface,
  Badge,
  ChoiceSelect,
  FieldInput,
  Textarea,
} from "../controls";
import {EmptyState} from "../shared/Presentation";
import WorkspacePageHeader from "../shared/WorkspacePageHeader";
import WorkspaceCommandDialog from "../shared/WorkspaceCommandDialog";
import WorkspaceInfo from "../shared/WorkspaceInfo";
import { WorldArt } from "../shared/WorkspaceArtwork";
import { MediaReader, MediaMore } from "../shared/MediaParts";
import {
  studioKindNames,
  studioVersion,
  studioSummary,
  studioCompactTime,
} from "@/approved-ui/studio-presentation.mjs";
import { userInstant } from "@/v3/presentation-time.mjs";
const icons = {
  world: Globe2,
  character_template: UserRound,
  place: MapPin,
  item: Package,
  outfit: Shirt,
  npc: UserRound,
  event_template: CalendarDays,
  persona_fragment: NotebookPen,
  visual_style: Palette,
};
export default function StudioDirectoryView({ model: m }) {
  const mobile=useIsMobile(),compact=mobile&&m.fixedKind!=='world',[filtersOpen,setFiltersOpen]=useState(false);
  useEffect(()=>{if(!compact)setFiltersOpen(false);},[compact]);
  const kindFilter=(props={})=><ChoiceSelect {...props} aria-label="资源类型" value={m.kind} onChange={event=>m.setKind(event.target.value)}>
    <option value="">全部类型</option>{Object.entries(studioKindNames).map(([type,label])=><option key={type} value={type}>{label}</option>)}
  </ChoiceSelect>;
  const resetFilters=()=>{if(!m.fixedKind)m.setKind('');m.setArchived(false);};
  const available = m.list.items.filter(
    (r) => r.published_version && r.status !== "archived",
  ).length;
  const empty = m.list.ready && !m.list.items.length && !m.list.error;
  const filtered = !!(m.query?.trim() || m.archived || (!m.fixedKind && m.kind));
  return (
    <div className={'replica-studio resource-page'+(m.fixedKind!=='world'?' replica-studio-directory':'')}>
      <WorkspacePageHeader
        eyebrow={m.fixedKind==='world'?'YOUR WORLD / A PLACE TO BELONG':'STUDIO / ROOM FOR IMAGINATION'}
        title={m.fixedKind === "world" ? "世界" : "创作中心"}
        description={m.fixedKind==='world'?'保存背景、规则和地点设定，之后可在创建角色时使用。':'给想象一个落点，再让它进入生活。'}
        actions={!empty &&
          <>
            {m.fixedKind==='world'?<Button onClick={()=>m.create('world')}><Plus size={16}/>创建世界底稿</Button>:<DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button>
                  <Plus size={16} />
                  新建资源
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                {Object.entries(studioKindNames)
                  .filter(([type]) => !m.fixedKind || type === m.fixedKind)
                  .map(([type, label]) => (
                    <DropdownMenuItem
                      key={type}
                      onSelect={() => m.create(type)}
                    >
                      {label}
                    </DropdownMenuItem>
                  ))}
              </DropdownMenuContent>
            </DropdownMenu>}
          </>
        }
      />
      {!compact&&<div className="r-studio-intro">
        <span className="r-soft-icon">
          <Wand2 size={24} />
        </span>
        <div>
          <h3>{m.fixedKind==='world'?'从一份世界设定开始':'从一份设定，开始更大的世界'}</h3>
          <p>{m.fixedKind==='world'?'这里保存可复用的世界底稿。角色的运行世界会在创建时独立建立。':'世界、角色、物品与风格，在这里保存、完善和复用。'}</p>
        </div>
        <div className="r-studio-stat">
          <strong>
            {m.list.ready ? m.list.items.length + (m.list.cursor ? "+" : "") : "—"}
          </strong>
          <div><span>{m.fixedKind==='world'?'已读底稿（含草稿）':'已读资源（含草稿）'}</span>
          {m.list.ready && <small>已发布 {available} · 草稿 {m.list.items.filter(r=>!r.published_version&&r.status!=='archived').length} · 已归档 {m.list.items.filter(r=>r.status==='archived').length}</small>}</div>
        </div>
      </div>}
      <form
        className="r-toolbar r-wrap studio-directory-toolbar"
        onSubmit={(event) => {
          event.preventDefault();
          if (m.search.trim() === m.query) void m.list.load();
          else m.setQuery(m.search.trim());
        }}
      >
        <div className="r-search">
          <Search size={15} />
          <FieldInput
            id="studio-query"
            aria-label="搜索资源名称"
            type="search"
            placeholder="搜索资源名称"
            value={m.search}
            onChange={(event) => m.setSearch(event.target.value)}
          />
          <div className="r-search-actions">
            <Button type="button" variant="ghost" size="icon" aria-label="刷新创作资源" disabled={m.list.busy} onClick={m.list.load}>
              <RefreshCw size={14}/>
            </Button>
            <Button variant="ghost" size="icon" type="submit" title="查询创作资源" aria-label="查询">
              <ChevronRight size={14}/><span className="sr-only">查询</span>
            </Button>
          </div>
        </div>
        {!compact&&<>{!m.fixedKind&&kindFilter()}<label className="r-inline-check">
          <Checkbox
            aria-label="已归档资源"
            checked={m.archived}
            onCheckedChange={(checked) => m.setArchived(!!checked)}
          />
          已归档
        </label></>}
        <ResponsiveSheet mobileMode="sheet" open={compact&&filtersOpen} onOpenChange={setFiltersOpen}
          title="筛选创作资源" description="资源类型与归档状态分别选择。"
          trigger={compact?<Button type="button" variant="outline" aria-label="筛选创作资源"><SlidersHorizontal size={15}/>{!m.fixedKind&&m.kind?studioKindNames[m.kind]||'筛选':'筛选'}</Button>:undefined}
          footer={<><Button type="button" variant="outline" onClick={resetFilters}>重置</Button><Button type="button" onClick={()=>setFiltersOpen(false)}>查看资源</Button></>}>
          <div className="ui-stack">
            {!m.fixedKind&&<FormField label="资源类型">{props=>kindFilter(props)}</FormField>}
            <FormField inline label="查看已归档资源">{props=><Checkbox {...props} aria-label="已归档资源" checked={m.archived} onCheckedChange={value=>m.setArchived(!!value)}/>}</FormField>
            <MediaReader source={m.list} label="资源"/>
          </div>
        </ResponsiveSheet>
      </form>
      {(m.legacy || m.legacyError) && (
        <WorkspaceInfo>
          {m.legacyError || "旧版目录的资源管理原提交仍待核对。"}
          {m.legacy && (
            <Button variant="outline" onClick={m.recoverLegacy}>
              继续核对旧版原提交
            </Button>
          )}
        </WorkspaceInfo>
      )}
      {m.recovery.map((row) => (
        <WorkspaceInfo key={row.slot}>
          上次资源管理操作的输入或回执仍保留。
          <Button
            variant="outline"
            onClick={(event) => m.manage(row, event, row.operation)}
          >
            继续核对{row.operation === "archive" ? "归档" : "恢复"}「{row.name}
            」
          </Button>
        </WorkspaceInfo>
      ))}
      {(!compact||!filtersOpen)&&<MediaReader source={m.list} label="资源" />}
      <div className="r-resource-grid">
        {m.list.items.map((row) => {
          const Icon = icons[row.kind] || Package;
          return (
            <Surface className="panel r-resource-card" key={row.id}>
              <button
                className={
                  "r-resource-thumb" + (row.kind === "world" ? " scenic" : "")
                }
                aria-label={"打开资源 " + row.name}
                onClick={() => m.edit(row)}
              >
                {row.kind === "world" ? (
                  <WorldArt
                    seed={row.id}
                    kind={/森林|forest/i.test(row.name) ? "forest" : "city"}
                  />
                ) : (
                  <>
                    <span className={"r-resource-icon r-kind-" + row.kind}>
                      <Icon size={30} strokeWidth={1.3} />
                    </span>
                    <span className="r-resource-watermark">
                      {studioKindNames[row.kind] || "资源"}
                    </span>
                  </>
                )}
              </button>
              <div className="r-card-body">
                <div className="r-resource-heading">
                <div className="r-inline-between">
                  <div className="r-resource-meta">
                  <span className="r-tiny-label">
                    {studioKindNames[row.kind] || "创作资源"}
                  </span>
                  <Badge
                    variant="outline"
                    className="r-resource-state"
                    data-status={row.status}
                    data-published={!!row.published_version&&row.status!=='archived'}
                  >
                    <i aria-hidden="true"/>
                    {row.status === "archived"
                      ? "已归档"
                      : row.published_version
                        ? "已发布"
                        : "草稿"}
                  </Badge>
                  </div>
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <Button
                        variant="ghost"
                        size="icon"
                        aria-label={row.name + "的操作"}
                        ref={(node) => {
                          if (node) m.actionTriggers.current.set(row.id, node);
                          else m.actionTriggers.current.delete(row.id);
                        }}
                      >
                        <MoreHorizontal size={15} />
                      </Button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="end">
                      <DropdownMenuItem onSelect={() => m.edit(row)}>
                        编辑资源
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        disabled={
                          !Number.isSafeInteger(row.revision) ||
                          !!m.legacy ||
                          !!m.legacyError
                        }
                        onSelect={(event) => m.manage(row, event)}
                      >
                        {row.status === "archived" ? "恢复资源" : "归档资源"}
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                </div>
                <h3 title={row.name}>{row.name}</h3>
                </div>
                <p className="r-clamp-2">{studioSummary(row)}</p>
                <div className="r-card-footer">
                  <small
                    title={
                      row.updated_at ? userInstant(row.updated_at) : undefined
                    }
                  >
                    {studioVersion(row.published_version, "未发布")}
                    {row.updated_at
                      ? " · " + studioCompactTime(userInstant(row.updated_at))
                      : ""}
                  </small>
                  <Button size="sm" variant="ghost" onClick={() => m.edit(row)}>
                    查看与编辑
                    <ArrowUpRight size={13} />
                  </Button>
                </div>
              </div>
            </Surface>
          );
        })}
      </div>
      {empty && (
        <EmptyState variant="page" className="studio-empty">
          <h3>{filtered ? '没有找到相关资源' : m.fixedKind==='world' ? '还没有世界底稿' : '还没有创作资源'}</h3>
          <p>{filtered ? '试试其他关键词，或清除筛选查看全部设定。' : m.fixedKind==='world' ? '创建一份背景、规则与地点设定，发布后可在创建角色时选用。' : '从一份新的设定开始，保存你的世界、角色与灵感。'}</p>
          {filtered ? <Button variant="outline" onClick={()=>{m.setSearch('');m.setQuery('');m.setArchived(false);if(!m.fixedKind)m.setKind('');}}>清除筛选</Button> : <Button onClick={() => m.create(m.fixedKind || undefined)}>{m.fixedKind==='world'?'创建世界底稿':'新建资源'}</Button>}
        </EmptyState>
      )}
      <MediaMore source={m.list} label="资源" />
      {m.action && (
        <WorkspaceCommandDialog
          action={{
            ...m.action,
            fields: (d, edit) => (
              <label className="replica-field">
                <span>操作原因</span>
                <Textarea
                  aria-label="操作原因"
                  value={d.reason}
                  onChange={(event) => edit({ reason: event.target.value })}
                />
              </label>
            ),
          }}
          onClose={() => m.setAction(null)}
          returnFocus={() => m.trigger.current}
        />
      )}
    </div>
  );
}
