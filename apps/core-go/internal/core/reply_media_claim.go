package core

import (
	"context"
	"regexp"
	"strings"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/ai/decision"
)

// A direct reply sometimes narrates taking or sending a picture ("拍了张全身照",
// "把插画发了过去") without calling media.image.generate, so nothing is sent.
// A local cue selects candidates; System One decides whether the reply really
// claims a picture was taken or sent now. A confirmed claim sends the reply
// back once with a correction; the second reply is published as it is.
const (
	replyMediaClaimPoint = "reply.media_claim"
	replyMediaClaimCode  = "reply_media_claim_without_image"
)

const replyMediaClaimDetail = "你在这条回复里写了已经拍照或把图片发给对方，但这一轮没有调用 media_image_generate，所以什么都没有发出去。想发就先调用 media_image_generate（intent 写清画面），拿到结果再用 conversation_reply 回复；不想发就重写这条回复，不要说已经拍了或发了。"

const replyMediaClaimInstructions = "The state holds a chat reply the character is about to send: speech is what they say, action is what they visibly do. Does the reply say that the character has, in this moment, already taken a photo or already sent a picture (photo, selfie, drawing, artwork, screenshot) to the other person? Answer no when it is only a plan, an offer, a question, a refusal, a hypothetical, an earlier picture being remembered, or a gesture such as patting someone."

// replyMediaClaimCue is only a prefilter for the System One question; it is
// never evidence on its own.
var replyMediaClaimCue = regexp.MustCompile(`拍了?[一几两]?[张下]|拍下|拍好|自拍|照片|相片|全身照|半身照|合照|截图|截了|插画|画作|立绘|图片|张图|发了?过去|发给你|发你|传给你|递给你看|给你看`)

func replyMediaClaimCandidate(arguments []byte) (speech, action []string, ok bool) {
	parts, err := normalizeReplyParts(arrayValue(decodeObject(arguments)["parts"]))
	if err != nil {
		return nil, nil, false
	}
	cue := false
	for _, part := range parts {
		switch part.Type {
		case replyPartSpeech:
			speech = append(speech, part.Text)
		case replyPartAction:
			action = append(action, part.Text)
		default:
			continue
		}
		if replyMediaClaimCue.MatchString(part.Text) {
			cue = true
		}
	}
	return speech, action, cue
}

// replyMediaClaimChecked reports whether this turn already called the image
// tool or already received this correction.
func replyMediaClaimChecked(trace *ADKCapabilityTrace) bool {
	if trace == nil {
		return true
	}
	invocations, results := trace.Snapshot()
	for _, invocation := range invocations {
		if invocation.CapabilityName == "media.image.generate" {
			return true
		}
	}
	for _, result := range results {
		if result.ErrorCode == replyMediaClaimCode {
			return true
		}
	}
	return false
}

func (i *appADKCapabilityInvoker) replyClaimsUnsentMedia(ctx context.Context, capability any, arguments []byte) (string, string, bool) {
	if _, direct := capability.(directMainReplyCapability); !direct || i.app == nil || i.request.Surface != CapabilitySurfaceConversation {
		return "", "", false
	}
	if !domainCapabilityEnabled(ctx, "media.image.generate") || replyMediaClaimChecked(i.trace) {
		return "", "", false
	}
	speech, action, cue := replyMediaClaimCandidate(arguments)
	if !cue {
		return "", "", false
	}
	service := i.app.systemOneService()
	if enabled, _ := service.EnabledWithError(ctx, replyMediaClaimPoint); !enabled {
		return "", "", false
	}
	projection := i.request.Projection
	if adkContext, ok := adkCapabilityContext(ctx); ok {
		if fresh := adkContext.Refresh.latestProjection(); fresh != nil {
			projection = *fresh
		}
	}
	state := map[string]any{"current_input": projection.CurrentUserText, "speech": strings.Join(speech, "\n"), "action": strings.Join(action, "\n")}
	result, outcome, err := i.app.decideSystemOne(ctx, replyMediaClaimPoint, i.app.systemOneScope(ctx, projection, replyMediaClaimPoint), state, "reply_media_claim", replyMediaClaimInstructions)
	if err != nil {
		// System One is an optional judgment; the reply is never held on it.
		return "", "", false
	}
	switch outcome {
	case decision.Yes:
		_ = result.Finish(ctx, "applied", "media_claim_without_image", "")
		return replyMediaClaimCode, replyMediaClaimDetail, true
	case decision.No:
		_ = result.Finish(ctx, "applied", "no_media_claim", "")
	default:
		_ = result.Finish(ctx, "original_used", "", "")
	}
	return "", "", false
}
