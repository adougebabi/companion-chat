package core

import (
	"context"
	"fmt"
	"strings"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// Turn actions (T-411): Core acts on the person's request before the private
// reply is written. Reading the reply afterwards missed requests the reply
// only went along with: after "不等，立刻！" urging an earlier picture request,
// "这就来啦～" scored no 0.49 / unclear 0.42 and nothing was sent (12-08).
// The request itself is clear, so System One reads what the person asks with
// the recent messages, Core runs it, and the chat model is told what already
// happened. It describes the action instead of having to cause it.

const (
	turnPictureInstructions = "The state holds the recent messages, what the other person just said (current_input) and the character's situation. Is the other person asking the character to send a picture now — a photo of themself or of something — including repeating, urging or insisting on an earlier request? Answer no for talk about pictures, past pictures, or a picture wanted later."
	turnPictureSubject      = "If the character sends the picture the other person asks for, who should be in it?"
	turnOutfitInstructions  = "The state holds the recent messages, what the other person just said (current_input) and the character's situation. Is the other person asking the character to put on, change into, take off or try on clothing now? Answer no for compliments, questions about what she wears, or clothes for later."
	turnGoInstructions      = "The state holds the recent messages, what the other person just said (current_input) and the character's situation. Is the other person asking the character to go somewhere or start doing something right now? Answer no for plans for later, suggestions she is still weighing, or questions, and for trying on or changing clothes or taking a picture where she already is (other questions cover those)."

	turnActionsDoneRule = "turn_actions_done lists what already happened this turn at the other person's request, before your reply: describe it as done, in your own voice and in the present moment, and do not call tools for it again. An entry with status failed did not happen; do not claim it."
)

type turnActionsExecutedKey struct{}

// turnActionsDebugKey lets a test observe each executed action.
type turnActionsDebugKey struct{}

// turnActionExecuted reports whether a turn action already ran this
// capability, so the post-reply reading does not run it again.
func turnActionExecuted(ctx context.Context, name string) bool {
	executed, _ := ctx.Value(turnActionsExecutedKey{}).(map[string]bool)
	return executed[name]
}

type turnActionInput struct {
	ActorID, SubjectID, FluctlightID, ConversationID, SourceFactID, RunID, ProfileID string
	Projection                                                                       ContextProjection
}

// runTurnActions decides and runs what the person asks for now. It returns
// the context (carrying the executed names) and the facts for the prompt.
func (a *App) runTurnActions(ctx context.Context, in turnActionInput) (context.Context, []map[string]any) {
	service := a.systemOneService()
	if service == nil || strings.TrimSpace(in.Projection.CurrentUserText) == "" {
		return ctx, nil
	}
	enabled := func(point string) bool {
		on, err := service.EnabledWithError(ctx, point)
		return err == nil && on
	}
	invoker := &appADKCapabilityInvoker{app: a, trace: &ADKCapabilityTrace{}, request: ADKCapabilityRequest{Surface: CapabilitySurfaceConversation, FluctlightID: in.FluctlightID, ConversationID: in.ConversationID, SourceFactID: in.SourceFactID, Projection: in.Projection}}
	available := func(name string) bool { return invoker.replyEffectToolAvailable(ctx, name) }
	var candidates []decision.Candidate
	if available("media.image.generate") && enabled(replyMediaClaimPoint) {
		candidates = append(candidates,
			decision.Candidate{Point: replyMediaClaimPoint, ID: "turn_picture", Question: decision.Choice(turnPictureInstructions)},
			decision.Candidate{Point: replyMediaClaimPoint, ID: "turn_picture_subject", Question: decision.Question{Type: "choice", Instructions: turnPictureSubject, Criteria: replyMediaSubjectCriteria}})
	}
	wardrobe := invoker.replyEffectWardrobe()
	if wardrobe != nil && available(wardrobeWearCapabilityName) && enabled(replyOutfitClaimPoint) {
		candidates = append(candidates, decision.Candidate{Point: replyOutfitClaimPoint, ID: "turn_outfit", Question: decision.Choice(turnOutfitInstructions)})
	}
	if available("schedule.replan") && enabled(replyPlanClaimPoint) {
		candidates = append(candidates, decision.Candidate{Point: replyPlanClaimPoint, ID: "turn_go", Question: decision.Choice(turnGoInstructions)})
	}
	if len(candidates) == 0 {
		return ctx, nil
	}
	state := turnActionState(in.Projection)
	scope := a.systemOneScope(ctx, in.Projection, "turn_actions")
	results, err := service.DecideWithBatchState(ctx, candidates[0].Point, scope, candidates, func([]decision.Candidate) string { return state })
	if err != nil {
		invoker.recordReplyEffectDiagnostic(ctx, "turn.actions.unavailable", map[string]any{"error": err.Error()})
		return ctx, nil
	}
	yes := map[string]bool{}
	subject := ""
	questions := make([]map[string]any, 0, len(results))
	for index := range results {
		result := &results[index]
		guarded, admitErr := result.Admit(ctx)
		if admitErr != nil {
			guarded = decision.Original
		}
		var answer *decision.Answer
		if admitErr == nil {
			answer, _ = result.AdmitAnswer(ctx)
		}
		id := result.Record.CandidateID
		question := map[string]any{"question": id, "guarded": string(guarded)}
		if answer != nil {
			question["choice"], question["probabilities"] = answer.Choice, answer.Probabilities
		}
		status, reason := "original_used", ""
		if id == "turn_picture_subject" {
			if reading := replyOptionReading(probabilitiesOf(answer)); replyMediaSubjectCriteria[reading] != "" {
				subject = reading
			}
		} else if guarded == decision.Yes || (guarded == decision.Original && replyActionYes(probabilitiesOf(answer))) {
			yes[id] = true
			status, reason = "applied", "person_asks_"+strings.TrimPrefix(id, "turn_")
		}
		question["outcome"] = yes[id]
		questions = append(questions, question)
		_ = result.Finish(ctx, status, reason, "")
	}
	invoker.recordReplyEffectDiagnostic(ctx, "turn.actions.read", map[string]any{"questions": questions})

	executed := map[string]bool{}
	facts := []map[string]any{}
	run := func(name string, args map[string]any) (ToolExecutionReceipt, bool) {
		targetKind, targetRef := "", ""
		if name == "media.image.generate" {
			targetKind, targetRef = "conversation", in.ConversationID
		}
		receipt, err := a.ExecuteTool(ctx, ToolExecutionRequest{
			TargetKind: targetKind, TargetRef: targetRef,
			CapabilityName: name, OperationID: "turn-action:" + in.SourceFactID + ":" + name, RunID: in.RunID,
			AuthorizationActorID: in.ActorID, SubjectActorID: in.SubjectID, FluctlightID: in.FluctlightID, ConversationID: in.ConversationID,
			WorkingProfileID: in.ProfileID, EvidenceID: in.SourceFactID, Surface: CapabilitySurfaceConversation,
			CorrelationID: "turn:" + in.SourceFactID, Arguments: jsonBytes(args),
		})
		ok := err == nil && (receipt.Result.Status == "completed" || receipt.Result.Status == "accepted")
		executed[name] = true
		payload := map[string]any{"capability": name, "status": receipt.Result.Status, "error_code": receipt.Result.ErrorCode, "output": receipt.Result.Output}
		if err != nil {
			payload["error"] = err.Error()
		}
		invoker.recordReplyEffectDiagnostic(ctx, "turn.actions.applied", payload)
		if testing := ctx.Value(turnActionsDebugKey{}); testing != nil {
			testing.(func(map[string]any))(payload)
		}
		return receipt, ok
	}
	// Clothes and place first, so a picture shows the new outfit and place.
	if yes["turn_outfit"] {
		// In a shop the request may name something on the shelf: it is tried
		// on (a loan linked to the SKU) and worn before any picture.
		var anchors []string
		triedOn := ""
		if shop := invoker.replyEffectShop(ctx); len(shop) > 0 && available(wardrobeBorrowCapabilityName) {
			if sku, ok := invoker.requestedShopSKU(ctx, scope, state, shop); ok {
				triedOn = sku.Name
				var wearable []map[string]any
				if items, _, err := wardrobe(ctx); err == nil {
					wearable = items
				}
				have, trials := skuWearParts(sku, wearable, map[string]bool{})
				anchors = have
				if len(trials) > 0 {
					list := make([]any, 0, len(trials))
					for _, item := range trials {
						list = append(list, item)
					}
					if receipt, ok := run(wardrobeBorrowCapabilityName, map[string]any{"lender": "试穿", "reason": "对方让她试穿店里的「" + sku.Name + "」", "items": list}); ok {
						for _, raw := range arrayValue(mapValue(receipt.Result.Output)["items"]) {
							if id := stringValue(mapValue(raw)["item_id"]); id != "" {
								anchors = append(anchors, id)
							}
						}
					}
				}
			}
		}
		if triedOn == "" {
			anchors = invoker.planOutfitAnchors(ctx, scope, state, wardrobe, func(slot string) string {
				return "The other person asks the character to change clothes now. For the " + slot + " slot, which owned item does the person ask her to put on? Choose keep when the request does not concern this slot or names nothing she owns."
			})
		}
		if len(anchors) > 0 {
			receipt, ok := run(wardrobeWearCapabilityName, map[string]any{"mode": "outfit", "item_ids": anchors})
			fact := map[string]any{"action": "changed_clothes", "status": turnActionStatus(ok)}
			if triedOn != "" {
				fact["trying_on_from_shop"] = triedOn
			}
			if ok {
				fact["now_wearing"] = wornDescriptions(arrayValue(mapValue(receipt.Result.Output)["items"]))
			}
			facts = append(facts, fact)
		}
	}
	if yes["turn_go"] {
		plan := replyEffectPlan{CurrentInput: in.Projection.CurrentUserText}
		if goNow, ok := invoker.replyEffectGoNowArguments(ctx, plan); ok {
			_, done := run("schedule.replan", map[string]any{"intent": "对方说：" + in.Projection.CurrentUserText + "\n现在就去，从这一刻开始，其余安排不变。", "go_now": goNow})
			fact := map[string]any{"action": "went_now", "status": turnActionStatus(done), "activity": goNow["activity"]}
			if location := stringValue(goNow["location"]); location != "" {
				fact["place"] = location
			}
			facts = append(facts, fact)
		}
	}
	if yes["turn_picture"] {
		_, ok := run("media.image.generate", map[string]any{"intent": turnPictureIntent(in.Projection), "capture": map[string]any{"in_frame": firstString(subject, "me")}})
		facts = append(facts, map[string]any{"action": "sending_picture", "status": turnActionStatus(ok), "in_frame": firstString(subject, "me"),
			"note": "the picture is being taken now and reaches the other person as its own message"})
	}
	if len(executed) == 0 {
		return ctx, nil
	}
	return context.WithValue(ctx, turnActionsExecutedKey{}, executed), facts
}

// requestedShopSKU asks which item on this shop's shelf the person asks her
// to try on now; none means her own clothes or nothing sold here.
func (i *appADKCapabilityInvoker) requestedShopSKU(ctx context.Context, scope decision.Scope, state string, shop []shopSKU) (shopSKU, bool) {
	criteria := map[string]string{"none": "her own clothes, or nothing sold in this shop"}
	labels := map[string]shopSKU{}
	for index, sku := range shop {
		label := fmt.Sprintf("shop_%d", index+1)
		view := sku.modelView()
		text := joinNonEmpty(" — ", sku.Name, sku.Description)
		if pieces := stringValue(view["set_pieces"]); pieces != "" {
			text += " (set: " + pieces + ")"
		}
		criteria[label] = text
		labels[label] = sku
	}
	results, err := i.app.systemOneService().DecideWithBatchState(ctx, replyOutfitClaimPoint, scope, []decision.Candidate{{Point: replyOutfitClaimPoint, ID: "turn_outfit_shop", Question: decision.Question{Type: "choice",
		Instructions: "The other person asks the character to change clothes now, and she is in a shop. Which item sold here does the person ask her to try on or put on?", Criteria: criteria}}}, func([]decision.Candidate) string { return state })
	if err != nil || len(results) == 0 {
		if err != nil {
			i.recordReplyEffectDiagnostic(ctx, "turn.actions.unavailable", map[string]any{"error": err.Error(), "stage": "shop_outfit"})
		}
		return shopSKU{}, false
	}
	result := &results[0]
	option := ""
	if _, admitErr := result.Admit(ctx); admitErr == nil {
		if answer, _ := result.AdmitAnswer(ctx); answer != nil {
			option = topReplyOption(answer.Probabilities)
		}
	}
	sku, ok := labels[option]
	status := "original_used"
	if ok {
		status = "applied"
	}
	_ = result.Finish(ctx, status, "person_asks_shop_try_on", "")
	return sku, ok
}

func turnActionStatus(ok bool) string {
	if ok {
		return "done"
	}
	return "failed"
}

func probabilitiesOf(answer *decision.Answer) map[string]float64 {
	if answer == nil {
		return nil
	}
	return answer.Probabilities
}

func wornDescriptions(items []any) []string {
	out := make([]string, 0, len(items))
	for _, raw := range items {
		if description := stringValue(mapValue(raw)["description"]); description != "" {
			out = append(out, description)
		}
	}
	return out
}

// turnActionState is the System One state: the last four messages labelled
// by who spoke, the current input and where the character is.
func turnActionState(projection ContextProjection) string {
	return jsonString(map[string]any{
		"recent_messages": turnRecentLines(projection),
		"current_input":   projection.CurrentUserText,
		"character": map[string]any{
			"place":    firstString(stringValue(projection.LifeContext["location"]), stringValue(projection.LifeContext["scene"])),
			"activity": stringValue(projection.LifeContext["activity"]),
		},
	})
}

func turnRecentLines(projection ContextProjection) []string {
	recent := projection.RecentMessages
	if len(recent) > 4 {
		recent = recent[len(recent)-4:]
	}
	lines := make([]string, 0, len(recent))
	for _, message := range recent {
		text := strings.TrimSpace(stringValue(message["text"]))
		if text == "" || text == strings.TrimSpace(projection.CurrentUserText) {
			continue
		}
		speaker := "角色"
		if author := stringValue(message["author_actor_id"]); author != "" && author != projection.FluctlightID && !strings.Contains(author, projection.FluctlightID) {
			speaker = "对方"
		}
		if runes := []rune(text); len(runes) > 300 {
			text = string(runes[:300])
		}
		lines = append(lines, speaker+"："+text)
	}
	return lines
}

func turnPictureIntent(projection ContextProjection) string {
	var builder strings.Builder
	if lines := turnRecentLines(projection); len(lines) > 0 {
		builder.WriteString("之前的对话：\n" + strings.Join(lines, "\n") + "\n")
	}
	builder.WriteString("对方现在说：" + projection.CurrentUserText + "\n我拍下对方要的照片发给对方。")
	intent := builder.String()
	if runes := []rune(intent); len(runes) > 4000 {
		intent = string(runes[len(runes)-4000:])
	}
	return intent
}
