package store

import "time"

// Consentimientos: documentos que guardas por cada vídeo y cada persona que
// aparece en él (consentimiento firmado, documento de identidad…). Solo los ve
// el administrador.

type Consent struct {
	ID        int64
	VideoID   string
	Person    string
	Kind      string // ConsentSigned, ConsentID u ConsentOther
	File      string // nombre del archivo guardado
	OrigName  string
	Size      int64
	CreatedAt time.Time
}

const (
	ConsentSigned = "consentimiento"
	ConsentID     = "identidad"
	ConsentOther  = "otro"
)

func ValidConsentKind(k string) bool {
	return k == ConsentSigned || k == ConsentID || k == ConsentOther
}

const consentCols = `id, video_id, person, kind, file, orig_name, size, created_at`

func scanConsent(row interface{ Scan(...any) error }) (*Consent, error) {
	var c Consent
	var created int64
	if err := row.Scan(&c.ID, &c.VideoID, &c.Person, &c.Kind, &c.File, &c.OrigName, &c.Size, &created); err != nil {
		return nil, err
	}
	c.CreatedAt = fromUnix(created)
	return &c, nil
}

// AddConsent registra un documento; file se rellena con el nombre que hay que usar en disco.
func (s *Store) AddConsent(videoID, person, kind, ext, origName string, size int64) (*Consent, error) {
	file := RandomHex(12) + ext
	res, err := s.db.Exec(`INSERT INTO consents (video_id, person, kind, file, orig_name, size, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		videoID, person, kind, file, origName, size, unix(s.now()))
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetConsent(id)
}

func (s *Store) GetConsent(id int64) (*Consent, error) {
	c, err := scanConsent(s.db.QueryRow(`SELECT `+consentCols+` FROM consents WHERE id = ?`, id))
	if err != nil {
		return nil, ErrNotFound
	}
	return c, nil
}

func (s *Store) ListConsents(videoID string) ([]*Consent, error) {
	rows, err := s.db.Query(`SELECT `+consentCols+` FROM consents WHERE video_id = ? ORDER BY person, created_at`, videoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Consent
	for rows.Next() {
		c, err := scanConsent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ConsentFiles devuelve los archivos de los documentos de un vídeo (para borrarlos con él).
func (s *Store) ConsentFiles(videoID string) []string {
	cs, _ := s.ListConsents(videoID)
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.File)
	}
	return out
}

// ConsentCounts devuelve cuántos documentos tiene cada vídeo.
func (s *Store) ConsentCounts() (map[string]int, error) {
	rows, err := s.db.Query(`SELECT video_id, COUNT(*) FROM consents GROUP BY video_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		m[id] = n
	}
	return m, rows.Err()
}

func (s *Store) DeleteConsent(id int64) error {
	return s.execOne(`DELETE FROM consents WHERE id = ?`, id)
}
