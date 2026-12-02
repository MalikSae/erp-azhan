import React, { useEffect, useState } from 'react';
import Button from 'shared/ui/Button';
import Input from 'shared/ui/Input';
import Alert from 'shared/ui/Alert';
import LoadingSpinner from 'shared/ui/LoadingSpinner';
import { getVersiApp, updateVersiApp } from '../api/versiApp';

// Versi minimum app mobile brand ini. App yang terpasang di bawah versi ini wajib diperbarui. Kosong = tanpa batas.
const BrandVersiApp = ({ brandId }) => {
  const [android, setAndroid] = useState('');
  const [ios, setIos] = useState('');
  const [memuat, setMemuat] = useState(true);
  const [menyimpan, setMenyimpan] = useState(false);
  const [galat, setGalat] = useState('');
  const [pesan, setPesan] = useState('');

  const terapkan = (d) => {
    setAndroid(d.android || '');
    setIos(d.ios || '');
  };

  useEffect(() => {
    let batal = false;
    (async () => {
      try {
        const d = await getVersiApp(brandId);
        if (!batal) terapkan(d);
      } catch (err) {
        if (!batal) setGalat(err?.response?.data?.error || 'Versi app gagal dimuat. Coba lagi.');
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
      const d = await updateVersiApp(brandId, { android: android.trim(), ios: ios.trim() });
      terapkan(d);
      setPesan('Versi app tersimpan.');
    } catch (err) {
      setGalat(err?.response?.data?.error || 'Versi app gagal disimpan. Coba lagi.');
    } finally {
      setMenyimpan(false);
    }
  };

  if (memuat) return <LoadingSpinner />;

  return (
    <div className="space-y-4">
      {galat && <Alert variant="error" onClose={() => setGalat('')}>{galat}</Alert>}
      {pesan && <Alert variant="success" onClose={() => setPesan('')}>{pesan}</Alert>}

      <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
        <Input
          label="Versi minimum Android"
          name="versi_min_android"
          value={android}
          onChange={(e) => { setAndroid(e.target.value); setPesan(''); }}
          placeholder="1.0.0"
          helpText="Kosong: tanpa batas."
          className="!mb-0"
        />
        <Input
          label="Versi minimum iOS"
          name="versi_min_ios"
          value={ios}
          onChange={(e) => { setIos(e.target.value); setPesan(''); }}
          placeholder="1.0.0"
          helpText="Kosong: tanpa batas."
          className="!mb-0"
        />
      </div>

      <div className="flex justify-end">
        <Button type="button" onClick={simpan} disabled={menyimpan}>
          {menyimpan ? 'Menyimpan...' : 'Simpan Versi App'}
        </Button>
      </div>
    </div>
  );
};

export default BrandVersiApp;
