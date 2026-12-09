package core

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// readMediaCurrentPlace is how the place the character is at looks in a
// photo (T-414): its name and visual_prompt, else its description, scene and
// atmosphere. It is frozen on a self-in-frame image concept so the prompt
// model draws this place instead of a generic room. An archived place or one
// outside the character's world gives nothing.
func readMediaCurrentPlace(ctx context.Context, q lifeContextQuerier, fluctlightID, placeID string) (map[string]any, error) {
	if fluctlightID == "" || placeID == "" {
		return nil, nil
	}
	var name, description string
	var raw []byte
	err := q.QueryRow(ctx, `SELECT p.name,p.description,p.details FROM public.world_places p JOIN public.fluctlight_world_bindings b ON b.world_id=p.world_id WHERE p.id=$1 AND b.fluctlight_id=$2 AND p.status='active'`, placeID, fluctlightID).Scan(&name, &description, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return mediaPlaceView(name, description, decodeObject(raw)), nil
}

func mediaPlaceView(name, description string, details map[string]any) map[string]any {
	place := map[string]any{"name": strings.TrimSpace(name)}
	if visual := strings.TrimSpace(stringValue(details["visual_prompt"])); visual != "" {
		place["visual_prompt"] = truncateRunes(visual, 1000)
		return place
	}
	var parts []string
	for _, text := range []string{description, stringValue(details["scene"]), chatWorldText(details["atmosphere"])} {
		if text = strings.TrimSpace(text); text != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) > 0 {
		place["description"] = truncateRunes(strings.Join(parts, "；"), 1000)
	}
	return place
}
