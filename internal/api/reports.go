package api

import (
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Deliberated/Loot-Gobbler-Server/internal/store"
)

// Cheater reports. A member reports a player they saw cheating (with why, and where); every member's Gobbler then
// marks that player wherever they show up, with how many members reported them. Who reported is not shown, except
// to moderators, who can clear a player's reports. A member reports a player once (again, it replaces their report)
// and can take it back.

const (
	maxReportReason  = 300
	maxReportDungeon = 60
	maxReportsPerDay = 30 // new or renewed reports per member in 24 hours
)

// a game name: letters only, up to 10 (allowing a little more, should the game ever)
var reportIGN = regexp.MustCompile(`^[A-Za-z]{1,20}$`)

type reportBody struct {
	IGN     string `json:"ign"`
	Reason  string `json:"reason"`
	Dungeon string `json:"dungeon"`
}

type reportNote struct {
	Reason  string `json:"reason"`
	Dungeon string `json:"dungeon"`
	At      int64  `json:"at"`
	By      string `json:"by,omitempty"` // moderators only
}

type reportedPlayer struct {
	IGN   string       `json:"ign"`
	Count int          `json:"count"`
	Last  int64        `json:"last"`
	Mine  bool         `json:"mine"`
	Notes []reportNote `json:"notes"`
}

// postReport reports a player as a cheater.
func (s *Server) postReport(w http.ResponseWriter, r *http.Request) error {
	user, err := s.require(r, store.RoleUser)
	if err != nil {
		return err
	}
	var b reportBody
	if err := decodeJSON(w, r, 8<<10, &b, false); err != nil {
		return err
	}
	ign := strings.TrimSpace(b.IGN)
	reason := strings.TrimSpace(b.Reason)
	dungeon := strings.TrimSpace(b.Dungeon)
	switch {
	case !reportIGN.MatchString(ign):
		return errBadRequest("Not a player's name")
	case strings.EqualFold(ign, user.IGN):
		return errBadRequest("You cannot report yourself")
	case len([]rune(reason)) > maxReportReason:
		return errBadRequest("The reason can be at most 300 characters")
	case len([]rune(dungeon)) > maxReportDungeon:
		return errBadRequest("The dungeon name is too long")
	}
	now := s.nowMs()
	ctx := r.Context()
	err = s.store.Tx(ctx, func(q store.Querier) error {
		n, err := store.CheaterReportsSince(ctx, q, user.ID, now-(24*time.Hour).Milliseconds())
		if err != nil {
			return err
		}
		if n >= maxReportsPerDay {
			return &apiError{Status: http.StatusTooManyRequests, Code: "too_many_reports",
				Message: "You reported 30 players in the last 24 hours. Try again later.", RetryAfter: 3600}
		}
		return store.ReportCheater(ctx, q, store.CheaterReport{IGN: ign, By: user.ID, Reason: reason, Dungeon: dungeon, At: now})
	})
	if err != nil {
		return err
	}
	return s.writeReports(w, r, user)
}

// deleteReport takes the member's own report of a player back.
func (s *Server) deleteReport(w http.ResponseWriter, r *http.Request) error {
	user, err := s.require(r, store.RoleUser)
	if err != nil {
		return err
	}
	ok, err := store.WithdrawCheaterReport(r.Context(), s.store.DB(), r.PathValue("ign"), user.ID)
	if err != nil {
		return err
	}
	if !ok {
		return errNotFound("You have not reported this player")
	}
	return s.writeReports(w, r, user)
}

// clearReports removes every report of a player (moderators).
func (s *Server) clearReports(w http.ResponseWriter, r *http.Request) error {
	user, err := s.require(r, store.RoleModerator)
	if err != nil {
		return err
	}
	n, err := store.ClearCheaterReports(r.Context(), s.store.DB(), r.PathValue("ign"))
	if err != nil {
		return err
	}
	if n == 0 {
		return errNotFound("Nobody reported this player")
	}
	s.log.Info("cheater reports cleared", "player", r.PathValue("ign"), "reports", n, "by", user.IGN)
	return s.writeReports(w, r, user)
}

func (s *Server) getReports(w http.ResponseWriter, r *http.Request) error {
	user, err := s.require(r, store.RoleUser)
	if err != nil {
		return err
	}
	return s.writeReports(w, r, user)
}

// writeReports answers with every reported player, most reported first.
func (s *Server) writeReports(w http.ResponseWriter, r *http.Request, user *store.User) error {
	all, err := store.CheaterReports(r.Context(), s.store.DB())
	if err != nil {
		return err
	}
	moderator := user.Role.Rank() >= store.RoleModerator.Rank()
	out := []reportedPlayer{}
	for _, x := range all {
		if len(out) == 0 || !strings.EqualFold(out[len(out)-1].IGN, x.IGN) {
			out = append(out, reportedPlayer{IGN: x.IGN, Last: x.At, Notes: []reportNote{}}) // newest first: its spelling
		}
		p := &out[len(out)-1]
		p.Count++
		p.Mine = p.Mine || x.By == user.ID
		note := reportNote{Reason: x.Reason, Dungeon: x.Dungeon, At: x.At}
		if moderator {
			note.By = x.ByIGN
		}
		p.Notes = append(p.Notes, note)
	}
	sortReported(out)
	writeJSON(w, http.StatusOK, map[string]any{"reports": out})
	return nil
}

func sortReported(out []reportedPlayer) {
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && (out[j].Count > out[j-1].Count || out[j].Count == out[j-1].Count && out[j].Last > out[j-1].Last); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
}
