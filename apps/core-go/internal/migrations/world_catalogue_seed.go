package migrations

// Idempotent on every start, after sharedWorldsSQL and worldItemsSchemaSQL
// (T-416). A world item is a SKU of the shared world: the owner can insert
// catalogue rows by SQL without a Studio resource or a creator character.
// fluctlight_id stays creator provenance when present; a Studio source stays a
// complete pair when present. Inventory may link a world item without a Studio
// source, but a Studio source still needs its world item.
const worldCatalogueSeedSchemaSQL = `
ALTER TABLE public.world_items ALTER COLUMN fluctlight_id DROP NOT NULL;
ALTER TABLE public.world_items ALTER COLUMN source_resource_id DROP NOT NULL;
ALTER TABLE public.world_items ALTER COLUMN source_version DROP NOT NULL;
DO $$ BEGIN
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conname='world_item_source_pair') THEN
  ALTER TABLE public.world_items ADD CONSTRAINT world_item_source_pair CHECK((source_resource_id IS NULL)=(source_version IS NULL));
 END IF;
 IF NOT EXISTS(SELECT 1 FROM pg_constraint WHERE conname='inventory_definition_source_pair' AND pg_get_constraintdef(oid) LIKE '%source_world_item_id IS NOT NULL%') THEN
  ALTER TABLE public.fluctlight_wardrobe_items DROP CONSTRAINT IF EXISTS inventory_definition_source_pair;
  ALTER TABLE public.fluctlight_wardrobe_items ADD CONSTRAINT inventory_definition_source_pair CHECK((source_resource_id IS NULL)=(source_version IS NULL) AND (source_world_item_id IS NULL)=(source_world_item_revision IS NULL) AND (source_resource_id IS NULL OR source_world_item_id IS NOT NULL));
 END IF;
END $$;
CREATE OR REPLACE FUNCTION public.validate_world_item_owner() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.fluctlight_id IS NULL THEN RETURN NEW; END IF;
 IF NOT EXISTS(SELECT 1 FROM public.life_worlds w JOIN public.fluctlights f ON f.created_by_actor_id=w.owner_actor_id WHERE w.id=NEW.world_id AND f.id=NEW.fluctlight_id) THEN RAISE EXCEPTION 'world_owner_mismatch' USING ERRCODE='23514'; END IF;
 RETURN NEW; END $$;
DROP TRIGGER IF EXISTS world_item_owner ON public.world_items;
CREATE TRIGGER world_item_owner BEFORE INSERT OR UPDATE ON public.world_items FOR EACH ROW EXECUTE FUNCTION public.validate_world_item_owner();
CREATE INDEX IF NOT EXISTS ix_world_items_place ON public.world_items(world_id,place_id) WHERE place_id IS NOT NULL;
`
