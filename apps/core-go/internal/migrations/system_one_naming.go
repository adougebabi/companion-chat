package migrations

// Leave the released tables and indexes in place. The writable views give the
// current binary canonical SQL names while older backups/diagnostic references
// retain the same rows, OIDs, uniqueness checks and recorded transaction IDs.
const systemOneNamingSQL = `
CREATE OR REPLACE VIEW public.system_one_decisions AS SELECT * FROM public.kev_decisions;
CREATE OR REPLACE VIEW public.system_one_deferrals AS SELECT * FROM public.kev_deferrals;
UPDATE public.runtime_settings SET key='system_one' WHERE key='kev';
UPDATE public.setting_secrets SET purpose='system_one:systemone' WHERE purpose='kev:systemone';
UPDATE public.configuration_revisions SET resource_key='secret:system_one:systemone' WHERE resource_key='secret:kev:systemone';
DO $$ BEGIN
 IF EXISTS(SELECT 1 FROM pg_attribute WHERE attrelid='public.world_event_generations'::regclass AND attname='kev_decision_id' AND NOT attisdropped) THEN
  ALTER TABLE public.world_event_generations RENAME COLUMN kev_decision_id TO system_one_decision_id;
  ALTER TABLE public.world_event_generations RENAME COLUMN kev_record TO system_one_record;
 END IF;
END $$;
UPDATE public.diagnostic_model_runs SET
 role=CASE WHEN role='kev_decision' THEN 'system_one_decision' ELSE role END,
 binding_role=CASE WHEN binding_role='kev' THEN 'system_one' ELSE binding_role END,
 scenario=CASE WHEN scenario='kev_decision' THEN 'system_one_decision' ELSE scenario END,
 metrics=(metrics-'kev_agent')
   || CASE WHEN metrics ? 'kev_agent' THEN jsonb_build_object('system_one_agent',metrics->'kev_agent') ELSE '{}'::jsonb END
   || CASE WHEN metrics->>'source'='kev' THEN '{"source":"system_one"}'::jsonb ELSE '{}'::jsonb END
 WHERE role='kev_decision' OR binding_role='kev' OR scenario='kev_decision' OR metrics->>'source'='kev';
UPDATE public.world_event_generations SET status='awaiting_system_one' WHERE status='awaiting_kev';
`
