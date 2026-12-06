package agen

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"

	"erp-azhan/api/internal/identity"
	"erp-azhan/api/internal/shared"
)

// Data diri agen (NIK, jenis kelamin, tanggal lahir) boleh kosong saat mengajukan supaya form daftar singkat.
// Agen melengkapinya sendiri lewat PUT /api/portal/agen/data-diri; pencairan komisi menunggu data lengkap.

// DataDiriRequest: isian Lengkapi data diri. NIK diabaikan bila sudah tercatat sama atau akun tertaut ke jamaah.
type DataDiriRequest struct {
	NIK          string `json:"nik"`
	JenisKelamin string `json:"jenis_kelamin"`
	TanggalLahir string `json:"tanggal_lahir"`
}

func lengkap(nik string, jk, tl *string) bool {
	return nikAgenPattern.MatchString(nik) && jk != nil && *jk != "" && tl != nil && *tl != ""
}

// dataDiriLengkap: NIK agen, jenis kelamin, dan tanggal lahir akun sudah tercatat.
func dataDiriLengkap(ctx context.Context, q querier, akunID int64) (bool, error) {
	var nik, jk, tl sql.NullString
	err := q.QueryRowContext(ctx, `SELECT nik_agen, jenis_kelamin, DATE_FORMAT(tanggal_lahir, '%Y-%m-%d')
		FROM customer_accounts WHERE id = ?`, akunID).Scan(&nik, &jk, &tl)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("agen.dataDiriLengkap: %w", err)
	}
	return lengkap(nik.String, &jk.String, &tl.String), nil
}

// isiDataDiriTx menyimpan data diri akun yang sedang mengajukan atau sudah agen. NIK hanya diisi sekali (sesudahnya
// lewat admin) dan diperiksa sama seperti saat mengajukan; akun tertaut memakai NIK jamaahnya.
func isiDataDiriTx(ctx context.Context, tx *sql.Tx, akunID int64, req DataDiriRequest) error {
	var status string
	var brandID int64
	var lama sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT status_agen, brand_id, nik_agen FROM customer_accounts WHERE id = ? FOR UPDATE`, akunID).
		Scan(&status, &brandID, &lama)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("agen.IsiDataDiri baca akun: %w", err)
	}
	if status == StatusAgenTidakAktif {
		return ErrTidakAdaPengajuan
	}
	nik := lama.String
	if nik == "" {
		if nik, err = nikAgenPengajuan(ctx, tx, akunID, brandID, req.NIK); err != nil {
			return err
		}
		if nik == "" {
			return ErrNIKAgenTidakValid
		}
	} else if req.NIK != "" && req.NIK != nik {
		return ErrNIKSudahTercatat
	}
	if _, err := tx.ExecContext(ctx, `UPDATE customer_accounts SET nik_agen = ?, jenis_kelamin = ?, tanggal_lahir = ? WHERE id = ?`,
		nik, req.JenisKelamin, req.TanggalLahir, akunID); err != nil {
		var me *mysql.MySQLError
		if errors.As(err, &me) && me.Number == 1062 {
			return ErrNIKAgenTidakBisaDipakai
		}
		return fmt.Errorf("agen.IsiDataDiri simpan: %w", err)
	}
	return nil
}

func (r *Repository) IsiDataDiri(ctx context.Context, akunID int64, req DataDiriRequest) error {
	return r.withTx(ctx, func(tx *sql.Tx) error { return isiDataDiriTx(ctx, tx, akunID, req) })
}

// IsiDataDiri PUT /api/portal/agen/data-diri {nik, jenis_kelamin, tanggal_lahir}; balasan sama dengan GET status.
func (h *Handler) IsiDataDiri(w http.ResponseWriter, r *http.Request) {
	var req DataDiriRequest
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		shared.WriteError(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	req.NIK = strings.TrimSpace(req.NIK)
	if req.NIK != "" && !nikAgenPattern.MatchString(req.NIK) {
		shared.WriteError(w, http.StatusBadRequest, ErrNIKAgenTidakValid.Error())
		return
	}
	if msg := validasiBiodata(&req.JenisKelamin, &req.TanggalLahir, time.Now(), true); msg != "" {
		shared.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	akunID := identity.GetCustomerAccountID(r.Context())
	// Batas percobaan NIK bentrok sama dengan pengajuan.
	kunciAkun, kunciIP := strconv.FormatInt(akunID, 10), shared.ClientIP(r)
	if !h.nikGagalAkun.Take(kunciAkun) {
		shared.WriteError(w, http.StatusTooManyRequests, "Terlalu banyak percobaan. Coba lagi besok.")
		return
	}
	if !h.nikGagalIP.Take(kunciIP) {
		h.nikGagalAkun.Refund(kunciAkun)
		shared.WriteError(w, http.StatusTooManyRequests, "Terlalu banyak percobaan. Coba lagi besok.")
		return
	}
	err := h.repo.IsiDataDiri(r.Context(), akunID, req)
	if !errors.Is(err, ErrNIKAgenTidakBisaDipakai) {
		h.nikGagalAkun.Refund(kunciAkun)
		h.nikGagalIP.Refund(kunciIP)
	}
	if err != nil {
		handleError(w, err)
		return
	}
	h.GetStatus(w, r)
}
