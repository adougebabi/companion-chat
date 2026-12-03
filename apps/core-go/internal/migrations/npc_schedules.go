package migrations

// NPC work profiles derive a rule-based daily routine (no model call). Day
// adjustments are world-level facts produced by world events or the Owner;
// each one only changes one local date and expires with it.
const npcSchedulesSQL = `
ALTER TABLE public.world_npcs ADD COLUMN IF NOT EXISTS work_profile jsonb NOT NULL DEFAULT '{}'::jsonb;
-- Set once the work profile has been decided (seeded, backfilled, skipped by
-- the backfill, or saved by the Owner); the seed backfill never touches a
-- settled NPC, so an Owner who switches the profile off keeps it off.
ALTER TABLE public.world_npcs ADD COLUMN IF NOT EXISTS work_profile_settled boolean NOT NULL DEFAULT false;
UPDATE public.world_npcs SET work_profile_settled=true WHERE NOT work_profile_settled AND work_profile<>'{}'::jsonb;
CREATE TABLE IF NOT EXISTS public.world_npc_day_adjustments (
 id varchar(128) PRIMARY KEY,
 world_id varchar(128) NOT NULL REFERENCES public.life_worlds(id),
 npc_id varchar(128) NOT NULL REFERENCES public.world_npcs(id) ON DELETE CASCADE,
 local_date date NOT NULL,
 mode varchar(32) NOT NULL CHECK (mode IN ('work_hours','day_off','slot')),
 start_clock varchar(5),
 end_clock varchar(5),
 place_id varchar(128) REFERENCES public.world_places(id),
 activity text NOT NULL DEFAULT '',
 note text NOT NULL DEFAULT '',
 source_kind varchar(32) NOT NULL CHECK (source_kind IN ('world_event','owner')),
 source_ref varchar(256) NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS ix_world_npc_day_adjustments_npc_date ON public.world_npc_day_adjustments(npc_id,local_date);
`
