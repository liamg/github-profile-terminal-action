package profile

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/go-github/v43/github"
)

// Days is the number of days shown on the activity graphs.
const Days = 30

// Series is one value per day, oldest first. A nil entry means "no data for that day".
type Series []*int

func (s Series) Total() int {
	var t int
	for _, v := range s {
		if v != nil {
			t += *v
		}
	}
	return t
}

func (s Series) Last() *int {
	if len(s) == 0 {
		return nil
	}
	return s[len(s)-1]
}

type Commit struct {
	Repo    string
	SHA     string
	Message string
	When    time.Time
	URL     string
}

type Star struct {
	Login string
	Repo  string
	When  time.Time
}

type Follower struct {
	Login  string
	Number int
	Seen   time.Time
}

type Repo struct {
	Owner       string
	Name        string
	Description string
	Language    string
	Archived    bool
	Stars       int
	RecentStars *int // nil when not measured
	URL         string
}

type Data struct {
	Login     string
	Name      string
	Blog      string
	Followers int

	Start time.Time // first day of the window (UTC midnight)
	End   time.Time // generation time

	Contributions Series
	Stars         Series
	NewFollowers  Series

	LatestCommit   *Commit
	LatestStar     *Star
	LatestFollower *Follower

	Repos []Repo
}

func (p *Profile) collect(ctx context.Context, login string, st *State) (*Data, error) {
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(Days - 1))

	user, _, err := p.gh.Users.Get(ctx, login)
	if err != nil {
		return nil, fmt.Errorf("failed to get user: %w", err)
	}

	d := &Data{
		Login:     user.GetLogin(),
		Name:      user.GetName(),
		Blog:      user.GetBlog(),
		Followers: user.GetFollowers(),
		Start:     start,
		End:       now,
	}

	if d.Contributions, err = p.contributions(ctx, login, start, now); err != nil {
		return nil, err
	}

	repos, err := p.getOwnedRepos(ctx, login)
	if err != nil {
		return nil, err
	}

	recent, latest, err := p.stars(ctx, repos, start)
	if err != nil {
		return nil, err
	}
	d.LatestStar = latest
	d.Stars = make(Series, Days)
	for i := range d.Stars {
		v := recent.byDay[start.AddDate(0, 0, i).Format(dateKey)]
		d.Stars[i] = &v
	}

	if d.LatestCommit, err = p.latestPublicCommit(ctx, login); err != nil {
		return nil, err
	}

	newest, err := p.newestFollower(ctx, login, d.Followers)
	if err != nil {
		return nil, err
	}
	st.recordFollowers(now, d.Followers, newest)
	d.NewFollowers = st.followerDeltas(start, Days)
	if st.LatestFollower != nil {
		d.LatestFollower = &Follower{
			Login:  st.LatestFollower.Login,
			Number: d.Followers,
			Seen:   st.LatestFollower.Seen,
		}
	}

	for _, r := range repos {
		if r.GetPrivate() || r.GetFork() {
			continue
		}
		rs := recent.byRepo[r.GetName()]
		d.Repos = append(d.Repos, Repo{
			Owner:       r.GetOwner().GetLogin(),
			Name:        r.GetName(),
			Description: r.GetDescription(),
			Language:    r.GetLanguage(),
			Archived:    r.GetArchived(),
			Stars:       r.GetStargazersCount(),
			RecentStars: &rs,
			URL:         r.GetHTMLURL(),
		})
	}

	if p.config.ExtraRepo != "" {
		if owner, name, ok := strings.Cut(p.config.ExtraRepo, "/"); ok {
			if r, _, err := p.gh.Repositories.Get(ctx, owner, name); err == nil && !r.GetPrivate() {
				desc := r.GetDescription()
				if p.config.ExtraRepoDescription != "" {
					desc = p.config.ExtraRepoDescription
				}
				d.Repos = append(d.Repos, Repo{
					Owner:       owner,
					Name:        r.GetName(),
					Description: desc,
					Language:    r.GetLanguage(),
					Archived:    r.GetArchived(),
					Stars:       r.GetStargazersCount(),
					URL:         r.GetHTMLURL(),
				})
			}
		}
	}

	sort.SliceStable(d.Repos, func(i, j int) bool { return d.Repos[i].Stars > d.Repos[j].Stars })
	return d, nil
}

const dateKey = "2006-01-02"

// contributions returns contributions per day (all types, including private ones the user has chosen to show).
func (p *Profile) contributions(ctx context.Context, login string, from, to time.Time) (Series, error) {
	const query = `query($login:String!,$from:DateTime!,$to:DateTime!){user(login:$login){contributionsCollection(from:$from,to:$to){contributionCalendar{weeks{contributionDays{date contributionCount}}}}}}`
	body, _ := json.Marshal(map[string]interface{}{
		"query": query,
		"variables": map[string]string{
			"login": login,
			"from":  from.Format(time.RFC3339),
			"to":    to.Format(time.RFC3339),
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.github.com/graphql", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.token != "" {
		req.Header.Set("Authorization", "bearer "+p.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("graphql request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	var out struct {
		Data struct {
			User struct {
				ContributionsCollection struct {
					ContributionCalendar struct {
						Weeks []struct {
							ContributionDays []struct {
								Date              string `json:"date"`
								ContributionCount int    `json:"contributionCount"`
							} `json:"contributionDays"`
						} `json:"weeks"`
					} `json:"contributionCalendar"`
				} `json:"contributionsCollection"`
			} `json:"user"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("failed to decode graphql response (status %d): %w", resp.StatusCode, err)
	}
	if len(out.Errors) > 0 {
		return nil, fmt.Errorf("graphql error: %s", out.Errors[0].Message)
	}

	byDay := map[string]int{}
	for _, w := range out.Data.User.ContributionsCollection.ContributionCalendar.Weeks {
		for _, day := range w.ContributionDays {
			byDay[day.Date] = day.ContributionCount
		}
	}
	s := make(Series, Days)
	for i := range s {
		if v, ok := byDay[from.AddDate(0, 0, i).Format(dateKey)]; ok {
			v := v
			s[i] = &v
		}
	}
	return s, nil
}

type recentStars struct {
	byDay  map[string]int
	byRepo map[string]int
}

// stars walks each public repo's stargazers from newest to oldest until it passes the start of the window.
func (p *Profile) stars(ctx context.Context, repos []*github.Repository, since time.Time) (*recentStars, *Star, error) {
	res := &recentStars{byDay: map[string]int{}, byRepo: map[string]int{}}
	var latest *Star
	var mu sync.Mutex
	var firstErr error

	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for _, r := range repos {
		if r.GetPrivate() || r.GetFork() || r.GetStargazersCount() == 0 {
			continue
		}
		r := r
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			owner, name := r.GetOwner().GetLogin(), r.GetName()
			for page := (r.GetStargazersCount() + 99) / 100; page >= 1; page-- {
				list, _, err := p.gh.Activity.ListStargazers(ctx, owner, name, &github.ListOptions{PerPage: 100, Page: page})
				if err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = fmt.Errorf("failed to list stargazers for %s: %w", name, err)
					}
					mu.Unlock()
					return
				}
				done := len(list) == 0
				mu.Lock()
				for _, sg := range list {
					when := sg.GetStarredAt().Time
					if when.Before(since) {
						done = true
						continue
					}
					res.byDay[when.UTC().Format(dateKey)]++
					res.byRepo[name]++
					if latest == nil || when.After(latest.When) {
						latest = &Star{Login: sg.GetUser().GetLogin(), Repo: owner + "/" + name, When: when.UTC()}
					}
				}
				mu.Unlock()
				if done {
					return
				}
			}
		}()
	}
	wg.Wait()
	return res, latest, firstErr
}

// latestPublicCommit finds the newest commit by the user across the public repos in their recent public activity.
// The public events feed only covers public repos, but it can lag behind merges, so each repo's default branch is checked.
func (p *Profile) latestPublicCommit(ctx context.Context, login string) (*Commit, error) {
	events, _, err := p.gh.Activity.ListEventsPerformedByUser(ctx, login, true, &github.ListOptions{PerPage: 100})
	if err != nil {
		return nil, fmt.Errorf("failed to list public events: %w", err)
	}
	profileRepo := login + "/" + login
	var repos []string
	seen := map[string]bool{}
	for _, ev := range events {
		name := ev.GetRepo().GetName()
		if !ev.GetPublic() || seen[name] || strings.EqualFold(name, profileRepo) {
			continue
		}
		switch ev.GetType() {
		case "PushEvent", "PullRequestEvent", "CreateEvent":
		default:
			continue
		}
		seen[name] = true
		repos = append(repos, name)
		if len(repos) == 5 {
			break
		}
	}

	var latest *Commit
	for _, full := range repos {
		owner, name, ok := strings.Cut(full, "/")
		if !ok {
			continue
		}
		repo, _, err := p.gh.Repositories.Get(ctx, owner, name)
		if err != nil || repo.GetPrivate() {
			continue
		}
		commits, _, err := p.gh.Repositories.ListCommits(ctx, owner, name, &github.CommitsListOptions{
			Author:      login,
			ListOptions: github.ListOptions{PerPage: 1},
		})
		if err != nil || len(commits) == 0 {
			continue
		}
		c := commits[0]
		when := c.GetCommit().GetCommitter().GetDate().UTC()
		if latest != nil && !when.After(latest.When) {
			continue
		}
		latest = &Commit{
			Repo:    full,
			SHA:     c.GetSHA(),
			Message: strings.SplitN(c.GetCommit().GetMessage(), "\n", 2)[0],
			When:    when,
			URL:     c.GetHTMLURL(),
		}
	}
	return latest, nil
}

// newestFollower returns the login of the most recent follower: the API lists followers oldest first.
func (p *Profile) newestFollower(ctx context.Context, login string, count int) (string, error) {
	if count == 0 {
		return "", nil
	}
	page := (count + 99) / 100
	list, _, err := p.gh.Users.ListFollowers(ctx, login, &github.ListOptions{PerPage: 100, Page: page})
	if err != nil {
		return "", fmt.Errorf("failed to list followers: %w", err)
	}
	if len(list) == 0 && page > 1 {
		list, _, err = p.gh.Users.ListFollowers(ctx, login, &github.ListOptions{PerPage: 100, Page: page - 1})
		if err != nil {
			return "", fmt.Errorf("failed to list followers: %w", err)
		}
	}
	if len(list) == 0 {
		return "", nil
	}
	return list[len(list)-1].GetLogin(), nil
}
