package store

// Vistas: una por cuenta, vídeo y día (abrir el vídeo varias veces el mismo día
// cuenta una vez). No cuentan el administrador ni los colaboradores en sus vídeos.

// AddView anota que la cuenta ha abierto el vídeo ese día (AAAA-MM-DD).
func (s *Store) AddView(videoID string, userID int64, day string) {
	s.db.Exec(`INSERT OR IGNORE INTO views (video_id, user_id, day) VALUES (?, ?, ?)`, videoID, userID, day)
}

type ViewStat struct {
	VideoID string
	Views   int // total de vistas
	Recent  int // vistas desde sinceDay
	People  int // cuentas distintas que lo han visto
}

// ViewStats devuelve las vistas de cada vídeo; recientes = desde sinceDay (incluido).
func (s *Store) ViewStats(sinceDay string) (map[string]ViewStat, error) {
	rows, err := s.db.Query(`SELECT video_id, COUNT(*), SUM(CASE WHEN day >= ? THEN 1 ELSE 0 END), COUNT(DISTINCT user_id)
		FROM views GROUP BY video_id`, sinceDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]ViewStat{}
	for rows.Next() {
		var v ViewStat
		if err := rows.Scan(&v.VideoID, &v.Views, &v.Recent, &v.People); err != nil {
			return nil, err
		}
		m[v.VideoID] = v
	}
	return m, rows.Err()
}
