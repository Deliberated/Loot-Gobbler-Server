package api

import (
	"testing"
	"time"

	"github.com/Deliberated/Loot-Gobbler-Server/internal/config"
)

// Members vote for the caravan's animal per battle pass (half a season); the winner pulls it through the next.
func TestGuildAnimalVote(t *testing.T) {
	// sessions that outlast the seasons the test jumps through
	e := newEnv(t, func(c *config.Config) { c.SessionTTL = 365 * 24 * time.Hour })
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	e.srv.now = func() time.Time { return now }
	admin := e.newAdmin()
	bob := e.newUser(admin, "Bob", "203.0.113.2")
	eve := e.newUser(admin, "Eve", "203.0.113.3")
	for _, c := range []struct {
		cl   *client
		name string
	}{{admin, "Hoster"}, {bob, "Bob"}, {eve, "Eve"}} {
		c.cl.put("profile", map[string]any{"ign": c.name, "guild": "Gobblers", "guildRank": 10})
	}
	// this season ends on a Tuesday; the next one twelve weeks later
	end := time.Date(2026, 12, 1, 9, 59, 59, 0, time.UTC)
	next := end.Add(12 * 7 * 24 * time.Hour)
	bob.expect(200, "POST", "/api/v1/seasons", map[string]any{"seasons": []any{map[string]any{"id": 55, "name": "Skuld", "endDate": end.Unix()}}})
	animal := func(c *client) map[string]any { return c.expect(200, "GET", "/api/v1/guild/animal", nil).body }
	if a := animal(bob); a["animal"] != 0.0 {
		t.Fatalf("at first the ox: %v", a)
	}
	// this period: two for the camel, one for the horse (Bob changes his mind once)
	bob.expect(200, "POST", "/api/v1/guild/animal/vote", map[string]any{"animal": 1})
	bob.expect(200, "POST", "/api/v1/guild/animal/vote", map[string]any{"animal": 3})
	eve.expect(200, "POST", "/api/v1/guild/animal/vote", map[string]any{"animal": 3})
	a := admin.expect(200, "POST", "/api/v1/guild/animal/vote", map[string]any{"animal": 1}).body
	if votes := a["votes"].([]any); votes[3] != 2.0 || votes[1] != 1.0 || a["mine"] != 1.0 || a["animal"] != 0.0 {
		t.Fatalf("votes so far %v", a)
	}
	bob.expect(400, "POST", "/api/v1/guild/animal/vote", map[string]any{"animal": 4})
	// the season over (the next one known): the camel pulls; its first half has a vote of its own
	now = end.Add(time.Hour)
	bob.expect(200, "POST", "/api/v1/seasons", map[string]any{"seasons": []any{map[string]any{"id": 58, "name": "Next", "endDate": next.Unix()}}})
	a = animal(eve)
	period := a["period"].(map[string]any)
	if a["animal"] != 3.0 || a["mine"] != nil || period["start"] != float64(end.UnixMilli()) {
		t.Fatalf("after the season %v", a)
	}
	// its middle: six weeks on, a Tuesday at the same time
	mid := int64(period["end"].(float64))
	if got := time.UnixMilli(mid).UTC(); got != end.Add(6*7*24*time.Hour) || got.Weekday() != time.Tuesday {
		t.Fatalf("the season's middle %v", got)
	}
	// no votes in the first half: the camel stays; a tie in the second: the same one every time
	now = time.UnixMilli(mid).Add(time.Hour)
	bob.expect(200, "POST", "/api/v1/guild/animal/vote", map[string]any{"animal": 1})
	eve.expect(200, "POST", "/api/v1/guild/animal/vote", map[string]any{"animal": 2})
	if a := animal(bob); a["animal"] != 3.0 {
		t.Fatalf("no votes keep the animal: %v", a)
	}
	now = next.Add(time.Hour)
	first := animal(bob)["animal"]
	if (first != 1.0 && first != 2.0) || animal(eve)["animal"] != first {
		t.Fatalf("a tie: %v", first)
	}
	// the caravan says which pulls
	if c := bob.expect(200, "GET", "/api/v1/guild/caravan?range=all", nil).body; c["animal"] != first {
		t.Fatalf("caravan animal %v", c["animal"])
	}
}
