-- The screen a step's target and point are on, and the steps that show a
-- screenshot found by it.
ALTER TABLE steps ADD COLUMN screen_w INTEGER NOT NULL DEFAULT 0;
ALTER TABLE steps ADD COLUMN screen_h INTEGER NOT NULL DEFAULT 0;
CREATE INDEX steps_before ON steps(before_media);
CREATE INDEX steps_after ON steps(after_media);
