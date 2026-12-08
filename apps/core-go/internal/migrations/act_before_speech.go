package migrations

// Idempotent on every start (T-410, T-412). Outfits are worn as whole sets:
// an outfit is saved or a trial (try-on) composition, and the wardrobe state
// names the outfit being worn. Routine actions are extracted from the
// persona's recurring commitments and habits and run once per local day.
const actBeforeSpeechSchemaSQL = `
ALTER TABLE public.fluctlight_wardrobe_outfits ADD COLUMN IF NOT EXISTS kind varchar(16) NOT NULL DEFAULT 'saved';
DO $$ BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conrelid='public.fluctlight_wardrobe_outfits'::regclass AND conname='ck_wardrobe_outfit_kind') THEN
    ALTER TABLE public.fluctlight_wardrobe_outfits ADD CONSTRAINT ck_wardrobe_outfit_kind CHECK (kind IN ('saved','trial'));
  END IF;
END $$;
ALTER TABLE public.fluctlight_wardrobe_states ADD COLUMN IF NOT EXISTS current_outfit_id varchar(128);

CREATE TABLE IF NOT EXISTS public.fluctlight_routine_actions (
 fluctlight_id varchar(128) NOT NULL REFERENCES public.fluctlights(id) ON DELETE CASCADE,
 profile_id varchar(128) NOT NULL DEFAULT '',
 source_digest varchar(128) NOT NULL,
 routines jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(routines)='array'),
 extracted_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(fluctlight_id,profile_id)
);
CREATE TABLE IF NOT EXISTS public.fluctlight_routine_runs (
 id varchar(128) PRIMARY KEY,
 fluctlight_id varchar(128) NOT NULL REFERENCES public.fluctlights(id) ON DELETE CASCADE,
 routine_key varchar(128) NOT NULL,
 local_date date NOT NULL,
 status varchar(32) NOT NULL,
 detail jsonb NOT NULL DEFAULT '{}'::jsonb,
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(fluctlight_id,routine_key,local_date)
);
`
