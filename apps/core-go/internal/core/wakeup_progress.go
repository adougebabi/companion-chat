package core

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/cloudwego/eino/schema"
)

// WakeUp owns its termination policy. A stalled background run must never be
// forced into conversation.reply merely to finish a private-conversation turn.
type wakeUpPhysicalRequestPolicy struct{}

func (wakeUpPhysicalRequestPolicy) DecidePhysicalModelRequest(ctx context.Context) (physicalModelRequestDecision, error) {
	if err := ctx.Err(); err != nil {
		return physicalModelRequestDecision{}, err
	}
	if conversationLoopNeedsReply(ctx) {
		return physicalModelRequestDecision{}, newCapabilityError("tool_progress_stalled", false, errors.New("tool_progress_stalled"))
	}
	return physicalModelRequestDecision{ToolChoice: schema.ToolChoiceAllowed}, nil
}

func wakeUpRepeatedRejectedArguments(trace *ADKCapabilityTrace, name string, arguments json.RawMessage) bool {
	return repeatedRejectedArguments(trace, name, arguments, false)
}

// chatRepeatedFailedArguments bounds chat turns only for side actions whose
// runtime failure was handed back to the model; handled rejections keep their
// own conversation feedback budget.
func chatRepeatedFailedArguments(trace *ADKCapabilityTrace, name string, arguments json.RawMessage) bool {
	return repeatedRejectedArguments(trace, name, arguments, true)
}

// chatToolProgressStalledCode marks the no-effect result returned to a chat
// model that repeated already failed arguments.
const chatToolProgressStalledCode = "tool_progress_stalled"

// conversationReplyAfterStall reports whether the latest non-directory result
// is the stalled side action; the turn then continues only with the reply.
func conversationReplyAfterStall(trace *ADKCapabilityTrace) bool {
	if trace == nil {
		return false
	}
	_, results := trace.Snapshot()
	for index := len(results) - 1; index >= 0; index-- {
		result := results[index]
		if result.CapabilityName == capabilityCatalogName {
			continue
		}
		return result.CapabilityName != conversationReplyCapabilityName && result.Status == "handled" && stringValue(mapValue(result.Output)["warning_code"]) == chatToolProgressStalledCode
	}
	return false
}

func repeatedRejectedArguments(trace *ADKCapabilityTrace, name string, arguments json.RawMessage, failedOnly bool) bool {
	if trace == nil {
		return false
	}
	calls, results := trace.Snapshot()
	byID := map[string]CapabilityInvocation{}
	for _, call := range calls {
		byID[call.CallID] = call
	}
	for index := len(results) - 1; index >= 0; index-- {
		result := results[index]
		// A committed effect can change a precondition; permit reconsideration.
		if result.Status == "accepted" || result.Status == "completed" && result.CapabilityName != capabilityCatalogName {
			return false
		}
		out := mapValue(result.Output)
		if result.CapabilityName == name && (result.Status == "failed" || !failedOnly && result.Status == "handled") && out["effect_applied"] == false && out["retry_same_arguments"] == false {
			call, exists := byID[result.CallID]
			if exists && jsonString(decodeObject(call.Arguments)) == jsonString(decodeObject(arguments)) {
				return true
			}
		}
	}
	return false
}
