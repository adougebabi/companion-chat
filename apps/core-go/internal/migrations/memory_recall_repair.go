package migrations

import (
	"fmt"
	"strings"
)

// correctedSummaryMessagesSQL derives a set-returning twin of
// summary_contains_corrected_memory_source from that exact definition, so the
// runtime summary can exclude the corrected raw messages and be rebuilt
// instead of being dropped forever. The boolean fence itself is unchanged.
func correctedSummaryMessagesSQL() (string, error) {
	const start = "CREATE OR REPLACE FUNCTION public.summary_contains_corrected_memory_source(p_owner text,p_conversation text,p_from integer,p_to integer)\nRETURNS boolean LANGUAGE sql STABLE AS $summary_correction$\n"
	const end = "$summary_correction$;\n"
	const exists = " SELECT EXISTS (\n  SELECT 1 FROM sources source\n"
	const existsEnd = "\n );\n"
	_, body, ok := strings.Cut(summaryCorrectionGuardSQL, start)
	if !ok {
		return "", fmt.Errorf("summary correction fence definition missing")
	}
	body, _, ok = strings.Cut(body, end)
	if !ok || strings.Count(body, exists) != 1 || !strings.HasSuffix(body, existsEnd) {
		return "", fmt.Errorf("summary correction fence shape changed")
	}
	body = strings.Replace(body, exists, " SELECT DISTINCT message.id::text,message.sequence\n  FROM sources source\n", 1)
	body = strings.TrimSuffix(body, existsEnd) + ";\n"
	return "CREATE OR REPLACE FUNCTION public.summary_corrected_memory_source_messages(p_owner text,p_conversation text,p_from integer,p_to integer)\nRETURNS TABLE(message_id text,message_sequence integer) LANGUAGE sql STABLE AS $summary_correction_messages$\n" + body + "$summary_correction_messages$;\n", nil
}

// cjk_search_text keeps the original text and appends CJK unigrams and
// bigrams. PostgreSQL's 'simple' parser treats an unspaced Chinese sentence as
// one lexeme, so "猫" could never match "我喜欢猫". The same IMMUTABLE function
// is used for stored Memory search documents and for retrieval queries, so
// both sides always tokenize identically. No extension is required.
//
// excluded_message_refs records raw messages a rebuilt runtime summary skipped
// because they are sources of a later Memory correction. It starts empty and
// never invents exclusions for existing summaries.
const memoryRecallRepairSQL = `
CREATE OR REPLACE FUNCTION public.cjk_search_text(p_text text)
RETURNS text LANGUAGE plpgsql IMMUTABLE STRICT PARALLEL SAFE AS $cjk_search$
DECLARE
 run text;
 chars text[];
 parts text[] := ARRAY[]::text[];
 i integer;
BEGIN
 FOR run IN SELECT match[1] FROM regexp_matches(p_text,'([぀-ヿ㐀-䶿一-鿿豈-﫿가-힯]+)','g') AS match LOOP
  chars := regexp_split_to_array(run,'');
  FOR i IN 1..array_length(chars,1) LOOP
   parts := parts || chars[i];
   IF i < array_length(chars,1) THEN
    parts := parts || (chars[i] || chars[i+1]);
   END IF;
  END LOOP;
 END LOOP;
 IF cardinality(parts)=0 THEN
  RETURN p_text;
 END IF;
 RETURN p_text || ' ' || array_to_string(parts,' ');
END $cjk_search$;
ALTER TABLE public.conversation_runtime_summaries ADD COLUMN IF NOT EXISTS excluded_message_refs jsonb NOT NULL DEFAULT '[]'::jsonb;
`

// One-time rebuild of derived search documents only; Memory content is not
// touched. A legacy generated column keeps its own expression.
const memoryCJKSearchBackfillSQL = `
DO $cjk_backfill$
BEGIN
 IF COALESCE((SELECT is_generated FROM information_schema.columns WHERE table_schema='public' AND table_name='memories' AND column_name='search_document'),'NEVER')<>'ALWAYS' THEN
  UPDATE public.memories SET search_document=to_tsvector('simple',public.cjk_search_text(content));
 END IF;
END $cjk_backfill$;
`
