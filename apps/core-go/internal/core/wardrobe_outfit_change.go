package core

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
	"github.com/jackc/pgx/v5"
)

// Outfits change as whole sets (T-410). Changing into one named garment used
// to replace only that slot, so a new dress went with the old shoes, socks
// and hat. wardrobe.wear mode "outfit" takes the garments that must be worn
// (anchors) and resolves a complete outfit:
//
//  1. outfit_id: exactly that outfit;
//  2. a saved outfit of the working profile that contains every anchor and
//     whose items are all available (most recently updated first);
//  3. otherwise a trial outfit: the current wear without every slot an anchor
//     takes or conflicts with (a one-piece against tops and bottoms), plus the
//     anchors, and for each coordinating slot the item System One says goes
//     best with the anchors where the character is. The worn item is one
//     option, never the default. The trial outfit is saved (kind=trial) so it
//     can be bought or kept later.
//
// The whole outfit is then worn (full) and becomes the current outfit.

const wardrobeOutfitTrialKind = "trial"

// wardrobeBodyRole maps a stored slot to the body area it dresses.
func wardrobeBodyRole(slot string) string {
	switch strings.ToLower(strings.TrimSpace(slot)) {
	case "full_body", "dress", "onepiece", "one_piece", "jumpsuit":
		return "full_body"
	}
	return firstString(clothingTypeForSlot(slot), slot)
}

// wardrobeRolesConflict: the two roles cannot be worn together. Accessories
// stack; everything else occupies its role alone.
func wardrobeRolesConflict(a, b string) bool {
	if a == "accessory" || b == "accessory" {
		return false
	}
	if a == b {
		return true
	}
	body := func(role string) bool { return role == "upper_body" || role == "lower_body" }
	return (a == "full_body" && body(b)) || (b == "full_body" && body(a))
}

type wardrobeRoleAsk struct {
	role     string
	optional bool
}

type wardrobeCandidate struct {
	ID, Slot, Role, Description string
}

// readWearableCandidates lists the items that can be worn now.
func readWearableCandidates(ctx context.Context, q DBTX, fid string) ([]wardrobeCandidate, error) {
	rows, err := q.Query(ctx, `SELECT i.id,i.slot,i.category,i.description FROM public.fluctlight_wardrobe_items i
		WHERE i.fluctlight_id=$1 AND i.archived_at IS NULL AND i.item_kind='wearable' AND i.availability='available'
		AND i.ownership IN ('owned','borrowed') AND `+inventorySourceVerifiedSQL+` ORDER BY i.slot,i.acquired_at,i.id`, fid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []wardrobeCandidate{}
	for rows.Next() {
		var item wardrobeCandidate
		var category string
		if err := rows.Scan(&item.ID, &item.Slot, &category, &item.Description); err != nil {
			return nil, err
		}
		item.Description = firstString(item.Description, category)
		item.Role = wardrobeBodyRole(item.Slot)
		items = append(items, item)
	}
	return items, rows.Err()
}

// wardrobeOutfitPlan is the resolved outfit carried from Prepare to ExecuteTx.
type wardrobeOutfitPlan struct {
	ItemIDs   []string          `json:"item_ids"`
	OutfitID  string            `json:"outfit_id,omitempty"`
	TrialName string            `json:"trial_name,omitempty"`
	Source    string            `json:"source"`
	Choices   map[string]string `json:"choices,omitempty"`
}

func (s *WardrobeService) planOutfitChange(ctx context.Context, fid, profileID string, anchors []string, outfitID string) (wardrobeOutfitPlan, error) {
	pool := s.repository.Pool()
	if outfitID = strings.TrimSpace(outfitID); outfitID != "" {
		ids, err := readOutfitItemIDs(ctx, pool, fid, outfitID)
		if err != nil {
			return wardrobeOutfitPlan{}, err
		}
		return wardrobeOutfitPlan{ItemIDs: ids, OutfitID: outfitID, Source: "outfit"}, nil
	}
	if len(anchors) == 0 {
		return wardrobeOutfitPlan{}, newCapabilityError("wardrobe_outfit_anchor_required", false, ErrInvalidArguments)
	}
	candidates, err := readWearableCandidates(ctx, pool, fid)
	if err != nil {
		return wardrobeOutfitPlan{}, err
	}
	byID := map[string]wardrobeCandidate{}
	for _, item := range candidates {
		byID[item.ID] = item
	}
	anchorItems := make([]wardrobeCandidate, 0, len(anchors))
	for _, id := range anchors {
		item, ok := byID[id]
		if !ok {
			return wardrobeOutfitPlan{}, newCapabilityError("wardrobe_item_unavailable", false, fmt.Errorf("%w: %s", ErrConflict, id))
		}
		anchorItems = append(anchorItems, item)
	}
	if saved, err := savedOutfitContaining(ctx, pool, fid, profileID, anchors); err != nil {
		return wardrobeOutfitPlan{}, err
	} else if saved != "" {
		ids, err := readOutfitItemIDs(ctx, pool, fid, saved)
		if err != nil {
			return wardrobeOutfitPlan{}, err
		}
		return wardrobeOutfitPlan{ItemIDs: ids, OutfitID: saved, Source: "saved_outfit"}, nil
	}
	worn, err := readCurrentWornItems(ctx, pool, fid)
	if err != nil {
		return wardrobeOutfitPlan{}, err
	}
	var scene map[string]any
	if s.clock != nil {
		_, scene, _ = resolveLifeContextSnapshotWith(ctx, pool, fid, s.clock().UTC())
	}
	chosen, choices := s.composeTrialOutfit(ctx, fid, anchorItems, worn, candidates, scene)
	descriptions := make([]string, 0, len(anchorItems))
	for _, item := range anchorItems {
		descriptions = append(descriptions, item.Description)
	}
	name := []rune("试穿 " + strings.Join(descriptions, "、"))
	if len(name) > 128 {
		name = name[:128]
	}
	return wardrobeOutfitPlan{ItemIDs: chosen, TrialName: string(name), Source: "trial", Choices: choices}, nil
}

// composeTrialOutfit keeps the anchors, drops the worn items they conflict
// with, and fills each coordinating role with what goes with the anchors.
func (s *WardrobeService) composeTrialOutfit(ctx context.Context, fid string, anchors []wardrobeCandidate, worn []map[string]any, candidates []wardrobeCandidate, life map[string]any) ([]string, map[string]string) {
	taken := map[string]bool{}
	selected := []string{}
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			selected = append(selected, id)
		}
	}
	for _, anchor := range anchors {
		taken[anchor.Role] = true
		add(anchor.ID)
	}
	conflicts := func(role string) bool {
		for anchorRole := range taken {
			if wardrobeRolesConflict(anchorRole, role) {
				return true
			}
		}
		return false
	}
	wornByRole := map[string][]map[string]any{}
	for _, item := range worn {
		role := wardrobeBodyRole(stringValue(item["slot"]))
		wornByRole[role] = append(wornByRole[role], item)
	}
	wornIDs := map[string]bool{}
	for _, item := range worn {
		wornIDs[stringValue(item["id"])] = true
	}
	// Worn items are offered separately, marked as worn.
	optionsByRole := map[string][]wardrobeCandidate{}
	for _, item := range candidates {
		if !seen[item.ID] && !wornIDs[item.ID] {
			optionsByRole[item.Role] = append(optionsByRole[item.Role], item)
		}
	}
	coversBody := taken["full_body"] || (taken["upper_body"] && taken["lower_body"])
	// Roles that complete the look. A body role is asked only when the
	// anchors change the body and leave that role open.
	changesBody := taken["full_body"] || taken["upper_body"] || taken["lower_body"]
	asks := []wardrobeRoleAsk{}
	for _, role := range []string{"upper_body", "lower_body"} {
		if changesBody && !coversBody && !taken[role] && !conflicts(role) {
			asks = append(asks, wardrobeRoleAsk{role, false})
		}
	}
	for _, role := range []string{"outer", "socks", "shoes", "accessory"} {
		if !taken[role] {
			asks = append(asks, wardrobeRoleAsk{role, role != "shoes" || len(wornByRole["shoes"]) == 0})
		}
	}
	asked := map[string]bool{}
	for _, entry := range asks {
		asked[entry.role] = true
	}
	// Worn items that neither conflict with the anchors nor are re-chosen stay
	// (underwear, and anything in a role nobody asks about).
	for role, items := range wornByRole {
		if taken[role] || conflicts(role) || asked[role] {
			continue
		}
		for _, item := range items {
			add(stringValue(item["id"]))
		}
	}
	choices := map[string]string{}
	answers := s.chooseCoordinatingItems(ctx, fid, anchors, wornByRole, optionsByRole, asks, life)
	for _, entry := range asks {
		answer, answered := answers[entry.role]
		switch {
		case answered && answer != "":
			add(answer)
			choices[entry.role] = answer
		case answered:
			choices[entry.role] = "none"
		default:
			// No usable answer: keep what is worn in that role unless it
			// conflicts; a required role takes its first option.
			kept := false
			for _, item := range wornByRole[entry.role] {
				if !conflicts(entry.role) {
					add(stringValue(item["id"]))
					kept = true
				}
			}
			if !kept && !entry.optional && len(optionsByRole[entry.role]) > 0 {
				add(optionsByRole[entry.role][0].ID)
			}
			choices[entry.role] = "kept"
		}
	}
	return selected, choices
}

// chooseCoordinatingItems asks System One, in one request, which item goes
// with the anchors in each role. The returned map holds an item ID, or "" for
// none; a role without a usable answer is absent.
func (s *WardrobeService) chooseCoordinatingItems(ctx context.Context, fid string, anchors []wardrobeCandidate, wornByRole map[string][]map[string]any, optionsByRole map[string][]wardrobeCandidate, asks []wardrobeRoleAsk, life map[string]any) map[string]string {
	answers := map[string]string{}
	if s.app == nil {
		return answers
	}
	service := s.app.systemOneService()
	if on, err := service.EnabledWithError(ctx, replyOutfitClaimPoint); err != nil || !on {
		return answers
	}
	labels := map[string]map[string]string{}
	candidates := []decision.Candidate{}
	for _, entry := range asks {
		options := append([]wardrobeCandidate{}, optionsByRole[entry.role]...)
		for _, item := range wornByRole[entry.role] {
			options = append(options, wardrobeCandidate{ID: stringValue(item["id"]), Description: stringValue(item["description"]) + "（正穿着）"})
		}
		if len(options) == 0 || (len(options) == 1 && !entry.optional) {
			if len(options) == 1 {
				answers[entry.role] = options[0].ID
			}
			continue
		}
		criteria := map[string]string{}
		labels[entry.role] = map[string]string{}
		for index, item := range options {
			label := fmt.Sprintf("item_%d", index+1)
			criteria[label] = item.Description
			labels[entry.role][label] = item.ID
		}
		if entry.optional {
			criteria["none"] = "nothing in this slot"
		}
		candidates = append(candidates, decision.Candidate{Point: replyOutfitClaimPoint, ID: "outfit_complete:" + entry.role, Question: decision.Question{Type: "choice",
			Instructions: "The state lists the clothing the character is putting on now and where she is. For the " + entry.role + " slot, which item completes this outfit best?",
			Criteria:     criteria}})
	}
	if len(candidates) == 0 {
		return answers
	}
	anchorText := make([]string, 0, len(anchors))
	for _, item := range anchors {
		anchorText = append(anchorText, item.Description)
	}
	state := jsonString(map[string]any{"putting_on": anchorText, "scene": stringValue(life["scene"]), "activity": stringValue(life["activity"]), "location": stringValue(life["location"])})
	results, err := service.DecideWithBatchState(ctx, replyOutfitClaimPoint, decision.Scope{ActorSelf: fid, RunID: "outfit-complete:" + stableDigest(fid + state)[:16]}, candidates, func([]decision.Candidate) string { return state })
	if err != nil {
		return answers
	}
	for index := range results {
		result := &results[index]
		role := strings.TrimPrefix(result.Record.CandidateID, "outfit_complete:")
		var choice string
		if answer, _ := result.AdmitAnswer(ctx); answer != nil {
			choice = wardrobeArgmax(answer.Probabilities)
		}
		status := "original_used"
		if choice == "none" {
			answers[role], status = "", "applied"
		} else if id := labels[role][choice]; id != "" {
			answers[role], status = id, "applied"
		}
		_ = result.Finish(ctx, status, "outfit_completed", "")
	}
	return answers
}

// wardrobeArgmax picks the most likely option; any pick completes an outfit,
// so no share threshold applies. Ties break by option name for replay.
func wardrobeArgmax(probabilities map[string]float64) string {
	options := make([]string, 0, len(probabilities))
	for option := range probabilities {
		if option != "unclear" {
			options = append(options, option)
		}
	}
	sort.Strings(options)
	best, value := "", -1.0
	for _, option := range options {
		if probabilities[option] > value {
			best, value = option, probabilities[option]
		}
	}
	return best
}

func readOutfitItemIDs(ctx context.Context, q DBTX, fid, outfitID string) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT item_id FROM public.fluctlight_wardrobe_outfit_items WHERE fluctlight_id=$1 AND outfit_id=$2 ORDER BY slot,item_id`, fid, outfitID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, newCapabilityError("outfit_not_found", false, ErrNotFound)
	}
	return ids, nil
}

// savedOutfitContaining returns the most recently updated saved outfit of the
// profile that holds every anchor and whose items can all be worn now.
func savedOutfitContaining(ctx context.Context, q DBTX, fid, profileID string, anchors []string) (string, error) {
	var id string
	err := q.QueryRow(ctx, `SELECT o.id FROM public.fluctlight_wardrobe_outfits o
		WHERE o.fluctlight_id=$1 AND o.profile_id=$2 AND o.kind='saved'
		AND (SELECT array_agg(r.item_id) FROM public.fluctlight_wardrobe_outfit_items r WHERE r.fluctlight_id=o.fluctlight_id AND r.outfit_id=o.id) @> $3::varchar[]
		AND NOT EXISTS (SELECT 1 FROM public.fluctlight_wardrobe_outfit_items r JOIN public.fluctlight_wardrobe_items i ON i.fluctlight_id=r.fluctlight_id AND i.id=r.item_id
			WHERE r.fluctlight_id=o.fluctlight_id AND r.outfit_id=o.id AND (i.availability<>'available' OR i.archived_at IS NOT NULL))
		ORDER BY o.updated_at DESC,o.id LIMIT 1`, fid, profileID, anchors).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

// wardrobeConflictingWornSlots lists the stored slots of worn items that a
// newly worn item displaces (a one-piece displaces tops and bottoms).
func wardrobeConflictingWornSlots(worn []map[string]any, selectedSlots []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, item := range worn {
		slot := stringValue(item["slot"])
		role := wardrobeBodyRole(slot)
		for _, selected := range selectedSlots {
			selectedRole := wardrobeBodyRole(selected)
			if slot != selected && selectedRole != role && wardrobeRolesConflict(selectedRole, role) && !seen[slot] {
				seen[slot] = true
				out = append(out, slot)
			}
		}
	}
	return out
}
