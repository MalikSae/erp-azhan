import client from './client';

// Ulasan Google per brand lewat SerpApi (spek SPEK-ULASAN-GOOGLE-2026-12-05). Kunci tulis-saja: tidak pernah dikembalikan server.
export async function getUlasanGoogle(brandId) {
  const response = await client.get(`/api/admin/brands/${brandId}/ulasan-google`);
  return response.data;
}

export async function updateUlasanGoogle(brandId, payload) {
  const response = await client.put(`/api/admin/brands/${brandId}/ulasan-google`, payload);
  return response.data;
}

export async function perbaruiUlasanGoogle(brandId) {
  const response = await client.post(`/api/admin/brands/${brandId}/ulasan-google/perbarui`);
  return response.data;
}

// Sembunyikan (sembunyi=true) atau tampilkan lagi satu ulasan di web dan app.
export async function sembunyikanUlasanGoogle(brandId, kunci, sembunyi) {
  const response = await client.put(`/api/admin/brands/${brandId}/ulasan-google/sembunyi`, { kunci, sembunyi });
  return response.data;
}

// Semua ulasan tersimpan beserta status sembunyi, 20 per halaman, terbaru dulu.
export async function daftarUlasanGoogle(brandId, halaman = 1) {
  const response = await client.get(`/api/admin/brands/${brandId}/ulasan-google/ulasan`, { params: { halaman } });
  return response.data;
}
