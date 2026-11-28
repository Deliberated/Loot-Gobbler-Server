package api

import (
	"context"
	"hash/fnv"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Deliberated/Loot-Gobbler-Server/internal/store"
)

// The animal pulling a guild's loot caravan, voted for per battle pass: each season in two halves (the middle on the
// weekday and at the time of day the season ends, a Tuesday). Members vote during a period; when it is over, the
// animal with the most votes pulls the caravan through the next period (a tie: one of them, the same for everyone;
// no votes: the animal stays). It starts with the ox.

const animals = 4 // 0 ox, 1 horse, 2 llama, 3 camel

// votePeriod is a stretch of time votes are counted for: [Start, End); Start 0 for the first known season's (its
// start is not known), End 0 while the next season is not known.
type votePeriod struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

// votePeriods splits the known seasons into their vote periods, oldest first: the first known season whole, each
// later one in halves, then the time after the last known end.
func votePeriods(all []store.Season) []votePeriod {
	var ends []int64
	for _, s := range all {
		if len(ends) == 0 || ends[len(ends)-1] != s.EndAt {
			ends = append(ends, s.EndAt)
		}
	}
	sort.Slice(ends, func(i, j int) bool { return ends[i] < ends[j] })
	var out []votePeriod
	for i, e := range ends {
		if i == 0 {
			out = append(out, votePeriod{0, e})
			continue
		}
		s := ends[i-1]
		mid := middle(s, e)
		out = append(out, votePeriod{s, mid}, votePeriod{mid, e})
	}
	last := int64(0)
	if len(ends) > 0 {
		last = ends[len(ends)-1]
	}
	return append(out, votePeriod{last, 0})
}

// middle is a season's middle moved to the weekday and time of day it ends on (whole weeks before its end); the
// plain middle if that falls outside it.
func middle(start, end int64) int64 {
	raw := start + (end-start)/2
	w := (7 * 24 * time.Hour).Milliseconds()
	weeks := (end - raw + w/2) / w
	mid := end - weeks*w
	if mid <= start || mid >= end {
		return raw
	}
	return mid
}

// periodAt is the vote period running at now.
func periodAt(periods []votePeriod, now int64) votePeriod {
	for _, p := range periods {
		if now >= p.Start && (p.End == 0 || now < p.End) {
			return p
		}
	}
	return votePeriod{}
}

// winner is the animal a period's votes chose: the most voted, a tie decided by the guild and the period (the same
// for everyone); -1 without votes.
func winner(guild string, period int64, votes map[int64]int) int {
	var counts [animals]int
	for _, a := range votes {
		if a >= 0 && a < animals {
			counts[a]++
		}
	}
	best := 0
	for _, n := range counts {
		best = max(best, n)
	}
	if best == 0 {
		return -1
	}
	var tied []int
	for a, n := range counts {
		if n == best {
			tied = append(tied, a)
		}
	}
	h := fnv.New32a()
	h.Write([]byte(guild + "|" + strconv.FormatInt(period, 10)))
	return tied[int(h.Sum32()%uint32(len(tied)))]
}

type animalState struct {
	Animal int          `json:"animal"` // pulling now
	Period votePeriod   `json:"period"` // the vote running now
	Votes  [animals]int `json:"votes"`  // its votes so far per animal
	Mine   *int         `json:"mine"`   // your vote in it, if any
}

// guildAnimal works out a guild's animal now (each finished period's winner on from its end) and the vote running.
func (s *Server) guildAnimal(ctx context.Context, guild string, userID int64) (animalState, error) {
	all, err := store.Seasons(ctx, s.store.DB())
	if err != nil {
		return animalState{}, err
	}
	key := strings.ToLower(guild)
	votes, err := store.AnimalVotes(ctx, s.store.DB(), key)
	if err != nil {
		return animalState{}, err
	}
	now := s.nowMs()
	periods := votePeriods(all)
	st := animalState{Period: periodAt(periods, now)}
	for _, p := range periods {
		if p.End == 0 || p.End > now {
			break
		}
		if w := winner(key, p.Start, votes[p.Start]); w >= 0 {
			st.Animal = w
		}
	}
	for user, a := range votes[st.Period.Start] {
		if a >= 0 && a < animals {
			st.Votes[a]++
		}
		if user == userID {
			mine := a
			st.Mine = &mine
		}
	}
	return st, nil
}

func (s *Server) getGuildAnimal(w http.ResponseWriter, r *http.Request) error {
	user, err := s.require(r, store.RoleUser)
	if err != nil {
		return err
	}
	guild, _, err := s.guildOf(r.Context(), user)
	if err != nil {
		return err
	}
	st, err := s.guildAnimal(r.Context(), guild, user.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, st)
	return nil
}

func (s *Server) voteGuildAnimal(w http.ResponseWriter, r *http.Request) error {
	user, err := s.require(r, store.RoleUser)
	if err != nil {
		return err
	}
	var body struct {
		Animal *int `json:"animal"`
	}
	if err := decodeJSON(w, r, 1<<10, &body, false); err != nil {
		return err
	}
	if body.Animal == nil || *body.Animal < 0 || *body.Animal >= animals {
		return errBadRequest("animal must be 0 (ox), 1 (horse), 2 (llama) or 3 (camel)")
	}
	ctx := r.Context()
	guild, _, err := s.guildOf(ctx, user)
	if err != nil {
		return err
	}
	all, err := store.Seasons(ctx, s.store.DB())
	if err != nil {
		return err
	}
	period := periodAt(votePeriods(all), s.nowMs())
	if err := store.VoteAnimal(ctx, s.store.DB(), strings.ToLower(guild), period.Start, user.ID, *body.Animal, s.nowMs()); err != nil {
		return err
	}
	st, err := s.guildAnimal(ctx, guild, user.ID)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, st)
	return nil
}
