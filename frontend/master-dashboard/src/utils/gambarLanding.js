import { bacaGambar, kompres, lepasGambar } from './gambarBanner';

// Gambar section Landing Page: tinggi bebas, diubah ke WebP selebar maksimal 1200 px dan di bawah 1 MB sebelum diunggah.
// Server memeriksa ulang (lebar minimal 480 px, maksimal 1 MB).
export const LEBAR_MAKS_LANDING = 1200;
export const LEBAR_MIN_LANDING = 480;

/** Ukuran hasil untuk gambar w x h: lebar dibatasi 1200 px, rasio tetap. */
export function ukuranLanding(w, h) {
  const lebar = Math.min(LEBAR_MAKS_LANDING, w);
  return { lebar, tinggi: Math.max(1, Math.round((h * lebar) / w)) };
}

/** Berkas pilihan admin menjadi { file, lebar, tinggi } siap unggah. */
export async function siapkanGambarLanding(file) {
  const img = await bacaGambar(file);
  try {
    if (img.naturalWidth < LEBAR_MIN_LANDING) throw new Error('Lebar gambar minimal 480 px.');
    const { lebar, tinggi } = ukuranLanding(img.naturalWidth, img.naturalHeight);
    const canvas = document.createElement('canvas');
    canvas.width = lebar;
    canvas.height = tinggi;
    const ctx = canvas.getContext('2d');
    ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(img, 0, 0, lebar, tinggi);
    let hasil;
    try {
      hasil = await kompres(canvas, file.name.replace(/\.[^.]+$/, '') || 'gambar');
    } catch {
      throw new Error('Gambar terlalu besar. Bagi menjadi beberapa gambar.');
    }
    return { file: hasil, lebar, tinggi };
  } finally {
    lepasGambar(img);
  }
}
