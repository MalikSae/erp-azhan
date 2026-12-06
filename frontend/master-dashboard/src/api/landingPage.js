import client from './client';

// Landing Page per brand. Spek: docs/spek/SPEK-LANDING-PAGE-2026-12-06.md.

const brandParam = (brandId) => (brandId ? { brand_id: brandId } : {});

export async function listLandingPage(brandId) {
  const response = await client.get('/api/admin/landing-page', { params: brandParam(brandId) });
  return response.data || [];
}

export async function getLandingPage(id) {
  const response = await client.get(`/api/admin/landing-page/${id}`);
  return response.data;
}

export async function createLandingPage(payload) {
  const response = await client.post('/api/admin/landing-page', payload);
  return response.data;
}

export async function updateLandingPage(id, payload) {
  const response = await client.put(`/api/admin/landing-page/${id}`, payload);
  return response.data;
}

export async function deleteLandingPage(id) {
  await client.delete(`/api/admin/landing-page/${id}`);
}

export async function cariAgenLandingPage(brandId, q) {
  const response = await client.get('/api/admin/landing-page/agen', { params: { ...brandParam(brandId), q } });
  return response.data || [];
}

export const KATEGORI_REKRUTMEN = 'rekrutmen_agen';

export const KATEGORI_LANDING = [
  { value: 'promo', label: 'Promo' },
  { value: KATEGORI_REKRUTMEN, label: 'Rekrutmen Agen' },
  { value: 'info', label: 'Info' },
  { value: 'umum', label: 'Umum' },
];

export const labelKategori = (v) => KATEGORI_LANDING.find((k) => k.value === v)?.label || v;
