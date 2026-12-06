package manager

import (
	"fmt"
	"strings"
)

func (s *Service) resolveProject(project string) (string, *Failure) {
	project = strings.TrimSpace(project)
	if project == "" {
		return "", &Failure{Code: FailureValidation, Message: "project is required"}
	}
	view := BoardView{}
	if s.Board != nil {
		view = s.Board.Board()
	}
	var matches []string
	for _, ws := range view.Workspaces {
		if strings.EqualFold(ws.ID, project) || strings.EqualFold(ws.Title, project) {
			matches = append(matches, ws.ID)
		}
	}
	for _, p := range view.Projects {
		if strings.EqualFold(p.ID, project) || strings.EqualFold(p.Title, project) {
			matches = append(matches, firstNonEmpty(p.WorkspaceID, p.ID))
		}
	}
	matches = uniqueFold(matches)
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return "", &Failure{Code: FailureAmbiguousProject, Message: fmt.Sprintf("project %q matches %v", project, matches)}
	}
	// Allow creating into a known Work folder id even if projection is empty in tests.
	return project, nil
}

func (s *Service) resolveRepository(repo, project string) (string, *Failure) {
	repo = strings.TrimSpace(repo)
	if repo == "" {
		return "", nil
	}
	view := BoardView{}
	if s.Board != nil {
		view = s.Board.Board()
	}
	matches := uniqueFold(repositoryMatches(view, repo, project))
	if len(matches) == 1 {
		return matches[0], nil
	}
	if len(matches) > 1 {
		return "", &Failure{Code: FailureAmbiguousRepository, Message: fmt.Sprintf("repository %q matches %v", repo, matches)}
	}
	return repo, nil
}

// repositoryMatches lists the known repository paths and names that match repo,
// looking only inside project when one is given.
func repositoryMatches(view BoardView, repo string, project string) []string {
	var matches []string
	for _, ws := range view.Workspaces {
		if project == "" || strings.EqualFold(ws.ID, project) {
			matches = appendRepositoryMatches(matches, repo, ws.Repositories...)
		}
	}
	for _, p := range view.Projects {
		if project == "" || strings.EqualFold(p.WorkspaceID, project) || strings.EqualFold(p.ID, project) {
			matches = appendRepositoryMatches(matches, repo, p.Repositories...)
		}
	}
	for _, r := range view.Registry.Repositories {
		matches = appendRepositoryMatches(matches, repo, r.RelativePath, r.Name)
	}
	return matches
}

// appendRepositoryMatches adds the candidates that equal repo, have repo as
// their base name, or contain it.
func appendRepositoryMatches(matches []string, repo string, candidates ...string) []string {
	for _, candidate := range candidates {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if strings.EqualFold(candidate, repo) || strings.EqualFold(repoBaseName(candidate), repo) || strings.Contains(strings.ToLower(candidate), strings.ToLower(repo)) {
			matches = append(matches, candidate)
		}
	}
	return matches
}

func uniqueFold(values []string) []string {
	seen := map[string]string{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		key := strings.ToLower(strings.TrimSpace(value))
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = value
		out = append(out, value)
	}
	return out
}
