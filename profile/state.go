package profile

import (
	"encoding/json"
	"errors"
	"os"
	"time"
)

// State is persisted in the profile repo between runs. GitHub does not say when someone followed you,
// so follower counts are recorded on each run and compared day to day.
type State struct {
	// FollowerCounts maps a UTC date to the follower count last seen on that day.
	FollowerCounts map[string]int `json:"follower_counts"`
	LatestFollower *SeenFollower  `json:"latest_follower,omitempty"`
}

type SeenFollower struct {
	Login string    `json:"login"`
	Seen  time.Time `json:"seen"`
}

const keepDays = 120

func loadState(path string) (*State, error) {
	st := &State{FollowerCounts: map[string]int{}}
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
	if st.FollowerCounts == nil {
		st.FollowerCounts = map[string]int{}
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

func (s *State) recordFollowers(now time.Time, count int, newest string) {
	s.FollowerCounts[now.Format(dateKey)] = count
	cutoff := now.AddDate(0, 0, -keepDays).Format(dateKey)
	for k := range s.FollowerCounts {
		if k < cutoff {
			delete(s.FollowerCounts, k)
		}
	}
	if newest != "" && (s.LatestFollower == nil || s.LatestFollower.Login != newest) {
		s.LatestFollower = &SeenFollower{Login: newest, Seen: now}
	}
}

// followerDeltas returns the net change in followers per day, where both that day and the day before were recorded.
func (s *State) followerDeltas(start time.Time, days int) Series {
	out := make(Series, days)
	for i := range out {
		day := start.AddDate(0, 0, i)
		cur, ok1 := s.FollowerCounts[day.Format(dateKey)]
		prev, ok2 := s.FollowerCounts[day.AddDate(0, 0, -1).Format(dateKey)]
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
