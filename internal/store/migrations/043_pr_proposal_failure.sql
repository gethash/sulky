-- Why opening an agent's proposed pull request failed (a push origin
-- refused, no forge token, ...), kept on the proposal so every client shows
-- it in the inbox entry: failure is the msg.Message as JSON, failure_text its
-- English text, failed_at when. sent_back_at: when the person sent the
-- failure back to the agent (inbox.send_back). A new proposal clears all four.

ALTER TABLE pr_proposal ADD COLUMN failure TEXT;
ALTER TABLE pr_proposal ADD COLUMN failure_text TEXT NOT NULL DEFAULT '';
ALTER TABLE pr_proposal ADD COLUMN failed_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE pr_proposal ADD COLUMN sent_back_at INTEGER NOT NULL DEFAULT 0;
