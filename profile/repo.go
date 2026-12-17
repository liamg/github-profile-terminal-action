package profile

import (
	"context"
	"fmt"

	"github.com/google/go-github/v43/github"
)

// getOwnedRepos lists the user's public repositories.
func (p *Profile) getOwnedRepos(ctx context.Context, login string) ([]*github.Repository, error) {
	var all []*github.Repository
	opts := &github.RepositoryListOptions{
		Type:        "owner",
		Sort:        "updated",
		ListOptions: github.ListOptions{PerPage: 100},
	}
	for {
		repos, resp, err := p.gh.Repositories.List(ctx, login, opts)
		if err != nil {
			return nil, fmt.Errorf("github api error while retrieving owned repos: %w", err)
		}
		for _, r := range repos {
			if !r.GetPrivate() {
				all = append(all, r)
			}
		}
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}
	return all, nil
}
