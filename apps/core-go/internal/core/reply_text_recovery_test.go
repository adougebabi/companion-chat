package core

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
)

// Samples are taken from MeroMero replies in the 2026-12-09 offline probe.
func TestRecoverReplyTextFormats(t *testing.T) {
	cases := []struct {
		name, content, format, intent string
		want                          []replyPart
	}{
		{
			name:    "gemma tool dialect with list residue",
			content: `conversation_reply{decision:{response_intent:<|"|>犹豫是否要去苏州<|"|>},parts:[{text:<|"|>苏州？</li>突然想去哪儿逛逛吗？</li></li>',type:<|"|>speech<|"|>},{text:<|"|>低头看了看手机。</li>',type:<|"|>action<|"|>},{text:<|"|>先别急着答应<|"|>,type:<|"|>thought<|"|>}]}`,
			format:  replyTextFormatGemma, intent: "犹豫是否要去苏州",
			want: []replyPart{{replyPartSpeech, "苏州？突然想去哪儿逛逛吗？"}, {replyPartAction, "低头看了看手机。"}, {replyPartThought, "先别急着答应"}},
		},
		{
			name:    "gemma dialect with a typo key and truncated tail",
			content: `conversation_reply{decision:{response_intent:<|"|>回答关于猫的问题<|"|>},parts:{parts:[{text:<|"|>它正搁我腿上打呼噜呢。<|"|>,type:<|"|>speech<|"|>},{text:<|"|>捏了捏它的肉垫。<|"|>,typei:<|"|>action<|"|>},{text:<|"|>怎么突然问`,
			format:  replyTextFormatGemma, intent: "回答关于猫的问题",
			want: []replyPart{{replyPartSpeech, "它正搁我腿上打呼噜呢。"}, {replyPartAction, "捏了捏它的肉垫。"}, {replyPartSpeech, "怎么突然问"}},
		},
		{
			name: "json object",
			content: "conversation_reply: {\n  \"decision\": {\"response_intent\": \"解释最近忙\"},\n  \"parts\": [\n    {\"text\": \"最近在赶一个商稿。\", \"type\": \"speech\"},\n" +
				"    {\"type\": \"action\", \"text\": \"揉了揉手腕\"}\n  ]\n}",
			format: replyTextFormatJSON, intent: "解释最近忙",
			want: []replyPart{{replyPartSpeech, "最近在赶一个商稿。"}, {replyPartAction, "揉了揉手腕"}},
		},
		{
			name:    "yaml parts",
			content: "decision:\n  response_intent: 委婉拒绝\n\nparts:\n  - text: 哇，这么大方？\n    type: speech\n  - text: 盯着屏幕发愣\n    type: action\n",
			format:  replyTextFormatYAML, intent: "委婉拒绝",
			want: []replyPart{{replyPartSpeech, "哇，这么大方？"}, {replyPartAction, "盯着屏幕发愣"}},
		},
		{
			name:    "xml part tags with untagged speech",
			content: "有空啊，你是想去哪儿逛逛？\n\n<thought>\n突然约旅行？\n</thought>\n\n<action>\n放下手里的数位笔\n</action>\n\n<speech>刚把稿子推倒重来</speech>",
			format:  replyTextFormatXML,
			want:    []replyPart{{replyPartSpeech, "有空啊，你是想去哪儿逛逛？"}, {replyPartThought, "突然约旅行？"}, {replyPartAction, "放下手里的数位笔"}, {replyPartSpeech, "刚把稿子推倒重来"}},
		},
		{
			name:    "xml text and type pairs",
			content: "<conversation_reply>\n<decision><response_intent>继续闲聊</response_intent></decision>\n<parts>\n<part>\n<text>线稿卡住了</text>\n<type>speech</type>\n</part>\n<part>\n<text>团子在旁边踩奶</text>\n<type>action</type>\n</part>\n</parts>\n</conversation_reply>",
			format:  replyTextFormatXML, intent: "继续闲聊",
			want: []replyPart{{replyPartSpeech, "线稿卡住了"}, {replyPartAction, "团子在旁边踩奶"}},
		},
		{
			name:    "label lines alone and inline",
			content: "thought\n苏州？去两天的话，时间好像有点紧。\n\naction 停下笔，手扶着下巴。\n\nspeech 诶，你突然这么说？",
			format:  replyTextFormatLabels,
			want:    []replyPart{{replyPartThought, "苏州？去两天的话，时间好像有点紧。"}, {replyPartAction, "停下笔，手扶着下巴。"}, {replyPartSpeech, "诶，你突然这么说？"}},
		},
		{
			name:    "bracketed and colon labels",
			content: "[thought: 有点无聊。]\n[speech: 闲得发慌。]\n还没呢，你呢？\nthought: 先问问他。",
			format:  replyTextFormatLabels,
			want:    []replyPart{{replyPartThought, "有点无聊。"}, {replyPartSpeech, "闲得发慌。"}, {replyPartSpeech, "还没呢，你呢？"}, {replyPartThought, "先问问他。"}},
		},
		{
			name:    "action tag stays in speech for the formal capability",
			content: "<speech>换好了，给你看看</speech>\n<speech>[拍照: 镜前自拍]</speech>",
			format:  replyTextFormatXML,
			want:    []replyPart{{replyPartSpeech, "换好了，给你看看"}, {replyPartSpeech, "[拍照: 镜前自拍]"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := recoverReplyText(tc.content)
			if !ok {
				t.Fatalf("not recovered: %q", tc.content)
			}
			if got.Format != tc.format || got.Intent != tc.intent {
				t.Fatalf("format/intent = %q/%q, want %q/%q", got.Format, got.Intent, tc.format, tc.intent)
			}
			if !reflect.DeepEqual(got.Parts, tc.want) {
				t.Fatalf("parts = %#v\nwant   %#v", got.Parts, tc.want)
			}
			for _, part := range got.Parts {
				for _, residue := range []string{`<|"|>`, "conversation_reply", "parts:", "</li>", "<thought>", "<speech>", "response_intent"} {
					if strings.Contains(part.Text, residue) {
						t.Fatalf("part %q keeps markup %q", part.Text, residue)
					}
				}
			}
		})
	}
}

func TestRecoverReplyTextLeavesPlainProseAndOtherTools(t *testing.T) {
	for _, content := range []string{
		"Rejected private prose candidate",
		"还没呢，刚忙完。你呢？",
		`memory_recall{query:<|"|>她的生日<|"|>}`,
		`memory_event{text:<|"|>他喜欢猫<|"|>,type:<|"|>speech<|"|>}`,
		"<thought>只想想不说</thought>",
		"",
	} {
		if got, ok := recoverReplyText(content); ok {
			t.Fatalf("recovered %q as %#v", content, got)
		}
	}
}

// A recovered reply matches the native call with the same content once the
// formal argument normalisation runs.
func TestRecoveredReplyMatchesNativeArguments(t *testing.T) {
	recovered, ok := recoverReplyText(`conversation_reply{decision:{response_intent:<|"|>打招呼<|"|>},parts:[{text:<|"|>晚上好呀<|"|>,type:<|"|>speech<|"|>},{text:<|"|>伸了个懒腰<|"|>,type:<|"|>action<|"|>}]}`)
	if !ok {
		t.Fatal("not recovered")
	}
	native, err := normalizeReplyParts([]any{map[string]any{"type": "speech", "text": "晚上好呀"}, map[string]any{"type": "action", "text": "伸了个懒腰"}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(recovered.Parts, native) {
		t.Fatalf("recovered %#v, native %#v", recovered.Parts, native)
	}
}

type recordingRuntimeSupport struct {
	ProviderRuntimeSupport
	events []map[string]any
}

func (r *recordingRuntimeSupport) RecordDiagnosticEvent(_ context.Context, eventType, _, _, _, _ string, payload any) {
	r.events = append(r.events, map[string]any{"type": eventType, "payload": payload})
}

func TestRecoverConversationReplyMessageBuildsOneReplyCall(t *testing.T) {
	ctx := withPhysicalModelRequestPolicy(context.Background(), conversationPublicationPhysicalRequestPolicy{})
	trace := &ADKCapabilityTrace{}
	ctx = withADKCapabilityContext(ctx, conversationPublicationTestInvoker{trace: trace}, trace, nil)
	support := &recordingRuntimeSupport{}
	message := &schema.Message{Role: schema.Assistant, Content: "<speech>在呢</speech>\n<action>抬头看了一眼手机</action>", ResponseMeta: &schema.ResponseMeta{FinishReason: "stop"}}
	got, ok := recoverConversationReplyMessage(ctx, support, message)
	if !ok {
		t.Fatal("not recovered")
	}
	if message.Content == "" || len(message.ToolCalls) != 0 {
		t.Fatal("the original message must not be mutated")
	}
	if got.Content != "" || len(got.ToolCalls) != 1 || got.ResponseMeta.FinishReason != "tool_calls" {
		t.Fatalf("recovered message = %#v", got)
	}
	call := got.ToolCalls[0]
	if call.Function.Name != conversationReplyCapabilityName || !strings.HasPrefix(call.ID, recoveredReplyCallPrefix) {
		t.Fatalf("call = %#v", call)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
		t.Fatal(err)
	}
	if len(arrayValue(args["parts"])) != 2 || stringValue(mapValue(args["decision"])["response_intent"]) != "reply" {
		t.Fatalf("args = %#v", args)
	}
	if err := validateConversationPublicationCorrection(context.WithValue(ctx, conversationPublicationCorrectionKey{}, true), got); err != nil {
		t.Fatalf("recovered call must satisfy the correction boundary: %v", err)
	}
	if len(support.events) != 1 || support.events[0]["type"] != "reply.output.recovered" {
		t.Fatalf("diagnostics = %#v", support.events)
	}
	again, _ := recoverConversationReplyMessage(ctx, support, message)
	if again.ToolCalls[0].ID != call.ID {
		t.Fatal("the Core call ID must be stable for the same text")
	}
	// A message that already has a native call, or a context without an open
	// publication, is left alone.
	if _, ok := recoverConversationReplyMessage(ctx, support, got); ok {
		t.Fatal("native calls must not be recovered again")
	}
	if _, ok := recoverConversationReplyMessage(context.Background(), support, message); ok {
		t.Fatal("recovery outside a conversation publication")
	}
}

// End to end through the Eino runtime: a reply written in the Gemma tool
// dialect is published as one conversation.reply without a correction request.
func TestTextualReplyPublishesThroughFormalRuntime(t *testing.T) {
	gemma := `conversation_reply{decision:{response_intent:<|"|>打招呼<|"|>},parts:[{text:<|"|>晚上好呀</li><|"|>,type:<|"|>speech<|"|>},{text:<|"|>伸了个懒腰<|"|>,type:<|"|>action<|"|>}]}`
	for _, streaming := range []bool{false, true} {
		t.Run(map[bool]string{false: "generate", true: "stream"}[streaming], func(t *testing.T) {
			var requests []map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload map[string]any
				_ = json.NewDecoder(r.Body).Decode(&payload)
				requests = append(requests, payload)
				message := map[string]any{"role": "assistant", "content": gemma}
				if len(requests) > 1 {
					message = map[string]any{"role": "assistant", "content": jsonString(map[string]any{"action_type": "reply", "response_intent": "published", "influences": []any{}})}
				}
				if payload["stream"] == true {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", jsonString(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": message, "finish_reason": "stop"}}}))
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": message, "finish_reason": "stop"}}})
			}))
			defer server.Close()
			trace := &ADKCapabilityTrace{}
			ctx := withADKCapabilityContext(context.Background(), conversationPublicationTestInvoker{trace: trace}, trace, nil)
			ctx = withPhysicalModelRequestPolicy(ctx, conversationPublicationPhysicalRequestPolicy{})
			p := &ProviderClient{HTTP: server.Client()}
			_, err := p.generateWithEino(ctx, EinoModelCall{Assignment: providerAssignment{Role: "cognitive_assessment", BaseURL: server.URL, ModelID: "fake", Timeout: time.Second, TokenBudget: 4096, ContextWindowTokens: 131072, MaxInputTokens: 98304, PromptBudgetPolicyVersion: "prompt-budget.v1"}, Role: "cognitive_assessment", Messages: []map[string]any{{"role": "user", "content": "晚上好"}}, Definitions: []CapabilityDefinition{conversationReplyCapabilityDefinition()}, JSONMode: true, SchemaName: "conversation_turn_response", ResponseSchema: cognitiveTurnResponseSchema(), EnableStreaming: streaming, CorrelationID: "turn:text-reply"})
			if err != nil {
				t.Fatalf("textual reply failed the turn: %v", err)
			}
			// The committed reply ends the turn locally: no correction request.
			if len(requests) != 1 {
				t.Fatalf("physical requests = %d, want 1", len(requests))
			}
			if len(trace.Invocations) != 1 || trace.Invocations[0].CapabilityName != conversationReplyCapabilityName || !strings.HasPrefix(trace.Invocations[0].CallID, recoveredReplyCallPrefix) {
				t.Fatalf("invocations = %#v", trace.Invocations)
			}
			args := decodeObject(trace.Invocations[0].Arguments)
			parts := arrayValue(args["parts"])
			if len(parts) != 2 || stringValue(mapValue(parts[0])["text"]) != "晚上好呀" || stringValue(mapValue(parts[1])["type"]) != "action" {
				t.Fatalf("args = %s", trace.Invocations[0].Arguments)
			}
		})
	}
}
