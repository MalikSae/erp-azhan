import client from './client';

// Layanan (produk selain paket umroh) dan pesanannya. Spek: docs/spek/SPEK-LAYANAN-2026-12-05.md.

const brandParam = (brandId) => (brandId ? { brand_id: brandId } : {});

export async function listLayanan(brandId) {
  const response = await client.get('/api/admin/layanan', { params: brandParam(brandId) });
  return response.data || [];
}

export async function getLayanan(id) {
  const response = await client.get(`/api/admin/layanan/${id}`);
  return response.data;
}

export async function createLayanan(payload) {
  const response = await client.post('/api/admin/layanan', payload);
  return response.data;
}

export async function updateLayanan(id, payload) {
  const response = await client.put(`/api/admin/layanan/${id}`, payload);
  return response.data;
}

export async function deleteLayanan(id) {
  await client.delete(`/api/admin/layanan/${id}`);
}

export async function listPesananLayanan(brandId) {
  const response = await client.get('/api/admin/pesanan-layanan', { params: brandParam(brandId) });
  return response.data || [];
}

export async function getPesananLayanan(id) {
  const response = await client.get(`/api/admin/pesanan-layanan/${id}`);
  return response.data;
}

export async function createPesananLayanan(payload) {
  const response = await client.post('/api/admin/pesanan-layanan', payload);
  return response.data;
}

export async function cariAkunPembeli(brandId, q) {
  const response = await client.get('/api/admin/pesanan-layanan/akun', { params: { ...brandParam(brandId), q } });
  return response.data || [];
}

export async function verifikasiPesananLayanan(id, terima, alasan) {
  const response = await client.put(`/api/admin/pesanan-layanan/${id}/verifikasi`, { terima, alasan });
  return response.data;
}

export async function catatBayarPesananLayanan(id, buktiUrl) {
  const response = await client.put(`/api/admin/pesanan-layanan/${id}/bayar`, { bukti_url: buktiUrl || null });
  return response.data;
}

export async function selesaikanPesananLayanan(id, hasilJenis, hasilUrl) {
  const response = await client.put(`/api/admin/pesanan-layanan/${id}/selesai`, { hasil_jenis: hasilJenis, hasil_url: hasilUrl });
  return response.data;
}

export async function batalPesananLayanan(id, alasan) {
  const response = await client.put(`/api/admin/pesanan-layanan/${id}/batal`, { alasan });
  return response.data;
}

export async function ubahCatatanPesananLayanan(id, catatan) {
  const response = await client.put(`/api/admin/pesanan-layanan/${id}/catatan`, { catatan });
  return response.data;
}

export const STATUS_PESANAN = {
  menunggu_pembayaran: { label: 'Menunggu pembayaran', variant: 'warning' },
  diproses: { label: 'Diproses', variant: 'info' },
  selesai: { label: 'Selesai', variant: 'success' },
  batal: { label: 'Batal', variant: 'danger' },
};

export const TAB_STATUS_PESANAN = [
  { id: '', label: 'Semua' },
  ...Object.entries(STATUS_PESANAN).map(([id, s]) => ({ id, label: s.label })),
];

/** Layanan bisa dipesan: Published/Unlisted (bukan Draft) dan stok masih ada. ERP menolak yang lain. */
export const bisaDipesan = (l) => l.status === 'tayang' && (l.stok === null || l.stok > 0);
export const pesananMenunggu = (p) => p?.status === 'menunggu_pembayaran';
export const pesananDiproses = (p) => p?.status === 'diproses';
export const pesananSelesai = (p) => p?.status === 'selesai';
export const pesananBatal = (p) => p?.status === 'batal';
/** Pesanan belum berakhir: masih bisa dibatalkan admin dan catatannya diubah. */
export const pesananBerjalan = (p) => pesananMenunggu(p) || pesananDiproses(p);
