-- The policy rule that decided an approval (decided_by = 'policy'): its
-- index at the time and a hash of its text, so the count of decisions per
-- rule (policy.list) survives moving rules around.

ALTER TABLE approval ADD COLUMN rule INTEGER;
ALTER TABLE approval ADD COLUMN rule_hash TEXT;
CREATE INDEX approval_rule ON approval(rule_hash, decided_at) WHERE rule_hash IS NOT NULL;
