-- Export recent chat-model calls for scripts/probes/inner_life_ablation.py.
-- Read-only. Run with: psql "$DATABASE_URL" -At -f scripts/probes/inner_life_ablation_export.sql > runs.jsonl
-- Rows are chat calls whose prompt carries the markdown runtime context ("# 现在").
-- Adjust the interval / limit as needed.
SELECT json_build_object(
         'id', id,
         'created_at', created_at,
         'scenario', scenario,
         'binding_role', binding_role,
         'model_id', model_id,
         'fluctlight_id', fluctlight_id,
         'correlation_id', correlation_id,
         'prompt', prompt
       )::text
FROM public.diagnostic_model_runs
WHERE status = 'completed'
  AND created_at > now() - interval '14 days'
  AND position('# 现在' IN prompt::text) > 0
ORDER BY created_at DESC
LIMIT 300;
