import React, { useEffect, useState } from 'react';
import Button from 'shared/ui/Button';
import Input from 'shared/ui/Input';
import Alert from 'shared/ui/Alert';
import Badge from 'shared/ui/Badge';
import Toggle from 'shared/ui/Toggle';
import TextButton from 'shared/ui/TextButton';
import LoadingSpinner from 'shared/ui/LoadingSpinner';
import { getMetaCapi, updateMetaCapi, ujiMetaCapi } from '../api/metaCapi';

// Pengaturan Meta Conversions API satu brand (keputusan K-6: diisi Super Admin di sini).
// Token Conversions API tulis-saja: server hanya memberi tahu tersimpan atau tidak dan 4 karakter terakhirnya.
// Label "Token" sengaja mengikuti istilah Events Manager supaya admin tahu apa yang ditempel.
const BrandMetaCapi = ({ brandId }) => {
  const [data, setData] = useState(null);
  const [pixel, setPixel] = useState('');
  const [aktif, setAktif] = useState(false);
  const [kodeAkses, setKodeAkses] = useState('');
  const [hapusKode, setHapusKode] = useState(false);
  const [kodeUji, setKodeUji] = useState('');
  const [memuat, setMemuat] = useState(true);
  const [menyimpan, setMenyimpan] = useState(false);
  const [menguji, setMenguji] = useState(false);
  const [galat, setGalat] = useState('');
  const [pesan, setPesan] = useState('');

  const terapkan = (d) => {
    setData(d);
    setPixel(d.pixel_id || '');
    setAktif(Boolean(d.aktif));
    setKodeAkses('');
    setHapusKode(false);
  };

  useEffect(() => {
    let batal = false;
    (async () => {
      try {
        const d = await getMetaCapi(brandId);
        if (!batal) terapkan(d);
      } catch (err) {
        if (!batal) setGalat(err?.response?.data?.error || 'Pengaturan Meta gagal dimuat. Coba lagi.');
      } finally {
        if (!batal) setMemuat(false);
      }
    })();
    return () => { batal = true; };
  }, [brandId]);

  const simpan = async () => {
    setMenyimpan(true);
    setGalat('');
    setPesan('');
    try {
      const d = await updateMetaCapi(brandId, {
        pixel_id: pixel.trim(),
        aktif,
        token: kodeAkses.trim() || null,
        hapus_token: hapusKode,
      });
      terapkan(d);
      setPesan('Pengaturan Meta tersimpan.');
    } catch (err) {
      setGalat(err?.response?.data?.error || 'Pengaturan Meta gagal disimpan. Coba lagi.');
    } finally {
      setMenyimpan(false);
    }
  };

  const uji = async () => {
    setMenguji(true);
    setGalat('');
    setPesan('');
    try {
      await ujiMetaCapi(brandId, kodeUji.trim());
      setPesan('Event uji terkirim. Cek tab Test Events di Events Manager.');
    } catch (err) {
      setGalat(err?.response?.data?.error || 'Event uji gagal dikirim. Coba lagi.');
    } finally {
      setMenguji(false);
    }
  };

  if (memuat) return <LoadingSpinner />;
  if (!data) return galat ? <Alert variant="error">{galat}</Alert> : null;

  const tersimpan = data.token_tersimpan && !hapusKode;
  const r = data.ringkasan_7_hari || {};

  return (
    <div className="space-y-4">
      {galat && <Alert variant="error" onClose={() => setGalat('')}>{galat}</Alert>}
      {pesan && <Alert variant="success" onClose={() => setPesan('')}>{pesan}</Alert>}
      {!data.kunci_tersedia && <Alert variant="warning">Kunci server belum diatur.</Alert>}

      <div className="flex items-center justify-between gap-4">
        <div className="flex items-center gap-3">
          <Toggle id="meta-capi-aktif" checked={aktif} onChange={(e) => { setAktif(e.target.checked); setPesan(''); }} />
          <label htmlFor="meta-capi-aktif" className="font-body text-sm text-neutral-800">Kirim konversi ke Meta</label>
        </div>
        <Badge variant={data.aktif ? 'success' : 'neutral'}>{data.aktif ? 'Aktif' : 'Nonaktif'}</Badge>
      </div>

      <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <Input
          label="Pixel ID"
          name="pixel_id"
          inputMode="numeric"
          value={pixel}
          onChange={(e) => { setPixel(e.target.value); setPesan(''); }}
          placeholder="8 sampai 20 angka"
          helpText="Sama dengan Pixel ID di menu Tracking CMS brand ini."
          className="!mb-0"
        />
        <div>
          <Input
            label="Token Conversions API"
            name="meta_token"
            type="password"
            autoComplete="off"
            value={kodeAkses}
            onChange={(e) => { setKodeAkses(e.target.value); setHapusKode(false); setPesan(''); }}
            placeholder={tersimpan ? 'Isi untuk mengganti' : 'Tempel dari Events Manager'}
            helpText={tersimpan ? `Tersimpan, berakhir …${data.token_akhir}` : undefined}
            className="!mb-0"
          />
          {tersimpan && !kodeAkses && (
            <TextButton className="mt-1" onClick={() => { setHapusKode(true); setAktif(false); setPesan(''); }}>Hapus token</TextButton>
          )}
        </div>
      </div>

      <p className="font-body text-sm text-neutral-600 tabular-nums">
        7 hari terakhir: {r.terkirim || 0} terkirim · {r.antre || 0} antre · {r.gagal || 0} gagal
        {r.kedaluwarsa ? ` · ${r.kedaluwarsa} kedaluwarsa` : ''}
      </p>
      {r.galat_terakhir && <p className="font-body text-xs text-danger-700 break-words">Galat terakhir: {r.galat_terakhir}</p>}

      <div className="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        {data.token_tersimpan && data.pixel_id ? (
          <div className="flex items-end gap-3">
            <Input
              label="Kode uji"
              name="meta_kode_uji"
              value={kodeUji}
              onChange={(e) => setKodeUji(e.target.value)}
              placeholder="TEST12345"
              className="!mb-0 w-40"
            />
            <TextButton className="mb-2" onClick={uji}>{menguji ? 'Mengirim...' : 'Kirim event uji'}</TextButton>
          </div>
        ) : <span />}
        <Button type="button" onClick={simpan} disabled={menyimpan}>
          {menyimpan ? 'Menyimpan...' : 'Simpan Pengaturan Meta'}
        </Button>
      </div>
    </div>
  );
};

export default BrandMetaCapi;
