package agen

import (
	"context"
	"testing"

	"erp-azhan/api/internal/testdb"
)

// Komisi per paket portal agen membawa komisi langsung dan komisi pelunasan efektif (ADR 0008).
func TestKomisiPaketAgenLangsungDanPelunasan(t *testing.T) {
	_, tx := testdb.Tx(t)
	ctx := context.Background()
	sched, brand := testdb.Schedule(t, tx, testdb.ScheduleOpts{
		KomisiLangsung: rp(1_000_000), KomisiPelunasan: rp(500_000), BonusPembinaan: rp(150_000), BerangkatTanggal: "2099-01-01",
	})
	testdb.Exec(t, tx, `UPDATE schedules SET status='published' WHERE id=?`, sched)
	nuh := testdb.NewAkun(t, tx, brand, testdb.AkunOpts{Nama: "Nuh", StatusAgen: "aktif"})

	items, err := komisiPaketAgen(ctx, tx, nuh)
	must(t, "komisi paket", err)
	for _, k := range items {
		if k.ScheduleID == sched {
			if k.KomisiLangsung != 1_000_000 || k.KomisiPelunasan != 500_000 {
				t.Fatalf("komisi paket = %+v, mau langsung 1000000 dan pelunasan 500000", k)
			}
			return
		}
	}
	t.Fatalf("jadwal %d tidak ada di komisi paket: %+v", sched, items)
}
