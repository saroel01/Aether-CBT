-- How difficult a question turned out for the participants: easy, medium or hard. Empty when
-- that cannot be said, guess when it can be answered by guessing.
ALTER TABLE tryout_question ADD COLUMN band TEXT NOT NULL DEFAULT '' CHECK(band IN ('','guess','easy','medium','hard'));
