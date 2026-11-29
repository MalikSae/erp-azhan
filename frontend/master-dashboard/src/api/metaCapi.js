import client from './client';

// Meta Conversions API per brand (spek SPEK-META-CAPI-2026-11-28). Kode akses tulis-saja: tidak pernah dikembalikan server.
export async function getMetaCapi(brandId) {
  const response = await client.get(`/api/admin/brands/${brandId}/meta-capi`);
  return response.data;
}

export async function updateMetaCapi(brandId, payload) {
  const response = await client.put(`/api/admin/brands/${brandId}/meta-capi`, payload);
  return response.data;
}

export async function ujiMetaCapi(brandId, testEventCode) {
  const response = await client.post(`/api/admin/brands/${brandId}/meta-capi/uji`, { test_event_code: testEventCode });
  return response.data;
}
