package httpapi

import (
	"net/http"
)

func (s *Server) systemOneDecisions(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.authorizeHuman(w, r)
	if !ok || s.app == nil {
		return
	}
	filter := map[string]string{}
	for key, values := range r.URL.Query() {
		if len(values) > 0 {
			filter[key] = values[0]
		}
	}
	page, err := s.app.SystemOneDecisionsPage(r.Context(), actor, filter)
	if err != nil {
		s.opError(w, err, "system_one_diagnostics_failed")
		return
	}
	writeJSON(w, http.StatusOK, page)
}
func (s *Server) systemOneConnection(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.authorizeHuman(w, r)
	if !ok || s.app == nil {
		return
	}
	value, err := s.app.TestSystemOneConnection(r.Context(), actor)
	if err != nil {
		s.opError(w, err, "system_one_connection_failed")
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (s *Server) visionConnection(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.authorizeHuman(w, r)
	if !ok || s.app == nil {
		return
	}
	value, err := s.app.TestVisionUnderstanding(r.Context(), actor)
	if err != nil {
		s.opError(w, err, "vision_test_failed")
		return
	}
	writeJSON(w, http.StatusOK, value)
}
