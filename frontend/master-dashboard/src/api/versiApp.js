import client from './client';

// Versi minimum app mobile per brand: app di bawah versi ini menampilkan layar Perbarui App.
export async function getVersiApp(brandId) {
  const response = await client.get(`/api/admin/brands/${brandId}/versi-app`);
  return response.data;
}

export async function updateVersiApp(brandId, payload) {
  const response = await client.put(`/api/admin/brands/${brandId}/versi-app`, payload);
  return response.data;
}
