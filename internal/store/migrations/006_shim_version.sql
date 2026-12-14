-- The sulky version of the shim that runs the session's harness. After an
-- update, a daemon keeps talking to shims of older versions; NULL means a
-- shim from before this column (socket protocol 1).

ALTER TABLE session ADD COLUMN shim_version TEXT;
