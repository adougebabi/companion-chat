package migrations

// Idempotent on every start (T-419). An ordinary intention (no executable
// action plan) is followed through by Core: System One decides done / now /
// later / none, a later or now intention is placed as a plain schedule item
// linked by follow_through_intention_id, and the intention completes when that
// item has passed. Executable links keep using intention_id + action_plan.
const intentionFollowThroughSchemaSQL = `
ALTER TABLE public.life_schedule_items ADD COLUMN IF NOT EXISTS follow_through_intention_id varchar(128);
CREATE INDEX IF NOT EXISTS ix_schedule_items_follow_through ON public.life_schedule_items(follow_through_intention_id) WHERE follow_through_intention_id IS NOT NULL;
CREATE TABLE IF NOT EXISTS public.intention_follow_through (
 intention_id varchar(128) PRIMARY KEY REFERENCES public.fluctlight_intentions(id),
 fluctlight_id varchar(128) NOT NULL,
 choice varchar(32) NOT NULL,
 status varchar(32) NOT NULL,
 place_after timestamptz,
 attempts integer NOT NULL DEFAULT 0,
 readings jsonb NOT NULL DEFAULT '{}',
 last_error text,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS ix_intention_follow_through_open ON public.intention_follow_through(status,place_after) WHERE status IN ('unread','placing','scheduled');
`
