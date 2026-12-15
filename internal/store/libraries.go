package store

// Library is one library root managed from the admin panel. Path is stored
// exactly as entered: it is the value stamped on series.library and
// scan_history.library, so it must never be rewritten.
type Library struct {
	ID   int64
	Path string
}

// ListLibraries returns every library in the order they were added.
func (s *Store) ListLibraries() ([]Library, error) {
	rows, err := s.db.Query(`SELECT id, path FROM libraries ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Library
	for rows.Next() {
		var l Library
		if err := rows.Scan(&l.ID, &l.Path); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// AddLibrary stores a new library root and returns it. Validation (folder
// exists, no duplicates or nesting) is the caller's.
func (s *Store) AddLibrary(path string) (Library, error) {
	res, err := s.db.Exec(`INSERT INTO libraries (path) VALUES (?)`, path)
	if err != nil {
		return Library{}, err
	}
	id, err := res.LastInsertId()
	return Library{ID: id, Path: path}, err
}

// RemoveLibrary deletes a library root and flags its present issues missing
// (in one transaction): no scanner will reach them again, and the admin
// panel's Missing files section can then clean them up. It returns the
// number of issues flagged; sql.ErrNoRows when id is unknown.
func (s *Store) RemoveLibrary(id int64) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var path string
	if err := tx.QueryRow(`SELECT path FROM libraries WHERE id = ?`, id).Scan(&path); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`DELETE FROM libraries WHERE id = ?`, id); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`
		UPDATE issues SET file_missing = 1, updated_at = datetime('now')
		WHERE file_missing = 0 AND series_id IN (SELECT id FROM series WHERE library = ?)`, path)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return int(n), tx.Commit()
}
