package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/instant"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/core"
	browserboundary "github.com/fluctlight/local-ai-companion/apps/core-go/internal/httpapi/browser"
	"github.com/fluctlight/local-ai-companion/apps/core-go/internal/migrations"
)

const serviceKeyHeader = "X-Fluctlight-Service-Key"
const humanSessionHeader = "X-Fluctlight-Human-Session"

type Server struct {
	repository           core.Repository
	app                  *core.App
	serviceKey           string
	logger               *slog.Logger
	browserTrustedOrigin string
	browserSecureCookies bool
}

func NewApp(app *core.App, serviceKey string, logger *slog.Logger) *Server {
	server := New(app.DB, serviceKey, logger)
	server.app = app
	return server
}

func New(repository core.Repository, serviceKey string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	server := &Server{repository: repository, serviceKey: serviceKey, logger: logger}
	return server
}

// SetBrowserBoundary configures the public browser transport that is served
// by this same API process. It does not alter the protected /internal
// service-identity boundary.
func (s *Server) SetBrowserBoundary(trustedOrigin string, secureCookies bool) {
	s.browserTrustedOrigin = trustedOrigin
	s.browserSecureCookies = secureCookies
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", s.live)
	mux.HandleFunc("GET /health/ready", s.ready)
	mux.HandleFunc("GET /internal/platform/ping", s.ping)
	mux.HandleFunc("GET /internal/auth/session", s.session)
	mux.HandleFunc("POST /internal/auth/login", s.login)
	mux.HandleFunc("POST /internal/auth/setup", s.setup)
	mux.HandleFunc("GET /internal/auth/setup-status", s.setupStatus)
	mux.HandleFunc("POST /internal/auth/revoke-all", s.revokeAll)
	mux.HandleFunc("POST /internal/auth/revoke-current", s.revokeCurrent)
	mux.HandleFunc("POST /internal/auth/reset-password", s.resetPassword)
	mux.HandleFunc("GET /internal/settings", s.settings)
	mux.HandleFunc("PUT /internal/settings", s.updateSettings)
	mux.HandleFunc("GET /internal/providers/endpoints", s.providerEndpoints)
	mux.HandleFunc("PUT /internal/providers/endpoints", s.configureProviderEndpoint)
	mux.HandleFunc("GET /internal/providers", s.providerBindings)
	mux.HandleFunc("GET /internal/providers/endpoints/{endpointID}/models", s.providerModels)
	mux.HandleFunc("PUT /internal/providers/roles", s.configureProviderRole)
	mux.HandleFunc("GET /internal/actor-groups", s.actorGroups)
	mux.HandleFunc("POST /internal/actor-groups", s.createActorGroup)
	mux.HandleFunc("POST /internal/actor-groups/{groupID}/members", s.addActorGroupMember)
	mux.HandleFunc("DELETE /internal/actor-groups/{groupID}/members/{actorID}", s.removeActorGroupMember)
	mux.HandleFunc("POST /internal/fluctlights", s.createFluctlight)
	mux.HandleFunc("POST /internal/fluctlight-creations/analysis", s.analyzeCreation)
	for _, route := range []string{"DELETE /internal/media-assets/{assetID}", "GET /internal/media-assets/{assetID}/references", "GET /internal/media-deletions/{deletionID}", "POST /internal/media-deletions/{deletionID}/retry", "GET /internal/studio/materials/{materialID}", "GET /internal/studio/materials/{materialID}/history", "POST /internal/studio/materials/{materialID}/release", "POST /internal/studio/materials/{materialID}/retain", "POST /internal/fluctlights/{fluctlightID}/media-generations", "GET /internal/fluctlights/{fluctlightID}/media-generations", "GET /internal/fluctlights/{fluctlightID}/media-generations/{requestID}", "GET /internal/media-reference-grants", "POST /internal/media-reference-grants", "GET /internal/media-reference-grants/{grantID}", "POST /internal/media-reference-grants/{grantID}/revoke", "GET /internal/media-reference-grants/{grantID}/history", "GET /internal/media-reference-grants/{grantID}/uses", "GET /internal/fluctlights/{fluctlightID}/display-avatar", "PUT /internal/fluctlights/{fluctlightID}/display-avatar", "GET /internal/fluctlights/{fluctlightID}/display-avatar/history", "POST /internal/fluctlights/{fluctlightID}/display-avatar/generate", "GET /internal/fluctlights/{fluctlightID}/visual-assets/{reviewID}", "POST /internal/fluctlights/{fluctlightID}/visual-assets/{reviewID}/review", "GET /internal/media-library", "GET /internal/media-assets/{assetID}", "PUT /internal/media-assets/{assetID}", "GET /internal/media-uploads/by-key"} {
		mux.HandleFunc(route, s.ownerSurfaceManagement)
	}
	mux.HandleFunc("GET /internal/studio/resources/{resourceID}/versions/{version}", s.ownerSurfaceManagement)
	for _, route := range []string{"GET /internal/studio/resources/{resourceID}/versions", "POST /internal/studio/resources/{resourceID}/copy", "POST /internal/studio/resources/{resourceID}/restore", "DELETE /internal/studio/resources/{resourceID}"} {
		mux.HandleFunc(route, s.ownerSurfaceManagement)
	}
	mux.HandleFunc("POST /internal/fluctlight-creations/activate", s.activateCreation)
	mux.HandleFunc("GET /internal/fluctlights", s.listFluctlights)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}", s.getFluctlight)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/detail", s.fluctlightDetail)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/goals", s.goals)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/goals", s.goalCommand)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/goals/{goalID}", s.goalDetail)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/goals/{goalID}", s.goalCommand)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/goals/{goalID}/history", s.goalHistory)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/goals/{goalID}/evidence", s.goalEvidence)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/goals/{goalID}/{operation}", s.goalCommand)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/goal-set", s.goalSet)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/goal-set", s.goalSet)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/goal-planning", s.goalPlanning)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/goal-planning", s.goalPlanning)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/actor-context/{actorID}", s.actorContext)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/actor-context/{actorID}", s.actorContext)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/actor-user-background", s.actorUserBackground)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/wardrobe", s.wardrobeItems)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/wardrobe/items", s.addWardrobeItems)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/wardrobe/items/{itemID}", s.updateWardrobeItem)
	mux.HandleFunc("DELETE /internal/fluctlights/{fluctlightID}/wardrobe/items/{itemID}", s.deleteWardrobeItem)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/wake-up", s.triggerWakeUp)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/developing-self", s.developingSelf)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/developing-self/{claimID}/rollback", s.rollbackDevelopingSelf)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/developing-self/{claimID}/forget", s.forgetDevelopingSelf)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/conversation", s.directConversation)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/status", s.setFluctlightStatus)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/retire", s.retireFluctlight)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/foundation-revisions", s.proposeFoundation)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/persona-preparation/recover", s.recoverPersonaPreparation)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/foundation-revisions/{revisionID}/accept", s.acceptFoundation)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/foundation-revisions/{revisionID}/reject", s.rejectFoundation)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/foundation-revisions/rollback", s.rollbackFoundation)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/relationships/rollback", s.rollbackRelationship)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/relationships/{targetActorID}", s.editRelationship)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/events", s.createEvent)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/events/{eventID}/cancel", s.cancelEvent)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/presence", s.setPresence)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/schedules/{scheduleID}/cancel", s.cancelSchedule)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/moments", s.moments)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/autonomy-actions", s.autonomyActions)
	mux.HandleFunc("GET /internal/capability-requests", s.capabilityRequests)
	mux.HandleFunc("POST /internal/capability-requests/{requestID}/review", s.reviewCapabilityRequest)
	mux.HandleFunc("POST /internal/autonomy-actions/{actionID}/govern", s.governAutonomy)
	mux.HandleFunc("GET /internal/moments", s.allMoments)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/moments/read", s.markMomentsRead)
	mux.HandleFunc("POST /internal/moments/{momentID}/comments", s.commentMoment)
	mux.HandleFunc("POST /internal/moments/{momentID}/reactions", s.reactMoment)
	mux.HandleFunc("POST /internal/moments/{momentID}/hide", s.hideMoment)
	mux.HandleFunc("POST /internal/moments/{momentID}/restore", s.restoreMoment)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/conversations", s.conversationCommands)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/conversations", s.conversationCommands)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/conversations/{conversationID}/select", s.conversationCommands)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/messages/search", s.conversationCommands)
	mux.HandleFunc("GET /internal/conversations/{conversationID}/messages/{messageID}", s.conversationCommands)
	for _, route := range []string{"GET /internal/studio/jobs", "POST /internal/studio/jobs", "GET /internal/studio/jobs/{jobID}", "POST /internal/studio/jobs/{jobID}/retry", "POST /internal/studio/jobs/{jobID}/discard", "POST /internal/studio/jobs/{jobID}/save-material", "GET /internal/studio/materials"} {
		mux.HandleFunc(route, s.ownerSurfaceManagement)
	}
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/foundation-revisions", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/foundation-revisions/{revisionID}", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/foundation-revisions/{revisionID}/history", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/capability-requests", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/capability-requests/{requestID}", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/capability-requests/{requestID}/history", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/capability-requests/{requestID}/review", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/visual-brief", s.ownerSurfaceManagement)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/visual-brief", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/visual-brief/history", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/visual-identity", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/visual-identity/generate", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/visual-identity/timeline", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/visual-sessions/{sessionID}/review", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/schedules", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/schedules/requests", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/schedules/recover", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/wardrobe/recover", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/schedules/requests/{requestID}", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/promises", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/promises/{promiseID}", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/promises/{promiseID}/history", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/promises/{promiseID}/reschedule", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/promises/{promiseID}/cancel", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/promises/{promiseID}/retry", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/npcs/{npcID}/opportunities/{opportunityID}", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/npcs/{npcID}/encounters", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/npcs/{npcID}/presences", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/npcs/{npcID}/opportunities", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/npcs/{npcID}/opportunities/{opportunityID}/retry", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/inventory", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/inventory/items", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/inventory/items/{itemID}", s.ownerSurfaceManagement)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/inventory/items/{itemID}", s.ownerSurfaceManagement)
	mux.HandleFunc("DELETE /internal/fluctlights/{fluctlightID}/inventory/items/{itemID}", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/inventory/items/{itemID}/history", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/inventory/requests", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/inventory/outfits", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/inventory/outfits/{outfitID}", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/inventory/outfits", s.ownerSurfaceManagement)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/inventory/outfits/{outfitID}", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/inventory/outfits/{outfitID}/revisions", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/inventory/wearing-history", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/notifications", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/diary", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/shared-experiences", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/shared-experiences/overview", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/shared-experiences/items/{experienceID}", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/expression-learning", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/expression-learning/sources", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/expression-learning/sources/{messageID}", s.ownerSurfaceManagement)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/expression-learning/settings", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/expression-learning/extractions", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/expression-learning/extractions/by-key", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/expression-learning/candidates/{candidateID}/enable", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/expression-learning/candidates/{candidateID}/disable", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/expression-learning/candidates/{candidateID}/revoke", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/self-claims", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/self-claims/{claimID}", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/self-claims/{claimID}/revisions", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/self-claims/{claimID}/reviews", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/self-claims/{claimID}/review", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/self-claims/{claimID}/forget", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/self-claims/{claimID}/restore", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/diary/{entryID}", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/diary/generate", s.ownerSurfaceManagement)
	mux.HandleFunc("PUT /internal/fluctlights/{fluctlightID}/diary/{entryID}/annotation", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/diary/{entryID}/replies", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/diary/{entryID}/replies", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/notifications/unread-count", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/notifications/read-all", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/notifications/{notificationID}/read", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/pending", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/pending/count", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/diagnostics/tasks/{taskID}", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/conversations", s.createConversation)
	mux.HandleFunc("POST /internal/conversations/{conversationID}/read", s.markRead)
	mux.HandleFunc("PUT /internal/memories/{memoryID}", s.reviseMemory)
	mux.HandleFunc("POST /internal/memories/{memoryID}/forget", s.forgetMemory)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/memories", s.memoryManagement)
	mux.HandleFunc("GET /internal/memories/{memoryID}", s.memoryManagement)
	mux.HandleFunc("GET /internal/memories/{memoryID}/revisions", s.memoryManagement)
	mux.HandleFunc("GET /internal/memories/{memoryID}/sources", s.memoryManagement)
	mux.HandleFunc("POST /internal/memories/{memoryID}/rollback", s.memoryManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/reflections", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/reflections/{reflectionID}", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/fluctlights/{fluctlightID}/reflections/{reflectionID}/feedback", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/reflections/{reflectionID}/feedback", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/fluctlights/{fluctlightID}/schedules", s.schedule)
	mux.HandleFunc("GET /internal/conversations/{conversationID}/history", s.history)
	mux.HandleFunc("POST /internal/conversations/{conversationID}/turn", s.turn)
	mux.HandleFunc("GET /internal/media/{assetID}", s.media)
	mux.HandleFunc("GET /internal/diagnostics/system-one-decisions", s.systemOneDecisions)
	mux.HandleFunc("GET /internal/diagnostics/kev-decisions", s.systemOneDecisions)
	mux.HandleFunc("POST /internal/settings/system-one/test-connection", s.systemOneConnection)
	mux.HandleFunc("POST /internal/settings/kev/test-connection", s.systemOneConnection)
	mux.HandleFunc("POST /internal/settings/vision/test", s.visionConnection)
	mux.HandleFunc("GET /internal/diagnostics", s.diagnostics)
	mux.HandleFunc("GET /internal/diagnostic-export", s.streamOwnerDiagnosticExport)
	for _, route := range []string{"GET /internal/fluctlights/{fluctlightID}/world/places/{placeID}/defaults", "POST /internal/fluctlights/{fluctlightID}/world/places/{placeID}/defaults", "GET /internal/fluctlights/{fluctlightID}/world/places/{placeID}/defaults/history"} {
		mux.HandleFunc(route, s.ownerSurfaceManagement)
	}
	for _, route := range []string{"GET /internal/ops/backups/{backupID}", "POST /internal/ops/backups/{backupID}/retry", "POST /internal/ops/backups/{backupID}/cancel"} {
		mux.HandleFunc(route, s.ownerSurfaceManagement)
	}
	mux.HandleFunc("GET /internal/studio/packs/{packID}", s.ownerSurfaceManagement)
	mux.HandleFunc("GET /internal/data/revisions", s.ownerSurfaceManagement)
	mux.HandleFunc("POST /internal/studio/packs/{packID}/groups/{index}/adopt", s.ownerSurfaceManagement)
	for _, route := range []string{"GET /internal/diagnostic-records/{kind}", "GET /internal/diagnostic-records/{kind}/{recordRef}", "POST /internal/diagnostic-records/clear", "POST /internal/diagnostic-records/media-prompts/{recordID}/retry"} {
		mux.HandleFunc(route, s.ownerSurfaceManagement)
	}
	for _, route := range []string{"GET /internal/workflow-controls/{workflowID}", "GET /internal/workflow-controls/{workflowID}/history", "POST /internal/workflow-controls/{workflowID}/pause", "POST /internal/workflow-controls/{workflowID}/resume", "POST /internal/workflow-controls/{workflowID}/cancel", "POST /internal/workflow-controls/{workflowID}/restart", "POST /internal/workflow-controls/{workflowID}/reset", "POST /internal/workflow-controls/{workflowID}/commands/{commandID}/retry"} {
		mux.HandleFunc(route, s.ownerSurfaceManagement)
	}
	mux.HandleFunc("GET /internal/diagnostics/lifecycle", s.lifecycleDiagnostics)
	mux.HandleFunc("DELETE /internal/diagnostics", s.clearDiagnostics)
	mux.HandleFunc("GET /internal/diagnostics/model-runs", s.modelRuns)
	mux.HandleFunc("GET /internal/diagnostics/agent-runs", s.agentRuns)
	mux.HandleFunc("GET /internal/diagnostics/media-prompts", s.mediaPrompts)
	mux.HandleFunc("POST /internal/diagnostics/media-prompts/{mediaIntentID}/retry", s.retryMediaPrompt)
	mux.HandleFunc("GET /internal/diagnostics/export", s.exportDiagnostics)
	mux.HandleFunc("GET /internal/diagnostics/workflows", s.workflowList)
	mux.HandleFunc("GET /internal/diagnostics/workflows/{workflowID}/status", s.workflowStatus)
	mux.HandleFunc("GET /internal/diagnostics/workflows/{workflowID}/history", s.workflowHistory)
	mux.HandleFunc("POST /internal/diagnostics/workflows/{workflowID}/pause", s.workflowCommand)
	mux.HandleFunc("POST /internal/diagnostics/workflows/{workflowID}/resume", s.workflowCommand)
	mux.HandleFunc("POST /internal/diagnostics/workflows/{workflowID}/cancel", s.workflowCommand)
	mux.HandleFunc("POST /internal/diagnostics/workflows/{workflowID}/reset", s.workflowCommand)
	mux.HandleFunc("POST /internal/diagnostics/workflows/{workflowID}/restart", s.workflowCommand)
	browserHandler := browserboundary.New(browserboundary.Options{
		Backend:       newBrowserBackend(s),
		TrustedOrigin: s.browserTrustedOrigin,
		SecureCookies: s.browserSecureCookies,
	}).Handler()
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Cache-Control", "no-store")
		if isBrowserPath(request.URL.Path) {
			browserHandler.ServeHTTP(response, request)
			return
		}
		mux.ServeHTTP(response, request)
	})
}

func isBrowserPath(path string) bool {
	return path == "/health/live" || path == "/health/ready" || strings.HasPrefix(path, "/auth/") || strings.HasPrefix(path, "/api/")
}

func (s *Server) live(response http.ResponseWriter, _ *http.Request) {
	writeJSON(response, http.StatusOK, map[string]string{"status": "ok", "role": "api"})
}

func (s *Server) ready(response http.ResponseWriter, request *http.Request) {
	if err := s.readiness(request.Context()); err != nil {
		var head *migrations.HeadError
		if errors.As(err, &head) {
			writeErrorDetails(response, http.StatusServiceUnavailable, "core_go_not_ready", map[string]any{"reason": string(head.Reason)})
			return
		}
		writeError(response, http.StatusServiceUnavailable, "core_go_not_ready")
		return
	}
	writeJSON(response, http.StatusOK, map[string]string{"status": "ready", "role": "api"})
}

// readiness pings PostgreSQL and, for the real repository, requires the
// database migration ledger to equal this build's head. It never migrates.
func (s *Server) readiness(ctx context.Context) error {
	if s == nil || s.repository == nil {
		return errors.New("API repository is unavailable")
	}
	if err := s.repository.Ping(ctx); err != nil {
		return err
	}
	schema, ok := s.repository.(interface{ VerifySchemaHead(context.Context) error })
	if !ok {
		return nil
	}
	err := schema.VerifySchemaHead(ctx)
	var head *migrations.HeadError
	if errors.As(err, &head) && s.logger != nil {
		s.logger.Error("Core schema head does not match this build", "reason", head.Reason, "database_head", head.Current, "expected_head", head.Expected)
	}
	return err
}

func (s *Server) ping(response http.ResponseWriter, request *http.Request) {
	if !s.authorizeService(response, request) {
		return
	}
	writeJSON(response, http.StatusOK, map[string]string{"status": "ok", "role": "api"})
}

func (s *Server) session(response http.ResponseWriter, request *http.Request) {
	if !s.authorizeService(response, request) {
		return
	}
	actorID, err := s.repository.ResolveSession(request.Context(), request.Header.Get(humanSessionHeader))
	if errors.Is(err, core.ErrUnauthorized) {
		writeJSON(response, http.StatusOK, map[string]any{"authenticated": false})
		return
	}
	if err != nil {
		writeError(response, http.StatusBadGateway, "core_go_session_failed")
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"authenticated": true, "actor_id": actorID})
}

func (s *Server) login(response http.ResponseWriter, request *http.Request) {
	if !s.authorizeService(response, request) || s.app == nil {
		return
	}
	body, ok := readJSON(request)
	if !ok {
		writeError(response, http.StatusBadRequest, "core_request_validation_failed")
		return
	}
	actorID, token, err := s.app.Login(request.Context(), stringValue(body["password"]))
	if err != nil {
		writeJSON(response, http.StatusUnauthorized, map[string]any{"authenticated": false})
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"authenticated": true, "actor_id": actorID, "session_token": token})
}

func (s *Server) setup(response http.ResponseWriter, request *http.Request) {
	if !s.authorizeService(response, request) || s.app == nil {
		return
	}
	body, ok := readJSON(request)
	if !ok {
		writeError(response, http.StatusBadRequest, "core_request_validation_failed")
		return
	}
	actorID, token, err := s.app.Setup(request.Context(), stringValue(body["setup_token"]), stringValue(body["password"]))
	if err != nil {
		writeError(response, http.StatusForbidden, "setup_unavailable")
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"authenticated": true, "actor_id": actorID, "session_token": token})
}

func (s *Server) setupStatus(response http.ResponseWriter, request *http.Request) {
	if !s.authorizeService(response, request) || s.app == nil {
		return
	}
	available, err := s.app.SetupAvailable(request.Context())
	if err != nil {
		writeError(response, http.StatusBadGateway, "setup_status_failed")
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"setup_available": available})
}

func (s *Server) settings(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	value, err := s.app.ReadSettings(request.Context(), actorID)
	if err != nil {
		writeError(response, http.StatusForbidden, "forbidden")
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) updateSettings(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, valid := readJSON(request)
	if !valid || body["expected_versions"] == nil || body["idempotency_key"] == nil {
		writeError(response, http.StatusBadRequest, "core_request_validation_failed")
		return
	}
	value, err := s.app.UpdateSettings(request.Context(), actorID, body)
	if err != nil {
		s.opError(response, err, "settings_update_failed")
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) providerEndpoints(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	value, err := s.app.ProviderEndpoints(request.Context(), actorID)
	if err != nil {
		writeError(response, http.StatusForbidden, "provider_configuration_failed")
		return
	}
	writeJSON(response, http.StatusOK, value)
}
func (s *Server) providerBindings(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	value, err := s.app.ProviderBindings(request.Context(), actorID)
	if err != nil {
		writeError(response, http.StatusForbidden, "provider_configuration_failed")
		return
	}
	writeJSON(response, http.StatusOK, value)
}
func (s *Server) configureProviderEndpoint(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, valid := readJSON(request)
	if !valid || body["expected_versions"] == nil || body["idempotency_key"] == nil {
		writeError(response, http.StatusBadRequest, "core_request_validation_failed")
		return
	}
	if err := s.app.ConfigureProviderEndpoint(request.Context(), actorID, body); err != nil {
		s.opError(response, err, "provider_configuration_failed")
		return
	}
	response.WriteHeader(http.StatusNoContent)
}
func (s *Server) providerModels(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	value, err := s.app.ProviderModels(request.Context(), actorID, request.PathValue("endpointID"))
	if err != nil {
		writeError(response, http.StatusBadGateway, "provider_models_unavailable")
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) listFluctlights(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok {
		return
	}
	items, err := s.repository.ListFluctlights(request.Context(), actorID)
	if err != nil {
		s.logger.Error("list Core Go Fluctlights failed", "error", err)
		writeError(response, http.StatusBadGateway, "core_go_fluctlights_failed")
		return
	}
	writeJSON(response, http.StatusOK, items)
}

func (s *Server) getFluctlight(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok {
		return
	}
	item, err := s.repository.GetFluctlight(request.Context(), request.PathValue("fluctlightID"), actorID)
	if errors.Is(err, core.ErrNotFound) {
		writeError(response, http.StatusNotFound, "fluctlight_not_found")
		return
	}
	if err != nil {
		writeError(response, http.StatusBadGateway, "core_go_fluctlight_failed")
		return
	}
	writeJSON(response, http.StatusOK, item)
}

func (s *Server) fluctlightDetail(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	value, err := s.app.FluctlightDetail(request.Context(), actorID, request.PathValue("fluctlightID"))
	if errors.Is(err, core.ErrNotFound) {
		writeError(response, http.StatusNotFound, "fluctlight_not_found")
		return
	}
	if err != nil {
		s.logger.Error("Go Core fluctlight detail failed", "fluctlight_id", request.PathValue("fluctlightID"), "error", err)
		writeError(response, http.StatusBadGateway, "fluctlight_detail_failed")
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) wardrobeItems(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	value, err := s.app.WardrobeItems(request.Context(), actorID, request.PathValue("fluctlightID"), request.URL.Query().Get("cursor"))
	if errors.Is(err, core.ErrNotFound) || errors.Is(err, core.ErrUnauthorized) {
		writeError(response, http.StatusNotFound, "fluctlight_not_found")
		return
	}
	if errors.Is(err, core.ErrInvalidArguments) {
		writeError(response, http.StatusBadRequest, "wardrobe_cursor_invalid")
		return
	}
	if err != nil {
		writeError(response, http.StatusBadGateway, "wardrobe_read_failed")
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) addWardrobeItems(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, ok := readJSON(request)
	if !ok {
		writeError(response, http.StatusBadRequest, "invalid_json")
		return
	}
	value, err := s.app.AddWardrobeItems(request.Context(), actorID, request.PathValue("fluctlightID"), body)
	if errors.Is(err, core.ErrNotFound) || errors.Is(err, core.ErrUnauthorized) {
		writeError(response, http.StatusNotFound, "fluctlight_not_found")
		return
	}
	if errors.Is(err, core.ErrInvalidArguments) {
		writeError(response, http.StatusBadRequest, "invalid_arguments")
		return
	}
	if err != nil {
		writeError(response, http.StatusUnprocessableEntity, "wardrobe_add_failed")
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) updateWardrobeItem(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, ok := readJSON(request)
	if !ok {
		writeError(response, http.StatusBadRequest, "invalid_json")
		return
	}
	value, err := s.app.UpdateWardrobeItem(request.Context(), actorID, request.PathValue("fluctlightID"), request.PathValue("itemID"), body)
	if errors.Is(err, core.ErrNotFound) || errors.Is(err, core.ErrUnauthorized) {
		writeError(response, http.StatusNotFound, "wardrobe_item_not_found")
		return
	}
	if errors.Is(err, core.ErrInvalidArguments) {
		writeError(response, http.StatusBadRequest, "invalid_arguments")
		return
	}
	if err != nil {
		writeError(response, http.StatusUnprocessableEntity, "wardrobe_update_failed")
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) deleteWardrobeItem(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	value, err := s.app.DeleteWardrobeItem(request.Context(), actorID, request.PathValue("fluctlightID"), request.PathValue("itemID"))
	if errors.Is(err, core.ErrNotFound) || errors.Is(err, core.ErrUnauthorized) {
		writeError(response, http.StatusNotFound, "wardrobe_item_not_found")
		return
	}
	if errors.Is(err, core.ErrInvalidArguments) {
		writeError(response, http.StatusBadRequest, "invalid_arguments")
		return
	}
	if err != nil {
		writeError(response, http.StatusUnprocessableEntity, "wardrobe_delete_failed")
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) triggerWakeUp(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	value, err := s.app.TriggerWakeUp(request.Context(), actorID, request.PathValue("fluctlightID"))
	if err != nil {
		s.opError(response, err, "wake_up_trigger_failed")
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) developingSelf(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	fluctlightID := request.PathValue("fluctlightID")
	if _, err := s.app.DB.GetFluctlight(request.Context(), fluctlightID, actorID); err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, core.ErrNotFound) {
			status = http.StatusNotFound
		}
		writeError(response, status, "developing_self_read_failed")
		return
	}
	claims, err := s.app.ListDevelopingSelfClaims(request.Context(), fluctlightID)
	if err != nil {
		writeError(response, http.StatusUnprocessableEntity, "developing_self_read_failed")
		return
	}
	revisions, err := s.app.ListDevelopingSelfRevisions(request.Context(), fluctlightID)
	if err != nil {
		writeError(response, http.StatusUnprocessableEntity, "developing_self_read_failed")
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"claims": claims, "revisions": revisions})
}

func (s *Server) rollbackDevelopingSelf(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, valid := readJSON(request)
	if !valid {
		writeError(response, http.StatusBadRequest, "core_request_validation_failed")
		return
	}
	if _, err := s.app.OwnerSelfClaim(request.Context(), actorID, request.PathValue("fluctlightID"), request.PathValue("claimID")); err != nil {
		writeError(response, 404, "self_claim_not_found")
		return
	}
	result, err := s.app.RollbackDevelopingSelfClaim(request.Context(), actorID, request.PathValue("claimID"), intValueHTTP(body["expected_revision"]), stringValue(body["reason"]))
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, core.ErrNotFound) {
			status = http.StatusNotFound
		} else if errors.Is(err, core.ErrConflict) {
			status = http.StatusConflict
		}
		writeError(response, status, "developing_self_rollback_failed")
		return
	}
	writeJSON(response, http.StatusOK, result)
}

func (s *Server) forgetDevelopingSelf(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, valid := readJSON(request)
	if !valid {
		writeError(response, http.StatusBadRequest, "core_request_validation_failed")
		return
	}
	if _, err := s.app.OwnerSelfClaim(request.Context(), actorID, request.PathValue("fluctlightID"), request.PathValue("claimID")); err != nil {
		writeError(response, 404, "self_claim_not_found")
		return
	}
	result, err := s.app.ForgetDevelopingSelfClaim(request.Context(), actorID, request.PathValue("claimID"), intValueHTTP(body["expected_revision"]), stringValue(body["reason"]))
	if err != nil {
		status := http.StatusUnprocessableEntity
		if errors.Is(err, core.ErrNotFound) {
			status = http.StatusNotFound
		} else if errors.Is(err, core.ErrConflict) {
			status = http.StatusConflict
		}
		writeError(response, status, "developing_self_forget_failed")
		return
	}
	writeJSON(response, http.StatusOK, result)
}

func (s *Server) createFluctlight(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, valid := readJSON(request)
	if !valid {
		writeError(response, http.StatusBadRequest, "core_request_validation_failed")
		return
	}
	item, err := s.app.AdmitFluctlight(request.Context(), actorID, stringValue(body["id"]), stringValue(body["name"]), "blank_slate", "", nil, nil, nil)
	if err != nil {
		writeError(response, http.StatusConflict, "fluctlight_create_failed")
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"id": item.ID, "identity": item.Identity, "status": item.Status})
}

func (s *Server) analyzeCreation(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, valid := readJSON(request)
	if !valid {
		writeError(response, http.StatusBadRequest, "core_request_validation_failed")
		return
	}
	description := stringValue(body["description"])
	if description == "" {
		if _, hasCore := body["core_persona"]; hasCore {
			description = jsonString(body)
		} else if rawJSON := mapValue(body["json"]); len(rawJSON) > 0 {
			description = jsonString(rawJSON)
		}
	}
	var value map[string]any
	var err error
	if body["resource_id"] != nil {
		if len(body) != 2 || stringValue(body["resource_id"]) == "" || stringValue(body["resource_version"]) == "" {
			writeError(response, http.StatusUnprocessableEntity, "description_invalid")
			return
		}
		value, err = s.app.AnalyzePublishedCharacterTemplate(request.Context(), actorID, stringValue(body["resource_id"]), stringValue(body["resource_version"]))
	} else {
		if !validInitializationDescriptionRequest(description) {
			writeError(response, http.StatusUnprocessableEntity, "description_invalid")
			return
		}
		value, err = s.app.AnalyzeDescription(request.Context(), actorID, description)
	}
	if err != nil {
		var surface *core.SurfaceError
		if errors.As(err, &surface) {
			s.opError(response, err, "initialization_template_analysis_failed")
			return
		}
		code := err.Error()
		if !strings.Contains(code, "_") || strings.Contains(code, " ") {
			code = "initialization_persona_invalid"
		}
		if detailed, ok := err.(interface{ PublicDetails() map[string]any }); ok {
			writeErrorDetails(response, initializationAnalysisFailureStatus(err), code, detailed.PublicDetails())
		} else {
			writeError(response, http.StatusUnprocessableEntity, code)
		}
		return
	}
	response.Header().Set("Cache-Control", "private, no-store")
	writeJSON(response, http.StatusOK, value)
}

func initializationAnalysisFailureStatus(err error) int {
	var detailed interface{ PublicDetails() map[string]any }
	if !errors.As(err, &detailed) {
		return http.StatusUnprocessableEntity
	}
	validationType := stringValue(mapValue(detailed.PublicDetails()["validation_error"])["type"])
	switch validationType {
	case "provider":
		return http.StatusServiceUnavailable
	case "persistence":
		return http.StatusInternalServerError
	default:
		return http.StatusUnprocessableEntity
	}
}

func (s *Server) activateCreation(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, valid := readJSON(request)
	if !valid {
		writeError(response, http.StatusBadRequest, "core_request_validation_failed")
		return
	}
	mode := firstString(body["initialization_mode"], "llm_defined")
	if mode != "blank_slate" && mode != "llm_defined" {
		writeError(response, http.StatusUnprocessableEntity, "initialization_mode_invalid")
		return
	}
	requestID := stringValue(body["request_id"])
	if requestID == "" {
		writeError(response, http.StatusUnprocessableEntity, "activation_request_id_required")
		return
	}
	analysisID := stringValue(body["analysis_id"])
	if mode == "llm_defined" && analysisID == "" {
		writeErrorDetails(response, http.StatusUnprocessableEntity, "activation_analysis_required", map[string]any{"correlation_id": "activation:" + core.StableFluctlightID(actorID, requestID)})
		return
	}
	corePersona := mapValue(body["core_persona"])
	identity := mapValue(corePersona["identity"])
	name := stringValue(body["name"])
	if name == "" {
		name = stringValue(identity["name"])
	}
	initialization := map[string]any{"schema_version": body["schema_version"], "core_persona": corePersona, "developing_self": mapValue(body["developing_self"]), "initial_goals": arrayValue(body["initial_goals"]), "initial_intentions": arrayValue(body["initial_intentions"]), "initial_relationships": arrayValue(body["initial_relationships"]), "extensions": mapValue(body["extensions"])}
	if value, exists := body["actor_user"]; exists {
		initialization["actor_user"] = value
	}
	if mode == "blank_slate" {
		initialization = nil
	}
	stable := core.StableFluctlightID(actorID, requestID)
	item, err := s.app.AdmitFluctlight(withCreationWorldChoice(request.Context(), body), actorID, stable, name, mode, analysisID, initialization, arrayValue(body["initial_goals"]), arrayValue(body["initial_intentions"]))
	if err != nil {
		correlationID := "activation:" + stable
		code, details := activationFailureDetails(err, correlationID)
		slog.Default().Warn("Go Core activation failed", "code", code, "correlation_id", correlationID, "error_type", fmt.Sprintf("%T", err), "error_code", activationFailureLogCode(err))
		writeErrorDetails(response, activationFailureStatus(err), code, details)
		return
	}
	writeJSON(response, http.StatusOK, map[string]any{"id": item.ID, "core_persona": item.CorePersona, "identity": item.Identity, "personality": item.Personality, "behavioral_policy": item.BehavioralPolicy, "life_profile": item.LifeProfile, "provenance": item.Provenance, "status": item.Status, "current_revision": item.CurrentRevision})
}

func activationFailureDetails(err error, correlationID string) (string, map[string]any) {
	details := map[string]any{"correlation_id": correlationID}
	switch {
	case errors.Is(err, core.ErrActivationAnalysisRequired):
		return "activation_analysis_required", details
	case errors.Is(err, core.ErrActivationAnalysisInvalid):
		return "activation_analysis_invalid", details
	case errors.Is(err, core.ErrActivationAnalysisStale):
		return "activation_analysis_stale", details
	case errors.Is(err, core.ErrActivationAnalysisConflict):
		details["retryable"] = false
		return "activation_analysis_conflict", details
	case errors.Is(err, core.ErrConflict):
		details["retryable"] = false
		return "activation_request_conflict", details
	}
	var surface *core.SurfaceError
	if errors.As(err, &surface) && surface.Status >= 400 && surface.Status < 500 {
		for key, value := range surface.Details {
			if key != "correlation_id" {
				details[key] = value
			}
		}
		return surface.Code, details
	}
	var detailed interface{ PublicDetails() map[string]any }
	if errors.As(err, &detailed) {
		for key, value := range detailed.PublicDetails() {
			if key != "correlation_id" {
				details[key] = value
			}
		}
		return "activation_persona_invalid", details
	}
	if err != nil && err.Error() == "initialization_persona_invalid" {
		return "activation_persona_invalid", details
	}
	return "activation_persistence_failed", details
}

func activationFailureStatus(err error) int {
	var surface *core.SurfaceError
	if errors.As(err, &surface) && surface.Status >= 400 && surface.Status < 500 {
		return surface.Status
	}
	if errors.Is(err, core.ErrActivationAnalysisStale) || errors.Is(err, core.ErrActivationAnalysisConflict) || errors.Is(err, core.ErrConflict) {
		return http.StatusConflict
	}
	if errors.Is(err, core.ErrActivationAnalysisRequired) || errors.Is(err, core.ErrActivationAnalysisInvalid) {
		return http.StatusUnprocessableEntity
	}
	var detailed interface{ PublicDetails() map[string]any }
	if errors.As(err, &detailed) || (err != nil && err.Error() == "initialization_persona_invalid") {
		return http.StatusUnprocessableEntity
	}
	return http.StatusInternalServerError
}

func validInitializationDescriptionRequest(description string) bool {
	return strings.TrimSpace(description) != "" && len([]byte(description)) <= core.InitializationDescriptionMaxBytes
}

func activationFailureLogCode(err error) string {
	for current := err; current != nil; current = errors.Unwrap(current) {
		code := strings.TrimSpace(current.Error())
		if len(code) == 0 || len(code) > 128 {
			continue
		}
		safe := true
		for _, character := range code {
			if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '_' {
				safe = false
				break
			}
		}
		if safe {
			return code
		}
	}
	return "unclassified"
}

func (s *Server) directConversation(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok {
		return
	}
	conversationID, err := s.repository.DirectConversationID(request.Context(), actorID, request.PathValue("fluctlightID"))
	if errors.Is(err, core.ErrNotFound) {
		if s.app == nil {
			writeError(response, http.StatusNotFound, "conversation_not_found")
			return
		}
		conversationID, err = s.app.EnsureDirectConversation(request.Context(), actorID, request.PathValue("fluctlightID"))
		if err != nil {
			writeError(response, http.StatusNotFound, "conversation_not_found")
			return
		}
	}
	if err != nil {
		writeError(response, http.StatusBadGateway, "core_go_conversation_failed")
		return
	}
	page, err := s.repository.History(request.Context(), conversationID, actorID, nil, 50)
	if err != nil {
		writeError(response, http.StatusBadGateway, "core_go_conversation_failed")
		return
	}
	writeJSON(response, http.StatusOK, page)
}

func (s *Server) history(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok {
		return
	}
	var before *int
	beforeParam := request.URL.Query().Get("before_sequence")
	if beforeParam == "" {
		beforeParam = request.URL.Query().Get("before")
	}
	if raw := strings.TrimSpace(beforeParam); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			writeError(response, http.StatusBadRequest, "before_sequence_invalid")
			return
		}
		before = &value
	}
	limit := 50
	if raw := strings.TrimSpace(request.URL.Query().Get("limit")); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 || value > 200 {
			writeError(response, http.StatusBadRequest, "limit_invalid")
			return
		}
		limit = value
	}
	page, err := s.repository.History(request.Context(), request.PathValue("conversationID"), actorID, before, limit)
	if errors.Is(err, core.ErrNotFound) {
		writeError(response, http.StatusNotFound, "conversation_not_found")
		return
	}
	if err != nil {
		writeError(response, http.StatusBadGateway, "core_go_history_failed")
		return
	}
	writeJSON(response, http.StatusOK, page)
}

func (s *Server) moments(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	items, err := s.app.MomentsWithOptions(request.Context(), actorID, request.PathValue("fluctlightID"), request.URL.Query().Get("include_hidden") == "true", queryLimit(request))
	if errors.Is(err, core.ErrNotFound) {
		writeError(response, http.StatusNotFound, "fluctlight_not_found")
		return
	}
	if err != nil {
		writeError(response, http.StatusBadGateway, "moments_failed")
		return
	}
	writeJSON(response, http.StatusOK, items)
}

func (s *Server) autonomyActions(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	items, err := s.app.AutonomyActions(request.Context(), actorID, request.PathValue("fluctlightID"))
	if err != nil {
		writeError(response, http.StatusBadGateway, "autonomy_actions_failed")
		return
	}
	writeJSON(response, http.StatusOK, items)
}

func (s *Server) capabilityRequests(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	items, err := s.app.ListCapabilityRequests(request.Context(), actorID)
	if err != nil {
		s.opError(response, err, "capability_requests_failed")
		return
	}
	writeJSON(response, http.StatusOK, items)
}

func (s *Server) reviewCapabilityRequest(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, valid := s.body(response, request)
	if !valid {
		return
	}
	value, err := s.app.ReviewCapabilityRequest(request.Context(), actorID, request.PathValue("requestID"), stringValue(body["status"]), stringValue(body["note"]), stringValue(body["capability_version"]), body)
	if err != nil {
		s.opError(response, err, "capability_request_review_failed")
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) schedule(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, valid := readJSON(request)
	if !valid {
		writeError(response, http.StatusBadRequest, "core_request_validation_failed")
		return
	}
	var value map[string]any
	var err error
	if strings.TrimSpace(stringValue(body["completed_before"])) != "" {
		value, err = s.app.ReplanSchedule(request.Context(), actorID, request.PathValue("fluctlightID"), body)
	} else {
		value, err = s.app.AcceptSchedule(request.Context(), actorID, request.PathValue("fluctlightID"), body)
	}
	if err != nil {
		s.logger.Error("Go Core schedule acceptance failed", "fluctlight_id", request.PathValue("fluctlightID"), "error", err)
		writeError(response, http.StatusUnprocessableEntity, "schedule_accept_failed")
		return
	}
	writeJSON(response, http.StatusOK, value)
}

func (s *Server) turn(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	body, valid := readJSON(request)
	if !valid {
		writeError(response, http.StatusBadRequest, "core_request_validation_failed")
		return
	}
	response.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	if err := s.app.StreamTurn(request.Context(), response, actorID, request.PathValue("conversationID"), body); err != nil {
		if request.Context().Err() != nil {
			return
		}
		s.logger.Error("Go Core conversation turn failed",
			"error_type", fmt.Sprintf("%T", err),
			"error", err.Error(),
			"conversation_id", request.PathValue("conversationID"),
			"fluctlight_id", stringValue(body["fluctlight_id"]),
			"turn_id", stringValue(body["turn_id"]),
			"idempotency_key", stringValue(body["idempotency_key"]),
		)
		writeNDJSONError(response, stringValue(body["turn_id"]), err)
	}
}

func (s *Server) media(response http.ResponseWriter, request *http.Request) {
	actorID, ok := s.authorizeHuman(response, request)
	if !ok || s.app == nil {
		return
	}
	// Authorization is checked against the asset owner before streaming bytes.
	if err := s.app.AuthorizeAsset(request.Context(), actorID, request.PathValue("assetID")); err != nil {
		if errors.Is(err, core.ErrNotFound) {
			writeError(response, http.StatusNotFound, "media_not_found")
		} else {
			writeError(response, http.StatusForbidden, "media_forbidden")
		}
		return
	}
	if err := s.app.ServeMedia(request.Context(), response, request.PathValue("assetID"), request.Header.Get("Range")); err != nil && request.Context().Err() == nil {
		if errors.Is(err, core.ErrNotFound) {
			writeError(response, http.StatusNotFound, "media_not_found")
		} else if err.Error() == "invalid byte range" {
			response.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		} else {
			writeError(response, http.StatusBadGateway, "media_unavailable")
		}
	}
}

func (s *Server) authorizeService(response http.ResponseWriter, request *http.Request) bool {
	provided := []byte(request.Header.Get(serviceKeyHeader))
	expected := []byte(s.serviceKey)
	if s.serviceKey == "" || len(provided) != len(expected) || subtle.ConstantTimeCompare(provided, expected) != 1 {
		writeError(response, http.StatusUnauthorized, "invalid_service_key")
		return false
	}
	return true
}

func (s *Server) authorizeHuman(response http.ResponseWriter, request *http.Request) (string, bool) {
	if !s.authorizeService(response, request) {
		return "", false
	}
	actorID, err := s.repository.ResolveSession(request.Context(), request.Header.Get(humanSessionHeader))
	if errors.Is(err, core.ErrUnauthorized) {
		writeError(response, http.StatusUnauthorized, "unauthenticated")
		return "", false
	}
	if err != nil {
		writeError(response, http.StatusBadGateway, "core_go_session_failed")
		return "", false
	}
	return actorID, true
}

func writeJSON(response http.ResponseWriter, status int, value any) {
	response.Header().Set("Content-Type", "application/json")
	response.WriteHeader(status)
	encoded, err := instant.Marshal(value)
	if err != nil {
		slog.Default().Error("encode Core Go response failed", "error", err)
		return
	}
	if _, err := response.Write(append(encoded, '\n')); err != nil {
		slog.Default().Error("write Core Go response failed", "error", err)
	}
}

func writeError(response http.ResponseWriter, status int, code string) {
	writeJSON(response, status, map[string]any{"detail": map[string]any{
		"code":    code,
		"message": humanMessage(code),
	}})
}

func writeErrorDetails(response http.ResponseWriter, status int, code string, details map[string]any) {
	detail := map[string]any{
		"code":    code,
		"message": humanMessage(code),
	}
	if len(details) > 0 {
		detail["details"] = details
	}
	writeJSON(response, status, map[string]any{"detail": detail})
}

func humanMessage(code string) string {
	code = strings.ReplaceAll(code, "_", " ")
	if code == "" {
		return "Request failed"
	}
	return strings.ToUpper(code[:1]) + code[1:]
}

func readJSON(request *http.Request) (map[string]any, bool) {
	return decodeObjectBody(io.LimitReader(request.Body, 4<<20))
}

func writeNDJSONError(response http.ResponseWriter, turnID string, err error) {
	code := turnErrorCode(err)
	message := core.PersonaPreparationMessage(code)
	if message == "" {
		message = "The turn could not be completed"
	}
	_ = json.NewEncoder(response).Encode(map[string]any{"type": "error", "turn_id": turnID, "sequence": 0, "payload": map[string]string{"code": code, "message": message}})
}

// turnErrorCode maps an application error onto the small, stable vocabulary
// that the Core stream contract exposes. The error text itself is not a safe
// protocol field: provider and database errors commonly contain response
// bodies, SQL details, or other internal data. CapabilityError is the one
// structured exception, and even its code is accepted only when it has the
// shape of a known business code. Plain errors are accepted only from the
// explicit compatibility set below.
func turnErrorCode(err error) string {
	const fallback = "conversation_turn_failed"
	if err == nil {
		return fallback
	}

	// Prefer the structured capability code before checking its wrapped cause.
	// A CapabilityError may unwrap ErrConflict, but its bounded business code is
	// more useful than collapsing every capability failure to a generic conflict.
	var capabilityErr *core.CapabilityError
	if errors.As(err, &capabilityErr) && capabilityErr != nil {
		if code := validTurnErrorCode(capabilityErr.Code); code != "" {
			return code
		}
	}

	switch {
	case errors.Is(err, context.Canceled):
		return "request_cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "request_timeout"
	case errors.Is(err, core.ErrLifeContextStale):
		return "life_context_stale"
	case errors.Is(err, core.ErrFoundationRevisionStale):
		return "foundation_revision_stale"
	case errors.Is(err, core.ErrCurrentStateRevisionStale):
		return "current_state_revision_stale"
	case errors.Is(err, core.ErrNotFound):
		return "conversation_not_found"
	case errors.Is(err, core.ErrUnauthorized):
		return "conversation_unauthorized"
	case errors.Is(err, core.ErrConflict):
		return "conversation_turn_conflict"
	}

	// A few turn errors predate typed domain errors. Keep compatibility for
	// exact, repository-owned codes without treating arbitrary Error() output
	// as a protocol value.
	if _, ok := turnErrorCompatibilityCodes[strings.TrimSpace(err.Error())]; ok {
		return strings.TrimSpace(err.Error())
	}
	return fallback
}

var turnErrorCompatibilityCodes = map[string]struct{}{
	"capability_prepare_failed":         {},
	"capability_settlement_failed":      {},
	"cognition_visible_text_missing":    {},
	"conversation_not_found":            {},
	"conversation_settlement_failed":    {},
	"conversation_turn_invalid":         {},
	"decision_effect_invalid":           {},
	"frozen_context_projection_missing": {},
	"life_context_stale":                {},
	"personality_decision_plan_invalid": {},
	"required_capability_failed":        {},
	"structured_turn_settlement_failed": {},
	"takeover_failed":                   {},
	"takeover_frozen_turn_missing":      {},
	"takeover_reply_budget_exhausted":   {},
	"takeover_resume_decision_invalid":  {},
	"takeover_resume_rule_missing":      {},
	"takeover_target_profile_missing":   {},
	"tool_call_invalid":                 {},
	"tool_call_failed":                  {},
	"turn_stage_invalid":                {},
	"turn_stage_not_executable":         {},
	"visible_text_source_conflict":      {},
}

// validTurnErrorCode is deliberately stricter than a generic identifier
// check. Only domain-owned namespaces can be returned from a structured
// capability error; provider_* and free-form causes always use the fallback.
func validTurnErrorCode(value string) string {
	code := strings.TrimSpace(value)
	if len(code) == 0 || len(code) > 128 {
		return ""
	}
	for _, character := range code {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '_' {
			return ""
		}
	}
	for _, prefix := range []string{
		"active_memory_",
		"affect_",
		"appraisal_",
		"capability_",
		"cognition_",
		"conversation_",
		"current_state_",
		"decision_",
		"foundation_",
		"frozen_",
		"life_context_",
		"media_",
		"memory_",
		"native_",
		"personality_",
		"persona_preparation_",
		"presence_",
		"query_",
		"relationship_",
		"required_",
		"scene_",
		"structured_",
		"takeover_",
		"tool_",
		"turn_",
	} {
		if strings.HasPrefix(code, prefix) {
			return code
		}
	}
	return ""
}

func (s *Server) streamOwnerDiagnosticExport(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.authorizeHuman(w, r)
	if !ok {
		return
	}
	if s.app == nil {
		writeError(w, 503, "diagnostic_export_unavailable")
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	tracked := &diagnosticExportWriter{ResponseWriter: w}
	if err := s.app.ExportOwnerDiagnostics(r.Context(), actor, r.URL.Query(), tracked); err != nil && !tracked.started {
		s.opError(w, err, "diagnostic_export_failed")
	}
}

// Only map early failures to HTTP errors. Once a JSONL manifest was sent Core
// emits an explicit incomplete footer; never append an unrelated JSON response.
type diagnosticExportWriter struct {
	http.ResponseWriter
	started bool
}

func (w *diagnosticExportWriter) Write(p []byte) (int, error) {
	w.started = true
	return w.ResponseWriter.Write(p)
}
