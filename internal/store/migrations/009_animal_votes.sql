-- The guild's votes for the animal pulling its loot caravan: one per member and vote period (half a season, by its
-- start), the latest counting. The winner of a period pulls the caravan during the next.
CREATE TABLE animal_votes (
    guild   TEXT    NOT NULL, -- lower case
    period  INTEGER NOT NULL, -- the vote period's start (epoch ms; 0 for the first known season's)
    user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    animal  INTEGER NOT NULL, -- 0 ox, 1 horse, 2 llama, 3 camel
    at      INTEGER NOT NULL,
    PRIMARY KEY (guild, period, user_id)
);
