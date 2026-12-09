package core

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	aiagent "github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/agent"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// Reply action tags (T-413): the character marks what she really does in this
// reply at its end — [拍照: …], [换装: …], [出发: …] — in the same words as the
// rest of the reply, so what she says and what she does come from one
// generation. MeroMero follows such inline marks far more reliably than native
// side-effect ToolCalls (12-08 probe: 10/12 positives tagged, 0/9 negatives).
//
// A tag is the character's own words made explicit, not a second Tool
// protocol: Core reads it like the rest of the reply (reply_effects.go) and
// runs the same tools under the same receipts. Tags are removed from every
// published text and from the streaming preview.
const (
	replyTagPicture = "picture"
	replyTagOutfit  = "outfit"
	replyTagGo      = "go"
	replyTagBuy     = "buy"
)

type replyActionTag struct {
	Kind string
	Text string
}

var replyActionTagNames = map[string]string{
	"拍照": replyTagPicture, "发图": replyTagPicture, "照片": replyTagPicture,
	"换装": replyTagOutfit, "换衣服": replyTagOutfit,
	"出发": replyTagGo,
	"买下": replyTagBuy, "购买": replyTagBuy,
}

// [拍照: …] / 【换装：…】 / [出发] — content optional, one line.
var replyActionTagPattern = regexp.MustCompile(`[ \t]*[\[【][ \t]*(拍照|发图|照片|换装|换衣服|出发|买下|购买)[ \t]*(?:[:：][ \t]*([^\]】\n]*))?[\]】][ \t]*`)

// extractReplyActionTags returns the tags in text, in order.
func extractReplyActionTags(text string) []replyActionTag {
	var tags []replyActionTag
	for _, match := range replyActionTagPattern.FindAllStringSubmatch(text, -1) {
		tags = append(tags, replyActionTag{Kind: replyActionTagNames[match[1]], Text: strings.TrimSpace(match[2])})
	}
	return tags
}

// stripReplyActionTags removes every tag and the blank lines it leaves.
func stripReplyActionTags(text string) string {
	if !replyActionTagPattern.MatchString(text) {
		return text
	}
	text = replyActionTagPattern.ReplaceAllString(text, "")
	lines := strings.Split(text, "\n")
	kept := lines[:0]
	for index, line := range lines {
		// Keep intentional single blank lines between paragraphs, drop the
		// ones a removed tag line left at the end or doubled.
		if strings.TrimSpace(line) == "" && (index == len(lines)-1 || len(kept) == 0 || strings.TrimSpace(kept[len(kept)-1]) == "") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.TrimSpace(strings.Join(kept, "\n"))
}

// stripPartialReplyActionTag also hides a tag still being streamed: a
// trailing "[拍" or "【换装: 红色" without its closing bracket.
func stripPartialReplyActionTag(text string) string {
	text = stripReplyActionTags(text)
	open := max(strings.LastIndex(text, "["), strings.LastIndex(text, "【"))
	if open < 0 || strings.ContainsAny(text[open:], "]】\n") {
		return text
	}
	rest := strings.TrimSpace(strings.TrimLeft(text[open:], "[【"))
	for name := range replyActionTagNames {
		if strings.HasPrefix(name, rest) || strings.HasPrefix(rest, name) {
			return strings.TrimSpace(text[:open])
		}
	}
	return text
}

// replyActionTagsFromArguments reads the tags of a reply ToolCall before its
// parts are normalised (normalisation removes them).
func replyActionTagsFromArguments(arguments []byte) []replyActionTag {
	args := decodeObject(arguments)
	var tags []replyActionTag
	for _, item := range arrayValue(args["parts"]) {
		_, text := replyPartRawFields(mapValue(item))
		tags = append(tags, extractReplyActionTags(text)...)
	}
	if len(arrayValue(args["parts"])) == 0 {
		tags = append(tags, extractReplyActionTags(stringValue(args["text"]))...)
	}
	return tags
}

// replyTagItems splits an outfit tag into the garments it names.
func replyTagItems(text string) []string {
	fields := strings.FieldsFunc(text, func(r rune) bool {
		return strings.ContainsRune("、,，+＋/;；", r)
	})
	var items []string
	seen := map[string]bool{}
	for _, field := range fields {
		if part := strings.TrimSpace(field); part != "" && !seen[part] {
			seen[part] = true
			items = append(items, part)
		}
	}
	return items
}

const replyTagNotOwned = "not_owned"

// Body slots a tried-on garment can take; the descriptions are System One's
// options, the keys are stored wardrobe slots.
var replyTagSlotCriteria = map[string]string{
	"full_body":  "a one-piece: dress, jumpsuit, kimono",
	"upper_body": "a top: shirt, T-shirt, blouse, sweater, camisole",
	"lower_body": "a bottom: trousers, jeans, shorts, skirt",
	"outer":      "worn over the rest: coat, jacket, cardigan",
	"socks":      "socks, stockings, tights",
	"shoes":      "shoes, boots, sandals, heels",
	"accessory":  "an accessory: hat, scarf, bag, jewellery, hair clip",
	"underwear":  "underwear or nightwear",
}

// resolveOutfitTag turns the garments an outfit tag names into anchors. A
// name that matches one owned or borrowed item by its description is that
// item; a name that matches a SKU the current shop sells is that SKU (T-415:
// a set means all its pieces); the others go to one System One batch that
// picks her item, a shop SKU, or says she does not own it, and what kind of
// garment it is. A garment she does not own becomes a try-on item (choice B,
// 12-08): it is registered, worn and kept so it can be bought later; a shop
// SKU's try-on is linked to the SKU.
func (i *appADKCapabilityInvoker) resolveOutfitTag(ctx context.Context, scope decision.Scope, replyState string, names []string, wardrobe replyEffectWardrobe, shop []shopSKU) ([]string, []map[string]any) {
	if wardrobe == nil {
		return nil, nil
	}
	available, _, err := wardrobe(ctx)
	if err != nil {
		i.recordReplyEffectDiagnostic(ctx, "reply.effects.unavailable", map[string]any{"error": err.Error(), "stage": "outfit_tag"})
		return nil, nil
	}
	var wearable []map[string]any
	for _, item := range available {
		if stringValue(item["slot"]) != "" && stringValue(item["id"]) != "" {
			wearable = append(wearable, item)
		}
	}
	var ids []string
	var unresolved []string
	var trials []map[string]any
	seen := map[string]bool{}
	wearSKU := func(sku shopSKU) {
		have, try := skuWearParts(sku, wearable, seen)
		ids = append(ids, have...)
		trials = append(trials, try...)
	}
	for _, name := range names {
		if id := matchWardrobeName(name, wearable); id != "" {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
			continue
		}
		if sku, ok := matchShopSKU(name, shop); ok {
			wearSKU(sku)
			continue
		}
		unresolved = append(unresolved, name)
	}
	if len(unresolved) == 0 {
		return ids, trials
	}
	service := i.app.systemOneService()
	if service == nil {
		i.recordReplyEffectDiagnostic(ctx, "reply.effects.outfit_unresolved", map[string]any{"reason": "system_one_unavailable", "names": unresolved})
		return ids, trials
	}
	itemCriteria := map[string]string{replyTagNotOwned: "none of these: the character does not own this garment"}
	labels := map[string]string{}
	for index, item := range wearable {
		label := fmt.Sprintf("item_%d", index+1)
		itemCriteria[label] = firstString(stringValue(item["description"]), stringValue(item["category"]))
		labels[label] = stringValue(item["id"])
	}
	shopLabels := map[string]shopSKU{}
	for index, sku := range shop {
		label := fmt.Sprintf("shop_%d", index+1)
		itemCriteria[label] = "sold in this shop: " + joinNonEmpty(" — ", sku.Name, sku.Description)
		shopLabels[label] = sku
	}
	var candidates []decision.Candidate
	for index, name := range unresolved {
		candidates = append(candidates,
			decision.Candidate{Point: replyOutfitClaimPoint, ID: fmt.Sprintf("tag_outfit_item:%d", index), Question: decision.Question{Type: "choice",
				Instructions: "The character says she now puts on 「" + name + "」. Which of her items, or of the items sold in this shop, is it?", Criteria: itemCriteria}},
			decision.Candidate{Point: replyOutfitClaimPoint, ID: fmt.Sprintf("tag_outfit_slot:%d", index), Question: decision.Question{Type: "choice",
				Instructions: "What kind of garment is 「" + name + "」?", Criteria: replyTagSlotCriteria}})
	}
	results, err := service.DecideWithBatchState(ctx, replyOutfitClaimPoint, scope, candidates, func([]decision.Candidate) string { return replyState })
	if err != nil {
		i.recordReplyEffectDiagnostic(ctx, "reply.effects.unavailable", map[string]any{"error": err.Error(), "stage": "outfit_tag"})
		return ids, trials
	}
	chosen := map[string]string{}
	slots := map[string]string{}
	for index := range results {
		result := &results[index]
		option := ""
		if _, admitErr := result.Admit(ctx); admitErr == nil {
			if answer, _ := result.AdmitAnswer(ctx); answer != nil {
				option = topReplyOption(answer.Probabilities)
			}
		}
		id := result.Record.CandidateID
		if strings.HasPrefix(id, "tag_outfit_item:") {
			chosen[strings.TrimPrefix(id, "tag_outfit_item:")] = option
		} else {
			slots[strings.TrimPrefix(id, "tag_outfit_slot:")] = option
		}
		status := "original_used"
		if option != "" {
			status = "applied"
		}
		_ = result.Finish(ctx, status, "reply_tag_outfit", "")
	}
	var dropped []string
	borrowable := i.replyEffectToolAvailable(ctx, wardrobeBorrowCapabilityName)
	for index, name := range unresolved {
		key := fmt.Sprint(index)
		if id := labels[chosen[key]]; id != "" {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
			continue
		}
		if sku, ok := shopLabels[chosen[key]]; ok {
			wearSKU(sku)
			continue
		}
		slot := slots[key]
		if replyTagSlotCriteria[slot] == "" || !borrowable {
			dropped = append(dropped, name)
			continue
		}
		trials = append(trials, map[string]any{"category": name, "slot": slot, "description": name, "item_kind": "wearable"})
	}
	if len(dropped) > 0 {
		i.recordReplyEffectDiagnostic(ctx, "reply.effects.outfit_unresolved", map[string]any{"reason": "tag_item_unresolved", "names": dropped, "borrow_available": borrowable})
	}
	return ids, trials
}

// skuWearParts splits a SKU (a set means each piece) into the items she
// already has from it and the pieces still to be tried on (loans linked to
// the SKU). seen keeps a piece or item from being taken twice.
func skuWearParts(sku shopSKU, wearable []map[string]any, seen map[string]bool) (have []string, trials []map[string]any) {
	for _, piece := range sku.pieces() {
		if piece.Kind != "wearable" || seen["sku:"+piece.ID] {
			continue
		}
		seen["sku:"+piece.ID] = true
		if id := wardrobeItemFromSKU(piece.ID, wearable); id != "" {
			if !seen[id] {
				seen[id] = true
				have = append(have, id)
			}
			continue
		}
		trials = append(trials, map[string]any{"category": piece.Category, "slot": piece.Slot, "description": piece.Description, "item_kind": "wearable", "world_item_id": piece.ID})
	}
	return have, trials
}

// wardrobeItemFromSKU is the item she already has from this SKU (tried on or
// bought), so trying it on again wears that item instead of a second loan.
func wardrobeItemFromSKU(skuID string, items []map[string]any) string {
	for _, item := range items {
		if stringValue(item["source_world_item_id"]) == skuID {
			return stringValue(item["id"])
		}
	}
	return ""
}

// matchWardrobeName finds the one item whose description is or contains the
// name (or the other way round); several or none leave it to System One.
func matchWardrobeName(name string, items []map[string]any) string {
	normalize := func(text string) string { return strings.Join(strings.Fields(text), "") }
	want := normalize(name)
	if len([]rune(want)) < 2 {
		return ""
	}
	var exact, partial []string
	for _, item := range items {
		description := normalize(stringValue(item["description"]))
		if description == "" {
			continue
		}
		switch {
		case description == want:
			exact = append(exact, stringValue(item["id"]))
		case strings.Contains(description, want) || len([]rune(description)) >= 2 && strings.Contains(want, description):
			partial = append(partial, stringValue(item["id"]))
		}
	}
	if len(exact) == 1 {
		return exact[0]
	}
	if len(exact) == 0 && len(partial) == 1 {
		return partial[0]
	}
	return ""
}

// topReplyOption is the most likely answered option.
func topReplyOption(probabilities map[string]float64) string {
	best, top := "", -1.0
	for option, probability := range probabilities {
		if option == "unclear" || option == "unknown" {
			continue
		}
		if probability > top || probability == top && option < best {
			best, top = option, probability
		}
	}
	return best
}

// runReplyTrialItems registers garments the character put on but does not
// own as try-on items and returns their IDs as outfit anchors.
func (i *appADKCapabilityInvoker) runReplyTrialItems(ctx context.Context, replyCallID string, identity aiagent.ADKToolCallModelIdentity, items []map[string]any) []string {
	if len(items) > 8 {
		items = items[:8]
	}
	list := make([]any, 0, len(items))
	for _, item := range items {
		list = append(list, item)
	}
	callID := i.runReplyEffectTool(ctx, replyCallID, identity, 4, wardrobeBorrowCapabilityName, map[string]any{
		"lender": "试穿", "reason": "聊天里换上了衣柜里没有的衣服，先作为试穿记下，之后可以买下", "items": list,
	})
	result, found := i.trace.FindResult(callID)
	if !found || result.Status != "completed" {
		return nil
	}
	var ids []string
	for _, raw := range arrayValue(mapValue(result.Output)["items"]) {
		if id := stringValue(mapValue(raw)["item_id"]); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}
