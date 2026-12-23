package core

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	wardrobeBorrowCapabilityName = "wardrobe.borrow"
	wardrobeReturnCapabilityName = "wardrobe.return"
)

// Borrowing uses the existing confirmed wardrobe Event and inventory authority.
// Registration deliberately does not wear the item or complete a purchase.
type wardrobeBorrowCapability struct {
	service   *WardrobeService
	returning bool
}

func wardrobeBorrowDefinition(returning bool) CapabilityDefinition {
	text := func(max int) map[string]any {
		return map[string]any{"type": "string", "minLength": 1, "maxLength": max}
	}
	name := wardrobeBorrowCapabilityName
	description := "Record actual authorized loans/try-ons: lender/items. Inspect/reuse IDs. Buying/wearing are separate; browsing is not receipt."
	properties := map[string]any{
		"lender": text(256), "reason": text(512),
		"items": map[string]any{"type": "array", "minItems": 1, "maxItems": 8, "items": objectSchema(map[string]any{
			"category": text(64), "slot": map[string]any{"type": "string", "maxLength": 64}, "description": text(512), "item_kind": enumStringSchema("wearable", "object"),
			"world_item_id": text(128),
		}, []string{"category", "slot", "description"}, false)},
	}
	required := []string{"lender", "reason", "items"}
	if returning {
		name = wardrobeReturnCapabilityName
		description = "Return borrowed IDs: unavailable, unworn, history kept. Never owned clothes; restore outfit separately via wardrobe.wear."
		properties = map[string]any{"reason": text(512), "item_ids": map[string]any{
			"type": "array", "minItems": 1, "maxItems": 8, "uniqueItems": true, "items": text(128),
		}}
		required = []string{"reason", "item_ids"}
	}
	return CapabilityDefinition{
		Name: name, Version: "v1", Type: CapabilityTypeAction, Description: description,
		Surfaces:        []CapabilitySurface{CapabilitySurfaceConversation, CapabilitySurfaceWakeUp, CapabilitySurfaceNativeCognition},
		RequiredContext: []ContextSlot{SlotCurrentLife}, FailurePolicy: FailurePolicyRequiredForVisibleClaim,
		InputSchema: objectSchema(properties, required, false), OutputSchema: openObjectSchema(),
		SideEffectClass: "native_projection", SuccessBoundary: "borrowed_inventory_committed", ConcurrencyClass: "exclusive", SupportsRetry: true,
	}
}

func (c wardrobeBorrowCapability) Definition() CapabilityDefinition {
	return wardrobeBorrowDefinition(c.returning)
}
func (c wardrobeBorrowCapability) RequiredContext() []ContextSlot {
	return []ContextSlot{SlotCurrentLife}
}
func (c wardrobeBorrowCapability) Execute(_ context.Context, i CapabilityInvocation, _ CapabilityContext) (CapabilityResult, error) {
	return executeToolRequired(i)
}
func (c wardrobeBorrowCapability) Prepare(ctx context.Context, i CapabilityInvocation, _ CapabilityContext) (CapabilityInvocation, error) {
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

func (c wardrobeBorrowCapability) ExecuteTx(ctx context.Context, tx pgx.Tx, i CapabilityInvocation, current CapabilityContext) (CapabilityResult, error) {
	args, err := capabilityExecutionArguments(i, c.Definition())
	if err != nil {
		return failedCapabilityResult(i, "invalid_arguments", false), err
	}
	expected, found, err := capabilityPreparedData(i, "expected_wardrobe_revision")
	if err != nil || !found {
		return failedCapabilityResult(i, "borrowing_plan_missing", false), ErrInvalidArguments
	}
	fluctlightID := i.Metadata.FluctlightID
	at := time.Now().UTC()
	if c.service.clock != nil {
		at = c.service.clock().UTC()
	}
	if err := requireAwakeLifeTx(ctx, tx, fluctlightID, at); err != nil {
		return failedCapabilityResult(i, "life_state_sleeping", false), err
	}
	var revision int
	if err := tx.QueryRow(ctx, `SELECT revision FROM public.fluctlight_wardrobe_states WHERE fluctlight_id=$1 FOR UPDATE`, fluctlightID).Scan(&revision); err != nil {
		return failedCapabilityResult(i, "wardrobe_state_unavailable", true), err
	}
	if revision != intValue(expected) {
		return failedCapabilityResult(i, "wardrobe_revision_conflict", true), ErrConflict
	}
	if strings.TrimSpace(stringValue(args["reason"])) == "" || strings.TrimSpace(i.SourceFactID) == "" {
		return failedCapabilityResult(i, "borrowing_source_required", false), ErrInvalidArguments
	}
	kind := "wardrobe_gain"
	members := arrayValue(args["items"])
	if c.returning {
		kind, members = "wardrobe_unavailable", arrayValue(args["item_ids"])
	} else if strings.TrimSpace(stringValue(args["lender"])) == "" {
		return failedCapabilityResult(i, "borrowing_lender_required", false), ErrInvalidArguments
	}
	if len(members) < 1 || len(members) > 8 {
		return failedCapabilityResult(i, "borrowing_items_invalid", false), ErrInvalidArguments
	}
	var shopPlace string
	if !c.returning {
		_, life, err := resolveLifeContextSnapshotWith(ctx, tx, fluctlightID, at)
		if err != nil {
			return borrowingPersistenceFailure(i, "borrowing_context_failed", err), err
		}
		shopPlace = stringValue(life["place_id"])
	}
	items := make([]any, 0, len(members))
	alreadyReturned := []string{}
	seen := map[string]bool{}
	skuSources := map[int]shopSKU{}
	for index, member := range members {
		var effect map[string]any
		if c.returning {
			itemID := strings.TrimSpace(stringValue(member))
			if seen[itemID] {
				continue
			}
			seen[itemID] = true
			var ownership, availability, itemKind string
			if err := tx.QueryRow(ctx, `SELECT ownership,availability,item_kind FROM public.fluctlight_wardrobe_items WHERE fluctlight_id=$1 AND id=$2 FOR UPDATE`, fluctlightID, itemID).Scan(&ownership, &availability, &itemKind); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return failedCapabilityResult(i, "wardrobe_item_not_found", false), ErrNotFound
				}
				return failedCapabilityResult(i, "wardrobe_item_read_failed", true), err
			}
			if ownership != "borrowed" || availability != "available" || (itemKind != "wearable" && itemKind != "object") {
				var confirmedReturn bool
				if ownership == "borrowed" && availability == "unavailable" && (itemKind == "wearable" || itemKind == "object") {
					if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.life_events WHERE fluctlight_id=$1 AND kind='wardrobe_unavailable' AND status='confirmed' AND id LIKE 'wardrobe_loan_%' AND result->'wardrobe_effect'->>'item_id'=$2)`, fluctlightID, itemID).Scan(&confirmedReturn); err != nil {
						return borrowingPersistenceFailure(i, "borrowing_return_proof_failed", err), err
					}
				}
				if confirmedReturn {
					alreadyReturned = append(alreadyReturned, itemID)
					continue
				}
				return failedCapabilityResultDetail(i, "borrowed_item_not_returnable", false, "Only available borrowed items can be returned; inspect current inventory."), ErrConflict
			}
			effect = map[string]any{"item_id": itemID}
		} else {
			item := mapValue(member)
			rawEffect := map[string]any{"category": item["category"], "slot": item["slot"], "description": item["description"], "ownership": "borrowed"}
			if value, present := item["item_kind"]; present {
				rawEffect["item_kind"] = value
			}
			// A shop try-on (T-415) is the SKU's own piece: its fields come
			// from the catalogue, and only at the shop that sells it.
			if skuID := strings.TrimSpace(stringValue(item["world_item_id"])); skuID != "" {
				record, err := readAvailableWorldItem(ctx, tx, fluctlightID, skuID)
				if errors.Is(err, ErrNotFound) {
					return handledCapabilityResult(i, "shop_item_unavailable", "needs_input", map[string]any{"world_item_id": skuID, "recovery": "Use a SKU this shop sells now. Nothing was tried on."}), nil
				}
				if err != nil {
					return borrowingPersistenceFailure(i, "borrowing_catalogue_failed", err), err
				}
				piece, components, err := shopSKUFromRecord(record)
				if err != nil || len(components) > 0 {
					return handledCapabilityResult(i, "shop_item_not_a_piece", "needs_input", map[string]any{"world_item_id": skuID, "recovery": "Try on each piece of a set by its own world_item_id. Nothing was tried on."}), nil
				}
				sold, err := shopSellsAt(ctx, tx, piece, shopPlace)
				if err != nil {
					return borrowingPersistenceFailure(i, "borrowing_catalogue_failed", err), err
				}
				if !sold {
					return handledCapabilityResult(i, "shop_place_required", "needs_input", map[string]any{"world_item_id": skuID, "required_place_id": piece.PlaceID, "recovery": "Try it on at the shop that sells it. Nothing was tried on."}), nil
				}
				rawEffect = map[string]any{"category": piece.Category, "slot": piece.Slot, "description": piece.Description, "ownership": "borrowed", "item_kind": piece.Kind}
				skuSources[index] = piece
			}
			effect, err = validateWardrobeEventEffect(kind, rawEffect)
			if err != nil {
				return failedCapabilityResult(i, "borrowed_item_invalid", false), err
			}
			identity := cloneMap(effect)
			identity["item_kind"] = firstString(effect["item_kind"], "wearable")
			key := stableDigest(jsonString(identity))
			if seen[key] {
				return failedCapabilityResult(i, "borrowed_item_duplicate", false), ErrInvalidArguments
			}
			seen[key] = true
		}
		eventID := "wardrobe_loan_" + stableDigest(fluctlightID+"\x1f"+i.CapabilityName+"\x1f"+capabilityOperationID(i)+fmt.Sprintf("\x1f%d", index))
		_, beforeLife, err := resolveLifeContextSnapshotWith(ctx, tx, fluctlightID, at)
		if err != nil {
			return borrowingPersistenceFailure(i, "borrowing_context_failed", err), err
		}
		result := map[string]any{
			"id": eventID, "revision": 1, "status": "confirmed", "replayed": false,
			"expected_context_revision": beforeLife["context_revision"], "resulting_context_revision": beforeLife["context_revision"],
			"wardrobe_effect": effect, "reason": args["reason"], "lender": args["lender"], "source_fact_id": i.SourceFactID,
		}
		if current.Life != nil {
			result["loan_context"] = current.Life.Data
		}
		// This is a completed inventory fact, never a new active scene Event.
		if _, err := tx.Exec(ctx, `INSERT INTO public.life_events(id,fluctlight_id,kind,start_at,end_at,activity,status,revision,evidence_refs,idempotency_key,request_digest,result,expires_at) VALUES($1,$2,$3,$4::timestamptz - interval '1 microsecond',$4::timestamptz,$5,'confirmed',1,$6,$7,$8,$9,$4::timestamptz)`, eventID, fluctlightID, kind, at, args["reason"], jsonBytes([]any{i.SourceFactID}), "loan:"+eventID, stableDigest(jsonString(result)), jsonBytes(result)); err != nil {
			return borrowingPersistenceFailure(i, "borrowing_event_failed", err), err
		}
		output, err := applyWardrobeEffectFromConfirmedEventTx(ctx, tx, fluctlightID, eventID, kind, effect)
		if err != nil {
			return borrowingPersistenceFailure(i, "borrowing_effect_failed", err), err
		}
		_, afterLife, err := resolveLifeContextSnapshotWith(ctx, tx, fluctlightID, at)
		if err != nil {
			return borrowingPersistenceFailure(i, "borrowing_context_failed", err), err
		}
		result["resulting_context_revision"] = afterLife["context_revision"]
		if _, err := tx.Exec(ctx, `UPDATE public.life_events SET result=$2 WHERE id=$1 AND fluctlight_id=$3`, eventID, jsonBytes(result), fluctlightID); err != nil {
			return borrowingPersistenceFailure(i, "borrowing_event_failed", err), err
		}
		if piece, linked := skuSources[index]; linked {
			if _, err := tx.Exec(ctx, `UPDATE public.fluctlight_wardrobe_items SET source_world_item_id=$3,source_world_item_revision=$4 WHERE fluctlight_id=$1 AND id=$2`, fluctlightID, output["item_id"], piece.ID, max(piece.Revision, 1)); err != nil {
				return borrowingPersistenceFailure(i, "borrowing_source_failed", err), err
			}
			output["world_item_id"] = piece.ID
		}
		output["ownership"] = "borrowed"
		if !c.returning {
			output["availability"] = "available"
			output["category"], output["slot"], output["description"] = effect["category"], effect["slot"], effect["description"]
			output["item_kind"] = firstString(effect["item_kind"], "wearable")
		}
		items = append(items, output)
	}
	if len(items) == 0 {
		return handledCapabilityResult(i, "wardrobe_return_already_recorded", "no_change", map[string]any{"already_returned": alreadyReturned}), nil
	}
	return CapabilityResult{CallID: i.CallID, CapabilityName: i.CapabilityName, Status: "completed", Output: map[string]any{"items": items, "already_returned": alreadyReturned}, ProviderRequestID: i.ProviderRequestID, CorrelationID: "wardrobe-loan:" + stableDigest(capabilityOperationID(i))}, nil
}

// A PostgreSQL syntax/type/schema error needs a code or deployment repair.
// Repeating the model's identical business request cannot fix it. Transient
// dependency errors retain the existing retry/recovery behavior.
func borrowingPersistenceFailure(i CapabilityInvocation, code string, err error) CapabilityResult {
	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) && strings.HasPrefix(postgresError.Code, "42") {
		return failedCapabilityResultDetail(i, code, false, "借用或归还未提交，物品状态没有改变。服务内部错误需要修复，重复相同调用无法解决；请说明尚未完成，不要继续换装或拍照来假装成功。")
	}
	return failedCapabilityResult(i, code, true)
}
