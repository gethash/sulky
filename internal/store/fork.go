package store

// SetSessionStop records the stop a session is in, as its log folds to.
func (s *Store) SetSessionStop(id, stop string) error {
	_, err := s.db.Exec(`UPDATE session SET stop=NULLIF(?,'') WHERE id=?`, stop, id)
	return err
}

// SetForkedFrom records the session a forked session was copied from.
func (s *Store) SetForkedFrom(id, from string) error {
	_, err := s.db.Exec(`UPDATE session SET forked_from=NULLIF(?,'') WHERE id=?`, from, id)
	return err
}
