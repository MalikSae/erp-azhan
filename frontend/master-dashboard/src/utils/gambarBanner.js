// Gambar terpotong untuk Banner Promosi (1200 × 600, 2:1) dan Layanan (1200 × 900, 4:3), di bawah 1 MB.
// Server memeriksa ulang. Fungsi yang menerima `ukuran` memakai ukuran banner bila tidak diisi.

export const LEBAR = 1200;
export const TINGGI = 600;
export const UKURAN_BANNER = { lebar: LEBAR, tinggi: TINGGI };
export const UKURAN_LAYANAN = { lebar: 1200, tinggi: 900 };
const MAKS_BYTE = 1024 * 1024;

/** Memuat gambar dari berkas. URL sementara (img.src) tetap hidup untuk pratinjau pemotong; lepas dengan lepasGambar. */
export function bacaGambar(file) {
  return new Promise((resolve, reject) => {
    const img = new Image();
    const url = URL.createObjectURL(file);
    img.onload = () => resolve(img);
    img.onerror = () => {
      URL.revokeObjectURL(url);
      reject(new Error('Gambar harus JPG, PNG, atau WebP'));
    };
    img.src = url;
  });
}

export const lepasGambar = (img) => img?.src?.startsWith('blob:') && URL.revokeObjectURL(img.src);

/** Gambar sudah tepat serasio `ukuran` dan cukup lebar: tidak perlu dipotong. */
export const pasRasio = (img, ukuran = UKURAN_BANNER) =>
  img.naturalWidth * ukuran.tinggi === img.naturalHeight * ukuran.lebar && img.naturalWidth >= ukuran.lebar;

/** Gambar cukup besar untuk dipotong menjadi `ukuran`. */
export const cukupBesarUntuk = (img, ukuran = UKURAN_BANNER) => img.naturalWidth >= ukuran.lebar && img.naturalHeight >= ukuran.tinggi;

/** Gambar sudah tepat 2:1 dan cukup lebar: tidak perlu dipotong. */
export const pas21 = (img) => pasRasio(img, UKURAN_BANNER);

/** Gambar cukup besar untuk dipotong menjadi 1200 × 600. */
export const cukupBesar = (img) => cukupBesarUntuk(img, UKURAN_BANNER);

const keBlob = (canvas, tipe, mutu) => new Promise((resolve) => canvas.toBlob(resolve, tipe, mutu));

// Kompres kanvas ke WebP (mutu turun bertahap) sampai di bawah 1 MB; JPEG bila browser tanpa encoder WebP.
export async function kompres(canvas, namaDasar) {
  for (const mutu of [0.92, 0.85, 0.75, 0.65, 0.5]) {
    const blob = await keBlob(canvas, 'image/webp', mutu);
    if (blob && blob.type === 'image/webp' && blob.size <= MAKS_BYTE) return new File([blob], `${namaDasar}.webp`, { type: 'image/webp' });
  }
  for (const mutu of [0.9, 0.8, 0.7, 0.6]) {
    const blob = await keBlob(canvas, 'image/jpeg', mutu);
    if (blob && blob.size <= MAKS_BYTE) return new File([blob], `${namaDasar}.jpg`, { type: 'image/jpeg' });
  }
  throw new Error('Ukuran gambar maksimal 1 MB');
}

/**
 * Potong area { x, y, w } (koordinat gambar asli; tinggi mengikuti rasio `ukuran`) menjadi `ukuran` lalu kompres.
 * Tanpa area: seluruh gambar (dipakai untuk gambar yang sudah serasio).
 */
export async function potongGambar(img, namaFile, area, ukuran = UKURAN_BANNER) {
  const { x = 0, y = 0, w = img.naturalWidth } = area || {};
  const canvas = document.createElement('canvas');
  canvas.width = ukuran.lebar;
  canvas.height = ukuran.tinggi;
  const ctx = canvas.getContext('2d');
  ctx.imageSmoothingQuality = 'high';
  ctx.drawImage(img, x, y, w, (w * ukuran.tinggi) / ukuran.lebar, 0, 0, ukuran.lebar, ukuran.tinggi);
  return kompres(canvas, namaFile.replace(/\.[^.]+$/, '') || 'gambar');
}

/** Gambar serasio yang sudah selebar `ukuran` dan di bawah 1 MB diunggah apa adanya; selebihnya dikecilkan dan dikompres. */
export async function siapkanGambarPas(file, img, ukuran = UKURAN_BANNER) {
  if (img.naturalWidth === ukuran.lebar && file.size <= MAKS_BYTE) return file;
  return potongGambar(img, file.name, undefined, ukuran);
}

export const siapkanGambar21 = (file, img) => siapkanGambarPas(file, img, UKURAN_BANNER);
