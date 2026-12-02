package migrations

import (
	"strings"
	"testing"
)

func TestCorrectedSummaryMessagesMirrorsTheCorrectionFence(t *testing.T) {
	sql, err := correctedSummaryMessagesSQL()
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{"RETURNS TABLE(message_id text,message_sequence integer)", "SELECT DISTINCT message.id::text,message.sequence", "source.source_kind='legacy'", "correction.operation IN ('revise','merge','supersede','deprecate','forget','rollback')", "episode.source_message_refs ? ('message:' || message.id)"} {
		if !strings.Contains(sql, required) {
			t.Fatalf("derived function lost %q:\n%s", required, sql)
		}
	}
	if strings.Contains(sql, "SELECT EXISTS") || !strings.Contains(summaryCorrectionGuardSQL, "SELECT EXISTS") {
		t.Fatal("boolean fence and set-returning twin diverged")
	}
}

func TestMemoryRecallRepairUpgradeTokenizesChineseAndKeepsSummaries(t *testing.T) {
	ctx, pool := isolatedMigrationPool(t)
	if err := New(pool).Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO public.actors(id,actor_type,status) VALUES('cjk-owner','human','active'),('cjk-role','fluctlight','active');
		INSERT INTO public.fluctlights(id,created_by_actor_id,initialization_mode,status,core_persona,identity,personality,behavioral_policy,life_profile,provenance) VALUES('cjk-role','cjk-owner','blank_slate','active','{}','{}','{}','{}','{}','{}');
		INSERT INTO public.memories(id,owner_fluctlight_id,type,content,actor_refs,conversation_id,event_refs,evidence_refs,personality_perspectives,confidence,importance,emotional_significance,visibility,status,revision,canonical_key,request_digest,search_document) VALUES('cjk-memory','cjk-role','semantic','我喜欢猫','[]',NULL,'[]','["fact"]','[]',0.8,0.5,0.1,'private','active',0,'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',to_tsvector('simple','我喜欢猫'));
		UPDATE public.alembic_version SET version_num='0119_media_publication_time'`); err != nil {
		t.Fatal(err)
	}
	if err := New(pool).Apply(ctx); err != nil {
		t.Fatal(err)
	}
	var matches bool
	var head, expanded string
	if err := pool.QueryRow(ctx, `SELECT search_document @@ to_tsquery('simple','猫'),public.cjk_search_text('我喜欢猫') FROM public.memories WHERE id='cjk-memory'`).Scan(&matches, &expanded); err != nil || !matches {
		t.Fatalf("backfill did not index the Chinese keyword: matches=%v err=%v", matches, err)
	}
	if expanded != "我喜欢猫 我 我喜 喜 喜欢 欢 欢猫 猫" {
		t.Fatalf("cjk_search_text=%q", expanded)
	}
	var excluded string
	if err := pool.QueryRow(ctx, `SELECT version_num FROM public.alembic_version`).Scan(&head); err != nil || head != Head {
		t.Fatalf("head=%q err=%v", head, err)
	}
	if err := pool.QueryRow(ctx, `SELECT column_default FROM information_schema.columns WHERE table_schema='public' AND table_name='conversation_runtime_summaries' AND column_name='excluded_message_refs'`).Scan(&excluded); err != nil || !strings.Contains(excluded, "'[]'") {
		t.Fatalf("excluded_message_refs default=%q err=%v", excluded, err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM public.summary_corrected_memory_source_messages('cjk-role','missing',1,10)`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("corrected messages count=%d err=%v", count, err)
	}
}
