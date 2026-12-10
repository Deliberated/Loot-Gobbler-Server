package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Deliberated/Loot-Gobbler-Server/internal/store"
)

// Who plays with whom in the guild: every member's synced runs (their DPS history, whose damage tables list
// everyone in each boss fight) put together. A run two members both synced counts once: runs of the same dungeon
// starting within a minute of each other that share a guildmate are one run, everyone of both in it. Guildmates
// are the server's members of the guild and players a run saw in it, so those without a Gobbler show too, when they
// ran with someone who has one. Each pair of guildmates in a run is one run together. At most "most" players (those
// in the most runs) are named; the rest are stacked into one last entry, which counts a run with any of them once.

const (
	togetherDefault = 6
	togetherMax     = 12
)

type togetherMate struct {
	IGN       string `json:"ign"`
	ClassType int    `json:"classType"`
	Skin      int    `json:"skin"`
	Tex1      int    `json:"tex1"`
	Tex2      int    `json:"tex2"`
	Runs      int    `json:"runs"`
	Member    bool   `json:"member"` // has an account here
}

type togetherResponse struct {
	Guild  string         `json:"guild"`
	Range  string         `json:"range"`
	Since  int64          `json:"since"` // epoch ms; 0: everything
	Runs   int            `json:"runs"`  // runs with two guildmates or more
	Mates  []togetherMate `json:"mates"`
	Others int            `json:"others"` // players stacked into the last entry (0: none, no such entry)
	Pairs  [][]int        `json:"pairs"`
}

// the parts of a synced DPS history read here
type togetherRunDoc struct {
	Dungeon    string `json:"dungeon"`
	Start      int64  `json:"start"`
	DurationMs int64  `json:"durationMs"`
	GuildHall  bool   `json:"guildHall"`
	Hidden     bool   `json:"hidden"`
	Bosses     []struct {
		Players []struct {
			Name      string `json:"name"`
			Me        bool   `json:"me"`
			Guild     string `json:"guild"`
			ClassType int    `json:"classType"`
			Skin      int    `json:"skin"`
			Tex1      int    `json:"tex1"`
			Tex2      int    `json:"tex2"`
		} `json:"players"`
	} `json:"bosses"`
}

// togetherCache keeps each answer until a member's DPS history (or the guild's members) changes.
type togetherCache struct {
	mu   sync.Mutex
	byKy map[string]togetherResponse
}

func (c *togetherCache) get(key string) (togetherResponse, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.byKy[key]
	return r, ok
}

func (c *togetherCache) put(key string, r togetherResponse) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byKy == nil || len(c.byKy) > 200 {
		c.byKy = map[string]togetherResponse{}
	}
	c.byKy[key] = r
}

// one run as a member synced it: its guildmates (lower case) and how they looked
type togetherRun struct {
	dungeon string
	start   int64
	players map[string]togetherMate
}

func (s *Server) guildTogether(w http.ResponseWriter, r *http.Request) error {
	user, err := s.require(r, store.RoleUser)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	rng := q.Get("range")
	if rng == "" {
		rng = "all"
	}
	span, ok := caravanRanges[rng]
	if !ok {
		return errBadRequest("range must be week, month, season or all")
	}
	most := togetherDefault
	if m := q.Get("most"); m != "" {
		n, err := strconv.Atoi(m)
		if err != nil || n < 2 || n > togetherMax {
			return errBadRequest("most must be 2 to 12")
		}
		most = n
	}
	ctx := r.Context()
	guild, members, err := s.guildOf(ctx, user)
	if err != nil {
		return err
	}
	season, err := s.currentSeason(ctx)
	if err != nil {
		return err
	}
	var since int64
	if span > 0 {
		since = s.now().Add(-span).UnixMilli()
	}
	if rng == "season" && season.Start > 0 {
		since = season.Start
	}
	// the answer stands while no member's runs changed (and, for the rolling ranges, within the minute)
	var stamp strings.Builder
	fmt.Fprintf(&stamp, "%s|%s|%d|%d|%d", strings.ToLower(guild), rng, most, since/time.Minute.Milliseconds(), season.Start)
	for _, m := range members {
		items, err := store.ListData(ctx, s.store.DB(), m.ID, []string{"dps_history"}, false)
		if err != nil {
			return err
		}
		fmt.Fprintf(&stamp, "|%d:%d", m.ID, items["dps_history"].Revision)
	}
	key := stamp.String()
	if resp, ok := s.together.get(key); ok {
		writeJSON(w, http.StatusOK, resp)
		return nil
	}

	inGuild := map[string]bool{}
	for _, m := range members {
		inGuild[strings.ToLower(m.IGN)] = true
	}
	var runs []togetherRun
	for _, m := range members {
		item, err := store.GetData(ctx, s.store.DB(), m.ID, "dps_history")
		if err != nil {
			return err
		}
		if item == nil {
			continue
		}
		var docs []togetherRunDoc
		if json.Unmarshal(item.Data, &docs) != nil {
			continue
		}
		for _, d := range docs {
			if d.GuildHall || d.Hidden || d.Start < since {
				continue
			}
			run := togetherRun{dungeon: strings.ToLower(d.Dungeon), start: d.Start, players: map[string]togetherMate{}}
			for _, b := range d.Bosses {
				for _, p := range b.Players {
					k := strings.ToLower(strings.TrimSpace(p.Name))
					if k == "" || !(p.Me || inGuild[k] || strings.EqualFold(strings.TrimSpace(p.Guild), guild)) {
						continue
					}
					run.players[k] = togetherMate{IGN: p.Name, ClassType: p.ClassType, Skin: p.Skin, Tex1: p.Tex1, Tex2: p.Tex2}
				}
			}
			if len(run.players) > 0 {
				runs = append(runs, run)
			}
		}
	}
	resp := whoWithWhom(runs, inGuild, most)
	resp.Guild, resp.Range, resp.Since = guild, rng, since
	s.together.put(key, resp)
	writeJSON(w, http.StatusOK, resp)
	return nil
}

// whoWithWhom merges the runs several members synced and counts who was in them with whom.
func whoWithWhom(runs []togetherRun, members map[string]bool, most int) togetherResponse {
	sort.Slice(runs, func(i, j int) bool {
		if runs[i].dungeon != runs[j].dungeon {
			return runs[i].dungeon < runs[j].dungeon
		}
		return runs[i].start < runs[j].start
	})
	// the same run synced by several: within a minute, the same dungeon, a guildmate in both
	var merged []togetherRun
	for _, r := range runs {
		joined := false
		for i := len(merged) - 1; i >= 0; i-- {
			m := &merged[i]
			if m.dungeon != r.dungeon || r.start-m.start > lookSlackMs {
				break
			}
			if shareOne(m.players, r.players) {
				for k, p := range r.players {
					m.players[k] = p // the later sync's look: the same run, either will do
				}
				joined = true
				break
			}
		}
		if !joined {
			c := togetherRun{dungeon: r.dungeon, start: r.start, players: map[string]togetherMate{}}
			for k, p := range r.players {
				c.players[k] = p
			}
			merged = append(merged, c)
		}
	}
	// runs per player (with someone), the look of the latest
	type seen struct {
		mate togetherMate
		at   int64
	}
	all := map[string]*seen{}
	var groups [][]string
	for _, r := range merged {
		if len(r.players) < 2 {
			continue
		}
		var here []string
		for k, p := range r.players {
			x := all[k]
			if x == nil {
				x = &seen{at: -1}
				all[k] = x
			}
			if r.start >= x.at {
				runs := x.mate.Runs
				x.mate, x.at = p, r.start
				x.mate.Runs = runs
			}
			x.mate.Runs++
			here = append(here, k)
		}
		groups = append(groups, here)
	}
	order := make([]string, 0, len(all))
	for k := range all {
		order = append(order, k)
	}
	sort.Slice(order, func(i, j int) bool {
		a, b := all[order[i]].mate, all[order[j]].mate
		if a.Runs != b.Runs {
			return a.Runs > b.Runs
		}
		return order[i] < order[j]
	})
	others := 0
	if len(order) > most {
		others = len(order) - most
		order = order[:most]
	}
	at := map[string]int{}
	resp := togetherResponse{Runs: len(groups), Others: others, Mates: []togetherMate{}}
	for i, k := range order {
		at[k] = i
		m := all[k].mate
		m.Member = members[k]
		resp.Mates = append(resp.Mates, m)
	}
	n := len(order)
	if others > 0 {
		resp.Mates = append(resp.Mates, togetherMate{})
		n++
	}
	resp.Pairs = make([][]int, n)
	for i := range resp.Pairs {
		resp.Pairs[i] = make([]int, n)
	}
	rest := len(order)
	for _, here := range groups {
		idx := map[int]bool{}
		for _, k := range here {
			if i, ok := at[k]; ok {
				idx[i] = true
			} else {
				idx[rest] = true
			}
		}
		if others > 0 && idx[rest] {
			resp.Mates[rest].Runs++
		}
		for a := range idx {
			for b := range idx {
				if a != b {
					resp.Pairs[a][b]++
				}
			}
		}
	}
	return resp
}

func shareOne(a, b map[string]togetherMate) bool {
	for k := range b {
		if _, ok := a[k]; ok {
			return true
		}
	}
	return false
}
