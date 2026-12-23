package core

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Shop catalogue (T-415, T-416). A world item bound to a place is a SKU that
// place sells: a single piece (item_kind wearable|object) or a set
// (item_kind set) whose components are other single SKUs of the same world.
// The world is shared, so the catalogue belongs to the world, not to one
// character. Browsing never changes inventory; trying on borrows the pieces
// (linked to their SKU) and buying makes them owned.

const (
	shopSKUKindSet       = "set"
	shopSetMaxComponents = 8
	shopForSaleLimit     = 12
)

type shopSKU struct {
	ID          string
	Name        string
	Kind        string
	Category    string
	Slot        string
	Description string
	PlaceID     string
	Revision    int
	Components  []shopSKU
}

// pieces is what trying on or buying this SKU puts in the wardrobe.
func (s shopSKU) pieces() []shopSKU {
	if s.Kind == shopSKUKindSet {
		return s.Components
	}
	return []shopSKU{s}
}

func (s shopSKU) modelView() map[string]any {
	view := map[string]any{"name": s.Name}
	if s.Description != s.Name {
		view["description"] = s.Description
	}
	if s.Kind == shopSKUKindSet {
		names := make([]string, 0, len(s.Components))
		for _, piece := range s.Components {
			names = append(names, piece.Name)
		}
		view["set_pieces"] = strings.Join(names, " + ")
	}
	return view
}

// shopSKUFromRecord reads a world item row. A single piece needs the same
// fields as a wardrobe item; a set needs 1-8 component IDs. Components are
// read by the caller.
func shopSKUFromRecord(record map[string]any) (shopSKU, []string, error) {
	definition := mapValue(record["definition"])
	sku := shopSKU{
		ID: stringValue(record["id"]), Name: strings.TrimSpace(stringValue(record["name"])), PlaceID: stringValue(record["place_id"]),
		Revision: intValue(record["revision"]), Kind: strings.TrimSpace(stringValue(definition["item_kind"])),
		Category: strings.TrimSpace(stringValue(definition["category"])), Description: strings.TrimSpace(stringValue(definition["description"])),
	}
	if sku.Name == "" {
		sku.Name = sku.Description
	}
	if sku.Kind == shopSKUKindSet {
		var components []string
		for _, raw := range arrayValue(definition["components"]) {
			if id := strings.TrimSpace(stringValue(raw)); id != "" && id != sku.ID && !containsString(components, id) {
				components = append(components, id)
			}
		}
		if len(components) == 0 || len(components) > shopSetMaxComponents || sku.Description == "" {
			return shopSKU{}, nil, errors.New("shop_set_invalid")
		}
		if sku.Category == "" {
			sku.Category = "套装"
		}
		return sku, components, nil
	}
	normalized, err := normalizeShoppingItem(map[string]any{"item_kind": firstString(sku.Kind, "wearable"), "category": sku.Category, "slot": definition["slot"], "description": sku.Description})
	if err != nil {
		return shopSKU{}, nil, err
	}
	sku.Kind, sku.Slot = stringValue(normalized["item_kind"]), stringValue(normalized["slot"])
	return sku, nil, nil
}

const shopSKUColumns = `to_jsonb(i)`

// readShopSKU reads one available SKU of the character's world, with the
// pieces of a set. A set with a missing or unavailable piece is unavailable.
func readShopSKU(ctx context.Context, q lifeContextQuerier, fid, id string) (shopSKU, error) {
	record, err := readAvailableWorldItem(ctx, q, fid, id)
	if err != nil {
		return shopSKU{}, err
	}
	sku, components, err := shopSKUFromRecord(record)
	if err != nil {
		return shopSKU{}, err
	}
	for _, componentID := range components {
		pieceRecord, err := readAvailableWorldItem(ctx, q, fid, componentID)
		if err != nil {
			return shopSKU{}, err
		}
		piece, nested, err := shopSKUFromRecord(pieceRecord)
		if err != nil || len(nested) > 0 || piece.Kind == shopSKUKindSet {
			return shopSKU{}, errors.New("shop_set_component_invalid")
		}
		sku.Components = append(sku.Components, piece)
	}
	return sku, nil
}

func readAvailableWorldItem(ctx context.Context, q lifeContextQuerier, fid, id string) (map[string]any, error) {
	var raw []byte
	err := q.QueryRow(ctx, `SELECT `+shopSKUColumns+` FROM public.world_items i JOIN public.fluctlight_world_bindings b ON b.world_id=i.world_id WHERE b.fluctlight_id=$1 AND i.id=$2 AND i.available`, fid, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return decodeObject(raw), nil
}

// shopSellsAt: the SKU is sold at the place, directly or as a piece of a set
// sold there (a set's pieces may be listed elsewhere or nowhere).
func shopSellsAt(ctx context.Context, q lifeContextQuerier, sku shopSKU, placeID string) (bool, error) {
	if sku.PlaceID == "" || sku.PlaceID == placeID {
		return true, nil
	}
	if placeID == "" || len(sku.Components) > 0 {
		return false, nil
	}
	var sold bool
	err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM public.world_items s WHERE s.place_id=$1 AND s.available AND s.definition->>'item_kind'='set' AND s.definition->'components' ? $2)`, placeID, sku.ID).Scan(&sold)
	return sold, err
}

// readShopForSale lists what the place sells: up to limit SKUs, in an order
// that changes every hour so a large shop does not always show the same
// shelf. Malformed rows are skipped, never shown half-valid.
func readShopForSale(ctx context.Context, q lifeContextQuerier, fid, placeID, rotation string, limit int) ([]shopSKU, error) {
	if placeID == "" {
		return nil, nil
	}
	rows, err := q.Query(ctx, `SELECT i.id FROM public.world_items i JOIN public.fluctlight_world_bindings b ON b.world_id=i.world_id WHERE b.fluctlight_id=$1 AND i.place_id=$2 AND i.available ORDER BY md5(i.id||$3),i.id LIMIT $4`, fid, placeID, rotation, limit*2)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var skus []shopSKU
	for _, id := range ids {
		if len(skus) >= limit {
			break
		}
		sku, err := readShopSKU(ctx, q, fid, id)
		if errors.Is(err, ErrNotFound) || err != nil && strings.HasPrefix(err.Error(), "shop_") || err != nil && strings.HasPrefix(err.Error(), "shopping_") {
			continue
		}
		if err != nil {
			return nil, err
		}
		skus = append(skus, sku)
	}
	return skus, nil
}

// matchShopSKU finds the one SKU a garment name means, by its name or
// description (exact, else the only partial match).
func matchShopSKU(name string, skus []shopSKU) (shopSKU, bool) {
	for _, field := range []func(shopSKU) string{func(s shopSKU) string { return s.Name }, func(s shopSKU) string { return s.Description }} {
		items := make([]map[string]any, 0, len(skus))
		for index, sku := range skus {
			items = append(items, map[string]any{"id": strconv.Itoa(index), "description": field(sku)})
		}
		if found := matchWardrobeName(name, items); found != "" {
			index, _ := strconv.Atoi(found)
			return skus[index], true
		}
	}
	return shopSKU{}, false
}
