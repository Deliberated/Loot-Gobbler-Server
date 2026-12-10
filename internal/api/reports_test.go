package api

import (
	"testing"
	"time"
)

// Members report cheaters; everyone sees how often a player was reported (not by whom, except moderators); a report
// is replaced when made again, can be taken back, and moderators can clear a player's reports.
func TestCheaterReports(t *testing.T) {
	e := newEnv(t, nil)
	admin := e.newAdmin()
	bob := e.newUser(admin, "Bob", "203.0.113.2")
	amy := e.newUser(admin, "Amy", "203.0.113.3")
	clock := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	e.srv.now = func() time.Time { clock = clock.Add(time.Second); return clock }

	reports := func(c *client) []any {
		t.Helper()
		return c.expect(200, "GET", "/api/v1/reports", nil).body["reports"].([]any)
	}
	if n := len(reports(bob)); n != 0 {
		t.Fatalf("%d reports at the start", n)
	}
	bob.expect(400, "POST", "/api/v1/reports", map[string]any{"ign": "Bob", "reason": "me"})
	bob.expect(400, "POST", "/api/v1/reports", map[string]any{"ign": "No Such", "reason": ""})
	bob.expect(200, "POST", "/api/v1/reports", map[string]any{"ign": "Sneaky", "reason": "no damage taken", "dungeon": "Lost Halls"})
	bob.expect(200, "POST", "/api/v1/reports", map[string]any{"ign": "Sneaky", "reason": "again", "dungeon": "Shatters"})
	amy.expect(200, "POST", "/api/v1/reports", map[string]any{"ign": "sneaky", "reason": "", "dungeon": "Nest"})
	amy.expect(200, "POST", "/api/v1/reports", map[string]any{"ign": "Other", "reason": "", "dungeon": ""})

	list := reports(bob)
	first := list[0].(map[string]any)
	if len(list) != 2 || first["ign"] != "sneaky" || first["count"].(float64) != 2 || first["mine"] != true {
		t.Fatalf("reports %v", list)
	}
	notes := first["notes"].([]any)
	if n := notes[1].(map[string]any); n["reason"] != "again" || n["dungeon"] != "Shatters" || n["by"] != nil {
		t.Fatalf("Bob's note %v (replaced, without who)", n)
	}
	if n := reports(admin)[0].(map[string]any)["notes"].([]any)[0].(map[string]any); n["by"] != "Amy" {
		t.Fatalf("moderators see who reported: %v", n)
	}
	if reports(amy)[1].(map[string]any)["mine"] != true {
		t.Fatal("Amy's own report of Other")
	}

	// taken back, then cleared
	bob.expect(200, "DELETE", "/api/v1/reports/Sneaky", nil)
	bob.expect(404, "DELETE", "/api/v1/reports/Sneaky", nil)
	if c := reports(bob)[0].(map[string]any); c["count"].(float64) != 1 || c["mine"] != false {
		t.Fatalf("after taking it back %v", c)
	}
	bob.expect(403, "DELETE", "/api/v1/admin/reports/Other", nil)
	admin.expect(200, "DELETE", "/api/v1/admin/reports/Other", nil)
	if n := len(reports(bob)); n != 1 {
		t.Fatalf("%d reported players after clearing, want 1", n)
	}
}
