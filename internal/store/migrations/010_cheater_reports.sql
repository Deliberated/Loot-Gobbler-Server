-- Players reported as cheaters: one report per reporting member and reported player (reported again, it is replaced).
-- Every member sees how often a player was reported, so the Gobbler can mark them wherever they show up.
CREATE TABLE cheater_reports (
    ign_lower TEXT    NOT NULL, -- the reported player, lower case
    ign       TEXT    NOT NULL, -- as the reporter saw it
    user_id   INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    reason    TEXT    NOT NULL,
    dungeon   TEXT    NOT NULL,
    at        INTEGER NOT NULL,
    PRIMARY KEY (ign_lower, user_id)
);
CREATE INDEX cheater_reports_by_user ON cheater_reports (user_id, at);
