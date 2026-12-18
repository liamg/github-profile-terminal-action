package profile

import (
	"encoding/json"
	"errors"
	"os"
	"sort"
	"time"
)

// State is persisted in the profile repo between runs.
type State struct {
	// StarCounts maps a UTC date to the total stars last seen on that day. It is only used when the token
	// can't read star history, so stars per day are worked out from one day's total to the next.
	StarCounts map[string]int `json:"star_counts,omitempty"`
	// LatestFollower remembers when the newest follower was first seen, as GitHub doesn't say when someone followed.
	LatestFollower *SeenFollower `json:"latest_follower,omitempty"`
	// Followers is every follower's login at the last run, so the next run can tell who is new.
	Followers []string `json:"followers,omitempty"`
}

type SeenFollower struct {
	Login string    `json:"login"`
	Seen  time.Time `json:"seen"`
}

const keepDays = 120

func loadState(path string) (*State, error) {
	st := &State{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, st); err != nil {
		return nil, err
	}
	return st, nil
}

func (s *State) save(path string) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}

func (s *State) recordStars(now time.Time, total int) {
	if s.StarCounts == nil {
		s.StarCounts = map[string]int{}
	}
	s.StarCounts[now.Format(dateKey)] = total
	cutoff := now.AddDate(0, 0, -keepDays).Format(dateKey)
	for k := range s.StarCounts {
		if k < cutoff {
			delete(s.StarCounts, k)
		}
	}
}

// firstStarDate is the earliest day with a recorded star total.
func (s *State) firstStarDate() string {
	keys := make([]string, 0, len(s.StarCounts))
	for k := range s.StarCounts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) == 0 {
		return ""
	}
	return keys[0]
}

// recordFollowers compares the current followers with the last run's. Anyone new becomes the latest follower,
// dated now. The first run only saves the list, as it can't tell who is new.
func (s *State) recordFollowers(now time.Time, current []string) {
	if len(current) == 0 {
		return
	}
	if len(s.Followers) > 0 {
		known := make(map[string]bool, len(s.Followers))
		for _, l := range s.Followers {
			known[l] = true
		}
		for i := len(current) - 1; i >= 0; i-- {
			if !known[current[i]] {
				s.LatestFollower = &SeenFollower{Login: current[i], Seen: now}
				break
			}
		}
	}
	s.Followers = append([]string(nil), current...)
	sort.Strings(s.Followers)
}

// deltas returns the change per day in a recorded total, for days where both that day and the day before were recorded.
func deltas(counts map[string]int, start time.Time, days int) Series {
	out := make(Series, days)
	for i := range out {
		day := start.AddDate(0, 0, i)
		cur, ok1 := counts[day.Format(dateKey)]
		prev, ok2 := counts[day.AddDate(0, 0, -1).Format(dateKey)]
		if ok1 && ok2 {
			v := cur - prev
			out[i] = &v
		}
	}
	return out
}

func parseDateKey(key string) (time.Time, error) {
	return time.Parse(dateKey, key)
}
