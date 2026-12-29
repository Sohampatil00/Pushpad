package httpapi

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

type principalKey struct{}

// Viewers maps authenticated user IDs to explicitly shared project IDs.
type Viewers map[string]map[string]bool

func ParseViewers(input string) (Viewers, error) {
	grants := Viewers{}
	if strings.TrimSpace(input) == "" {
		return grants, nil
	}
	uuid := regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$")
	for _, pair := range strings.Split(input, ",") {
		project, user, ok := strings.Cut(strings.TrimSpace(pair), ":")
		if !ok || !uuid.MatchString(project) || !uuid.MatchString(user) {
			return nil, errors.New("PROJECT_VIEWERS must contain project_uuid:user_uuid pairs")
		}
		if grants[user] == nil {
			grants[user] = map[string]bool{}
		}
		grants[user][project] = true
	}
	return grants, nil
}

// Only GET routes use the project owner's store scope. All mutation paths
// must keep the original authenticated principal.
func (s *Server) readScope(ctx context.Context, actor, projectID string) string {
	if s.Viewers[actor][projectID] {
		if p, err := s.Store.GetProjectByID(ctx, projectID); err == nil {
			return p.OwnerID
		}
	}
	return actor
}
