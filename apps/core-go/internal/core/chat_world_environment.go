package core

import (
	"strings"
)

// renderChatWorldEnvironment turns the world environment into readable lines
// for chat surfaces: the world, where the character is, who is around (name,
// what they do, whether the character knows them) and what is happening. Other
// surfaces keep the structured value; only this reading changes.
func renderChatWorldEnvironment(world map[string]any, depth int) string {
	indent := strings.Repeat("  ", depth)
	var builder strings.Builder
	line := func(label, text string) {
		if text = strings.TrimSpace(text); text != "" {
			builder.WriteString(indent + "- " + label + "：" + text + "\n")
		}
	}
	line("所在世界", joinNonEmpty("——", stringValue(world["name"]), stringValue(world["background"])))
	line("世界介绍", stringValue(world["description"]))
	line("世界规则", stringValue(world["rules"]))
	line("风格", stringValue(world["flavor"]))
	if place := mapValue(world["current_place"]); len(place) > 0 {
		text := joinNonEmpty("——", stringValue(place["name"]), stringValue(place["description"]))
		if atmosphere := chatWorldText(place["atmosphere"]); atmosphere != "" {
			text = joinNonEmpty("；", text, "氛围："+atmosphere)
		}
		line("你现在所在的地方", text)
	}
	if items, _ := chatMarkdownList(world["items_for_sale"]); len(items) > 0 {
		builder.WriteString(indent + "- 这里在卖（只是货架上的东西，不是你的；想试穿写[换装: 名称]，套装整套试穿；决定买下写[买下: 名称]，只写[买下]是买下正在试穿的）：\n")
		for _, raw := range items {
			item := mapValue(raw)
			text := joinNonEmpty("：", stringValue(item["name"]), stringValue(item["description"]))
			if pieces := strings.TrimSpace(stringValue(item["set_pieces"])); pieces != "" {
				text += "（套装：" + pieces + "）"
			}
			builder.WriteString(indent + "  - " + text + "\n")
		}
	}
	if items, _ := chatMarkdownList(world["nearby_public_npcs"]); len(items) > 0 {
		builder.WriteString(indent + "- 身边的人（你到了这里才看得到，只知道公开身份和正在做的事）：\n")
		for _, raw := range items {
			builder.WriteString(indent + "  - " + chatWorldNearbyNPC(mapValue(raw)) + "\n")
		}
	}
	if items, _ := chatMarkdownList(world["npc_opportunities"]); len(items) > 0 {
		builder.WriteString(indent + "- 可以上前打招呼的机会（是否上前由你决定）：\n")
		for _, raw := range items {
			item := mapValue(raw)
			// The expiry stays out: world values are not converted to the
			// character's local zone, and the chance is short-lived anyway.
			text := firstString(stringValue(item["npc_name"]), "附近的人")
			text += "［opportunity_id=" + stringValue(item["opportunity_id"]) + "，revision=" + chatMarkdownScalar(item["revision"]) + "］"
			builder.WriteString(indent + "  - " + text + "\n")
		}
	}
	if items, _ := chatMarkdownList(world["known_npcs"]); len(items) > 0 {
		parts := []string{}
		for _, raw := range items {
			item := mapValue(raw)
			name := strings.TrimSpace(stringValue(item["name"]))
			if name == "" {
				continue
			}
			if summary := strings.TrimSpace(stringValue(item["relationship_summary"])); summary != "" {
				name += "（" + summary + "）"
			}
			parts = append(parts, name)
		}
		line("这个世界里你认识的人", strings.Join(parts, "；"))
	}
	if items, _ := chatMarkdownList(world["active_world_effects"]); len(items) > 0 {
		parts := []string{}
		for _, raw := range items {
			if text := chatWorldText(mapValue(raw)["description"]); text != "" {
				parts = append(parts, text)
			}
		}
		line("世界里正在发生", strings.Join(parts, "；"))
	}
	return builder.String()
}

func chatWorldNearbyNPC(npc map[string]any) string {
	name := firstString(strings.TrimSpace(stringValue(npc["name"])), "一位不认识的人")
	if role := strings.TrimSpace(stringValue(npc["public_role"])); role != "" {
		name += "（" + role + "）"
	}
	parts := []string{name}
	if activity := strings.TrimSpace(stringValue(npc["npc_activity"])); activity != "" {
		parts = append(parts, "此刻："+activity)
	}
	if npc["known"] == true {
		known := "你认识"
		if label := strings.TrimSpace(stringValue(npc["relationship_label"])); label != "" {
			known += "，是你的" + label
		}
		if summary := strings.TrimSpace(stringValue(npc["relationship_summary"])); summary != "" {
			known += "：" + summary
		}
		parts = append(parts, known)
	} else {
		parts = append(parts, "你还不认识")
	}
	return strings.Join(parts, "，")
}

// chatWorldText reads an owner-authored value that may be plain text or a
// small structured object; structured values keep their exact JSON.
func chatWorldText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(typed)
	default:
		if chatMarkdownIsScalar(value) {
			return chatMarkdownScalar(value)
		}
		return renderProviderJSON(value)
	}
}

func joinNonEmpty(separator string, values ...string) string {
	parts := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, separator)
}
