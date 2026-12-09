package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type systemOneSettingsReader struct{ app *App }

func decodeSystemOneConfig(raw []byte) (decision.Config, error) {
	c := decision.DefaultConfig()
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, errors.New("system_one_config_invalid")
	}
	return c, c.Validate()
}
func (r systemOneSettingsReader) Read(ctx context.Context) (decision.Config, int64, string, error) {
	c := decision.DefaultConfig()
	if r.app == nil || r.app.DB == nil || r.app.DB.Pool() == nil {
		return c, 0, "", nil
	}
	var raw string
	var version int64
	err := r.app.DB.Pool().QueryRow(ctx, `SELECT value_json,revision FROM public.runtime_settings WHERE key='system_one'`).Scan(&raw, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, 0, "", nil
	}
	if err != nil {
		return c, 0, "", err
	}
	c, err = decodeSystemOneConfig([]byte(raw))
	if err != nil {
		return c, version, "", err
	}
	// Disabled configuration never decrypts a credential or touches the service.
	if !c.Enabled {
		return c, version, "", nil
	}
	p := ProviderClient{DB: r.app.DB, SettingsKey: r.app.SettingsKey}
	secret, err := p.secret(ctx, "system_one:systemone")
	return c, version, secret, err
}

// systemOneStore has a bounded, fsync'd append journal. Reimport never executes a
// business action. A database or journal error propagates to the adoption gate.
type systemOneStore struct {
	app       *App
	directory string
	mu        sync.Mutex
}

const systemOneSpoolLimit = 32 * 1024 * 1024

func (s *systemOneStore) saveDB(ctx context.Context, r decision.Record) error {
	if s.app == nil || s.app.DB == nil || s.app.DB.Pool() == nil {
		return errors.New("system_one_audit_database_unavailable")
	}
	_, err := s.app.DB.Pool().Exec(ctx, `INSERT INTO public.system_one_decisions(id,request_id,question_id,decision_point,actor_self,actor_user,agent,run_id,candidate_id,started_at,completed_at,payload) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload,completed_at=excluded.completed_at WHERE (excluded.payload->>'recorded_at')::timestamptz >= (system_one_decisions.payload->>'recorded_at')::timestamptz`, r.ID, r.RequestID, r.QuestionID, r.Point, r.Scope.ActorSelf, nullableString(r.Scope.ActorUser), nullableString(r.Scope.Agent), nullableString(r.Scope.RunID), r.CandidateID, r.StartedAt, r.CompletedAt, jsonBytes(r))
	if err == nil && r.RequestID != "" && r.CallStatus != "not_called" {
		model := r.Model
		if r.ReturnedModel != nil {
			model = *r.ReturnedModel
		}
		status := "completed"
		if r.CallStatus != "ok" {
			status = "failed"
		}
		if r.CallStatus == "timeout" || r.CallStatus == "cancelled" {
			status = r.CallStatus
		}
		errorCode := ""
		if status != "completed" {
			errorCode = r.Reason
		}
		fid := r.Scope.ActorSelf
		if strings.HasPrefix(fid, "world:") || r.Scope.Agent == "admin_connection_test" {
			fid = ""
		}
		metrics := map[string]any{"source": "system_one", "system_one_agent": r.Scope.Agent, "decision_point": r.Point, "decision_points": []string{r.Point}, "parent_run_id": r.Scope.RunID, "model_call_id": r.RequestID, "configured_model": r.Model, "returned_model": r.ReturnedModel}
		if strings.HasPrefix(r.Scope.ActorSelf, "world:") {
			world := strings.TrimPrefix(r.Scope.ActorSelf, "world:")
			metrics["world_id"] = world
			var name, clockCorrelation string
			if e := s.app.DB.Pool().QueryRow(ctx, `SELECT context->>'name',COALESCE(context->>'world_clock_correlation_id','') FROM public.world_event_generations WHERE id=$1 AND world_id=$2`, r.Scope.RunID, world).Scan(&name, &clockCorrelation); e == nil && name != "" {
				metrics["world_name"] = name
				if clockCorrelation != "" {
					metrics["world_clock_correlation_id"] = clockCorrelation
				}
			}
		}
		_, diagnosticErr := s.app.DB.Pool().Exec(ctx, `INSERT INTO public.diagnostic_model_runs(id,role,binding_role,scenario,model_id,prompt,response,status,error_code,correlation_id,fluctlight_id,metrics,latency_ms,queued_at,started_at,completed_at) VALUES($1,'system_one_decision','system_one','system_one_decision',$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$11,$12) ON CONFLICT(id) DO UPDATE SET response=excluded.response,status=excluded.status,error_code=excluded.error_code,metrics=diagnostic_model_runs.metrics||excluded.metrics||jsonb_build_object('decision_points',(SELECT jsonb_agg(DISTINCT p.value) FROM jsonb_array_elements(COALESCE(diagnostic_model_runs.metrics->'decision_points','[]'::jsonb)||(excluded.metrics->'decision_points')) p(value))),completed_at=excluded.completed_at`, "system-one-model:"+r.RequestID, model, jsonBytes(redactDiagnostic(r.Request)), jsonBytes(redactDiagnostic(r.RawResponse)), status, nullableString(errorCode), r.Scope.CorrelationID, nullableString(fid), jsonBytes(metrics), r.DurationMS, r.StartedAt, r.CompletedAt)
		if diagnosticErr != nil {
			s.app.recordDiagnosticEvent(ctx, "system_one.model_run.persistence_failed", "warning", fid, r.RequestID, r.Scope.CorrelationID, map[string]any{"reason": "diagnostic_unavailable"})
		}
	}
	return err
}
func (s *systemOneStore) Save(ctx context.Context, r decision.Record) error {
	if err := s.saveDB(ctx, r); err == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.directory == "" {
		return errors.New("system_one_audit_spool_unconfigured")
	}
	if err := os.MkdirAll(s.directory, 0700); err != nil {
		return err
	}
	release, err := s.lockJournal(ctx)
	if err != nil {
		return err
	}
	defer release()
	path := filepath.Join(s.directory, "decisions.jsonl")
	if err := s.repairJournalTail(path); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	size := int64(0)
	if info != nil {
		size = info.Size()
	}
	if size+int64(len(data)) > systemOneSpoolLimit {
		slog.Warn("system_one_audit_spool_full")
		return errors.New("system_one_audit_spool_full")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if written, writeErr := f.Write(data); writeErr != nil {
		return writeErr
	} else if written != len(data) {
		return io.ErrShortWrite
	}
	if err = f.Sync(); err != nil {
		return err
	}
	// Persist creation of the directory entry as well as the file contents.
	d, err := os.Open(s.directory)
	if err != nil {
		return err
	}
	defer d.Close()
	if err = d.Sync(); err != nil {
		return err
	}
	slog.Warn("system_one_audit_spooled", "decision_id", r.ID)
	return nil
}
func (s *systemOneStore) Import(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(s.directory); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	release, err := s.lockJournal(ctx)
	if err != nil {
		return err
	}
	defer release()
	path := filepath.Join(s.directory, "decisions.jsonl")
	if err := s.repairJournalTail(path); err != nil {
		return err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	decoder := json.NewDecoder(f)
	for decoder.More() {
		var r decision.Record
		if err := decoder.Decode(&r); err != nil {
			return err
		}
		if err := s.saveDB(ctx, r); err != nil {
			return err
		}
	}
	// Truncate only after every append was durably imported. Reimport after a
	// crash is harmless because record identity and application state are stable.
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	return out.Sync()
}

var systemOneServiceInitializationMu sync.Mutex

func (a *App) systemOneService() *decision.Service {
	if a == nil {
		return nil
	}
	systemOneServiceInitializationMu.Lock()
	defer systemOneServiceInitializationMu.Unlock()
	if a.SystemOne == nil {
		directory := os.Getenv("FLUCTLIGHT_SYSTEM_ONE_SPOOL_DIR")
		if directory == "" {
			directory = os.Getenv("FLUCTLIGHT_KEV_SPOOL_DIR")
		}
		if directory == "" {
			directory = "/var/lib/fluctlight/kev"
		}
		a.SystemOne = &decision.Service{Settings: systemOneSettingsReader{a}, Store: &systemOneStore{app: a, directory: directory}, HTTP: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, ID: func() string { return randomID("system_one_") }}
		a.SystemOne.Unavailable = func(point, reason string) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			a.recordDiagnosticEvent(ctx, "system_one.unavailable", "warning", "", "", "", map[string]any{"decision_point": point, "reason": reason})
		}
	}
	return a.SystemOne
}
func (a *App) systemOneScope(ctx context.Context, projection ContextProjection, agent string) decision.Scope {
	return decision.Scope{ActorSelf: projection.FluctlightID, ActorUser: projection.OwnerActorID, Agent: agent, RunID: providerCorrelation(ctx), EventID: projection.SourceFactID, CorrelationID: firstString(providerCorrelation(ctx), projection.SourceFactID), StateVersion: stableDigest(jsonString(map[string]any{"facts": projection.CurrentFactsRevision, "persona": projection.CorePersonaRevision, "profile": projection.PersonalityRuntime, "life": projection.LifeContextRevision}))}
}

func (a *App) decideSystemOne(ctx context.Context, point string, scope decision.Scope, state any, id, instructions string) (decision.Result, decision.Outcome, error) {
	results, err := a.systemOneService().Decide(ctx, point, scope, jsonString(state), []decision.Candidate{{ID: id, Question: decision.Choice(instructions)}})
	if err != nil {
		return decision.Result{}, decision.Original, err
	}
	if len(results) == 0 {
		return decision.Result{}, decision.Original, nil
	}
	r := results[0]
	out, err := r.Admit(ctx)
	return r, out, err
}

// wakeUpSystemOneEnabled treats unreadable System One settings as System One being off: System One is an
// optional judgment, never a precondition for waking up.
func wakeUpSystemOneEnabled(ctx context.Context, service *decision.Service, manual bool) (bool, error) {
	if manual {
		return false, ctx.Err()
	}
	enabled, err := service.EnabledWithError(ctx, "runtime.wakeup")
	if err != nil {
		return false, ctx.Err()
	}
	return enabled, nil
}

// systemOneAutomaticGate retains the original execution budget and source identity.
// Its independent counter cannot mark an event as processed or a task complete.
func (a *App) systemOneAutomaticGate(ctx context.Context, point, owner, candidate string, state any) (bool, time.Time, error) {
	var store systemOneDeferralStore
	if a != nil && a.DB != nil && a.DB.Pool() != nil {
		store = a.DB.Pool()
	}
	return a.systemOneAutomaticGateWithStore(ctx, point, owner, candidate, state, store)
}

type systemOneDeferralStore interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func (a *App) systemOneAutomaticGateWithStore(ctx context.Context, point, owner, candidate string, state any, store systemOneDeferralStore) (bool, time.Time, error) {
	service := a.systemOneService()
	// System One is optional: an unreadable or disabled setting runs the original
	// process instead of holding it.
	enabled, _ := service.EnabledWithError(ctx, point)
	if !enabled {
		return true, time.Time{}, ctx.Err()
	}
	c, _, _, err := service.Settings.Read(ctx)
	if err != nil {
		if parentErr := ctx.Err(); parentErr != nil {
			return false, time.Time{}, parentErr
		}
		slog.Warn("system_one_settings_unavailable", "decision_point", point)
		return true, time.Time{}, nil
	}
	if store == nil {
		return true, time.Time{}, nil
	}
	var count int
	var until time.Time
	err = store.QueryRow(ctx, `SELECT deferral_count,deferred_until FROM public.system_one_deferrals WHERE decision_point=$1 AND actor_self=$2 AND candidate_id=$3`, point, owner, candidate).Scan(&count, &until)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		if parentErr := ctx.Err(); parentErr != nil {
			return false, time.Time{}, parentErr
		}
		slog.Warn("system_one_deferral_read_failed", "decision_point", point)
		return true, time.Time{}, nil
	}
	if count >= c.MaxDeferrals {
		if err := service.RecordOriginal(ctx, point, decision.Scope{ActorSelf: owner, Agent: point, RunID: candidate}, candidate, "max_deferral_original"); err != nil {
			slog.Warn("system_one_application_record_failed")
		}
		_, err = store.Exec(ctx, `DELETE FROM public.system_one_deferrals WHERE decision_point=$1 AND actor_self=$2 AND candidate_id=$3`, point, owner, candidate)
		return true, time.Time{}, err
	}
	if count > 0 && a.now().Before(until) {
		return false, until, nil
	}
	instructions := "Should this eligible automatic process run now? Answer no only when it can safely be deferred; unclear means use its original process."
	r, out, err := a.decideSystemOne(ctx, point, decision.Scope{ActorSelf: owner, Agent: point, RunID: candidate, CorrelationID: providerCorrelation(ctx)}, state, candidate, instructions)
	if err != nil {
		if parentErr := ctx.Err(); parentErr != nil {
			return false, time.Time{}, parentErr
		}
		// An unreachable or failing System One never blocks the original process.
		slog.Warn("system_one_decision_unavailable", "decision_point", point)
		return true, time.Time{}, nil
	}
	if out != decision.No {
		status := "applied"
		if out == decision.Original {
			status = "original_used"
		}
		if err := r.Finish(ctx, status, "", candidate); err != nil {
			slog.Warn("system_one_application_record_failed", "decision_id", r.Record.ID)
		}
		return true, time.Time{}, nil
	}
	until = a.now().UTC().Add(time.Duration(c.DeferralSeconds) * time.Second)
	_, err = store.Exec(ctx, `INSERT INTO public.system_one_deferrals(decision_point,actor_self,candidate_id,deferral_count,deferred_until) VALUES($1,$2,$3,1,$4) ON CONFLICT(decision_point,actor_self,candidate_id) DO UPDATE SET deferral_count=LEAST(system_one_deferrals.deferral_count::bigint+1,$5)::integer,deferred_until=excluded.deferred_until`, point, owner, candidate, until, c.MaxDeferrals)
	if err != nil {
		status := "original_used"
		if finishErr := r.Finish(ctx, status, "deferral_persistence_failed", candidate); finishErr != nil {
			slog.Warn("system_one_application_record_failed", "decision_id", r.Record.ID)
		}
		if parentErr := ctx.Err(); parentErr != nil {
			return false, time.Time{}, parentErr
		}
		slog.Warn("system_one_deferral_persistence_failed", "decision_point", point)
		return true, time.Time{}, nil
	}
	_ = r.Finish(ctx, "applied", "deferred", candidate)
	return false, until, nil
}

func WithSystemOneOriginal(ctx context.Context) context.Context { return decision.WithOriginal(ctx) }

func (a *App) filterSystemOneContext(ctx context.Context, scope decision.Scope, currentInput string, input WorkingMemoryInput) (WorkingMemoryInput, []decision.Result, error) {
	var pending []decision.Result
	s := a.systemOneService()
	if !s.Enabled(ctx, "context.select") {
		return input, pending, ctx.Err()
	}
	// Only recalled material is a candidate: memories and conversation
	// summaries. Runtime facts (schedule, wardrobe, relationships, state) are
	// the character's current reality and always stay; recent history is a
	// protocol-owned sequence and never splits.
	//
	// Each question carries its own fragment as readable text, and the shared
	// state is only the current input, so a small model judges one short
	// passage at a time instead of every fragment's JSON per question.
	sections := []*[]PromptFragment{&input.ActiveCandidates, &input.ResidentCandidates, &input.RetrievedMemories, &input.Summaries}
	type slot struct{ section, index int }
	candidates := []decision.Candidate{}
	slots := []slot{}
	for sectionIndex, section := range sections {
		for index, f := range *section {
			if f.Required {
				continue
			}
			id := fmt.Sprintf("%s:%d:%s", f.Kind, index, stableDigest(jsonString(f.SourceRefs)))
			candidates = append(candidates, decision.Candidate{ID: id, Question: systemOneContextQuestion(f)})
			slots = append(slots, slot{sectionIndex, index})
		}
	}
	if len(candidates) == 0 {
		return input, pending, ctx.Err()
	}
	state := "当前输入：" + currentInput
	results, err := s.DecideWithBatchState(ctx, "context.select", scope, candidates, func([]decision.Candidate) string { return state })
	pending = append(pending, results...)
	if err != nil {
		return input, pending, err
	}
	dropped := map[slot]bool{}
	for i := range results {
		r := &pending[i]
		out, err := r.Admit(ctx)
		if err != nil {
			return input, pending, err
		}
		if out == decision.No && i < len(slots) {
			dropped[slots[i]] = true
		}
		if out == decision.Original {
			r.Record.ApplicationStatus = "original_used"
		}
	}
	for sectionIndex, section := range sections {
		selected := []PromptFragment{}
		for index, f := range *section {
			if !dropped[slot{sectionIndex, index}] {
				selected = append(selected, f)
			}
		}
		*section = selected
	}
	return input, pending, nil
}

var systemOneContextKindsZH = map[PromptFragmentKind]string{
	PromptFragmentActiveMemory:    "近期在意的事",
	PromptFragmentResidentMemory:  "长期记忆",
	PromptFragmentRetrievedMemory: "回想起的记忆",
	PromptFragmentSummary:         "以前的对话摘要",
}

// systemOneContextQuestion asks, in the language of the dialogue, whether one
// recalled passage helps respond to the current input.
func systemOneContextQuestion(f PromptFragment) decision.Question {
	kind := systemOneContextKindsZH[f.Kind]
	if kind == "" {
		kind = "可选资料"
	}
	return decision.Question{Type: "choice",
		Instructions: "这段" + kind + "对回应当前输入有帮助吗？涉及未完成的约定或当前话题时算有帮助。\n" + kind + "：" + systemOneContextText(f.Content),
		Criteria:     map[string]string{"yes": "有帮助，应该保留", "no": "和当前输入无关，可以不看", "unclear": "无法判断"}}
}

// systemOneContextText renders a fragment as plain text: its own wording when
// it has one, otherwise compact JSON.
func systemOneContextText(content any) string {
	switch value := content.(type) {
	case string:
		return strings.TrimSpace(value)
	case map[string]any:
		for _, key := range []string{"content", "summary", "text", "claim", "description", "memory", "fact"} {
			if text := strings.TrimSpace(stringValue(value[key])); text != "" {
				threads := []string{}
				for _, raw := range arrayValue(value["open_threads"]) {
					if thread := strings.TrimSpace(stringValue(raw)); thread != "" {
						threads = append(threads, thread)
					} else if thread := strings.TrimSpace(stringValue(mapValue(raw)["summary"])); thread != "" {
						threads = append(threads, thread)
					}
				}
				if len(threads) > 0 {
					text += "\n未完成：" + strings.Join(threads, "；")
				}
				return text
			}
		}
	}
	return jsonString(content)
}

// SystemOneDecisions is an Owner-only bounded JSON export/list. Filters never grant
// authority; the authenticated owner gate is applied before reading payloads.
func (a *App) SystemOneDecisions(ctx context.Context, actor string, filter map[string]string) ([]map[string]any, error) {
	if err := a.requireDiagnosticDebugRead(ctx, actor); err != nil {
		return nil, err
	}
	limit := 100
	if filter["export"] == "true" {
		limit = 1000
	}
	rows, err := a.DB.Pool().Query(ctx, `SELECT payload FROM public.system_one_decisions WHERE ($1='' OR actor_self=$1) AND ($2='' OR decision_point=$2) AND ($3='' OR agent=$3) AND ($4='' OR id=$4) AND ($5='' OR payload->>'policy_outcome'=$5) AND ($6='' OR payload->>'call_status'=$6) ORDER BY started_at DESC,id DESC LIMIT $7`, filter["actor_self"], filter["decision_point"], filter["agent"], filter["id"], filter["policy_outcome"], filter["call_status"], limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		out = append(out, decodeObject(raw))
	}
	return out, rows.Err()
}
func (a *App) MaintainSystemOneDiagnostics(ctx context.Context) error {
	s := a.systemOneService()
	if store, ok := s.Store.(*systemOneStore); ok {
		if err := store.Import(ctx); err != nil && !errors.Is(err, os.ErrNotExist) {
			slog.Warn("system_one_spool_import_failed")
		}
	}
	c, _, _, err := s.Settings.Read(ctx)
	if err != nil {
		return err
	}
	_, err = a.DB.Pool().Exec(ctx, `DELETE FROM public.system_one_decisions WHERE id IN(SELECT id FROM public.system_one_decisions WHERE started_at<now()-make_interval(days=>$1) ORDER BY started_at LIMIT 500)`, c.RetentionDays)
	return err
}

func sortedSystemOnePointNames() []string {
	out := append([]string(nil), decision.Points...)
	sort.Strings(out)
	return out
}

func reflectionSystemOneEvidence(evidence []map[string]any) any {
	out := make([]map[string]any, 0, len(evidence))
	for _, entry := range evidence {
		out = append(out, map[string]any{"event_type": entry["event_type"], "occurred_at": entry["occurred_at"], "appraisal": entry["appraisal"]})
	}
	return map[string]any{"new_events": out}
}

func (s *systemOneStore) lockJournal(ctx context.Context) (func(), error) {
	f, err := os.OpenFile(filepath.Join(s.directory, "journal.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			break
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		timer := time.NewTimer(5 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			f.Close()
			return nil, ctx.Err()
		case <-timer.C:
		}
	}

	return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); _ = f.Close() }, nil
}
func (s *systemOneStore) repairJournalTail(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0600)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if info.Size() == 0 {
		return nil
	}
	if info.Size() > systemOneSpoolLimit {
		return errors.New("system_one_audit_spool_full")
	}
	last := []byte{0}
	if _, err := f.ReadAt(last, info.Size()-1); err != nil {
		return err
	}
	if last[0] == '\n' {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, systemOneSpoolLimit+1))
	if err != nil {
		return err
	}
	boundary := bytes.LastIndexByte(data, '\n') + 1
	// An incomplete terminal record was never confirmed durable. Keep one
	// bounded quarantine copy for diagnostics; never adopt or execute it.
	quarantine, err := os.OpenFile(filepath.Join(s.directory, "incomplete-tail.json"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	_, err = quarantine.Write(data[boundary:])
	if err == nil {
		err = quarantine.Sync()
	}
	closeErr := quarantine.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := f.Truncate(int64(boundary)); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	slog.Warn("system_one_audit_incomplete_tail_quarantined")
	return nil
}
func (a *App) RunSystemOneMaintenance(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
			if err := a.MaintainSystemOneDiagnostics(bounded); err != nil && ctx.Err() == nil {
				slog.Warn("system_one_maintenance_failed")
			}
			cancel()
		}
	}
}

func (a *App) systemOneWakeUpState(ctx context.Context, owner string, cycle int, life map[string]any) (map[string]any, error) {
	state := map[string]any{"trigger": "periodic_check", "cycle": cycle, "periodic_opportunity": true, "life": life, "last_run_at": nil, "elapsed_seconds": nil, "unprocessed_events": []map[string]any{}}
	var last *time.Time
	if err := a.DB.Pool().QueryRow(ctx, `SELECT max(occurred_at) FROM public.cognition_wakeups WHERE fluctlight_id=$1`, owner).Scan(&last); err != nil {
		return nil, err
	}
	if last != nil {
		state["last_run_at"] = last.UTC().Format(time.RFC3339Nano)
		state["elapsed_seconds"] = max(0, int(a.now().Sub(*last).Seconds()))
	}
	rows, err := a.DB.Pool().Query(ctx, `SELECT id,event_type,occurred_at,COALESCE(payload->>'summary','') FROM public.cognition_inbox WHERE fluctlight_id=$1 AND status='pending' ORDER BY sequence LIMIT 8`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []map[string]any{}
	for rows.Next() {
		var id, kind, summary string
		var at time.Time
		if err := rows.Scan(&id, &kind, &at, &summary); err != nil {
			return nil, err
		}
		runes := []rune(summary)
		if len(runes) > 160 {
			summary = string(runes[:160])
		}
		events = append(events, map[string]any{"id": id, "event_type": kind, "occurred_at": at.UTC().Format(time.RFC3339Nano), "summary": summary})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	state["unprocessed_events"] = events
	obligations, err := a.goalExecutionObligations(ctx, owner)
	if err != nil {
		return nil, err
	}
	state["goal_execution_obligations"] = publicGoalExecutionObligations(obligations)
	state["has_actionable_goal_execution"] = len(obligations) > 0
	return state, nil
}
