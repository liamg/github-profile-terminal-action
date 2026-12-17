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

const dateKey = "2006-01-02"

func (p *Profile) collect(ctx context.Context, login string, st *State) (*Data, error) {
	now := time.Now().UTC()
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, -(Days - 1))

	d := &Data{Start: start, End: now}

	userID, err := p.userAndContributions(ctx, login, d)
	if err != nil {
		return nil, err
	}

	starsByDay, err := p.reposAndStars(ctx, login, d)
	if err != nil {
		return nil, err
	}
	d.Stars = make(Series, Days)
	for i := range d.Stars {
		v := starsByDay[start.AddDate(0, 0, i).Format(dateKey)]
		d.Stars[i] = &v
	}

	if err := p.extraRepo(ctx, d); err != nil {
		fmt.Printf("Warning: could not load extra repo: %s\n", err)
	}
	sort.SliceStable(d.Repos, func(i, j int) bool { return d.Repos[i].Stars > d.Repos[j].Stars })

	if d.LatestCommit, err = p.latestPublicCommit(ctx, login, userID, start, now); err != nil {
		fmt.Printf("Warning: could not find latest commit: %s\n", err)
	}

	newest, err := p.newestFollower(ctx, login, d.Followers)
	if err != nil {
		fmt.Printf("Warning: could not find newest follower: %s\n", err)
	}
	st.recordFollowers(now, d.Followers, newest)
	d.NewFollowers = st.followerDeltas(start, Days)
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
		Node      struct {
			Login string `json:"login"`
		} `json:"node"`
	} `json:"edges"`
}

type repoNode struct {
	Name  string `json:"name"`
	Owner struct {
		Login string `json:"login"`
	} `json:"owner"`
	Description     string `json:"description"`
	PrimaryLanguage *struct {
		Name string `json:"name"`
	} `json:"primaryLanguage"`
	IsArchived     bool          `json:"isArchived"`
	IsPrivate      bool          `json:"isPrivate"`
	URL            string        `json:"url"`
	StargazerCount int           `json:"stargazerCount"`
	Stargazers     stargazerPage `json:"stargazers"`
}

func (r repoNode) toRepo() Repo {
	repo := Repo{
		Owner:       r.Owner.Login,
		Name:        r.Name,
		Description: r.Description,
		Archived:    r.IsArchived,
		Stars:       r.StargazerCount,
		URL:         r.URL,
	}
	if r.PrimaryLanguage != nil {
		repo.Language = r.PrimaryLanguage.Name
	}
	return repo
}

// stargazers newest first: nested in the repo list only a few are fetched per repo, as GitHub slows down quickly with more.
const stargazersFragment = `stargazers(first:$n,after:$after,orderBy:{field:STARRED_AT,direction:DESC}){pageInfo{hasNextPage endCursor} edges{starredAt node{login}}}`

// reposAndStars loads the user's public, non-fork repos and every star they received within the window.
func (p *Profile) reposAndStars(ctx context.Context, login string, d *Data) (map[string]int, error) {
	const query = `query($login:String!,$cursor:String,$n:Int!,$after:String){user(login:$login){
repositories(first:20,after:$cursor,ownerAffiliations:OWNER,privacy:PUBLIC,isFork:false,orderBy:{field:STARGAZERS,direction:DESC}){
pageInfo{hasNextPage endCursor}
nodes{name owner{login} description primaryLanguage{name} isArchived isPrivate url stargazerCount ` + stargazersFragment + `}}}}`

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
			recent, err := p.countStars(ctx, node, d, byDay)
			if err != nil {
				return nil, err
			}
			repo := node.toRepo()
			repo.RecentStars = &recent
			d.Repos = append(d.Repos, repo)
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
func (p *Profile) countStars(ctx context.Context, node repoNode, d *Data, byDay map[string]int) (int, error) {
	const query = `query($owner:String!,$name:String!,$n:Int!,$after:String){repository(owner:$owner,name:$name){` + stargazersFragment + `}}`
	page := node.Stargazers
	var count int
	for {
		reachedStart := false
		for _, e := range page.Edges {
			when := e.StarredAt.UTC()
			if when.Before(d.Start) {
				reachedStart = true
				continue
			}
			byDay[when.Format(dateKey)]++
			count++
			if d.LatestStar == nil || when.After(d.LatestStar.When) {
				d.LatestStar = &Star{Login: e.Node.Login, Repo: node.Owner.Login + "/" + node.Name, When: when}
			}
		}
		if reachedStart || !page.PageInfo.HasNextPage {
			return count, nil
		}
		var out struct {
			Repository struct {
				Stargazers stargazerPage `json:"stargazers"`
			} `json:"repository"`
		}
		err := p.graphql(ctx, query, map[string]interface{}{"owner": node.Owner.Login, "name": node.Name, "n": 100, "after": page.PageInfo.EndCursor}, &out)
		if err != nil {
			return 0, fmt.Errorf("failed to load stargazers for %s: %w", node.Name, err)
		}
		page = out.Repository.Stargazers
	}
}

func (p *Profile) extraRepo(ctx context.Context, d *Data) error {
	if p.config.ExtraRepo == "" {
		return nil
	}
	owner, name, ok := strings.Cut(p.config.ExtraRepo, "/")
	if !ok {
		return fmt.Errorf("extra_repo should look like owner/name, got %q", p.config.ExtraRepo)
	}
	const query = `query($owner:String!,$name:String!){repository(owner:$owner,name:$name){name owner{login} description primaryLanguage{name} isArchived isPrivate url stargazerCount}}`
	var out struct {
		Repository *repoNode `json:"repository"`
	}
	if err := p.graphql(ctx, query, map[string]interface{}{"owner": owner, "name": name}, &out); err != nil {
		return err
	}
	if out.Repository == nil || out.Repository.IsPrivate {
		return fmt.Errorf("%s not found", p.config.ExtraRepo)
	}
	repo := out.Repository.toRepo()
	if p.config.ExtraRepoDescription != "" {
		repo.Description = p.config.ExtraRepoDescription
	}
	d.Repos = append(d.Repos, repo)
	return nil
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

// newestFollower returns the login of the most recent follower: the REST API lists followers oldest first.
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
		if list, _, err = p.gh.Users.ListFollowers(ctx, login, &github.ListOptions{PerPage: 100, Page: page - 1}); err != nil {
			return "", fmt.Errorf("failed to list followers: %w", err)
		}
	}
	if len(list) == 0 {
		return "", nil
	}
	return list[len(list)-1].GetLogin(), nil
}
