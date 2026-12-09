package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	aiagent "github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/agent"
	"github.com/jackc/pgx/v5"
)

const wardrobeBuyCapabilityName = "wardrobe.buy"

// wardrobeBuyCapability buys at the shop the character is in (T-415): a
// tried-on SKU item becomes owned, an untried SKU (a set: all its pieces) is
// added as owned. A SKU bound to another place cannot be bought here. There
// is no stock and no price; the purchase is a confirmed Life event.
type wardrobeBuyCapability struct {
	service *WardrobeService
}

func wardrobeBuyDefinition() CapabilityDefinition {
	ids := map[string]any{"type": "array", "minItems": 1, "maxItems": 8, "uniqueItems": true, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": 128}}
	return CapabilityDefinition{
		Name: wardrobeBuyCapabilityName, Version: "v1", Type: CapabilityTypeAction,
		Description:     "Buy in the shop you are in now: item_ids of tried-on shop items, or world_item_ids of SKUs this shop sells (a set buys all its pieces). They become owned. Browsing or trying on is not buying.",
		Surfaces:        []CapabilitySurface{CapabilitySurfaceConversation, CapabilitySurfaceWakeUp, CapabilitySurfaceNativeCognition},
		RequiredContext: []ContextSlot{SlotCurrentLife}, FailurePolicy: FailurePolicyRequiredForVisibleClaim,
		InputSchema:  objectSchema(map[string]any{"reason": map[string]any{"type": "string", "minLength": 1, "maxLength": 512}, "item_ids": ids, "world_item_ids": ids}, []string{"reason"}, false),
		OutputSchema: openObjectSchema(), SideEffectClass: "native_projection", SuccessBoundary: "purchased_inventory_committed", ConcurrencyClass: "exclusive", SupportsRetry: true,
	}
}

func (c wardrobeBuyCapability) Definition() CapabilityDefinition { return wardrobeBuyDefinition() }
func (c wardrobeBuyCapability) RequiredContext() []ContextSlot   { return []ContextSlot{SlotCurrentLife} }
func (c wardrobeBuyCapability) Execute(_ context.Context, i CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	return executeToolRequired(i)
}

func (c wardrobeBuyCapability) Prepare(ctx context.Context, i CapabilityInvocation, _ CapabilityContext) (CapabilityInvocation, error) {
	if c.service == nil || c.service.repository == nil {
		return i, errors.New("wardrobe unavailable")
	}
	if _, err := capabilityExecutionArguments(i, c.Definition()); err != nil {
		return i, err
	}
	var revision int
	if err := c.service.repository.Pool().QueryRow(ctx, `SELECT revision FROM public.fluctlight_wardrobe_states WHERE fluctlight_id=$1`, i.Metadata.FluctlightID).Scan(&revision); err != nil {
		return i, err
	}
	return withCapabilityPreparedData(i, "expected_wardrobe_revision", revision)
}

type shopPurchaseTarget struct {
	itemID string // a tried-on item to make owned; empty for a new piece
	piece  shopSKU
}

func (c wardrobeBuyCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, i CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	args, err := capabilityExecutionArguments(i, c.Definition())
	if err != nil {
		return failedCapabilityResult(i, "invalid_arguments", false), err
	}
	expected, found, err := capabilityPreparedData(i, "expected_wardrobe_revision")
	if err != nil || !found {
		return failedCapabilityResult(i, "purchase_plan_missing", false), ErrInvalidArguments
	}
	fid := i.Metadata.FluctlightID
	at := time.Now().UTC()
	if c.service.clock != nil {
		at = c.service.clock().UTC()
	}
	if err := requireAwakeLifeTx(ctx, tx, fid, at); err != nil {
		return failedCapabilityResult(i, "life_state_sleeping", false), err
	}
	var revision int
	if err := tx.QueryRow(ctx, `SELECT revision FROM public.fluctlight_wardrobe_states WHERE fluctlight_id=$1 FOR UPDATE`, fid).Scan(&revision); err != nil {
		return failedCapabilityResult(i, "wardrobe_state_unavailable", true), err
	}
	if revision != intValue(expected) {
		return failedCapabilityResult(i, "wardrobe_revision_conflict", true), ErrConflict
	}
	itemIDs, skuIDs := arrayValue(args["item_ids"]), arrayValue(args["world_item_ids"])
	if len(itemIDs)+len(skuIDs) == 0 {
		return handledCapabilityResult(i, "purchase_items_required", "needs_input", map[string]any{"recovery": "Give item_ids of tried-on shop items or world_item_ids of SKUs sold here. Nothing was bought."}), nil
	}
	_, life, err := resolveLifeContextSnapshotWith(ctx, tx, fid, at)
	if err != nil {
		return failedCapabilityResult(i, "purchase_context_failed", true), err
	}
	place := stringValue(life["place_id"])
	atShop := func(sku shopSKU) bool {
		sold, err := shopSellsAt(ctx, tx, sku, place)
		return err == nil && sold
	}
	var targets []shopPurchaseTarget
	var alreadyOwned []string
	queued := map[string]bool{}
	for _, raw := range itemIDs {
		itemID := strings.TrimSpace(stringValue(raw))
		var ownership, availability, skuID string
		if err := tx.QueryRow(ctx, `SELECT ownership,availability,COALESCE(source_world_item_id,'') FROM public.fluctlight_wardrobe_items WHERE fluctlight_id=$1 AND id=$2 AND archived_at IS NULL FOR UPDATE`, fid, itemID).Scan(&ownership, &availability, &skuID); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return handledCapabilityResult(i, "wardrobe_item_not_found", "needs_input", map[string]any{"item_id": itemID, "recovery": "Use an ID from the current wardrobe. Nothing was bought."}), nil
			}
			return failedCapabilityResult(i, "purchase_item_read_failed", true), err
		}
		if ownership == "owned" {
			alreadyOwned = append(alreadyOwned, itemID)
			continue
		}
		if ownership != "borrowed" || availability != "available" || skuID == "" {
			return handledCapabilityResult(i, "purchase_item_not_from_shop", "needs_input", map[string]any{"item_id": itemID, "recovery": "Only an available try-on of a shop SKU can be bought; a loan from a person is returned, not bought. Nothing was bought."}), nil
		}
		record, err := readAvailableWorldItem(ctx, tx, fid, skuID)
		if errors.Is(err, ErrNotFound) {
			return handledCapabilityResult(i, "shop_item_unavailable", "needs_input", map[string]any{"item_id": itemID, "recovery": "This shop no longer sells it. Nothing was bought."}), nil
		}
		if err != nil {
			return failedCapabilityResult(i, "purchase_catalogue_read_failed", true), err
		}
		piece, _, err := shopSKUFromRecord(record)
		if err != nil {
			return failedCapabilityResult(i, "shop_item_invalid", false), err
		}
		if !atShop(piece) {
			return handledCapabilityResult(i, "shop_place_required", "needs_input", map[string]any{"item_id": itemID, "required_place_id": piece.PlaceID, "recovery": "Buy it at the shop that sells it. Nothing was bought."}), nil
		}
		if !queued[itemID] {
			queued[itemID] = true
			targets = append(targets, shopPurchaseTarget{itemID: itemID, piece: piece})
		}
	}
	for _, raw := range skuIDs {
		skuID := strings.TrimSpace(stringValue(raw))
		sku, err := readShopSKU(ctx, tx, fid, skuID)
		if errors.Is(err, ErrNotFound) {
			return handledCapabilityResult(i, "shop_item_unavailable", "needs_input", map[string]any{"world_item_id": skuID, "recovery": "Use a SKU this shop sells now. Nothing was bought."}), nil
		}
		if err != nil {
			return failedCapabilityResult(i, "shop_item_invalid", false), err
		}
		if !atShop(sku) {
			return handledCapabilityResult(i, "shop_place_required", "needs_input", map[string]any{"world_item_id": skuID, "required_place_id": sku.PlaceID, "recovery": "Buy it at the shop that sells it. Nothing was bought."}), nil
		}
		for _, piece := range sku.pieces() {
			var itemID, ownership string
			err := tx.QueryRow(ctx, `SELECT id,ownership FROM public.fluctlight_wardrobe_items WHERE fluctlight_id=$1 AND source_world_item_id=$2 AND availability='available' AND archived_at IS NULL ORDER BY (ownership='owned') DESC,acquired_at DESC,id LIMIT 1 FOR UPDATE`, fid, piece.ID).Scan(&itemID, &ownership)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return failedCapabilityResult(i, "purchase_item_read_failed", true), err
			}
			switch {
			case ownership == "owned":
				alreadyOwned = append(alreadyOwned, itemID)
			case itemID != "" && ownership == "borrowed":
				if !queued[itemID] {
					queued[itemID] = true
					targets = append(targets, shopPurchaseTarget{itemID: itemID, piece: piece})
				}
			case !queued["sku:"+piece.ID]:
				queued["sku:"+piece.ID] = true
				targets = append(targets, shopPurchaseTarget{piece: piece})
			}
		}
	}
	if len(targets) == 0 {
		return handledCapabilityResult(i, "purchase_already_owned", "no_change", map[string]any{"already_owned": alreadyOwned}), nil
	}
	operation := stableDigest(fid + "\x1f" + i.CapabilityName + "\x1f" + capabilityOperationID(i))
	purchaseID := "wardrobe_purchase_" + operation
	evidence := []any{"purchase:" + purchaseID}
	if i.SourceFactID != "" {
		evidence = append(evidence, i.SourceFactID)
	}
	items := make([]any, 0, len(targets))
	var eventIDs []string
	flipped := 0
	for index, target := range targets {
		itemID := target.itemID
		if itemID == "" {
			effect := map[string]any{"category": target.piece.Category, "slot": target.piece.Slot, "description": target.piece.Description, "ownership": "owned", "item_kind": target.piece.Kind}
			eventID := fmt.Sprintf("%s_%d", purchaseID, index)
			result := map[string]any{"id": eventID, "revision": 1, "status": "confirmed", "replayed": false, "expected_context_revision": life["context_revision"], "resulting_context_revision": life["context_revision"], "wardrobe_effect": effect, "reason": args["reason"], "purchase_id": purchaseID, "world_item_id": target.piece.ID, "place_id": place}
			eventIDs = append(eventIDs, eventID)
			if _, err := tx.Exec(ctx, `INSERT INTO public.life_events(id,fluctlight_id,kind,start_at,end_at,activity,status,revision,evidence_refs,idempotency_key,request_digest,result,expires_at) VALUES($1,$2,'wardrobe_gain',$3::timestamptz - interval '1 microsecond',$3::timestamptz,$4,'confirmed',1,$5,$6,$7,$8,$3::timestamptz)`, eventID, fid, at, args["reason"], jsonBytes(evidence), "purchase:"+eventID, stableDigest(jsonString(result)), jsonBytes(result)); err != nil {
				return borrowingPersistenceFailure(i, "purchase_event_failed", err), err
			}
			output, err := applyWardrobeEffectFromConfirmedEventTx(ctx, tx, fid, eventID, "wardrobe_gain", effect)
			if err != nil {
				return borrowingPersistenceFailure(i, "purchase_effect_failed", err), err
			}
			itemID = stringValue(output["item_id"])
			if _, err := tx.Exec(ctx, `UPDATE public.fluctlight_wardrobe_items SET source_world_item_id=$3,source_world_item_revision=$4 WHERE fluctlight_id=$1 AND id=$2`, fid, itemID, target.piece.ID, max(target.piece.Revision, 1)); err != nil {
				return borrowingPersistenceFailure(i, "purchase_source_failed", err), err
			}
		} else {
			if _, err := tx.Exec(ctx, `UPDATE public.fluctlight_wardrobe_items SET ownership='owned',revision=revision+1,updated_at=$3 WHERE fluctlight_id=$1 AND id=$2 AND ownership='borrowed'`, fid, itemID, at); err != nil {
				return borrowingPersistenceFailure(i, "purchase_ownership_failed", err), err
			}
			flipped++
		}
		items = append(items, map[string]any{"item_id": itemID, "world_item_id": target.piece.ID, "name": target.piece.Name, "description": target.piece.Description, "slot": target.piece.Slot, "ownership": "owned", "was_try_on": target.itemID != ""})
	}
	purchase := map[string]any{"id": purchaseID, "revision": 1, "status": "confirmed", "replayed": false, "expected_context_revision": life["context_revision"], "resulting_context_revision": life["context_revision"], "reason": args["reason"], "place_id": place, "items": items, "already_owned": alreadyOwned}
	if _, err := tx.Exec(ctx, `INSERT INTO public.life_events(id,fluctlight_id,kind,start_at,end_at,activity,status,revision,evidence_refs,idempotency_key,request_digest,result,expires_at) VALUES($1,$2,'wardrobe_purchase',$3::timestamptz - interval '1 microsecond',$3::timestamptz,$4,'confirmed',1,$5,$6,$7,$8,$3::timestamptz)`, purchaseID, fid, at, args["reason"], jsonBytes(evidence), "purchase:"+purchaseID, stableDigest(jsonString(purchase)), jsonBytes(purchase)); err != nil {
		return borrowingPersistenceFailure(i, "purchase_event_failed", err), err
	}
	eventIDs = append(eventIDs, purchaseID)
	if flipped > 0 {
		var next int
		if err := tx.QueryRow(ctx, `UPDATE public.fluctlight_wardrobe_states SET revision=revision+1,updated_at=now() WHERE fluctlight_id=$1 RETURNING revision`, fid).Scan(&next); err != nil {
			return borrowingPersistenceFailure(i, "purchase_revision_failed", err), err
		}
		if err := appendOutboxTx(ctx, tx, "wardrobe.event.applied", "fluctlight", fid, fid, purchaseID, "wardrobe:"+fid, "wardrobe-event:"+purchaseID, map[string]any{"event_id": purchaseID, "kind": "wardrobe_purchase", "revision": next}); err != nil {
			return borrowingPersistenceFailure(i, "purchase_outbox_failed", err), err
		}
	}
	// The wardrobe is part of the Life context: state the revision the
	// purchase produced, as a loan does.
	_, after, err := resolveLifeContextSnapshotWith(ctx, tx, fid, at)
	if err != nil {
		return borrowingPersistenceFailure(i, "purchase_context_failed", err), err
	}
	if _, err := tx.Exec(ctx, `UPDATE public.life_events SET result=jsonb_set(result,'{resulting_context_revision}',to_jsonb($3::text)) WHERE fluctlight_id=$1 AND id=ANY($2)`, fid, eventIDs, stringValue(after["context_revision"])); err != nil {
		return borrowingPersistenceFailure(i, "purchase_event_failed", err), err
	}
	return CapabilityResult{CallID: i.CallID, CapabilityName: i.CapabilityName, Status: "completed", Output: map[string]any{"purchase_id": purchaseID, "items": items, "already_owned": alreadyOwned}, ProviderRequestID: i.ProviderRequestID, CorrelationID: "wardrobe-purchase:" + operation}, nil
}

// replyEffectShop is what the current place sells, for matching the names
// in [换装] and [买下] (the same hourly order the chat context shows).
func (i *appADKCapabilityInvoker) replyEffectShop(ctx context.Context) []shopSKU {
	if i.app == nil || i.app.DB == nil || i.app.DB.Pool() == nil {
		return nil
	}
	now := i.app.now().UTC()
	_, life, err := i.app.readLifeContextSnapshotAt(ctx, i.request.FluctlightID, now)
	if err != nil {
		i.recordReplyEffectDiagnostic(ctx, "reply.effects.unavailable", map[string]any{"error": err.Error(), "stage": "shop"})
		return nil
	}
	skus, err := readShopForSale(ctx, i.app.DB.Pool(), i.request.FluctlightID, stringValue(life["place_id"]), now.Format("2006010215"), 40)
	if err != nil {
		i.recordReplyEffectDiagnostic(ctx, "reply.effects.unavailable", map[string]any{"error": err.Error(), "stage": "shop"})
		return nil
	}
	return skus
}

// runReplyBuy buys what a [买下] tag names: a tried-on shop item by its
// description, else a SKU of this shop by name. A bare [买下] buys the
// shop try-ons she is wearing now.
func (i *appADKCapabilityInvoker) runReplyBuy(ctx context.Context, replyCallID string, identity aiagent.ADKToolCallModelIdentity, names []string) {
	wardrobe := i.replyEffectWardrobe()
	if wardrobe == nil {
		return
	}
	available, worn, err := wardrobe(ctx)
	if err != nil {
		i.recordReplyEffectDiagnostic(ctx, "reply.effects.unavailable", map[string]any{"error": err.Error(), "stage": "buy"})
		return
	}
	var tried []map[string]any
	for _, item := range available {
		if stringValue(item["ownership"]) == "borrowed" && stringValue(item["source_world_item_id"]) != "" {
			tried = append(tried, item)
		}
	}
	itemIDs, skuIDs, unresolved := replyBuyTargets(names, tried, worn, i.replyEffectShop(ctx))
	if len(unresolved) > 0 {
		i.recordReplyEffectDiagnostic(ctx, "reply.effects.buy_unresolved", map[string]any{"names": unresolved})
	}
	if len(itemIDs)+len(skuIDs) == 0 {
		return
	}
	args := map[string]any{"reason": "在店里决定买下"}
	if len(itemIDs) > 0 {
		args["item_ids"] = itemIDs
	}
	if len(skuIDs) > 0 {
		args["world_item_ids"] = skuIDs
	}
	i.runReplyEffectTool(ctx, replyCallID, identity, 5, wardrobeBuyCapabilityName, args)
}

func replyBuyTargets(names []string, tried, worn []map[string]any, shop []shopSKU) (itemIDs, skuIDs, unresolved []string) {
	add := func(list []string, id string) []string {
		if id == "" || containsString(list, id) {
			return list
		}
		return append(list, id)
	}
	if len(names) == 0 {
		triedIDs := map[string]bool{}
		for _, item := range tried {
			triedIDs[stringValue(item["id"])] = true
		}
		for _, item := range worn {
			if id := stringValue(item["id"]); triedIDs[id] {
				itemIDs = add(itemIDs, id)
			}
		}
		if len(itemIDs) == 0 {
			unresolved = append(unresolved, "")
		}
		return itemIDs, skuIDs, unresolved
	}
	for _, name := range names {
		if id := matchWardrobeName(name, tried); id != "" {
			itemIDs = add(itemIDs, id)
			continue
		}
		if sku, ok := matchShopSKU(name, shop); ok {
			skuIDs = add(skuIDs, sku.ID)
			continue
		}
		unresolved = append(unresolved, name)
	}
	if len(itemIDs) > 8 {
		itemIDs = itemIDs[:8]
	}
	if len(skuIDs) > 8 {
		skuIDs = skuIDs[:8]
	}
	return itemIDs, skuIDs, unresolved
}
