// Composed test runtime: Studio owns immutable publications; each destination
// fixture keeps its own canonical objects. No production or model imports.
import {isDeepStrictEqual} from 'node:util';
const clone=value=>structuredClone(value);
const get=(value,path)=>path.split('.').reduce((row,key)=>row?.[key],value);
function put(value,path,next){const keys=path.split('.');let row=value;for(const key of keys.slice(0,-1))row=row[key]??={};row[keys.at(-1)]=clone(next);}
function leaves(value,prefix=''){return Object.entries(value||{}).flatMap(([key,next])=>{const path=prefix?prefix+'.'+key:key;return next&&typeof next==='object'&&!Array.isArray(next)?leaves(next,path):[[path,next]];});}
export function studioJourneyRuntime({owner,date,world,people,profile,media,wardrobe,readPublication}){
 let serial=0;
 return (publication,body,preview=false)=>{
  const fid=body.fluctlightId,kind=publication.kind,foundation=profile.state(fid),detail=foundation.detail,instance=detail.current_revision;
  const failure=(code,status=409)=>({error:{code,message:code},status});
  if(!Number.isSafeInteger(instance))return failure('fixture_instance_revision_missing',500);
  if(kind==='world')return world.studioWorld(publication,body,preview,instance);
  const state=world.state(fid),activeWorld=state.worlds.find(row=>row.id===state.binding?.world_id),wardrobeState=wardrobe.state();
  const targets={place:'world_place',item:'world_item',outfit:'wardrobe_outfit',npc:'world_npc',event_template:'world_event_template',visual_style:'visual_brief',persona_fragment:'foundation',character_template:'foundation'};
  const target=targets[kind];if(!target)return failure('unsupported_resource_kind',422);
  if(['place','item','npc','event_template'].includes(kind)&&!activeWorld)return failure('world_not_found',404);
  const collection=({place:state.places,item:state.items,npc:state.npcs,event_template:state.templates,outfit:wardrobeState.outfits})[kind];
  let current=collection?.find(row=>row.source_resource_id===publication.id&&(!activeWorld||!row.world_id||row.world_id===activeWorld.id));
  let desired,actual=current||{},members=[];
  if(target==='foundation'){
   if(kind==='character_template'&&!publication.body.initialization)return {value:{available:false,target_kind:target,preparation_required:true,instance_revision:instance,diff:[],conflicts:[]}};
   const core=kind==='persona_fragment'?publication.body.changes:publication.body.initialization.core_persona;
   const allowed=['identity','personality','behavioral_policy','life_profile','personality_system'];
   const changes=Object.fromEntries(Object.entries(core||{}).filter(([key])=>allowed.includes(key)));
   if(changes.personality_system){changes.personality_system=clone(changes.personality_system);delete changes.personality_system.active_profile_id;}
   desired=Object.fromEntries(leaves(changes));actual=Object.fromEntries(Object.keys(desired).map(key=>[key,get(detail[key.split('.')[0]]?detail:detail.core_persona,key)??null]));
   current={id:fid,revision:instance};
  }else if(kind==='visual_style'){
   current=media.state(fid).brief;actual=current.brief||{};desired=Object.fromEntries(['appearance','clothing','constraints','references'].filter(key=>Object.hasOwn(publication.body,key)).map(key=>[key,publication.body[key]]));
  }else if(kind==='outfit'){
   for(const ref of publication.body.members||[]){
    const item=readPublication(ref.resource_id,ref.resource_version);if(!item||item.kind!=='item')return failure('outfit_member_not_found',422);
    const slot={top:'upper_body',bottom:'lower_body',outerwear:'outer_body',outer:'outer_body'}[item.body.slot]||item.body.slot;
    const candidates=wardrobeState.items.filter(row=>row.item_kind==='wearable'&&!row.archived_at&&row.ownership==='owned'&&({outer:'outer_body'}[row.slot]||row.slot)===slot);
    members.push({...ref,name:item.name,slot,candidates:clone(candidates),more_candidates:false});
   }
   if(!members.length)return failure('outfit_members_required',422);
   desired={name:publication.name,description:publication.body.description||'',members:clone(publication.body.members)};
  }else if(kind==='npc')desired={name:publication.name,role:publication.body.role||'',background:publication.body.background||''};
  else if(kind==='place')desired={name:publication.name,...Object.fromEntries(Object.entries(publication.body).filter(([key])=>!['name','schema'].includes(key)))};
  else desired={name:publication.name,definition:clone(publication.body)};
  if(kind==='npc')actual={...actual,background:current?.bio??null};
  if(kind==='place')actual={...actual,description:current?.desc??null};
  const diff=Object.entries(desired).filter(([field,to])=>!isDeepStrictEqual(actual[field]??null,to)).map(([field,to])=>({field,from:clone(actual[field]??null),to:clone(to)}));
  const baseline={available:true,target_kind:target,create_required:!current,runtime_id:current?.id||null,instance_revision:instance,runtime_revision:current?.revision||0,diff,conflicts:[]};
  if(['place','item','npc','event_template'].includes(kind))Object.assign(baseline,{world_id:activeWorld.id,world_binding_revision:state.binding.revision});
  if(kind==='outfit')Object.assign(baseline,{profile_id:'sunny',wardrobe_revision:wardrobeState.revision,members});
  if(preview)return {value:baseline};
  if(body.expectedInstanceRevision!==instance||body.expectedRuntimeRevision!==baseline.runtime_revision)return failure('revision_conflict');
  if(baseline.world_id&&(body.worldId!==baseline.world_id||body.expectedWorldRevision!==baseline.world_binding_revision))return failure('world_binding_conflict');
  if(kind==='outfit'&&(body.profileId!==baseline.profile_id||body.expectedWardrobeRevision!==baseline.wardrobe_revision))return failure('wardrobe_revision_conflict');
  const choices=new Map((body.choices||[]).map(row=>[row.field,row.decision]));
  if([...choices.values()].some(value=>!['keep','override'].includes(value)))return failure('invalid_request',400);
  if(current&&diff.some(row=>!choices.has(row.field)))return failure('apply_choices_required');
  const values=clone(desired);for(const row of diff)if(choices.get(row.field)==='keep')values[row.field]=clone(actual[row.field]??null);
  if(target==='foundation'){
   const changes={};for(const row of diff)if(choices.get(row.field)==='override')put(changes,row.field,values[row.field]);
   if(!Object.keys(changes).length)return failure('foundation_choices_required',422);
   const proposal={id:fid+'-studio-proposal-'+ ++serial,fluctlight_id:fid,revision:instance+1,base_revision:instance,status:'proposed',source:'studio',actor_id:owner,reason:body.reason,created_at:date,accepted_at:null,changes,base_snapshot:clone({identity:detail.identity,personality:detail.personality,behavioral_policy:detail.behavioral_policy,life_profile:detail.life_profile}),source_resource_id:publication.id,source_version:publication.version};
   foundation.foundations.unshift(proposal);
   return {value:{id:proposal.id,proposal_id:proposal.id,fluctlight_id:fid,resource_id:publication.id,resource_version:publication.version,instance_revision:instance,target_kind:target,status:'proposed',applied:false,life_write:false}};
  }
  const id=current?.id||fid+'-studio-'+kind+'-'+ ++serial,nextRevision=baseline.runtime_revision+1;
  let row;
  if(kind==='visual_style'){
   const state=media.state(fid),before=clone(state.brief.brief);state.brief.brief={...before,...values,source_resource_id:publication.id,source_version:publication.version};state.brief.revision=nextRevision;
   state.briefHistory.unshift({id:'studio-brief-history-'+ ++serial,revision:nextRevision,before_value:before,after_value:clone(state.brief.brief),reason:body.reason,created_at:date});row={id:fid,revision:nextRevision};
  }else if(kind==='outfit'){
   const selected=[];
   for(const member of members){const choice=(body.memberItems||[]).find(row=>row.resourceId===member.resource_id&&row.resourceVersion===member.resource_version);const item=member.candidates.find(row=>row.id===choice?.itemId);if(!item)return failure('outfit_member_choice_required',422);selected.push(item.id);}
   row={...current,id,fluctlight_id:fid,profile_id:'sunny',name:values.name,description:values.description,itemIds:selected,tags:current?.tags||[],revision:nextRevision,source_resource_id:publication.id,source_version:publication.version,source_overrides:{}};wardrobe.saveStudioOutfit(row);
  }else{
   row=current||{id,fluctlight_id:fid,world_id:activeWorld.id,revision:0};
   if(kind==='npc'){Object.assign(row,{name:values.name,role:values.role,bio:values.background,actor_id:row.actor_id||'actor-'+id,status:row.status||'active',home_place_id:current?.home_place_id??body.homePlaceId??null,routine:clone(current?.routine||body.routine||[]),appears:true,local_overrides:clone(current?.local_overrides||{})});people.state(fid).records.set(id,people.state(fid).records.get(id)||{encounters:[],presences:[],opportunities:[]});}
   else if(kind==='place')Object.assign(row,values,{name:current?.name||values.name,desc:values.description||'',status:'active',venue_category_id:current?.venue_category_id||activeWorld.venue_categories?.[0]?.id||'',connection_place_ids:current?.connection_place_ids||[],parent_place_id:current?.parent_place_id||null});
   else Object.assign(row,values,kind==='item'?{available:current?.available??true,place_id:current?.place_id??null,local_overrides:clone(current?.local_overrides||{})}:{enabled:current?.enabled??false,last_triggered_at:current?.last_triggered_at??null,next_check_at:current?.next_check_at??null});
   Object.assign(row,{revision:nextRevision,source_resource_id:publication.id,source_version:publication.version});if(!current)collection.push(row);
   if(kind==='place')state.definitions.set(id,{definition:clone(publication.body),source_kind:'published_definition',source_resource_id:publication.id,source_version:publication.version,world_id:activeWorld.id,place_id:id});
  }
  return {value:{id:row.id,fluctlight_id:fid,target_kind:target,resource_id:publication.id,resource_version:publication.version,instance_revision:instance,runtime_revision:row.revision,status:'applied',applied:true,life_write:false}};
 };
}
