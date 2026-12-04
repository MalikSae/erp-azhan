// DP minimal dan komisi agen yang berlaku untuk paket (migrasi 170): nilai kategori paket bila diisi, selain
// itu bawaan brand. Paket tanpa kategori ikut brand. Komisi brand 0 berarti brand tidak memberi komisi.
// Sama dengan rumus ERP: COALESCE(kategori, brand).

// Nilai awal tahap bayar brand baru, sama dengan ERP (shared.DPAwal dst., ADR 0008).
export const TAHAP_AWAL = { dp: 1500000, bookingSeat: 5000000, batasBookingSeat: 60, batasPelunasan: 30 };

const terisi = (v) =>
 v !== null && v !== undefined && v !== '';

const pilih = (nilaiKategori, nilaiBrand) => (terisi(nilaiKategori)
  ? { nilai: Number(nilaiKategori), dariKategori: true }
  : { nilai: Number(nilaiBrand) || 0, dariKategori: false });

// kategori: { name, minimal_dp, nominal_komisi_langsung, nominal_bonus_pembinaan } atau null.
// brand: { minimal_dp, ujroh_closing, ujroh_pembinaan } dari /brands/options.
export const ketentuanBerlaku = (kategori, brand) => ({
  dp: pilih(kategori?.minimal_dp, brand?.minimal_dp),
  komisi: pilih(kategori?.nominal_komisi_langsung, brand?.ujroh_closing),
  bonus: pilih(kategori?.nominal_bonus_pembinaan, brand?.ujroh_pembinaan),
  namaKategori: kategori?.name || '',
});

const rupiah = (v) => `Rp ${Math.round(v).toLocaleString('id-ID')}`;
const nominalKomisi = (x) => (x.nilai > 0 ? rupiah(x.nilai) : 'tidak ada');

// Satu baris: "DP Rp 5.000.000 · Komisi agen Rp 500.000 · Bonus upline Rp 100.000 · dari kategori Reguler".
export const teksKetentuan = (k) => {
  const dariKategori = [k.dp, k.komisi, k.bonus].map((x) => x.dariKategori);
  let sumber = 'bawaan brand';
  if (dariKategori.every(Boolean)) sumber = `dari kategori ${k.namaKategori}`;
  else if (dariKategori.some(Boolean)) sumber = `kategori ${k.namaKategori} dan bawaan brand`;
  return `DP ${rupiah(k.dp.nilai)} · Komisi agen ${nominalKomisi(k.komisi)} · Bonus upline ${nominalKomisi(k.bonus)} · ${sumber}`;
};
