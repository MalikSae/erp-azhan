import React, { useCallback, useEffect, useRef, useState } from 'react';
import { Eye, EyeOff, RefreshCw, Star } from 'lucide-react';
import Button from 'shared/ui/Button';
import Input from 'shared/ui/Input';
import Alert from 'shared/ui/Alert';
import Badge from 'shared/ui/Badge';
import Toggle from 'shared/ui/Toggle';
import LoadingSpinner from 'shared/ui/LoadingSpinner';
import { getUlasanGoogle, updateUlasanGoogle, perbaruiUlasanGoogle, sembunyikanUlasanGoogle, daftarUlasanGoogle } from '../api/ulasanGoogle';

// Ulasan Google satu brand: tautan Google Maps (ERP mengambil kode tempatnya), kunci SerpApi (tulis-saja), sakelar tampil,
// status pengambilan terakhir, dan daftar ulasan tersimpan (ikon mata = sembunyikan dari web dan app). Pengambilan berjalan
// di latar server (pertama kali bisa puluhan halaman); selama sedang_diambil, status dipantau tiap 3 detik.
const JEDA_PANTAU = 3000;
const formatWaktu = (iso) => new Date(iso).toLocaleString('id-ID', { dateStyle: 'medium', timeStyle: 'short' });
const formatRating = (r) => r.toLocaleString('id-ID', { minimumFractionDigits: 1, maximumFractionDigits: 1 });
// Pesan SerpApi bisa panjang dan memuat tautan: cukup kalimat pertama.
const kalimatPertama = (s) => s.split(/(?<=\.)\s/)[0];

const BrandUlasanGoogle = ({ brandId }) => {
  const [data, setData] = useState(null);
  const [tempat, setTempat] = useState('');
  const [aktif, setAktif] = useState(false);
  const [kunci, setKunci] = useState('');
  const [memuat, setMemuat] = useState(true);
  const [menyimpan, setMenyimpan] = useState(false);
  const [memperbarui, setMemperbarui] = useState(false);
  const [mengubah, setMengubah] = useState('');
  const [galat, setGalat] = useState('');
  const [pesan, setPesan] = useState('');
  const [daftar, setDaftar] = useState([]);
  const [totalDaftar, setTotalDaftar] = useState(0);
  const [halamanDaftar, setHalamanDaftar] = useState(1);
  const [memuatDaftar, setMemuatDaftar] = useState(false);
  const sedangSebelumnya = useRef(false);

  const muatDaftar = useCallback(async (halaman) => {
    setMemuatDaftar(true);
    try {
      const d = await daftarUlasanGoogle(brandId, halaman);
      setDaftar((lama) => (halaman === 1 ? d.ulasan : [...lama, ...d.ulasan]));
      setTotalDaftar(d.total);
      setHalamanDaftar(halaman);
    } catch (err) {
      setGalat(err?.response?.data?.error || 'Daftar ulasan gagal dimuat. Coba lagi.');
    } finally {
      setMemuatDaftar(false);
    }
  }, [brandId]);

  const terapkan = (d) => {
    setData(d);
    setTempat(d.tautan || '');
    setAktif(Boolean(d.aktif));
    setKunci('');
  };

  useEffect(() => {
    let batal = false;
    (async () => {
      try {
        const d = await getUlasanGoogle(brandId);
        if (!batal) {
          terapkan(d);
          muatDaftar(1);
        }
      } catch (err) {
        if (!batal) setGalat(err?.response?.data?.error || 'Ulasan Google gagal dimuat. Coba lagi.');
      } finally {
        if (!batal) setMemuat(false);
      }
    })();
    return () => { batal = true; };
  }, [brandId, muatDaftar]);

  // Pantau pengambilan di latar; selesai = muat ulang daftar.
  const sedang = Boolean(data?.sedang_diambil);
  useEffect(() => {
    if (sedangSebelumnya.current && !sedang) muatDaftar(1);
    sedangSebelumnya.current = sedang;
    if (!sedang) return undefined;
    const t = setInterval(async () => {
      try {
        setData(await getUlasanGoogle(brandId));
      } catch {
        // Coba lagi di putaran berikutnya.
      }
    }, JEDA_PANTAU);
    return () => clearInterval(t);
  }, [sedang, brandId, muatDaftar]);

  const simpan = async () => {
    setMenyimpan(true);
    setGalat('');
    setPesan('');
    try {
      const d = await updateUlasanGoogle(brandId, { tempat: tempat.trim(), aktif, kunci: kunci.trim() || null });
      terapkan(d);
      setPesan('Pengaturan ulasan tersimpan.');
      if (!d.sedang_diambil) muatDaftar(1);
    } catch (err) {
      setGalat(err?.response?.data?.error || 'Pengaturan ulasan gagal disimpan. Coba lagi.');
    } finally {
      setMenyimpan(false);
    }
  };

  const perbarui = async () => {
    if (memperbarui) return;
    setMemperbarui(true);
    setGalat('');
    setPesan('');
    try {
      terapkan(await perbaruiUlasanGoogle(brandId));
    } catch (err) {
      setGalat(err?.response?.data?.error || 'Ulasan gagal diperbarui. Coba lagi.');
    } finally {
      setMemperbarui(false);
    }
  };

  // Hanya data yang diganti: isian tautan, kunci, dan sakelar yang sedang diubah tidak ikut direset.
  const ubahSembunyi = async (u) => {
    if (mengubah) return;
    setMengubah(u.kunci);
    setGalat('');
    setPesan('');
    try {
      setData(await sembunyikanUlasanGoogle(brandId, u.kunci, !u.tersembunyi));
      setDaftar((lama) => lama.map((x) => (x.kunci === u.kunci ? { ...x, tersembunyi: !u.tersembunyi } : x)));
    } catch (err) {
      setGalat(err?.response?.data?.error || 'Gagal menyimpan. Coba lagi.');
    } finally {
      setMengubah('');
    }
  };

  if (memuat) return <LoadingSpinner />;
  if (!data) return galat ? <Alert variant="error">{galat}</Alert> : null;

  const bisaPerbarui = data.kunci_tersimpan && data.tempat_id;
  const galatBaru = data.galat_terakhir && (!data.diambil_at || new Date(data.galat_at) > new Date(data.diambil_at));
  const adaStatus = data.diambil_at || galatBaru || sedang;

  return (
    <div className="space-y-4">
      {galat && <Alert variant="error" onClose={() => setGalat('')}>{galat}</Alert>}
      {pesan && <Alert variant="success" onClose={() => setPesan('')}>{pesan}</Alert>}
      {!data.kunci_server_tersedia && <Alert variant="warning">Kunci server belum diatur.</Alert>}

      <div className="flex items-center justify-between gap-4">
        <div className="flex items-center gap-3">
          <Toggle id="ulasan-google-aktif" checked={aktif} onChange={(e) => { setAktif(e.target.checked); setPesan(''); }} />
          <label htmlFor="ulasan-google-aktif" className="font-body text-sm text-neutral-800">Tampilkan di web dan app</label>
        </div>
        <Badge variant={data.aktif ? 'success' : 'neutral'}>{data.aktif ? 'Aktif' : 'Nonaktif'}</Badge>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <Input
          label="Tautan Google Maps"
          name="tautan_maps"
          value={tempat}
          onChange={(e) => { setTempat(e.target.value); setPesan(''); }}
          placeholder="Tempel dari tombol Bagikan di Google Maps"
          className="!mb-0"
        />
        <Input
          label="Kunci SerpApi"
          name="serpapi_kunci"
          type="password"
          autoComplete="off"
          value={kunci}
          onChange={(e) => { setKunci(e.target.value); setPesan(''); }}
          placeholder={data.kunci_tersimpan ? `Tersimpan …${data.kunci_akhir}` : 'Tempel dari dashboard SerpApi'}
          className="!mb-0"
        />
      </div>

      {adaStatus && (
        <div className="flex items-start justify-between gap-4 rounded-xl border border-neutral-200 bg-neutral-50 px-4 py-3">
          <div className="min-w-0 space-y-0.5">
            {sedang && <p className="font-body text-sm text-neutral-800">Mengambil ulasan…</p>}
            {!sedang && data.diambil_at && (
              <p className="font-body text-sm text-neutral-800 tabular-nums">
                {data.rating != null ? `${formatRating(data.rating)} · ` : ''}{data.jumlah} ulasan · {data.jumlah_tampil} tampil
              </p>
            )}
            {!sedang && data.diambil_at && (
              <p className="font-body text-xs text-neutral-500">Diperbarui {formatWaktu(data.diambil_at)}</p>
            )}
            {!sedang && galatBaru && (
              <p className="font-body text-xs text-danger-700 break-words">Gagal diperbarui: {kalimatPertama(data.galat_terakhir)}</p>
            )}
          </div>
          {bisaPerbarui && (
            <button
              type="button"
              onClick={perbarui}
              disabled={memperbarui || sedang}
              aria-label="Perbarui ulasan"
              title="Perbarui"
              className="shrink-0 rounded-lg p-1.5 text-neutral-500 hover:bg-neutral-100 hover:text-neutral-900 disabled:opacity-50"
            >
              <RefreshCw size={16} className={memperbarui || sedang ? 'animate-spin' : ''} />
            </button>
          )}
        </div>
      )}

      {daftar.length > 0 && (
        <ul className="divide-y divide-neutral-200 rounded-xl border border-neutral-200">
          {daftar.map((u) => (
            <li key={u.kunci} className="flex items-start gap-3 px-4 py-3">
              <div className={`flex min-w-0 flex-1 items-start gap-3 ${u.tersembunyi ? 'opacity-50' : ''}`}>
                {u.foto ? (
                  <img src={u.foto} alt="" referrerPolicy="no-referrer" className="size-8 shrink-0 rounded-full bg-neutral-100 object-cover" />
                ) : (
                  <span className="flex size-8 shrink-0 items-center justify-center rounded-full bg-neutral-100 font-body text-xs font-semibold text-neutral-600">
                    {u.nama.charAt(0).toUpperCase()}
                  </span>
                )}
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                    <p className="truncate font-body text-sm font-semibold text-neutral-900">{u.nama}</p>
                    <span className="flex items-center gap-0.5 font-body text-xs text-neutral-500 tabular-nums" aria-label={`Bintang ${u.rating}`}>
                      <Star size={12} className="fill-warning-400 text-warning-400" aria-hidden="true" />{u.rating}
                    </span>
                    {u.tersembunyi && <Badge variant="neutral">Disembunyikan</Badge>}
                  </div>
                  <p className="mt-0.5 line-clamp-2 font-body text-xs text-neutral-600">{u.teks}</p>
                </div>
              </div>
              <button
                type="button"
                onClick={() => ubahSembunyi(u)}
                disabled={Boolean(mengubah)}
                aria-label={u.tersembunyi ? `Tampilkan ulasan ${u.nama}` : `Sembunyikan ulasan ${u.nama}`}
                title={u.tersembunyi ? 'Tampilkan' : 'Sembunyikan'}
                className="shrink-0 rounded-lg p-1.5 text-neutral-500 hover:bg-neutral-100 hover:text-neutral-900 disabled:opacity-50"
              >
                {u.tersembunyi ? <Eye size={16} /> : <EyeOff size={16} />}
              </button>
            </li>
          ))}
        </ul>
      )}
      {daftar.length < totalDaftar && (
        <div className="flex justify-center">
          <button
            type="button"
            onClick={() => muatDaftar(halamanDaftar + 1)}
            disabled={memuatDaftar}
            className="font-body text-sm font-medium text-neutral-900 underline underline-offset-2 decoration-neutral-300 hover:decoration-neutral-900 disabled:opacity-50"
          >
            {memuatDaftar ? 'Memuat…' : `Muat lagi (${totalDaftar - daftar.length})`}
          </button>
        </div>
      )}

      <div className="flex justify-end">
        <Button type="button" variant="secondary" onClick={simpan} isLoading={menyimpan}>Simpan</Button>
      </div>
    </div>
  );
};

export default BrandUlasanGoogle;
