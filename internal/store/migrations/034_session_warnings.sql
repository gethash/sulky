-- Start warnings projected from the session log, including earlier epochs.
ALTER TABLE session ADD COLUMN warnings TEXT;
