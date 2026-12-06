import React, { useContext, useEffect, useRef, useState } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { ArrowDown, ArrowUp, Plus, Trash2, X } from 'lucide-react';
import PageHeader from 'shared/ui/PageHeader';
import FormLayout, { FormSection, FormAside, SidebarSection } from 'shared/ui/FormLayout';
import Input from 'shared/ui/Input';
import ColorInput from 'shared/ui/ColorInput';
import CustomDropdown from 'shared/ui/CustomDropdown';
import Checkbox from 'shared/ui/Checkbox';
import Button from 'shared/ui/Button';
import TextButton from 'shared/ui/TextButton';
import Alert from 'shared/ui/Alert';
import LoadingSpinner from 'shared/ui/LoadingSpinner';
import { AuthContext } from '../context/AuthContext';
import { mediaSrc } from './BannerPromosiPage';
import {
  KATEGORI_LANDING, KATEGORI_REKRUTMEN, cariAgenLandingPage, createLandingPage, getLandingPage, updateLandingPage,
} from '../api/landingPage';
import { listBrandOptions } from '../api/brands';
import { uploadMedia } from '../api/media';
import { siapkanGambarLanding } from '../utils/gambarLanding';

const MAKS_SECTION = 20;
const KOSONG = {
  nama: '', slug: '', kategori: 'promo', status: 'draf', jadi_default: false,
  tombol: { teks: '', url: '', warna: '#FF6A00', warna_teks: '#FFFFFF', warna_latar: '#FFFFFF' },
  pixel_id: '',
};
const valueOf = (v) => (v?.target ? v.target.value : v);

// Pratinjau selebar layar HP: gambar menyambung tanpa jarak, tombol di bawah.
const Pratinjau = ({ section, tombol }) => (
  <div className="max-h-96 overflow-y-auto rounded-lg border border-neutral-200 bg-neutral-50">
    {section.length === 0 ? (
      <p className="px-3 py-8 text-center font-body text-sm text-neutral-500">Belum ada gambar.</p>
    ) : (
      section.map((s) => <img key={s.gambar_url} src={mediaSrc(`${s.gambar_url}?w=400`)} alt="" width={s.lebar} height={s.tinggi} className="block h-auto w-full" />)
    )}
    {tombol.teks.trim() && (
      <div className="px-4 py-4" style={{ backgroundColor: tombol.warna_latar }}>
        <span className="block rounded-lg px-4 py-3 text-center font-heading text-sm font-semibold" style={{ backgroundColor: tombol.warna, color: tombol.warna_teks }}>
          {tombol.teks}
        </span>
      </div>
    )}
  </div>
);

// Pemilih agen: ketik untuk mencari, klik untuk memilih.
const PilihAgen = ({ brandId, agen, onPilih }) => {
  const [cari, setCari] = useState('');
  const [hasil, setHasil] = useState([]);

  useEffect(() => {
    if (agen || !brandId || cari.trim().length < 2) {
      setHasil([]);
      return undefined;
    }
    let batal = false;
    const t = setTimeout(() => {
      cariAgenLandingPage(brandId, cari.trim()).then((d) => !batal && setHasil(d.slice(0, 6))).catch(() => !batal && setHasil([]));
    }, 300);
    return () => { batal = true; clearTimeout(t); };
  }, [agen, brandId, cari]);

  if (agen) {
    return (
      <div className="flex items-center justify-between gap-2 rounded-lg border border-neutral-200 px-3 py-2">
        <div className="min-w-0">
          <p className="truncate font-body text-sm text-neutral-900">{agen.nama_lengkap}</p>
          {agen.kode_referral && <p className="font-mono text-xs text-neutral-500">{agen.kode_referral}</p>}
        </div>
        <Button size="sm" variant="ghost" aria-label="Lepas agen" title="Lepas agen" onClick={() => { setCari(''); onPilih(null); }}><X size={16} /></Button>
      </div>
    );
  }

  return (
    <div>
      <Input name="cari_agen" value={cari} onChange={(e) => setCari(e.target.value)} placeholder="Cari nama atau kode agen" disabled={!brandId} className="!mb-0" />
      {hasil.length > 0 && (
        <ul className="mt-2 divide-y divide-neutral-200 rounded-lg border border-neutral-200">
          {hasil.map((a) => (
            <li key={a.id}>
              <button type="button" onClick={() => onPilih(a)} className="flex w-full items-center justify-between gap-2 px-3 py-2 text-left hover:bg-neutral-50">
                <span className="truncate font-body text-sm text-neutral-900">{a.nama_lengkap}</span>
                <span className="shrink-0 font-mono text-xs text-neutral-500">{a.kode_referral}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
};

const LandingPageFormPage = () => {
  const { id } = useParams();
  const isEdit = Boolean(id);
  const navigate = useNavigate();
  const [searchParams] = useSearchParams();
  const { isHolding } = useContext(AuthContext);
  const [brandId, setBrandId] = useState(isHolding ? searchParams.get('brand') || '' : '');
  const [brands, setBrands] = useState([]);
  const [form, setForm] = useState(KOSONG);
  const [section, setSection] = useState([]);
  const [agen, setAgen] = useState(null);
  const [meta, setMeta] = useState({ token_tersimpan: false, token_akhir: '' });
  const [kodeAkses, setKodeAkses] = useState('');
  const [hapusKode, setHapusKode] = useState(false);
  const [brandNama, setBrandNama] = useState('');
  const [mengunggah, setMengunggah] = useState(false);
  const [isLoading, setIsLoading] = useState(isEdit);
  const [isSaving, setIsSaving] = useState(false);
  const [errorMessage, setErrorMessage] = useState(null);
  const berkasRef = useRef(null);
  const galatRef = useRef(null);

  // Pesan galat ada di atas form; tombol Simpan di bawah. Gulir ke pesan supaya terlihat.
  useEffect(() => {
    if (errorMessage) galatRef.current?.scrollIntoView({ behavior: 'smooth', block: 'center' });
  }, [errorMessage]);
  const kembali = () => navigate('/landing-page');

  useEffect(() => {
    if (isHolding && !isEdit) listBrandOptions().then((b) => setBrands(b || [])).catch(() => {});
  }, [isHolding, isEdit]);

  useEffect(() => {
    if (!isEdit) return undefined;
    let batal = false;
    getLandingPage(id)
      .then((l) => {
        if (batal) return;
        setForm({
          nama: l.nama, slug: l.slug, kategori: l.kategori, status: l.status, jadi_default: l.jadi_default,
          tombol: l.tombol, pixel_id: l.meta?.pixel_id || '',
        });
        setSection(l.section || []);
        setAgen(l.agen);
        setMeta({ token_tersimpan: Boolean(l.meta?.token_tersimpan), token_akhir: l.meta?.token_akhir || '' });
        setBrandId(String(l.brand_id));
        setBrandNama(l.brand_nama);
      })
      .catch((err) => !batal && setErrorMessage(err.response?.data?.error || 'Gagal memuat landing page.'))
      .finally(() => !batal && setIsLoading(false));
    return () => { batal = true; };
  }, [id, isEdit]);

  // Tiap berkas diubah ke WebP di browser, lalu diunggah berurutan supaya urutan pilihan terjaga.
  const pilihGambar = async (e) => {
    const berkas = Array.from(e.target.files || []);
    e.target.value = '';
    if (berkas.length === 0) return;
    setErrorMessage(null);
    if (section.length + berkas.length > MAKS_SECTION) {
      setErrorMessage('Maksimal 20 gambar.');
      return;
    }
    setMengunggah(true);
    try {
      for (const file of berkas) {
        const siap = await siapkanGambarLanding(file);
        const url = await uploadMedia(siap.file, 'landing-page');
        setSection((s) => [...s, { gambar_url: url, lebar: siap.lebar, tinggi: siap.tinggi }]);
      }
    } catch (err) {
      setErrorMessage(err.response?.data?.error || err.message || 'Gagal mengunggah gambar.');
    } finally {
      setMengunggah(false);
    }
  };

  const geser = (i, arah) => setSection((s) => {
    const j = i + arah;
    if (j < 0 || j >= s.length) return s;
    const baru = [...s];
    [baru[i], baru[j]] = [baru[j], baru[i]];
    return baru;
  });

  const simpan = async () => {
    setIsSaving(true);
    setErrorMessage(null);
    const rekrutmen = form.kategori === KATEGORI_REKRUTMEN;
    const payload = {
      nama: form.nama, slug: form.slug, kategori: form.kategori, status: form.status,
      jadi_default: rekrutmen && form.jadi_default,
      agen_akun_id: rekrutmen && !form.jadi_default && agen ? agen.id : null,
      tombol: form.tombol,
      section,
      meta: { pixel_id: form.pixel_id.trim(), token: kodeAkses.trim() || null, hapus_token: hapusKode },
      brand_id: brandId ? Number(brandId) : undefined,
    };
    try {
      if (isEdit) await updateLandingPage(id, payload);
      else await createLandingPage(payload);
      navigate('/landing-page', { state: { successMessage: isEdit ? 'Perubahan disimpan.' : 'Landing page ditambahkan.' } });
    } catch (err) {
      setErrorMessage(err.response?.data?.error || 'Gagal menyimpan landing page.');
      setIsSaving(false);
    }
  };

  const ubah = (key) => (e) => setForm((f) => ({ ...f, [key]: valueOf(e) }));
  const ubahTombol = (key) => (e) => setForm((f) => ({ ...f, tombol: { ...f.tombol, [key]: valueOf(e) } }));
  const judul = isEdit ? 'Ubah Landing Page' : 'Tambah Landing Page';
  const perluBrand = isHolding && !isEdit && !brandId;
  const rekrutmen = form.kategori === KATEGORI_REKRUTMEN;
  const tersimpan = meta.token_tersimpan && !hapusKode;
  const bisaSimpan = !mengunggah && !perluBrand && form.nama.trim() && section.length > 0;

  if (isLoading) {
    return (
      <div className="space-y-6">
        <PageHeader title={judul} onBack={kembali} />
        <LoadingSpinner variant="card" />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <PageHeader title={judul} onBack={kembali} />
      {errorMessage && (
        <div ref={galatRef}>
          <Alert variant="error" onClose={() => setErrorMessage(null)}>{errorMessage}</Alert>
        </div>
      )}
      <FormLayout>
        <FormSection title="Halaman">
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            <Input label="Nama" name="nama" required maxLength={150} value={form.nama} onChange={ubah('nama')} placeholder="Promo Umroh Ramadhan" className="!mb-0" />
            <Input label="Slug" name="slug" maxLength={160} value={form.slug} onChange={ubah('slug')} placeholder="promo-umroh-ramadhan" className="!mb-0" />
          </div>
        </FormSection>

        <FormSection title="Gambar">
          <div className="space-y-3">
            {section.length > 0 && (
              <ul className="divide-y divide-neutral-200 rounded-lg border border-neutral-200">
                {section.map((s, i) => (
                  <li key={s.gambar_url} className="flex items-center gap-3 p-2">
                    <img src={mediaSrc(`${s.gambar_url}?w=400`)} alt="" className="h-16 w-12 shrink-0 rounded-md border border-neutral-200 object-cover object-top" />
                    <div className="min-w-0 flex-1">
                      <p className="font-body text-sm font-medium text-neutral-900">Gambar {i + 1}</p>
                      <p className="font-body text-xs tabular-nums text-neutral-500">{s.lebar} × {s.tinggi} px</p>
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
                      {i > 0 && <Button size="sm" variant="ghost" aria-label={`Naikkan gambar ${i + 1}`} title="Naikkan" onClick={() => geser(i, -1)}><ArrowUp size={16} /></Button>}
                      {i < section.length - 1 && <Button size="sm" variant="ghost" aria-label={`Turunkan gambar ${i + 1}`} title="Turunkan" onClick={() => geser(i, 1)}><ArrowDown size={16} /></Button>}
                      <Button size="sm" variant="ghost" aria-label={`Hapus gambar ${i + 1}`} title="Hapus" onClick={() => setSection((d) => d.filter((_, j) => j !== i))}><Trash2 size={16} /></Button>
                    </div>
                  </li>
                ))}
              </ul>
            )}
            <input ref={berkasRef} type="file" accept="image/jpeg,image/png,image/webp" multiple className="hidden" onChange={pilihGambar} />
            {section.length < MAKS_SECTION && (
              <Button variant="secondary" isLoading={mengunggah} onClick={() => berkasRef.current?.click()}>
                <Plus size={16} /> Tambah Gambar
              </Button>
            )}
            <p className="font-body text-xs text-neutral-500">Lebar 1200 px, JPG/PNG/WebP</p>
          </div>
        </FormSection>

        <FormSection title="Tombol">
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            <Input label="Teks tombol" name="tombol_teks" maxLength={40} value={form.tombol.teks} onChange={ubahTombol('teks')} placeholder="Daftar Sekarang" className="!mb-0" />
            <Input label="URL tujuan" name="tombol_url" maxLength={500} value={form.tombol.url} onChange={ubahTombol('url')} placeholder="/jadi-agen/daftar atau https://wa.me/628..." className="!mb-0" />
          </div>
          <div className="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-3">
            <ColorInput label="Warna tombol" name="tombol_warna" value={form.tombol.warna} onChange={ubahTombol('warna')} className="!mb-0" />
            <ColorInput label="Warna teks" name="tombol_warna_teks" value={form.tombol.warna_teks} onChange={ubahTombol('warna_teks')} className="!mb-0" />
            <ColorInput label="Warna latar" name="tombol_warna_latar" value={form.tombol.warna_latar} onChange={ubahTombol('warna_latar')} className="!mb-0" />
          </div>
        </FormSection>

        <FormSection title="Meta Pixel">
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            <Input label="Pixel ID" name="pixel_id" inputMode="numeric" value={form.pixel_id} onChange={ubah('pixel_id')} placeholder="8 sampai 20 angka" className="!mb-0" />
            <div>
              <Input
                label="Token Conversions API"
                name="meta_token"
                type="password"
                autoComplete="off"
                value={kodeAkses}
                onChange={(e) => { setKodeAkses(e.target.value); setHapusKode(false); }}
                placeholder={tersimpan ? 'Isi untuk mengganti' : 'Tempel dari Events Manager'}
                helpText={tersimpan ? `Tersimpan, berakhir …${meta.token_akhir}` : undefined}
                className="!mb-0"
              />
              {tersimpan && !kodeAkses && <TextButton className="mt-1" onClick={() => setHapusKode(true)}>Hapus token</TextButton>}
            </div>
          </div>
        </FormSection>

        <FormAside>
          {isHolding && !isEdit && (
            <SidebarSection title="Brand">
              <CustomDropdown
                value={brandId}
                onChange={(v) => { setBrandId(valueOf(v)); setAgen(null); }}
                className="!mb-0"
                options={[{ value: '', label: 'Pilih brand' }, ...brands.map((b) => ({ value: String(b.id), label: b.name }))]}
              />
            </SidebarSection>
          )}
          {isEdit && brandNama && (
            <SidebarSection title="Brand">
              <p className="font-body text-sm text-neutral-800">{brandNama}</p>
            </SidebarSection>
          )}
          <SidebarSection title="Status">
            <CustomDropdown
              value={form.status}
              onChange={ubah('status')}
              className="!mb-0"
              options={[{ value: 'draf', label: 'Draft' }, { value: 'tayang', label: 'Published' }]}
            />
          </SidebarSection>
          <SidebarSection title="Kategori">
            <div className="space-y-3">
              <CustomDropdown value={form.kategori} onChange={ubah('kategori')} className="!mb-0" options={KATEGORI_LANDING} />
              {rekrutmen && (
                <Checkbox
                  id="jadi_default"
                  label="Jadikan default"
                  checked={form.jadi_default}
                  onChange={(v) => setForm((f) => ({ ...f, jadi_default: v }))}
                />
              )}
            </div>
          </SidebarSection>
          {rekrutmen && !form.jadi_default && (
            <SidebarSection title="Agen">
              <PilihAgen brandId={brandId} agen={agen} onPilih={setAgen} />
            </SidebarSection>
          )}
          <SidebarSection title="Pratinjau">
            <Pratinjau section={section} tombol={form.tombol} />
          </SidebarSection>
          <SidebarSection>
            <Button className="w-full" onClick={simpan} isLoading={isSaving} disabled={!bisaSimpan}>Simpan</Button>
          </SidebarSection>
        </FormAside>
      </FormLayout>
    </div>
  );
};

export default LandingPageFormPage;
