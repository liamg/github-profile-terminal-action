package profile

import (
	"context"
	"fmt"
	"sort"
	"strings"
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

type Follower struct {
	Login  string
	Number int
	Seen   time.Time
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
	// StarsSince is set when star history isn't readable with the token, so stars per day are worked out
	// from totals recorded on each run, starting on this date.
	StarsSince string

	LatestCommit   *Commit
	LatestFollower *Follower
}

const dateKey = "2006-01-02"

func (p *Profile) collect(ctx context.Context, login string, st *State) (*Data, error) {
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(Days - 1))

	d := &Data{Start: start, End: now}

	userID, err := p.userAndContributions(ctx, login, d)
	if err != nil {
		return nil, err
	}

	if starsByDay, err := p.starHistory(ctx, login, d); err == nil {
		d.Stars = make(Series, Days)
		for i := range d.Stars {
			v := starsByDay[start.AddDate(0, 0, i).Format(dateKey)]
			d.Stars[i] = &v
		}
	} else {
		// The default Actions token can't read stargazers of other repos, so fall back to daily totals.
		fmt.Println("Star history needs a token that can read your other repositories: using recorded star totals instead")
		total, err := p.totalStars(ctx, login)
		if err != nil {
			return nil, err
		}
		st.recordStars(now, total)
		d.Stars = deltas(st.StarCounts, start, Days)
		d.StarsSince = st.firstStarDate()
	}

	var err2 error
	// Pushes to any branch come from the public events feed; commits on default branches from GraphQL, which
	// sees further back than the feed's 90 days. Show whichever is newer.
	fromBranches, err2 := p.latestPublicCommit(ctx, login, userID, start, now)
	if err2 != nil {
		fmt.Printf("Warning: could not read default branch commits: %s\n", err2)
	}
	fromEvents, err3 := p.latestCommitFromEvents(ctx, login)
	if err3 != nil {
		fmt.Printf("Warning: could not read the public events feed: %s\n", err3)
	}
	d.LatestCommit = fromBranches
	if fromEvents != nil && (d.LatestCommit == nil || fromEvents.When.After(d.LatestCommit.When)) {
		d.LatestCommit = fromEvents
	}

	if followers, err := p.allFollowers(ctx, login); err != nil {
		fmt.Printf("Warning: could not list followers: %s\n", err)
	} else {
		st.recordFollowers(now, followers)
	}
	if st.LatestFollower != nil {
		d.LatestFollower = &Follower{Login: st.LatestFollower.Login, Number: d.Followers, Seen: st.LatestFollower.Seen}
	}

	return d, nil
}

// userAndContributions loads the profile basics and contributions per day (all types, including private ones
// the user has chosen to show on their profile). It returns the user's node ID.
func (p *Profile) userAndContributions(ctx context.Context, login string, d *Data) (string, error) {
	const query = `query($login:String!,$from:DateTime!,$to:DateTime!){user(login:$login){
id login name websiteUrl followers{totalCount}
contributionsCollection(from:$from,to:$to){contributionCalendar{weeks{contributionDays{date contributionCount}}}}}}`
	var out struct {
		User struct {
			ID         string `json:"id"`
			Login      string `json:"login"`
			Name       string `json:"name"`
			WebsiteURL string `json:"websiteUrl"`
			Followers  struct {
				TotalCount int `json:"totalCount"`
			} `json:"followers"`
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
	}
	err := p.graphql(ctx, query, map[string]interface{}{
		"login": login,
		"from":  d.Start.Format(time.RFC3339),
		"to":    d.End.Format(time.RFC3339),
	}, &out)
	if err != nil {
		return "", fmt.Errorf("failed to load user and contributions: %w", err)
	}
	u := out.User
	d.Login, d.Name, d.Blog, d.Followers = u.Login, u.Name, u.WebsiteURL, u.Followers.TotalCount

	byDay := map[string]int{}
	for _, w := range u.ContributionsCollection.ContributionCalendar.Weeks {
		for _, day := range w.ContributionDays {
			byDay[day.Date] = day.ContributionCount
		}
	}
	d.Contributions = make(Series, Days)
	for i := range d.Contributions {
		if v, ok := byDay[d.Start.AddDate(0, 0, i).Format(dateKey)]; ok {
			v := v
			d.Contributions[i] = &v
		}
	}
	return u.ID, nil
}

type stargazerPage struct {
	PageInfo struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Edges []struct {
		StarredAt time.Time `json:"starredAt"`
	} `json:"edges"`
}

type repoNode struct {
	Name  string `json:"name"`
	Owner struct {
		Login string `json:"login"`
	} `json:"owner"`
	IsPrivate      bool          `json:"isPrivate"`
	StargazerCount int           `json:"stargazerCount"`
	Stargazers     stargazerPage `json:"stargazers"`
}

// stargazers newest first: nested in the repo list only a few are fetched per repo, as GitHub slows down quickly with more.
const stargazersFragment = `stargazers(first:$n,after:$after,orderBy:{field:STARRED_AT,direction:DESC}){pageInfo{hasNextPage endCursor} edges{starredAt}}`

// starHistory counts the stars received per day across the user's public, non-fork repos within the window.
// It needs a token that can read other repos' stargazers.
func (p *Profile) starHistory(ctx context.Context, login string, d *Data) (map[string]int, error) {
	const query = `query($login:String!,$cursor:String,$n:Int!,$after:String){user(login:$login){
repositories(first:20,after:$cursor,ownerAffiliations:OWNER,privacy:PUBLIC,isFork:false,orderBy:{field:STARGAZERS,direction:DESC}){
pageInfo{hasNextPage endCursor}
nodes{name owner{login} isPrivate stargazerCount ` + stargazersFragment + `}}}}`

	byDay := map[string]int{}
	var cursor *string
	for {
		var out struct {
			User struct {
				Repositories struct {
					PageInfo struct {
						HasNextPage bool   `json:"hasNextPage"`
						EndCursor   string `json:"endCursor"`
					} `json:"pageInfo"`
					Nodes []repoNode `json:"nodes"`
				} `json:"repositories"`
			} `json:"user"`
		}
		if err := p.graphql(ctx, query, map[string]interface{}{"login": login, "cursor": cursor, "n": 5, "after": nil}, &out); err != nil {
			return nil, fmt.Errorf("failed to load repositories: %w", err)
		}
		reachedUnstarred := false
		for _, node := range out.User.Repositories.Nodes {
			if node.IsPrivate {
				continue
			}
			if node.StargazerCount == 0 {
				reachedUnstarred = true
			}
			if err := p.countStars(ctx, node, d, byDay); err != nil {
				return nil, err
			}
		}
		if !out.User.Repositories.PageInfo.HasNextPage || reachedUnstarred {
			break
		}
		c := out.User.Repositories.PageInfo.EndCursor
		cursor = &c
	}
	return byDay, nil
}

// countStars counts a repo's stars within the window (stargazers come newest first), fetching more pages when needed.
func (p *Profile) countStars(ctx context.Context, node repoNode, d *Data, byDay map[string]int) error {
	const query = `query($owner:String!,$name:String!,$n:Int!,$after:String){repository(owner:$owner,name:$name){` + stargazersFragment + `}}`
	page := node.Stargazers
	for {
		reachedStart := false
		for _, e := range page.Edges {
			when := e.StarredAt.UTC()
			if when.Before(d.Start) {
				reachedStart = true
				continue
			}
			byDay[when.Format(dateKey)]++
		}
		if reachedStart || !page.PageInfo.HasNextPage {
			return nil
		}
		var out struct {
			Repository struct {
				Stargazers stargazerPage `json:"stargazers"`
			} `json:"repository"`
		}
		err := p.graphql(ctx, query, map[string]interface{}{"owner": node.Owner.Login, "name": node.Name, "n": 100, "after": page.PageInfo.EndCursor}, &out)
		if err != nil {
			return fmt.Errorf("failed to load stargazers for %s: %w", node.Name, err)
		}
		page = out.Repository.Stargazers
	}
}

// latestPublicCommit finds the user's newest commit on the default branch of the public repos they committed to recently.
func (p *Profile) latestPublicCommit(ctx context.Context, login, userID string, from, to time.Time) (*Commit, error) {
	const query = `query($login:String!,$id:ID!,$from:DateTime!,$to:DateTime!){user(login:$login){contributionsCollection(from:$from,to:$to){
commitContributionsByRepository(maxRepositories:25){repository{nameWithOwner isPrivate defaultBranchRef{target{... on Commit{
history(first:1,author:{id:$id}){nodes{oid messageHeadline committedDate url}}}}}}}}}}`
	var out struct {
		User struct {
			ContributionsCollection struct {
				CommitContributionsByRepository []struct {
					Repository struct {
						NameWithOwner    string `json:"nameWithOwner"`
						IsPrivate        bool   `json:"isPrivate"`
						DefaultBranchRef *struct {
							Target struct {
								History struct {
									Nodes []struct {
										OID             string    `json:"oid"`
										MessageHeadline string    `json:"messageHeadline"`
										CommittedDate   time.Time `json:"committedDate"`
										URL             string    `json:"url"`
									} `json:"nodes"`
								} `json:"history"`
							} `json:"target"`
						} `json:"defaultBranchRef"`
					} `json:"repository"`
				} `json:"commitContributionsByRepository"`
			} `json:"contributionsCollection"`
		} `json:"user"`
	}
	err := p.graphql(ctx, query, map[string]interface{}{
		"login": login, "id": userID, "from": from.Format(time.RFC3339), "to": to.Format(time.RFC3339),
	}, &out)
	if err != nil {
		return nil, err
	}
	profileRepo := login + "/" + login
	var latest *Commit
	for _, c := range out.User.ContributionsCollection.CommitContributionsByRepository {
		r := c.Repository
		if r.IsPrivate || r.DefaultBranchRef == nil || strings.EqualFold(r.NameWithOwner, profileRepo) {
			continue
		}
		for _, n := range r.DefaultBranchRef.Target.History.Nodes {
			if latest == nil || n.CommittedDate.After(latest.When) {
				latest = &Commit{Repo: r.NameWithOwner, SHA: n.OID, Message: n.MessageHeadline, When: n.CommittedDate.UTC(), URL: n.URL}
			}
		}
	}
	return latest, nil
}

// allFollowers lists every follower's login. GitHub's lists aren't in the order people followed, so new
// followers are found by comparing this with the list saved on the previous run.
func (p *Profile) allFollowers(ctx context.Context, login string) ([]string, error) {
	var out []string
	opts := &github.ListOptions{PerPage: 100}
	for {
		list, resp, err := p.gh.Users.ListFollowers(ctx, login, opts)
		if err != nil {
			return nil, fmt.Errorf("failed to list followers: %w", err)
		}
		for _, u := range list {
			out = append(out, u.GetLogin())
		}
		if resp.NextPage == 0 {
			return out, nil
		}
		opts.Page = resp.NextPage
	}
}

// totalStars adds up the stars on the user's public, non-fork repos. This works with the default Actions token.
func (p *Profile) totalStars(ctx context.Context, login string) (int, error) {
	var total int
	opts := &github.RepositoryListOptions{Type: "owner", ListOptions: github.ListOptions{PerPage: 100}}
	for {
		repos, resp, err := p.gh.Repositories.List(ctx, login, opts)
		if err != nil {
			return 0, fmt.Errorf("failed to list repositories: %w", err)
		}
		for _, r := range repos {
			if !r.GetPrivate() && !r.GetFork() {
				total += r.GetStargazersCount()
			}
		}
		if resp.NextPage == 0 {
			return total, nil
		}
		opts.Page = resp.NextPage
	}
}

// latestCommitFromEvents finds the newest pushed commit in the user's public events feed, which only covers public repos.
func (p *Profile) latestCommitFromEvents(ctx context.Context, login string) (*Commit, error) {
	events, _, err := p.gh.Activity.ListEventsPerformedByUser(ctx, login, true, &github.ListOptions{PerPage: 100})
	if err != nil {
		return nil, fmt.Errorf("failed to list public events: %w", err)
	}
	// The feed isn't strictly in time order.
	sort.SliceStable(events, func(a, b int) bool {
		return events[a].GetCreatedAt().After(events[b].GetCreatedAt())
	})
	profileRepo := login + "/" + login
	tried := 0
	for _, ev := range events {
		if ev.GetType() != "PushEvent" || !ev.GetPublic() || strings.EqualFold(ev.GetRepo().GetName(), profileRepo) {
			continue
		}
		payload, err := ev.ParsePayload()
		if err != nil {
			continue
		}
		push, ok := payload.(*github.PushEvent)
		if !ok || push.GetHead() == "" {
			continue
		}
		owner, name, ok := strings.Cut(ev.GetRepo().GetName(), "/")
		if !ok {
			continue
		}
		if tried++; tried > 5 {
			break
		}
		// The commit can be gone, for example when its branch was deleted unmerged: try the next push.
		c, _, err := p.gh.Repositories.GetCommit(ctx, owner, name, push.GetHead(), nil)
		if err != nil {
			continue
		}
		return &Commit{
			Repo:    ev.GetRepo().GetName(),
			SHA:     c.GetSHA(),
			Message: strings.SplitN(c.GetCommit().GetMessage(), "\n", 2)[0],
			When:    c.GetCommit().GetCommitter().GetDate().UTC(),
			URL:     c.GetHTMLURL(),
		}, nil
	}
	return nil, nil
}
