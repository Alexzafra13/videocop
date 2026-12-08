package store

import "time"

// Dinero: cobros de suscripciones (payments) y pagos a colaboradores (payouts).
// Las ventas sueltas están en purchases.

type Payment struct {
	ID          int64
	UserID      int64 // 0 si la cuenta ya no existe
	Username    string
	Months      int
	AmountCents int
	Note        string
	CreatedAt   time.Time
}

// AddPayment anota un cobro de suscripción.
func (s *Store) AddPayment(userID int64, username string, months, amountCents int, note string) error {
	var uid any
	if userID > 0 {
		uid = userID
	}
	_, err := s.db.Exec(`INSERT INTO payments (user_id, username, months, amount_cents, note, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		uid, username, months, amountCents, note, unix(s.now()))
	return err
}

// ListPayments devuelve todos los cobros, los más recientes primero.
func (s *Store) ListPayments() ([]Payment, error) {
	rows, err := s.db.Query(`SELECT id, COALESCE(user_id, 0), username, months, amount_cents, note, created_at FROM payments ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Payment
	for rows.Next() {
		var p Payment
		var created int64
		if err := rows.Scan(&p.ID, &p.UserID, &p.Username, &p.Months, &p.AmountCents, &p.Note, &created); err != nil {
			return nil, err
		}
		p.CreatedAt = fromUnix(created)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) DeletePayment(id int64) error {
	return s.execOne(`DELETE FROM payments WHERE id = ?`, id)
}

// AllSales devuelve todas las compras sueltas con el título del vídeo.
func (s *Store) AllSales() ([]Sale, error) {
	rows, err := s.db.Query(`SELECT p.video_id, v.title, u.username, CASE WHEN p.price_cents > 0 THEN p.price_cents ELSE v.price_cents END, p.created_at
		FROM purchases p JOIN users u ON u.id = p.user_id JOIN videos v ON v.id = p.video_id ORDER BY p.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Sale
	for rows.Next() {
		var sl Sale
		var created int64
		if err := rows.Scan(&sl.VideoID, &sl.Title, &sl.Username, &sl.PriceCents, &created); err != nil {
			return nil, err
		}
		sl.CreatedAt = fromUnix(created)
		out = append(out, sl)
	}
	return out, rows.Err()
}

// ---------- pagos a colaboradores ----------

type Payout struct {
	ID          int64
	UserID      int64
	AmountCents int
	Note        string
	CreatedAt   time.Time
}

func (s *Store) AddPayout(userID int64, amountCents int, note string) error {
	_, err := s.db.Exec(`INSERT INTO payouts (user_id, amount_cents, note, created_at) VALUES (?, ?, ?, ?)`,
		userID, amountCents, note, unix(s.now()))
	return err
}

// Payouts devuelve los pagos a colaboradores (de uno si userID > 0), los más recientes primero.
func (s *Store) Payouts(userID int64) ([]Payout, error) {
	q := `SELECT id, user_id, amount_cents, note, created_at FROM payouts`
	var args []any
	if userID > 0 {
		q += ` WHERE user_id = ?`
		args = append(args, userID)
	}
	rows, err := s.db.Query(q+` ORDER BY created_at DESC, id DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Payout
	for rows.Next() {
		var p Payout
		var created int64
		if err := rows.Scan(&p.ID, &p.UserID, &p.AmountCents, &p.Note, &created); err != nil {
			return nil, err
		}
		p.CreatedAt = fromUnix(created)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) GetPayout(id int64) (*Payout, error) {
	var p Payout
	var created int64
	err := s.db.QueryRow(`SELECT id, user_id, amount_cents, note, created_at FROM payouts WHERE id = ?`, id).
		Scan(&p.ID, &p.UserID, &p.AmountCents, &p.Note, &created)
	if err != nil {
		return nil, ErrNotFound
	}
	p.CreatedAt = fromUnix(created)
	return &p, nil
}

func (s *Store) DeletePayout(id int64) error {
	return s.execOne(`DELETE FROM payouts WHERE id = ?`, id)
}
