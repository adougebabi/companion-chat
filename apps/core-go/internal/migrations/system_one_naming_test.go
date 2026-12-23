package migrations

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"testing"

	settingscrypto "github.com/fluctlight/local-ai-companion/apps/core-go/internal/platform/crypto"
)

func TestSystemOneNamingUpgradePreservesOwnerStateAndAuditIdentity(t *testing.T) {
	ctx, pool := isolatedMigrationPool(t)
	r := New(pool)
	if err := r.Apply(ctx); err != nil {
		t.Fatal(err)
	}
	// Reconstruct the old storage shape and write old-format data, including
	// authenticated ciphertext whose original purpose is part of the tag.
	_, err := pool.Exec(ctx, `DROP VIEW public.system_one_decisions,public.system_one_deferrals;
 ALTER TABLE public.world_event_generations RENAME COLUMN system_one_decision_id TO kev_decision_id;
 ALTER TABLE public.world_event_generations RENAME COLUMN system_one_record TO kev_record;
 UPDATE public.alembic_version SET version_num='0120_memory_recall_repair';
 INSERT INTO public.runtime_settings(key,value_json,revision) VALUES('kev','{"enabled":false,"model":"custom","future":true}',13);
 INSERT INTO public.kev_deferrals VALUES('runtime.wakeup','actor','event',3,now());
 INSERT INTO public.kev_decisions(id,request_id,question_id,decision_point,actor_self,candidate_id,started_at,completed_at,payload) VALUES('existing','req','q','tools.select','actor','candidate',now(),now(),'{"kept":true}');`)
	if err != nil {
		t.Fatal(err)
	}
	key := bytes.Repeat([]byte{3}, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := bytes.Repeat([]byte{4}, aead.NonceSize())
	encrypted := aead.Seal(nil, nonce, []byte("test-token"), []byte("kev:systemone"))
	if _, err = pool.Exec(ctx, `INSERT INTO public.setting_secrets(purpose,ciphertext,nonce) VALUES('kev:systemone',$1,$2)`, encrypted, nonce); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE public.configuration_revisions SET revision=9 WHERE resource_key='secret:kev:systemone'`); err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		if err = r.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		var configOK, auditOK bool
		var deferrals, revision int
		var sealed, storedNonce []byte
		if err = pool.QueryRow(ctx, `SELECT value_json::jsonb='{"enabled":false,"model":"custom","future":true}' AND revision=13 FROM public.runtime_settings WHERE key='system_one'`).Scan(&configOK); err != nil || !configOK {
			t.Fatal("settings", err)
		}
		if err = pool.QueryRow(ctx, `SELECT ciphertext,nonce,revision FROM public.setting_secrets JOIN public.configuration_revisions ON resource_key='secret:'||purpose WHERE purpose='system_one:systemone'`).Scan(&sealed, &storedNonce, &revision); err != nil || revision != 9 {
			t.Fatal("credential CAS", revision, err)
		}
		plain, err := settingscrypto.DecryptSecret(key, "system_one:systemone", storedNonce, sealed)
		if err != nil || plain != "test-token" {
			t.Fatal("old credential was not readable", err)
		}
		if _, err = settingscrypto.DecryptSecret(key, "other-purpose", storedNonce, sealed); err == nil {
			t.Fatal("credential escaped its purpose")
		}
		if err = pool.QueryRow(ctx, `SELECT payload='{"kept":true}' FROM public.system_one_decisions WHERE id='existing'`).Scan(&auditOK); err != nil || !auditOK {
			t.Fatal("audit", err)
		}
		if err = pool.QueryRow(ctx, `INSERT INTO public.system_one_deferrals VALUES('runtime.wakeup','actor','event',0,now()) ON CONFLICT(decision_point,actor_self,candidate_id) DO UPDATE SET deferral_count=system_one_deferrals.deferral_count+1 RETURNING deferral_count`).Scan(&deferrals); err != nil || deferrals != 4+pass {
			t.Fatal("deferral upsert", deferrals, err)
		}
	}
}
