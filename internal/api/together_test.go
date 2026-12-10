package api

import "testing"

// Who plays with whom over every member's synced runs: a run synced by two members counts once; guildmates without
// an account show by their guild; past "most" the rest is stacked; a member's new runs are counted at once.
func TestGuildTogether(t *testing.T) {
	e := newEnv(t, nil)
	admin := e.newAdmin()
	bob := e.newUser(admin, "Bob", "203.0.113.2")
	carl := e.newUser(admin, "Carl", "203.0.113.3")
	admin.put("profile", map[string]any{"ign": "Hoster", "guild": "Gobblers", "guildRank": 40})
	bob.put("profile", map[string]any{"ign": "Bob", "guild": "Gobblers", "guildRank": 10})
	carl.put("profile", map[string]any{"ign": "Carl", "guild": "Gobblers", "guildRank": 10})

	pl := func(name string, me bool, guild string) map[string]any {
		return map[string]any{"name": name, "me": me, "guild": guild, "classType": 782}
	}
	run := func(dungeon string, start int64, players ...map[string]any) map[string]any {
		return map[string]any{"dungeon": dungeon, "start": start, "durationMs": 600_000,
			"bosses": []any{map[string]any{"players": players}}}
	}
	// Bob and Carl in the same Nest (both synced it, 20 s apart), with Zed (in the guild, no account) and a stranger;
	// Bob alone with Zed in a Shatters; Bob alone in a Lab
	bob.put("dps_history", []any{
		run("The Nest", 1_000_000, pl("Bob", true, "Gobblers"), pl("Carl", false, "Gobblers"), pl("Zed", false, "Gobblers"), pl("Stranger", false, "Else")),
		run("The Shatters", 3_000_000, pl("Bob", true, "Gobblers"), pl("Zed", false, "Gobblers")),
		run("Mad Lab", 5_000_000, pl("Bob", true, "Gobblers")),
	})
	carl.put("dps_history", []any{
		run("The Nest", 1_020_000, pl("Carl", true, "Gobblers"), pl("Bob", false, "Gobblers"), pl("Zed", false, "Gobblers")),
	})

	get := func(q string) map[string]any {
		t.Helper()
		return admin.expect(200, "GET", "/api/v1/guild/together"+q, nil).body
	}
	b := get("")
	mates := b["mates"].([]any)
	names := []string{}
	for _, m := range mates {
		names = append(names, m.(map[string]any)["ign"].(string))
	}
	if b["runs"].(float64) != 2 || len(names) != 3 || names[0] != "Bob" || names[1] != "Zed" || names[2] != "Carl" {
		t.Fatalf("together %v", b)
	}
	if mates[1].(map[string]any)["member"] != false || mates[0].(map[string]any)["member"] != true {
		t.Fatalf("members %v", mates)
	}
	pairs := b["pairs"].([]any)
	at := func(i, j int) float64 { return pairs[i].([]any)[j].(float64) }
	if at(0, 1) != 2 || at(1, 0) != 2 || at(0, 2) != 1 || at(1, 2) != 1 || at(0, 0) != 0 {
		t.Fatalf("pairs %v", pairs)
	}

	// at most 2: Carl stacked
	b = get("?most=2")
	if b["others"].(float64) != 1 || len(b["mates"].([]any)) != 3 || b["mates"].([]any)[2].(map[string]any)["runs"].(float64) != 1 {
		t.Fatalf("stacked %v", b)
	}
	admin.expect(400, "GET", "/api/v1/guild/together?most=1", nil)
	admin.expect(400, "GET", "/api/v1/guild/together?range=year", nil)

	// Carl syncs a new run with Zed: counted at once (the cached answer is not kept)
	carl.expect(200, "PUT", "/api/v1/me/data/dps_history", map[string]any{"baseRevision": 1, "data": []any{
		run("The Nest", 1_020_000, pl("Carl", true, "Gobblers"), pl("Bob", false, "Gobblers"), pl("Zed", false, "Gobblers")),
		run("Snake Pit", 7_000_000, pl("Carl", true, "Gobblers"), pl("Zed", false, "Gobblers")),
	}})
	if b = get(""); b["runs"].(float64) != 3 {
		t.Fatalf("after Carl's new run %v", b)
	}
}

// The run looks carry each guildmate's own sniffed rows of their run's boss fights.
func TestGuildLooksFights(t *testing.T) {
	e := newEnv(t, nil)
	admin := e.newAdmin()
	bob := e.newUser(admin, "Bob", "203.0.113.2")
	admin.put("profile", map[string]any{"ign": "Hoster", "guild": "Gobblers", "guildRank": 40})
	bob.put("profile", map[string]any{"ign": "Bob", "guild": "Gobblers", "guildRank": 10})
	bob.put("dungeon_visits", []any{map[string]any{"dungeon": "The Nest", "start": 5_000_000, "durationMs": 600_000}})
	bob.put("dps_history", []any{
		map[string]any{"dungeon": "Mad Lab", "start": 5_000_000, "durationMs": 600_000}, // another dungeon
		map[string]any{"dungeon": "The Nest", "start": 5_010_000, "durationMs": 590_000, "bosses": []any{
			map[string]any{"name": "Killer Bee Queen", "objectType": 1234, "fightMs": 60_000, "fightStart": 5_400_000, "players": []any{
				map[string]any{"name": "Hoster", "damage": 900, "taken": 40},
				map[string]any{"name": "Bob", "me": true, "damage": 12_345, "taken": 321, "hits": 4, "died": true},
			}},
		}},
	})
	looks := admin.expect(200, "GET", "/api/v1/guild/looks?dungeon=The%20Nest&from=5000000&to=5600000", nil).body["looks"].([]any)
	for _, l := range looks {
		m := l.(map[string]any)
		if m["source"] != "visit" {
			continue
		}
		f := m["fights"].([]any)
		if len(f) != 1 {
			t.Fatalf("fights %v", m)
		}
		x := f[0].(map[string]any)
		if x["objectType"] != float64(1234) || x["damage"] != float64(12_345) || x["taken"] != float64(321) ||
			x["hits"] != float64(4) || x["died"] != true || x["fightStart"] != float64(400_000) || x["fightMs"] != float64(60_000) {
			t.Fatalf("Bob's fight %v", x)
		}
		return
	}
	t.Fatalf("no visit look: %v", looks)
}
